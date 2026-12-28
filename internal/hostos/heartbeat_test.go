// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package hostos

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Another updater's heartbeat file says nothing about this process.
func TestAliveIsAboutThisProcess(t *testing.T) {
	old := heartbeatPath
	defer func() { heartbeatPath = old }()
	heartbeatPath = filepath.Join(t.TempDir(), "beat")
	if err := Alive(); err != nil {
		t.Errorf("a process that is starting is said to be ill: %v", err)
	}
	Beat("idle", time.Now().Add(time.Hour))
	past := time.Now().Add(-time.Hour).Unix()
	if err := os.WriteFile(heartbeatPath, []byte(fmt.Sprintf("%d idle %d\n", past, past)), 0o600); err != nil {
		t.Fatal(err)
	}
	if HealthCheck() == nil {
		t.Error("the file's old beat was taken for a fresh one")
	}
	if err := Alive(); err != nil {
		t.Errorf("another's file was taken for this process: %v", err)
	}
	lastBeat.Store(fmt.Sprintf("%d idle %d\n", past, past))
	if Alive() == nil {
		t.Error("a scheduler that stopped is said to be well")
	}
}
