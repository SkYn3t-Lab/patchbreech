// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// pfSense is updated as a whole by pfSense-upgrade, its maker's own tool
// (pfsense/FreeBSD-ports, sysutils/pfSense-upgrade); "pkg upgrade" and
// freebsd-update are not supported there.
const pfsenseKind = "pfsense"

type pfsenseProvider struct{ x hostos.Executor }

func (pfsenseProvider) Name() string { return pfsenseKind }

func (p pfsenseProvider) Present(ctx context.Context) bool { return systemOf(ctx, p.x) == onPfSense }

// "pfSense-upgrade -c" prints one of these lines, and ends with status 2
// when a newer version is there.
var pfsenseNewer = regexp.MustCompile(`(?m)^(\S+) version of \S+ is available`)

func (p pfsenseProvider) Scan(ctx context.Context) ([]model.Update, error) {
	out, err := p.x.Run(ctx, "pfSense-upgrade", "-c")
	if code := exitCode(err); code != 0 && code != 2 {
		return nil, fmt.Errorf("pfSense-upgrade could not check for updates: %w", err)
	}
	m := pfsenseNewer.FindStringSubmatch(out)
	if m == nil {
		if exitCode(err) == 2 {
			return nil, errors.New("pfSense-upgrade says a newer version is there, but its answer could not be read")
		}
		return nil, nil
	}
	have, _ := p.x.Run(ctx, "cat", "/etc/version")
	return []model.Update{{Provider: pfsenseKind, Name: "system", Current: strings.TrimSpace(have), Target: m[1]}}, nil
}

// Refresh brings the package lists up to date.
func (p pfsenseProvider) Refresh(ctx context.Context) error {
	_, err := p.x.Run(ctx, "pfSense-upgrade", "-u")
	return err
}

// Apply upgrades the whole system. pfSense-upgrade restarts the firewall
// ten seconds after it is done.
func (p pfsenseProvider) Apply(ctx context.Context, _ []model.Update) error {
	if !mayRestart(ctx) {
		return errors.New("a pfSense upgrade restarts the firewall by itself, so it is installed only by a job that may restart it, on a device whose restart is allowed. Nothing was changed")
	}
	up, at := upFor(ctx, p.x), time.Now()
	_, err := p.x.Run(Joined(ctx), "pfSense-upgrade", "-y")
	restarted, away := restartedItself(ctx, p.x, up, at)
	if away != nil {
		return away
	}
	if restarted {
		return nil
	}
	return err
}
