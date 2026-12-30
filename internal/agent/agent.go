// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

// Package agent is the part of patchbreech that runs on a machine: it scans,
// reports to a portal, and carries out the work the portal gives it.
package agent

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/cron"
	"github.com/SkYn3t-Lab/patchbreech/internal/environ"
	"github.com/SkYn3t-Lab/patchbreech/internal/guests"
	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/services"
	"github.com/SkYn3t-Lab/patchbreech/internal/signed"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
	"github.com/SkYn3t-Lab/patchbreech/internal/version"
)

// agentState is what an enrolled agent remembers. It holds the device's
// secret, so the file is readable by its owner alone.
type agentState struct {
	Portal string `json:"portal"`
	ID     string `json:"id"`
	Secret string `json:"secret"`
}

// checkPortalURL refuses a portal address that would send the device's
// secret unencrypted across a network. Plain HTTP is allowed only to this
// same machine.
func checkPortalURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("%q is not a portal address such as https://portal.example", raw)
	}
	if u.Scheme != "https" {
		ip := net.ParseIP(u.Hostname())
		if u.Scheme != "http" || !(u.Hostname() == "localhost" || ip != nil && ip.IsLoopback()) {
			return "", fmt.Errorf("the portal address must use https")
		}
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// CheckPortalURL and PortalClient are what another client of a portal, its
// API's, connects with: the same rules as the agent.
func CheckPortalURL(raw string) (string, error) { return checkPortalURL(raw) }

// PortalClient trusts caFile besides the system's authorities.
func PortalClient(caFile string) (*http.Client, error) { return portalClient(caFile, "") }

func portalClient(caFile, proxy string) (*http.Client, error) {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if proxy != "" {
		u, err := url.Parse(proxy)
		if err != nil || u.Host == "" {
			return nil, fmt.Errorf("%q is not a gateway address such as http://gateway.example:8481", proxy)
		}
		tr.Proxy = http.ProxyURL(u)
		updates.RegistryHTTP.Transport = &http.Transport{Proxy: http.ProxyURL(u)}
	}
	if caFile != "" {
		pem, err := os.ReadFile(caFile)
		if err != nil {
			return nil, err
		}
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("%s holds no certificate", caFile)
		}
		tr.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
	return &http.Client{Transport: tr, Timeout: 60 * time.Second}, nil
}

func post(ctx context.Context, c *http.Client, endpoint, bearer string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return &updates.PortalNo{Status: resp.StatusCode, Msg: strings.TrimSpace(string(msg)), Wait: retryAfter(resp.Header)}
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out)
}

// forGood says whether an error is the portal saying no to what was sent,
// so that sending the same again cannot help. Anything else may pass: the
// portal could not be reached, or it said it cannot take the request now.
func forGood(err error) bool {
	var r *updates.PortalNo
	return errors.As(err, &r) && r.Status >= 400 && r.Status < 500 && r.Status != http.StatusRequestTimeout && r.Status != http.StatusTooManyRequests
}

// canKeep says a file of an identity's size can be written at that path,
// by writing one beside it and taking it away again. An agent asks before
// it enrolls: the portal makes the identity and the token is spent in the
// same answer, and an identity that cannot then be kept is a device the
// portal lists and no machine can be.
func canKeep(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	err := os.WriteFile(tmp, make([]byte, 1024), 0o600)
	os.Remove(tmp)
	return err
}

// keptResult is what a device did for one job, until the portal has it.
type keptResult struct {
	Title string         `json:"title"`
	Body  map[string]any `json:"body"`
	Since time.Time      `json:"since"`
}

// keptResultsFile is where an agent keeps the results the portal has not
// taken: beside its identity, which is where it may write.
func keptResultsFile(statePath string) string { return statePath + ".undelivered" }

// keptResults reads them at a start. A file that is not there is none, and
// one that cannot be read is said to be so and left where it is.
func keptResults(statePath string) []keptResult {
	b, err := os.ReadFile(keptResultsFile(statePath))
	if err != nil {
		return nil
	}
	var kept []keptResult
	if err := json.Unmarshal(b, &kept); err != nil {
		logs.Logf("error", "The results kept from before this start cannot be read, and are not sent", "file", keptResultsFile(statePath), "why", err.Error())
		return nil
	}
	return kept
}

// keepResults writes them down, or takes the file away when there are none.
func keepResults(statePath string, kept []keptResult) {
	if len(kept) == 0 {
		os.Remove(keptResultsFile(statePath))
		return
	}
	hostos.WriteJSON(keptResultsFile(statePath), kept)
}

// fixesFile is where an agent keeps what it read, from changelogs, of what
// pending updates fix: beside its identity, which is where it may write.
// Reading them takes the network and more than one check's time, and
// without the file the first report after every start would name fewer
// security fixes and vulnerabilities than the last one before it.
func fixesFile(statePath string) string { return statePath + ".fixes" }

// takenTask is a job this agent was handed and has not finished.
type takenTask struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// takenFile is where an agent writes down the work it has been handed,
// beside its identity, until it has a result for each.
func takenFile(statePath string) string { return statePath + ".working" }

// keepTaken writes it down, or takes the file away when nothing is left.
func keepTaken(statePath string, taken []takenTask) {
	if len(taken) == 0 {
		os.Remove(takenFile(statePath))
		return
	}
	hostos.WriteJSON(takenFile(statePath), taken)
}

// cutShort is what an agent finds at its start of work an earlier run of
// it was handed and did not finish, as results to send: the first job was
// under way and is said to have been interrupted, any after it had not
// been begun. A job there is already a result for is left out. The
// results are kept, and the note of the work is taken away.
func cutShort(statePath string, kept []keptResult, now time.Time) []keptResult {
	b, err := os.ReadFile(takenFile(statePath))
	if err != nil {
		return kept
	}
	var taken []takenTask
	if err := json.Unmarshal(b, &taken); err != nil {
		logs.Logf("error", "The note of the work this agent had been handed cannot be read", "file", takenFile(statePath), "why", err.Error())
	}
	for i, t := range taken {
		have := false
		for _, k := range kept {
			if k.Body["id"] == t.ID {
				have = true
			}
		}
		if have {
			continue
		}
		step := model.StepResult{Kind: "scan", Name: "Interrupted", Status: "failed", Output: "The agent stopped while it was doing this job: it, or the machine, was restarted or switched off. How far the job had got is not known."}
		if i > 0 {
			step.Name, step.Output = "Not begun", "The agent stopped before it began this job: it, or the machine, was restarted or switched off. Nothing of this job was done."
		}
		kept = append(kept, keptResult{t.Title, map[string]any{"id": t.ID, "state": "failed", "results": []model.StepResult{step}}, now})
	}
	keepResults(statePath, kept)
	os.Remove(takenFile(statePath))
	return kept
}

// Command scans this machine on a schedule and reports to the portal.
func Command() {
	portal := flag.String("portal", environ.Get("PORTAL", ""), "address of the portal, such as https://portal.example")
	statePath := flag.String("state", environ.Get("STATE", services.DefaultStatePath()), "file that holds this device's identity")
	tokenFile := flag.String("enroll-file", environ.Get("ENROLL_FILE", environ.Get(environ.Earlier("ENROLL_FILE"), "")), "a file that holds the enrollment token, or - to read it from standard input; needed the first time only")
	tokenGiven := flag.String("enroll", environ.Get("ENROLL_TOKEN", environ.Get(environ.Earlier("ENROLL_TOKEN"), "")), "the enrollment token itself, which is refused: other users of this machine can read a command line. Use --enroll-file")
	// Until 0.55.0 these two were spelled with one l. What was installed
	// then is still started that way, so both spellings are read.
	flag.StringVar(tokenFile, environ.Earlier("enroll-file"), *tokenFile, "the earlier spelling of --enroll-file, which still works")
	flag.StringVar(tokenGiven, environ.Earlier("enroll"), *tokenGiven, "the earlier spelling of --enroll")
	interval := flag.Int("interval", environ.Int("INTERVAL", 3600), "seconds between scans")
	ca := flag.String("ca", environ.Get("CA", ""), "extra certificate authority file to trust for the portal")
	proxy := flag.String("proxy", environ.Get("PROXY", ""), "gateway to reach the portal and package repositories through, such as http://gateway.example:8481")
	once := flag.Bool("once", false, "scan, report, do any waiting work once, then exit")
	engines := flag.Bool("engine-gateway", environ.Bool("ENGINE_GATEWAY"), "have Docker, containerd and Podman on this machine pull container images through the gateway named by --proxy; no engine is restarted. Without this option the agent takes back what it added")
	poll := flag.Int("poll", environ.Int("POLL", 30), "seconds between asking the portal for work")
	targetsPath := flag.String("targets", environ.Get("TARGETS", ""), "file listing devices without an agent that this agent looks after over SSH")
	scripts := flag.Bool("allow-scripts", environ.Bool("ALLOW_SCRIPTS"), "let the portal run its saved scripts on this device")
	var own ownCommands
	flag.StringVar(&own.before, "run-before", environ.Get("RUN_BEFORE", ""), "full path of a program of your own to run on this machine before everything else a job does; a failure stops the job. Needs --allow-scripts")
	flag.StringVar(&own.after, "run-after", environ.Get("RUN_AFTER", ""), "full path of a program of your own to run on this machine after everything else a job does, also when the job failed. Needs --allow-scripts")
	reboot := flag.Bool("allow-reboot", environ.Bool("ALLOW_REBOOT"), "let the portal restart this device")
	software := flag.Bool("allow-software", environ.Bool("ALLOW_SOFTWARE"), "let the portal install, uninstall and roll back named software on this device")
	sock := hostos.DockerSocket()
	flag.StringVar(&sock, "host", sock, "path of the Docker engine socket")
	updates.InsideFlag()
	updates.InsideUpdatesFlag()
	olderFlags(flag.CommandLine)
	keyFile := flag.String("update-keys", environ.Get("UPDATE_KEYS", ""), "file of public keys, besides those of patchbreech's makers, that a new version of this agent may be signed with")
	logReady := logs.Flags("agent")
	flag.Parse()
	logReady(services.LogFolder(filepath.Dir(*statePath)))
	startLevel, startInterval := flag.Lookup("log-level").Value.String(), *interval
	var logSent uint64 // the newest log line the portal has been sent

	ctx, stop := hostos.UntilStopped()
	defer stop()
	fail := func(msg string) {
		logs.Logf("fatal", msg)
		os.Exit(1)
	}
	if err := own.fits(*scripts); err != nil {
		fail(err.Error())
	}
	client, err := portalClient(*ca, *proxy)
	if err != nil {
		fail("Cannot set up the connection to the portal: " + err.Error())
	}

	var st agentState
	// enrolledNow says this run is the device's first, which a person is
	// watching: its first scan does not wait.
	enrolledNow := false
	b, err := os.ReadFile(*statePath)
	switch {
	case err == nil:
		if json.Unmarshal(b, &st) != nil || st.ID == "" {
			fail("The state file " + *statePath + " is unreadable")
		}
	case errors.Is(err, os.ErrNotExist):
		// The token is read only now that it is needed: a device that is
		// enrolled never reads standard input for one.
		if hostos.WasTyped("enroll") || hostos.WasTyped(environ.Earlier("enroll")) {
			fail("This device is not enrolled, and " + hostos.TypedSecret("the enrollment token", "--enroll", "--enroll-file").Error() + ", or give - as the file's name and the token on standard input. A token that was typed may have been read: make another on the portal's Add a device page")
		}
		token, given, tokenErr := hostos.SecretFrom("the enrollment token", "--enroll-file", *tokenGiven, *tokenFile, os.Stdin)
		if tokenErr != nil {
			fail("This device is not enrolled, and " + tokenErr.Error())
		}
		if *portal == "" || token == "" {
			fail("This device is not enrolled: give --portal, and --enroll-file with a file that holds a token from the portal, or - to read the token from standard input")
		}
		if given {
			hostos.WarnSecretGiven("the enrollment token", "--enroll-file")
		}
		if st.Portal, err = checkPortalURL(*portal); err != nil {
			fail(err.Error())
		}
		if err := canKeep(*statePath); err != nil {
			fail("This device was not enrolled, and its token was not used: the identity the portal would give it could not be kept. " + err.Error())
		}
		host, _ := os.Hostname()
		var out struct{ ID, Secret string }
		err := post(ctx, client, st.Portal+"/api/v1/enroll", "", map[string]string{"token": token, "hostname": host}, &out)
		// A portal from before 0.55.0 knows the address by its earlier
		// spelling alone, and answers that this one is not there.
		var no *updates.PortalNo
		if errors.As(err, &no) && no.Status == http.StatusNotFound {
			err = post(ctx, client, st.Portal+"/api/v1/"+environ.Earlier("enroll"), "", map[string]string{"token": token, "hostname": host}, &out)
		}
		if err != nil {
			fail("Enrollment failed: " + err.Error())
		}
		st.ID, st.Secret = out.ID, out.Secret
		enrolledNow = true
		if err := os.MkdirAll(filepath.Dir(*statePath), 0o700); err != nil {
			fail(err.Error())
		}
		if err := hostos.WriteJSON(*statePath, st); err != nil {
			fail("Enrolled, but the identity could not be saved: " + err.Error())
		}
		logs.Logf("info", "Enrolled with "+st.Portal+" as device "+st.ID)
	default:
		fail(err.Error())
	}
	if _, err := checkPortalURL(st.Portal); err != nil {
		fail(err.Error())
	}
	var more []signed.Key
	if *keyFile != "" {
		text, err := os.ReadFile(*keyFile)
		if err == nil {
			more, err = signed.ParseKeys(string(text))
		}
		if err != nil {
			fail("The file named by --update-keys cannot be read: " + err.Error())
		}
	}

	updates.Itself.SetUp(client, st.Portal, *statePath, more)
	updates.OpenWrtSettings = filepath.Join(filepath.Dir(*statePath), "openwrt-settings")
	if updates.Itself.Begin(time.Now()) {
		startAgain(updates.Itself.Bin)
	}
	caps := model.Caps{Root: updates.IsAdmin(), Scripts: *scripts, Reboot: *reboot, Software: *software, Ahead: true}
	logs.Logf("info", fmt.Sprintf("patchbreech %s agent for %s (scripts allowed: %v, restart allowed: %v)", version.Version, st.Portal, caps.Scripts, caps.Reboot))
	list := updates.Providers(sock, updates.Options{Cleanup: true, StopTimeout: 10, Settle: 10, HealthTimeout: 300}, *proxy)
	if caps.Root {
		updates.AllowGateway(ctx, hostos.Local{}, list, *statePath)
	}
	updates.TellGateway(ctx, list)
	engined := updates.EngineGateway(ctx, *proxy, *engines, *statePath)
	bearer := st.ID + "." + st.Secret
	targets, err := loadTargets(*targetsPath)
	if err != nil {
		fail("Cannot read the targets file: " + err.Error())
	}
	if len(targets) > 0 {
		logs.Logf("info", fmt.Sprintf("Looking after %d device(s) without an agent", len(targets)))
	}

	managed := &ManagedScanner{}
	taken := map[string]bool{}
	for _, t := range targets {
		taken[t.Name] = true
	}

	// comeBack is how long the portal asked this agent to wait when it did
	// not take the last report; nothing when it took it, or said nothing.
	var comeBack time.Duration
	// The first report of a machine that has just enrolled is sent without
	// waiting for what pending updates fix, which can take over a minute
	// to read: until it arrives the portal shows a name and nothing else.
	// The full one follows a minute later and not at once, because an agent
	// asks for no work while it scans, and whoever adds a machine often has
	// something for it to do right away. A run that is the only one has
	// nothing after it, unless the installer says that its service does.
	guests := guests.Here(*statePath)
	first := enrolledNow && (!*once || os.Getenv(updates.ServiceFollows) != "")
	// report scans this machine and, for a whole report, every device it looks
	// after. A device that is left out stays in the portal as it was.
	report := func(whole bool) bool {
		// The gateway may not have been up when this machine started.
		if !engined {
			engined = updates.EngineGateway(ctx, *proxy, *engines, *statePath)
		}
		logs.Quiet = true
		// Only an account that may install may refresh the lists; for any
		// other the machine itself has to, and how old they are is not known.
		if caps.Root {
			updates.Lists.Keep(ctx, "", list, time.Now())
		}
		look := ctx
		if first {
			look = updates.InHurry(ctx)
		}
		r := Scan(look, list)
		updates.Changelogs.Write(fixesFile(*statePath))
		updates.PeopleRead.Write(updates.PeopleFile(*statePath))
		updates.HeldUpdates.Write(updates.HeldFile(*statePath))
		updates.Lists.Say(ctx, "", list, &r, time.Now())
		room := managedMost
		for _, t := range targets {
			if !whole {
				break
			}
			if !t.managed() {
				r.Targets = append(r.Targets, ScanTarget(look, t, caps))
				continue
			}
			listed := managed.Scan(look, t, room, taken)
			room -= len(listed) - 1
			r.Targets = append(r.Targets, listed...)
		}
		for i := range r.Targets {
			r.Targets[i].Report.Interval = *interval
		}
		logs.Unquiet()
		r.Interval = *interval
		for kind, why := range r.Errors {
			logs.Logf("warn", "A kind of update could not be scanned", "kind", kind, "why", why)
		}
		for _, tr := range r.Targets {
			sayUnscanned(tr)
		}
		// Every log line the portal has not had yet goes with the report,
		// at every level; it keeps them and shows them on the device's page.
		var newest uint64
		r.Log, newest = logs.Since(logSent)
		var out struct{ OK bool }
		send := func(r *model.Report) error {
			return post(ctx, client, st.Portal+"/api/v1/report", bearer, r, &out)
		}
		err := sendParts(&r, send)
		if err == nil {
			err = send(&r)
		}
		if err != nil {
			if comeBack = askedToWait(err); comeBack > 0 {
				logs.Logf("warn", "Report not delivered: the portal asked for it to be sent again later", "in", comeBack.Round(time.Second).String(), "why", err.Error())
			} else {
				logs.Logf("error", "Report not delivered: "+err.Error())
			}
			return false
		}
		comeBack = 0
		logSent = newest
		updates.Itself.Reached()
		logs.Logf("info", fmt.Sprintf("Reported %d pending update(s) from %v", len(r.Updates), r.Providers))
		return true
	}
	// reportDevice scans one device this agent looks after and sends that
	// alone. After a job on a device nothing else has changed, and an agent may
	// look after hundreds.
	reportDevice := func(t Target) bool {
		logs.Quiet = true
		tr := ScanTarget(ctx, t, caps)
		logs.Unquiet()
		tr.Report.Interval = *interval
		sayUnscanned(tr)
		var out struct{ OK bool }
		if err := post(ctx, client, st.Portal+"/api/v1/report", bearer, partOf(tr), &out); err != nil {
			logs.Logf("error", "Report not delivered: "+err.Error(), "device", t.Name)
			return false
		}
		logs.Logf("info", fmt.Sprintf("Reported %d pending update(s) from %v", len(tr.Report.Updates), tr.Report.Providers), "device", t.Name)
		return true
	}
	// A result the portal has not taken is kept and sent again each time
	// the agent asks for work, until the portal takes it, says no to it for
	// good, or a day has passed: what a device did must not be lost because
	// the portal could not write it down at that moment. They are kept in
	// a file beside the identity too, for its owner alone, so that an agent
	// that is restarted meanwhile, or a machine, still has them.
	if n := updates.Changelogs.Read(fixesFile(*statePath), updates.ChangelogsKept); n > 0 {
		logs.Logf("info", fmt.Sprintf("What %d update(s) fix is known from before this start", n))
	}
	updates.PeopleRead.Read(updates.PeopleFile(*statePath), updates.PeopleKept)
	updates.HeldUpdates.Read(updates.HeldFile(*statePath), updates.HeldFor)
	readPrograms(*statePath)
	updates.PatchedInPlace.File = *statePath + ".inside"
	updates.StoreSeen.File = *statePath + ".store"
	undelivered := keptResults(*statePath)
	if len(undelivered) > 0 {
		logs.Logf("info", fmt.Sprintf("%d result(s) kept from before this start will be sent to the portal", len(undelivered)))
	}
	// Work the agent had been handed and had not finished when it last
	// stopped: the portal is told now, where it would otherwise wait for
	// hours before it gave the run up.
	had := len(undelivered)
	undelivered = cutShort(*statePath, undelivered, time.Now())
	if cut := len(undelivered) - had; cut > 0 {
		logs.Logf("warn", fmt.Sprintf("%d job(s) had been taken and not finished when this agent last stopped. The portal is told that they failed", cut))
	}
	deliver := func() {
		if len(undelivered) == 0 {
			return
		}
		kept := undelivered[:0]
		for _, u := range undelivered {
			var ack struct{ OK bool }
			err := post(ctx, client, st.Portal+"/api/v1/result", bearer, u.Body, &ack)
			switch {
			case err == nil:
			case forGood(err) || time.Since(u.Since) > 24*time.Hour:
				logs.Logf("error", "Result not delivered, and given up on: "+err.Error(), "job", u.Title)
			default:
				logs.Logf("error", "Result not delivered; it will be sent again: "+err.Error(), "job", u.Title)
				kept = append(kept, u)
			}
		}
		undelivered = kept
		keepResults(*statePath, undelivered)
	}
	// reportOwed says the report made after a job was not taken, so that
	// it is made again soon and not only when the next one is due.
	reportOwed := false
	// work asks the portal for something to do and does it. It returns
	// whether anything was done.
	work := func() bool {
		deliver()
		var out struct {
			Tasks       []model.Task
			LogDays     int    `json:"log_days"`
			LogLevel    string `json:"log_level"`
			ScanSeconds int    `json:"scan_seconds"`
			// Programs is not there from a portal that does not know them.
			Programs *[]updates.VendorProgram
		}
		if err := post(ctx, client, st.Portal+"/api/v1/poll", bearer, map[string]any{"caps": caps}, &out); err != nil {
			logs.Logf("error", "Could not ask the portal for work: "+err.Error())
			return false
		}
		// The portal's settings decide how long this agent keeps its log
		// files and, unless they leave it alone, how much it writes out and
		// how often it scans.
		logs.SetDays(out.LogDays)
		if level := out.LogLevel; level == "" {
			logs.SetLevel(startLevel)
		} else if logs.SetLevel(level) != nil {
			logs.SetLevel(startLevel)
		}
		if want := out.ScanSeconds; want >= 60 && want != *interval {
			logs.Logf("info", "The portal changed how often this agent scans", "seconds", want)
			*interval = want
		} else if want == 0 && *interval != startInterval {
			logs.Logf("info", "The portal left the scan interval to this agent again", "seconds", startInterval)
			*interval = startInterval
		}
		if out.Programs != nil && takePrograms(*statePath, *out.Programs, caps.Scripts) {
			logs.Logf("info", "The portal changed which programs are updated from their makers' release pages", "programs", len(updates.VendorPrograms.List()))
			reportOwed = true
		}
		// What was handed over is written down before any of it is begun,
		// and struck out as each is finished.
		taken := make([]takenTask, 0, len(out.Tasks))
		for _, t := range out.Tasks {
			if !t.Ahead {
				taken = append(taken, takenTask{t.ID, t.JobTitle})
			}
		}
		keepTaken(*statePath, taken)
		for _, t := range out.Tasks {
			// A download ahead of its time changes nothing and has no result.
			if t.Ahead {
				logs.Logf("info", fmt.Sprintf("Downloading ahead what job %q will install", t.JobTitle), "job_id", t.JobID)
				hostos.Beat("running", time.Now())
				if err := updates.Download(ctx, t, localHost(list, caps, guests)); err != nil {
					logs.Logf("warn", "Not everything could be downloaded ahead; the job downloads it when it runs: "+err.Error(), "job", t.JobTitle)
				}
				continue
			}
			logs.Logf("info", fmt.Sprintf("Starting job %q (%d step(s))", t.JobTitle, len(t.Steps)), "job_id", t.JobID, "run", t.ID)
			hostos.Beat("running", time.Now())
			logs.Quiet = true
			h := localHost(list, caps, guests)
			sent := func() bool { return report(len(targets) == 0) }
			if t.Target != "" {
				known := false
				sent = func() bool { return true }
				for _, target := range targets {
					if target.Name == t.Target {
						h, known = targetHost(target, caps), true
						sent = func() bool { return reportDevice(target) }
					}
				}
				if !known && managed.Has(t.Target) {
					// Its service lists all of its devices at once.
					h, known = reportHost(Target{Name: t.Target}), true
					sent = func() bool { return report(true) }
				}
				if !known {
					h = updates.Host{} // no providers: every step that needs the device fails
				}
			}
			var state string
			var results []model.StepResult
			if t.Target != "" && h.Script == nil {
				state, results = "failed", []model.StepResult{{Kind: "scan", Name: "Find the device", Status: "failed", Output: "This agent no longer looks after a device called " + t.Target + "."}}
			} else if t.Target != "" {
				state, results = updates.RunTask(ctx, t, caps, h)
			} else {
				state, results = own.around(ctx, hostos.Local{}, t, func() (string, []model.StepResult) { return updates.RunTask(ctx, t, caps, h) })
			}
			logs.Unquiet()
			logSteps(t, results)
			// Written down first: a job that restarts the machine leaves a
			// minute, and the scan and the sending can take longer.
			undelivered = append(undelivered, keptResult{t.JobTitle, map[string]any{"id": t.ID, "state": state, "results": results}, time.Now()})
			keepResults(*statePath, undelivered)
			taken = taken[1:]
			keepTaken(*statePath, taken)
			// The report is sent before the result, so that by the time the
			// portal shows the job as finished it also shows what the device
			// looks like afterward.
			if !sent() {
				reportOwed = true
			}
			deliver()
			logs.Logf("info", fmt.Sprintf("Job %q finished: %s", t.JobTitle, state), "job_id", t.JobID, "run", t.ID)
		}
		return len(out.Tasks) > 0
	}

	if *once {
		ok := report(true)
		work()
		if !ok {
			os.Exit(1)
		}
		return
	}
	// Every wait below has a random part, so that agents started together
	// do not stay together (pace.go says why).
	every := func() time.Duration { return cron.Around(time.Duration(*interval)*time.Second, 0.1) }
	nextScan := time.Now().Add(firstScanAfter(time.Duration(*interval)*time.Second, enrolledNow, false))
	// A report the portal did not take is made again sooner than the next
	// one is due: after about a minute, then two, then four, and so on, or
	// when the portal said to come back, if it said.
	again := time.Minute
	sooner := func() time.Duration {
		if comeBack > 0 {
			return min(every(), comeBack)
		}
		wait := min(every(), cron.HalfTo(again))
		again = min(again*2, 24*time.Hour)
		return wait
	}
	for {
		hostos.Beat("running", time.Now())
		// First of all: the portal itself may be on a guest that waits to
		// be started.
		guests.After(ctx)
		if !time.Now().Round(0).Before(nextScan) {
			wait := every()
			if report(true) {
				again = time.Minute
				if first {
					first, wait = false, time.Minute
				}
			} else {
				wait = sooner()
			}
			nextScan = time.Now().Round(0).Add(wait)
		}
		// A job was followed by a report. It counts as the next one that is due
		// only when there is nobody else to report on.
		if work() && len(targets) == 0 {
			nextScan = time.Now().Round(0).Add(every())
		}
		// A result the portal did not take is in a file, and the new program
		// sends it.
		if updates.Itself.Next || updates.Itself.Late(time.Now()) {
			logs.Logf("info", "This agent becomes the program that is in its place now")
			startAgain(updates.Itself.Bin)
		}
		if updates.InstallHeld(ctx, *proxy) {
			updates.HeldUpdates.Write(updates.HeldFile(*statePath))
			nextScan = time.Now().Round(0)
		}
		if reportOwed {
			reportOwed = false
			nextScan = time.Now().Round(0).Add(sooner())
		}
		pause := cron.Around(time.Duration(*poll)*time.Second, 0.2)
		hostos.Beat("idle", time.Now().Round(0).Add(pause))
		select {
		case <-ctx.Done():
			logs.Logf("info", "Stopping on signal")
			return
		case <-time.After(pause):
		}
	}
}
