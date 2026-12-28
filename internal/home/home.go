// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package home

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// Machine is the computer this looks after. The program gives the real one,
// which is the agent's own scan and its own way of installing; a test gives
// one that is made up.
type Machine interface {
	Scan(ctx context.Context) model.Report
	Run(ctx context.Context, t model.Task) (string, []model.StepResult)
	// Removable says whether programs of a kind can be uninstalled here.
	Removable(kind string) bool
	// Remove uninstalls a program, or with back installs it anew, and
	// returns what was printed.
	Remove(ctx context.Context, r updates.Removal, back bool) (string, error)
	Rollback(ctx context.Context, r updates.Removal) (string, error)
}

// How a program is updated. A program nobody chose anything for is Automatic,
// and drivers and firmware are Manual until somebody says otherwise.
const (
	Automatic = "automatic"
	Manual    = "manual"
	Excluded  = "excluded"
)

const (
	lookEvery   = 6 * time.Hour
	historyMost = 2000
)

// Entry is one line of the history.
type Entry struct {
	At       time.Time `json:"at"`
	Run      string    `json:"run"` // the entries of one installation share it
	Why      string    `json:"why"` // "asked", "once", "schedule" or "security"
	Provider string    `json:"provider"`
	Name     string    `json:"name"`
	Title    string    `json:"title"` // as the page called it
	From     string    `json:"from,omitempty"`
	To       string    `json:"to,omitempty"`
	Status   string    `json:"status"` // as model.ItemResult has it
	Detail   string    `json:"detail,omitempty"`
	Output   string    `json:"output,omitempty"` // of the step, when something failed
	Security bool      `json:"security,omitempty"`
	CVEs     int       `json:"cves,omitempty"`
	For      string    `json:"for,omitempty"` // the account the program was installed for, if for one alone
}

// kept is what is written down: what the owner chose, and what was done.
type kept struct {
	Schedule Schedule          `json:"schedule"`
	Policy   map[string]string `json:"policy"`
	Skipped  map[string]string `json:"skipped"` // the version that is passed over
	SetUp    bool              `json:"set_up"`
	Ran      time.Time         `json:"ran"`      // when the last planned run began
	RanSafe  time.Time         `json:"ran_safe"` // the same for security updates alone
	History  []Entry           `json:"history"`
	Tried    map[string]string `json:"tried"`          // the version that failed unattended, not tried again by itself
	Once     *Once             `json:"once,omitempty"` // an installation at one time of one's choosing
	Tell     string            `json:"tell,omitempty"` // when a notification is shown; none kept is "action"
	Owed     bool              `json:"owed,omitempty"` // a planned run was due and waits for the end of something
	Sources  []Followed        `json:"sources,omitempty"`
	Left     []Left            `json:"left,omitempty"` // what uninstalled programs left behind
}

// Home looks after this computer.
type Home struct {
	machine Machine
	file    string
	now     func() time.Time
	up      time.Time

	mu      sync.Mutex
	kept    kept
	report  *model.Report
	looked  time.Time
	looking bool
	work    *Work
	begun   bool // somebody asked for an installation that has not ended
	// removing is the program that is being uninstalled or installed anew.
	removing string
	removal  *Removal
	callOff  context.CancelFunc // ends what removal is about
	// engaged is what the icon said the person is in the middle of, strains
	// what the machine is under, and waits what a run waits for now.
	engaged, strains []string
	engagedAt        time.Time
	waits            string

	// one is held while the machine is scanned or changed: one at a time.
	one sync.Mutex
}

// Work is an installation that is going on, or the last one there was.
type Work struct {
	Keys  []string          `json:"keys"`
	Of    []Waiting         `json:"of"`    // the updates themselves, which a scan afterward no longer finds
	State map[string]string `json:"state"` // "pending", "installing", or how it ended
	Why   map[string]string `json:"why"`   // of those that were not installed
	Done  bool              `json:"done"`
	Ended time.Time         `json:"ended,omitzero"`
	stop  bool
}

// Key names an update, and the program it is for.
func Key(provider, name string) string { return provider + "|" + name }

func keyOf(u model.Update) string { return Key(u.Provider, u.Name) }

// Open reads what is written down in a file, or begins with nothing. A file
// that cannot be read is an error: what somebody chose must not be replaced
// by what is usual.
func Open(file string, m Machine, now func() time.Time) (*Home, error) {
	h := &Home{machine: m, file: file, now: now, up: now()}
	b, err := os.ReadFile(file)
	switch {
	case errors.Is(err, os.ErrNotExist):
		h.kept.Schedule = Standard(h.up)
		h.kept.Ran, h.kept.RanSafe = h.up, h.up
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(b, &h.kept); err != nil {
			return nil, errors.New("The file " + file + " cannot be read: " + err.Error())
		}
		if h.kept.Schedule.Hold == nil { // written before there was such a choice
			h.kept.Schedule.Hold = slices.Clone(everyHold)
		}
	}
	for _, m := range []*map[string]string{&h.kept.Policy, &h.kept.Skipped, &h.kept.Tried} {
		if *m == nil {
			*m = map[string]string{}
		}
	}
	h.follow()
	return h, nil
}

// save writes everything down, beside the old file first. The caller holds mu.
func (h *Home) save() error {
	b, err := json.MarshalIndent(h.kept, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(h.file), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(h.file+".new", b, 0o600); err != nil {
		return err
	}
	return os.Rename(h.file+".new", h.file)
}

// change alters what is kept and writes it down, or leaves both as they were.
func (h *Home) change(alter func(k *kept) error) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	before, err := json.Marshal(h.kept)
	if err != nil {
		return err
	}
	if err = alter(&h.kept); err == nil {
		err = h.save()
	}
	if err != nil {
		h.kept = kept{}
		json.Unmarshal(before, &h.kept)
	}
	return err
}

// Look scans the computer.
func (h *Home) Look(ctx context.Context) {
	h.one.Lock()
	defer h.one.Unlock()
	h.look(ctx)
}

// restartFinishes is said of an update that is installed but for a restart.
const restartFinishes = "It is installed. A restart of the computer finishes it."

func (h *Home) look(ctx context.Context) {
	h.mu.Lock()
	h.looking = true
	h.mu.Unlock()
	r := h.machine.Scan(ctx)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.looking = false
	if ctx.Err() != nil {
		return
	}
	// Windows goes on offering what it has installed until the restart that
	// finishes it. That is nothing to install, or it would be again and again.
	for i, u := range r.Updates {
		if u.Restart == "pending" && u.Blocked == "" {
			r.Updates[i].Blocked = restartFinishes
		}
	}
	h.report, h.looked = &r, h.now()
	logs.Logf("info", "This computer was checked for updates", "updates", len(r.Updates), "problems", len(r.Errors))
}

// policy is how a program is updated. The caller holds mu.
func (h *Home) policy(provider, name string) string {
	if provider == "winget-user" {
		provider = "winget" // the same program, installed for one person
	}
	if way := h.kept.Policy[Key(provider, name)]; way != "" {
		return way
	}
	if model.OnlyWhenNamed[provider] {
		return Manual
	}
	return Automatic
}

// pending is what can be installed: neither excluded nor skipped, and not
// held back by something else. The caller holds mu.
func (h *Home) pending() []model.Update {
	var out []model.Update
	if h.report == nil {
		return nil
	}
	for _, u := range h.report.Updates {
		if u.Unfinished || u.Target == "" || u.Blocked != "" || h.policy(u.Provider, u.Name) == Excluded || h.kept.Skipped[keyOf(u)] == u.Target {
			continue
		}
		out = append(out, u)
	}
	return out
}

// SetPolicy decides how a program is updated from now on.
func (h *Home) SetPolicy(key, way string) error {
	if !slices.Contains([]string{Automatic, Manual, Excluded}, way) || !strings.Contains(key, "|") {
		return errors.New("There is no such way to update a program.")
	}
	return h.change(func(k *kept) error { k.Policy[key] = way; delete(k.Tried, key); return nil })
}

// Skip passes one version over. The next one is offered again.
func (h *Home) Skip(key string) error {
	h.mu.Lock()
	version := ""
	for _, u := range h.pending() {
		if keyOf(u) == key {
			version = u.Target
		}
	}
	h.mu.Unlock()
	if version == "" {
		return errors.New("There is no update of that name.")
	}
	return h.change(func(k *kept) error { k.Skipped[key] = version; return nil })
}

// Unskip has a version that was passed over offered again.
func (h *Home) Unskip(key string) error {
	h.mu.Lock()
	_, skipped := h.kept.Skipped[key]
	h.mu.Unlock()
	if !skipped {
		return errors.New("No version of that update is skipped.")
	}
	return h.change(func(k *kept) error { delete(k.Skipped, key); return nil })
}

// SetSchedule takes a new schedule. A start that passed before it was set is
// not made up for.
func (h *Home) SetSchedule(p Schedule) error {
	if p.Hold == nil {
		p.Hold = slices.Clone(everyHold)
	}
	if err := p.Check(); err != nil {
		return err
	}
	now := h.now()
	return h.change(func(k *kept) error {
		if p.Every != "two" || k.Schedule.Every != "two" || k.Schedule.Since.IsZero() {
			p.Since = now
		} else {
			p.Since = k.Schedule.Since
		}
		k.Schedule, k.Ran, k.RanSafe, k.Owed = p, now, now, false
		return nil
	})
}

// together are the kinds that install what is asked for in one go: one
// transaction, or one session with Windows Update. Any other kind is given
// one update at a time, so that the page can say which it is at and somebody
// can stop between two.
var together = map[string]bool{"apt": true, "dnf": true, "yum": true, "zypper": true, "pacman": true, "apk": true, "opkg": true, "pkg": true, "freebsd-update": true, "syspatch": true, "openbsd-pkg": true, "pkgin": true, "xbps": true, "portage": true, "slackpkg": true, "opnsense": true, "pfsense": true, "truenas": true, "nixos": true, "guix-system": true, "ips": true, "windows-update": true, model.WindowsDriverKind: true, model.WindowsOptionalKind: true, "softwareupdate": true}

// batches puts the chosen updates in the order they are installed in: the
// worst first, of equals the likeliest to be attacked, and what is installed
// together, together.
func batches(chosen []model.Update) [][]model.Update {
	chosen = slices.Clone(chosen)
	slices.SortStableFunc(chosen, func(a, b model.Update) int {
		return cmp.Or(Grade(b)-Grade(a), cmp.Compare(b.Likelihood, a.Likelihood))
	})
	var out [][]model.Update
	at := map[string]int{}
	for _, u := range chosen {
		if i, there := at[u.Provider]; there && together[u.Provider] {
			out[i] = append(out[i], u)
			continue
		}
		at[u.Provider] = len(out)
		out = append(out, []model.Update{u})
	}
	return out
}

// Grade is how serious an update is: 3 for a severity of critical or a
// vulnerability that attackers are known to use, 2 for any other security
// update, 1 for the rest.
func Grade(u model.Update) int {
	switch {
	case u.Security && u.Severity == "critical", len(u.Exploited) > 0:
		return 3
	case u.Security:
		return 2
	}
	return 1
}

// joiner is a machine that says what else installing some updates installs.
type joiner interface {
	Together(ctx context.Context, chosen []model.Update) (names map[string][]string, whole map[string]bool)
}

// withOthers adds to the updates that are named those that wait as well and
// that they cannot be installed without, as a library and the program made of
// the same source are. One that somebody excluded, or keeps for themselves
// when nobody was asked, is not added: what needs it is left then, and says so.
func (h *Home) withOthers(ctx context.Context, keys []string, why string) []string {
	m, joins := h.machine.(joiner)
	if !joins {
		return keys
	}
	h.mu.Lock()
	waiting := h.pending()
	h.mu.Unlock()
	var chosen []model.Update
	for _, u := range waiting {
		if slices.Contains(keys, keyOf(u)) {
			chosen = append(chosen, u)
		}
	}
	names, whole := m.Together(ctx, chosen)
	keys = slices.Clone(keys)
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, u := range waiting {
		needed := whole[u.Provider] || slices.Contains(names[u.Provider], u.Name)
		ours := why == "asked" || why == "once" || h.policy(u.Provider, u.Name) == Automatic
		if needed && ours && !slices.Contains(keys, keyOf(u)) {
			keys = append(keys, keyOf(u))
		}
	}
	return keys
}

// Install installs what is named, and returns when it is done or was
// stopped. why is "asked", "once" (asked for at a time), "schedule" or
// "security".
func (h *Home) Install(ctx context.Context, keys []string, why string) error {
	h.one.Lock()
	defer h.one.Unlock()
	defer h.awake()()
	keys = h.withOthers(ctx, keys, why)
	h.mu.Lock()
	var chosen []model.Update
	left := map[string][]string{}
	for _, u := range h.pending() {
		if slices.Contains(keys, keyOf(u)) {
			chosen = append(chosen, u)
		}
	}
	if h.report != nil {
		for _, u := range h.report.Updates {
			if !slices.Contains(keys, keyOf(u)) {
				left[u.Provider] = append(left[u.Provider], keyOf(u))
			}
		}
	}
	if len(chosen) == 0 {
		h.mu.Unlock()
		return errors.New("None of these updates is waiting any more.")
	}
	work := &Work{State: map[string]string{}, Why: map[string]string{}}
	shown := map[string]Waiting{}
	for _, w := range h.waiting() {
		shown[w.Key] = w
	}
	todo := batches(chosen)
	for _, b := range todo {
		for _, u := range b {
			work.Keys = append(work.Keys, keyOf(u))
			work.Of = append(work.Of, shown[keyOf(u)])
			work.State[keyOf(u)] = "pending"
		}
	}
	h.work = work
	h.mu.Unlock()

	run := h.now().UTC().Format("20060102T150405")
	logs.Logf("info", "An installation begins", "run", run, "updates", len(chosen), "why", why)
	for _, b := range todo {
		h.mu.Lock()
		halt := work.stop || ctx.Err() != nil
		if !halt {
			for _, u := range b {
				work.State[keyOf(u)] = "installing"
			}
		}
		h.mu.Unlock()
		if halt {
			break
		}
		h.batch(ctx, work, b, left[b[0].Provider], run, why)
	}
	h.look(ctx)
	h.mu.Lock()
	work.Done, work.Ended = true, h.now()
	h.mu.Unlock()
	return nil
}

// once leaves out of a reason what the installer said, when the output that
// is shown under it has the same in full.
func once(detail, output string) string {
	reason, said, there := strings.Cut(detail, "The install said: ")
	how, _, _ := strings.Cut(said, ". It printed, at the end: ")
	how, _, _ = strings.Cut(how, ". Of this update it printed: ")
	if !there || !strings.Contains(output, how) {
		return detail
	}
	return strings.TrimSpace(reason)
}

// batch installs updates of one kind and writes down how each ended.
func (h *Home) batch(ctx context.Context, work *Work, b []model.Update, left []string, run, why string) {
	sel := model.Selection{Mode: "manual", Providers: []string{b[0].Provider}, Young: left}
	for _, u := range b {
		sel.Items = append(sel.Items, model.Item{Provider: u.Provider, Name: u.Name})
	}
	_, steps := h.machine.Run(ctx, model.Task{ID: run, JobTitle: "Install updates", ContinueOnFailure: true, Steps: []model.Step{{Kind: "apply", Name: "Install", Select: &sel}}})
	ended, output := map[string]model.ItemResult{}, ""
	for _, s := range steps {
		output += s.Output
		for _, i := range s.Items {
			ended[Key(i.Provider, i.Name)] = i
		}
	}
	at := h.now()
	h.change(func(k *kept) error {
		titles := map[string]string{}
		for _, w := range h.waiting() {
			titles[w.Key] = w.Title
		}
		for _, u := range b {
			key := keyOf(u)
			r, told := ended[key]
			if !told {
				// It was waiting when somebody asked and is not now.
				r = model.ItemResult{Status: "failed", Detail: "It was not installed, and nothing said why."}
			}
			e := Entry{At: at, Run: run, Why: why, Provider: u.Provider, Name: u.Name, Title: titles[key], From: u.Current, To: u.Target, Status: r.Status, Detail: r.Detail, Security: u.Security, CVEs: len(u.CVEs)}
			if r.Status != "installed" {
				e.Output, e.Detail = output, once(e.Detail, output)
				if why != "asked" && why != "once" {
					k.Tried[key] = u.Target
				}
			} else {
				delete(k.Tried, key)
			}
			work.State[key] = r.Status
			if r.Status != "installed" {
				work.Why[key] = e.Detail
			}
			k.History = append(k.History, e)
			// One line for each update, with what was said when it is not
			// installed: the page shows the same, and the log outlives it.
			if r.Status == "installed" {
				logs.Logf("info", "An update is installed", "run", run, "kind", u.Provider, "update", u.Name, "from", u.Current, "to", u.Target)
			} else {
				logs.Logf("warn", "An update is not installed", "run", run, "kind", u.Provider, "update", u.Name, "from", u.Current, "to", u.Target, "ended", r.Status, "said", r.Detail)
			}
		}
		if more := len(k.History) - historyMost; more > 0 {
			k.History = slices.Delete(k.History, 0, more)
		}
		return nil
	})
}

// Stop ends an installation after the update that is being installed.
func (h *Home) Stop() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.work != nil {
		h.work.stop = true
	}
}

// busy says what keeps a change from beginning now. The caller holds mu.
func (h *Home) busy() error {
	if h.work != nil && !h.work.Done || h.begun {
		return errors.New("An installation is already going on.")
	}
	if h.removing != "" {
		return errors.New(h.removing + " is being uninstalled or installed. Wait until that is done.")
	}
	return nil
}

// Uninstall takes a program off the computer. It returns once that has begun.
func (h *Home) Uninstall(ctx context.Context, key string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.busy(); err != nil {
		return err
	}
	if h.report != nil {
		for _, p := range h.programs(h.report) {
			if p.Key == key && p.Removable {
				run := h.takeUp(ctx, p.Name, "uninstall", p.removal.Kind == "windows" && p.removal.For == "")
				go func() {
					h.remove(ctx, run, p.removal, p.Name, false)
					h.findLeft(p)
				}()
				return nil
			}
		}
	}
	return errors.New("This program cannot be uninstalled from here.")
}

// Removal is how far the uninstall or the new installation of a program is.
type Removal struct {
	Why   string    `json:"why"`   // "uninstall", "reinstall" or "rollback"
	Since time.Time `json:"since"` // when it began
	// Step is "run" while its uninstaller or installer works unseen, "desk"
	// while its uninstaller is open on the screen, and "check" after that.
	Step string `json:"step"`
	// May says that it can still be called off.
	May bool `json:"may_cancel"`
}

// takeUp marks a program as being uninstalled or installed anew, and returns
// what ends when that is called off. The caller holds mu.
func (h *Home) takeUp(ctx context.Context, name, why string, may bool) context.Context {
	run, end := context.WithCancel(ctx)
	h.removing, h.callOff = name, end
	h.removal = &Removal{Why: why, Since: h.now(), Step: "run", May: may}
	return run
}

// letGo is the end of it. The caller holds mu.
func (h *Home) letGo() {
	if h.callOff != nil {
		h.callOff()
	}
	h.removing, h.removal, h.callOff = "", nil, nil
}

func (h *Home) step(name string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.removal != nil {
		h.removal.Step = name
		h.removal.May = h.removal.May && name != "check"
	}
}

// CancelRemoval calls off the uninstall that is going on.
func (h *Home) CancelRemoval() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	switch {
	case h.removal == nil:
		return errors.New("Nothing is being uninstalled.")
	case !h.removal.May:
		return errors.New("This cannot be canceled any more, or not on this system.")
	}
	h.removal.May = false
	h.callOff()
	return nil
}

// Reinstall installs anew the program that was last uninstalled from here
// under this key, when its updates have a source that also installs it.
func (h *Home) Reinstall(ctx context.Context, key string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.busy(); err != nil {
		return err
	}
	for i := len(h.kept.History) - 1; i >= 0; i-- {
		e := h.kept.History[i]
		if Key(e.Provider, e.Name) != key {
			continue
		}
		r := updates.Removal{Kind: "windows", ID: e.Name, Name: e.Title, For: e.For}
		if e.Provider == updates.StoreKind {
			r = updates.Removal{Kind: e.Provider, Name: e.Name}
		}
		if e.Status != "removed" || e.Provider != "winget" && e.Provider != updates.StoreKind {
			break
		}
		go h.remove(ctx, h.takeUp(ctx, e.Title, "reinstall", false), r, e.Title, true)
		return nil
	}
	return errors.New("This program was not uninstalled from here, or nothing says where to get it again.")
}

// Rollback puts the version that was there before the last update of a
// program back in its place, when that update was installed from here and its
// source keeps versions. The update is then passed over until a newer one is
// offered. It returns once that has begun.
func (h *Home) Rollback(ctx context.Context, key string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.busy(); err != nil {
		return err
	}
	for i := len(h.kept.History) - 1; i >= 0; i-- {
		e := h.kept.History[i]
		if Key(e.Provider, e.Name) != key {
			continue
		}
		if e.Status != "installed" || e.Provider != "winget" || e.From == "" || h.versionOf(e.Name) == "" {
			break
		}
		h.takeUp(ctx, e.Title, "rollback", false)
		go h.rollback(ctx, e)
		return nil
	}
	return errors.New("Only the last update of a program that was installed from here can be rolled back.")
}

// versionOf is the version of a program winget knows by this ID, or nothing
// when it is not on the computer. The caller holds mu.
func (h *Home) versionOf(id string) string {
	if h.report != nil {
		for _, s := range h.report.Software {
			if s.Kind == "windows" && s.ID == id {
				return s.Version
			}
		}
	}
	return ""
}

func (h *Home) rollback(ctx context.Context, was Entry) {
	h.one.Lock()
	defer h.one.Unlock()
	out, err := h.machine.Rollback(ctx, updates.Removal{Kind: "windows", Name: was.Title, ID: was.Name, Version: was.From})
	h.step("check")
	h.look(ctx)
	key, at := Key(was.Provider, was.Name), h.now()
	h.mu.Lock()
	there, offered := h.versionOf(was.Name), was.To
	if h.report != nil {
		for _, u := range h.report.Updates {
			if keyOf(u) == key && u.Target != "" {
				offered = u.Target
			}
		}
	}
	h.mu.Unlock()
	e := Entry{At: at, Run: at.UTC().Format("20060102T150405"), Why: "rollback", Provider: was.Provider, Name: was.Name, Title: was.Title, From: was.To, To: was.From, Status: "rolledback"}
	if there != was.From {
		e.Status, e.Output = "failed", out
		switch {
		case err != nil:
			e.Detail = err.Error()
		case there == "":
			e.Detail = "The installer ended without an error, and the program is not on the computer."
		default:
			e.Detail = "The installer ended without an error, and the program is there at version " + there + "."
		}
	}
	h.change(func(k *kept) error {
		if e.Status == "rolledback" {
			k.Skipped[key] = offered
		}
		k.History = append(k.History, e)
		if more := len(k.History) - historyMost; more > 0 {
			k.History = slices.Delete(k.History, 0, more)
		}
		return nil
	})
	h.mu.Lock()
	h.letGo()
	h.mu.Unlock()
}

// remove uninstalls a program, or with back installs it anew, and writes
// down how it ended. What counts is whether the program is there afterward,
// so the computer is scanned before anything is said.
// What the service does ends with ctx, and the uninstaller or installer
// already with run, when it is called off.
func (h *Home) remove(ctx, run context.Context, r updates.Removal, title string, back bool) {
	h.one.Lock()
	defer h.one.Unlock()
	r.Told = h.step
	out, err := h.machine.Remove(run, r, back)
	h.step("check")
	h.look(ctx)
	h.mu.Lock()
	there := false
	if h.report != nil {
		there = slices.ContainsFunc(h.report.Software, func(s model.Package) bool {
			name, who := s.Name, ""
			if r.Kind == "windows" {
				name, who = updates.InstalledFor(s.Name)
			}
			return s.Kind == r.Kind && who == r.For && (r.ID != "" && s.ID == r.ID || r.ID == "" && name == r.Name)
		})
	}
	h.mu.Unlock()
	at := h.now()
	e := Entry{At: at, Run: at.UTC().Format("20060102T150405"), Why: "uninstall", Provider: r.Kind, Name: r.Name, Title: title, From: r.Version, Status: "removed", For: r.For}
	if r.ID != "" {
		e.Provider, e.Name = "winget", r.ID
	}
	if back {
		e.Why, e.Status = "reinstall", "reinstalled"
	}
	if there != back {
		e.Status, e.Output = "failed", out
		switch {
		case errors.Is(err, updates.ErrCanceled):
			e.Status, e.Detail = "canceled", err.Error()
		case err != nil:
			e.Detail = err.Error()
		case back:
			e.Detail = "The installer ended without an error, and the program is not on the computer."
		default:
			e.Detail = "The uninstaller ended without an error, and the program is still on the computer."
		}
	}
	h.change(func(k *kept) error {
		k.History = append(k.History, e)
		if more := len(k.History) - historyMost; more > 0 {
			k.History = slices.Delete(k.History, 0, more)
		}
		return nil
	})
	h.mu.Lock()
	h.letGo()
	h.mu.Unlock()
	if back {
		h.KeepLeft(Key(e.Provider, e.Name)) // it has its settings again
	}
}

// unattended is what may be installed now without anybody asking, and why.
func (h *Home) unattended() (keys []string, why string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	now, p := h.now(), h.kept.Schedule
	h.waits = ""
	if p.Mode == "off" || !h.kept.SetUp {
		return nil, ""
	}
	due := p.Due(now, h.kept.Ran, h.up) || h.kept.Owed && p.Late && p.planned()
	all := p.Mode == "now" || p.Mode == "plan" && due
	daily := p
	daily.Mode, daily.Every = "plan", "day"
	safe := all || due || p.Security == "now" || p.Security == "day" && daily.Due(now, h.kept.RanSafe, h.up)
	why = "schedule"
	if !all {
		why = "security"
	}
	for _, u := range h.pending() {
		if h.policy(u.Provider, u.Name) == Automatic && h.kept.Tried[keyOf(u)] != u.Target && (all || safe && u.Security) {
			keys = append(keys, keyOf(u))
		}
	}
	if len(keys) > 0 {
		if h.waits = h.held(); h.waits != "" {
			// It is tried again every minute, and past the latest start as
			// a run that was missed is.
			if due && !h.kept.Owed {
				h.kept.Owed = true
				h.save()
			}
			return nil, ""
		}
	}
	if due {
		h.kept.Ran, h.kept.Owed = now, false
	}
	if p.Security == "day" && safe {
		h.kept.RanSafe = now
	}
	if due || p.Security == "day" && safe {
		h.save()
	}
	return keys, why
}

// Tick does what is due: a scan, and what may be installed unattended.
func (h *Home) Tick(ctx context.Context) {
	h.mu.Lock()
	stale := h.now().Sub(h.looked) >= lookEvery
	h.mu.Unlock()
	if stale {
		done := h.awake()
		h.Look(ctx)
		done()
	}
	if keys := h.onceDue(); len(keys) > 0 {
		h.Install(ctx, keys, "once")
	}
	h.checkHolds()
	defer h.setWake()
	if keys, why := h.unattended(); len(keys) > 0 {
		h.Install(ctx, keys, why)
	}
}
