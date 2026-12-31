// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// pkgProvider covers FreeBSD's pkg. From FreeBSD 15 the base system is
// packaged too, so on those systems this one update type covers the
// operating system as well as the applications.
type pkgProvider struct{ x hostos.Executor }

func (pkgProvider) Name() string { return "pkg" }

// Present asks pkg whether it is set up. On a machine where it has never
// been used, the command is only a stub that would offer to install the
// real one; "-N" makes it answer instead of asking.
func (p pkgProvider) Present(ctx context.Context) bool {
	// Not on OPNsense, pfSense or TrueNAS, which are updated as a whole, nor
	// on illumos and Solaris, whose "pkg" is another program.
	switch systemOf(ctx, p.x) {
	case onOPNsense, onPfSense, onTrueNAS, onSunOS:
		return false
	}
	_, err := p.x.Run(ctx, "pkg", "-N")
	return err == nil
}

// pkgListsGone says whether pkg had no package lists it can read. On DragonFly
// BSD it warns that an update of them is required, calls everything up to date
// and ends without an error. On FreeBSD it says that it makes a list anew, which
// leaves it empty, and from then on ends with status 1 and not one word.
func pkgListsGone(printed string, err error) bool {
	return strings.Contains(printed, "'pkg update' required") || strings.Contains(printed, "need to re-create repo") ||
		exitCode(err) == 1 && strings.TrimSpace(printed) == ""
}

// upgrade runs "pkg upgrade" on the package lists as they stand ("-U"). pkg
// updates itself before anything else, and a newer pkg may not be able to read
// the lists the older one fetched (seen from 1.21 and from 2.4 to 2.9). They are
// then fetched again, which needs root, and the command is run once more.
func (p pkgProvider) upgrade(ctx context.Context, args ...string) (out, printed string, err error) {
	args = append([]string{"upgrade"}, args...)
	k := &keeper{x: p.x}
	out, err = k.Run(ctx, "pkg", args...)
	if k.printed == "" {
		k.printed = out
	}
	if !pkgListsGone(k.printed, err) {
		return out, k.printed, err
	}
	first := k.printed
	if err := p.Refresh(ctx); err != nil {
		return out, first, err
	}
	out, err = k.Run(ctx, "pkg", args...)
	if k.printed == "" {
		k.printed = out
	}
	if pkgListsGone(k.printed, err) {
		why := errors.New("pkg cannot read its lists of packages. Run \"pkg update -f\" on the machine to see why")
		if err != nil {
			why = fmt.Errorf("%w (%w)", why, err)
		}
		err = why
	}
	return out, first + k.printed, err
}

// A dry run lists what would change under a heading for each kind:
//
//	Installed packages to be UPGRADED:
//		curl: 8.14.1 -> 8.16.0 [FreeBSD-ports]
//
// Only that heading's lines are updates. The others are packages that would
// be added, removed or put back as a consequence.
var pkgLine = regexp.MustCompile(`^\s+(\S+): (\S+) -> (\S+)`)

// Scan reads the package lists as they stand and refreshes them only when pkg
// cannot read them. It simulates, so it changes nothing.
func (p pkgProvider) Scan(ctx context.Context) ([]model.Update, error) {
	out, _, err := p.upgrade(ctx, "-n", "-U")
	if err != nil && exitCode(err) != 1 {
		return nil, err
	}
	found, odd := readPkg(out)
	odd.Say("pkg", len(found))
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

func parsePkg(out string) []model.Update {
	found, _ := readPkg(out)
	return found
}

// pkgHeading is the line over each kind of change, as pkg's own code has
// them: "Installed packages to be UPGRADED:", "New packages to be
// INSTALLED:", "Installed packages LOCKED:" and the rest.
var pkgHeading = regexp.MustCompile(`^(Installed|New) (packages|groups) (to be [A-Z]+|LOCKED):`)

// pkgKnown is the other lines pkg prints at the margin around the list,
// which are no rows and no headings: what it is doing, and its summary.
var pkgKnown = regexp.MustCompile(`^(Checking for upgrades|Checking integrity|Updating .* repository catalog|Fetching |Processing |All repositories are up to date|.* repository is up to date|The following \d+ package\(s\) will be affected|Number of packages to be |The process will require |The operation will free |\d[\d.]* ?[kKMGT]?i?B to be downloaded|Updating database digests format|WARNING: \d+ package\(s\) have known vulnerabilities|Your packages are up to date|pkg: No packages available to upgrade)`)

// readPkg reads the list of a dry run. The updates are the rows under the
// one heading; a section ends at the next heading and nowhere else, so a
// line at the margin that is neither a heading nor one of pkg's own lines
// is counted and the rows after it are still read, as is a row under the
// heading that cannot be read.
func readPkg(out string) (found []model.Update, odd unread) {
	upgrades := false
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, " \t\r")
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "\t") && !strings.HasPrefix(line, " ") {
			switch {
			case pkgHeading.MatchString(line):
				// pkg has a second heading with these last words, "New
				// groups to be UPGRADED", over names of groups of packages:
				// a group is not an update of an installed package.
				upgrades = strings.HasPrefix(line, "Installed packages to be UPGRADED")
			case pkgKnown.MatchString(line):
			default:
				odd.add(line)
			}
			continue
		}
		if !upgrades {
			continue
		}
		if m := pkgLine.FindStringSubmatch(line); m != nil {
			found = append(found, model.Update{Provider: "pkg", Name: m[1], Current: m[2], Target: m[3]})
		} else {
			odd.add(line)
		}
	}
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	return found, odd
}

// pkgNewerSystem is pkg's refusal of a repository whose packages were built on
// a newer release than the machine's, such as 15.1 for a 15.0. pkg.conf(5) has
// IGNORE_OSVERSION against it, which is the owner's to set.
var pkgNewerSystem = regexp.MustCompile(`repository (\S+) contains packages for wrong OS version`)

// Refresh downloads the current package lists and the list of published
// security problems.
func (p pkgProvider) Refresh(ctx context.Context) error {
	k := &keeper{x: p.x}
	if _, err := k.Run(ctx, "pkg", "update", "-q"); err != nil {
		if m := pkgNewerSystem.FindStringSubmatch(k.printed + "\n" + err.Error()); m != nil {
			return fmt.Errorf("the packages of the repository %s are built for a newer release of FreeBSD than this machine has, so pkg does not take its list. Upgrade FreeBSD first: until then no updates from that repository are found (pkg: %s)", m[1], m[0])
		}
		return err
	}
	p.x.Run(ctx, "pkg", "audit", "-F", "-q")
	return nil
}

// Apply upgrades the named packages, with whatever they depend on.
func (p pkgProvider) Apply(ctx context.Context, updates []model.Update) error {
	_, err := p.ApplyPrinted(ctx, updates)
	return err
}

// ApplyPrinted is Apply that also hands back what pkg printed, which is
// read when pkg ends without an error too: see Remarks.
func (p pkgProvider) ApplyPrinted(ctx context.Context, updates []model.Update) (string, error) {
	_, printed, err := p.upgrade(Joined(ctx), append([]string{"-y", "-U"}, Names(updates)...)...)
	return printed, err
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
func (pkgProvider) Remarks(printed string, asked []model.Update) map[string]string {
	out := map[string]string{}
	for _, u := range asked {
		if words := pkgSaid(printed, u.Name); words != "" {
			out[u.Name] = words
		}
	}
	return out
}
