// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/support"
)

// The Software rules page: the rules an administrator makes about what is
// installed (internal/support/rules.go), each checked against what every device last
// reported, with the devices that break it.
//
// A rule is checked from the database and not from each device's list in
// turn: the store hands back the packages whose name fits the rule's
// pattern, with the devices that have them, and the rest is done here, in
// the order of each kind of package for a rule about a version.

const (
	// rulesMost is how many rules a portal has.
	rulesMost = 100
	// ruleReads is how many installed packages one rule's check reads.
	// A pattern that fits more is no rule about a piece of software, and
	// its check says so and how many it read.
	ruleReads = 50000
)

// SaveRule keeps a new rule about software.
func (p *Portal) SaveRule(who string, r support.Rule) error {
	r = support.RuleTidy(r)
	if wrong := support.RuleCheck(r); len(wrong) > 0 {
		return errors.New(strings.Join(wrong, " "))
	}
	p.mu.Lock()
	defer p.done()
	if len(p.Rules) >= rulesMost {
		return fmt.Errorf("A portal has %d rules about software. Delete one first.", rulesMost)
	}
	if r.Tag != "" && p.tags[r.Tag] == nil {
		return errors.New("There is no tag called " + strconv.Quote(r.Tag) + ".")
	}
	for _, have := range p.Rules {
		if have.Kind == r.Kind && have.Pattern == r.Pattern && have.Must == r.Must && have.Version == r.Version && have.Tag == r.Tag {
			return errors.New("There is already a rule that says exactly this.")
		}
	}
	r.ID = newSecret(6)
	p.Rules = append(p.Rules[:len(p.Rules):len(p.Rules)], r)
	p.note(who, "Made the software rule "+strconv.Quote(support.RuleLabel(r)))
	return p.save()
}

// DeleteRule removes a rule about software.
func (p *Portal) DeleteRule(who, id string) error {
	p.mu.Lock()
	defer p.done()
	for i, r := range p.Rules {
		if r.ID == id {
			kept := append([]support.Rule(nil), p.Rules[:i]...)
			p.Rules = append(kept, p.Rules[i+1:]...)
			p.note(who, "Deleted the software rule "+strconv.Quote(support.RuleLabel(r)))
			return p.save()
		}
	}
	return errDenied
}

// rules is the rules about software as they stand.
func (p *Portal) rules() []support.Rule {
	p.mu.Lock()
	defer p.done()
	return append([]support.Rule(nil), p.Rules...)
}

// ruleFinding is one thing a rule found on one device.
type ruleFinding struct {
	DeviceID, Device string
	support.Finding
}

// ruleCheck is what checking one rule against every device found.
type ruleCheck struct {
	Rule support.Rule
	// Says is the rule in words and Label what it is called.
	Says, Label string
	// Holds is how many devices the rule holds for, Unreported how many
	// of those have not reported what is installed on them, Broken how
	// many break it and Uncertain how many could not be checked, the
	// unreported among them.
	Holds, Unreported, Broken, Uncertain int
	// Findings is what was found, a line for a device and a package,
	// what breaks the rule first.
	Findings []ruleFinding
	// Problem says why the rule could not be checked at all, or that it
	// was checked only in part.
	Problem string
}

// ruleFleet is the devices as a rule's check needs them, gathered once for
// a request however many rules it checks: every device whose access has
// not ended by its ID, how many there are and how many of them have not
// reported what is installed, in all and for each tag.
type ruleFleet struct {
	by                      map[string]ruleDevice
	total, unreported       int
	tagTotal, tagUnreported map[string]int
	// sorted is the IDs in the order of the devices' names, made when a
	// rule is listed device by device.
	sorted []string
}

type ruleDevice struct {
	name     string
	reported bool
	tags     []string
}

func ruleFleetOf(devices []Device) *ruleFleet {
	f := &ruleFleet{by: make(map[string]ruleDevice, len(devices)), tagTotal: map[string]int{}, tagUnreported: map[string]int{}}
	for i := range devices {
		d := &devices[i]
		if d.Revoked {
			continue
		}
		reported := d.Packages > 0
		f.by[d.ID] = ruleDevice{d.Name, reported, d.Tags}
		f.total++
		if !reported {
			f.unreported++
		}
		for _, tag := range d.Tags {
			f.tagTotal[tag]++
			if !reported {
				f.tagUnreported[tag]++
			}
		}
	}
	return f
}

// inOrder is the IDs of the devices in the order of their names.
func (f *ruleFleet) inOrder() []string {
	if f.sorted == nil {
		f.sorted = make([]string, 0, len(f.by))
		for id := range f.by {
			f.sorted = append(f.sorted, id)
		}
		sort.Slice(f.sorted, func(a, b int) bool {
			x, y := f.by[f.sorted[a]], f.by[f.sorted[b]]
			if x.name != y.name {
				return strings.ToLower(x.name) < strings.ToLower(y.name)
			}
			return f.sorted[a] < f.sorted[b]
		})
	}
	return f.sorted
}

// checkRule checks one rule against the fleet. Its counts come from the
// fleet's own counts and from the packages the database found to fit the
// rule, so a check costs what the rule finds and not what the fleet
// holds. With list it also says what it found device by device, which for
// a rule that asks for a package to be there means looking at every
// device the rule holds for.
func (p *Portal) checkRule(r support.Rule, f *ruleFleet, list bool) ruleCheck {
	c := ruleCheck{Rule: r, Says: support.RuleSays(r), Label: support.RuleLabel(r), Holds: f.total, Unreported: f.unreported}
	if r.Tag != "" {
		c.Holds, c.Unreported = f.tagTotal[r.Tag], f.tagUnreported[r.Tag]
	}
	lines, more, err := p.store.softwareHaving(r.Kind, r.Pattern, ruleReads)
	if err != nil {
		logs.Logf("warn", "A software rule could not be checked against the database", "rule", c.Label, "why", err.Error())
		c.Problem = "This rule could not be checked just now, because the list of installed software could not be read."
		c.Uncertain = c.Holds
		return c
	}
	if more {
		c.Problem = fmt.Sprintf("More installed packages fit this rule's pattern than a check reads, which is %d: what is shown is from the first of them, in order of name. Write a pattern that fits less.", ruleReads)
	}
	// What each device that has such a package came to: it breaks the
	// rule, or could not be judged, or meets it, which is the empty word.
	state := map[string]string{}
	for _, l := range lines {
		d, ok := f.by[l.DeviceID]
		// The store finds names without regard to case; a package's name
		// is matched exactly, a Windows program's without.
		if !ok || (r.Tag != "" && !model.Has(d.tags, r.Tag)) || !support.Match(r.Pattern, l.Name, l.Kind == "windows") {
			continue
		}
		found := ruleFinding{DeviceID: l.DeviceID, Device: d.name, Finding: support.Finding{Rule: c.Label, Kind: l.Kind, Package: l.Name, Installed: l.Version}}
		is := l.Name + " (" + l.Kind + ") is installed"
		if l.Version != "" {
			is += ", version " + l.Version
		}
		switch r.Must {
		case support.Absent:
			found.State, found.Text = support.Broken, is+", and the rule says it must not be. Remove it."
		case support.AtLeast:
			enough, why := support.IsAtLeast(l.Kind, l.Version, r.Version)
			switch {
			case why != "":
				found.State, found.Text = support.Uncertain, is+". Whether that is at least "+r.Version+" could not be worked out: "+why+"."
			case !enough:
				found.State, found.Text = support.Broken, is+", which is older than the "+r.Version+" the rule asks for. Update it."
			}
		}
		if was, seen := state[l.DeviceID]; !seen || found.State == support.Broken || was == "" {
			state[l.DeviceID] = found.State
		}
		if list && found.State != "" {
			c.Findings = append(c.Findings, found)
		}
	}
	for _, s := range state {
		switch s {
		case support.Broken:
			c.Broken++
		case support.Uncertain:
			c.Uncertain++
		}
	}
	// A device that has not reported what is installed could not be
	// checked, and one that has, and has nothing the rule asks for,
	// breaks a rule that asks for it: unless the check read only some of
	// what fits, when having nothing among those says nothing.
	c.Uncertain += c.Unreported
	missing := r.Must == support.Present && !more
	if missing {
		c.Broken += c.Holds - c.Unreported - len(state)
	}
	if list && (missing || c.Unreported > 0) {
		for _, id := range f.inOrder() {
			d := f.by[id]
			if r.Tag != "" && !model.Has(d.tags, r.Tag) {
				continue
			}
			_, fits := state[id]
			switch {
			case !d.reported:
				c.Findings = append(c.Findings, ruleFinding{DeviceID: id, Device: d.name, Finding: support.Finding{Rule: c.Label, State: support.Uncertain,
					Text: "This device has not reported what is installed on it, so the rule could not be checked."}})
			case missing && !fits:
				c.Findings = append(c.Findings, ruleFinding{DeviceID: id, Device: d.name, Finding: support.Finding{Rule: c.Label, State: support.Broken,
					Text: "Nothing that fits " + r.Pattern + " is installed, and the rule says it must be. Install it."}})
			}
		}
	}
	// What breaks the rule first, then what could not be checked, each in
	// the order it was found: by package, then by device.
	sort.SliceStable(c.Findings, func(a, b int) bool {
		return c.Findings[a].State == support.Broken && c.Findings[b].State != support.Broken
	})
	return c
}

// webRules serves the Software rules page and its spreadsheet.
func (p *Portal) webRules(mux *http.ServeMux) {
	show := func(w http.ResponseWriter, r *http.Request, s *session, typed support.Rule, problem string, status int) {
		fleet := ruleFleetOf(p.Devices())
		rules := p.rules()
		only := r.URL.Query().Get("rule")
		var checks []ruleCheck
		var open *ruleCheck
		for _, rule := range rules {
			// The list shows each rule's counts; what a rule found,
			// device by device, is for the one rule that is opened.
			c := p.checkRule(rule, fleet, rule.ID == only)
			if rule.ID == only {
				shown := c
				open = &shown
			}
			c.Findings = nil
			checks = append(checks, c)
		}
		var turned turning
		found := 0
		if open != nil {
			found = len(open.Findings)
			open.Findings, turned = turn(open.Findings, listMost, r)
		}
		_, _, _, tags, _ := p.snapshot()
		if status != 0 {
			w.WriteHeader(status)
		}
		render(w, "rules.html", struct {
			view
			Checks  []ruleCheck
			Open    *ruleCheck
			Typed   support.Rule
			Problem string
			Kinds   []string
			Tags    []pick
			// Found is how many findings the opened rule has, and Turn
			// where the page stands among them.
			Found, Most, RulesMost, Reads int
			Turn                          turning
			Sheet                         string
		}{p.view(r, "Software rules", "rules", s), checks, open, typed, problem, support.Kinds, tagPicks(tags), found, listMost, rulesMost, ruleReads, turned,
			sheetLink("/rules.csv", "rule", only)})
	}
	mux.HandleFunc("GET /rules", p.signedIn(areaInventory, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		show(w, r, s, support.Rule{Must: support.Absent}, "", 0)
	}))
	mux.HandleFunc("POST /settings/rules", p.signedIn(areaSettings, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		r.ParseForm()
		rule := support.Rule{Name: r.PostFormValue("name"), Kind: r.PostFormValue("kind"), Pattern: r.PostFormValue("pattern"),
			Must: r.PostFormValue("must"), Version: r.PostFormValue("version"), Tag: r.PostFormValue("tag")}
		if err := p.SaveRule(actor(r), rule); err != nil {
			show(w, r, s, support.RuleTidy(rule), err.Error(), http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/rules", http.StatusSeeOther)
	}))
	mux.HandleFunc("POST /settings/rules/{id}/delete", p.signedIn(areaSettings, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		if err := p.DeleteRule(actor(r), r.PathValue("id")); err != nil {
			http.Error(w, "There is no such rule.", http.StatusNotFound)
			return
		}
		http.Redirect(w, r, "/rules", http.StatusSeeOther)
	}))
	// The spreadsheet holds every finding of every rule, or of the one
	// the page has open.
	mux.HandleFunc("GET /rules.csv", p.signedIn(areaInventory, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		fleet := ruleFleetOf(p.Devices())
		only := r.URL.Query().Get("rule")
		out := sheet(w, "software-rules", "rule", "says", "device", "state", "kind", "package", "installed", "what was found")
		for _, rule := range p.rules() {
			if only != "" && rule.ID != only {
				continue
			}
			c := p.checkRule(rule, fleet, true)
			for _, f := range c.Findings {
				state := "breaks the rule"
				if f.State == support.Uncertain {
					state = "could not be checked"
				}
				out.Write([]string{plain(c.Label), plain(c.Says), plain(f.Device), state, plain(f.Kind), plain(f.Package), plain(f.Installed), plain(f.Text)})
			}
			out.Flush()
		}
	}))
}

// RenameRule calls a rule something else. What it asks stays.
func (p *Portal) RenameRule(who, id, name string) error {
	p.mu.Lock()
	defer p.done()
	at := slices.IndexFunc(p.Rules, func(r support.Rule) bool { return r.ID == id })
	if at < 0 {
		return errDenied
	}
	all := slices.Clone(p.Rules)
	all[at].Name = strings.TrimSpace(name)
	if wrong := support.RuleCheck(all[at]); len(wrong) > 0 {
		return errors.New(strings.Join(wrong, " "))
	}
	p.Rules = all
	p.note(who, "Called a software rule "+strconv.Quote(support.RuleLabel(all[at])))
	return p.save()
}
