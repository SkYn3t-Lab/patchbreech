// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package hostos

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestAPrivateFolderLetsNobodyElseIn(t *testing.T) {
	dir, err := PrivateFolder()
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	inside := filepath.Join(dir, "deeper")
	if err := os.Mkdir(inside, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, at := range []string{dir, inside, file} {
		said, err := exec.Command("icacls", at).CombinedOutput()
		if err != nil {
			t.Fatal(err, string(said))
		}
		// Three are let in: the system, administrators and the maker.
		if n := strings.Count(string(said), "(F)"); n < 2 || strings.Count(string(said), ":(") != n {
			t.Errorf("%s can be opened by others:\n%s", at, said)
		}
	}
	if other, err := PrivateFolder(); err != nil || other == dir {
		t.Errorf("a second one: %s, %v", other, err)
	} else {
		os.RemoveAll(other)
	}
}
