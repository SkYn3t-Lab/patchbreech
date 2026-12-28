// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// TrueNAS, the FreeBSD one (CORE) and the Linux one (SCALE, now Community
// Edition), is updated as a whole by its middleware, which midclt calls
// (truenas/middleware, plugins/update.py and update_/). Its maker switches
// apt off on SCALE. Releases from 25.10 answer "update.status" and install
// with "update.run"; earlier ones answer "update.check_available" and
// install with "update.update".
const truenasKind = "truenas"

type truenasProvider struct{ x hostos.Executor }

func (truenasProvider) Name() string { return truenasKind }

func (p truenasProvider) Present(ctx context.Context) bool { return systemOf(ctx, p.x) == onTrueNAS }

// truenasPending is what the middleware says is there to install: the
// version, or none, and whether this release installs it with "update.run".
func (p truenasProvider) pending(ctx context.Context) (version string, run bool, err error) {
	out, err := p.x.Run(ctx, "midclt", "call", "update.status")
	if err == nil {
		var s struct {
			Code   string `json:"code"`
			Status *struct {
				New *struct {
					Version string `json:"version"`
				} `json:"new_version"`
			} `json:"status"`
			Error *struct {
				Name   string `json:"errname"`
				Reason string `json:"reason"`
			} `json:"error"`
		}
		if len(out) > 4<<20 || json.Unmarshal([]byte(out), &s) != nil {
			return "", true, errors.New("what TrueNAS answered about its updates could not be read")
		}
		if s.Error != nil {
			if s.Error.Name == "EREBOOTREQUIRED" {
				return "", true, nil
			}
			return "", true, fmt.Errorf("TrueNAS could not check for updates: %s", text.Clip(s.Error.Reason, 300))
		}
		if s.Status == nil || s.Status.New == nil {
			return "", true, nil
		}
		return s.Status.New.Version, true, nil
	}
	out, err = p.x.Run(ctx, "midclt", "call", "update.check_available")
	if err != nil {
		return "", false, fmt.Errorf("TrueNAS could not check for updates: %w", err)
	}
	var c struct {
		Status  string `json:"status"`
		Version string `json:"version"`
	}
	if len(out) > 4<<20 || json.Unmarshal([]byte(out), &c) != nil {
		return "", false, errors.New("what TrueNAS answered about its updates could not be read")
	}
	switch c.Status {
	case "AVAILABLE":
		return c.Version, false, nil
	case "UNAVAILABLE", "REBOOT_REQUIRED":
		return "", false, nil
	}
	return "", false, fmt.Errorf("TrueNAS could not check for updates: it answered %q", text.Clip(c.Status, 60))
}

func (p truenasProvider) Scan(ctx context.Context) ([]model.Update, error) {
	version, _, err := p.pending(ctx)
	if err != nil || version == "" {
		return nil, err
	}
	have, _ := p.x.Run(ctx, "midclt", "call", "system.version")
	return []model.Update{{Provider: truenasKind, Name: "system", Current: strings.TrimSpace(have), Target: version}}, nil
}

// Apply installs the update and leaves the restart to the job. A pair of
// TrueNAS machines that stand in for each other is updated from the web
// interface, which takes them one at a time.
func (p truenasProvider) Apply(ctx context.Context, _ []model.Update) error {
	// midclt prints a true or false as Python does.
	if ha, _ := p.x.Run(ctx, "midclt", "call", "failover.licensed"); strings.EqualFold(strings.TrimSpace(ha), "true") {
		return errors.New("this TrueNAS is one of a high-availability pair: update it from its web interface, under System, Update. Nothing was changed")
	}
	version, run, err := p.pending(ctx)
	if err != nil {
		return err
	}
	if version == "" {
		return errors.New("TrueNAS has no update to install any more")
	}
	method := "update.update"
	if run {
		method = "update.run"
	}
	_, err = p.x.Run(Joined(ctx), "midclt", "call", "-j", "-jp", "description", method, `{"reboot": false}`)
	return err
}
