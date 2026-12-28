// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"os/exec"
	"regexp"
	"sort"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/support"
)

// exitCode is the status a command ended with, or -1 if it never ran.
func exitCode(err error) int {
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode()
	}
	var inside *errExit // of a command run in a container
	if errors.As(err, &inside) {
		return inside.Status
	}
	if err == nil {
		return 0
	}
	return -1
}

// dnfProvider covers Fedora, Red Hat Enterprise Linux and their relatives.
type dnfProvider struct{ x hostos.Executor }

func (dnfProvider) Name() string { return "dnf" }

func (p dnfProvider) Present(ctx context.Context) bool {
	_, err := p.x.Run(ctx, "dnf", "--version")
	return err == nil
}

// Check runs "dnf check-update", which ends with status 100 when there are
// updates and 0 when there are none; anything else is a failure.
func (p dnfProvider) Check(ctx context.Context, extra ...string) (map[string]string, error) {
	out, err := p.dnf(ctx, append([]string{"-q", "check-update"}, extra...)...)
	if code := exitCode(err); code != 0 && code != 100 {
		return nil, err
	}
	return dnfList("dnf", out), nil
}

// parseDnfCheck is the updates in what "check-update" printed, by
// "name.arch".
func parseDnfCheck(out string) map[string]string {
	found, _ := readDnfCheck(out)
	return found
}

// dnfRowName is the first field of a row: a name, a dot and an
// architecture.
var dnfRowName = regexp.MustCompile(`^[^\s.][^\s]*\.[A-Za-z0-9_]+$`)

// readDnfCheck reads the list "check-update" prints, of dnf and of yum:
// rows of "name.arch  version  repository".
//
// A row is not always one line. dnf fits the list into columns worked out
// from everything in it, and a value wider than its column is followed by
// a new line, the rest of the row going beneath it, indented. One long
// package name anywhere in the list narrows the other columns and can
// break a row that was whole the day before. So a line that begins at the
// margin starts a row, and a line that begins with white space carries on
// the row above it until that has its three fields.
//
// What else dnf prints there is known and passed over: the heading
// "Obsoleting Packages", after which come pairs of packages that are not
// this list's, and the lines about a kernel that begin "Security:".
//
// A line that is none of these is never where the reading stops: it is
// counted, with a row that was left short, and the rest of the list is read.
// The count is for the log, so that a list that could not all be read is
// seen to be so.
func readDnfCheck(out string) (found map[string]string, odd unread) {
	found = map[string]string{}
	var row []string
	// end closes the row being read, which is whole only with three fields.
	end := func() {
		if len(row) > 0 {
			odd.add(strings.Join(row, " "))
		}
		row = nil
	}
	take := func(fields []string, line string) {
		row = append(row, fields...)
		switch {
		case len(row) == 3 && strings.ContainsAny(row[1], "0123456789"):
			found[row[0]] = row[1]
			row = nil
		case len(row) >= 3:
			odd.add(strings.Join(row, " "))
			row = nil
		}
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, " \t\r")
		f := strings.Fields(line)
		if len(f) == 0 {
			end()
			continue
		}
		indented := line[0] == ' ' || line[0] == '\t'
		switch {
		case indented && len(row) > 0:
			take(f, line)
		case line == "Obsoleting Packages":
			end()
			// The rest is that section's, to its end.
			return found, odd
		case strings.HasPrefix(line, "Security: "):
			end()
		case !indented && dnfRowName.MatchString(f[0]) && len(f) <= 3:
			end()
			take(f, line)
		default:
			end()
			odd.add(line)
		}
	}
	end()
	return found, odd
}

// dnfList reads a list and says in the log what of it could not be read.
func dnfList(kind, out string) map[string]string {
	found, odd := readDnfCheck(out)
	odd.Say(kind, len(found))
	return found
}

// rpmInstalled asks the rpm database for the installed version of every
// package, by its name written as asked: "name.arch" as dnf and yum name an
// update, or the name alone as zypper does. A package installed in several
// versions at once, as kernels are, is there at its newest: that is the one
// an update takes the place of, and rpm lists them in no promised order.
func rpmInstalled(ctx context.Context, x hostos.Executor, name string) map[string]string {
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
			if d, answered := support.RpmCompare(f[1], have); answered && d < 0 {
				continue
			}
		}
		installed[f[0]] = f[1]
	}
	return installed
}

// Scan lists packages with a newer version, marks the ones a security
// advisory covers, and reads the installed versions from the rpm database.
func (p dnfProvider) Scan(ctx context.Context) ([]model.Update, error) {
	all, err := p.Check(ctx)
	if err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, nil
	}
	security, _ := p.Check(ctx, "--security")
	installed := rpmInstalled(ctx, p.x, rpmNameArch)
	var found []model.Update
	for name, target := range all {
		_, sec := security[name]
		found = append(found, model.Update{Provider: "dnf", Name: name, Current: installed[name], Target: target, Security: sec})
	}
	p.fixed(ctx).mark(found, byName)
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	return found, nil
}

// Refresh downloads the current package lists. A repository may be passed
// over when it cannot be reached (skip_if_unavailable, which dnf 5 assumes
// of every one), and dnf then ends without an error. So the lists are
// fetched first, as many as can be, and dnf is then asked again with no
// repository passed over: it has those it could reach and ends with an
// error for one it has not.
func (p dnfProvider) Refresh(ctx context.Context) error {
	if _, err := p.dnf(ctx, "-q", "makecache", "--refresh"); err != nil {
		return err
	}
	_, err := p.dnf(ctx, "-q", "--setopt=*.skip_if_unavailable=0", "makecache")
	return err
}

// Apply upgrades the named packages, with whatever they depend on.
func (p dnfProvider) Apply(ctx context.Context, updates []model.Update) error {
	_, err := p.ApplyPrinted(ctx, updates)
	return err
}

// ApplyPrinted is Apply that also hands back what dnf printed, which is
// read when dnf ends without an error too: see Remarks.
func (p dnfProvider) ApplyPrinted(ctx context.Context, updates []model.Update) (string, error) {
	// Not quietly: asked to be quiet, dnf leaves out everything a
	// package's script printed, and that is where a failure's cause is.
	args := []string{"-y", "upgrade"}
	for _, u := range updates {
		args = append(args, u.Name)
	}
	kept := &keeper{x: p.x}
	p.x = kept
	_, err := p.dnf(Joined(ctx), args...)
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
func (dnfProvider) Remarks(printed string, asked []model.Update) map[string]string {
	said, out := dnfSaid(printed), map[string]string{}
	for _, u := range asked {
		if lines := said[rpmBare(u.Name)]; len(lines) > 0 {
			out[u.Name] = strings.Join(lines, "; ")
		}
	}
	return out
}
