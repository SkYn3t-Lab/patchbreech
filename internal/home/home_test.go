// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package home

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// pretend is a computer with updates that install, but for the ones in fails.
type pretend struct {
	mu       sync.Mutex // a source that is kept or dropped is looked at in the background
	updates  []model.Update
	fails    map[string]string
	ran      [][]string // what each task installed
	young    []string
	scans    int
	during   func(names []string)
	software []model.Package
	stays    map[string]bool // what an uninstaller leaves in place
	asks     map[string]bool // what has an uninstaller that waits for an answer
	asset    *model.Asset    // the system it names, if it names one
}

func (p *pretend) Scan(context.Context) model.Report {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.scans++
	return model.Report{Hostname: "pretend", Updates: slices.Clone(p.updates), Software: slices.Clone(p.software), Asset: p.asset}
}

func (p *pretend) Removable(kind string) bool { return kind == "windows" }

func (p *pretend) Remove(ctx context.Context, r updates.Removal, back bool) (string, error) {
	if p.asks[r.Name] {
		r.Told("desk")
		<-ctx.Done()
		return "", updates.ErrCanceled
	}
	if back {
		p.software = append(p.software, model.Package{Kind: r.Kind, Name: r.Name, ID: r.ID, Version: "2"})
		return "installed", nil
	}
	if p.stays[r.Name] {
		return "the uninstaller said no", nil
	}
	p.software = slices.DeleteFunc(p.software, func(s model.Package) bool { return s.Name == r.Name })
	return "uninstalled", nil
}

func (p *pretend) Rollback(_ context.Context, r updates.Removal) (string, error) {
	for i, s := range p.software {
		if s.ID == r.ID && !p.stays[r.Name] {
			p.software[i].Version = r.Version
			p.updates = append(p.updates, model.Update{Provider: "winget", Name: r.ID, Current: r.Version, Target: s.Version})
			return "installed", nil
		}
	}
	return "the installer said no", errors.New("winget does not have version " + r.Version + " any more")
}

func (p *pretend) Run(_ context.Context, t model.Task) (string, []model.StepResult) {
	if t.Steps[0].Kind == "reboot" {
		return "done", []model.StepResult{{Kind: "reboot", Status: "ok"}}
	}
	sel := t.Steps[0].Select
	p.young = sel.Young
	var names []string
	r := model.StepResult{Kind: "apply", Status: "ok"}
	for _, i := range sel.Items {
		names = append(names, i.Name)
	}
	if p.during != nil {
		p.during(names)
	}
	for _, i := range sel.Items {
		item := model.ItemResult{Provider: i.Provider, Name: i.Name, Status: "installed"}
		if why := p.fails[i.Name]; why != "" {
			item.Status, item.Detail, r.Status, r.Output = "failed", why, "failed", "exit code 32"
		} else {
			p.updates = slices.DeleteFunc(p.updates, func(u model.Update) bool { return u.Name == i.Name && u.Provider == i.Provider })
		}
		r.Items = append(r.Items, item)
	}
	p.ran = append(p.ran, names)
	return "done", []model.StepResult{r}
}

func computer() *pretend {
	return &pretend{fails: map[string]string{}, updates: []model.Update{
		{Provider: "winget", Name: "Notepad++", Current: "8.8", Target: "8.9"},
		{Provider: "winget", Name: "7-Zip", Current: "26.01", Target: "26.02", Security: true, Severity: "important", CVEs: []string{"CVE-2026-1"}},
		{Provider: "windows-update", Name: "Defender", Target: "1"},
		{Provider: "windows-update", Name: "2026-12 Cumulative", Target: "1", Security: true, Severity: "critical"},
		{Provider: "winget", Name: "Held", Target: "2", Blocked: "it is pinned"},
	}}
}

func open(t *testing.T, p *pretend, at string) (*Home, *time.Time) {
	t.Helper()
	now := day(t, at)
	h, err := Open(filepath.Join(t.TempDir(), "home.json"), p, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	h.kept.SetUp = true
	return h, &now
}

func said(p *pretend) string {
	var out []string
	for _, names := range p.ran {
		out = append(out, strings.Join(names, "+"))
	}
	return strings.Join(out, ", ")
}

// Asked for everything, it installs the worst first, what Windows installs
// together together, and nothing that is held back; it says how each ended.
func TestInstallAll(t *testing.T) {
	p := computer()
	h, _ := open(t, p, "2026-12-25 15:40")
	p.fails["Notepad++"] = "a file is in use"
	h.Look(context.Background())
	var keys []string
	for _, u := range h.pending() {
		keys = append(keys, keyOf(u))
	}
	if err := h.Install(context.Background(), append(keys, "winget|Held"), "asked"); err != nil {
		t.Fatal(err)
	}
	if got := said(p); got != "2026-12 Cumulative+Defender, 7-Zip, Notepad++" {
		t.Errorf("it installed %s", got)
	}
	if !h.work.Done || h.work.State["winget|7-Zip"] != "installed" || h.work.State["winget|Notepad++"] != "failed" {
		t.Errorf("the work ended as %+v", h.work)
	}
	if p.scans != 2 {
		t.Errorf("%d scans, want one before and one after", p.scans)
	}
	last := h.kept.History[len(h.kept.History)-1]
	if len(h.kept.History) != 4 || last.Name != "Notepad++" || last.Detail != "a file is in use" || last.Output != "exit code 32" || last.From != "8.8" || last.To != "8.9" {
		t.Errorf("the history has %d entries, the last %+v", len(h.kept.History), last)
	}
	// It is all there after a restart.
	again, err := Open(h.file, p, h.now)
	if err != nil || len(again.kept.History) != 4 {
		t.Errorf("after a restart: %v, %d entries", err, len(again.kept.History))
	}
}

// One update alone: what is left out is named, so that it is not brought in
// along with it.
func TestInstallOneNamesTheRest(t *testing.T) {
	p := computer()
	h, _ := open(t, p, "2026-12-25 15:40")
	h.Look(context.Background())
	if err := h.Install(context.Background(), []string{"winget|7-Zip"}, "asked"); err != nil {
		t.Fatal(err)
	}
	if said(p) != "7-Zip" || !slices.Equal(p.young, []string{"winget|Notepad++", "winget|Held"}) {
		t.Errorf("it installed %s and left %v", said(p), p.young)
	}
	if err := h.Install(context.Background(), []string{"winget|7-Zip"}, "asked"); err == nil {
		t.Error("an update that is installed was installed again")
	}
}

// Windows offers what it has installed until the restart that finishes it. It
// is neither installed again nor offered, whatever the schedule says.
func TestWhatWaitsForARestartIsNotInstalledAgain(t *testing.T) {
	p := computer()
	h, _ := open(t, p, "2026-12-25 15:40")
	h.kept.Schedule.Mode = "now"
	for i := range p.updates {
		if p.updates[i].Provider == "windows-update" {
			p.updates[i].Restart = "pending"
		}
	}
	h.Tick(context.Background())
	if got := said(p); strings.Contains(got, "2026-12 Cumulative") || strings.Contains(got, "Defender") || !strings.Contains(got, "7-Zip") {
		t.Errorf("it installed %s", got)
	}
	for _, w := range h.State().Updates {
		if w.Provider == "windows-update" && w.Blocked != restartFinishes {
			t.Errorf("%s is shown as %+v", w.Name, w)
		}
	}
	if err := h.Install(context.Background(), []string{"windows-update|Defender"}, "asked"); err == nil {
		t.Error("it was installed again when asked for by name")
	}
}

// Stopped, it finishes the update it is at and leaves the rest.
func TestStop(t *testing.T) {
	p := computer()
	h, _ := open(t, p, "2026-12-25 15:40")
	h.Look(context.Background())
	p.during = func([]string) { h.Stop() }
	h.Install(context.Background(), []string{"winget|7-Zip", "winget|Notepad++"}, "asked")
	if said(p) != "7-Zip" || h.work.State["winget|Notepad++"] != "pending" || !h.work.Done {
		t.Errorf("it installed %s: %+v", said(p), h.work)
	}
}

// Excluded and skipped updates are not offered; the version after a skipped
// one is.
func TestExcludedAndSkipped(t *testing.T) {
	p := computer()
	h, _ := open(t, p, "2026-12-25 15:40")
	h.Look(context.Background())
	if err := h.SetPolicy("winget|7-Zip", Excluded); err != nil {
		t.Fatal(err)
	}
	if err := h.Skip("winget|Notepad++"); err != nil {
		t.Fatal(err)
	}
	if n := len(h.pending()); n != 2 {
		t.Errorf("%d updates are offered, want the two of Windows", n)
	}
	p.updates[0].Target = "9.0"
	h.Look(context.Background())
	if n := len(h.pending()); n != 3 {
		t.Errorf("%d updates are offered after a newer version came", n)
	}
	if h.SetPolicy("winget|7-Zip", "perhaps") == nil || h.Skip("winget|Nothing") == nil {
		t.Error("a policy or an update that does not exist was taken")
	}
}

// Unattended: security updates at once, the rest on its day, nothing that is
// set to manual, nothing twice after it failed, and nothing before setup.
func TestUnattended(t *testing.T) {
	p := computer()
	h, now := open(t, p, "2026-12-25 15:40")
	h.kept.SetUp = false
	h.Tick(context.Background())
	if len(p.ran) != 0 {
		t.Fatalf("before setup it installed %s", said(p))
	}
	h.kept.SetUp = true
	if err := h.SetPolicy("windows-update|Defender", Manual); err != nil {
		t.Fatal(err)
	}
	p.fails["7-Zip"] = "no"
	h.Tick(context.Background())
	if got := said(p); got != "2026-12 Cumulative, 7-Zip" {
		t.Errorf("on Friday it installed %s, want the security updates", got)
	}
	h.Tick(context.Background())
	if len(p.ran) != 2 {
		t.Errorf("what had failed was tried again at once: %s", said(p))
	}
	*now = day(t, "2026-12-27 03:01")
	h.Tick(context.Background())
	if got := said(p); got != "2026-12 Cumulative, 7-Zip, Notepad++" {
		t.Errorf("by Sunday it had installed %s", got)
	}
	if e := h.kept.History; e[0].Why != "security" || e[len(e)-1].Why != "schedule" {
		t.Errorf("the reasons are %s and %s", e[0].Why, e[len(e)-1].Why)
	}
	p.updates = append(p.updates, model.Update{Provider: "winget", Name: "New", Target: "2"})
	*now = day(t, "2026-12-27 04:00")
	h.Look(context.Background())
	h.Tick(context.Background())
	if len(p.ran) != 3 {
		t.Errorf("a second run began in the same window: %s", said(p))
	}
}

// A new schedule starts from the moment it is set, and one that is no
// schedule changes nothing.
func TestSetSchedule(t *testing.T) {
	p := computer()
	h, _ := open(t, p, "2026-12-27 04:00")
	h.kept.Ran = day(t, "2026-12-20 03:00")
	s := h.kept.Schedule
	s.Security = "plan"
	if err := h.SetSchedule(s); err != nil {
		t.Fatal(err)
	}
	h.Tick(context.Background())
	if len(p.ran) != 0 {
		t.Errorf("setting a schedule in its own window began a run: %s", said(p))
	}
	s.Days = nil
	if h.SetSchedule(s) == nil || len(h.kept.Schedule.Days) != 1 {
		t.Error("a schedule without a day was taken")
	}
}

// Security updates alone, on a day of their own: nothing before it, only
// they on it, and only once.
func TestSecurityUpdatesAloneAreInstalledOnTheirDay(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC) // a Friday
	m := computer()
	h, err := Open(filepath.Join(t.TempDir(), "home.json"), m, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	p := Standard(now)
	p.Mode, p.Security, p.Days, p.From, p.Until = "safe", "plan", []int{6}, "03:00", "06:00"
	if err := h.SetSchedule(p); err != nil {
		t.Fatal(err)
	}
	if err := h.SetUp(); err != nil {
		t.Fatal(err)
	}
	h.Tick(context.Background())
	if len(m.ran) != 0 {
		t.Fatalf("installed before its day: %v", m.ran)
	}
	now = time.Date(2026, 12, 26, 3, 5, 0, 0, time.UTC)
	h.Tick(context.Background())
	names := slices.Concat(m.ran...)
	if !slices.Contains(names, "7-Zip") || slices.Contains(names, "Notepad++") {
		t.Errorf("installed on its day: %v", names)
	}
	before := len(m.ran)
	now = now.Add(time.Minute)
	h.Tick(context.Background())
	if len(m.ran) != before {
		t.Errorf("installed twice: %v", m.ran)
	}
}

func TestTheInstallerIsQuotedOnce(t *testing.T) {
	const output = "winget: the install failed (winget.exe: exit status 0x8a15008e). It printed, at the end:\nPlease uninstall the package first.\n"
	for _, c := range [][3]string{
		{"Uninstall it first. The install said: winget.exe: exit status 0x8a15008e. It printed, at the end: ... the package first.", output, "Uninstall it first."},
		{"The install said: winget.exe: exit status 0x8a15008e. Of this update it printed: no", output, ""},
		{"The install said: winget.exe: exit status 1", output, "The install said: winget.exe: exit status 1"},
		{"It is still offered.", output, "It is still offered."},
		{"The install said: winget.exe: exit status 1", "", "The install said: winget.exe: exit status 1"},
	} {
		if got := once(c[0], c[1]); got != c[2] {
			t.Errorf("%q became %q, want %q", c[0], got, c[2])
		}
	}
}
