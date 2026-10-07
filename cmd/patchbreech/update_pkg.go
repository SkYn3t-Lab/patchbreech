// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: AGPL-3.0-only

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
	// Packages with a published security problem, if the list of those has
	// been fetched. Each line is a name and version joined by a hyphen.
	if audit, _ := p.x.Run(ctx, "pkg", "audit", "-q"); audit != "" {
		for i := range found {
			if strings.Contains("\n"+audit, "\n"+found[i].Name+"-"+found[i].Current+"\n") {
				found[i].Security = true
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
				upgrades = strings.Contains(line, "to be UPGRADED")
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
	_, err := p.x.Run(ctx, "pkg", append([]string{"upgrade", "-y", "-U"}, names(updates)...)...)
	return err
}
