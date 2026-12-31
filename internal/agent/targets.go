// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
	"github.com/SkYn3t-Lab/patchbreech/internal/version"
)

// Target is a device that cannot run an agent, which this agent looks
// after instead by signing in to it the way an administrator would. The
// login lives in this agent's targets file and nowhere else: the portal is
// never told how a target is reached.
type Target struct {
	Name string `json:"name"`
	// SSH is where to sign in, as user@host.
	SSH  string `json:"ssh,omitempty"`
	Port int    `json:"port,omitempty"`
	// Key is the private key file to use. Empty means the account's default.
	Key string `json:"key,omitempty"`
	// Sudo runs commands through "sudo -n", for a login that is not root.
	Sudo bool `json:"sudo,omitempty"`
	// AllowReboot lets the portal restart this device. It also needs the
	// agent itself to have been started with restarts allowed.
	AllowReboot bool `json:"allow_reboot,omitempty"`

	// The rest is for a device that is only reported on (targets_device.go).
	// Type is what sort of device an SSH login leads to.
	Type    string `json:"type,omitempty"`
	Depot   string `json:"depot,omitempty"`
	Profile string `json:"profile,omitempty"`
	// SNMP and WinRM are where to ask, in place of SSH.
	SNMP          string `json:"snmp,omitempty"`
	WinRM         string `json:"winrm,omitempty"`
	User          string `json:"user,omitempty"`
	PasswordFile  string `json:"password_file,omitempty"`
	PrivacyFile   string `json:"privacy_file,omitempty"`
	CommunityFile string `json:"community_file,omitempty"`
	SNMPVersion   string `json:"snmp_version,omitempty"`
	Auth          string `json:"auth,omitempty"`
	Cert          string `json:"cert,omitempty"`
	CA            string `json:"ca,omitempty"`

	// The rest is for a service that manages phones, tablets and
	// Chromebooks (targets_managed.go).
	Intune           string `json:"intune,omitempty"` // the tenant
	ClientID         string `json:"client_id,omitempty"`
	ClientSecretFile string `json:"client_secret_file,omitempty"`
	ClientSecret     string `json:"client_secret,omitempty"` // refused
	Computers        bool   `json:"computers,omitempty"`
	Google           string `json:"google,omitempty"` // the administrator
	KeyFile          string `json:"key_file,omitempty"`
	Customer         string `json:"customer,omitempty"`
	LoginURL         string `json:"login_url,omitempty"`
	GraphURL         string `json:"graph_url,omitempty"`
	TokenURL         string `json:"token_url,omitempty"`
	GoogleURL        string `json:"google_url,omitempty"`
	AppleURL         string `json:"apple_url,omitempty"`
	AndroidURL       string `json:"android_url,omitempty"`
	ChromeURL        string `json:"chrome_url,omitempty"`
}

// reportTargets is how many looked-after devices one report carries, which
// is also the most a portal takes from one.
const reportTargets = 200

// reportRoom is how large a report may become with the devices put into it.
// A portal takes 8 MiB (portal.go, "/api/v1/report") and refuses a larger one
// whole, the agent's own machine with it.
const reportRoom = 6 << 20

// inLots divides devices into reports: the first list goes with the ordinary
// report, whose size without them is given, and may be empty.
func inLots(own int, targets []model.TargetReport) [][]model.TargetReport {
	lots, start, used := [][]model.TargetReport{}, 0, own
	for i, t := range targets {
		b, _ := json.Marshal(t)
		full := i-start >= reportTargets || used+len(b) > reportRoom
		if full && (i > start || len(lots) == 0) {
			lots = append(lots, targets[start:i])
			start, used = i, 0
		}
		used += len(b)
	}
	return append(lots, targets[start:])
}

// sendParts sends the devices that do not fit into the ordinary report as
// reports of their own, before it, and leaves r with the first ones.
// One that is not delivered is logged and the rest are still sent; an error
// comes back only when the portal asks the agent to wait.
func sendParts(r *model.Report, send func(*model.Report) error) error {
	targets := r.Targets
	if len(targets) == 0 {
		return nil
	}
	r.Targets = nil
	own, err := json.Marshal(r)
	if err != nil {
		return err
	}
	lots := inLots(len(own), targets)
	r.Targets = lots[0]
	for _, part := range lots[1:] {
		err := send(&model.Report{Part: true, Updates: []model.Update{}, Targets: part})
		if err == nil {
			continue
		}
		if askedToWait(err) > 0 {
			return err
		}
		logs.Logf("error", fmt.Sprintf("A report about %d device(s) without an agent was not delivered: %s", len(part), err.Error()))
	}
	return nil
}

// partOf is a report about one device this agent looks after and nothing else.
func partOf(tr model.TargetReport) *model.Report {
	return &model.Report{Part: true, Updates: []model.Update{}, Targets: []model.TargetReport{tr}}
}

// sayUnscanned logs which kinds of update could not be scanned on a device. A
// listed phone's sentence is shown on its page; thousands of them would fill
// the log.
func sayUnscanned(tr model.TargetReport) {
	if tr.ID != "" {
		return
	}
	for kind, why := range tr.Report.Errors {
		logs.Logf("warn", "A kind of update could not be scanned", "device", tr.Name, "kind", kind, "why", why)
	}
}

// loadTargets reads the targets file. No file means no targets.
func loadTargets(path string) ([]Target, error) {
	if path == "" {
		return nil, nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var list []Target
	if err := json.Unmarshal(b, &list); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	seen := map[string]bool{}
	for _, t := range list {
		if err := t.check(); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if seen[t.Name] {
			return nil, fmt.Errorf("%s: two targets are called %s", path, t.Name)
		}
		seen[t.Name] = true
	}
	return list, nil
}

// SSH runs commands on a target through the system's ssh client.
type SSH struct{ t Target }

// Place names the device.
func (s SSH) Place() string { return "device " + s.t.Name }

func (s SSH) base() []string {
	args := []string{"-o", "BatchMode=yes", "-o", "ConnectTimeout=10", "-o", "StrictHostKeyChecking=accept-new",
		"-o", "ServerAliveInterval=30", "-o", "ServerAliveCountMax=10"} // a device that is gone without a word ends the wait after five minutes
	if s.t.Key != "" {
		args = append(args, "-i", s.t.Key)
	}
	if s.t.Port != 0 {
		args = append(args, "-p", strconv.Itoa(s.t.Port))
	}
	return append(args, s.t.SSH, "--")
}

// quote makes one word safe to hand to the shell on the far side.
func quote(word string) string {
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}

func (s SSH) command(name string, args ...string) string {
	words := []string{"LC_ALL=C", "DEBIAN_FRONTEND=noninteractive"}
	if s.t.Sudo {
		words = []string{"sudo", "-n", "env", "LC_ALL=C", "DEBIAN_FRONTEND=noninteractive"}
	}
	words = append(words, quote(name))
	for _, a := range args {
		words = append(words, quote(a))
	}
	return strings.Join(words, " ")
}

// far is the line handed to the shell on the far side. For a command run
// with its outputs joined, that shell joins them, where the command writes
// them: joined only on this side, they would have crossed the connection
// apart. The command's own words are quoted as ever, and the joining
// stands after them, outside every quote.
func (s SSH) far(ctx context.Context, name string, args ...string) string {
	if hostos.IsJoined(ctx) {
		return s.command(name, args...) + " 2>&1"
	}
	return s.command(name, args...)
}

// onSh has sh on the far side run a line. The account there may have another
// shell, such as csh on OPNsense, which reads neither the variables in front of
// a command nor "2>/dev/null" as sh does. So the only words that shell sees are
// "sh -s", and the line goes in on the input. What the line runs finds its own
// input empty, or it would read the rest of the line.
func (s SSH) onSh(ctx context.Context, line string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "ssh", append(s.base(), "sh -s")...)
	cmd.Stdin = strings.NewReader("{ " + line + "\n} </dev/null\n")
	return cmd
}

func (s SSH) Run(ctx context.Context, name string, args ...string) (string, error) {
	out, _, err := s.RunPrinted(ctx, name, args...)
	return out, err
}

// RunPrinted is Run that also hands back the end of what the command
// printed on both streams when it worked.
func (s SSH) RunPrinted(ctx context.Context, name string, args ...string) (string, string, error) {
	if hostos.IsJoined(ctx) {
		cmd := s.onSh(ctx, s.far(ctx, name, args...))
		return hostos.RunJoined(cmd, s.t.Name, name+" on "+s.t.Name, name, args)
	}
	cmd := s.onSh(ctx, s.far(ctx, name, args...))
	var stdout, stderr bytes.Buffer
	// As on this machine: both streams are also kept together for the case
	// that the command fails.
	var end hostos.PrintedEnd
	cmd.Stdout, cmd.Stderr = io.MultiWriter(&stdout, &end), io.MultiWriter(&stderr, &end)
	start := time.Now()
	err := cmd.Run()
	hostos.LogCommand(s.t.Name, name, args, start, err, stderr.String())
	if err != nil {
		how := fmt.Sprintf("%s on %s: %v", name, s.t.Name, err)
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return stdout.String(), end.String(), &hostos.RanError{Err: fmt.Errorf("%s on %s: %w: %s", name, s.t.Name, err, text.FirstLine(msg)), How: how, Printed: end.String()}
		}
		return stdout.String(), end.String(), &hostos.RanError{Err: fmt.Errorf("%s on %s: %w", name, s.t.Name, err), How: how, Printed: end.String()}
	}
	return stdout.String(), end.String(), nil
}

// script runs a script on the target by feeding it to the far shell.
func (s SSH) script(ctx context.Context, _, body string) (int, string) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	shell := "sh -s"
	if s.t.Sudo {
		shell = "sudo -n sh -s"
	}
	cmd := exec.CommandContext(ctx, "ssh", append(s.base(), shell)...)
	cmd.Stdin = strings.NewReader(body)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	text := out.String()
	if len(text) > 16000 {
		text = "[earlier output cut]\n" + text[len(text)-15900:]
	}
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0, text
	case ctx.Err() != nil:
		return 1, text + "\nThe script was stopped after fifteen minutes."
	case errors.As(err, &exit):
		return exit.ExitCode(), text
	}
	return 1, text + "\n" + err.Error()
}

// facts asks the target what it is: its system, its processor, and whether
// it is waiting for a restart.
func (s SSH) facts(ctx context.Context) (osName, arch string, reboot bool, err error) {
	cmd := s.onSh(ctx, "uname -s; uname -m; "+updates.RestartCheck)
	out, err := cmd.Output()
	lines := strings.Fields(string(out))
	if len(lines) < 2 {
		if err == nil {
			err = errors.New("the device did not say what it is")
		}
		return "", "", false, fmt.Errorf("cannot reach %s: %w%s", s.t.Name, err, sshSaid(err))
	}
	arch = lines[1]
	switch arch {
	case "x86_64":
		arch = "amd64"
	case "aarch64":
		arch = "arm64"
	}
	return strings.ToLower(lines[0]), arch, len(lines) > 2, nil
}

// sshSaid is the last thing ssh said before it gave up, which is the reason:
// the status it ends with is the same for every one.
func sshSaid(err error) string {
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return ""
	}
	said := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(exit.Stderr), "\r", "")), "\n")
	last := strings.TrimSpace(said[len(said)-1])
	if last == "" {
		return ""
	}
	return " (" + text.ClipWords(last, 200) + ")"
}

// targetHost is everything needed to work on a target.
func targetHost(t Target, caps model.Caps) updates.Host {
	if t.reportOnlyTarget() {
		return reportHost(t)
	}
	x := SSH{t}
	h := updates.Host{
		Name:   t.Name,
		List:   updates.ProvidersOver(x),
		Admin:  true,
		Script: x.script,
		Software: func(ctx context.Context) []model.Package {
			_, software := updates.Inventory(ctx, x, false)
			return software
		},
		NeedsReboot: func(ctx context.Context) bool {
			_, _, need, _ := x.facts(ctx)
			return need
		},
	}
	if t.AllowReboot && caps.Reboot {
		h.Reboot = func(ctx context.Context) (string, error) {
			// Run in the background on the far side, so that the connection
			// closes cleanly before the device goes down.
			if _, err := x.Run(ctx, "sh", "-c", "(sleep 5; reboot) >/dev/null 2>&1 &"); err != nil {
				return "", err
			}
			return "The device restarts in a few seconds.", nil
		}
	}
	return h
}

// ScanTarget reports on one target.
func ScanTarget(ctx context.Context, t Target, caps model.Caps) model.TargetReport {
	if t.reportOnlyTarget() {
		return scanReportOnly(ctx, t, caps)
	}
	x := SSH{t}
	r := model.Report{Hostname: t.Name, Agent: version.Version, Updates: []model.Update{}, Errors: map[string]string{}}
	var err error
	if r.OS, r.Arch, r.RebootRequired, err = x.facts(ctx); err != nil {
		r.Errors["connection"] = err.Error()
	} else {
		r.Asset, r.Software = updates.Inventory(ctx, x, false)
		list := targetHost(t, caps).List
		updates.Lists.Keep(ctx, t.Name, list, time.Now())
		for _, p := range list {
			if !p.Present(ctx) {
				continue
			}
			r.Providers = append(r.Providers, p.Name())
			found, err := updates.ScanOf(ctx, p)
			r.Updates = append(r.Updates, found...)
			if err != nil {
				r.Errors[p.Name()] = err.Error()
			}
		}
		updates.Lists.Say(ctx, t.Name, list, &r, time.Now())
		sayNothingAsked(&r)
	}
	return model.TargetReport{Name: t.Name, Caps: model.Caps{Root: true, Scripts: caps.Scripts, Reboot: caps.Reboot && t.AllowReboot, Software: caps.Software}, Report: r}
}
