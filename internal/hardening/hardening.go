// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

// Package hardening checks how a machine is set up: a script gathers the
// facts and a table of checks reads them.
package hardening

import (
	"context"
	_ "embed"
	"flag"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/environ"
	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// Compliance: how a machine is configured, checked against a set of
// security settings.
//
// With each scan an agent also answers a list of questions about the
// machine's configuration: how its SSH server is set, who can sign in, who
// owns the files that guard accounts, what the kernel does with network
// traffic, whether a firewall filters, and so on. Each check is patchbreech's
// own, written from the documentation of the system and of the program it
// asks about; none is taken from a published benchmark, and a result says
// nothing about conformance to one.
//
// Every check only reads. The facts come from one script that runs through
// an Executor, so the same checks work on the machine an agent runs on and on
// a device it reaches over SSH. A check that cannot be sure of its answer
// says so and why: it never passes by default.

// complianceCatalog names this set of checks. It changes when a check is
// added, removed or decides differently, so that two reports can be told
// apart when their results differ for that reason alone.
const complianceCatalog = "linux-1"

// verdict is what a check's function returns.
type verdict struct{ status, found, fix, reason string }

func passed(found string) verdict { return verdict{status: model.CompliancePassed, found: found} }
func failed(found, fix string) verdict {
	return verdict{status: model.ComplianceFailed, found: found, fix: fix}
}
func notApplicable(why string) verdict {
	return verdict{status: model.ComplianceNotApplied, reason: why}
}
func notChecked(why string) verdict     { return verdict{status: model.ComplianceNotChecked, reason: why} }
func (v verdict) is(status string) bool { return v.status == status }

// complianceCheck is one entry in the table of checks.
type complianceCheck struct {
	id, group, title, why string
	refs                  []string
	run                   func(f facts) verdict
}

//go:embed facts.sh
var complianceScript string

// Off turns the checks off, for --no-compliance.
var Off bool

// Flag adds the flag that turns the checks off.
func Flag() {
	flag.BoolVar(&Off, "no-compliance", environ.Bool("NO_COMPLIANCE"), "do not check the machine's security settings")
}

// fact is the answer to one question the facts script asked: what the
// command printed and the status it exited with.
type fact struct {
	status int
	out    string
}

// facts is everything the script learned about one machine.
type facts struct {
	m map[string]fact
	// complete says the script ran to its end.
	complete bool
}

const factMark = "@@pbc@@ "

// parseFacts reads what the facts script printed.
func parseFacts(out string) facts {
	f := facts{m: map[string]fact{}}
	var name string
	var cur fact
	var body []string
	flush := func() {
		if name != "" {
			cur.out = strings.TrimRight(strings.Join(body, "\n"), "\n")
			f.m[name] = cur
		}
	}
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
		if rest, ok := strings.CutPrefix(line, factMark); ok {
			flush()
			name, body, cur = "", nil, fact{}
			w := strings.Fields(rest)
			if len(w) != 2 {
				continue
			}
			n, err := strconv.Atoi(w[1])
			if err != nil {
				continue
			}
			name, cur.status = w[0], n
			continue
		}
		body = append(body, line)
	}
	flush()
	_, f.complete = f.m["end"]
	return f
}

// ok returns what a command printed, if it ran and succeeded.
func (f facts) ok(name string) (string, bool) {
	x, has := f.m[name]
	return x.out, has && x.status == 0
}

// lines returns the non-empty lines a command printed, if it succeeded.
func (f facts) lines(name string) ([]string, bool) {
	out, ok := f.ok(name)
	if !ok {
		return nil, false
	}
	var list []string
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			list = append(list, l)
		}
	}
	return list, true
}

// root says whether the facts were read as root.
func (f facts) root() bool {
	out, ok := f.ok("uid")
	return ok && strings.TrimSpace(out) == "0"
}

// missing says the command for a fact was not found on the machine.
func (f facts) missing(name string) bool {
	x, has := f.m[name]
	return has && x.status == 127
}

// absent says a fact's command failed because the file it reads is not there.
func (f facts) absent(name string) bool {
	x, has := f.m[name]
	return has && x.status != 0 && x.status != 127 && strings.Contains(x.out, "No such file or directory")
}

// trouble says, for a reader, why a fact could not be had. what names the
// thing that was asked, such as "the SSH server's settings".
func (f facts) trouble(name, what string) string {
	x, has := f.m[name]
	var why string
	switch {
	case !has:
		why = "The machine gave no answer about " + what + "."
	case x.status == 127:
		why = "The program that reports " + what + " is not installed."
	default:
		said := text.Clip(text.FirstLine(strings.TrimSpace(x.out)), 200)
		if said == "" {
			said = "exit status " + strconv.Itoa(x.status)
		}
		why = "Reading " + what + " failed: " + said + "."
	}
	if !f.root() {
		why += " patchbreech was not running as root here, which this needs."
	}
	return why
}

// unreadable says, for a reader, that one file could not be examined.
func (f facts) unreadable(p, said string) string {
	why := "Reading " + p + " failed: " + text.Clip(said, 200) + "."
	if !f.root() {
		why += " patchbreech was not running as root here, which this needs."
	}
	return why
}

// systemIDs lists what the system calls itself and what it says it is like,
// from its os-release file: "ubuntu" and "debian", say.
func (f facts) systemIDs() map[string]bool {
	ids := map[string]bool{}
	out, _ := f.ok("osrelease")
	for _, line := range strings.Split(out, "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok || key != "ID" && key != "ID_LIKE" {
			continue
		}
		for _, w := range strings.Fields(strings.Trim(value, `"'`)) {
			ids[strings.ToLower(w)] = true
		}
	}
	return ids
}

// Check runs every check on one machine, reached through an Executor.
// It returns nothing when the checks are turned off or when there are none
// for that kind of machine: there are sets for Linux, FreeBSD and Windows
// (systems.go).
func Check(ctx context.Context, x hostos.Executor, local bool) *model.Compliance {
	if Off || local && !complianceLocal[runtime.GOOS] {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	// The script reports each command's failure itself, so only its output
	// matters here: one that never ran leaves nothing to judge.
	var out string
	if local && runtime.GOOS == "windows" {
		out, _ = hostos.Powershell(ctx, x, complianceWindowsScript)
	} else {
		out, _ = x.Run(ctx, "sh", "-c", complianceUnixScript())
	}
	return judge(parseFacts(out))
}

// judge decides every check from the facts.
func judge(f facts) *model.Compliance {
	catalog, checks := complianceSet(f)
	if checks == nil {
		return nil
	}
	c := &model.Compliance{Catalog: catalog}
	for _, check := range checks {
		v := notChecked("The machine stopped answering before every fact was read, so nothing was judged.")
		if f.complete {
			v = runCheck(check, f)
		}
		c.Results = append(c.Results, model.ComplianceResult{
			ID: check.id, Group: check.group, Title: check.title, Why: check.why, Refs: check.refs,
			Status: v.status, Found: text.Clip(v.found, 600), Fix: text.Clip(v.fix, 600), Reason: text.Clip(v.reason, 600),
		})
	}
	return c
}

// runCheck runs one check. A check that breaks is a check that could not be
// made, never one that passed.
func runCheck(check complianceCheck, f facts) (v verdict) {
	defer func() {
		if r := recover(); r != nil {
			v = notChecked(fmt.Sprintf("patchbreech's own check failed (%v). Please report this.", r))
		}
	}()
	return check.run(f)
}

// Print writes the results for a person: the totals, then every
// check that failed or could not be made.
func Print(c *model.Compliance) {
	if c == nil {
		return
	}
	n := c.Tally()
	fmt.Printf("\nsecurity settings: %d passed, %d failed, %d could not be checked, %d do not apply\n",
		n[model.CompliancePassed], n[model.ComplianceFailed], n[model.ComplianceNotChecked], n[model.ComplianceNotApplied])
	for _, r := range c.Results {
		switch r.Status {
		case model.ComplianceFailed:
			fmt.Printf("  failed       %s: %s\n               found: %s\n               fix: %s\n", r.ID, r.Title, r.Found, r.Fix)
		case model.ComplianceNotChecked:
			fmt.Printf("  not checked  %s: %s\n               %s\n", r.ID, r.Title, r.Reason)
		}
	}
}
