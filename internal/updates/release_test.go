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
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// saysVersion is a program that prints a version.
func saysVersion(version string) string { return "#!/bin/sh\necho tool version v" + version + "\n" }

func tarOf(t *testing.T, name, body string) []byte {
	t.Helper()
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	w := tar.NewWriter(gz)
	for n, text := range map[string]string{"README.md": "read me", name: body} {
		if err := w.WriteHeader(&tar.Header{Name: n, Typeflag: tar.TypeReg, Mode: 0o755, Size: int64(len(text))}); err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(text))
	}
	w.Close()
	gz.Close()
	return b.Bytes()
}

func zipOf(t *testing.T, name, body string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, err := z.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	w.Write([]byte(body))
	z.Close()
	return b.Bytes()
}

// maker is a maker's release pages, and one of its programs installed.
type maker struct {
	files map[string][]byte // by path
	prog  VendorProgram
	p     releaseProvider
	ran   []string
}

func newMaker(t *testing.T) *maker {
	t.Helper()
	m := &maker{files: map[string][]byte{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/team/tool/releases/latest" {
			http.Redirect(w, r, "/team/tool/releases/tag/v1.2.4", http.StatusFound)
			return
		}
		if r.URL.Path == "/team/tool/releases/tag/v1.2.4" {
			return
		}
		body, ok := m.files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(body)
	}))
	was, pause := releaseSite, releasePause
	releaseSite.Web, releaseSite.API, releasePause = srv.URL, srv.URL+"/api", time.Millisecond
	at := filepath.Join(t.TempDir(), "tool")
	if err := os.WriteFile(at, []byte(saysVersion("1.2.3")), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		srv.Close()
		releaseSite, releasePause = was, pause
		VendorPrograms.Set(nil)
	})
	m.prog = VendorProgram{ID: "1", Name: "tool", Path: at, VersionArgs: []string{"version"}, Repo: "team/tool", File: "tool_{version}_{os}.tar.gz", Sum: "checksums.txt", Member: "tool"}
	m.p = releaseProvider{x: hostos.Local{}, script: func(ctx context.Context, shell, body string) (int, string) {
		m.ran = append(m.ran, body)
		return hostos.RunScript(ctx, shell, body)
	}}
	return m
}

func (m *maker) publish(tag, file string, body []byte) {
	m.files["/team/tool/releases/download/"+tag+"/"+file] = body
}

func (m *maker) sums(tag, file string, body []byte) {
	sum := sha256.Sum256(body)
	m.publish(tag, "checksums.txt", []byte(strings.Repeat("0", 64)+"  another.tar.gz\n"+hex.EncodeToString(sum[:])+"  "+file+"\n"))
}

// update scans, installs what the scan found, and says what came of it.
func (m *maker) update(t *testing.T) (found []model.Update, scan, apply error) {
	t.Helper()
	VendorPrograms.Set([]VendorProgram{m.prog})
	found, scan = m.p.Scan(context.Background())
	if len(found) > 0 {
		apply = m.p.Apply(context.Background(), found)
	}
	return found, scan, apply
}

func (m *maker) now(t *testing.T) string {
	t.Helper()
	v, err := m.p.installed(context.Background(), m.prog)
	if err != nil {
		t.Fatal(err)
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(m.prog.Path), "*"))
	hidden, _ := filepath.Glob(filepath.Join(filepath.Dir(m.prog.Path), ".*"))
	if len(left)+len(hidden) != 1 {
		t.Errorf("beside the program there is still %v %v", left, hidden)
	}
	return v
}

const toolFile = "tool_1.2.4_linux.tar.gz"

func TestAProgramFromItsMakersReleasePage(t *testing.T) {
	m := newMaker(t)
	m.prog.File = "tool_{version}_linux.tar.gz"
	m.prog.After, m.prog.Proof = "echo restarted", "test -x "+m.prog.Path
	body := tarOf(t, "tool", saysVersion("1.2.4"))
	m.publish("v1.2.4", toolFile, body)
	m.sums("v1.2.4", toolFile, body)
	found, scan, apply := m.update(t)
	if len(found) != 1 || found[0].Current != "1.2.3" || found[0].Target != "1.2.4" || scan != nil || apply != nil {
		t.Fatalf("found %+v, %v, %v", found, scan, apply)
	}
	if now := m.now(t); now != "1.2.4" {
		t.Errorf("it is at %s", now)
	}
	if at, _ := os.Stat(m.prog.Path); at.Mode().Perm() != 0o755 {
		t.Errorf("its mode is %v", at.Mode())
	}
	if found, scan := m.p.Scan(context.Background()); len(found) != 0 || scan != nil {
		t.Errorf("after the update: %+v, %v", found, scan)
	}
}

func TestHowAnInstallerIsRun(t *testing.T) {
	for _, c := range []struct {
		file string
		args []string
		want string
	}{
		{"setup.exe", []string{"/S"}, "setup.exe /S"},
		{"tool.msi", nil, "msiexec.exe /i tool.msi /quiet /norestart"},
		{"tool.MSI", []string{"/qn", "ALLUSERS=1"}, "msiexec.exe /i tool.MSI /qn ALLUSERS=1"},
	} {
		program, args := installerLine(c.file, c.args)
		if got := strings.Join(append([]string{program}, args...), " "); got != c.want {
			t.Errorf("%s: %s, want %s", c.file, got, c.want)
		}
	}
	if !restartAsked(&errExit{Status: 3010}, 0) || restartAsked(&errExit{Status: 1603}, 1) || restartAsked(nil, 1) || restartAsked(&errExit{Status: 1}, 0) || !restartAsked(&errExit{Status: 1}, 1) {
		t.Error("a restart that is asked for is not told from a failure")
	}
}

// A driver that is in use stays the old one until the machine restarts: it
// is installed all the same, and waits.
func TestAnInstallerThatWaitsForARestart(t *testing.T) {
	defer func() { releaseWaits = &waiting{of: map[string]bool{}} }()
	m := newMaker(t)
	setup := []byte("#!/bin/sh\nexit 1\n")
	m.publish("v1.2.4", "setup.sh", setup)
	m.sums("v1.2.4", "setup.sh", setup)
	m.prog.File, m.prog.Member, m.prog.Installer, m.prog.Proof = "setup.sh", "", true, "exit 3"
	if _, _, err := m.update(t); err == nil || firmwareWaits() {
		t.Fatalf("a status nobody named: %v", err)
	}
	m.prog.RestartCode = 1
	found, _, err := m.update(t)
	if err != nil || len(found) != 1 || found[0].Restart != "" || !firmwareWaits() {
		t.Fatalf("found %+v, %v", found, err)
	}
	after, err := m.p.Scan(context.Background())
	if err != nil || len(after) != 1 || after[0].Restart != "pending" {
		t.Fatalf("afterward %+v, %v", after, err)
	}
	if done, left := settledAfter(found, after); len(done) != 1 || len(left) != 0 || done[0].Detail != waitsForRestart {
		t.Errorf("done %+v, left %+v", done, left)
	}
	if len(m.ran) != 0 {
		t.Errorf("the proof was run before the restart: %v", m.ran)
	}
}

// Some makers publish no sum, and GitHub keeps one of each file.
func TestTheSumGitHubKeeps(t *testing.T) {
	good := tarOf(t, "tool", saysVersion("1.2.4"))
	sum := sha256.Sum256(good)
	for _, c := range []struct{ name, assets, want string }{
		{"the right one", `{"name":"other","digest":"sha256:00"},{"name":"` + toolFile + `","digest":"sha256:` + hex.EncodeToString(sum[:]) + `"}`, ""},
		{"another", `{"name":"` + toolFile + `","digest":"sha256:` + strings.Repeat("0", 64) + `"}`, "does not have the sum GitHub keeps"},
		{"none, as of older files", `{"name":"` + toolFile + `","digest":null}`, "GitHub keeps no sum"},
	} {
		m := newMaker(t)
		m.prog.File, m.prog.Sum = "tool_{version}_linux.tar.gz", sumOfGitHub
		m.publish("v1.2.4", toolFile, good)
		m.files["/api/repos/team/tool/releases/tags/v1.2.4"] = []byte(`{"assets":[` + c.assets + `]}`)
		if _, _, apply := m.update(t); (apply == nil) != (c.want == "") || apply != nil && !strings.Contains(apply.Error(), c.want) {
			t.Errorf("%s: %v", c.name, apply)
		}
	}
}

func TestAProgramIsNotReplacedByWhatIsNotRight(t *testing.T) {
	good := tarOf(t, "tool", saysVersion("1.2.4"))
	for _, c := range []struct {
		name, want string
		change     func(m *maker)
	}{
		{"another sum", "does not have the sum", func(m *maker) { m.sums("v1.2.4", toolFile, []byte("something else")) }},
		{"no sums there", "could not be had", func(m *maker) { m.prog.Sum = "gone.txt" }},
		{"sums of other files", "none for", func(m *maker) {
			m.publish("v1.2.4", "checksums.txt", []byte(strings.Repeat("0", 64)+"  a\n"+strings.Repeat("1", 64)+"  b\n"))
		}},
		{"nothing to check it by", "nothing says how to check", func(m *maker) { m.prog.Sum = "" }},
		{"a signer, on Linux", "on Windows only", func(m *maker) { m.prog.Signer = "Example" }},
		{"not in the archive", "has no file", func(m *maker) { m.prog.Member = "bin/tool" }},
		{"no such file", "404", func(m *maker) { m.prog.File = "tool.tar.gz" }},
		{"it still says the old version", "still says", func(m *maker) {
			bad := tarOf(t, "tool", saysVersion("1.2.3"))
			m.publish("v1.2.4", toolFile, bad)
			m.sums("v1.2.4", toolFile, bad)
		}},
		{"it does not run", "put back", func(m *maker) {
			bad := tarOf(t, "tool", "#!/bin/sh\nexit 3\n")
			m.publish("v1.2.4", toolFile, bad)
			m.sums("v1.2.4", toolFile, bad)
		}},
		{"its service does not start", "ended with exit status 7", func(m *maker) { m.prog.After = "exit 7" }},
	} {
		m := newMaker(t)
		m.prog.File = "tool_{version}_linux.tar.gz"
		m.publish("v1.2.4", toolFile, good)
		m.sums("v1.2.4", toolFile, good)
		c.change(m)
		found, scan, apply := m.update(t)
		if len(found) != 1 || scan != nil {
			t.Fatalf("%s: found %+v, %v", c.name, found, scan)
		}
		if apply == nil || !strings.Contains(apply.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.name, apply, c.want)
		}
		if now := m.now(t); now != "1.2.3" {
			t.Errorf("%s: it is at %s", c.name, now)
		}
	}
}

// A proof that does not succeed puts the old program back and runs what
// has to run after a change again, for the old one.
func TestAProofThatFailsPutsTheProgramBack(t *testing.T) {
	m := newMaker(t)
	m.prog.File, m.prog.After, m.prog.Proof = "tool_{version}_linux.tar.gz", "true restart", "exit 1"
	body := tarOf(t, "tool", saysVersion("1.2.4"))
	m.publish("v1.2.4", toolFile, body)
	m.sums("v1.2.4", toolFile, body)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	VendorPrograms.Set([]VendorProgram{m.prog})
	err := m.p.Apply(ctx, []model.Update{{Provider: ReleaseKind, Name: "tool"}})
	if err == nil || !strings.Contains(err.Error(), "the proof that it works") {
		t.Errorf("%v", err)
	}
	if first, last := m.ran[0], m.ran[len(m.ran)-1]; first != "true restart" || last != "true restart" {
		t.Errorf("what ran: %v", m.ran)
	}
	if now := m.now(t); now != "1.2.3" {
		t.Errorf("it is at %s", now)
	}
}

func TestWhereTheNewestVersionIsRead(t *testing.T) {
	m := newMaker(t)
	m.files["/api/repos/team/tool/releases"] = []byte(`[{"tag_name":"v2.0.0"},{"tag_name":"v1.3.1-rc1","prerelease":true},{"tag_name":"v1.3.0+k3s2"},{"tag_name":"v1.3.0+k3s10"},{"tag_name":"v1.2.9"},{"tag_name":"v1.3.5","draft":true},{"tag_name":"v1.30.0"}]`)
	m.files["/stable.txt"] = []byte("The stable version is 3.4.5, after 3.4.4.\n")
	for _, c := range []struct {
		change  func(v *VendorProgram)
		version string
		tag     string
	}{
		{func(v *VendorProgram) {}, "1.2.4", "v1.2.4"},
		{func(v *VendorProgram) { v.Line = "1.3" }, "1.3.0+k3s10", "v1.3.0+k3s10"},
		{func(v *VendorProgram) { v.Line = "1" }, "1.30.0", "v1.30.0"},
		{func(v *VendorProgram) { v.Line = "9" }, "", ""},
		{func(v *VendorProgram) { v.Repo, v.VersionURL = "", releaseSite.Web+"/stable.txt" }, "3.4.5", "3.4.5"},
		{func(v *VendorProgram) { v.Repo, v.VersionURL = "", releaseSite.Web+"/gone.txt" }, "", ""},
	} {
		v := m.prog
		c.change(&v)
		got, err := m.p.newest(context.Background(), v)
		if got.version != c.version || got.tag != c.tag || (err != nil) != (c.version == "") {
			t.Errorf("%+v: %+v, %v, want %s", v, got, err, c.version)
		}
	}
}

func TestAnInstallerIsRunAndAZipIsOpened(t *testing.T) {
	m := newMaker(t)
	installer := fmt.Sprintf("#!/bin/sh\n[ \"$1\" = --quiet ] && printf '#!/bin/sh\\necho 1.2.4\\n' > %s\n", m.prog.Path)
	m.publish("v1.2.4", "setup.sh", []byte(installer))
	m.sums("v1.2.4", "setup.sh", []byte(installer))
	m.prog.File, m.prog.Member, m.prog.Installer, m.prog.InstallArgs = "setup.sh", "", true, []string{"--quiet"}
	if _, scan, apply := m.update(t); scan != nil || apply != nil {
		t.Fatalf("%v, %v", scan, apply)
	}
	if now := m.now(t); now != "1.2.4" {
		t.Errorf("after the installer it is at %s", now)
	}

	m = newMaker(t)
	z := zipOf(t, "bin/tool", saysVersion("1.2.4"))
	sum := sha512.Sum512(z)
	m.publish("v1.2.4", "tool.zip", z)
	m.publish("v1.2.4", "tool.zip.sha512", []byte(strings.ToUpper(hex.EncodeToString(sum[:]))+"\n"))
	m.prog.File, m.prog.Member, m.prog.Sum = "tool.zip", "bin/tool", "tool.zip.sha512"
	if _, scan, apply := m.update(t); scan != nil || apply != nil {
		t.Fatalf("%v, %v", scan, apply)
	}
	if now := m.now(t); now != "1.2.4" {
		t.Errorf("after the archive it is at %s", now)
	}
}

func TestWhatASignatureSays(t *testing.T) {
	for out, want := range map[string]string{
		"Valid\r\nExample, Inc.\r\n":        "",
		"Valid\nAnother Company\n":          "and not by",
		"NotSigned\n":                       "NotSigned",
		"HashMismatch\r\nExample, Inc.\r\n": "HashMismatch",
		"":                                  "signature good",
	} {
		err := signerSays(out, "example, inc.")
		if (err == nil) != (want == "") || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", out, err)
		}
	}
}

func TestAProgramThatIsNotThereIsNoError(t *testing.T) {
	m := newMaker(t)
	m.prog.Path += ".gone"
	VendorPrograms.Set([]VendorProgram{m.prog})
	if m.p.Present(context.Background()) {
		t.Error("the kind is present")
	}
	if found, err := m.p.Scan(context.Background()); len(found) != 0 || err != nil {
		t.Errorf("%v, %v", found, err)
	}
}
