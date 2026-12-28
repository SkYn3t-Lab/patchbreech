// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package agent

import (
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
	"path/filepath"
	"testing"
)

func TestAnAgentKeepsItsPrograms(t *testing.T) {
	defer updates.VendorPrograms.Set(nil)
	defer logs.Reset()
	state := filepath.Join(t.TempDir(), "agent.json")
	all := []updates.VendorProgram{AProgram()}
	if takePrograms(state, all, false) || len(updates.VendorPrograms.List()) != 0 {
		t.Error("an agent that may not run scripts took a program")
	}
	if !takePrograms(state, all, true) || takePrograms(state, all, true) {
		t.Error("the programs are new the first time and not the second")
	}
	updates.VendorPrograms.Set(nil)
	readPrograms(state)
	if got := updates.VendorPrograms.List(); len(got) != 1 || got[0].Name != "tool" {
		t.Errorf("after a restart: %+v", got)
	}
	takePrograms(state, nil, true)
	readPrograms(state)
	if got := updates.VendorPrograms.List(); len(got) != 0 {
		t.Errorf("after the portal took it back: %+v", got)
	}
}

func AProgram() updates.VendorProgram {
	return updates.VendorProgram{Name: "tool", Path: "/usr/local/bin/tool", Repo: "team/tool", File: "tool_{version}.tar.gz", Sum: "checksums.txt", Member: "tool"}
}
