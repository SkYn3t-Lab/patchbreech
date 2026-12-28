// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

// The pages' own files are answered by name. A folder's address is answered
// with nothing, never with the list of what is in it.
func TestTheStaticFilesAreNeverListed(t *testing.T) {
	s := newSite(t)
	ask := func(path string) (int, string) {
		resp, err := http.Get(s.srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}
	entries, err := webFS.ReadDir("web/static")
	if err != nil || len(entries) == 0 {
		t.Fatalf("the static files: %v, %d of them", err, len(entries))
	}
	name := entries[0].Name()
	if status, _ := ask("/static/" + name); status != http.StatusOK {
		t.Errorf("/static/%s is answered %d", name, status)
	}
	for _, path := range []string{"/static/", "/static/./", "/static//"} {
		status, body := ask(path)
		if status != http.StatusNotFound || strings.Contains(body, name) {
			t.Errorf("%s is answered %d, and names a file: %v", path, status, strings.Contains(body, name))
		}
	}
}
