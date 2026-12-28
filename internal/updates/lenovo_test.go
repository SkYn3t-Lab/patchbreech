// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

const lenovoList = `update {"id":"n00aa01w","title":"Example BIOS Update - 11 [64]","version":"1.20","severity":"Critical","restart":5,"alone":true,"command":"winuptp.exe -s"}` + "\r\n" +
	`update {"id":"n00bb02w","title":"Example Audio Driver - 11 [64]","version":"6.0.2.1","severity":"Recommended","restart":3,"alone":true,"command":"setup.exe /s"}` + "\r\n" +
	`update {"id":"n00cc03w","title":"Example Dock Firmware","version":"0.0.0.0","severity":"Optional","restart":1,"alone":true,"command":"dock.exe /s"}` + "\r\n" +
	`update {"id":"n00dd04w","title":"Example Panel","version":"2.0","severity":"Optional","restart":0,"alone":false,"command":"panel.exe"}` + "\r\n" +
	"skipped The package x could not be retrieved\r\nlisted 4\r\n"

func TestWhatLenovosModuleLists(t *testing.T) {
	list, err := parseLenovo(lenovoList)
	if err != nil || len(list) != 4 {
		t.Fatalf("%+v, %v", list, err)
	}
	if l := list[0]; l.u.Name != "Example BIOS Update - 11 [64]" || l.u.Target != "1.20" || l.u.Severity != "critical" || l.restartsAlone() {
		t.Errorf("%+v", l)
	}
	if l := list[2]; l.u.Target != "n00cc03w" || !l.restartsAlone() {
		t.Errorf("%+v", l)
	}
	// A dock that restarts the machine: with a job that may, it comes last,
	// and a second one waits.
	another := list[2]
	another.u.Name = "Example Second Dock"
	if start, not := lenovoOrder([]lenovoUpdate{list[2], another, list[1], list[3]}, true); len(start) != 2 || start[0].ID != "n00bb02w" || start[1].ID != "n00cc03w" ||
		len(not) != 2 || !strings.Contains(not[0], "Second Dock: it waits") || !strings.Contains(not[1], "somebody at the machine") {
		t.Errorf("%+v, %q", start, not)
	}
	another.Restart = 4
	if start, not := lenovoOrder([]lenovoUpdate{another}, true); len(start) != 0 || !strings.Contains(not[0], "turns the machine off") {
		t.Errorf("%+v, %q", start, not)
	}
	if list, err := parseLenovo("skipped The remote server returned an error: (404) Not Found.\r\nlisted 0\r\n"); err == nil {
		t.Errorf("a model Lenovo has no list for was read as %+v", list)
	}
	if _, err := parseLenovo("skipped System.Management.Automation.StopUpstreamCommandsException: x\r\nlisted 0\r\n"); err != nil {
		t.Error(err)
	}
	for _, odd := range []string{"", strings.Replace(lenovoList, "listed 4", "listed 5", 1), strings.Replace(lenovoList, `"n00aa01w"`, `"a,b"`, 1), "update {\r\nlisted 1\r\n"} {
		if list, err := parseLenovo(odd); err == nil {
			t.Errorf("%.40q was read as %+v", odd, list)
		}
	}
	if none, err := parseLenovo("listed 0\r\n"); err != nil || len(none) != 0 {
		t.Errorf("none: %+v, %v", none, err)
	}
}

// lenovoMachine answers as the script does.
type lenovoMachine struct {
	did   string
	asked string
}

func (m *lenovoMachine) Run(_ context.Context, _ string, args ...string) (string, error) {
	if at := slices.Index(args, "-Install"); at > 0 {
		m.asked = args[at+1]
		return m.did, nil
	}
	return lenovoList, nil
}

func TestLenovoInstallsWhatWasNamedAndNothingElse(t *testing.T) {
	defer func() { firmwareWritten.of = map[string]bool{} }()
	ctx := context.Background()
	m := &lenovoMachine{did: `result {"id":"n00aa01w","ok":true,"status":"0","pending":"REBOOT_MANDATORY","why":""}` + "\r\n"}
	p := lenovoProvider{m, func() string { return `C:\Lenovo.Client.Update` }}
	found, err := p.Scan(ctx)
	if err != nil || len(found) != 4 || model.ImpactOf(found[1]).Class() != model.ImpactRestartHands {
		t.Fatalf("%+v, %v", found, err)
	}
	if err := p.Apply(ctx, found[:1]); err != nil || m.asked != "n00aa01w" {
		t.Errorf("%v, asked for %q", err, m.asked)
	}
	if again, err := p.Scan(ctx); err != nil || again[0].Restart != "pending" || again[1].Restart != "" {
		t.Errorf("after the BIOS: %+v, %v", again, err)
	}
	m.did = `result {"id":"n00bb02w","ok":false,"status":"7","pending":"","why":"INSTALLER_EXITCODE"}` + "\r\n"
	if err := p.Apply(ctx, found[1:3]); err == nil || !strings.Contains(err.Error(), "INSTALLER_EXITCODE (status 7)") || !strings.Contains(err.Error(), "Example Dock Firmware: its installer restarts") || m.asked != "n00bb02w" {
		t.Errorf("%v, asked for %q", err, m.asked)
	}
	m.did = ""
	if err := p.Apply(ctx, found[1:2]); err == nil || !strings.Contains(err.Error(), "did not say how it went") {
		t.Errorf("silence: %v", err)
	}
}
