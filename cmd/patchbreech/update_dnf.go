// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"errors"
	"os/exec"
	"regexp"
	"sort"
	"strings"
)

// exitCode is the status a command ended with, or -1 if it never ran.
func exitCode(err error) int {
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode()
	}
	if err == nil {
		return 0
	}
	return -1
}

// dnfProvider covers Fedora, Red Hat Enterprise Linux and their relatives.
type dnfProvider struct{ x Executor }

func (dnfProvider) Name() string { return "dnf" }

func (p dnfProvider) Present(ctx context.Context) bool {
	_, err := p.x.Run(ctx, "dnf", "--version")
	return err == nil
}

// check runs "dnf check-update", which ends with status 100 when there are
// updates and 0 when there are none; anything else is a failure.
func (p dnfProvider) check(ctx context.Context, extra ...string) (map[string]string, error) {
	out, err := p.dnf(ctx, append([]string{"-q", "check-update"}, extra...)...)
	if code := exitCode(err); code != 0 && code != 100 {
		return nil, err
	}
	return parseDnfCheck(out), nil
}

// parseDnfCheck reads lines of "name.arch  version  repository". The list
// ends at the first heading, such as the one above obsoleted packages.
func parseDnfCheck(out string) map[string]string {
	found := map[string]string{}
	started := false
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) == 3 && strings.Contains(f[0], ".") {
			found[f[0]] = f[1]
			started = true
		} else if started && len(f) > 0 {
			break
		}
	}
	return found
}

// rpmInstalled asks the rpm database for the installed version of every
// package, by its name written as asked: "name.arch" as dnf and yum name an
// update, or the name alone as zypper does. A package installed in several
// versions at once, as kernels are, is there at its newest: that is the one
// an update takes the place of, and rpm lists them in no promised order.
func rpmInstalled(ctx context.Context, x Executor, name string) map[string]string {
	out, err := x.Run(ctx, "rpm", "-qa", "--qf", name+` %|EPOCH?{%{EPOCH}:}:{}|%{VERSION}-%{RELEASE}\n`)
	if err != nil {
		return map[string]string{}
	}
	return parseRpmInstalled(out)
}

const (
	rpmNameArch = "%{NAME}.%{ARCH}"
	rpmName     = "%{NAME}"
)

func parseRpmInstalled(out string) map[string]string {
	installed := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		if have, ok := installed[f[0]]; ok {
			if d, answered := lifeRpmCompare(f[1], have); answered && d < 0 {
				continue
			}
		}
		installed[f[0]] = f[1]
	}
	return installed
}

// Scan lists packages with a newer version, marks the ones a security
// advisory covers, and reads the installed versions from the rpm database.
func (p dnfProvider) Scan(ctx context.Context) ([]Update, error) {
	all, err := p.check(ctx)
	if err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, nil
	}
	security, _ := p.check(ctx, "--security")
	installed := rpmInstalled(ctx, p.x, rpmNameArch)
	var found []Update
	for name, target := range all {
		_, sec := security[name]
		found = append(found, Update{Provider: "dnf", Name: name, Current: installed[name], Target: target, Security: sec})
	}
	p.fixed(ctx).mark(found, byName)
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	return found, nil
}

// Refresh downloads the current package lists.
func (p dnfProvider) Refresh(ctx context.Context) error {
	_, err := p.dnf(ctx, "-q", "makecache", "--refresh")
	return err
}

// Apply upgrades the named packages, with whatever they depend on.
func (p dnfProvider) Apply(ctx context.Context, updates []Update) error {
	_, err := p.ApplyPrinted(ctx, updates)
	return err
}

// ApplyPrinted is Apply that also hands back what dnf printed, which is
// read when dnf ends without an error too: see Remarks.
func (p dnfProvider) ApplyPrinted(ctx context.Context, updates []Update) (string, error) {
	// Not quietly: asked to be quiet, dnf leaves out everything a
	// package's script printed, and that is where a failure's cause is.
	args := []string{"-y", "upgrade"}
	for _, u := range updates {
		args = append(args, u.Name)
	}
	kept := &keeper{x: p.x}
	p.x = kept
	_, err := p.dnf(joined(ctx), args...)
	return kept.printed, err
}

// What dnf prints of a package whose script failed, as seen on Rocky Linux
// 9 with dnf run as Apply runs it (testdata/dnf-failed-pre.txt and
// testdata/dnf-failed-post.txt): the step it is at, "  Running scriptlet:
// <package>  2/4", what the script printed, rpm's line that the script
// failed, and a line of its own, "Error in PREIN scriptlet in rpm package
// <name>", with the package's name alone. A script that runs before the files are put
// on (PREIN) stops the package: dnf then says "Error: Transaction failed",
// lists the package under "Failed:" at both versions and ends with status
// 1. One that runs afterward (POSTIN) does not: the package is listed
// under "Upgraded:", dnf ends with status 0 and rpm has the new version.
var dnfScriptlet = regexp.MustCompile(`^Error in (\S+) scriptlet in rpm package (\S+)$`)

// rpmBare is the name of a package without the architecture an update of
// dnf's is named with: "bash.x86_64" is "bash".
func rpmBare(name string) string {
	if i := strings.LastIndex(name, "."); i > 0 {
		return name[:i]
	}
	return name
}

// dnfSaid gives, for each package dnf printed a script's error of, the
// lines that say so.
func dnfSaid(printed string) map[string][]string {
	said := map[string][]string{}
	lines := strings.Split(printed, "\n")
	for i, l := range lines {
		m := dnfScriptlet.FindStringSubmatch(strings.TrimSpace(l))
		if m == nil {
			continue
		}
		// Before dnf's line stand what the script printed and rpm's own
		// line, back to the line of the step dnf was at.
		about := []string{m[0]}
		for j := i - 1; j >= 0 && len(about) < 5 && !dnfStep.MatchString(lines[j]) && !dnfScriptlet.MatchString(lines[j]); j-- {
			about = append([]string{strings.TrimSpace(lines[j])}, about...)
		}
		said[m[2]] = append(said[m[2]], about...)
	}
	return said
}

// dnfStep is a line that names the step dnf is at: "  Running scriptlet:
// <package>  2/4".
var dnfStep = regexp.MustCompile(`^  [A-Z][a-z]+( [a-z]+)? *: `)

// WordsFor is what a failed install printed about one package.
func (dnfProvider) WordsFor(printed, name string) string {
	return strings.Join(dnfSaid(printed)[rpmBare(name)], "; ")
}

// Remarks is what an install printed about each package it was asked for.
// Only what is recorded as installed gets it.
func (dnfProvider) Remarks(printed string, asked []Update) map[string]string {
	said, out := dnfSaid(printed), map[string]string{}
	for _, u := range asked {
		if lines := said[rpmBare(u.Name)]; len(lines) > 0 {
			out[u.Name] = strings.Join(lines, "; ")
		}
	}
	return out
}
