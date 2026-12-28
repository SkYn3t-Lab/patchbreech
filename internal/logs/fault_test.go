// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package logs

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
)

// A fault inside a request is in the log with where it happened, the
// person asking is told the request's name and nothing of the fault, and
// the request's own line has the same name and says 500. Every request,
// faulted or not, is named in a header and on its line.
func TestAFaultInARequestIsInTheLog(t *testing.T) {
	defer Reset()
	Reset()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /fine", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "fine") })
	mux.HandleFunc("GET /faulty", func(w http.ResponseWriter, r *http.Request) {
		var nothing map[string]int
		//lint:ignore SA5000 the fault is what this test is about
		nothing["a secret in the fault"] = 1
	})
	mux.HandleFunc("GET /api/v2/faulty", func(w http.ResponseWriter, r *http.Request) { panic("the reason") })
	srv := httptest.NewServer(AccessLog(mux, func(*http.Request) string { return "test" }, func(*http.Request) string { return "info" }))
	defer srv.Close()
	get := func(path string) (int, string, string) {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b), resp.Header.Get("X-Request-Id")
	}
	status, _, id := get("/fine")
	if status != 200 || len(id) != 12 {
		t.Fatalf("a request that went well: %d, named %q", status, id)
	}
	if lines := strings.Join(Tail(10, "info"), "\n"); !strings.Contains(lines, "path=/fine status=200") || !strings.Contains(lines, "id="+id) {
		t.Errorf("its line in the log does not name it: %s", lines)
	}
	status, body, id := get("/faulty")
	if status != 500 || !strings.Contains(body, "request "+id) || strings.Contains(body, "assignment to entry") || strings.Contains(body, ".go") {
		t.Errorf("the answer to a request that faulted: %d %q", status, body)
	}
	lines := strings.Join(Tail(10, "error"), "\n")
	for _, want := range []string{"A request ended in a fault of the program", "id=" + id, "path=/faulty", "assignment to entry in nil map", "logs/fault_test.go:", "status=500"} {
		if !strings.Contains(lines, want) {
			t.Errorf("the log of a request that faulted lacks %q:\n%s", want, lines)
		}
	}
	status, body, id = get("/api/v2/faulty")
	if status != 500 || !strings.HasPrefix(body, `{"error":"`) || !strings.Contains(body, id) || strings.Contains(body, "the reason") {
		t.Errorf("the API's answer to a request that faulted: %d %q", status, body)
	}
}

// What a program said as it ended in a fault is kept for the next start,
// which says so in the log; a web server's own complaints are in the log.
func TestAProgramsLastWordsAreKept(t *testing.T) {
	defer Reset()
	Reset()
	dir := t.TempDir()
	logFaults(dir, "agent")
	if lines := strings.Join(Tail(10, "warn"), "\n"); strings.Contains(lines, "The last run of this program") {
		t.Errorf("a first start says the last run faulted: %s", lines)
	}
	if err := os.WriteFile(faultFile(dir, "agent"), []byte("panic: what went wrong\n\ngoroutine 1 [running]:\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	debug.SetCrashOutput(nil, debug.CrashOptions{}) // the run before has ended
	logFaults(dir, "agent")
	lines := strings.Join(Tail(10, "error"), "\n")
	if !strings.Contains(lines, "The last run of this program ended in a fault of its own") || !strings.Contains(lines, "agent-fault.log.before") {
		t.Errorf("the start after a fault does not say so: %s", lines)
	}
	kept, _ := os.ReadFile(filepath.Join(dir, "agent-fault.log.before"))
	if !strings.Contains(string(kept), "what went wrong") {
		t.Errorf("what the run said is not kept: %q", kept)
	}
	if st, err := os.Stat(faultFile(dir, "agent")); err != nil || st.Size() != 0 || runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Errorf("the file for this run's last words: %v %v", st, err)
	}
	ServerLog("portal").Print("http: TLS handshake error from 192.0.2.7:4431: EOF")
	if lines := strings.Join(Tail(10, "warn"), "\n"); !strings.Contains(lines, "The web server of the portal says: http: TLS handshake error from 192.0.2.7:4431: EOF") {
		t.Errorf("a web server's complaint is not in the log: %s", lines)
	}
}
