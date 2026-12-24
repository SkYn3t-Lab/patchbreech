// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package portal

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// The answers about containers and security settings are objects with a
// list inside. That list comes a page at a time like any other, and the
// short list beside it says how long it is.
func TestTheListsInsideAnAnswerArePagedToo(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	s.reportInside("docker-01", `{"containers":[
		{"name":"aa","id":"a1","image":"x:1","state":"no-shell"},
		{"name":"bb","id":"b2","image":"x:1","state":"no-shell"},
		{"name":"cc","id":"c3","image":"x:1","state":"no-shell"}]}`)
	s.account("alex", "viewer")
	key, err := s.p.NewAPIKey("alex", "reader", "", KeyScope{Grants: map[string]string{areaInventory: levelRead}, Devices: devicesAll})
	if err != nil {
		t.Fatal(err)
	}
	ask := func(path string, into any) http.Header {
		t.Helper()
		req, _ := http.NewRequest("GET", s.srv.URL+path, nil)
		req.Header.Set("Authorization", "Bearer "+key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != 200 {
			t.Fatalf("%s: %d %s", path, resp.StatusCode, raw)
		}
		if err := json.Unmarshal(raw, into); err != nil {
			t.Fatalf("%s: %v\n%s", path, err, raw)
		}
		return resp.Header
	}
	var page struct {
		Devices      []apiContainerHost `json:"devices"`
		DevicesTotal int                `json:"devices_total"`
		Containers   []apiContainer     `json:"containers"`
	}
	h := ask("/api/v2/containers?limit=2", &page)
	if len(page.Containers) != 2 || page.Containers[0].Name != "aa" || page.DevicesTotal != 1 || len(page.Devices) != 1 ||
		h.Get("X-Total-Count") != "3" || h.Get("Link") != `</api/v2/containers?after=2&limit=2>; rel="next"` {
		t.Errorf("the first page of containers: %d of them, %d devices of %d, a total of %q, next %q", len(page.Containers), len(page.Devices), page.DevicesTotal, h.Get("X-Total-Count"), h.Get("Link"))
	}
	page.Containers = nil
	h = ask("/api/v2/containers?after=2&limit=2", &page)
	if len(page.Containers) != 1 || page.Containers[0].Name != "cc" || h.Get("Link") != "" {
		t.Errorf("the second page of containers: %+v, next %q", page.Containers, h.Get("Link"))
	}
	var settings struct {
		Devices           []apiSettings `json:"devices"`
		NotReporting      []apiNamed    `json:"not_reporting"`
		NotReportingTotal int           `json:"not_reporting_total"`
	}
	h = ask("/api/v2/security-settings?limit=1", &settings)
	if settings.NotReportingTotal != len(settings.NotReporting) || settings.NotReportingTotal < 1 || h.Get("X-Total-Count") != "0" || h.Get("Link") != "" || settings.Devices == nil {
		t.Errorf("security settings where no device reports any: %+v, a total of %q", settings, h.Get("X-Total-Count"))
	}
	// A limit that is not one is refused here as anywhere.
	req, _ := http.NewRequest("GET", s.srv.URL+"/api/v2/containers?limit=0", nil)
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(raw), "limit is a number from 1 to 5000") {
		t.Errorf("a limit of nothing: %d %s", resp.StatusCode, raw)
	}
}
