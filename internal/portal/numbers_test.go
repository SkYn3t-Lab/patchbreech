// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// numbersPortal is a portal over files with one enrolled device.
func numbersPortal(t *testing.T) (p *Portal, id, secret string) {
	t.Helper()
	dir := t.TempDir()
	files, err := openFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p, err = openPortal(dir, files); err != nil {
		t.Fatal(err)
	}
	token, err := p.NewEnrollToken()
	if err != nil {
		t.Fatal(err)
	}
	if id, secret, err = p.Enroll(token, "web-01"); err != nil {
		t.Fatal(err)
	}
	return p, id, secret
}

// fleetNumbers are the fleet's numbers of one day, by name.
func fleetNumbers(t *testing.T, p *Portal, day string) map[string]int64 {
	t.Helper()
	rows, err := p.store.numbers(day, day, false)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]int64{}
	for _, r := range rows {
		if r.Scope != "" || r.Day != day {
			t.Errorf("asked for the fleet on %s and was given %+v", day, r)
		}
		out[r.Name] = r.Value
	}
	return out
}

// wantNumbers holds a day's numbers to exactly what is expected: nothing
// missing, nothing more.
func wantNumbers(t *testing.T, got, want map[string]int64) {
	t.Helper()
	for name, v := range want {
		if got[name] != v {
			t.Errorf("%s is %d, want %d", name, got[name], v)
		}
	}
	for name, v := range got {
		if _, ok := want[name]; !ok {
			t.Errorf("%s is %d and was not expected at all", name, v)
		}
	}
}

func TestWaitBucket(t *testing.T) {
	for days, want := range map[int]int{0: 1, 1: 1, 2: 3, 3: 3, 4: 7, 7: 7, 8: 14, 14: 14, 15: 30, 30: 30, 31: 90, 90: 90, 91: 0, 4000: 0} {
		if got := waitBucket(days); got != want {
			t.Errorf("a wait of %d days is counted under %d, want %d", days, got, want)
		}
	}
}

func TestRatingOf(t *testing.T) {
	for want, u := range map[string]model.Update{
		"other":     {Severity: "critical"},
		"critical":  {Security: true, Severity: "critical"},
		"important": {Security: true, Severity: "important"},
		"moderate":  {Security: true, Severity: "moderate"},
		"low":       {Security: true, Severity: "low"},
		"unrated":   {Security: true},
	} {
		if got := ratingOf(u); got != want {
			t.Errorf("%+v is counted as %q, want %q", u, got, want)
		}
	}
	if got := ratingOf(model.Update{Security: true, Severity: "odd"}); got != "unrated" {
		t.Errorf("a rating nobody knows is counted as %q, want unrated", got)
	}
}

// TestLeftCountsWhatIsGone gives the counting a list as it was and as it
// is, and holds it to counting only what is in the new list under no
// version: once each, by its class and by how long its earliest version
// had waited.
func TestLeftCountsWhatIsGone(t *testing.T) {
	p, _, _ := numbersPortal(t)
	now := time.Date(2026, 10, 8, 12, 0, 0, 0, time.Local)
	ago := func(days int) time.Time { return now.Add(-time.Duration(days) * 24 * time.Hour) }
	was := []model.Update{
		{Provider: "apt", Name: "openssl", Target: "2", Security: true, Severity: "critical"}, // gone after 2 days
		{Provider: "apt", Name: "curl", Target: "2", Security: true, Severity: "critical"},    // gone after 10 days
		{Provider: "apt", Name: "curl", Target: "3", Security: true, Severity: "critical"},    // the same update, a later version
		{Provider: "apt", Name: "vim", Target: "2"},                                           // gone after 100 days
		{Provider: "apt", Name: "bash", Target: "2", Security: true},                          // still pending, its version moved on
		{Provider: "apt", Name: "held", Target: "2", Blocked: "held"},                         // was never installable
		{Provider: "apt", Name: "unseen", Target: "2"},                                        // nobody knows since when
		{Provider: "snap", Name: "curl", Target: "2", Security: true, Severity: "low"},        // another provider's, still pending
		{Provider: "apt", Name: "nano", Target: "2", Security: true, Severity: "low"},         // gone the day it came
		{Provider: "apt", Name: "sudo", Target: "2", Security: true, Severity: "important"},   // gone after 7 days
		{Provider: "apt", Name: "notarget", Security: true, Severity: "critical"},             // not an update to install
	}
	seen := map[string]time.Time{}
	for u, days := range map[int]int{0: 2, 1: 10, 2: 4, 3: 100, 4: 30, 5: 30, 7: 5, 8: 0, 9: 7, 10: 9} {
		seen[seenKey(was[u])] = ago(days)
	}
	is := []model.Update{
		{Provider: "apt", Name: "bash", Target: "3", Security: true},
		{Provider: "snap", Name: "curl", Target: "2", Security: true, Severity: "low"},
	}
	p.mu.Lock()
	p.left(now, was, seen, is)
	p.done()
	wantNumbers(t, fleetNumbers(t, p, "2026-10-08"), map[string]int64{
		"left:critical:3":        1, // openssl
		"left:critical:14":       1, // curl, by its earliest version
		"left:other:0":           1, // vim
		"left:low:1":             1, // nano
		"left:important:7":       1, // sudo
		"left_days:critical":     12,
		"left_days:other":        100,
		"left_days:low":          0,
		"left_days:important":    7,
		"left_longest:critical":  10,
		"left_longest:other":     100,
		"left_longest:low":       0,
		"left_longest:important": 7,
	})

	// A second device's list the same day adds to the counts, and the
	// longest wait is kept as the greatest.
	p.mu.Lock()
	p.left(now, []model.Update{{Provider: "apt", Name: "zlib", Target: "2", Security: true, Severity: "critical"}}, map[string]time.Time{"apt|zlib|2": ago(3)}, nil)
	p.done()
	got := fleetNumbers(t, p, "2026-10-08")
	if got["left:critical:3"] != 2 || got["left_days:critical"] != 15 || got["left_longest:critical"] != 10 {
		t.Errorf("after a second list: %d left within three days, %d days in all, longest %d; want 2, 15, 10", got["left:critical:3"], got["left_days:critical"], got["left_longest:critical"])
	}

	// Nothing gone writes nothing.
	p.mu.Lock()
	p.left(now.Add(24*time.Hour), is, map[string]time.Time{"apt|bash|3": now}, is)
	p.done()
	if got := fleetNumbers(t, p, "2026-10-09"); len(got) != 0 {
		t.Errorf("a list nothing left wrote %v", got)
	}
}

// TestReportsAndRunsAreCounted takes a device through what a day holds: a
// report with updates pending, a run that installs, and a report without
// them.
func TestReportsAndRunsAreCounted(t *testing.T) {
	p, id, secret := numbersPortal(t)
	today := numberDay(time.Now())
	report := func(updates ...model.Update) *model.Report {
		return &model.Report{Hostname: "web-01", OS: "linux", Arch: "amd64", Agent: "a", Providers: []string{"apt"}, Updates: updates}
	}
	curl := model.Update{Provider: "apt", Name: "curl", Current: "1", Target: "2", Security: true, Severity: "important"}
	vim := model.Update{Provider: "apt", Name: "vim", Current: "1", Target: "2"}
	if err := p.Accept(id, secret, report(curl, vim)); err != nil {
		t.Fatal(err)
	}
	if got := fleetNumbers(t, p, today); len(got) != 0 {
		t.Errorf("a first report, which nothing left, wrote %v", got)
	}
	if err := p.SaveJob("ann", &Job{Title: "All", Devices: []string{id}, Select: model.Selection{Mode: "all"}, When: "now", Reboot: "never", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	taken, err := p.Poll(id, secret, model.Caps{Root: true})
	if err != nil || len(taken) != 1 {
		t.Fatalf("no run was handed out: %v", err)
	}
	results := []model.StepResult{
		{Kind: "update", Status: "failed", Items: []model.ItemResult{
			{Provider: "apt", Name: "curl", From: "1", To: "2", Status: "installed"},
			{Provider: "apt", Name: "vim", From: "1", To: "2", Status: "failed"},
		}},
		{Kind: "reboot", Status: "ok", Output: "The device restarts in one minute"},
	}
	if err := p.Finish(id, secret, taken[0].ID, "failed", results); err != nil {
		t.Fatal(err)
	}
	wantNumbers(t, fleetNumbers(t, p, today), map[string]int64{"runs:failed": 1, "installed": 1, "install_failed": 1, "restarts": 1})

	// The fix is installed: the next report has it no more.
	if err := p.Accept(id, secret, report(vim)); err != nil {
		t.Fatal(err)
	}
	wantNumbers(t, fleetNumbers(t, p, today), map[string]int64{
		"runs:failed": 1, "installed": 1, "install_failed": 1, "restarts": 1,
		"left:important:1": 1, "left_days:important": 0, "left_longest:important": 0,
	})
	// The same list again: nothing more has left.
	if err := p.Accept(id, secret, report(vim)); err != nil {
		t.Fatal(err)
	}
	if got := fleetNumbers(t, p, today)["left:important:1"]; got != 1 {
		t.Errorf("an update that left once is counted %d times", got)
	}
}

// TestGaugesSayHowThingsStand counts a small fleet: for all of it, and for
// each tag of a group.
func TestGaugesSayHowThingsStand(t *testing.T) {
	p, first, secret := numbersPortal(t)
	enroll := func(name string) (string, string) {
		token, err := p.NewEnrollToken()
		if err != nil {
			t.Fatal(err)
		}
		id, secret, err := p.Enroll(token, name)
		if err != nil {
			t.Fatal(err)
		}
		return id, secret
	}
	second, secret2 := enroll("web-02")
	third, secret3 := enroll("db-01")
	enroll("never-reported")
	report := func(updates ...model.Update) *model.Report {
		return &model.Report{Hostname: "h", OS: "linux", Arch: "amd64", Agent: "a", Providers: []string{"apt"}, Updates: updates}
	}
	for _, r := range []struct {
		id, secret string
		r          *model.Report
	}{
		{first, secret, report()},
		{second, secret2, report(model.Update{Provider: "apt", Name: "vim", Current: "1", Target: "2"})},
		{third, secret3, report(model.Update{Provider: "apt", Name: "curl", Current: "1", Target: "2", Security: true}, model.Update{Provider: "apt", Name: "vim", Current: "1", Target: "2"})},
	} {
		if err := p.Accept(r.id, r.secret, r.r); err != nil {
			t.Fatal(err)
		}
	}
	for _, tag := range []string{"site:north", "site:south", "plain"} {
		if err := p.SaveTag("ann", Tag{Name: tag}); err != nil {
			t.Fatal(err)
		}
	}
	for tag, ids := range map[string][]string{"site:north": {first, second}, "site:south": {third}, "plain": {first, second, third}} {
		if _, err := p.TagDevices("ann", ids, tag, true); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	got := map[string]int64{}
	for _, r := range gauges(p.Devices(), p.vulnTotals(), now) {
		if r.Day != numberDay(now) {
			t.Errorf("%+v is not of today", r)
		}
		got[r.Scope+" "+r.Name] = r.Value
	}
	for name, want := range map[string]int64{
		" devices": 4, " reporting": 3, " current": 1, " secure": 2, " restart": 0, " silent": 0,
		" updates": 3, " security_updates": 1, " vulns": 0, " vuln_devices": 0,
		"tag:site:north devices": 2, "tag:site:north current": 1, "tag:site:north secure": 2,
		"tag:site:south devices": 1, "tag:site:south current": 0, "tag:site:south secure": 0,
	} {
		if v, ok := got[name]; !ok && want != 0 || v != want {
			t.Errorf("%q is %d, want %d", name, v, want)
		}
	}
	for name := range got {
		if len(name) > 9 && name[:9] == "tag:plain" {
			t.Errorf("a tag of no group is counted by day: %q", name)
		}
	}
}

// TestGaugesAreWrittenThroughTheDay holds the writing to its pace: at
// once, not again within a quarter of an hour, again after it, and at once
// on a new day whatever the hour.
func TestGaugesAreWrittenThroughTheDay(t *testing.T) {
	p, id, secret := numbersPortal(t)
	if err := p.Accept(id, secret, &model.Report{Hostname: "h", OS: "linux", Arch: "amd64", Agent: "a", Providers: []string{"apt"}}); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 10, 8, 23, 50, 0, 0, time.Local)
	if !p.recordGauges(at) {
		t.Fatal("a portal that had written nothing did not write how things stand")
	}
	if got := fleetNumbers(t, p, "2026-10-08"); got["devices"] != 1 || got["current"] != 1 {
		t.Errorf("the day holds %v, want one device, current", got)
	}
	if p.recordGauges(at.Add(5 * time.Minute)) {
		t.Error("written again five minutes later")
	}
	if !p.recordGauges(at.Add(11 * time.Minute)) {
		t.Error("not written on a new day, eleven minutes after the last time")
	}
	if got := fleetNumbers(t, p, "2026-10-09"); got["devices"] != 1 {
		t.Errorf("the new day holds %v", got)
	}
	// A number that has come to nought is written as nought, and a tag
	// that has lost its last device is there no more: neither is left
	// standing as it was written earlier in the day.
	p.store.noteNumbers(numberOp{numberSet, []dayNumber{{"2026-10-09", "", "restart", 3}, {"2026-10-09", "", "installed", 4}, {"2026-10-09", "tag:site:gone", "devices", 2}, {"2026-10-08", "tag:site:gone", "devices", 2}}})
	if !p.recordGauges(at.Add(11*time.Minute + gaugeEvery)) {
		t.Error("not written again a quarter of an hour later")
	}
	got := fleetNumbers(t, p, "2026-10-09")
	if v, ok := got["restart"]; !ok || v != 0 || got["installed"] != 4 {
		t.Errorf("after things changed the day holds restart %d (there: %v) and installed %d, want nought, there, and 4", v, ok, got["installed"])
	}
	rows, _ := p.store.numbers("2026-10-08", "2026-10-09", true)
	tags := map[string]bool{}
	for _, r := range rows {
		if r.Scope != "" {
			tags[r.Day+" "+r.Scope] = true
		}
	}
	if tags["2026-10-09 tag:site:gone"] || !tags["2026-10-08 tag:site:gone"] {
		t.Errorf("the tags kept: %v; want the one gone from the day written, and left on the day before", tags)
	}
}

// TestNumbersAreWrittenWithTheirChange holds what a day's numbers say
// happened to what was saved: a run whose result could not be saved is not
// counted, and is counted once when its device sends the result again; and
// how things stand, when it could not be written, is written at the next
// asking and not a quarter of an hour later.
func TestNumbersAreWrittenWithTheirChange(t *testing.T) {
	defer logs.Reset()
	p, st := brittlePortal(t)
	token, err := p.NewEnrollToken()
	if err != nil {
		t.Fatal(err)
	}
	id, secret, err := p.Enroll(token, "web-01")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Accept(id, secret, &model.Report{Hostname: "web-01", OS: "linux", Providers: []string{"apt"},
		Updates: []model.Update{{Provider: "apt", Name: "curl", Current: "1", Target: "2"}}}); err != nil {
		t.Fatal(err)
	}
	if err := p.SaveJob("ann", &Job{Title: "All", Devices: []string{id}, Select: model.Selection{Mode: "all"}, When: "now", Reboot: "never", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	taken, err := p.Poll(id, secret, model.Caps{Root: true})
	if err != nil || len(taken) != 1 {
		t.Fatalf("no run was handed out: %v", err)
	}
	today := numberDay(time.Now())
	results := []model.StepResult{{Kind: "update", Status: "ok", Items: []model.ItemResult{{Provider: "apt", Name: "curl", From: "1", To: "2", Status: "installed"}}}}

	st.set(true)
	if p.saved(func() { p.Finish(id, secret, taken[0].ID, "done", results) }) {
		t.Fatal("a result was taken by a store that is away")
	}
	if got := fleetNumbers(t, p, today); len(got) != 0 {
		t.Errorf("a result that was not saved is counted: %v", got)
	}
	at := time.Now()
	if p.recordGauges(at) {
		t.Error("how things stand was said to be written by a store that is away")
	}
	st.set(false)
	mended(t, p, st)
	if err := p.Finish(id, secret, taken[0].ID, "done", results); err != nil {
		t.Fatal(err)
	}
	wantNumbers(t, fleetNumbers(t, p, today), map[string]int64{"runs:done": 1, "installed": 1})
	if !p.recordGauges(at.Add(time.Second)) {
		t.Error("how things stand, which could not be written a second ago, was left for later")
	}
	if got := fleetNumbers(t, p, today); got["devices"] != 1 || got["runs:done"] != 1 {
		t.Errorf("the day holds %v", got)
	}
}
