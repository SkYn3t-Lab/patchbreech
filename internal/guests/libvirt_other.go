// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build !windows

package guests

import (
	"context"
	"os/exec"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
)

// libvirtGuests is KVM and whatever else libvirt runs for the system.
type libvirtGuests struct{ x hostos.Executor }

// hasVirsh is whether libvirt's own command is on this machine. A test puts
// its own in.
var hasVirsh = func() bool {
	_, err := exec.LookPath("virsh")
	return err == nil
}

func (l libvirtGuests) running(ctx context.Context) ([]guest, error) {
	if !hasVirsh() {
		return nil, nil
	}
	out, err := l.x.Run(ctx, "virsh", "-c", libvirtSystem, "list", "--name", "--state-running", "--state-paused")
	if err != nil {
		return nil, err
	}
	var all []guest
	for _, line := range strings.Split(out, "\n") {
		if name := strings.TrimSpace(line); name != "" {
			all = append(all, guest{Kind: "libvirt", Name: name})
		}
	}
	return all, nil
}

func (l libvirtGuests) stop(ctx context.Context, g guest) error {
	_, err := l.x.Run(ctx, "virsh", "-c", libvirtSystem, "shutdown", "--domain", g.Name)
	return err
}

func (l libvirtGuests) start(ctx context.Context, g guest) error {
	_, err := l.x.Run(ctx, "virsh", "-c", libvirtSystem, "start", "--domain", g.Name)
	return err
}

// hold has nothing to do: libvirt starts the guests set to start with the
// machine, and nothing restarts the machine a second time.
func (libvirtGuests) hold(context.Context) (string, error)  { return "", nil }
func (libvirtGuests) release(context.Context, string) error { return nil }
