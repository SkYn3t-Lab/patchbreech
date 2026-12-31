// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// testAppImage is the smallest 64-bit ELF file with an ".upd_info" section
// and the magic of a type 2 AppImage.
func testAppImage(info, body string) []byte {
	le := binary.LittleEndian
	names := []byte("\x00.upd_info\x00.shstrtab\x00")
	data := append([]byte(info+"\x00"+body), names...)
	head := make([]byte, 64)
	copy(head, "\x7fELF\x02\x01\x01\x00AI\x02")
	le.PutUint16(head[16:], 2)
	le.PutUint16(head[18:], 62)
	le.PutUint32(head[20:], 1)
	le.PutUint64(head[40:], uint64(64+len(data)))
	le.PutUint16(head[52:], 64)
	le.PutUint16(head[58:], 64)
	le.PutUint16(head[60:], 3)
	le.PutUint16(head[62:], 2)
	section := func(name uint32, kind uint32, at, size int) []byte {
		s := make([]byte, 64)
		le.PutUint32(s, name)
		le.PutUint32(s[4:], kind)
		le.PutUint64(s[24:], uint64(at))
		le.PutUint64(s[32:], uint64(size))
		return s
	}
	out := append(head, data...)
	out = append(out, make([]byte, 64)...)
	out = append(out, section(1, 1, 64, len(info)+1)...)
	return append(out, section(11, 3, 64+len(data)-len(names), len(names))...)
}

func TestAppImageUpdateInformation(t *testing.T) {
	info, typeTwo := updateInformation(bytes.NewReader(testAppImage("zsync|https://example.com/a.zsync", "x")))
	if !typeTwo || info != "zsync|https://example.com/a.zsync" {
		t.Errorf("read %q, %v", info, typeTwo)
	}
	for _, not := range []string{"", "#!/bin/sh\necho hello\n", "\x7fELF\x02\x01\x01\x00AI\x02 cut off"} {
		if info, _ := updateInformation(strings.NewReader(not)); info != "" {
			t.Errorf("%q has no update information, read %q", not, info)
		}
	}
}

func TestReadZsync(t *testing.T) {
	from, _ := url.Parse("https://example.com/dl/app.zsync")
	sum := strings.Repeat("a", 40)
	z, err := readZsync(strings.NewReader("zsync: 0.6.2\nFilename: App-2.AppImage\nBlocksize: 4096\nLength: 12\nURL: App-2.AppImage\nSHA-1: "+sum+"\n\n\x00\x01"), from)
	if err != nil || z.name != "App-2.AppImage" || z.length != 12 || z.sum != sum || z.address != "https://example.com/dl/App-2.AppImage" {
		t.Errorf("read %+v, %v", z, err)
	}
	for _, bad := range []string{"", "<html></html>\n\n", "zsync: 0.6.2\nLength: 12\n\n", "zsync: 0.6.2\nURL: a\nLength: 1\nSHA-1: " + sum} {
		if _, err := readZsync(strings.NewReader(bad), from); err == nil {
			t.Errorf("%q was taken for a .zsync file", bad)
		}
	}
}

func TestAppImageUpdateAndRollback(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("AppImages run on Linux")
	}
	var newest []byte
	wrongSum := false
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/someone/app/releases/latest":
			fmt.Fprintf(w, `{"assets":[{"name":"App-x86_64.AppImage.zsync","browser_download_url":"http://%s/app.zsync"}]}`, r.Host)
		case "/app.zsync":
			// As GitHub does: the release's file redirects to a store, and
			// the AppImage the .zsync names is beside the first address only.
			http.Redirect(w, r, "/store/7d1e?signature=x", http.StatusFound)
		case "/store/7d1e":
			sum := sha1.Sum(newest)
			if wrongSum {
				sum[0]++
			}
			fmt.Fprintf(w, "zsync: 0.6.2\nFilename: App-2.AppImage\nLength: %d\nURL: App-2.AppImage\nSHA-1: %s\n\n", len(newest), hex.EncodeToString(sum[:]))
		case "/App-2.AppImage":
			w.Write(newest)
		default:
			http.NotFound(w, r)
		}
	}))
	defer site.Close()
	was := releaseSite
	releaseSite.API = site.URL
	defer func() { releaseSite = was }()

	home := t.TempDir()
	dir := filepath.Join(home, "Applications")
	os.MkdirAll(dir, 0o755)
	name := filepath.Join(dir, "My App (1).AppImage")
	info := "gh-releases-zsync|someone|app|latest|App-*x86_64.AppImage.zsync"
	old := testAppImage(info, "one")
	newest = testAppImage(info, "two, and longer")
	os.WriteFile(name, old, 0o755)

	p := &appImageProvider{x: hostos.Local{}, root: t.TempDir(), homes: func() []string { return []string{home} }, local: true,
		asOwner: func(ctx context.Context, _ string, env []string, program string, args ...string) (string, error) {
			return hostos.Local{}.Run(ctx, program, args...)
		}}
	found, err := p.Scan(context.Background())
	if err != nil || len(found) != 1 || found[0].Name != name || found[0].Target != "App-2.AppImage" {
		t.Fatalf("found %+v, %v", found, err)
	}

	wrongSum = true
	if err := p.Apply(context.Background(), found); err == nil {
		t.Error("a download with another sum was installed")
	}
	if b, _ := os.ReadFile(name); !bytes.Equal(b, old) {
		t.Error("the file was changed by a download that was refused")
	}
	wrongSum = false

	if err := p.Apply(context.Background(), found); err != nil {
		t.Fatal(err)
	}
	now, _ := os.ReadFile(name)
	kept, _ := os.ReadFile(name + ".previous")
	if !bytes.Equal(now, newest) || !bytes.Equal(kept, old) {
		t.Fatal("the new file is not in place with the old one kept")
	}
	if again, _ := p.Scan(context.Background()); len(again) != 0 {
		t.Errorf("still pending: %+v", again)
	}
	if _, err := p.Downgrade(context.Background(), Removal{Kind: appImageKind, Name: name}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(name); !bytes.Equal(b, old) {
		t.Error("the rollback did not bring the old file back")
	}
	if err := p.Apply(context.Background(), []model.Update{{Name: "/etc/passwd"}}); err == nil {
		t.Error("a file that is no AppImage of this machine was updated")
	}
}
