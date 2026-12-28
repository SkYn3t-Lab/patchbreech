// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// What was read of what updates fix is written down and taken in again at
// the next start: all of it that is not too old, nothing over what was
// read since, and nothing from a file that cannot be read.
func TestWhatUpdatesFixIsKeptAcrossAStart(t *testing.T) {
	defer logs.Reset()
	path := filepath.Join(t.TempDir(), "agent.json.fixes")
	var before kept
	before.Write(path)
	if _, err := os.Stat(path); err == nil {
		t.Fatal("a store nothing was put in was written down")
	}
	before.put("openssl=3.0.1>3.0.2", "CVE-2026-0001 CVE-2026-0002")
	before.put("vim=9.0>9.1", "-")
	before.Write(path)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("the file is readable by others: %v", info.Mode().Perm())
	}
	// Nothing new: nothing is written.
	old := info.ModTime()
	os.Chtimes(path, old.Add(-time.Hour), old.Add(-time.Hour))
	before.Write(path)
	if info, _ := os.Stat(path); !info.ModTime().Equal(old.Add(-time.Hour)) {
		t.Error("the file was written again with nothing new to say")
	}

	var after kept
	after.put("vim=9.0>9.1", "CVE-2026-0003") // read since the start
	if n := after.Read(path, time.Hour); n != 1 {
		t.Fatalf("%d items were taken in, want the one the store had not", n)
	}
	if v, ok := after.get("openssl=3.0.1>3.0.2", time.Hour); !ok || v != "CVE-2026-0001 CVE-2026-0002" {
		t.Errorf("what openssl fixes after the start: %q, %v", v, ok)
	}
	if v, _ := after.get("vim=9.0>9.1", time.Hour); v != "CVE-2026-0003" {
		t.Errorf("what was read since the start was replaced by the file's: %q", v)
	}
	// It keeps the day it was read, so that it grows old as it would have.
	var aged kept
	if n := aged.Read(path, time.Nanosecond); n != 0 {
		t.Errorf("%d items older than they may be were taken in", n)
	}
	// A file that is no such file holds nothing, and says so.
	os.WriteFile(path, []byte("not what was written"), 0o600)
	var broken kept
	if n := broken.Read(path, time.Hour); n != 0 {
		t.Errorf("%d items were taken from a file that cannot be read", n)
	}
	if n := broken.Read(filepath.Join(t.TempDir(), "none"), time.Hour); n != 0 {
		t.Errorf("%d items were taken from no file", n)
	}
}
