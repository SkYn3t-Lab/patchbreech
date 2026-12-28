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
	"strconv"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// The kinds of update of OpenBSD: its packages, its base system patched as a
// whole by syspatch, and the next release, which is only reported.
const (
	openbsdPkgKind     = "openbsd-pkg"
	syspatchKind       = "syspatch"
	openbsdReleaseKind = "openbsd-release"
)

// openbsdReleaseByHand is why the next release is listed and not installed.
const openbsdReleaseByHand = "patchbreech does not upgrade a whole release. Run sysupgrade on the machine when you choose to."

func init() { ReportOnlyKinds[openbsdReleaseKind] = true }

// systemIs asks the machine which system it is, for the tools that other
// systems have under the same name.
func systemIs(ctx context.Context, x hostos.Executor, system string) bool {
	out, err := x.Run(ctx, "uname", "-s")
	return err == nil && strings.TrimSpace(out) == system
}

// splitFirstVersion splits a package name of OpenBSD, "curl-8.9.0p0" or
// "vim-9.1.0-gtk3", at the first hyphen a digit follows (packages-specs(7),
// and splitname in OpenBSD/PackageName.pm). A flavor is written back the way
// pkg_add takes it, "vim--gtk3".
var openbsdFull = regexp.MustCompile(`^(.+?)-(\d[^-]*)(?:-(.+))?$`)

func openbsdSplit(full string) (name, version string, ok bool) {
	m := openbsdFull.FindStringSubmatch(full)
	if m == nil {
		return "", "", false
	}
	if m[3] != "" {
		return m[1] + "--" + m[3], m[2], true
	}
	return m[1], m[2], true
}

// openbsdJoin is openbsdSplit the other way.
func openbsdJoin(name, version string) string {
	if version == "" {
		return name
	}
	stem, flavor, has := strings.Cut(name, "--")
	if has {
		return stem + "-" + version + "-" + flavor
	}
	return stem + "-" + version
}

// openbsdPkgProvider covers the packages of OpenBSD (pkg_add).
type openbsdPkgProvider struct{ x hostos.Executor }

func (openbsdPkgProvider) Name() string { return openbsdPkgKind }

func (p openbsdPkgProvider) Present(ctx context.Context) bool {
	return systemIs(ctx, p.x, "OpenBSD")
}

// A dry run without a terminal prints one line for each set of packages it
// would replace, and nothing for what it would leave (PkgAdd.pm and
// UpdateSet.pm in vendor-docs/openbsd/2026-12-28/src):
//
//	curl-8.9.0->8.9.1:
//	other-1.0:curl-8.9.0->8.9.1:
//
// What stands before the last colon but one is the set that needed this one.
// A set of several packages of one version is written "a+b-1.0->1.1".
var openbsdLine = regexp.MustCompile(`^(?:[^\s:]+:)*(?:\[[^\]]*\])?([^\s:\[\]]+)->([^\s:]+):(?: \S*)?$`)

// Scan asks pkg_add, which reads the mirror, what it would replace. It
// changes nothing.
func (p openbsdPkgProvider) Scan(ctx context.Context) ([]model.Update, error) {
	list, err := p.x.Run(ctx, "pkg_info", "-qa")
	if err != nil {
		return nil, fmt.Errorf("the installed packages could not be listed: %w", err)
	}
	installed := map[string]bool{}
	for _, full := range strings.Fields(list) {
		if name, _, ok := openbsdSplit(full); ok {
			installed[name] = true
		}
	}
	out, err := p.x.Run(ctx, "pkg_add", "-u", "-n", "-x", "-I")
	if err != nil {
		return nil, fmt.Errorf("pkg_add could not say what there is to update: %w", err)
	}
	found, odd := readOpenbsd(out, installed)
	odd.Say(openbsdPkgKind, len(found))
	return found, nil
}

func readOpenbsd(out string, installed map[string]bool) (found []model.Update, odd unread) {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, " \t\r")
		if !strings.Contains(line, "->") {
			continue
		}
		m := openbsdLine.FindStringSubmatch(line)
		if m == nil {
			odd.add(line)
			continue
		}
		name, current, ok := openbsdSplit(m[1])
		if !ok {
			odd.add(line)
			continue
		}
		target := m[2]
		if _, v, full := openbsdSplit(target); full && !(target[0] >= '0' && target[0] <= '9') {
			target = v
		} else {
			target, _, _ = strings.Cut(target, "-")
		}
		names := []string{name}
		if !installed[name] && strings.Contains(name, "+") {
			if all := strings.Split(name, "+"); installed[all[0]] {
				names = all
			}
		}
		for _, n := range names {
			found = append(found, model.Update{Provider: openbsdPkgKind, Name: n, Current: current, Target: target})
		}
	}
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	return found, odd
}

// Apply updates the named packages, each given by the full name it is
// installed under, with whatever they depend on.
func (p openbsdPkgProvider) Apply(ctx context.Context, updates []model.Update) error {
	args := []string{"-u", "-I", "-x"}
	for _, u := range updates {
		args = append(args, openbsdJoin(u.Name, u.Current))
	}
	_, err := p.x.Run(Joined(ctx), "pkg_add", args...)
	return err
}

// Removes reports that the packages of pkg_add are this one's.
func (openbsdPkgProvider) Removes(kind string) bool { return kind == openbsdPkgKind }

// Remove takes the package off. pkg_delete refuses, and lists them, while
// other packages need it (pkg_delete(1)).
func (p openbsdPkgProvider) Remove(ctx context.Context, r Removal) (string, error) {
	return one(ctx, r, runs(p.x, "pkg_delete"), "-I", "-x")
}

// PutBack installs the package.
func (p openbsdPkgProvider) PutBack(ctx context.Context, r Removal) (string, error) {
	name, err := named(r, packageName)
	if err != nil {
		return "", err
	}
	if r.Version != "" && !versionForm.MatchString(r.Version) {
		return "", fmt.Errorf("%q is not a version of a package", r.Version)
	}
	return p.x.Run(Joined(ctx), "pkg_add", "-I", "-x", openbsdJoin(name, r.Version))
}

// Downgrade refuses: OpenBSD documents no way back to an earlier package.
func (openbsdPkgProvider) Downgrade(context.Context, Removal) (string, error) {
	return "", errors.New("this agent cannot take a package of OpenBSD back to an earlier version: the mirror holds what is current")
}

// syspatchProvider covers the base system of an OpenBSD release, which
// syspatch patches as a whole. The patches are cumulative and cannot be
// chosen one by one (syspatch(8)), so there is one update: all of them.
type syspatchProvider struct{ x hostos.Executor }

func (syspatchProvider) Name() string { return syspatchKind }

func (p syspatchProvider) Present(ctx context.Context) bool {
	if !systemIs(ctx, p.x, "OpenBSD") {
		return false
	}
	_, err := p.x.Run(ctx, "test", "-x", "/usr/sbin/syspatch")
	return err == nil
}

// syspatchName is how a patch is listed, "001_sshd".
var syspatchName = regexp.MustCompile(`^\d+_[A-Za-z0-9_-]+$`)

func syspatchNames(out string) (names []string, odd unread) {
	for _, line := range strings.Split(out, "\n") {
		switch line = strings.TrimSpace(line); {
		case syspatchName.MatchString(line):
			names = append(names, line)
		case line != "":
			odd.add(line)
		}
	}
	return names, odd
}

// missing is the patches the release has that the machine has not.
func (p syspatchProvider) missing(ctx context.Context) ([]string, error) {
	out, err := p.x.Run(ctx, "syspatch", "-c")
	if err != nil {
		return nil, fmt.Errorf("syspatch could not list the patches, which it does for a release of OpenBSD only: %w", err)
	}
	names, odd := syspatchNames(out)
	odd.Say(syspatchKind, len(names))
	return names, nil
}

func (p syspatchProvider) Scan(ctx context.Context) ([]model.Update, error) {
	missing, err := p.missing(ctx)
	if err != nil || len(missing) == 0 {
		return nil, err
	}
	release, err := p.x.Run(ctx, "uname", "-r")
	if err != nil {
		return nil, err
	}
	release = strings.TrimSpace(release)
	current := release
	if out, err := p.x.Run(ctx, "syspatch", "-l"); err == nil {
		if have, _ := syspatchNames(out); len(have) > 0 {
			current += " " + have[len(have)-1]
		}
	}
	return []model.Update{{Provider: syspatchKind, Name: "base-system", Current: current, Target: release + " " + missing[len(missing)-1]}}, nil
}

// Apply installs every missing patch. syspatch ends with status 2 when it
// installed nothing and when it patched itself and asks to be run again, so
// it is run until it lists nothing, three times at most.
func (p syspatchProvider) Apply(ctx context.Context, _ []model.Update) error {
	var last error
	for range 3 {
		_, last = p.x.Run(Joined(ctx), "syspatch")
		if last != nil && exitCode(last) != 2 {
			return last
		}
		missing, err := p.missing(ctx)
		if err != nil {
			return err
		}
		if len(missing) == 0 {
			return nil
		}
		if last == nil {
			last = fmt.Errorf("syspatch still offers %s after installing", strings.Join(missing, ", "))
		}
	}
	return last
}

// openbsdReleaseProvider names the release after the one the machine runs,
// and installs nothing: sysupgrade restarts the machine into an upgrade of
// everything, which the person who looks after it chooses.
type openbsdReleaseProvider struct{ x hostos.Executor }

func (openbsdReleaseProvider) Name() string { return openbsdReleaseKind }

func (p openbsdReleaseProvider) Present(ctx context.Context) bool {
	return systemIs(ctx, p.x, "OpenBSD")
}

// releaseThere asks the mirror the machine uses (installurl(5)) whether it
// holds a release for this processor, by fetching the signed list of its
// sets and throwing it away. The release is $0, never part of the script.
const releaseThere = `m=$(sed -e 's/#.*//' -e '/^[[:space:]]*$/d' /etc/installurl 2>/dev/null | tail -1)
ftp -MVo /dev/null "${m:-https://cdn.openbsd.org/pub/OpenBSD}/$0/$(machine)/SHA256.sig" >/dev/null 2>&1`

// nextRelease is the release after one: OpenBSD counts in tenths.
func nextRelease(release string) (string, bool) {
	major, minor, ok := strings.Cut(release, ".")
	a, err1 := strconv.Atoi(major)
	b, err2 := strconv.Atoi(minor)
	if !ok || err1 != nil || err2 != nil || b < 0 || b > 9 || a < 1 {
		return "", false
	}
	if b++; b == 10 {
		a, b = a+1, 0
	}
	return fmt.Sprintf("%d.%d", a, b), true
}

func (p openbsdReleaseProvider) Scan(ctx context.Context) ([]model.Update, error) {
	out, err := p.x.Run(ctx, "uname", "-r")
	if err != nil {
		return nil, err
	}
	have := strings.TrimSpace(out)
	next, ok := nextRelease(have)
	if !ok {
		return nil, fmt.Errorf("uname gave %q, which is not a release of OpenBSD", have)
	}
	if _, err := p.x.Run(ctx, "sh", "-c", releaseThere, next); err != nil {
		if _, err := p.x.Run(ctx, "sh", "-c", releaseThere, have); err != nil {
			return nil, errors.New("the mirror named in /etc/installurl could not be reached, so whether a newer OpenBSD release exists is not known")
		}
		return nil, nil
	}
	return []model.Update{{Provider: openbsdReleaseKind, Name: "OpenBSD", Current: have, Target: next,
		Blocked: openbsdReleaseByHand}}, nil
}
