// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"sort"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// opkgProvider covers OpenWrt and other systems that use opkg.
type opkgProvider struct{ x hostos.Executor }

func (opkgProvider) Name() string { return "opkg" }

func (p opkgProvider) Present(ctx context.Context) bool {
	_, err := p.x.Run(ctx, "opkg", "--version")
	return err == nil
}

// Scan reads opkg's own list, one "name - installed - available" per line.
func (p opkgProvider) Scan(ctx context.Context) ([]model.Update, error) {
	out, err := p.x.Run(ctx, "opkg", "list-upgradable")
	if err != nil {
		return nil, err
	}
	found, odd := readOpkg(out)
	odd.Say("opkg", len(found))
	return found, nil
}

func ParseOpkg(out string) []model.Update {
	found, _ := readOpkg(out)
	return found
}

// readOpkg reads the list, with a count of the lines that are not rows.
// opkg's own code prints nothing there but rows, so every other line that
// is not blank is counted.
func readOpkg(out string) (found []model.Update, odd unread) {
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimSpace(line), " - ")
		if len(f) == 3 && f[0] != "" {
			found = append(found, model.Update{Provider: "opkg", Name: f[0], Current: f[1], Target: f[2]})
		} else if strings.TrimSpace(line) != "" {
			odd.add(line)
		}
	}
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	return found, odd
}

func (p opkgProvider) Refresh(ctx context.Context) error {
	_, err := p.x.Run(ctx, "opkg", "update")
	return err
}

func (p opkgProvider) Apply(ctx context.Context, updates []model.Update) error {
	args := []string{"upgrade"}
	for _, u := range updates {
		args = append(args, u.Name)
	}
	_, err := p.x.Run(Joined(ctx), "opkg", args...)
	return err
}
