// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// What a device did, and the portal has not taken, is written beside the
// identity for its owner alone, read back at the next start, and taken
// away when there is nothing left to send.
func TestResultsAreKeptAcrossAStart(t *testing.T) {
	defer logs.Reset()
	state := filepath.Join(t.TempDir(), "agent.json")
	if got := keptResults(state); got != nil {
		t.Fatalf("with no file there are %d results", len(got))
	}
	when := time.Now().Add(-time.Hour).Round(time.Second)
	keepResults(state, []keptResult{{Title: "Check it", Body: map[string]any{"id": "abc", "state": "done"}, Since: when}})
	info, err := os.Stat(keptResultsFile(state))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("the file is readable by more than its owner: %v", info.Mode().Perm())
	}
	got := keptResults(state)
	if len(got) != 1 || got[0].Title != "Check it" || got[0].Body["id"] != "abc" || got[0].Body["state"] != "done" || !got[0].Since.Equal(when) {
		t.Errorf("read back: %+v", got)
	}
	keepResults(state, nil)
	if _, err := os.Stat(keptResultsFile(state)); !os.IsNotExist(err) {
		t.Errorf("with nothing left to send the file is still there: %v", err)
	}
	if err := os.WriteFile(keptResultsFile(state), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := keptResults(state); got != nil {
		t.Errorf("a file that cannot be read gave %d results", len(got))
	}
	if _, err := os.Stat(keptResultsFile(state)); err != nil {
		t.Errorf("a file that cannot be read was not left where it is: %v", err)
	}
}
