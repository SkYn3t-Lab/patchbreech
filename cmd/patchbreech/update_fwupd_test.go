// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// fwupdMachine has two disks of one model, a dock and a BIOS; what was
// written to the BIOS waits for a restart, and the dock takes it at once.
type fwupdMachine struct {
	dock string
	ran  []string
}

func (m *fwupdMachine) Run(_ context.Context, name string, args ...string) (string, error) {
	m.ran = append(m.ran, strings.Join(args, " "))
	if args[0] == "update" && args[1] == "dddd4444" {
		m.dock = ""
	}
	if args[0] != "get-updates" {
		return "", nil
	}
	return `{"Devices":[
		{"Name":"Example SSD","DeviceId":"aaaa1111bbbb","Version":"1.0","Releases":[{"Version":"1.2","Urgency":"high","Issues":["CVE-2026-0002"]},{"Version":"1.1","Issues":["CVE-2026-0001"]}]},
		{"Name":"Example SSD","DeviceId":"cccc3333dddd","Version":"1.0","Releases":[{"Version":"1.2"}]},
		{"Name":"Webcam","DeviceId":"ffff","Version":"9"},` + m.dock + `
		{"Name":"System Firmware","DeviceId":"eeee5555","Version":"1.40.0","Releases":[{"Version":"1.40.1","Urgency":"critical"}]}]}`, nil
}

func TestFirmwareThroughFwupd(t *testing.T) {
	defer func() { firmwareWritten.of = map[string]bool{} }()
	m := &fwupdMachine{dock: `{"Name":"Dock","DeviceId":"dddd4444","Version":"3","Releases":[{"Version":"4"}]},`}
	p := fwupdProvider{m}
	ctx := context.Background()
	found, err := p.Scan(ctx)
	if err != nil || len(found) != 4 {
		t.Fatalf("%+v, %v", found, err)
	}
	if u := found[0]; u.Name != "Example SSD aaaa1111" || u.Target != "1.2" || strings.Join(u.CVEs, " ") != "CVE-2026-0001 CVE-2026-0002" || u.Severity != "important" || !u.Security {
		t.Errorf("a disk: %+v", u)
	}
	if found[1].Name == found[0].Name || found[3].Name != "System Firmware" || model.ImpactOf(found[3]).Class() != model.ImpactRestartHands {
		t.Errorf("%+v", found)
	}
	if err := p.Apply(ctx, found[2:]); err != nil || !firmwareWaits() {
		t.Fatal(err, firmwareWaits())
	}
	if n := strings.Count(strings.Join(m.ran, "\n"), "update dddd4444 --assume-yes --no-reboot-check") + strings.Count(strings.Join(m.ran, "\n"), "update eeee5555"); n != 2 {
		t.Errorf("what ran: %q", m.ran)
	}
	after, _ := p.Scan(ctx)
	done, left := settledAfter(found[2:], after)
	if len(left) != 0 || len(done) != 2 || done[1].Detail != waitsForRestart || done[0].Detail != "" {
		t.Errorf("done %+v, left %+v", done, left)
	}
	if len(firmwareWritten.of) != 1 {
		t.Errorf("waiting for a restart: %v", firmwareWritten.of)
	}
	if err := p.Apply(ctx, []model.Update{{Name: "Dock"}}); err == nil {
		t.Error("an update that is gone was installed")
	}
}

func TestFirmwareIsInstalledOnlyWhenItIsNamed(t *testing.T) {
	pending := []model.Update{{Provider: "apt", Name: "curl", Current: "1", Target: "2"}, {Provider: model.FwupdKind, Name: "System Firmware", Current: "1.0", Target: "1.1", Security: true}}
	for name, c := range map[string]struct {
		s    model.Selection
		want int
	}{
		"everything":     {model.Selection{Mode: "all"}, 1},
		"security":       {model.Selection{Mode: "security"}, 0},
		"the kind":       {model.Selection{Mode: "all", Providers: []string{model.FwupdKind}}, 1},
		"both kinds":     {model.Selection{Mode: "all", Providers: []string{"apt", model.FwupdKind}}, 2},
		"a pattern":      {model.Selection{Mode: "match", Match: "*"}, 1},
		"the one update": {model.Selection{Mode: "manual", Items: []model.Item{{Provider: model.FwupdKind, Name: "System Firmware"}}}, 1},
	} {
		chosen, _, skipped := c.s.Pick(pending)
		if len(chosen) != c.want {
			t.Errorf("%s: %+v", name, chosen)
		}
		if name == "everything" && (len(skipped) != 1 || !strings.Contains(c.s.Leaves(skipped[0]), "names the kind fwupd")) {
			t.Errorf("%s: left out %+v", name, skipped)
		}
	}
}
