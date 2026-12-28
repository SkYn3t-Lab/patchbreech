// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// Why nothing installs an update: what blocks it, no policy on its device,
// or no policy there that takes it, and then why each policy leaves it.
func TestWhyNothingInstallsAnUpdate(t *testing.T) {
	security := cover{Title: "Fixes", Select: model.Selection{Mode: "security"}}
	routine := cover{Title: "Quiet ones", Select: model.Selection{Mode: "all", Only: "routine", Exclude: []string{"post*"}}}
	snaps := cover{Title: "Snaps", Select: model.Selection{Mode: "all", Providers: []string{"snap"}}}
	named := cover{Title: "Named", Select: model.Selection{Mode: "match", Match: "lib*"}}
	listed := cover{Title: "Listed", Select: model.Selection{Mode: "manual", Items: []model.Item{{Provider: "apt", Name: "curl"}}}}
	nothing := cover{Title: "Scripts only", Select: model.Selection{Mode: "none"}}
	fix := model.Update{Provider: "apt", Name: "openssl", Current: "3.0.1", Target: "3.0.2", Security: true}
	plain := model.Update{Provider: "apt", Name: "vim", Current: "9.0", Target: "9.1"}
	kernel := model.Update{Provider: "apt", Name: "linux-image-generic", Current: "6.8.0-1", Target: "6.8.0-2"}
	database := model.Update{Provider: "apt", Name: "postgresql-16", Current: "16.1", Target: "16.2"}
	for _, c := range []struct {
		name string
		u    model.Update
		on   []*cover
		want string
		why  []string
	}{
		{"a fix, with a policy for fixes", fix, []*cover{&security}, "", nil},
		{"a fix, on a device with no policy", fix, nil, gapNoPolicy, nil},
		{"not a fix, with a policy for fixes", plain, []*cover{&security}, gapPassed,
			[]string{"Fixes: it installs security fixes only, and this is not marked as one."}},
		{"not a fix, with a second policy that takes it", plain, []*cover{&security, &routine}, "", nil},
		{"what restarts, with a policy for what does not", kernel, []*cover{&routine}, gapPassed,
			[]string{"Quiet ones: left for a job that allows it: " + model.ImpactOf(kernel).Reason()}},
		{"a name a policy leaves out", database, []*cover{&routine, &snaps, &named, &listed, &nothing}, gapPassed,
			[]string{"Quiet ones: its name matches post*.", "Snaps: it installs snap updates only.", "Named: it installs only updates whose name matches lib*.",
				"Listed: it installs only the updates listed in it.", "Scripts only: it installs no updates."}},
		{"held back, whatever the policies", model.Update{Provider: "apt", Name: "grub", Current: "1", Target: "2", Blocked: updates.AptKeptBack}, []*cover{&routine}, gapCannot, nil},
		{"no version to move to", model.Update{Provider: "container", Name: "web", Blocked: updates.ContainerPinned}, nil, gapCannot, nil},
		{"a package whose installation did not finish is no update", model.Update{Provider: "apt", Name: "half", Unfinished: true, Blocked: "half-installed"}, nil, "", nil},
	} {
		if got := gapOf(c.u, c.on); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		if c.why != nil {
			if got := gapWhy(c.u, c.on); !reflect.DeepEqual(got, c.why) {
				t.Errorf("%s: why\n  %q\nwant\n  %q", c.name, got, c.why)
			}
		}
	}
}

// What nothing installs is counted a line an update and a reason, with the
// devices of each, measured against the policies that are switched on.
func TestWhatNothingInstallsIsCounted(t *testing.T) {
	long, lately := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	curl := model.Update{Provider: "apt", Name: "curl", Current: "8.5", Target: "8.6", Security: true}
	vim := model.Update{Provider: "apt", Name: "vim", Current: "9.0", Target: "9.1"}
	held := model.Update{Provider: "apt", Name: "grub", Current: "1", Target: "2", Blocked: updates.AptKeptBack}
	report := func(list ...model.Update) *model.Report { return &model.Report{OS: "linux", Updates: list} }
	devices := []Device{
		{ID: "a", Name: "covered", Tags: []string{"web"}, Report: report(curl, vim, held), Seen: map[string]time.Time{seenKey(vim): lately}},
		{ID: "b", Name: "covered-too", Tags: []string{"web"}, Report: report(vim, vim), Seen: map[string]time.Time{seenKey(vim): long}},
		{ID: "c", Name: "alone", Report: report(curl, vim)},
		{ID: "d", Name: "ended", Revoked: true, Report: report(curl)},
		{ID: "e", Name: "never-reported"},
		{ID: "f", Name: "nothing-pending", Report: report()},
	}
	jobs := []Job{
		{ID: "1", Title: "Fixes on web", Policy: true, Enabled: true, Tags: []string{"web"}, Select: model.Selection{Mode: "security", Young: []string{"apt|curl"}}},
		{ID: "2", Title: "Switched off", Policy: true, Tags: []string{"web"}, Select: model.Selection{Mode: "all"}},
		{ID: "3", Title: "A job, no policy", Enabled: true, Devices: []string{"c"}, Select: model.Selection{Mode: "all"}},
	}
	covers := coversOf(jobs, devices)
	if len(covers) != 1 || covers[0].Title != "Fixes on web" || !reflect.DeepEqual(covers[0].IDs, []string{"a", "b"}) || covers[0].Select.Young != nil {
		t.Fatalf("the policies that count: %+v", covers)
	}
	set := gapsIn(devices, eachAsHeld, covers, nil)
	var got []string
	for _, l := range set.Lines {
		since := "-"
		if !l.Since.IsZero() {
			since = l.Since.Format("2006-01-02")
		}
		got = append(got, strings.Join([]string{l.Reason, l.Name, l.Target, strings.Join(set.on[l.gapKey], "+"), since}, " "))
	}
	want := []string{
		"no-policy curl 8.6 c -",
		"passed vim 9.1 a+b 2026-10-01",
		"blocked grub 2 a -",
		"no-policy vim 9.1 c -",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the lines:\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
	if set.Devices != 3 || set.Reasons[gapNoPolicy] != 2 || set.Reasons[gapPassed] != 1 || set.Reasons[gapCannot] != 1 {
		t.Errorf("%d devices, by reason %v", set.Devices, set.Reasons)
	}
	for _, l := range set.Lines {
		if l.Reason == gapPassed && l.Devices != 2 {
			t.Errorf("a device that names an update twice is counted %d times in all", l.Devices)
		}
	}
	// What no package manager knows of comes after every update, a line a
	// name with its devices, and counts for no device with an update.
	file := func(names ...string) []model.Package {
		var out []model.Package
		for _, name := range names {
			out = append(out, model.Package{Kind: updates.KindFile, Name: name})
		}
		return out
	}
	loose := gapsIn(devices, eachAsHeld, covers, map[string][]model.Package{"a": file("/usr/local/bin/k3s", "/usr/local/bin/k3s"),
		"f": append(file("/usr/local/bin/k3s", "/opt/tool"), model.Package{Kind: "windows", Name: "Acme Backup Agent"}), "d": file("/opt/on-the-ended")})
	if n := len(loose.Lines); n != 7 || loose.Devices != 3 || loose.Reasons[gapUnknown] != 3 {
		t.Fatalf("with files: %d lines on %d devices, by reason %v", n, loose.Devices, loose.Reasons)
	}
	if program := loose.Lines[6]; program.gapKey != (gapKey{gapUnknown, "windows", "Acme Backup Agent", ""}) || program.Devices != 1 {
		t.Errorf("a program no source knows: %+v", program)
	}
	if k3s, tool := loose.Lines[4], loose.Lines[5]; k3s.gapKey != (gapKey{gapUnknown, updates.KindFile, "/usr/local/bin/k3s", ""}) || k3s.Devices != 2 ||
		strings.Join(loose.on[k3s.gapKey], "+") != "a+f" || tool.Name != "/opt/tool" || tool.Devices != 1 {
		t.Errorf("the last two lines: %+v and %+v", k3s, tool)
	}
	// What one device's page says of it.
	on := gapsOfDevice(&devices[0], covers)
	if len(on) != 2 || on[0].Update.Name != "vim" || on[0].Why[0] != "Fixes on web: it installs security fixes only, and this is not marked as one." ||
		on[1].Update.Name != "grub" || on[1].Why[0] != updates.AptKeptBack {
		t.Errorf("of the first device: %+v", on)
	}
}

// The Not covered page lists what nothing installs, the Dashboard page
// counts the devices, each count leads to exactly its devices, and a
// device's own page says why no policy installs an update.
func TestTheNotCoveredPage(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	ann := s.account("ann", "viewer")
	// The site's own two devices have an update pending and no policy;
	// this test counts devices of its own making.
	if _, page := ann.get("/not-covered"); !strings.Contains(page, `href="/?of=gap:no-policy|apt|curl|8.5.0-2">2 devices</a>`) {
		t.Error("the page does not list the update that waits on the site's two devices")
	}
	for _, id := range []string{s.device, s.other} {
		if err := s.p.Revoke(builtIn, id); err != nil {
			t.Fatal(err)
		}
	}
	join := func(name string, list ...model.Update) string {
		t.Helper()
		token, _ := s.p.NewEnrollToken()
		id, secret, err := s.p.Enroll(token, name)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.p.Accept(id, secret, &model.Report{Hostname: name, OS: "linux", Arch: "amd64", Interval: 3600, Providers: []string{"apt"}, Updates: list}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	if _, page := ann.get("/not-covered"); !strings.Contains(page, "<h2>Nothing is left out</h2>") || !strings.Contains(page, "no policy is switched on") {
		t.Error("with nothing pending and no policy, the page does not say that nothing is left out")
	}
	if _, page := ann.get("/dashboard"); strings.Contains(page, "that nothing installs") {
		t.Error("the Dashboard page counts devices with nothing left out")
	}
	app := join("app-01",
		model.Update{Provider: "apt", Name: "openssl", Current: "3.0.1", Target: "3.0.2", Security: true},
		model.Update{Provider: "apt", Name: "vim", Current: "9.0", Target: "9.1"},
		model.Update{Provider: "apt", Name: "grub", Current: "1", Target: "2", Blocked: updates.AptKeptBack})
	store := join("store-01", model.Update{Provider: "apt", Name: "curl", Current: "8.5", Target: "8.6", Security: true})
	policy := &Job{Title: "Fixes", Policy: true, Devices: []string{app}, When: "recurring", Cron: "0 3 * * *", Reboot: "never", Enabled: true, Select: model.Selection{Mode: "security"}}
	if err := s.p.SaveJob(builtIn, policy); err != nil {
		t.Fatal(err)
	}

	_, page := ann.get("/not-covered")
	for _, want := range []string{
		`<h1>Not covered</h1><span class="count">3</span>`,
		"The pending updates among these wait on 2 devices, measured against the 1 policy that is switched on.",
		`<strong>curl</strong> <span class="label danger">security fix</span>`, "No policy covers the device.",
		`<strong>vim</strong>`, "No policy on the device takes it.",
		`<strong>grub</strong>`, "Cannot be installed automatically: " + updates.AptKeptBack,
		`href="/?of=gap:passed|apt|vim|9.1">1 device</a>`,
		`On a device no policy covers <span class="count">1</span>`, `Taken by no policy on its device <span class="count">1</span>`, `Cannot be installed automatically <span class="count">1</span>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if strings.Contains(page, "<strong>openssl</strong>") {
		t.Error("the page lists an update a policy installs")
	}
	if strings.Index(page, "<strong>curl</strong>") > strings.Index(page, "<strong>vim</strong>") {
		t.Error("the security fix does not come first")
	}
	if _, page := ann.get("/not-covered?why=passed&q=VI"); !strings.Contains(page, `<span class="count">1</span><span class="spacer">`) || strings.Contains(page, "<strong>curl</strong>") || !strings.Contains(page, "<strong>vim</strong>") {
		t.Error("one reason and a name do not leave that line alone")
	}
	if _, page := ann.get("/not-covered?why=nonsense"); !strings.Contains(page, `<span class="count">3</span><span class="spacer">`) {
		t.Error("a reason nobody knows is not every reason")
	}
	if _, sheet := ann.get("/not-covered.csv?why=blocked"); !strings.Contains(sheet, "cannot be installed automatically,apt,grub,2,no,1,"+time.Now().UTC().Format("2006-01-02")+","+updates.AptKeptBack) || strings.Contains(sheet, "vim") {
		t.Errorf("the spreadsheet of one reason:\n%s", sheet)
	}
	if _, page := ann.get("/dashboard"); !strings.Contains(page, `href="/not-covered"><strong>2</strong><span>with an update that nothing installs</span>`) {
		t.Error("the Dashboard page does not count the two devices")
	}
	for of, names := range map[string][2]string{
		"gap:passed|apt|vim|9.1":     {"app-01", "store-01"},
		"gap:no-policy|apt|curl|8.6": {"store-01", "app-01"},
		"gap:blocked|apt|grub|2":     {"app-01", "store-01"},
	} {
		_, page := ann.get("/?of=" + strings.ReplaceAll(of, "|", "%7C"))
		if !strings.Contains(page, ">"+names[0]+"</a>") || strings.Contains(page, ">"+names[1]+"</a>") {
			t.Errorf("%s does not lead to %s alone", of, names[0])
		}
	}
	if _, page := ann.get("/?of=gap:passed%7Capt%7Cvim%7C9.1"); !strings.Contains(page, "where nothing installs vim 9.1") {
		t.Error("the Devices page does not say which devices it shows")
	}
	if status, _ := ann.get("/?of=gap:whatever%7Capt%7Cvim%7C9.1"); status != 200 {
		t.Errorf("a reason nobody knows: %d", status)
	}
	_, page = ann.get("/devices/" + app)
	if !strings.Contains(page, `<span class="label warn" title="Fixes: it installs security fixes only, and this is not marked as one.">no policy installs it</span>`) {
		t.Error("the device's page does not say why no policy installs vim")
	}
	if strings.Count(page, "no policy installs it") != 1 {
		t.Errorf("the device's page labels %d updates, want the one", strings.Count(page, "no policy installs it"))
	}
	if _, page := ann.get("/devices/" + store); !strings.Contains(page, `title="no policy covers this device">no policy installs it</span>`) {
		t.Error("the page of a device with no policy does not say so beside its update")
	}

	// A policy that covers the second device and takes everything leaves
	// only what the first one's policy passes over, and what is blocked.
	all := &Job{Title: "Everything", Policy: true, Devices: []string{store}, When: "recurring", Cron: "0 4 * * *", Reboot: "never", Enabled: true, Select: model.Selection{Mode: "all"}}
	if err := s.p.SaveJob(builtIn, all); err != nil {
		t.Fatal(err)
	}
	if _, page := ann.get("/not-covered"); strings.Contains(page, "<strong>curl</strong>") || !strings.Contains(page, `<span class="count">2</span><span class="spacer">`) {
		t.Error("a new policy is not counted at once")
	}

	// A device with a program put there by hand, and nothing pending.
	token, _ := s.p.NewEnrollToken()
	tools, secret, err := s.p.Enroll(token, "tools-01")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.p.Accept(tools, secret, &model.Report{Hostname: "tools-01", OS: "linux", Arch: "amd64", Interval: 3600, Providers: []string{"apt"},
		Software: []model.Package{{Kind: "apt", Name: "curl", Version: "8.6"}, {Kind: updates.KindFile, Name: "/usr/local/bin/k3s", Version: "changed 2025-03-02"}}}); err != nil {
		t.Fatal(err)
	}
	_, page = ann.get("/not-covered")
	for _, want := range []string{`<span class="count">3</span><span class="spacer">`, "<strong>/usr/local/bin/k3s</strong>", "No package manager knows of it",
		`Known to no package manager <span class="count">1</span>`, `href="/?of=gap:unknown|file|%2fusr%2flocal%2fbin%2fk3s|">1 device</a>`,
		"The pending updates among these wait on 1 device,"} {
		if !strings.Contains(page, want) {
			t.Errorf("with a program put there by hand, the page lacks %q", want)
		}
	}
	if strings.Index(page, "<strong>/usr/local/bin/k3s</strong>") < strings.Index(page, "<strong>grub</strong>") {
		t.Error("what no package manager knows of does not come last")
	}
	if _, page := ann.get("/?of=gap:unknown%7Cfile%7C/usr/local/bin/k3s%7C"); !strings.Contains(page, ">tools-01</a>") || strings.Contains(page, ">app-01</a>") {
		t.Error("its count does not lead to its device alone")
	}
	if _, page := ann.get("/dashboard"); !strings.Contains(page, `href="/not-covered"><strong>1</strong><span>with an update that nothing installs</span>`) {
		t.Error("a device with nothing pending is counted as one with an update that nothing installs")
	}
	// On Windows, a program winget matched to none of its sources is listed
	// the same way, and one it matched is not.
	token, _ = s.p.NewEnrollToken()
	desk, secret, err := s.p.Enroll(token, "desk-01")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.p.Accept(desk, secret, &model.Report{Hostname: "desk-01", OS: "windows", Arch: "amd64", Interval: 3600, Providers: []string{"winget"},
		Software: []model.Package{{Kind: "windows", Name: "Acme Backup Agent", Version: "4.2.0", NoSource: true}, {Kind: "windows", Name: "Example Terminal", Version: "1.25"}}}); err != nil {
		t.Fatal(err)
	}
	_, page = ann.get("/not-covered")
	for _, want := range []string{`<span class="count">4</span><span class="spacer">`, "<strong>Acme Backup Agent</strong>", "winget matched it to none of its sources",
		`Known to no package manager <span class="count">2</span>`, `href="/?of=gap:unknown|windows|Acme%20Backup%20Agent|">1 device</a>`} {
		if !strings.Contains(page, want) {
			t.Errorf("with a program no source knows, the page lacks %q", want)
		}
	}
	if strings.Contains(page, "<strong>Example Terminal</strong>") {
		t.Error("a program winget matched to a source is listed")
	}
	if _, page := ann.get("/?of=gap:unknown%7Cwindows%7CAcme%20Backup%20Agent%7C"); !strings.Contains(page, ">desk-01</a>") || strings.Contains(page, ">tools-01</a>") {
		t.Error("its count does not lead to its device alone")
	}
}
