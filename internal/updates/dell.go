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
	"slices"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// Firmware and drivers of Dell machines on Windows, through Dell Command |
// Update where it is installed (its dcu-cli.exe).
//
// As with all firmware, a job or a policy has to name this kind. Dell's
// tool cannot be told which updates to install, only which types of them. So
// an update is installed with the others of its type or not at all: when a
// job leaves one of them out, none of that type is installed, and it says so.

type dellProvider struct {
	x hostos.Executor
	// tool is where dcu-cli.exe is, or nothing.
	tool func() string
}

func (dellProvider) Name() string { return model.DellKind }

func dellTool() string {
	for _, folder := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)")} {
		at := filepath.Join(folder, "Dell", "CommandUpdate", "dcu-cli.exe")
		if _, err := os.Stat(at); folder != "" && err == nil {
			return at
		}
	}
	return ""
}

func (p dellProvider) Present(context.Context) bool { return p.tool() != "" }

// dellLine is one update in what a scan prints:
//
//	R49F9: Dell TPM 2.0 Firmware Update Utility - Firmware -- Urgent -- SY
//
// It is the release's ID, its name, its type, how urgent Dell calls it, and
// its category. No version is printed, so the ID stands for it.
var (
	dellLine  = regexp.MustCompile(`^([A-Z0-9]{4,8}): (.+) - ([A-Za-z ]+) -- ([A-Za-z ]+) -- \S+$`)
	dellCount = regexp.MustCompile(`(?m)Number of applicable updates[^:]*:\s*(\d+)`)
	dellTypes = map[string]string{"bios": "bios", "firmware": "firmware", "driver": "driver", "application": "application"}
)

type dellUpdate struct {
	kind string // the type, as the tool is told it
	u    model.Update
}

// parseDell reads the list, and refuses one that holds fewer updates than
// it says it does: what cannot be read is never taken for nothing.
func parseDell(out string) ([]dellUpdate, error) {
	said := dellCount.FindStringSubmatch(out)
	if said == nil {
		return nil, errors.New("Dell Command | Update did not say how many updates there are")
	}
	var list []dellUpdate
	for _, line := range strings.Split(out, "\n") {
		m := dellLine.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		kind := dellTypes[strings.ToLower(m[3])]
		if kind == "" {
			kind = "others"
		}
		u := model.Update{Provider: model.DellKind, Name: m[2], Target: m[1]}
		u.Severity = map[string]string{"urgent": "important", "recommended": "moderate", "optional": "low"}[strings.ToLower(m[4])]
		list = append(list, dellUpdate{kind, u})
	}
	if fmt.Sprint(len(list)) != said[1] {
		return nil, fmt.Errorf("Dell Command | Update says there are %s updates, and %d of them could be read", said[1], len(list))
	}
	return list, nil
}

// dellSaid turns a status of dcu-cli into words. The meanings are those of
// Dell's own reference of the command.
func dellSaid(err error) error {
	why := map[int]string{
		2:    "an unknown error in it",
		3:    "this machine was not made by Dell",
		5:    "a restart from an earlier update is still to be made, and nothing was installed",
		3003: "its service is busy; the next scan asks again",
		3004: "it is updating itself; the next scan asks again",
		3005: "its service is installing something; the next scan asks again",
	}[exitCode(err)]
	if why == "" {
		return fmt.Errorf("Dell Command | Update: %w", err)
	}
	return errors.New("Dell Command | Update: " + why)
}

func (p dellProvider) pending(ctx context.Context) ([]dellUpdate, error) {
	out, err := p.x.Run(ctx, p.tool(), "/scan")
	if exitCode(err) == 500 {
		return nil, nil // "no updates were found"
	}
	if err != nil {
		return nil, dellSaid(err)
	}
	return parseDell(out)
}

func dellMark(u model.Update) string { return model.DellKind + "\x00" + u.Target }

func (p dellProvider) Scan(ctx context.Context) ([]model.Update, error) {
	list, err := p.pending(ctx)
	if err != nil {
		return nil, err
	}
	firmwareWritten.Lock()
	defer firmwareWritten.Unlock()
	var out []model.Update
	for _, d := range list {
		if firmwareWritten.of[dellMark(d.u)] {
			d.u.Restart = "pending"
		}
		out = append(out, d.u)
	}
	return out, nil
}

func (p dellProvider) Apply(ctx context.Context, updates []model.Update) error {
	list, err := p.pending(ctx)
	if err != nil {
		return err
	}
	asked := func(d dellUpdate) bool {
		return slices.ContainsFunc(updates, func(u model.Update) bool { return u.Target == d.u.Target })
	}
	var kinds, left []string
	for _, d := range list {
		if asked(d) && !slices.Contains(kinds, d.kind) {
			kinds = append(kinds, d.kind)
		}
	}
	for _, kind := range slices.Clone(kinds) {
		for _, d := range list {
			if d.kind == kind && !asked(d) {
				left = append(left, fmt.Sprintf("nothing of the type %s was installed, because Dell's tool would have installed %s as well, which this job leaves out", kind, d.u.Name))
				kinds = slices.DeleteFunc(kinds, func(k string) bool { return k == kind })
				break
			}
		}
	}
	if len(kinds) > 0 {
		_, err := p.x.Run(ctx, p.tool(), "/applyUpdates", "-updateType="+strings.Join(kinds, ","), "-reboot=disable")
		if exitCode(err) == 1 { // "a reboot was required"
			firmwareWritten.Lock()
			for _, d := range list {
				if slices.Contains(kinds, d.kind) {
					firmwareWritten.of[dellMark(d.u)] = true
				}
			}
			firmwareWritten.Unlock()
			err = nil
		}
		if err != nil {
			left = append(left, dellSaid(err).Error())
		}
	}
	if len(left) > 0 {
		return errors.New(strings.Join(left, "; "))
	}
	return nil
}
