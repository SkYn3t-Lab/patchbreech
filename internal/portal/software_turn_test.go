// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// The Software page is read through a page of names at a time, and a page
// asked for beyond the end is the first.
func TestTheSoftwarePageIsTurned(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	tok, _ := s.p.NewEnrollToken()
	id, secret, err := s.p.Enroll(tok, "big-01")
	if err != nil {
		t.Fatal(err)
	}
	var list []string
	for i := 0; i < 520; i++ {
		list = append(list, fmt.Sprintf(`{"kind":"apt","name":"zzpkg-%03d","version":"1"}`, i))
	}
	body := `{"hostname":"big-01","os":"linux","arch":"amd64","agent":"0.40.0","interval":3600,"providers":["apt"],"updates":[],"software":[` + strings.Join(list, ",") + `]}`
	req, _ := http.NewRequest("POST", s.srv.URL+"/api/v1/report", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+id+"."+secret)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("the report: %v %v", resp, err)
	}
	resp.Body.Close()
	v := s.account("the-viewer", "viewer")
	mine := func(page string) int { return strings.Count(page, ">zzpkg-") }
	_, first := v.get("/inventory/software?q=zzpkg")
	if mine(first) != 500 || !strings.Contains(first, "The first 500 of 520 are shown") || !strings.Contains(first, `href="/inventory/software?from=500&amp;q=zzpkg">Next 500</a>`) {
		t.Errorf("the first page shows %d of the 520 names", mine(first))
	}
	_, second := v.get("/inventory/software?from=500&q=zzpkg")
	if mine(second) != 20 || !strings.Contains(second, "501 to 520 of 520 are shown") || !strings.Contains(second, `href="/inventory/software?q=zzpkg">Previous 500</a>`) || strings.Contains(second, ">Next 500<") {
		t.Errorf("the second page shows %d names", mine(second))
	}
	if !strings.Contains(second, ">zzpkg-519<") || strings.Contains(second, ">zzpkg-499<") || !strings.Contains(first, ">zzpkg-499<") {
		t.Error("the two pages do not divide the names between them at the five hundredth")
	}
	if _, beyond := v.get("/inventory/software?from=5000&q=zzpkg"); mine(beyond) != 500 || !strings.Contains(beyond, "The first 500 of 520 are shown") {
		t.Errorf("a page beyond the end shows %d names, and should be the first page", mine(beyond))
	}
	// One device's own list is turned too.
	if _, page := v.get("/inventory/software?device=" + id + "&from=500&q=zzpkg"); mine(page) != 20 {
		t.Errorf("the second page of one device's software shows %d names", mine(page))
	}
}
