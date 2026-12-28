// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestFolderNames(t *testing.T) {
	for name, want := range map[string][]string{
		"Notepad++ (64-bit x64)":      {"notepad++ (64-bit x64)", "notepad++"},
		"7-Zip 24.08 (x64)":           {"7-zip 24.08 (x64)", "7-zip"},
		"WinSCP 6.5.3":                {"winscp 6.5.3", "winscp"},
		"PuTTY release 0.83 (64-bit)": {"putty release 0.83 (64-bit)", "putty"},
		"OBS Studio":                  {"obs studio"},
		"Microsoft":                   nil,
		"../etc":                      nil,
		"..":                          nil,
		"C:\\Windows":                 nil,
		"R 4.5.1":                     {"r 4.5.1"},
	} {
		if got := folderNames(name); !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

// Only a folder of exactly the program's name is found, alone or in its
// maker's, and deleting one leaves everything else, also what a link in it or
// in its place leads to.
func TestLeftovers(t *testing.T) {
	base := t.TempDir()
	home, other := filepath.Join(base, "ann"), filepath.Join(base, "bob")
	write := func(parts ...string) string {
		t.Helper()
		file := filepath.Join(parts...)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("12345"), 0o644); err != nil {
			t.Fatal(err)
		}
		return file
	}
	write(home, ".config", "Old Tool", "settings.ini")
	write(home, ".config", "Old Tool", "deep", "more.ini")
	write(home, ".cache", "Example", "old tool", "cache.db")
	kept := []string{
		write(home, ".config", "Old Tool Pro", "settings.ini"),
		write(home, ".config", "Example", "New Tool", "settings.ini"),
		write(home, ".config", "Stranger", "Old Tool", "settings.ini"),
		write(home, "Documents", "Old Tool", "letter.txt"),
		write(home, ".cache", "old tool.txt"),
		write(other, "precious", "letter.txt"),
	}
	if err := os.MkdirAll(filepath.Join(home, ".local", "share"), 0o755); err != nil {
		t.Fatal(err)
	}
	links := os.Symlink(filepath.Join(other, "precious"), filepath.Join(home, ".local", "share", "Old Tool")) == nil &&
		os.Symlink(filepath.Join(other, "precious"), filepath.Join(home, ".config", "Old Tool", "link")) == nil

	places := leftoverPlaces("linux", os.Getenv, []string{home, filepath.Join(base, "nobody")})
	found := findLeftovers(places, folderNames("Old Tool 3.1 (x64)"), folderNames("Example"))
	if len(found) != 2 || found[0].Files != 2 || found[0].Size != 10 || found[0].Path() != filepath.Join(home, ".config", "Old Tool") {
		t.Fatalf("found %+v", found)
	}
	for _, l := range found {
		if err := l.Delete(); err != nil {
			t.Error(err)
		}
		if _, err := os.Lstat(l.Path()); !os.IsNotExist(err) {
			t.Errorf("%s is still there", l.Path())
		}
	}
	for _, file := range kept {
		if _, err := os.Stat(file); err != nil {
			t.Errorf("%s is gone (with links: %v)", file, links)
		}
	}
	for _, within := range []string{"", ".", "..", "../bob", "/etc", ".config/../../bob"} {
		if err := (Leftover{Place: home, Within: within}).Delete(); err == nil {
			t.Errorf("%q was deleted", within)
		}
	}
	// A place that became a link after it was found leads nowhere either.
	if links {
		os.Symlink(other, filepath.Join(home, ".config", "Moved"))
		if err := (Leftover{Place: home, Within: filepath.Join(".config", "Moved", "precious")}).Delete(); err == nil {
			t.Error("something outside the place was deleted")
		}
		if _, err := os.Stat(filepath.Join(other, "precious", "letter.txt")); err != nil {
			t.Error("and it is gone")
		}
	}
}
