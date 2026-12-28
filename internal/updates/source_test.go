// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestInstallersOnAPage(t *testing.T) {
	body := `<a href="/dl/Example-2.4-x64.exe">64-bit</a> <a href='dl/Example-2.4-x86.exe'>32-bit</a>
		<a href="https://cdn.example.net/Example%202.4.msi?from=site&amp;os=win#top">package</a>
		<a href="http://example.com/dl/Example-2.4-plain.exe">not protected</a>
		<a href="https://me:you@example.com/dl/Example-2.4.exe">with a name</a>
		<a href="/dl/Example-2.4.dmg">Mac</a> <a href="/dl/Example-2.4-x64.exe">again</a>
		<a href="javascript:alert('Example-2.4.exe')">script</a>`
	want := []string{"https://example.com/dl/Example-2.4-x64.exe", "https://example.com/download/dl/Example-2.4-x86.exe", "https://cdn.example.net/Example%202.4.msi?from=site&os=win"}
	if got := installersOn("https://example.com/download/", body); !slices.Equal(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func TestChooseAnInstaller(t *testing.T) {
	at := "https://example.com/dl/"
	files := []string{at + "Example-2.3-x64.exe", at + "Example-2.4-x86.exe", at + "Example-2.4-x64.exe", at + "Example-2.4-arm64.exe", at + "Example-2.4-x64.msi", at + "Example-portable-2.5-x64.exe", at + "Example-latest.exe"}
	for _, c := range []struct {
		arch    string
		msi     bool
		pattern string
		version string
	}{
		{"amd64", false, at + "Example-{version}-x64.exe", "2.4"},
		{"amd64", true, at + "Example-{version}-x64.msi", "2.4"},
		{"arm64", false, at + "Example-{version}-arm64.exe", "2.4"},
	} {
		if pattern, version := choose(files, c.arch, c.msi); pattern != c.pattern || version != c.version {
			t.Errorf("for %s, msi %v: %s %s, want %s %s", c.arch, c.msi, pattern, version, c.pattern, c.version)
		}
	}
	if pattern, _ := choose([]string{at + "Example-latest.exe", at + "Example-2.4-linux.exe"}, "amd64", false); pattern != "" {
		t.Errorf("it chose %s", pattern)
	}
}

// The next version is found by what the link looked like, wherever the
// version stands in it, and what only resembles it is passed over.
func TestTheNextVersionIsFound(t *testing.T) {
	pattern, version := patterned("https://example.com/v2.4/Example-2.4-x64.exe")
	if pattern != "https://example.com/v{version}/Example-{version}-x64.exe" || version != "2.4" {
		t.Fatalf("the pattern is %s and the version %s", pattern, version)
	}
	links := []string{"https://example.com/v2.9/Example-2.9-x64.exe", "https://example.com/v2.10.1/Example-2.10.1-x64.exe",
		"https://example.com/v3.0/Example-2.4-x64.exe", "https://example.com/v9.0/Other-9.0-x64.exe", "https://exampleXcom/v8.0/Example-8.0-x64.exe"}
	if got := matching(pattern, links); got != "2.10.1" {
		t.Errorf("the newest is %q, want 2.10.1", got)
	}
	if got := matching(pattern, nil); got != "" {
		t.Errorf("a page without links has version %q", got)
	}
}

func TestReadListed(t *testing.T) {
	l, err := readListed("version 25.01.00.0\r\nmsi\r\nsigner Example Software, Inc.\r\n")
	if err != nil || l != (entry{"25.01.00.0", true, "Example Software, Inc."}) {
		t.Errorf("got %+v, %v", l, err)
	}
	if _, err := readListed("version \r\n"); err == nil {
		t.Error("a program without a version is taken")
	}
}

// An installer is told to be quiet in its own words, found also where two
// pieces of the file meet, and one of no known kind is not run.
func TestQuietly(t *testing.T) {
	for _, c := range []struct {
		mark  string
		at    int
		first string
	}{{"JR.Inno.Setup", 1<<20 + 58, "/SP-"}, {"Nullsoft.NSIS.exehead", 300, "/S"}, {".wixburn", 3 << 20, "/quiet"}, {"something else", 10, ""}} {
		file := filepath.Join(t.TempDir(), "setup.exe")
		b := bytes.Repeat([]byte{7}, 4<<20)
		copy(b[c.at:], c.mark)
		if err := os.WriteFile(file, b, 0o600); err != nil {
			t.Fatal(err)
		}
		args, err := quietly(file)
		if (err != nil) != (c.first == "") || err == nil && args[0] != c.first {
			t.Errorf("%s: %v, %v", c.mark, args, err)
		}
	}
}

func TestAListedProgramIsADefinition(t *testing.T) {
	good := VendorProgram{Name: "Example (64-bit) ©", Listed: "Example (64-bit) ©", Installer: true, VersionURL: "https://example.com/", Links: true, File: "https://example.com/Example-{version}.exe", Signer: "Example, Inc."}
	if err := good.Check(); err != nil {
		t.Error(err)
	}
	for what, change := range map[string]func(*VendorProgram){
		"a path":             func(v *VendorProgram) { v.Path = `C:\Example\example.exe` },
		"no installer":       func(v *VendorProgram) { v.Installer = false },
		"no version in it":   func(v *VendorProgram) { v.File = "https://example.com/Example.exe" },
		"nothing to check":   func(v *VendorProgram) { v.Signer = "" },
		"an unprotected one": func(v *VendorProgram) { v.File = "http://example.com/Example-{version}.exe" },
	} {
		v := good
		if change(&v); v.Check() == nil {
			t.Errorf("a definition with %s is taken", what)
		}
	}
}
