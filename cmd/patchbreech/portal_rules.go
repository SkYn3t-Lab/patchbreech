// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
)

// The Software rules page: the rules an administrator makes about what is
// installed (life_rules.go), each checked against what every device last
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
func (p *Portal) SaveRule(who string, r LifeRule) error {
	r = lifeRuleTidy(r)
	if wrong := lifeRuleCheck(r); len(wrong) > 0 {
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
	p.note(who, "Made the software rule "+strconv.Quote(lifeRuleLabel(r)))
	return p.save()
}

// DeleteRule removes a rule about software.
func (p *Portal) DeleteRule(who, id string) error {
	p.mu.Lock()
	defer p.done()
	for i, r := range p.Rules {
		if r.ID == id {
			kept := append([]LifeRule(nil), p.Rules[:i]...)
			p.Rules = append(kept, p.Rules[i+1:]...)
			p.note(who, "Deleted the software rule "+strconv.Quote(lifeRuleLabel(r)))
			return p.save()
		}
	}
	return errDenied
}

// rules is the rules about software as they stand.
func (p *Portal) rules() []LifeRule {
	p.mu.Lock()
	defer p.done()
	return append([]LifeRule(nil), p.Rules...)
}

// ruleFinding is one thing a rule found on one device.
type ruleFinding struct {
	DeviceID, Device string
	LifeFinding
}

// ruleCheck is what checking one rule against every device found.
type ruleCheck struct {
	Rule LifeRule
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

// checkRule checks one rule against every device whose access has not
// ended.
func (p *Portal) checkRule(r LifeRule, devices []Device) ruleCheck {
	c := ruleCheck{Rule: r, Says: lifeRuleSays(r), Label: lifeRuleLabel(r)}
	// The devices the rule holds for, by ID, and whether each reported.
	type held struct {
		name     string
		reported bool
		matched  bool
		state    string
	}
	holds := map[string]*held{}
	for i := range devices {
		d := &devices[i]
		if d.Revoked || !lifeRuleApplies(r, d.Tags) {
			continue
		}
		h := &held{name: d.Name, reported: d.Packages > 0}
		holds[d.ID] = h
		c.Holds++
		if !h.reported {
			c.Unreported++
			h.state = LifeUncertain
		}
	}
	lines, more, err := p.store.softwareHaving(r.Kind, r.Pattern, ruleReads)
	if err != nil {
		logf("warn", "A software rule could not be checked against the database", "rule", c.Label, "why", err.Error())
		c.Problem = "This rule could not be checked just now, because the list of installed software could not be read."
		return c
	}
	if more {
		c.Problem = fmt.Sprintf("More installed packages fit this rule's pattern than a check reads, which is %d: what is shown is from the first of them, in order of name. Write a pattern that fits less.", ruleReads)
	}
	worse := func(h *held, state string) {
		if state == LifeBroken || h.state == "" {
			h.state = state
		}
	}
	for _, l := range lines {
		h := holds[l.DeviceID]
		// The store finds names without regard to case; a package's name
		// is matched exactly, a Windows program's without.
		if h == nil || !lifeMatch(r.Pattern, l.Name, l.Kind == "windows") {
			continue
		}
		h.matched = true
		f := ruleFinding{DeviceID: l.DeviceID, Device: h.name, LifeFinding: LifeFinding{Rule: c.Label, Kind: l.Kind, Package: l.Name, Installed: l.Version}}
		is := l.Name + " (" + l.Kind + ") is installed"
		if l.Version != "" {
			is += ", version " + l.Version
		}
		switch r.Must {
		case LifeAbsent:
			f.State, f.Text = LifeBroken, is+", and the rule says it must not be. Remove it."
		case LifeAtLeast:
			enough, why := lifeAtLeast(l.Kind, l.Version, r.Version)
			switch {
			case why != "":
				f.State, f.Text = LifeUncertain, is+". Whether that is at least "+r.Version+" could not be worked out: "+why+"."
			case !enough:
				f.State, f.Text = LifeBroken, is+", which is older than the "+r.Version+" the rule asks for. Update it."
			default:
				continue
			}
		default:
			continue
		}
		worse(h, f.State)
		c.Findings = append(c.Findings, f)
	}
	ids := make([]string, 0, len(holds))
	for id := range holds {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(a, b int) bool { return strings.ToLower(holds[ids[a]].name) < strings.ToLower(holds[ids[b]].name) })
	for _, id := range ids {
		h := holds[id]
		switch {
		case !h.reported:
			c.Findings = append(c.Findings, ruleFinding{DeviceID: id, Device: h.name, LifeFinding: LifeFinding{Rule: c.Label, State: LifeUncertain,
				Text: "This device has not reported what is installed on it, so the rule could not be checked."}})
		case r.Must == LifePresent && !h.matched && !more:
			h.state = LifeBroken
			c.Findings = append(c.Findings, ruleFinding{DeviceID: id, Device: h.name, LifeFinding: LifeFinding{Rule: c.Label, State: LifeBroken,
				Text: "Nothing that fits " + r.Pattern + " is installed, and the rule says it must be. Install it."}})
		}
		switch h.state {
		case LifeBroken:
			c.Broken++
		case LifeUncertain:
			c.Uncertain++
		}
	}
	// What breaks the rule first, then what could not be checked, each in
	// the order it was found: by package, then by device.
	sort.SliceStable(c.Findings, func(a, b int) bool {
		return c.Findings[a].State == LifeBroken && c.Findings[b].State != LifeBroken
	})
	return c
}

// webRules serves the Software rules page and its spreadsheet.
func (p *Portal) webRules(mux *http.ServeMux) {
	show := func(w http.ResponseWriter, r *http.Request, s *session, typed LifeRule, problem string, status int) {
		devices := p.Devices()
		rules := p.rules()
		only := r.URL.Query().Get("rule")
		var checks []ruleCheck
		var open *ruleCheck
		for _, rule := range rules {
			c := p.checkRule(rule, devices)
			if rule.ID == only {
				shown := c
				open = &shown
			}
			// The list shows the counts; the findings are for the one
			// rule that is opened.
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
			Typed   LifeRule
			Problem string
			Kinds   []string
			Tags    []pick
			// Found is how many findings the opened rule has, and Turn
			// where the page stands among them.
			Found, Most, RulesMost, Reads int
			Turn                          turning
			Sheet                         string
		}{p.view(r, "Software rules", "rules", s), checks, open, typed, problem, lifeKinds, tagPicks(tags), found, listMost, rulesMost, ruleReads, turned,
			sheetLink("/rules.csv", "rule", only)})
	}
	mux.HandleFunc("GET /rules", p.signedIn(areaInventory, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		show(w, r, s, LifeRule{Must: LifeAbsent}, "", 0)
	}))
	mux.HandleFunc("POST /settings/rules", p.signedIn(areaSettings, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		r.ParseForm()
		rule := LifeRule{Name: r.PostFormValue("name"), Kind: r.PostFormValue("kind"), Pattern: r.PostFormValue("pattern"),
			Must: r.PostFormValue("must"), Version: r.PostFormValue("version"), Tag: r.PostFormValue("tag")}
		if err := p.SaveRule(actor(r), rule); err != nil {
			show(w, r, s, lifeRuleTidy(rule), err.Error(), http.StatusBadRequest)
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
		devices := p.Devices()
		only := r.URL.Query().Get("rule")
		out := sheet(w, "software-rules", "rule", "says", "device", "state", "kind", "package", "installed", "what was found")
		for _, rule := range p.rules() {
			if only != "" && rule.ID != only {
				continue
			}
			c := p.checkRule(rule, devices)
			for _, f := range c.Findings {
				state := "breaks the rule"
				if f.State == LifeUncertain {
					state = "could not be checked"
				}
				out.Write([]string{plain(c.Label), plain(c.Says), plain(f.Device), state, plain(f.Kind), plain(f.Package), plain(f.Installed), plain(f.Text)})
			}
			out.Flush()
		}
	}))
}
