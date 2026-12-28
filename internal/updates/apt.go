// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// aptProvider covers Debian, Ubuntu and their relatives.
type aptProvider struct {
	x hostos.Executor
	// proxy, when set, is the gateway apt downloads through.
	proxy string
}

// apt runs apt-get, through the gateway when there is one.
func (p aptProvider) apt(ctx context.Context, args ...string) (string, error) {
	if p.proxy != "" {
		args = append([]string{"-o", "Acquire::http::Proxy=" + p.proxy, "-o", "Acquire::https::Proxy=" + p.proxy}, args...)
	}
	return p.x.Run(ctx, "apt-get", args...)
}

func (aptProvider) Name() string { return "apt" }

func (p aptProvider) Present(ctx context.Context) bool {
	if systemOf(ctx, p.x) == onTrueNAS { // apt is switched off by the maker
		return false
	}
	_, err := p.x.Run(ctx, "apt-get", "--version")
	return err == nil
}

// A simulated upgrade prints one line per package it would install:
//
//	Inst libssl3 [3.0.13-0ubuntu3.5] (3.0.13-0ubuntu3.6 Ubuntu:24.04/noble-security [amd64])
//
// A package with no bracketed current version is being newly installed as a
// dependency, which is not an update.
var aptInst = regexp.MustCompile(`^Inst (\S+) \[([^\]]+)\] \((\S+) ([^)]*)\)`)

// Scan reads the package index as it stands; it does not refresh it, which
// needs root. It simulates, so it needs no privilege and changes nothing.
func (p aptProvider) Scan(ctx context.Context) ([]model.Update, error) {
	brought := map[string]string{}
	simulate := func(action string) (map[string]model.Update, error) {
		out, err := p.apt(ctx, "-s", "-o", "Debug::NoLocking=true", action)
		if err != nil {
			return nil, err
		}
		for name, version := range parseAptNew(out) {
			brought[name] = version
		}
		found, unreadable := readAptSimulation(out)
		if action == "dist-upgrade" {
			// The whole list: what could not be read of it is said once.
			unreadable.Say("apt", len(found))
		}
		return found, nil
	}
	// "dist-upgrade" is everything that has a newer version. "upgrade" is
	// the part that can be installed without adding or removing packages.
	all, err := simulate("dist-upgrade")
	if err != nil {
		return nil, err
	}
	plain, err := simulate("upgrade")
	if err != nil {
		return nil, err
	}
	var out []model.Update
	for name, u := range all {
		if _, ok := plain[name]; !ok {
			u.Blocked = AptKeptBack
		}
		out = append(out, u)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	p.fixed(ctx, out, brought)
	return p.withNotWhole(ctx, out), nil
}

// A package that is installed new, as the dependency of an update, has no
// bracketed current version:
//
//	Inst linux-modules-6.8.0-146-generic (6.8.0-146.146 Ubuntu:24.04/noble-updates [amd64])
var aptNew = regexp.MustCompile(`^Inst (\S+) \((\S+) `)

// parseAptNew lists the packages a simulation would install new, with the
// version of each.
func parseAptNew(out string) map[string]string {
	found := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if m := aptNew.FindStringSubmatch(line); m != nil {
			found[m[1]] = m[2]
		}
	}
	return found
}

// Refresh downloads the current package lists. It needs root. By default
// apt ends without an error when a source could not be reached and keeps the
// old list of it, with a warning. It is asked to end with an error instead,
// and because the apt of Ubuntu 20.04 does not know that setting, the
// warning is read as well.
func (p aptProvider) Refresh(ctx context.Context) error {
	out, err := p.apt(Joined(ctx), "-o", "APT::Update::Error-Mode=any", "update")
	if m := aptNotFetched.FindStringSubmatch(out); m != nil {
		return fmt.Errorf("apt could not read one of its sources: %s", m[1])
	}
	return err
}

var aptNotFetched = regexp.MustCompile(`(?m)^[WE]: ((?:Failed to fetch|Some index files failed to download).*?)\s*$`)

// Apply upgrades the named packages and nothing else: no new packages, no
// removals, and a changed configuration file keeps the local version.
func (p aptProvider) Apply(ctx context.Context, updates []model.Update) error {
	args := []string{"-y", "-o", "Dpkg::Options::=--force-confdef", "-o", "Dpkg::Options::=--force-confold", "install", "--only-upgrade"}
	for _, u := range updates {
		args = append(args, u.Name)
	}
	_, err := p.apt(Joined(ctx), args...)
	return err
}

// WouldInstall asks apt what installing these would install, changing nothing.
func (p aptProvider) WouldInstall(ctx context.Context, updates []model.Update) ([]string, error) {
	args := []string{"-s", "install", "--only-upgrade"}
	for _, u := range updates {
		args = append(args, u.Name)
	}
	out, err := p.apt(ctx, args...)
	if err != nil {
		return nil, err
	}
	var names []string
	for name := range parseAptSimulation(out) {
		names = append(names, name)
	}
	return names, nil
}

func parseAptSimulation(out string) map[string]model.Update {
	found, _ := readAptSimulation(out)
	return found
}

// readAptSimulation is parseAptSimulation, with a count of the lines that
// could not be read. A simulation is an account of what apt would do, not
// a table: most of its lines are no rows and are not meant to be. The rows
// are the lines that begin "Inst", so the lines counted are the ones that
// begin so and are in neither shape a row has, an update's or that of a
// package newly installed.
func readAptSimulation(out string) (found map[string]model.Update, odd unread) {
	found = map[string]model.Update{}
	for _, line := range strings.Split(out, "\n") {
		m := aptInst.FindStringSubmatch(line)
		if m == nil {
			if strings.HasPrefix(line, "Inst ") && !aptNew.MatchString(line) {
				odd.add(line)
			}
			continue
		}
		found[m[1]] = model.Update{
			Provider: "apt",
			Name:     m[1],
			Current:  m[2],
			Target:   m[3],
			Security: strings.Contains(strings.ToLower(m[4]), "security"),
		}
	}
	return found, odd
}
