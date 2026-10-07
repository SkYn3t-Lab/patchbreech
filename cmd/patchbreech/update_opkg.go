// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"sort"
	"strings"
)

// opkgProvider covers OpenWrt and other systems that use opkg.
type opkgProvider struct{ x Executor }

func (opkgProvider) Name() string { return "opkg" }

func (p opkgProvider) Present(ctx context.Context) bool {
	_, err := p.x.Run(ctx, "opkg", "--version")
	return err == nil
}

// Scan reads opkg's own list, one "name - installed - available" per line.
func (p opkgProvider) Scan(ctx context.Context) ([]Update, error) {
	out, err := p.x.Run(ctx, "opkg", "list-upgradable")
	if err != nil {
		return nil, err
	}
	return parseOpkg(out), nil
}

func parseOpkg(out string) []Update {
	var found []Update
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimSpace(line), " - ")
		if len(f) == 3 && f[0] != "" {
			found = append(found, Update{Provider: "opkg", Name: f[0], Current: f[1], Target: f[2]})
		}
	}
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	return found
}

func (p opkgProvider) Refresh(ctx context.Context) error {
	_, err := p.x.Run(ctx, "opkg", "update")
	return err
}

func (p opkgProvider) Apply(ctx context.Context, updates []Update) error {
	args := []string{"upgrade"}
	for _, u := range updates {
		args = append(args, u.Name)
	}
	_, err := p.x.Run(ctx, "opkg", args...)
	return err
}
