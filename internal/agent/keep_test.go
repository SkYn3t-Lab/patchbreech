// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package agent

import (
	"os"
	"path/filepath"
	"testing"
)

// Whether an identity can be kept is found out by writing, and nothing is
// left behind by the asking.
func TestWhetherAnIdentityCanBeKept(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "new", "folder", "agent.json")
	if err := canKeep(path); err != nil {
		t.Fatalf("a path under folders that can be made: %v", err)
	}
	if left, _ := os.ReadDir(filepath.Dir(path)); len(left) != 0 {
		t.Errorf("asking left %d file(s) behind", len(left))
	}
	file := filepath.Join(dir, "a-file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := canKeep(filepath.Join(file, "agent.json")); err == nil {
		t.Errorf("a path under a file was said to be writable")
	}
}
