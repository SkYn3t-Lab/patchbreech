package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRedact(t *testing.T) {
	for in, want := range map[string]string{
		"Authorization: Bearer abc123.def456":           "Authorization: [hidden] [hidden]",
		"patchbreech agent --enrol 0123abcd --once":     "patchbreech agent --enrol [hidden] --once",
		"curl -d password=hunter2&name=alex":            "curl -d password=[hidden]&name=alex",
		`{"token": "s3cr3t", "host": "a"}`:              `{"token": "[hidden]", "host": "a"}`,
		"fetch https://user:pa55@repo.example/x":        "fetch https://user:[hidden]@repo.example/x",
		"apt-get install -y curl openssl":               "apt-get install -y curl openssl",
		"Reported 3 pending update(s) from [apt snap]":  "Reported 3 pending update(s) from [apt snap]",
		"dnf upgrade --setopt=api_key=ZZZ kernel":       "dnf upgrade --setopt=api_key=[hidden] kernel",
		"the administrator token is in /data/admin-tok": "the administrator token is in /data/admin-tok",
	} {
		if got := redact(in); got != want {
			t.Errorf("redact(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLogLevelsFileAndRotation(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "pb.log")
	if err := logSetup("loud", ""); err == nil {
		t.Error("an unknown level was accepted")
	}
	if err := logSetup("warn", file); err != nil {
		t.Fatal(err)
	}
	oldMax := logFileMax
	logFileMax = 600
	defer func() {
		logMu.Lock()
		logOut.Close()
		logOut, logPath, logSize, logMin, logFileMax = nil, "", 0, 1, oldMax
		logMu.Unlock()
	}()

	logf("debug", "kept in memory only", "command", "apt-get update")
	logf("warn", "written out", "why", "two words")
	b, _ := os.ReadFile(file)
	if strings.Contains(string(b), "kept in memory only") || !strings.Contains(string(b), `msg="written out" why="two words"`) {
		t.Errorf("file holds %q", b)
	}
	if st, _ := os.Stat(file); st.Mode().Perm() != 0o600 {
		t.Errorf("log file mode is %v", st.Mode().Perm())
	}
	// Memory keeps every level, and can be read back by level.
	if all := strings.Join(logTail(0, "debug"), "\n"); !strings.Contains(all, "kept in memory only") {
		t.Error("the debug line was not kept in memory")
	}
	if warn := strings.Join(logTail(0, "warn"), "\n"); strings.Contains(warn, "kept in memory only") || !strings.Contains(warn, "written out") {
		t.Error("reading back by level is wrong")
	}
	if got := logTail(1, "debug"); len(got) != 1 || !strings.Contains(got[0], "written out") {
		t.Errorf("the newest line is %v", got)
	}

	for i := 0; i < 40; i++ {
		logf("error", "filling the file up so that it has to be replaced")
	}
	for i := 1; i <= logFileKeep; i++ {
		if _, err := os.Stat(file + "." + string(rune('0'+i))); err != nil {
			t.Errorf("no rotated file %d", i)
		}
	}
	if _, err := os.Stat(file + "." + string(rune('0'+logFileKeep+1))); err == nil {
		t.Error("more old files were kept than the limit")
	}
	if st, _ := os.Stat(file); st.Size() > 600 {
		t.Errorf("the current file is %d bytes", st.Size())
	}
}

func TestLogsPageIsForAdmins(t *testing.T) {
	for _, path := range []string{"/logs", "/logs.txt"} {
		if got := needs(httptest.NewRequest("GET", path, nil)); got != "admin" {
			t.Errorf("%s needs %q", path, got)
		}
	}
}
