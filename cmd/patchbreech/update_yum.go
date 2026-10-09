// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"sort"
	"strings"
)

// yumProvider covers the systems of Red Hat's family from before dnf:
// Amazon Linux 2, and Red Hat Enterprise Linux 7 and what was built from
// it. On a system that has dnf, yum is another name for dnf, and that
// system's updates are dnf's: this kind stands aside there.
type yumProvider struct{ x Executor }

func (yumProvider) Name() string { return "yum" }

func (p yumProvider) Present(ctx context.Context) bool {
	if _, err := p.x.Run(ctx, "dnf", "--version"); err == nil {
		return false
	}
	_, err := p.x.Run(ctx, "yum", "--version")
	return err == nil
}

// check runs "yum check-update", which ends with status 100 when there are
// updates and 0 when there are none, and prints them as dnf does.
func (p yumProvider) check(ctx context.Context, extra ...string) (map[string]string, error) {
	out, err := p.x.Run(ctx, "yum", append([]string{"-q", "check-update"}, extra...)...)
	if code := exitCode(err); code != 0 && code != 100 {
		return nil, err
	}
	return parseDnfCheck(out), nil
}

// Scan lists packages with a newer version, marks the ones a security
// advisory covers, and reads the installed versions from the rpm database.
func (p yumProvider) Scan(ctx context.Context) ([]Update, error) {
	all, err := p.check(ctx)
	if err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, nil
	}
	security, _ := p.check(ctx, "--security")
	installed := map[string]string{}
	if out, err := p.x.Run(ctx, "rpm", "-qa", "--qf", `%{NAME}.%{ARCH} %|EPOCH?{%{EPOCH}:}:{}|%{VERSION}-%{RELEASE}\n`); err == nil {
		for _, line := range strings.Split(out, "\n") {
			if f := strings.Fields(line); len(f) == 2 {
				installed[f[0]] = f[1]
			}
		}
	}
	var found []Update
	for name, target := range all {
		_, sec := security[name]
		found = append(found, Update{Provider: "yum", Name: name, Current: installed[name], Target: target, Security: sec})
	}
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	return found, nil
}

// Refresh downloads the current package lists.
func (p yumProvider) Refresh(ctx context.Context) error {
	_, err := p.x.Run(ctx, "yum", "-q", "makecache")
	return err
}

// Apply updates the named packages, with whatever they depend on.
func (p yumProvider) Apply(ctx context.Context, updates []Update) error {
	args := []string{"-y", "-q", "update"}
	for _, u := range updates {
		args = append(args, u.Name)
	}
	_, err := p.x.Run(ctx, "yum", args...)
	return err
}
