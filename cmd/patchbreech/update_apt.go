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

// aptProvider covers Debian, Ubuntu and their relatives.
type aptProvider struct {
	x Executor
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
func (p aptProvider) Scan(ctx context.Context) ([]Update, error) {
	simulate := func(action string) (map[string]Update, error) {
		out, err := p.apt(ctx, "-s", "-o", "Debug::NoLocking=true", action)
		if err != nil {
			return nil, err
		}
		return parseAptSimulation(out), nil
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
	var out []Update
	for name, u := range all {
		if _, ok := plain[name]; !ok {
			u.Blocked = "kept back: installing it would add or remove other packages"
		}
		out = append(out, u)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Refresh downloads the current package lists. It needs root.
func (p aptProvider) Refresh(ctx context.Context) error {
	_, err := p.apt(ctx, "update")
	return err
}

// Apply upgrades the named packages and nothing else: no new packages, no
// removals, and a changed configuration file keeps the local version.
func (p aptProvider) Apply(ctx context.Context, updates []Update) error {
	args := []string{"-y", "-o", "Dpkg::Options::=--force-confdef", "-o", "Dpkg::Options::=--force-confold", "install", "--only-upgrade"}
	for _, u := range updates {
		args = append(args, u.Name)
	}
	_, err := p.apt(ctx, args...)
	return err
}

// WouldInstall asks apt what installing these would install, changing nothing.
func (p aptProvider) WouldInstall(ctx context.Context, updates []Update) ([]string, error) {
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

func parseAptSimulation(out string) map[string]Update {
	found := map[string]Update{}
	for _, line := range strings.Split(out, "\n") {
		m := aptInst.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		found[m[1]] = Update{
			Provider: "apt",
			Name:     m[1],
			Current:  m[2],
			Target:   m[3],
			Security: strings.Contains(strings.ToLower(m[4]), "security"),
		}
	}
	return found
}
