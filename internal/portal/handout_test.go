// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// A portal with a folder of programs hands each out to somebody who is not
// signed in, with its sum, and nothing else that is in the folder or
// beside it. A portal without one says so.
func TestThePortalHandsOutItsProgram(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	ask := func(path, host string) (int, string) {
		req, _ := http.NewRequest("GET", s.srv.URL+path, nil)
		if host != "" {
			req.Host = host
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}
	for _, path := range []string{"/download/patchbreech-linux-amd64", "/download/sha256sums", "/install.sh", "/install.ps1"} {
		if status, body := ask(path, ""); status != 404 || !strings.Contains(body, "started without --programs") {
			t.Errorf("%s from a portal with no programs: %d %s", path, status, text.Clip(body, 80))
		}
	}

	dir := t.TempDir()
	if _, err := loadHandout(dir); err == nil || !strings.Contains(err.Error(), "holds no program") {
		t.Errorf("an empty folder: %v", err)
	}
	files := map[string]string{
		"patchbreech-linux-amd64":       "the program for linux",
		"patchbreech-windows-amd64.exe": "the program for windows",
		"notes.txt":                     "not a program",
		"programs.signed":               "what the makers signed",
		"patchbreech-linux-amd64.old":   "not a program either",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(dir), "beside"), []byte("beside the folder"), 0o644); err != nil {
		t.Fatal(err)
	}
	h, err := loadHandout(dir)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(h.names, " ") != "patchbreech-linux-amd64 patchbreech-windows-amd64.exe" {
		t.Fatalf("the programs found: %v", h.names)
	}
	s.p.programs = h

	sumOf := func(text string) string {
		sum := sha256.Sum256([]byte(text))
		return hex.EncodeToString(sum[:])
	}
	if status, body := ask("/download/patchbreech-linux-amd64", ""); status != 200 || body != files["patchbreech-linux-amd64"] {
		t.Errorf("the program for linux: %d %q", status, text.Clip(body, 60))
	}
	want := sumOf(files["patchbreech-linux-amd64"]) + "  patchbreech-linux-amd64\n" + sumOf(files["patchbreech-windows-amd64.exe"]) + "  patchbreech-windows-amd64.exe\n"
	if status, body := ask("/download/programs.signed", ""); status != 200 || body != "what the makers signed" {
		t.Errorf("the signed list: %d %s", status, body)
	}
	if status, body := ask("/download/sha256sums", ""); status != 200 || body != want {
		t.Errorf("the sums: %d %q", status, body)
	}
	for _, name := range []string{"notes.txt", "patchbreech-linux-amd64.old", "patchbreech-freebsd-amd64", "..%2Fbeside", "%2e%2e%2fbeside"} {
		if status, body := ask("/download/"+name, ""); status != 404 || strings.Contains(body, "not a program") || strings.Contains(body, "beside the folder") {
			t.Errorf("/download/%s: %d %s", name, status, text.Clip(body, 80))
		}
	}

	// The scripts name the portal as it was asked for, and a name that is
	// not plainly a name is never written into one.
	status, script := ask("/install.sh", "")
	at := strings.TrimPrefix(s.srv.URL, "http://")
	if status != 200 || !strings.Contains(script, "PORTAL=http://"+at+"\n") || !strings.Contains(script, `install agent --portal "$PORTAL"`) {
		t.Errorf("the script for Linux: %d %s", status, text.Clip(script, 200))
	}
	if status, ps := ask("/install.ps1", ""); status != 200 || !strings.Contains(ps, "$portal = 'http://"+at+"'\n") || !strings.Contains(ps, "install agent --portal $portal @args") {
		t.Errorf("the script for Windows: %d %s", status, text.Clip(ps, 200))
	}
	s.p.secure = true
	if _, script := ask("/install.sh", "portal.example"); !strings.Contains(script, "PORTAL=https://portal.example\n") {
		t.Errorf("behind HTTPS the script names %s", text.Clip(script, 200))
	}
	s.p.secure = false
	for _, host := range []string{"portal.example'$(id)", "a b", "portal.example/x", "`id`"} {
		for _, path := range []string{"/install.sh", "/install.ps1"} {
			if status, body := ask(path, host); status == 200 {
				t.Errorf("%s asked for by the name %q was written: %s", path, host, text.Clip(body, 120))
			}
		}
	}
	for _, host := range []string{"portal.example", "portal.example:8480", "192.0.2.7:8480", "[2001:db8::7]:8480"} {
		if !hostName.MatchString(host) {
			t.Errorf("%s is a name a portal is asked by", host)
		}
	}

	// The shell finds nothing wrong with the script as written.
	if sh, err := exec.LookPath("sh"); err == nil {
		file := filepath.Join(t.TempDir(), "install.sh")
		os.WriteFile(file, []byte(script), 0o644)
		if out, err := exec.Command(sh, "-n", file).CombinedOutput(); err != nil {
			t.Errorf("sh -n: %v %s", err, out)
		}
	}

	// The Add a device page gives the one line only when there is a
	// program to fetch.
	admin := s.account("the-admin", "admin")
	if _, page := admin.post("/add", url.Values{}); !strings.Contains(page, "/install.sh | sudo sh -s -- --enroll-file /path/to/token") || !strings.Contains(page, "/install.ps1 -OutFile install.ps1\npowershell -ExecutionPolicy Bypass -File .\\install.ps1 --enroll-file") {
		t.Error("the Add a device page of a portal that hands out its program does not give the one line")
	}
	s.p.programs = nil
	if _, page := admin.post("/add", url.Values{}); strings.Contains(page, "install.sh") {
		t.Error("the Add a device page of a portal with no programs gives a line that would fetch nothing")
	}
}

// The script asks for the right program on every system, and fetches it with
// what that system comes with. Nothing is downloaded here: the tools are
// stand-ins that write down what they were asked for and fail.
func TestInstallScriptFindsTheProgram(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no shell here")
	}
	script := filepath.Join(t.TempDir(), "install.sh")
	os.WriteFile(script, []byte(installScript("https://portal.example")), 0o644)
	for _, one := range []struct{ system, other, machine, tool, ca, want, asked string }{
		{"Linux", "GNU/Linux", "x86_64", "curl", "", "patchbreech-linux-amd64", "-fsS -o "},
		{"OpenBSD", "", "amd64", "ftp", "", "patchbreech-openbsd-amd64", "-V -o "},
		{"OpenBSD", "", "amd64", "ftp", "/etc/own ca.pem", "patchbreech-openbsd-amd64", "-V -S cafile=/etc/own ca.pem -o "},
		{"NetBSD", "", "amd64", "ftp", "", "patchbreech-netbsd-amd64", "-V -o "},
		{"NetBSD", "", "amd64", "ftp", "/etc/ca.pem", "install curl", ""},
		{"DragonFly", "", "x86_64", "fetch", "", "patchbreech-dragonfly-amd64", "-q -o "},
		{"SunOS", "illumos", "i86pc", "curl", "", "patchbreech-illumos-amd64", "-fsS -o "},
		{"SunOS", "", "i86pc", "wget", "", "patchbreech-solaris-amd64", "-q -O "},
		{"Haiku", "", "x86_64", "curl", "", "no install script for haiku", ""},
	} {
		bin := t.TempDir()
		tool := func(name, body string) { os.WriteFile(filepath.Join(bin, name), []byte("#!"+sh+"\n"+body), 0o755) }
		tool("id", "echo 0\n")
		tool("isainfo", "echo amd64\n")
		tool("uname", "case $1 in -s) echo '"+one.system+"' ;; -m) echo '"+one.machine+"' ;; -o) echo '"+one.other+"' ;; esac\n")
		tool(one.tool, "echo \"$@\" >'"+bin+"/asked'\nexit 1\n")
		for _, name := range []string{"tr", "mktemp", "rm", "cat"} {
			if at, err := exec.LookPath(name); err == nil {
				os.Symlink(at, filepath.Join(bin, name))
			}
		}
		cmd := exec.Command(sh, script)
		cmd.Env = []string{"PATH=" + bin, "TMPDIR=" + t.TempDir(), "PATCHBREECH_CA=" + one.ca}
		said, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(said), one.want) {
			t.Errorf("%s with %s: %v, said %s", one.system, one.tool, err, said)
		}
		asked, _ := os.ReadFile(filepath.Join(bin, "asked"))
		if !strings.HasPrefix(string(asked), one.asked) || (len(asked) == 0) != (one.asked == "") {
			t.Errorf("%s: %s was asked for %q, want it to begin %q", one.system, one.tool, asked, one.asked)
		}
	}
}
