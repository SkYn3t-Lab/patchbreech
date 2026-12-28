// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// dellMachine answers as dcu-cli does.
type dellMachine struct {
	list       string
	scan, does int // the statuses it ends with
	ran        []string
}

func (m *dellMachine) Run(_ context.Context, _ string, args ...string) (string, error) {
	m.ran = append(m.ran, strings.Join(args, " "))
	status := m.does
	if args[0] == "/scan" {
		status = m.scan
	}
	if status == 0 {
		return m.list, nil
	}
	return m.list, exec.Command("sh", "-c", "exit "+map[int]string{1: "1", 5: "5"}[status]).Run()
}

const dellList = "Checking for updates...\r\nNumber of applicable updates for the current system configuration: 3\r\n" +
	"R49F9: Dell TPM 2.0 Firmware Update Utility - Firmware -- Urgent -- SY\r\n" +
	"ABC12: Example Network - Driver, version A - Driver -- Recommended -- NI\r\n" +
	"DEF34: Example Audio Driver - Driver -- Optional -- AU\r\nExecution completed.\r\n"

func TestWhatDellsToolLists(t *testing.T) {
	list, err := parseDell(dellList)
	if err != nil || len(list) != 3 {
		t.Fatalf("%+v, %v", list, err)
	}
	if d := list[0]; d.kind != "firmware" || d.u.Name != "Dell TPM 2.0 Firmware Update Utility" || d.u.Target != "R49F9" || d.u.Severity != "important" {
		t.Errorf("%+v", d)
	}
	if list[1].u.Name != "Example Network - Driver, version A" || list[1].kind != "driver" {
		t.Errorf("%+v", list[1])
	}
	for _, odd := range []string{"", "Checking for updates...", strings.Replace(dellList, "configuration: 3", "configuration: 4", 1)} {
		if list, err := parseDell(odd); err == nil {
			t.Errorf("%q was read as %+v", odd, list)
		}
	}
	if none, err := parseDell("Number of applicable updates for the current system configuration: 0\r\n"); err != nil || len(none) != 0 {
		t.Errorf("none: %+v, %v", none, err)
	}
}

func TestDellsToolInstallsByType(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in ends with a status by way of a shell")
	}
	defer func() { firmwareWritten.of = map[string]bool{} }()
	ctx := context.Background()
	m := &dellMachine{list: dellList, does: 1}
	p := dellProvider{m, func() string { return `C:\dcu-cli.exe` }}
	found, err := p.Scan(ctx)
	if err != nil || len(found) != 3 || model.ImpactOf(found[0]).Class() != model.ImpactRestartHands {
		t.Fatalf("%+v, %v", found, err)
	}
	// The firmware and one of the two drivers.
	err = p.Apply(ctx, found[:2])
	if err == nil || !strings.Contains(err.Error(), "would have installed Example Audio Driver as well") || m.ran[len(m.ran)-1] != "/applyUpdates -updateType=firmware -reboot=disable" {
		t.Errorf("%v, ran %q", err, m.ran)
	}
	after, _ := p.Scan(ctx)
	if after[0].Restart != "pending" || after[1].Restart != "" || !firmwareWaits() {
		t.Errorf("afterward: %+v", after)
	}
	if err := p.Apply(ctx, found); err != nil || m.ran[len(m.ran)-1] != "/applyUpdates -updateType=firmware,driver -reboot=disable" {
		t.Errorf("%v, ran %q", err, m.ran)
	}
	m.does = 5
	if err := p.Apply(ctx, found); err == nil || !strings.Contains(err.Error(), "nothing was installed") {
		t.Errorf("a restart is still to be made: %v", err)
	}
}
