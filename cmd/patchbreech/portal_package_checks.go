// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"errors"
	"fmt"
	"net/http"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// A check tied to a package: a saved script that says whether something
// still holds on a device, run each time the package there has become
// another version, whatever changed it: a job, a policy, the system's own
// updates or a person. A second script may repair what does not hold.
//
// The portal goes by the list of software a device reports. When a package
// a check is for has another version than the one last checked there, the
// device is handed the check as a piece of work of its own.

// PackageCheck is one such check.
type PackageCheck struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Package string    `json:"package"` // a name, or a pattern for names
	Tag     string    `json:"tag,omitempty"`
	Device  string    `json:"device,omitempty"` // by its ID
	Script  string    `json:"script"`           // the saved scripts, by their IDs
	Repair  string    `json:"repair,omitempty"`
	By      string    `json:"by"`
	Made    time.Time `json:"made"`
}

// CheckState is how a check stands on one device.
type CheckState struct {
	Name string `json:"name"`
	// Of is what was there of the package, as "runc 1.2.3".
	Of     string    `json:"of"`
	State  string    `json:"state"`
	At     time.Time `json:"at"`
	Output string    `json:"output,omitempty"`
	Run    string    `json:"run"` // the run that says, or will say, how it stands
}

const (
	checkWaits    = "waiting"
	checkHolds    = "holds"
	checkRepaired = "repaired"
	checkBroken   = "broken"
	checkUnknown  = "not known"

	// checksMost is how many checks a portal has.
	checksMost = 100
	// checkWait is how long a device that is away is waited for.
	checkWait = 7 * 24 * time.Hour
	// checkRepairedWords begins what a check says that did not hold until
	// its repair had run. The portal knows it by them.
	checkRepairedWords = "It did not hold, and was repaired."
)

// Broken reports whether a person has to look at it.
func (c CheckState) Broken() bool { return c.State == checkBroken || c.State == checkUnknown }

// checksBroken is how many checks do not hold on a device.
func (d *Device) checksBroken() int {
	n := 0
	for _, c := range d.PackageChecks {
		if c.Broken() {
			n++
		}
	}
	return n
}

// CheckList is the device's checks by name, for its page.
func (d Device) CheckList() []CheckState {
	out := make([]CheckState, 0, len(d.PackageChecks))
	for _, c := range d.PackageChecks {
		out = append(out, c)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Name < out[b].Name })
	return out
}

// of is what a list of software has of a check's package, or nothing.
func (c PackageCheck) of(software []model.Package) string {
	var all []string
	for _, s := range software {
		if (model.Hold{Pattern: c.Package}).Matches(s.Name) {
			all = append(all, s.Name+" "+s.Version)
		}
	}
	sort.Strings(all)
	what := strings.Join(slices.Compact(all), ", ")
	if len(what) > 200 {
		what = text.Plural(len(all), "package") + ", " + hashOf(what)[:16]
	}
	return what
}

// checkPackages hands a device the checks of the packages that are another
// version than when they were last checked, and with again every check it
// has the package for. Callers hold the lock and save the device.
func (p *Portal) checkPackages(d *Device, software []model.Package, again string, now time.Time) {
	if software == nil || len(p.PackageChecks) == 0 && len(d.PackageChecks) == 0 {
		return
	}
	tags := p.effective(d)
	states := map[string]CheckState{}
	for _, c := range p.PackageChecks {
		what := ""
		if (model.Hold{Tag: c.Tag, Device: c.Device}).Covers(d.ID, tags) {
			what = c.of(software)
		}
		was, had := d.PackageChecks[c.ID]
		if what == "" {
			if had {
				p.dropCheckRun(was.Run)
			}
			continue
		}
		if had && was.Of == what && again != c.ID {
			states[c.ID] = was
			continue
		}
		script := p.scripts[c.Script]
		if script == nil {
			continue
		}
		if had {
			p.dropCheckRun(was.Run)
		}
		step := model.Step{Kind: "check", Name: c.Name, Shell: script.Shell, Body: script.Body}
		if r := p.scripts[c.Repair]; r != nil {
			step.RepairShell, step.Repair = r.Shell, r.Body
		}
		t := &model.Task{ID: newSecret(8), JobTitle: "Check: " + c.Name, DeviceID: d.ID, Check: c.ID,
			Created: now, NotAfter: now.Add(checkWait), State: "queued", Steps: []model.Step{step}}
		p.tasks[t.ID] = t
		p.put("tasks", t.ID, t)
		states[c.ID] = CheckState{Name: c.Name, Of: what, State: checkWaits, At: now, Run: t.ID}
	}
	if len(states) == 0 {
		states = nil
	}
	d.PackageChecks = states
}

// dropCheckRun withdraws a check that no device has taken yet.
func (p *Portal) dropCheckRun(id string) {
	if t := p.tasks[id]; t != nil && t.State == "queued" {
		t.State, t.Finished = "canceled", time.Now()
		p.put("tasks", t.ID, t)
	}
}

// checkEnded keeps how a check stands once its run has ended, however it
// did. Callers hold the lock.
func (p *Portal) checkEnded(t *model.Task) {
	d := p.devices[t.DeviceID]
	if t.Check == "" || d == nil {
		return
	}
	was, ok := d.PackageChecks[t.Check]
	if !ok || was.Run != t.ID {
		return // checked again since, or no longer
	}
	now := was
	now.At = t.Finished
	switch {
	case t.State == "timed-out":
		now.State, now.Output = checkUnknown, "The device did not take the check in time."
	case t.State == "canceled":
		now.State, now.Output = checkUnknown, "The check was canceled."
	case len(t.Results) == 0:
		now.State, now.Output = checkUnknown, "The device did not say."
	default:
		r := t.Results[len(t.Results)-1]
		now.Output = text.Clip(r.Output, 4000)
		switch {
		case r.Status == "ok" && strings.HasPrefix(r.Output, checkRepairedWords):
			now.State = checkRepaired
		case r.Status == "ok":
			now.State = checkHolds
		case r.Status == "failed" && r.Kind == "check":
			now.State = checkBroken
		default:
			now.State = checkUnknown
		}
	}
	states := map[string]CheckState{}
	for id, c := range d.PackageChecks {
		states[id] = c
	}
	states[t.Check] = now
	d.PackageChecks = states
	p.saveDevice(d)
	switch now.State {
	case checkBroken:
		p.note("portal", "The check "+strconv.Quote(now.Name)+" does not hold on "+d.Name+", which has "+now.Of)
	case checkRepaired:
		p.note("portal", "The check "+strconv.Quote(now.Name)+" did not hold on "+d.Name+", which has "+now.Of+", and was repaired")
	}
}

// SavePackageCheck keeps a new check and has it run where its package is.
func (p *Portal) SavePackageCheck(who string, c PackageCheck) error {
	c.Name, c.Package, c.Tag = text.Clip(strings.Join(strings.Fields(c.Name), " "), 80), strings.TrimSpace(c.Package), strings.TrimSpace(c.Tag)
	switch _, err := path.Match(c.Package, "x"); {
	case c.Name == "":
		return errors.New("Give the check a name.")
	case c.Package == "" || len(c.Package) > heldLong:
		return fmt.Errorf("Give the name of the package, or a pattern for names, of at most %d characters.", heldLong)
	case err != nil:
		return errors.New("The name " + strconv.Quote(c.Package) + " is not a pattern that can be read.")
	case c.Tag != "" && c.Device != "":
		return errors.New("Choose a tag or a device, not both.")
	}
	if err := func() error {
		p.mu.Lock()
		defer p.done()
		if len(p.PackageChecks) >= checksMost {
			return fmt.Errorf("A portal has %d checks. Delete one first.", checksMost)
		}
		if p.scripts[c.Script] == nil {
			return errors.New("Choose the script that says whether it holds.")
		}
		if c.Repair != "" && p.scripts[c.Repair] == nil {
			return errors.New("There is no such script for the repair.")
		}
		if tag := p.tags[c.Tag]; c.Tag != "" && tag == nil {
			return errors.New("There is no tag called " + strconv.Quote(c.Tag) + ".")
		}
		if d := p.devices[c.Device]; c.Device != "" && (d == nil || d.Revoked) {
			return errors.New("There is no such device.")
		}
		c.ID, c.By, c.Made = newSecret(6), who, time.Now()
		p.PackageChecks = append(p.PackageChecks[:len(p.PackageChecks):len(p.PackageChecks)], c)
		p.note(who, "Made the check "+strconv.Quote(c.Name)+" of the package "+c.Package)
		return p.save()
	}(); err != nil {
		return err
	}
	return p.runPackageCheck(c.ID)
}

// runPackageCheck runs a check now on every device it is for.
func (p *Portal) runPackageCheck(id string) error {
	p.mu.Lock()
	at := slices.IndexFunc(p.PackageChecks, func(c PackageCheck) bool { return c.ID == id })
	pattern := ""
	if at >= 0 {
		pattern = p.PackageChecks[at].Package
	}
	p.done()
	if at < 0 {
		return errDenied
	}
	// Which devices have the package is read before the lock is taken.
	lines, _, err := p.store.softwareHaving("", pattern, ruleReads)
	if err != nil {
		return err
	}
	have := map[string]bool{}
	for _, l := range lines {
		have[l.DeviceID] = true
	}
	for device := range have {
		software := p.softwareOf(device)
		p.mu.Lock()
		if d := p.devices[device]; d != nil && !d.Revoked {
			p.checkPackages(d, software, id, time.Now())
			err = errors.Join(err, p.saveDevice(d))
		}
		p.done()
	}
	return err
}

// DeletePackageCheck takes a check away, with how it stood everywhere.
func (p *Portal) DeletePackageCheck(who, id string) error {
	p.mu.Lock()
	defer p.done()
	at := slices.IndexFunc(p.PackageChecks, func(c PackageCheck) bool { return c.ID == id })
	if at < 0 {
		return errDenied
	}
	p.note(who, "Deleted the check "+strconv.Quote(p.PackageChecks[at].Name))
	p.PackageChecks = slices.Concat(p.PackageChecks[:at], p.PackageChecks[at+1:])
	if err := p.save(); err != nil {
		return err
	}
	for _, d := range p.devices {
		was, had := d.PackageChecks[id]
		if !had {
			continue
		}
		p.dropCheckRun(was.Run)
		states := map[string]CheckState{}
		for other, c := range d.PackageChecks {
			if other != id {
				states[other] = c
			}
		}
		d.PackageChecks = states
		if err := p.saveDevice(d); err != nil {
			return err
		}
	}
	return nil
}

// checkUsing is the name of a check that runs a script, or nothing.
func (p *Portal) checkUsing(script string) string {
	p.mu.Lock()
	defer p.done()
	for _, c := range p.PackageChecks {
		if c.Script == script || c.Repair == script {
			return c.Name
		}
	}
	return ""
}

// checkRow is one check as the page shows it.
type checkRow struct {
	PackageCheck
	Where, ScriptName, RepairName string
	Holds, Repaired, Waiting      int
	Broken                        []checkOn
}

// checkOn is a device a check does not hold on.
type checkOn struct {
	ID, Device string
	CheckState
}

func (p *Portal) webPackageChecks(mux *http.ServeMux) {
	show := func(w http.ResponseWriter, r *http.Request, s *session, typed PackageCheck, problem string, status int) {
		devices := p.Devices()
		_, _, scripts, tags, _ := p.snapshot()
		p.mu.Lock()
		checks := slices.Clone(p.PackageChecks)
		p.done()
		names := map[string]string{}
		for _, one := range scripts {
			names[one.ID] = one.Name
		}
		at := map[string]int{}
		rows := make([]checkRow, len(checks))
		for i, c := range checks {
			at[c.ID] = i
			rows[i] = checkRow{PackageCheck: c, Where: "every device that has it", ScriptName: names[c.Script], RepairName: names[c.Repair]}
			if c.Tag != "" {
				rows[i].Where = "devices tagged " + c.Tag
			}
		}
		var picks []Device
		for _, d := range devices {
			for i := range rows {
				if rows[i].Device == d.ID {
					rows[i].Where = d.Name
				}
			}
			if d.Revoked {
				continue
			}
			picks = append(picks, d)
			for id, c := range d.PackageChecks {
				i, ok := at[id]
				if !ok {
					continue
				}
				switch c.State {
				case checkHolds:
					rows[i].Holds++
				case checkRepaired:
					rows[i].Repaired++
				case checkWaits:
					rows[i].Waiting++
				default:
					rows[i].Broken = append(rows[i].Broken, checkOn{d.ID, d.Name, c})
				}
			}
		}
		if status != 0 {
			w.WriteHeader(status)
		}
		render(w, "checks.html", struct {
			view
			Rows    []checkRow
			Typed   PackageCheck
			Problem string
			Tags    []pick
			Devices []Device
			Scripts []model.Script
		}{p.view(r, "Package checks", "package-checks", s), rows, typed, problem, tagPicks(tags), picks, scripts})
	}
	mux.HandleFunc("GET /package-checks", p.signedIn(areaScripts, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		show(w, r, s, PackageCheck{}, "", 0)
	}))
	mux.HandleFunc("POST /package-checks", p.signedIn(areaScripts, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		c := PackageCheck{Name: r.PostFormValue("name"), Package: r.PostFormValue("package"), Tag: r.PostFormValue("tag"), Device: r.PostFormValue("device"),
			Script: r.PostFormValue("script"), Repair: r.PostFormValue("repair")}
		if err := p.SavePackageCheck(actor(r), c); err != nil {
			show(w, r, s, c, err.Error(), http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/package-checks", http.StatusSeeOther)
	}))
	do := func(what func(who, id string) error) func(w http.ResponseWriter, r *http.Request, s *session) {
		return func(w http.ResponseWriter, r *http.Request, s *session) {
			if err := what(actor(r), r.PathValue("id")); err != nil {
				http.Error(w, "There is no such check, or it could not be kept.", http.StatusNotFound)
				return
			}
			http.Redirect(w, r, "/package-checks", http.StatusSeeOther)
		}
	}
	mux.HandleFunc("POST /package-checks/{id}/delete", p.signedIn(areaScripts, levelWrite, do(p.DeletePackageCheck)))
	mux.HandleFunc("POST /package-checks/{id}/run", p.signedIn(areaScripts, levelWrite, do(func(who, id string) error {
		p.mu.Lock()
		p.note(who, "Had a package check run again")
		p.done()
		return p.runPackageCheck(id)
	})))
}
