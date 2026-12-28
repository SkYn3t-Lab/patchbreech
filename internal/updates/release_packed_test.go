// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build !windows

package updates

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func gzOf(t *testing.T, body string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	w.Write([]byte(body))
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestAProgramPackedByItself(t *testing.T) {
	m := newMaker(t)
	m.prog.File, m.prog.Member = "tool-{version}.gz", ""
	body := gzOf(t, saysVersion("1.2.4"))
	m.publish("v1.2.4", "tool-1.2.4.gz", body)
	m.sums("v1.2.4", "tool-1.2.4.gz", body)
	if _, _, apply := m.update(t); apply != nil || m.now(t) != "1.2.4" {
		t.Errorf("%v, and it is at %s", apply, m.now(t))
	}
	for name, want := range map[string]bool{"a/tool.gz": true, "tool.bz2": true, "tool.tar.gz": false, "tool.TAR.BZ2": false, "tool": false, "tool.zip": false} {
		if packed(name) != want {
			t.Errorf("packed(%q) is %v", name, !want)
		}
	}
}

// One repository can release several programs, each with tags of its own.
func TestTheTagsOfOneProgramAmongSeveral(t *testing.T) {
	m := newMaker(t)
	m.files["/api/repos/team/tool/releases"] = []byte(`[{"tag_name":"desktop-v9.9.9"},{"tag_name":"cli-v1.2.3"},{"tag_name":"cli-v1.2.5"},
		{"tag_name":"cli-v1.3.0","prerelease":true},{"tag_name":"cli-v1.2.4"}]`)
	m.prog.Tags = "cli-v"
	if new, err := m.p.newest(context.Background(), m.prog); err != nil || new.version != "1.2.5" || new.tag != "cli-v1.2.5" {
		t.Errorf("newest: %+v, %v", new, err)
	}
	m.prog.Tags = "server-v"
	if _, err := m.p.newest(context.Background(), m.prog); err == nil || !strings.Contains(err.Error(), "a tag like server-v") {
		t.Errorf("none of them: %v", err)
	}
}

type inArchive struct {
	name, body, link string
	mode             fs.FileMode
}

func zipTree(t *testing.T, all []inArchive) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, f := range all {
		h := &zip.FileHeader{Name: f.name}
		h.SetMode(f.mode)
		w, err := z.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(f.body + f.link))
	}
	z.Close()
	return b.Bytes()
}

func tarGzOf(t *testing.T, all []inArchive) []byte {
	t.Helper()
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	w := tar.NewWriter(z)
	for _, f := range all {
		h := &tar.Header{Name: f.name, Mode: int64(f.mode.Perm()), Size: int64(len(f.body)), Typeflag: tar.TypeReg, Linkname: f.link}
		switch {
		case f.mode.IsDir():
			h.Typeflag = tar.TypeDir
		case f.mode&fs.ModeSymlink != 0:
			h.Typeflag = tar.TypeSymlink
		}
		if err := w.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(f.body))
	}
	w.Close()
	z.Close()
	return b.Bytes()
}

// The installer is run where it lies, with the files its maker put beside
// it.
func TestAnInstallerInsideAnArchive(t *testing.T) {
	for _, name := range []string{"tool.zip", "tool.tar.gz"} {
		m := newMaker(t)
		inside := []inArchive{
			{name: "dist/", mode: fs.ModeDir | 0o755},
			{name: "dist/install", mode: 0o755, body: "#!/bin/sh\ncat \"$(dirname \"$0\")/also\" >\"$1\"\n"},
			{name: "dist/data/new", mode: 0o644, body: saysVersion("1.2.4")},
			{name: "dist/also", mode: fs.ModeSymlink | 0o777, link: "data/new"},
		}
		body := zipTree(t, inside)
		if name != "tool.zip" {
			body = tarGzOf(t, inside)
		}
		m.prog.File, m.prog.Member, m.prog.Installer, m.prog.InstallArgs = name, "dist/install", true, []string{m.prog.Path}
		m.publish("v1.2.4", name, body)
		m.sums("v1.2.4", name, body)
		if _, _, apply := m.update(t); apply != nil || m.now(t) != "1.2.4" {
			t.Errorf("%s: %v, and it is at %s", name, apply, m.now(t))
		}
	}
}

func TestAnArchiveStaysInItsFolder(t *testing.T) {
	for _, c := range []struct {
		name string
		all  []inArchive
	}{
		{"a name that climbs", []inArchive{{name: "../outside", mode: 0o644, body: "x"}}},
		{"a whole path", []inArchive{{name: "/outside", mode: 0o644, body: "x"}}},
		{"a link to climb over", []inArchive{{name: "up", mode: fs.ModeSymlink | 0o777, link: ".."}, {name: "up/outside", mode: 0o644, body: "x"}}},
		{"the same file twice", []inArchive{{name: "a", mode: 0o644, body: "x"}, {name: "a", mode: 0o644, body: "y"}}},
	} {
		for kind, body := range map[string][]byte{"a.zip": zipTree(t, c.all), "a.tar.gz": tarGzOf(t, c.all)} {
			dir := t.TempDir()
			at := filepath.Join(dir, kind)
			os.WriteFile(at, body, 0o600)
			if err := unpackAll(at, filepath.Join(dir, "unpacked")); err == nil {
				t.Errorf("%s in %s was unpacked", c.name, kind)
			}
			if _, err := os.Lstat(filepath.Join(dir, "outside")); err == nil {
				t.Errorf("%s in %s wrote outside its folder", c.name, kind)
			}
		}
	}
}
