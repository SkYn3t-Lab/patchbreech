// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// freebsdUpdateProvider covers the base system of a FreeBSD release that is
// patched as a whole by freebsd-update: every release before 15, and later
// ones installed the old way. Where the base system is packaged, the tool
// refuses to run and pkg covers the base system instead.
//
// The base system is one thing with one patch level, so there is only ever
// one update: the whole of it, from the level it is at to the newest.
type freebsdUpdateProvider struct{ x hostos.Executor }

func (freebsdUpdateProvider) Name() string { return "freebsd-update" }

// ready asks whether patches have been fetched and are waiting. The tool
// answers with its exit status: 0 when some are, 2 when none are, and
// anything else when it cannot be used on this system.
func (p freebsdUpdateProvider) ready(ctx context.Context) (waiting, usable bool) {
	_, err := p.x.Run(ctx, "freebsd-update", "--not-running-from-cron", "updatesready")
	switch exitCode(err) {
	case 0:
		return true, true
	case 2:
		return false, true
	}
	return false, false
}

func (p freebsdUpdateProvider) Present(ctx context.Context) bool {
	_, usable := p.ready(ctx)
	return usable
}

// Scan reports the fetched patches, if there are any. It fetches nothing.
func (p freebsdUpdateProvider) Scan(ctx context.Context) ([]model.Update, error) {
	waiting, usable := p.ready(ctx)
	if !usable {
		return nil, errors.New("freebsd-update cannot be used on this system")
	}
	if !waiting {
		return nil, nil
	}
	current, _ := p.x.Run(ctx, "freebsd-version", "-u")
	tag, _ := p.x.Run(ctx, "cat", "/var/db/freebsd-update/tag")
	return []model.Update{{
		Provider: "freebsd-update",
		Name:     "base-system",
		Current:  strings.TrimSpace(current),
		Target:   patchLevel(tag),
		Security: true,
	}}, nil
}

// patchLevel reads the newest patch level from the tool's own record of
// what it last fetched, which is one line of fields joined by bars:
//
//	freebsd-update|amd64|14.4-RELEASE|7|<hash>|<date>
func patchLevel(tag string) string {
	f := strings.Split(strings.TrimSpace(tag), "|")
	if len(f) < 4 || f[2] == "" {
		return "newest patch level"
	}
	if f[3] == "0" || f[3] == "" {
		return f[2]
	}
	return f[2] + "-p" + f[3]
}

// Refresh fetches the patches for this release. PAGER is set because the
// tool would otherwise stop to show a list and wait for a key.
func (p freebsdUpdateProvider) Refresh(ctx context.Context) error {
	_, err := p.x.Run(ctx, "env", "PAGER=cat", "freebsd-update", "--not-running-from-cron", "fetch")
	return err
}

// Apply installs the fetched patches. The tool installs a new kernel
// first and the rest after a restart, so when there is more to do after
// one pass, the update stays pending and the device reports that a restart
// is needed.
func (p freebsdUpdateProvider) Apply(ctx context.Context, _ []model.Update) error {
	_, err := p.x.Run(Joined(ctx), "env", "PAGER=cat", "freebsd-update", "--not-running-from-cron", "install")
	return err
}
