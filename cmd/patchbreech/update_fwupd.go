// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// Firmware on Linux, through fwupd: the machine's own, and that of its
// disks, docks and other devices whose makers publish it for fwupd.
//
// Firmware is not like a package. A bad one can leave a machine that does
// not start, and there is seldom a way back. So a job or a policy installs
// it only when it names this kind, or the update itself: "everything
// pending" does not take it along (onlyWhenNamed).

// fwupdKind is what this kind of update is called.
const fwupdKind = "fwupd"

// onlyWhenNamed are the kinds a job has to name to install any of them.
var onlyWhenNamed = map[string]bool{fwupdKind: true, dellKind: true, insideKind: true}

// unnamed says why a selection leaves an update of a kind that has to be
// named, or nothing.
func (s Selection) unnamed(u Update) string {
	mode, _, _ := strings.Cut(s.Mode, "+")
	if !onlyWhenNamed[u.Provider] || mode == "manual" || slices.Contains(s.Providers, u.Provider) {
		return ""
	}
	if u.Provider == insideKind {
		return "The packages inside a running container are updated only by a job or a policy that names the kind " + u.Provider + "."
	}
	return "Firmware and drivers are installed only by a job or a policy that names the kind " + u.Provider + "."
}

type fwupdProvider struct{ x Executor }

func (fwupdProvider) Name() string { return fwupdKind }

func (p fwupdProvider) Present(ctx context.Context) bool {
	_, err := p.x.Run(ctx, "fwupdmgr", "--version")
	return err == nil
}

// Refresh fetches the list of published firmware. fwupd ends with 2 when
// the list it has is recent enough, which is no error.
func (p fwupdProvider) Refresh(ctx context.Context) error {
	if out, err := p.x.Run(ctx, "fwupdmgr", "refresh", "--json"); err != nil && !nothingToDo(err) {
		return fwupdSaid(out, err)
	}
	return nil
}

// nothingToDo reports whether a command ended with status 2, fwupd's word
// for "successfully executed, and no action".
func nothingToDo(err error) bool {
	return exitCode(err) == 2
}

// fwupdSaid takes fwupd's own words out of the JSON it prints an error in.
func fwupdSaid(out string, err error) error {
	var said struct{ Error struct{ Message string } }
	if json.Unmarshal([]byte(out), &said) == nil && said.Error.Message != "" {
		return errors.New(said.Error.Message)
	}
	return err
}

// firmware is one device fwupd has something newer for.
type firmware struct {
	id   string
	mark string // the device and the version, for what waits for a restart
	u    Update
}

// parseFwupd reads what "fwupdmgr get-updates --json" prints: the devices,
// each with its version and the releases above it, the newest first. The
// names are those of libfwupd's fwupd-device.c and fwupd-release.c.
func parseFwupd(out string) ([]firmware, error) {
	var said struct {
		Devices []struct {
			Name, DeviceId, Version string
			Releases                []struct {
				Version, Urgency string
				Issues           []string
			}
		}
	}
	if err := json.Unmarshal([]byte(out), &said); err != nil {
		return nil, errors.New("what fwupd says is pending was not understood")
	}
	names := map[string]int{}
	for _, d := range said.Devices {
		if len(d.Releases) > 0 {
			names[d.Name]++
		}
	}
	var list []firmware
	for _, d := range said.Devices {
		if len(d.Releases) == 0 || d.DeviceId == "" {
			continue
		}
		name := d.Name
		if name == "" || names[name] > 1 {
			// Two disks of one model are two devices.
			name = strings.TrimSpace(name + " " + text.Clip(d.DeviceId, 8))
		}
		// What every release above the present one fixes comes with the
		// newest.
		var cves []string
		for _, r := range d.Releases {
			for _, i := range r.Issues {
				cves = append(cves, cvesIn(i)...)
			}
		}
		newest := d.Releases[0]
		u := Update{Provider: fwupdKind, Name: name, Current: d.Version, Target: newest.Version, CVEs: tidyCVEs(cves)}
		// The publisher's own scale: low, medium, high, critical.
		u.Severity = map[string]string{"low": "low", "medium": "moderate", "high": "important", "critical": "critical"}[newest.Urgency]
		u.Security = len(u.CVEs) > 0
		list = append(list, firmware{d.DeviceId, d.DeviceId + "\x00" + newest.Version, u})
	}
	return list, nil
}

// firmwareWritten is what this process has had written and the machine
// takes at its next start. The start ends the process too.
var firmwareWritten = struct {
	sync.Mutex
	of map[string]bool
}{of: map[string]bool{}}

// firmwareWaits reports whether firmware, or a driver from its maker's
// page, waits for a restart.
func firmwareWaits() bool {
	firmwareWritten.Lock()
	defer firmwareWritten.Unlock()
	return len(firmwareWritten.of) > 0 || releaseWaits.any()
}

func (p fwupdProvider) pending(ctx context.Context) ([]firmware, error) {
	out, err := p.x.Run(ctx, "fwupdmgr", "get-updates", "--json", "--no-metadata-check", "--no-remote-check", "--no-unreported-check")
	if nothingToDo(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fwupdSaid(out, err)
	}
	return parseFwupd(out)
}

func (p fwupdProvider) Scan(ctx context.Context) ([]Update, error) {
	list, err := p.pending(ctx)
	if err != nil {
		return nil, err
	}
	firmwareWritten.Lock()
	defer firmwareWritten.Unlock()
	// What a device took at once is no longer listed, and waits for nothing.
	for mark := range firmwareWritten.of {
		if !slices.ContainsFunc(list, func(f firmware) bool { return f.mark == mark }) {
			delete(firmwareWritten.of, mark)
		}
	}
	var out []Update
	for _, f := range list {
		if firmwareWritten.of[f.mark] {
			f.u.Restart = "pending"
		}
		out = append(out, f.u)
	}
	return out, nil
}

// Apply has fwupd write each. It never restarts the machine itself: that is
// the job's to do, in its window.
func (p fwupdProvider) Apply(ctx context.Context, updates []Update) error {
	list, err := p.pending(ctx)
	if err != nil {
		return err
	}
	var failed []string
	for _, u := range updates {
		at := slices.IndexFunc(list, func(f firmware) bool { return f.u.Name == u.Name })
		if at < 0 {
			failed = append(failed, u.Name+": fwupd no longer has an update for it")
			continue
		}
		f := list[at]
		out, err := p.x.Run(ctx, "fwupdmgr", "update", f.id, "--assume-yes", "--no-reboot-check", "--no-metadata-check", "--no-remote-check", "--no-unreported-check")
		if err != nil {
			failed = append(failed, fmt.Sprintf("%s: %v", u.Name, fwupdSaid(out, err)))
			continue
		}
		firmwareWritten.Lock()
		firmwareWritten.of[f.mark] = true
		firmwareWritten.Unlock()
	}
	if len(failed) > 0 {
		return errors.New(strings.Join(failed, "; "))
	}
	return nil
}
