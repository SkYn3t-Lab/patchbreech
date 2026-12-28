// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package agent

import (
	"context"
	"fmt"
	"github.com/SkYn3t-Lab/patchbreech/internal/guests"
	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
	"os/exec"
	"runtime"
)

// LocalHost is this machine for whoever looks after it without a portal.
func LocalHost(list []updates.Provider, caps model.Caps, statePath string) updates.Host {
	return localHost(list, caps, guests.Here(statePath))
}

// localSoftware lists what is installed here, with what winget calls each
// program on Windows.
func localSoftware(list []updates.Provider) func(context.Context) []model.Package {
	return func(ctx context.Context) []model.Package {
		_, software := updates.Inventory(ctx, hostos.Local{}, true)
		for _, p := range list {
			if w, ok := p.(updates.WingetProvider); ok && w.Present(ctx) {
				software = w.MarkNoSource(ctx, software)
			}
		}
		return software
	}
}

// localHost is this machine.
func localHost(list []updates.Provider, caps model.Caps, guests guests.Keeper) updates.Host {
	h := updates.Host{Software: localSoftware(list), List: list, Admin: caps.Root, Script: hostos.RunScript, NeedsReboot: func(context.Context) bool { return updates.RebootRequired() }, Warn: updates.Countdown}
	if caps.Reboot {
		h.Reboot = func(ctx context.Context) (string, error) {
			stopped, err := guests.Before(ctx)
			if err != nil {
				return "", err
			}
			// A minute's delay leaves time to send the result first.
			cmd := exec.CommandContext(ctx, "shutdown", "-r", "+1")
			if runtime.GOOS == "windows" {
				cmd = exec.CommandContext(ctx, "shutdown", "/r", "/t", "60")
			} else if _, err := exec.LookPath("shutdown"); err != nil {
				// Alpine and OpenWrt have no shutdown, only a reboot that acts
				// at once, so the wait is done here, in a shell left behind.
				cmd = exec.CommandContext(ctx, "sh", "-c", "command -v reboot >/dev/null || exit 127; (sleep 60; reboot) >/dev/null 2>&1 &")
			}
			if out, err := cmd.CombinedOutput(); err != nil {
				if stopped > 0 {
					guests.CalledOff(ctx)
				}
				return "", fmt.Errorf("%w: %s", err, out)
			}
			if stopped > 0 {
				return fmt.Sprintf("The device restarts in one minute. %s that ran on it %s shut down first, and will be started again after it.", text.Plural(stopped, "virtual machine"), map[bool]string{true: "was", false: "were"}[stopped == 1]), nil
			}
			return "The device restarts in one minute.", nil
		}
	}
	return h
}
