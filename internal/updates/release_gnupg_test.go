// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
)

// The real GnuPG wherever there is one, on Windows the gpgv that Git brings
// along, on a file signed elsewhere with a key made for this.
func TestASignatureOfGnuPGMadeElsewhere(t *testing.T) {
	if gnupgTool() == "" {
		t.Skip("this machine has no GnuPG")
	}
	t.Log("checked by", gnupgTool())
	at := func(name string) string { return filepath.Join("testdata", "gnupg", name) }
	read := func(name string) string {
		b, err := os.ReadFile(at(name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	changed := filepath.Join(t.TempDir(), "a folder with blanks")
	if err := os.WriteFile(changed, []byte("another file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, key, file, want string }{
		{"the maker's", read("maker.asc"), at("file"), ""},
		{"another file", read("maker.asc"), changed, errNotSigned.Error()},
		{"another key", read("other.asc"), at("file"), "signed with another key"},
	} {
		err := signedByKey(t.Context(), hostos.Local{}, c.key, []byte(read("file.asc")), c.file)
		if (err == nil) != (c.want == "") || err != nil && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
}

func TestHowGnuPGReadsAPath(t *testing.T) {
	for _, c := range []struct{ tool, name, want string }{
		{`C:\Program Files\Git\usr\bin\gpgv.exe`, "C:/Temp/a b/key", "/c/Temp/a b/key"},
		{`C:\Program Files (x86)\GnuPG\bin\gpgv.exe`, "C:/Temp/key", "C:/Temp/key"},
		{"/usr/bin/gpgv", "/tmp/key", "/tmp/key"},
	} {
		if got := gnupgPath(c.tool, c.name); got != c.want {
			t.Errorf("%s, %s: %s, want %s", c.tool, c.name, got, c.want)
		}
	}
}
