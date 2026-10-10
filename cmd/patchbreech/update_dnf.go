// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"errors"
	"os/exec"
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
	args := []string{"-y", "-q", "upgrade"}
	for _, u := range updates {
		args = append(args, u.Name)
	}
	_, err := p.dnf(ctx, args...)
	return err
}
