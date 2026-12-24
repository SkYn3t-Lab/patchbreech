// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"errors"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// pretendKind is a kind of update whose install and scans do what a test
// says: the install's error, what a scan lists afterward, and the scan's
// own error.
type pretendKind struct {
	pending   *[]model.Update
	after     []model.Update
	installed error
	scanned   error
	installs  *int
}

func (pretendKind) Name() string                 { return "apt" }
func (pretendKind) Present(context.Context) bool { return true }
func (k pretendKind) Scan(context.Context) ([]model.Update, error) {
	if *k.installs > 0 {
		return k.after, k.scanned
	}
	return *k.pending, nil
}
func (k pretendKind) Apply(context.Context, []model.Update) error {
	*k.installs++
	return k.installed
}

// vouchingKind is a pretendKind that can also look at the machine.
type vouchingKind struct {
	pretendKind
	says map[string]vouched
}

func (k vouchingKind) Confirm(context.Context, []model.Update) map[string]vouched { return k.says }

func tenUpdates() []model.Update {
	var u []model.Update
	for _, name := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"} {
		u = append(u, model.Update{Provider: "apt", Name: "pkg-" + name, Current: "1", Target: "2"})
	}
	return u
}

// states returns how many items ended in each state, and the items by name.
func states(items []model.ItemResult) (map[string]int, map[string]model.ItemResult) {
	n, by := map[string]int{}, map[string]model.ItemResult{}
	for _, i := range items {
		n[i.Status]++
		by[i.Name] = i
	}
	return n, by
}

func runApply(p Provider) ([]model.ItemResult, string) {
	items, output, _ := applyStep(context.Background(), model.Selection{Mode: "all"}, 0, 0, host{list: []Provider{p}})
	return items, output
}

// With no error from the install, an update a scan no longer lists is
// installed, as it always was, and nothing is asked of the kind.
func TestAnInstallWithoutErrorIsTakenAtTheScansWord(t *testing.T) {
	pending, n := tenUpdates(), 0
	items, notes := runApply(pretendKind{pending: &pending, installs: &n})
	if got, _ := states(items); got["installed"] != 10 || len(items) != 10 || notes != "" {
		t.Errorf("states %v, notes %q", got, notes)
	}
}

// The install reported a failure and the scan lists none of the ten any
// more. A kind that cannot look at the machine can vouch for none of them:
// all ten are unconfirmed, with what the install said, and the step is one
// a person has to look at.
func TestAFailedInstallLeavesWhatNobodyVouchesForUnconfirmed(t *testing.T) {
	pending, n := tenUpdates(), 0
	items, _ := runApply(pretendKind{pending: &pending, installs: &n, installed: errors.New("dpkg: error processing package pkg-c (--configure)")})
	got, by := states(items)
	if got[unconfirmed] != 10 || len(items) != 10 {
		t.Fatalf("states %v", got)
	}
	d := by["pkg-a"].Detail
	if !strings.Contains(d, "no longer listed") || !strings.Contains(d, "The install said: dpkg: error processing package pkg-c") {
		t.Errorf("the detail is %q", d)
	}
	if !unsure(items) {
		t.Error("ten unconfirmed updates do not make the step one to look at")
	}
}

// The same, with a kind that can look. One package's script failed: dpkg
// has it half-configured. The nine that are there at their target are
// installed, the one is failed with what was found, one the kind cannot
// speak for is unconfirmed, and nothing is tried again.
func TestAFailedInstallDoesNotFailWhatIsThere(t *testing.T) {
	pending, n := tenUpdates(), 0
	says := map[string]vouched{}
	for _, u := range pending {
		says[u.Name] = vouched{there: true}
	}
	says["pkg-c"] = vouched{why: "dpkg has this package at 2 as half-configured"}
	delete(says, "pkg-j")
	k := vouchingKind{pretendKind{pending: &pending, installs: &n, installed: errors.New("exit status 100")}, says}
	items, notes, _ := applyStep(context.Background(), model.Selection{Mode: "all"}, 2, 0, host{list: []Provider{k}})
	got, by := states(items)
	if got["installed"] != 8 || got["failed"] != 1 || got[unconfirmed] != 1 || len(items) != 10 {
		t.Fatalf("states %v", got)
	}
	if c := by["pkg-c"]; c.Status != "failed" || !strings.Contains(c.Detail, "half-configured") || !strings.Contains(c.Detail, "exit status 100") {
		t.Errorf("pkg-c is %q: %q", c.Status, c.Detail)
	}
	if by["pkg-j"].Status != unconfirmed || by["pkg-a"].Detail != "" {
		t.Errorf("pkg-j is %q and pkg-a carries %q", by["pkg-j"].Status, by["pkg-a"].Detail)
	}
	if n != 1 || notes != "" {
		t.Errorf("the install ran %d time(s), notes %q", n, notes)
	}
}

// When the install reported a failure and every update is found on the
// machine, all are installed and the failure is not lost: it is in what
// the step says.
func TestAFailureWithEverythingThereIsStillSaid(t *testing.T) {
	pending, n := tenUpdates(), 0
	says := map[string]vouched{}
	for _, u := range pending {
		says[u.Name] = vouched{there: true}
	}
	k := vouchingKind{pretendKind{pending: &pending, installs: &n, installed: errors.New("a trigger of another package failed")}, says}
	items, notes := runApply(k)
	if got, _ := states(items); got["installed"] != 10 || unsure(items) {
		t.Fatalf("states %v", got)
	}
	if !strings.Contains(notes, "the install reported a failure") || !strings.Contains(notes, "a trigger of another package failed") {
		t.Errorf("the step says %q", notes)
	}
}

// An update a scan still lists after a failed install has failed, with the
// install's error, as before; and a scan that does not finish after an
// install that reported nothing is no proof either.
func TestWhatIsStillListedFailsAndAScanThatFailsProvesNothing(t *testing.T) {
	pending, n := tenUpdates(), 0
	k := pretendKind{pending: &pending, after: pending[:1], installs: &n, installed: errors.New("exit status 100")}
	items, _ := runApply(k)
	got, by := states(items)
	if got["failed"] != 1 || got[unconfirmed] != 9 || by["pkg-a"].Detail != "exit status 100" {
		t.Errorf("states %v, pkg-a %q", got, by["pkg-a"].Detail)
	}

	pending, n = tenUpdates(), 0
	items, _ = runApply(pretendKind{pending: &pending, installs: &n, scanned: errors.New("the package lists could not be read")})
	got, by = states(items)
	if got[unconfirmed] != 10 || !strings.Contains(by["pkg-b"].Detail, "The scan after the install did not finish: the package lists could not be read") {
		t.Errorf("states %v, pkg-b %q", got, by["pkg-b"].Detail)
	}
}

// The first three lines here are what dpkg-query printed on an Ubuntu
// 24.04 machine for three installed packages and one name it does not
// know, with the format the agent gives it. The lines for packages whose
// installation did not finish are added after it with the state words of
// dpkg's manual, since no machine at hand had such a package.
func TestDpkgVouchesByVersionAndState(t *testing.T) {
	real := "bash\t5.2.21-2ubuntu4\tinstalled\nlibc6:amd64\t2.39-0ubuntu8.9\tinstalled\ntzdata\t2025b-0ubuntu0.24.04.1\tinstalled\n"
	made := "curl\t8.5.0-2ubuntu10.9\thalf-configured\nvim\t2:9.1.0016-1ubuntu7.12\tunpacked\nnano\t7.2-2ubuntu0.1\tconfig-files\nsudo\t1.9.15p5-3ubuntu5\tinstalled\n"
	asked := []model.Update{
		{Name: "bash", Target: "5.2.21-2ubuntu4"}, {Name: "libc6", Target: "2.39-0ubuntu8.9"}, {Name: "libc6:amd64", Target: "2.39-0ubuntu8.9"},
		{Name: "curl", Target: "8.5.0-2ubuntu10.9"}, {Name: "vim", Target: "2:9.1.0016-1ubuntu7.12"}, {Name: "nano", Target: "7.2-2ubuntu0.1"},
		{Name: "sudo", Target: "1.9.15p5-3ubuntu5.24.04.2"}, {Name: "gone-package", Target: "1"},
	}
	said := dpkgVouches(real+made, asked)
	for _, name := range []string{"bash", "libc6", "libc6:amd64"} {
		if !said[name].there {
			t.Errorf("%s is installed at its target and was not vouched for: %+v", name, said[name])
		}
	}
	for name, want := range map[string]string{
		"curl": "as half-configured", "vim": "as unpacked", "nano": "no longer has this package installed",
		"sudo": "installed at 1.9.15p5-3ubuntu5, not at 1.9.15p5-3ubuntu5.24.04.2", "gone-package": "no longer has this package installed",
	} {
		if said[name].there || !strings.Contains(said[name].why, want) {
			t.Errorf("%s: %+v, want a reason with %q", name, said[name], want)
		}
	}
	if len(said) != len(asked) {
		t.Errorf("dpkg spoke for %d of %d", len(said), len(asked))
	}
}

// aptMachine answers what a Debian machine would for the one command apt's
// check runs after an install, and names any other it is asked for.
type aptMachine struct {
	status string
	others []string
}

func (m *aptMachine) Run(_ context.Context, name string, _ ...string) (string, error) {
	if name == "dpkg-query" {
		return m.status, nil
	}
	m.others = append(m.others, name)
	return "", errors.New("unexpected command " + name)
}

// aptPrinted is what apt printed in an install of two packages on an Ubuntu
// 24.04 machine in which one package's install script printed a line to
// standard error and ended with 1. From "(Reading database" to the package
// named last it is the last run in testdata/apt-term-log.txt, which is
// apt's own record of what dpkg printed on the terminal apt passes on to
// its standard output. The lines before are what apt's standard output
// began with on that machine, with the names of the packages it listed
// replaced, and the line after is the one line of its standard error.
func aptPrinted(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("testdata/apt-term-log.txt")
	if err != nil {
		t.Fatal(err)
	}
	run := string(raw)
	run = run[strings.LastIndex(run, "\nLog started: ")+1:]
	_, run, _ = strings.Cut(run, "\n")
	run, _, _ = strings.Cut(run, "Log ended: ")
	return "Reading package lists...\nBuilding dependency tree...\nReading state information...\n" +
		"The following packages were automatically installed and are no longer required:\n  libexample1 libexample2\n  linux-example-tools\nUse 'sudo apt autoremove' to remove them.\n" +
		"The following packages will be upgraded:\n  patchbreech-test-broken patchbreech-test-good\n" +
		run + "E: Sub-process /usr/bin/dpkg returned an error code (1)\n"
}

// The reason given for a package has what its script said and dpkg's own
// reason, read from what the install printed, and stays short enough that
// it fits an item's detail after what dpkg's record says of the package.
func TestAptSaysWhatThePackagesScriptSaid(t *testing.T) {
	printed := strings.Join(cleanPrinted("apt", aptPrinted(t)), "\n")
	const words = "patchbreech-test: this install script fails on purpose; post-installation script subprocess returned error exit status 1"
	apt := aptProvider{}
	if got := apt.WordsFor(printed, "patchbreech-test-broken"); got != words {
		t.Errorf("the script said %q, want %q", got, words)
	}
	if got := apt.WordsFor(printed, "patchbreech-test-good"); got != "" {
		t.Errorf("a package that installed is given words: %q", got)
	}
	if got := apt.WordsFor(printed, "patchbreech-test"); got != "" {
		t.Errorf("a name that only begins another's is given its words: %q", got)
	}
	withArch := strings.ReplaceAll(printed, "package patchbreech-test-broken (--configure)", "package patchbreech-test-broken:amd64 (--configure)")
	if got := apt.WordsFor(withArch, "patchbreech-test-broken"); got != words {
		t.Errorf("with the architecture in dpkg's line the script said %q", got)
	}

	// dpkg's record is all the check after an install asks for.
	m := &aptMachine{status: "patchbreech-test-good\t2.0\tinstalled\npatchbreech-test-broken\t2.0\thalf-configured\n"}
	asked := []model.Update{{Name: "patchbreech-test-good", Target: "2.0"}, {Name: "patchbreech-test-broken", Target: "2.0"}}
	said := aptProvider{x: m}.Confirm(context.Background(), asked)
	if !said["patchbreech-test-good"].there {
		t.Errorf("the good one: %+v", said["patchbreech-test-good"])
	}
	why := said["patchbreech-test-broken"].why
	if len(m.others) != 0 {
		t.Errorf("the check also ran %v", m.others)
	}

	// As a job records it, in the 400 characters an item's detail may have:
	// what dpkg has, how apt ended, and what was printed of this package.
	failed := &hostos.RanError{Err: errors.New("apt-get: exit status 100: E: Sub-process /usr/bin/dpkg returned an error code (1)"), How: "apt-get: exit status 100", Printed: aptPrinted(t)}
	detail := installDetail(apt, "patchbreech-test-broken", why, failed)
	for _, want := range []string{"dpkg has this package at 2.0 as half-configured", "dpkg --configure -a", "The install said: apt-get: exit status 100", "Of this update it printed: " + words} {
		if !strings.Contains(detail, want) {
			t.Errorf("the detail lacks %q: %s", want, detail)
		}
	}
	if len(detail) > detailMost {
		t.Errorf("the detail has %d characters", len(detail))
	}
	// A script that printed more than there is room for: the reason is
	// filled to its limit and what is kept is the end.
	long := strings.Replace(aptPrinted(t), "patchbreech-test: this install script fails on purpose", strings.Repeat("a line of the script that goes on and on, past what a reason has room for\n", 3)+"the script's last line, which says why", 1)
	detail = installDetail(apt, "patchbreech-test-broken", why, &hostos.RanError{Err: failed.Err, How: failed.How, Printed: long})
	if len(detail) != detailMost || !strings.Contains(detail, "Of this update it printed: ... ") || !strings.HasSuffix(detail, "the script's last line, which says why; post-installation script subprocess returned error exit status 1") {
		t.Errorf("a long answer was kept as %d characters: %q", len(detail), detail)
	}
}

// The rpm database has no state between unpacked and installed, so a
// package in it at the version asked for is installed. One it no longer
// has, or has at an older version, is not; and with nothing read from the
// database, nothing is said.
func TestRpmVouchesByVersion(t *testing.T) {
	installed := parseRpmInstalled("bash.x86_64 5.1.8-9.el9\nkernel.x86_64 5.14.0-427.el9\nkernel.x86_64 5.14.0-503.el9\nopenssl.x86_64 1:3.0.7-27.el9\n")
	asked := []model.Update{
		{Name: "bash.x86_64", Target: "5.1.8-9.el9"}, {Name: "kernel.x86_64", Target: "5.14.0-503.el9"},
		{Name: "openssl.x86_64", Target: "1:3.2.2-6.el9"}, {Name: "curl.x86_64", Target: "7.76.1-31.el9"},
	}
	said := rpmVouches(installed, asked)
	if !said["bash.x86_64"].there || !said["kernel.x86_64"].there {
		t.Errorf("packages at their target were not vouched for: %+v", said)
	}
	if said["openssl.x86_64"].there || !strings.Contains(said["openssl.x86_64"].why, "installed at 1:3.0.7-27.el9, not at 1:3.2.2-6.el9") {
		t.Errorf("openssl: %+v", said["openssl.x86_64"])
	}
	if said["curl.x86_64"].there || !strings.Contains(said["curl.x86_64"].why, "no longer has this package installed") {
		t.Errorf("curl: %+v", said["curl.x86_64"])
	}
	if got := rpmVouches(map[string]string{}, asked); len(got) != 0 {
		t.Errorf("with nothing read from the database, rpm spoke for %d", len(got))
	}
}

// A container's update is there when a container of that name runs on the
// new image. No container of the name, one that is not running, and one
// still on the old image are each not installed, with which; and an engine
// that did not answer is no ground for a verdict.
func TestContainerVouchesByNameStateAndImage(t *testing.T) {
	running := func(image string, on bool) *Container {
		c := &Container{Name: "/web", Image: image}
		c.State.Running = on
		return c
	}
	const fresh, old = "sha256:aaaaaaaaaaaa1111", "sha256:bbbbbbbbbbbb2222"
	for _, c := range []struct {
		c      *Container
		err    error
		there  bool
		why    string
		speaks bool
	}{
		{running(fresh, true), nil, true, "", true},
		{running(fresh, false), nil, false, "is not running", true},
		{running(old, true), nil, false, "running on image bbbbbbbbbbbb, not on aaaaaaaaaaaa", true},
		{nil, &apiError{Status: 404, Message: "No such container: web"}, false, "no container of this name any more", true},
		{nil, errors.New("the engine did not answer"), false, "", false},
	} {
		v, speaks := containerVouches(c.c, c.err, short(fresh))
		if speaks != c.speaks || v.there != c.there || !strings.Contains(v.why, c.why) {
			t.Errorf("%+v, %v: said %+v, speaks %v", c.c, c.err, v, speaks)
		}
	}
}

// A job's page says in plain words what unconfirmed means and what to do,
// under the update it is said of and under no other, so that nobody has to
// learn the word.
func TestTheJobsPageSaysWhatUnconfirmedMeans(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	now := time.Now()
	tok, _ := s.p.NewEnrollToken()
	id, _, err := s.p.Enroll(tok, "web-01")
	if err != nil {
		t.Fatal(err)
	}
	s.p.mu.Lock()
	j := &Job{ID: "cccc01", Title: "Updates for web-01", When: "now", Created: now, LastRun: now, Runs: 1, Reboot: "never", Select: model.Selection{Mode: "all"}}
	s.p.jobs[j.ID] = j
	s.p.put("jobs", j.ID, j)
	task := &model.Task{ID: "tc0001", JobID: j.ID, JobTitle: j.Title, DeviceID: id, Created: now, NotAfter: now.Add(time.Hour), State: "failed", Finished: now,
		Results: []model.StepResult{{Kind: "apply", Name: "Install updates", Status: "failed", Items: []model.ItemResult{
			{Provider: "apt", Name: "curl", From: "1", To: "2", Status: unconfirmed, Detail: "This update is no longer listed, and that does not show it is installed. The install said: exit status 100"},
			{Provider: "apt", Name: "vim", From: "1", To: "2", Status: "installed"},
		}}}}
	s.p.tasks[task.ID] = task
	s.p.put("tasks", task.ID, task)
	s.p.done()

	_, page := s.account("the-admin", "admin").get("/jobs/cccc01")
	const plain = "Unconfirmed means nothing could tell whether this update is installed. Look on the machine. A check will list the update again if it is still needed."
	if strings.Count(page, plain) != 1 {
		t.Errorf("the page says what unconfirmed means %d time(s), want once", strings.Count(page, plain))
	}
	for _, want := range []string{`<span class="label warn">unconfirmed</span>`, "The install said: exit status 100", `<span class="label ok">installed</span>`} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
}

// A portal counts an unconfirmed update by itself: not among the installed
// and not among the failed.
func TestThePortalCountsAnUnconfirmedUpdateByItself(t *testing.T) {
	p, id, secret := numbersPortal(t)
	today := numberDay(time.Now())
	curl := model.Update{Provider: "apt", Name: "curl", Current: "1", Target: "2"}
	if err := p.Accept(id, secret, &model.Report{Hostname: "web-01", OS: "linux", Arch: "amd64", Agent: "a", Providers: []string{"apt"}, Updates: []model.Update{curl}}); err != nil {
		t.Fatal(err)
	}
	if err := p.SaveJob("ann", &Job{Title: "All", Devices: []string{id}, Select: model.Selection{Mode: "all"}, When: "now", Reboot: "never", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	taken, err := p.Poll(id, secret, model.Caps{Root: true})
	if err != nil || len(taken) != 1 {
		t.Fatalf("no run was handed out: %v", err)
	}
	results := []model.StepResult{{Kind: "update", Status: "failed", Items: []model.ItemResult{
		{Provider: "apt", Name: "curl", From: "1", To: "2", Status: unconfirmed, Detail: "This update is no longer listed."},
		{Provider: "apt", Name: "vim", From: "1", To: "2", Status: "installed"},
	}}}
	if err := p.Finish(id, secret, taken[0].ID, "failed", results); err != nil {
		t.Fatal(err)
	}
	got := fleetNumbers(t, p, today)
	wantNumbers(t, got, map[string]int64{"runs:failed": 1, "installed": 1, "install_unconfirmed": 1})
	var names []string
	for name := range got {
		names = append(names, name)
	}
	sort.Strings(names)
	if got["install_failed"] != 0 {
		t.Errorf("an unconfirmed update was counted as failed: %v", names)
	}
}
