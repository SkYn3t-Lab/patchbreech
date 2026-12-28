// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package home

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/version"
)

// The build is the version and twelve characters of the program's own hash,
// the same each time it is asked, and the state carries it.
func TestTheStateNamesTheBuild(t *testing.T) {
	b := Build()
	if !regexp.MustCompile("^" + regexp.QuoteMeta(version.Version) + "-[0-9a-f]{12}$").MatchString(b) {
		t.Fatalf("the build is %q", b)
	}
	if Build() != b {
		t.Fatal("the build changed between two questions")
	}
	_, h, _, _ := opened(t)
	if got := h.State().Build; got != b {
		t.Fatalf("the state names the build %q, the program is %q", got, b)
	}
}

// A page that reloads is given its files anew, so the browser may not keep
// them, and the page's own code reloads when the build changes.
func TestThePageGivesWayToANewProgram(t *testing.T) {
	js, err := web.ReadFile("web/home.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(js), "next.build !== state.build) {\n      try { sessionStorage.setItem('view', view); }") {
		t.Fatal("the page does not reload when the build changes")
	}
	p, _, _, _ := opened(t)
	w := ask(p, http.MethodGet, at+"/home.js", "")
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("home.js: status %d, Cache-Control %q", w.Code, w.Header().Get("Cache-Control"))
	}
}
