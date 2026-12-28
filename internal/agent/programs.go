// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package agent

import (
	"encoding/json"
	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
	"os"
	"path/filepath"
)

func programsFile(statePath string) string { return statePath + ".programs" }

func readPrograms(statePath string) {
	var all []updates.VendorProgram
	if text, err := os.ReadFile(filepath.Clean(programsFile(statePath))); err == nil && json.Unmarshal(text, &all) == nil {
		updates.VendorPrograms.Set(all)
	}
}

// takePrograms keeps what the portal gave and reports whether it is
// something else than before. An agent that may not run scripts takes none,
// and says so once.
func takePrograms(statePath string, given []updates.VendorProgram, scripts bool) bool {
	if !scripts {
		if len(given) > 0 && updates.VendorPrograms.Refused() {
			logs.Logf("warn", "The portal names programs to update from their makers' release pages. This agent was not started with --allow-scripts, so it does not", "programs", len(given))
		}
		given = nil
	}
	if !updates.VendorPrograms.Set(given) {
		return false
	}
	if len(given) == 0 {
		os.Remove(programsFile(statePath))
	} else {
		hostos.WriteJSON(programsFile(statePath), given)
	}
	return true
}
