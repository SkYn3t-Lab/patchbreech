// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// A release of OpenWrt is installed the way OpenWrt documents it: its
// official image for exactly that device is checked against the sum it
// publishes and written by sysupgrade, which keeps the settings. The
// packages somebody added are not in that image, and are put back after it
// (openwrt_packages.go).
//
// It is done from another machine, over SSH, because a device cannot watch
// itself being written over: that machine first fetches a copy of the
// settings, and afterward waits until the device answers and says which
// release it runs.

// OpenWrtSettings is the folder the settings of a device are kept in before
// a release is written to it. They hold its passwords.
var OpenWrtSettings string

// openwrtWaits is how often a device that is being written is asked whether
// it is back, for how long, and how long its way to the internet may then
// take to come up.
var openwrtWaits = struct{ every, most, online time.Duration }{10 * time.Second, 20 * time.Minute, 15 * time.Minute}

const openwrtImage = "/tmp/patchbreech-openwrt.bin"

// openwrtFetch prints or keeps one file of OpenWrt's download server.
const openwrtFetch = `uclient-fetch -q -T 60 -O "$1" "$2" 2>/dev/null || wget -q -T 60 -O "$1" "$2"`

// stands says what stands in the way of installing a release on this device,
// or nothing.
func (p openwrtProvider) stands() string {
	if _, here := p.x.(hostos.Local); here {
		return openwrtByAnother
	}
	return ""
}

func (p openwrtProvider) release(ctx context.Context) (string, error) {
	out, err := p.x.Run(ctx, "cat", "/etc/openwrt_release")
	return openwrtValue(out, "DISTRIB_RELEASE"), err
}

// plainName is what a file can be called after a device.
var plainName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// keepSettings fetches the device's settings, as sysupgrade itself keeps
// them, into a file only this agent's account can read.
func (p openwrtProvider) keepSettings(ctx context.Context, have string) (string, error) {
	if OpenWrtSettings == "" {
		return "", errors.New("this agent has no folder to keep the device's settings in")
	}
	out, err := p.x.Run(ctx, "sh", "-c", "sysupgrade -b /tmp/patchbreech-settings.tgz >/dev/null 2>&1 && cat /tmp/patchbreech-settings.tgz; e=$?; rm -f /tmp/patchbreech-settings.tgz; exit $e")
	// The error itself is left out: it carries what the command printed, and
	// that can be a part of the settings.
	if err != nil || !strings.HasPrefix(out, "\x1f\x8b") {
		return "", errors.New("the device did not hand over a copy of them")
	}
	name, _ := p.x.Run(ctx, "cat", "/proc/sys/kernel/hostname")
	if err := os.MkdirAll(OpenWrtSettings, 0o700); err != nil {
		return "", err
	}
	at := filepath.Join(OpenWrtSettings, plainName.ReplaceAllString(strings.TrimSpace(name), "-")+"-"+have+"-"+time.Now().Format("20060102-150405")+".tar.gz")
	return at, os.WriteFile(at, []byte(out), 0o600)
}

// fetchImage puts the image on the device, holds it to the sum OpenWrt
// publishes, and has sysupgrade say whether it fits the device.
func (p openwrtProvider) fetchImage(ctx context.Context, from, sum string) error {
	if _, err := p.x.Run(ctx, "sh", "-c", openwrtFetch, "sh", openwrtImage, from); err != nil {
		return fmt.Errorf("the image could not be fetched from %s: %w", from, err)
	}
	out, err := p.x.Run(ctx, "sha256sum", openwrtImage)
	if err != nil {
		return err
	}
	if got, _, _ := strings.Cut(out, " "); got != sum {
		return errors.New("the image does not have the sum OpenWrt publishes for it")
	}
	if _, err := p.x.Run(Joined(ctx), "sysupgrade", "-T", openwrtImage); err != nil {
		return fmt.Errorf("the device's own check refused the image: %w", err)
	}
	return nil
}

func (p openwrtProvider) Apply(ctx context.Context, updates []model.Update) error {
	if len(updates) != 1 || !openwrtRelease.MatchString(updates[0].Target) {
		return errors.New("one release of OpenWrt can be installed at a time")
	}
	to := updates[0].Target
	if !mayRestart(ctx) {
		return errors.New("writing a release of OpenWrt restarts the device, so it is done only by a job that may restart it, on a device whose restart is allowed. Nothing was changed")
	}
	if why := p.stands(); why != "" {
		return errors.New(why)
	}
	have, err := p.release(ctx)
	if err != nil {
		return err
	}
	d, err := p.device(ctx, have, to)
	if err != nil {
		return fmt.Errorf("nothing was changed: %w", err)
	}
	if err := p.fetchImage(ctx, d.image, d.sum); err != nil {
		p.x.Run(ctx, "rm", "-f", openwrtImage)
		return fmt.Errorf("nothing was changed: %w", err)
	}
	kept, err := p.keepSettings(ctx, have)
	if err != nil {
		p.x.Run(ctx, "rm", "-f", openwrtImage)
		return fmt.Errorf("the device's settings could not be saved first, so nothing was changed: %w", err)
	}
	logs.Logf("info", "Saved the settings of an OpenWrt device before writing a release to it", "file", kept, "from", have, "to", to, "packages", strings.Join(d.added, " "))
	// In the background on the far side, so that the connection closes
	// before the device goes down.
	if _, err := p.x.Run(ctx, "sh", "-c", "(sleep 3; sysupgrade "+openwrtImage+") >/tmp/patchbreech-install.log 2>&1 </dev/null &"); err != nil {
		return err
	}
	if err := p.back(ctx, have, to, kept); err != nil {
		return err
	}
	return p.putBack(ctx, d.added)
}

// Confirm asks the device which release it runs. The scan after an install
// also needs the list OpenWrt publishes, and a router that has just restarted
// may not have its way out to the internet yet.
func (p openwrtProvider) Confirm(ctx context.Context, asked []model.Update) map[string]vouched {
	have, err := p.release(ctx)
	if err != nil {
		return nil
	}
	said := map[string]vouched{}
	for _, u := range asked {
		said[u.Name] = vouched{there: have == u.Target, why: "the device runs " + have}
	}
	return said
}

// back waits until the device runs the release it was given.
func (p openwrtProvider) back(ctx context.Context, have, to, kept string) error {
	settings := ". Its settings from before are in " + kept + " on the machine of the agent that looks after it"
	began, gone := time.Now(), false
	for time.Since(began) < openwrtWaits.most {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(openwrtWaits.every):
		}
		ask, cancel := context.WithTimeout(ctx, 20*time.Second)
		now, err := p.release(ask)
		cancel()
		switch {
		case err != nil:
			gone = true
		case now == to:
			return nil
		case gone:
			return errors.New("the device restarted and runs " + now + ", not " + to + settings)
		default:
			// It still answers as before: either it has not begun, or
			// sysupgrade ended without writing anything, and then says why.
			said, _ := p.x.Run(ctx, "sh", "-c", "pidof sysupgrade >/dev/null || cat /tmp/patchbreech-install.log")
			if said = strings.TrimSpace(said); said != "" && time.Since(began) > 6*openwrtWaits.every {
				return errors.New("the release was not written, and the device runs " + have + " as before: " + text.Clip(said, 500))
			}
		}
	}
	if gone {
		return errors.New("the device has not answered since the release was written to it" + settings)
	}
	return errors.New("the device still runs " + have + settings)
}
