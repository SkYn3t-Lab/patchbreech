// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"encoding/csv"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// A spreadsheet that takes longer to make than the server gives an answer
// arrives whole, through everything a request passes on its way to a
// handler, because each piece written moves that time on. The same
// handler writing without it is cut off, which is what makes this a test.
func TestALongSpreadsheetIsNotCutOff(t *testing.T) {
	defer logs.Reset()
	const lines, pause = 12, 40 * time.Millisecond
	slow := func(steadily bool) http.Handler {
		return logs.AccessLog(secureHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var out interface {
				Write([]string) error
				Flush()
			}
			if steadily {
				out = sheet(w, "test", "n")
			} else {
				plain := csv.NewWriter(w)
				plain.Write([]string{"n"})
				out = plain
			}
			for i := 0; i < lines; i++ {
				time.Sleep(pause)
				out.Write([]string{strings.Repeat("x", 100)})
				out.Flush()
			}
		})), func(*http.Request) string { return "test" }, func(*http.Request) string { return "debug" })
	}
	got := func(h http.Handler) (int, error) {
		srv := httptest.NewUnstartedServer(h)
		// Shorter than the answer takes: twelve pauses of forty.
		srv.Config.WriteTimeout = 200 * time.Millisecond
		srv.Start()
		defer srv.Close()
		resp, err := http.Get(srv.URL)
		if err != nil {
			return 0, err
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		return strings.Count(string(b), "\n"), err
	}
	if n, err := got(slow(true)); err != nil || n != lines+1 {
		t.Errorf("a spreadsheet written steadily arrived as %d lines of %d (%v)", n, lines+1, err)
	}
	if n, err := got(slow(false)); err == nil && n == lines+1 {
		t.Errorf("the same answer written plainly arrived whole too, so the test proves nothing")
	}
}
