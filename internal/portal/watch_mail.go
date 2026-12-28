// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// attention is what needs a person, counted: the devices that have been
// silent for the hours the Settings page gives, the devices whose scans
// could not check some kind of update for its hours, the devices on which
// an update has waited too long, and the policies not doing their work.
// The second of each pair is how many of them became so after a moment,
// which is what somebody told at that moment has not heard of.
type attention struct {
	Silent, NewSilent       int
	Unchecked, NewUnchecked int
	Stuck, NewStuck         int
	Policies, NewPolicies   int
	// Checks is on how many devices a check tied to a package does not
	// hold, and ChecksNamed which are new, as "device: check".
	Checks, NewChecks int
	ChecksNamed       []string
	// Named is the policies that are new, with what is wrong with each:
	// they are few, where devices may be many.
	Named []string
}

func (a attention) fresh() int {
	return a.NewSilent + a.NewUnchecked + a.NewStuck + a.NewPolicies + a.NewChecks
}

// attentionOf counts what needs attention now, and what of it began to
// after since. A device is counted from the moment it had been silent, or
// not checked, or waiting, for as long as the settings say, and not from
// when that began: mail about it is sent once it is news.
func attentionOf(devices []Device, jobs []Job, cfg Settings, now, since time.Time) attention {
	var a attention
	rows, _ := deviceRows(devices, now)
	count := func(n, fresh *int, at time.Time) {
		if at.After(now) {
			return
		}
		*n++
		if at.After(since) {
			*fresh++
		}
	}
	for i := range devices {
		d, row := &devices[i], rows[i]
		if d.Revoked || !row.Reported {
			continue
		}
		if row.State == "not reporting" {
			count(&a.Silent, &a.NewSilent, d.LastSeen.Add(time.Duration(cfg.SilentHours)*time.Hour))
			continue
		}
		if !d.UncheckedSince.IsZero() {
			count(&a.Unchecked, &a.NewUnchecked, d.UncheckedSince.Add(time.Duration(cfg.UncheckedHours)*time.Hour))
		}
		if d.checksBroken() > 0 {
			var at time.Time
			for _, c := range d.CheckList() {
				if !c.Broken() {
					continue
				}
				if c.At.After(at) {
					at = c.At
				}
				if c.At.After(since) && len(a.ChecksNamed) < 20 {
					a.ChecksNamed = append(a.ChecksNamed, d.Name+": "+c.Name)
				}
			}
			count(&a.Checks, &a.NewChecks, at)
		}
		if cfg.StuckDays > 0 && !d.Oldest.IsZero() {
			count(&a.Stuck, &a.NewStuck, d.Oldest.Add(time.Duration(cfg.StuckDays)*24*time.Hour))
		}
	}
	for i := range jobs {
		j := &jobs[i]
		if !j.Policy || !j.Enabled || j.Trouble == "" {
			continue
		}
		a.Policies++
		if j.TroubleSince.After(since) {
			a.NewPolicies++
			if len(a.Named) < 20 {
				a.Named = append(a.Named, j.Title+": "+troubleWords(j.Trouble))
			}
		}
	}
	sort.Strings(a.Named)
	return a
}

// attentionLetter is the mail that tells of it: what is new first, each
// with where to see it, then how things stand in all.
func attentionLetter(a attention, cfg Settings, base string) (subject, text string) {
	are := func(n int, one, many string) string {
		if n == 1 {
			return "1 " + one
		}
		return fmt.Sprintf("%d %s", n, many)
	}
	link := func(path string) string {
		if base == "" {
			return ""
		}
		return "    " + base + path + "\n"
	}
	var heads []string
	var b strings.Builder
	b.WriteString("New since you were last told:\n\n")
	if n := a.NewSilent; n > 0 {
		heads = append(heads, are(n, "device stopped reporting", "devices stopped reporting"))
		fmt.Fprintf(&b, "  %s: nothing has come from %s for %d hours or longer.\n%s\n", are(n, "device has stopped reporting", "devices have stopped reporting"), map[bool]string{true: "it", false: "them"}[n == 1], cfg.SilentHours, link("/?of=state:silent"))
	}
	if n := a.NewUnchecked; n > 0 {
		heads = append(heads, are(n, "device could not check for updates", "devices could not check for updates"))
		fmt.Fprintf(&b, "  On %s some kind of update could not be checked for %d hours or longer, so nobody knows what is pending there.\n%s\n", are(n, "device", "devices"), cfg.UncheckedHours, link("/?of=state:unchecked"))
	}
	if n := a.NewStuck; n > 0 {
		heads = append(heads, are(n, "device with an update waiting too long", "devices with an update waiting too long"))
		fmt.Fprintf(&b, "  On %s an update has waited %d days or longer: nothing that runs is installing it.\n%s\n", are(n, "device", "devices"), cfg.StuckDays, link("/?of=state:stuck"))
	}
	if n := a.NewPolicies; n > 0 {
		heads = append(heads, are(n, "policy not doing its work", "policies not doing their work"))
		fmt.Fprintf(&b, "  %s:\n", are(n, "policy is not doing its work", "policies are not doing their work"))
		for _, name := range a.Named {
			b.WriteString("      " + name + "\n")
		}
		if n > len(a.Named) {
			fmt.Fprintf(&b, "      and %d more\n", n-len(a.Named))
		}
		b.WriteString(link("/policies") + "\n")
	}
	if n := a.NewChecks; n > 0 {
		heads = append(heads, are(n, "device where a check does not hold", "devices where a check does not hold"))
		fmt.Fprintf(&b, "  On %s a check tied to a package does not hold:\n", are(n, "device", "devices"))
		for _, name := range a.ChecksNamed {
			b.WriteString("      " + name + "\n")
		}
		b.WriteString(link("/package-checks") + "\n")
	}
	fmt.Fprintf(&b, "As things stand now, in all: %s, %s, %s, %s, %s.\n\n",
		are(a.Silent, "device has stopped reporting", "devices have stopped reporting"), are(a.Unchecked, "could not check for updates", "could not check for updates"),
		are(a.Stuck, "has an update waiting too long", "have an update waiting too long"), are(a.Policies, "policy is not doing its work", "policies are not doing their work"),
		are(a.Checks, "has a check that does not hold", "have a check that does not hold"))
	b.WriteString("This was sent by patchbreech because you asked, on your account page, to be told when updating stops somewhere. To stop it, untick that there.\n")
	return "Updating needs attention: " + strings.Join(heads, ", "), b.String()
}

// SetAlerts has an account told by mail when updating stops somewhere, or
// no longer. base is the portal's address as the person's browser knows it.
func (p *Portal) SetAlerts(name string, on bool, base string) error {
	p.mu.Lock()
	defer p.done()
	a := p.accounts[name]
	switch {
	case a == nil:
		return errors.New("there is no such account")
	case on && a.Email == "":
		return errors.New("give your account an email address first, above: that is where the mail goes")
	case on && !covers(roleLevel(p.roleLocked(a.Role), areaDevices), levelRead):
		return errors.New("your role may not see the devices, so there is nothing the mail could tell you of")
	case a.Alerts == on:
		return nil
	}
	a.Alerts, a.AlertsBase, a.AlertsTold, a.AlertsProblem = on, base, time.Time{}, ""
	if on {
		p.note(name, "Asked to be told by mail when updating stops somewhere")
	} else {
		a.AlertsBase = ""
		p.note(name, "Asked no longer to be told by mail when updating stops")
	}
	return p.saveAccounts()
}

// watchMail tells each account that asked what is new. It is called with
// no lock held: a mail server may take its time.
func (p *Portal) watchMail(now time.Time) {
	type who struct{ name, to, base, problem string }
	var ask []who
	told := map[string]time.Time{}
	p.mu.Lock()
	for name, a := range p.accounts {
		if !a.Alerts || a.Disabled {
			continue
		}
		w := who{name: name, to: a.Email, base: a.AlertsBase}
		switch {
		case a.Email == "":
			w.problem = "the account has no email address any more"
		case !covers(roleLevel(p.roleLocked(a.Role), areaDevices), levelRead):
			w.problem = "the account's role may no longer see the devices"
		}
		ask = append(ask, w)
		told[name] = a.AlertsTold
	}
	cfg := p.cfg()
	var jobs []Job
	for _, j := range p.jobs {
		jobs = append(jobs, *j)
	}
	p.done()
	if len(ask) == 0 {
		return
	}
	sort.Slice(ask, func(a, b int) bool { return ask[a].name < ask[b].name })
	devices := p.Devices()
	setup, setupErr := p.mailSetupOf()
	sent := map[string]bool{}
	problems := map[string]string{}
	for _, w := range ask {
		a := attentionOf(devices, jobs, cfg, now, told[w.name])
		if a.fresh() == 0 {
			continue
		}
		problem := w.problem
		if problem == "" && setupErr != nil {
			problem = setupErr.Error()
		}
		if problem == "" {
			subject, text := attentionLetter(a, cfg, w.base)
			ctx, cancel := context.WithTimeout(context.Background(), mailTimeout)
			if err := sendMail(ctx, setup, letter{To: w.to, Subject: subject, Text: text}); err != nil {
				problem = err.Error()
			}
			cancel()
		}
		if problem != "" {
			logs.Logf("warn", "Mail about what needs attention was not sent; it is tried again at the next look", "to", w.name, "why", problem)
			problems[w.name] = problem
			continue
		}
		logs.Logf("info", "Sent mail about what needs attention", "to", w.name, "new", a.fresh())
		sent[w.name] = true
	}
	if len(sent) == 0 && len(problems) == 0 {
		return
	}
	p.saved(func() {
		p.mu.Lock()
		defer p.done()
		changed := false
		for name, a := range p.accounts {
			switch {
			case sent[name]:
				a.AlertsTold, a.AlertsProblem, changed = now, "", true
			case problems[name] != "" && a.AlertsProblem != text.Clip(problems[name], 300):
				a.AlertsProblem, changed = text.Clip(problems[name], 300), true
			}
		}
		if changed {
			p.saveAccounts()
		}
	})
}
