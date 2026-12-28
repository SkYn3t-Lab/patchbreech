// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package main

import (
	"bytes"
	"debug/pe"
	"os"
	"path/filepath"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/version"
)

// The files the linker puts into the program for Windows are of the version
// the program says it is.
func TestTheDetailsAreOfThisVersion(t *testing.T) {
	ico, err := os.ReadFile(filepath.Join("..", "..", "..", picture))
	if err != nil {
		t.Fatal(err)
	}
	many := int(ico[4]) + 3 // the pictures, the icon, the details and the manifest
	for arch, p := range processors {
		want, err := object(arch, version.Version, ico)
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join("..", "..", "..", fileOf(arch)))
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s is not of version %s: run go run ./tools/windows/details (%v)", fileOf(arch), version.Version, err)
		}
		f, err := pe.NewFile(bytes.NewReader(want))
		if err != nil {
			t.Fatalf("%s: what is written is no object file: %v", arch, err)
		}
		s := f.Section(".rsrc")
		if f.Machine != p.machine || s == nil || len(s.Relocs) != many || s.Relocs[0].Type != p.relocation {
			t.Errorf("%s: machine %#x, section %+v", arch, f.Machine, s)
		}
	}
}

func TestAnIconThatIsNoneIsRefused(t *testing.T) {
	cut := []byte{0, 0, 1, 0, 1, 0, 16, 16, 0, 0, 1, 0, 32, 0, 9, 0, 0, 0, 22, 0, 0, 0}
	for _, ico := range [][]byte{nil, []byte("GIF89a"), {0, 0, 1, 0, 1, 0}, cut} {
		if _, err := object("amd64", "26.12.8", ico); err == nil {
			t.Errorf("%v was taken", ico)
		}
	}
}

func TestAVersionWindowsCannotHoldIsRefused(t *testing.T) {
	if high, low, err := numbers("26.12.8"); err != nil || high != 26<<16|12 || low != 8<<16 {
		t.Errorf("%#x %#x %v", high, low, err)
	}
	for _, v := range []string{"", "26.12.8-rc1", "1.2.3.4.5", "26.70000.1"} {
		if _, err := object("amd64", v, []byte{0, 0, 1, 0, 0, 0}); err == nil {
			t.Errorf("%q was taken", v)
		}
	}
}
