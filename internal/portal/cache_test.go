// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// What the portal answers is kept by no browser and by nothing between: a
// page, a spreadsheet, a log, a refusal. Only an answer that says so itself
// may be kept, which the pages' own files do.
func TestEveryAnswerIsKeptOutOfCaches(t *testing.T) {
	s := newSite(t)
	srv := httptest.NewServer(secureHeaders(s.srv.Config.Handler))
	defer srv.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	kept := func(path string) string {
		resp, err := client.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.Header.Get("Cache-Control")
	}
	for _, path := range []string{"/login", "/", "/devices", "/inventory.csv", "/logs.txt", "/patches.csv", "/api/v2/devices", "/api/v2/openapi.json", "/no-such-page", "/static/"} {
		if got := kept(path); got != "no-store" {
			t.Errorf("%s is answered with Cache-Control %q, want no-store", path, got)
		}
	}
	// And nothing answers TRACE, which would say a request back.
	for _, path := range []string{"/login", "/devices", "/api/v1/enroll", "/api/v2/devices"} {
		req, _ := http.NewRequest(http.MethodTrace, srv.URL+path, nil)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode < 400 {
			t.Errorf("TRACE %s is answered %d", path, resp.StatusCode)
		}
	}
	entries, err := webFS.ReadDir("web/static")
	if err != nil || len(entries) == 0 {
		t.Fatalf("the static files: %v, %d of them", err, len(entries))
	}
	if got := kept("/static/" + entries[0].Name()); got != "public, max-age=3600" {
		t.Errorf("a file of the pages is answered with Cache-Control %q", got)
	}
}
