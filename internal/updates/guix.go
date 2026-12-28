// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// Guix System is updated by fetching a newer Guix ("guix pull") and building
// the system again from its configuration ("guix system reconfigure"). The
// configuration used is the copy the running system was built from, which
// Guix keeps in it, so no file of anybody's is changed.
const guixSystemKind = "guix-system"

// The Guix that root's "guix pull" installed, which is not the older one the
// running system carries.
const rootGuix = "/var/guix/profiles/per-user/root/current-guix/bin/guix"

type guixSystemProvider struct{ x hostos.Executor }

func (guixSystemProvider) Name() string { return guixSystemKind }

func (p guixSystemProvider) Present(ctx context.Context) bool { return systemOf(ctx, p.x) == onGuix }

// "guix system describe" lists each channel the system was built from as
// "    guix:", then its URL, branch and "      commit: ..." line.
var guixSystemCommit = regexp.MustCompile(`(?m)^    guix:\n(?:      .*\n)*?      commit: ([0-9a-f]{40})\s*$`)

func (p guixSystemProvider) Scan(ctx context.Context) ([]model.Update, error) {
	out, err := p.x.Run(ctx, "guix", "system", "describe")
	if err != nil {
		return nil, fmt.Errorf("guix system describe failed: %w", err)
	}
	m := guixSystemCommit.FindStringSubmatch(out)
	if m == nil {
		return nil, errors.New("the running system does not say which revision of Guix built it, so whether it has an update is not known")
	}
	out, err = p.x.Run(ctx, rootGuix, "describe", "--format=json")
	if err != nil {
		return nil, fmt.Errorf("root has no Guix of its own yet (run \"guix pull\" as root): %w", err)
	}
	var channels []struct{ Name, Commit string }
	if len(out) > 1<<20 || json.Unmarshal([]byte(strings.TrimSpace(out)), &channels) != nil {
		return nil, errors.New("what guix describe printed could not be read")
	}
	for _, c := range channels {
		if c.Name == "guix" && c.Commit != "" && c.Commit != m[1] {
			return []model.Update{{Provider: guixSystemKind, Name: "system", Current: shortRev(m[1]), Target: shortRev(c.Commit)}}, nil
		}
	}
	return nil, nil
}

// Refresh fetches the newest Guix for root.
func (p guixSystemProvider) Refresh(ctx context.Context) error {
	_, err := p.x.Run(ctx, "guix", "pull")
	return err
}

func (p guixSystemProvider) Apply(ctx context.Context, _ []model.Update) error {
	const config = "/run/current-system/configuration.scm"
	if _, err := p.x.Run(ctx, "test", "-f", config); err != nil {
		return errors.New("the running system does not keep the configuration it was built from, so patchbreech cannot build it again. Run \"guix system reconfigure\" with your configuration file. Nothing was changed")
	}
	_, err := p.x.Run(Joined(ctx), rootGuix, "system", "reconfigure", config)
	return err
}
