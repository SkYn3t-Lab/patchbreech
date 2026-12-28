// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package logs

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// What a log has to hold for a fault to be found from the log alone.
//
// A program that ends in a fault of its own (a panic nothing recovered, a
// fault of the runtime) says why on standard error and nowhere else, and
// a machine whose service manager keeps no output keeps nothing. So the
// same words are also written to a file beside the daily ones,
// <part>-fault.log, and the next start says in the log that the last run
// ended that way and where to read it.
//
// A fault inside one request does not end a web server: the server
// recovers, and says so on standard error alone. Such a fault is written
// to the log as an error with where it happened, and the person asking is
// given a page that names the request, so that what they report can be
// found.

// faultFile is where a part's last words go.
func faultFile(dir, name string) string { return filepath.Join(dir, name+"-fault.log") }

// logFaults has the runtime write a fault that ends the program to a file
// in the log folder as well as to standard error, and says so in the log
// when the file holds one from the run before. What it held is kept as
// <part>-fault.log.before, so that each file is one run's.
func logFaults(dir, name string) {
	path := faultFile(dir, name)
	if st, err := os.Stat(path); err == nil && st.Size() > 0 {
		before := path + ".before"
		os.Remove(before)
		if os.Rename(path, before) == nil {
			Logf("error", "The last run of this program ended in a fault of its own. What it said is kept", "file", before, "when", st.ModTime().UTC().Format("2006-01-02T15:04:05Z"))
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		Logf("warn", "A fault that ends this program will be on standard error alone: its file cannot be written", "file", path, "why", err.Error())
		return
	}
	// The runtime keeps its own handle on the file.
	if err := debug.SetCrashOutput(f, debug.CrashOptions{}); err != nil {
		Logf("warn", "A fault that ends this program will be on standard error alone", "why", err.Error())
	}
	f.Close()
}

// requestID is a short name for one request, given back to whoever asked
// in the X-Request-Id header and written on the request's line in the log.
func requestID() string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "unnamed"
	}
	return hex.EncodeToString(b)
}

// sourceRoot is what the name of each of this program's source files begins
// with, as the program was built: a folder, or the name of the module.
var sourceRoot = func() string {
	_, file, _, _ := runtime.Caller(0)
	return strings.TrimSuffix(file, "internal/logs/fault.go")
}()

// whereFrom cuts a stack down to the lines that say where a fault was:
// the functions of this program, nearest first, a few of them.
func whereFrom(stack []byte) string {
	var at []string
	for _, line := range strings.Split(string(stack), "\n") {
		line = strings.TrimSpace(line)
		// A line that names a file of this program and a line number.
		if file, ok := strings.CutPrefix(line, sourceRoot); ok && strings.Contains(file, ".go:") {
			file, _, _ = strings.Cut(file, " ")
			file = strings.TrimPrefix(strings.TrimPrefix(file, "cmd/patchbreech/"), "internal/")
			if !strings.HasPrefix(file, "logs/fault.go") && !strings.HasPrefix(file, "logs/http.go") {
				at = append(at, file)
			}
		}
		if len(at) == 6 {
			break
		}
	}
	return strings.Join(at, " < ")
}

// faulted answers a request whose handling ended in a fault, and writes
// the fault to the log. Nothing may have been sent yet, or a part of the
// answer: the status is set only when it still can be.
func faulted(w http.ResponseWriter, r *http.Request, l *logged, id string, v any) {
	Logf("error", "A request ended in a fault of the program", "id", id, "method", r.Method, "path", r.URL.Path, "fault", text.Clip(fmt.Sprint(v), 400), "at", whereFrom(debug.Stack()))
	if l.status != 0 {
		return
	}
	words := "The portal could not answer this: a fault of its own, which is in its log as request " + id + ". Nothing you sent was the cause as far as it can tell; say that name to whoever runs the portal."
	if strings.HasPrefix(r.URL.Path, "/api/") {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		fmt.Fprintf(w, "{\"error\":%q}\n", words)
		return
	}
	http.Error(w, words, http.StatusInternalServerError)
}

// serverWords is where a web server's own complaints go (a handshake that
// failed, a connection it could not accept), which it would otherwise
// print on standard error in a form of its own.
type serverWords struct{ part string }

func (s serverWords) Write(b []byte) (int, error) {
	if line := strings.TrimSpace(string(b)); line != "" {
		Logf("warn", "The web server of the "+s.part+" says: "+text.Clip(line, 400))
	}
	return len(b), nil
}

// ServerLog is the logger a web server is given for its own complaints.
func ServerLog(part string) *log.Logger { return log.New(serverWords{part}, "", 0) }
