// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/support"
)

// zypperProvider covers openSUSE and SUSE Linux Enterprise.
type zypperProvider struct{ x hostos.Executor }

func (zypperProvider) Name() string { return "zypper" }

func (p zypperProvider) Present(ctx context.Context) bool {
	_, err := p.x.Run(ctx, "zypper", "--version")
	return err == nil
}

// Scan reads zypper's own machine-readable list. It works from the package
// lists as they stand and does not refresh them.
func (p zypperProvider) Scan(ctx context.Context) ([]model.Update, error) {
	out, err := p.x.Run(ctx, "zypper", "--non-interactive", "--quiet", "--no-refresh", "--xmlout", "list-updates")
	if err != nil {
		return nil, err
	}
	found, err := parseZypper(out)
	if err != nil || len(found) == 0 {
		return found, err
	}
	// zypper names one installed version beside an update. Of a package
	// installed in several at once, as kernels are, the newest is the one
	// the update takes the place of.
	installed := rpmInstalled(ctx, p.x, rpmName)
	for i := range found {
		if d, ok := support.RpmCompare(installed[found[i].Name], found[i].Current); ok && d > 0 {
			found[i].Current = installed[found[i].Name]
		}
	}
	// SUSE publishes fixes as patches, each with a category, a severity and
	// the issues it fixes, and a patch names the packages it brings up to
	// date. An update is a security fix if a pending security patch covers
	// its package, and fixes what the patches covering it fix.
	patches, _ := p.x.Run(ctx, "zypper", "--non-interactive", "--quiet", "--no-refresh", "--xmlout", "list-patches")
	if about := securityPatches(patches); len(about) > 0 {
		var names []string
		for name := range about {
			names = append(names, name)
		}
		sort.Strings(names)
		info, _ := p.x.Run(ctx, "zypper", append([]string{"--non-interactive", "--quiet", "--no-refresh", "info", "-t", "patch"}, names...)...)
		secure, list := zypperFixes(about, info)
		for i := range found {
			found[i].Security = secure[found[i].Name]
		}
		list.mark(found, byName)
	}
	return found, nil
}

// securityPatches picks, from zypper's list of pending patches, the ones
// that are security patches or name a CVE, at most fifty of them.
func securityPatches(out string) map[string]zypperPatch {
	about := map[string]zypperPatch{}
	for _, p := range parseZypperPatches(out) {
		if (p.Category == "security" || len(p.cves()) > 0) && len(about) < 50 {
			about[p.Name] = p
		}
	}
	return about
}

// zypperFixes joins those patches with what "zypper info" says each
// covers: the packages a security patch covers, and for every package the
// CVEs and the worst severity of the patches covering it.
func zypperFixes(about map[string]zypperPatch, info string) (map[string]bool, fixList) {
	secure, list := map[string]bool{}, fixList{}
	for name, section := range patchSections(info) {
		patch, ok := about[name]
		if !ok {
			continue
		}
		for pkg := range patchPackages(section) {
			if patch.Category == "security" {
				secure[pkg] = true
			}
			list.add(pkg, patch.cves(), patch.Severity)
		}
	}
	return secure, list
}

// patchPackages reads what patches say they cover. Each lists, under
// "Conflicts", the packages older than the fixed version, one to a line:
//
//	cloud-init.noarch < 25.1.3-150400.15.7.6
//
// The processor type after the last dot is dropped, and source packages
// are left out.
func patchPackages(info string) map[string]bool {
	covered := map[string]bool{}
	for _, line := range strings.Split(info, "\n") {
		f := strings.Fields(line)
		if len(f) != 3 || f[1] != "<" || strings.Contains(f[0], ":") {
			continue
		}
		if dot := strings.LastIndex(f[0], "."); dot > 0 {
			covered[f[0][:dot]] = true
		}
	}
	return covered
}

func parseZypper(out string) ([]model.Update, error) {
	var doc struct {
		Updates []struct {
			Kind string `xml:"kind,attr"`
			Name string `xml:"name,attr"`
			New  string `xml:"edition,attr"`
			Old  string `xml:"edition-old,attr"`
		} `xml:"update-status>update-list>update"`
	}
	if err := xml.Unmarshal([]byte(out), &doc); err != nil {
		return nil, errors.New("zypper's list could not be read: " + err.Error())
	}
	var found []model.Update
	for _, u := range doc.Updates {
		if u.Kind == "package" && u.Name != "" {
			found = append(found, model.Update{Provider: "zypper", Name: u.Name, Current: u.Old, Target: u.New})
		}
	}
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	return found, nil
}

func (p zypperProvider) Refresh(ctx context.Context) error {
	_, err := p.x.Run(ctx, "zypper", "--non-interactive", "--quiet", "refresh")
	return err
}

func (p zypperProvider) Apply(ctx context.Context, updates []model.Update) error {
	// Not quietly: asked to be quiet, zypper leaves out everything a
	// package's script printed, and for a script that fails after the
	// files are put on prints nothing at all.
	args := append([]string{"--non-interactive", "update"}, Names(updates)...)
	_, err := p.x.Run(Joined(ctx), "zypper", args...)
	// Status 107 has a meaning of its own, which is said here in the words
	// of zypper's manual.
	var ran *hostos.RanError
	if exitCode(err) == 107 && errors.As(err, &ran) {
		return &hostos.RanError{Err: fmt.Errorf("%w: %s", ran.Err, zypperScriptFailed), How: ran.How + ": " + zypperScriptFailed, Printed: ran.Printed}
	}
	return err
}

// zypperScriptFailed is what zypper's manual says of status 107,
// ZYPPER_EXIT_INF_RPM_SCRIPT_FAILED: "Installation basically succeeded,
// but some of the packages %post install scripts returned an error. These
// packages were successfully unpacked to disk and are registered in the
// rpm database, but due to the failed install script they may not work as
// expected".
const zypperScriptFailed = "zypper gives this status when the packages are installed and an install script of one of them returned an error"

// What zypper prints while it is on a package, as seen on openSUSE Leap
// 15.6 (testdata/zypper-failed-pre.txt and zypper-failed-post.txt). It
// names the package it has come to,
//
//	(1/2) Installing: curl-8.6.0-1.x86_64 [..
//
// and what the package's script prints follows, then rpm's line when the
// script failed, "warning: %post(curl-8.6.0-1.x86_64) scriptlet failed,
// exit status 1" or "error: %prein(...)". A script that fails after the
// files are put on stops nothing: the package is installed and zypper
// ends with status 107. One that fails before stops the whole run with
// status 8: rpm's lines, "Installation of <package> failed:", the error
// beneath it, and no package after that one is installed either.
var (
	zypperInstalling = regexp.MustCompile(`^\(\d+/\d+\) Installing: (\S+) \[`)
	zypperScriptlet  = regexp.MustCompile(`^(?:warning|error): %\w+\((\S+)\) scriptlet failed, exit status \d+$`)
)

// zypperNamed reports whether a package at its version, release and
// architecture, as zypper and rpm write it, is the one of this name: after
// the name come a version and a release and no more of a name, since
// another package's name can begin with this one's.
func zypperNamed(full, name string) bool {
	rest, ok := strings.CutPrefix(full, name+"-")
	return ok && strings.Count(rest, "-") == 1
}

// zypperScriptSaid finds what was printed while zypper was on one package,
// up to rpm's line that a script of it failed, with that line. It is
// nothing when no script of the package failed.
func zypperScriptSaid(printed, name string) string {
	var said []string
	on := false
	for _, l := range strings.Split(printed, "\n") {
		if m := zypperInstalling.FindStringSubmatch(l); m != nil {
			on, said = zypperNamed(m[1], name), nil
			continue
		}
		if !on {
			continue
		}
		said = append(said, strings.TrimSpace(l))
		if m := zypperScriptlet.FindStringSubmatch(l); m != nil && zypperNamed(m[1], name) {
			if len(said) > 5 {
				said = said[len(said)-5:]
			}
			return strings.Join(said, "; ")
		}
	}
	return ""
}

// Remarks is what an install printed about each package's script that
// failed. Only what is recorded as installed gets it.
func (zypperProvider) Remarks(printed string, asked []model.Update) map[string]string {
	out := map[string]string{}
	for _, u := range asked {
		if words := zypperScriptSaid(printed, u.Name); words != "" {
			out[u.Name] = words
		}
	}
	return out
}

// WordsFor is what a failed install printed about one package: what its
// script printed, if a script of it failed, and otherwise zypper's two
// lines of a package it could not install.
func (zypperProvider) WordsFor(printed, name string) string {
	if words := zypperScriptSaid(printed, name); words != "" {
		return words
	}
	lines := strings.Split(printed, "\n")
	for i, l := range lines {
		rest, ok := strings.CutPrefix(l, "Installation of "+name+"-")
		rest, failed := strings.CutSuffix(rest, " failed:")
		// What follows the name is a version and a release and no more of
		// a name: another package's name can begin with this one's.
		if !ok || !failed || strings.Count(rest, "-") != 1 {
			continue
		}
		if i+1 < len(lines) && strings.HasPrefix(lines[i+1], "Error: ") {
			return l + " " + lines[i+1]
		}
		return l
	}
	return ""
}
