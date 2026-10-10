// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"encoding/xml"
	"errors"
	"sort"
	"strings"
)

// zypperProvider covers openSUSE and SUSE Linux Enterprise.
type zypperProvider struct{ x Executor }

func (zypperProvider) Name() string { return "zypper" }

func (p zypperProvider) Present(ctx context.Context) bool {
	_, err := p.x.Run(ctx, "zypper", "--version")
	return err == nil
}

// Scan reads zypper's own machine-readable list. It works from the package
// lists as they stand and does not refresh them.
func (p zypperProvider) Scan(ctx context.Context) ([]Update, error) {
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
		if d, ok := lifeRpmCompare(installed[found[i].Name], found[i].Current); ok && d > 0 {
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

func parseZypper(out string) ([]Update, error) {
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
	var found []Update
	for _, u := range doc.Updates {
		if u.Kind == "package" && u.Name != "" {
			found = append(found, Update{Provider: "zypper", Name: u.Name, Current: u.Old, Target: u.New})
		}
	}
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	return found, nil
}

func (p zypperProvider) Refresh(ctx context.Context) error {
	_, err := p.x.Run(ctx, "zypper", "--non-interactive", "--quiet", "refresh")
	return err
}

func (p zypperProvider) Apply(ctx context.Context, updates []Update) error {
	args := append([]string{"--non-interactive", "--quiet", "update"}, names(updates)...)
	_, err := p.x.Run(ctx, "zypper", args...)
	return err
}
