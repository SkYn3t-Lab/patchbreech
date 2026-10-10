// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"regexp"
	"sort"
	"strings"
)

// pkgProvider covers FreeBSD's pkg. From FreeBSD 15 the base system is
// packaged too, so on those systems this one update type covers the
// operating system as well as the applications.
type pkgProvider struct{ x Executor }

func (pkgProvider) Name() string { return "pkg" }

// Present asks pkg whether it is set up. On a machine where it has never
// been used, the command is only a stub that would offer to install the
// real one; "-N" makes it answer instead of asking.
func (p pkgProvider) Present(ctx context.Context) bool {
	_, err := p.x.Run(ctx, "pkg", "-N")
	return err == nil
}

// A dry run lists what would change under a heading for each kind:
//
//	Installed packages to be UPGRADED:
//		curl: 8.14.1 -> 8.16.0 [FreeBSD-ports]
//
// Only that heading's lines are updates. The others are packages that would
// be added, removed or put back as a consequence.
var pkgLine = regexp.MustCompile(`^\s+(\S+): (\S+) -> (\S+)`)

// Scan reads the package lists as they stand ("-U"); it does not refresh
// them, which needs root. It simulates, so it changes nothing.
func (p pkgProvider) Scan(ctx context.Context) ([]Update, error) {
	out, err := p.x.Run(ctx, "pkg", "upgrade", "-n", "-U")
	if err != nil && exitCode(err) != 1 {
		return nil, err
	}
	found := parsePkg(out)
	if len(found) == 0 {
		return nil, nil
	}
	// Packages whose installed version has a published security problem,
	// if the list of those has been fetched. What the new version is still
	// open to is then taken away: installing the update does not fix that.
	audit, _ := p.x.Run(ctx, "pkg", "audit")
	open := parsePkgAudit(audit)
	var ask []string
	for i := range found {
		if ids, ok := open[found[i].Name+"-"+found[i].Current]; ok {
			found[i].Security = true
			found[i].CVEs = ids
			if len(ids) > 0 {
				ask = append(ask, found[i].Name+"-"+found[i].Target)
			}
		}
	}
	if len(ask) > 0 {
		after, _ := p.x.Run(ctx, "pkg", append([]string{"audit"}, ask...)...)
		still := parsePkgAudit(after)
		for i := range found {
			if left, ok := still[found[i].Name+"-"+found[i].Target]; ok {
				found[i].CVEs = notIn(found[i].CVEs, left)
			}
		}
	}
	return found, nil
}

func parsePkg(out string) []Update {
	var found []Update
	upgrades := false
	for _, line := range strings.Split(out, "\n") {
		if !strings.HasPrefix(line, "\t") && !strings.HasPrefix(line, " ") {
			if strings.TrimSpace(line) != "" {
				// pkg has a second heading with these last words, "New
				// groups to be UPGRADED", over names of groups of packages:
				// a group is not an update of an installed package.
				upgrades = strings.HasPrefix(line, "Installed packages to be UPGRADED")
			}
			continue
		}
		if m := pkgLine.FindStringSubmatch(line); upgrades && m != nil {
			found = append(found, Update{Provider: "pkg", Name: m[1], Current: m[2], Target: m[3]})
		}
	}
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	return found
}

// Refresh downloads the current package lists and the list of published
// security problems.
func (p pkgProvider) Refresh(ctx context.Context) error {
	if _, err := p.x.Run(ctx, "pkg", "update", "-q"); err != nil {
		return err
	}
	p.x.Run(ctx, "pkg", "audit", "-F", "-q")
	return nil
}

// Apply upgrades the named packages, with whatever they depend on.
func (p pkgProvider) Apply(ctx context.Context, updates []Update) error {
	_, err := p.ApplyPrinted(ctx, updates)
	return err
}

// ApplyPrinted is Apply that also hands back what pkg printed, which is
// read when pkg ends without an error too: see Remarks.
func (p pkgProvider) ApplyPrinted(ctx context.Context, updates []Update) (string, error) {
	kept := &keeper{x: p.x}
	_, err := kept.Run(joined(ctx), "pkg", append([]string{"upgrade", "-y", "-U"}, names(updates)...)...)
	return kept.printed, err
}

// What pkg does when a package's script fails, as seen on FreeBSD 15 with
// pkg run as Apply runs it (testdata/pkg-failed-pre.txt and
// testdata/pkg-failed-post.txt). It names each package as it comes to it,
//
//	[1/2] Upgrading curl from 8.14.1 to 8.16.0...
//
// and what a package's script prints follows, then one line of pkg's own,
// "pkg: PRE-INSTALL script failed" or "pkg: POST-INSTALL script failed". A
// script that runs before the files are put on stops the whole run with
// status 3, and no package of it is upgraded. One that runs afterward
// stops nothing: the package is at the new version, pkg goes on to the
// next and ends with status 0.
var (
	pkgUpgrading    = regexp.MustCompile(`^\[\d+/\d+\] Upgrading (\S+) from \S+ to \S+\.\.\.$`)
	pkgScriptFailed = regexp.MustCompile(`^pkg: \S+ script failed$`)
)

// pkgSaid finds what an install printed while it was on one package, if
// pkg said there that a script failed: the lines from where pkg named the
// package to that line of pkg's, without pkg's own lines of progress.
func pkgSaid(printed, name string) string {
	var said []string
	on := false
	for _, l := range strings.Split(printed, "\n") {
		if m := pkgUpgrading.FindStringSubmatch(l); m != nil {
			on, said = m[1] == name, nil
			continue
		}
		if !on || strings.HasPrefix(l, "[") {
			continue
		}
		said = append(said, strings.TrimSpace(l))
		if pkgScriptFailed.MatchString(l) {
			if len(said) > 5 {
				said = said[len(said)-5:]
			}
			return strings.Join(said, "; ")
		}
	}
	return ""
}

// WordsFor is what a failed install printed about one package.
func (pkgProvider) WordsFor(printed, name string) string { return pkgSaid(printed, name) }

// Remarks is what an install printed about each package's script. Only
// what is recorded as installed gets it.
func (pkgProvider) Remarks(printed string, asked []Update) map[string]string {
	out := map[string]string{}
	for _, u := range asked {
		if words := pkgSaid(printed, u.Name); words != "" {
			out[u.Name] = words
		}
	}
	return out
}
