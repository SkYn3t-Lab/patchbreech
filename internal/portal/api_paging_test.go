// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// A list is answered a page at a time: so many items, the whole list's
// size, and where the rest is. Following that to the end gives every item
// once, in the order the whole list has.
func TestTheAPIAnswersAPageAtATime(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	for _, name := range []string{"aa-01", "bb-02", "cc-03", "dd-04", "ee-05"} {
		tok, _ := s.p.NewEnrollToken()
		if _, _, err := s.p.Enroll(tok, name); err != nil {
			t.Fatal(err)
		}
	}
	s.account("alex", "viewer")
	key, err := s.p.NewAPIKey("alex", "reader", "", KeyScope{Grants: map[string]string{areaDevices: levelRead, areaTags: levelRead}, Devices: devicesAll})
	if err != nil {
		t.Fatal(err)
	}
	type named struct {
		Name string `json:"name"`
	}
	ask := func(path string) (int, http.Header, []named, string) {
		t.Helper()
		req, _ := http.NewRequest("GET", s.srv.URL+path, nil)
		req.Header.Set("Authorization", "Bearer "+key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		var list []named
		if resp.StatusCode == 200 {
			if err := json.Unmarshal(raw, &list); err != nil {
				t.Fatalf("%s did not answer a list: %v\n%s", path, err, raw)
			}
		}
		return resp.StatusCode, resp.Header, list, string(raw)
	}
	// next is the address a Link header names as the next page, or nothing.
	next := func(h http.Header) string {
		link := h.Get("Link")
		if link == "" {
			return ""
		}
		if !strings.HasPrefix(link, "<") || !strings.HasSuffix(link, `>; rel="next"`) {
			t.Fatalf("a Link header that is not one next page: %q", link)
		}
		return strings.TrimSuffix(strings.TrimPrefix(link, "<"), `>; rel="next"`)
	}

	code, h, whole, _ := ask("/api/v2/devices")
	if code != 200 || len(whole) < 5 || next(h) != "" || h.Get("X-Total-Count") != strconv.Itoa(len(whole)) {
		t.Fatalf("the whole list: %d, %d devices, total %q, next %q", code, len(whole), h.Get("X-Total-Count"), next(h))
	}
	var walked []named
	pages := 0
	for at := "/api/v2/devices?limit=2"; at != ""; pages++ {
		code, h, part, raw := ask(at)
		if code != 200 || len(part) == 0 || len(part) > 2 || h.Get("X-Total-Count") != strconv.Itoa(len(whole)) {
			t.Fatalf("%s: %d, %d devices, total %q: %s", at, code, len(part), h.Get("X-Total-Count"), raw)
		}
		walked = append(walked, part...)
		at = next(h)
		if at != "" && !strings.Contains(at, "limit=2") {
			t.Fatalf("the next page forgot the limit: %s", at)
		}
		if pages > len(whole) {
			t.Fatal("the pages do not end")
		}
	}
	if pages != (len(whole)+1)/2 || len(walked) != len(whole) {
		t.Fatalf("%d pages gave %d devices of %d", pages, len(walked), len(whole))
	}
	for i := range whole {
		if walked[i] != whole[i] {
			t.Errorf("item %d is %q page by page and %q in the whole list", i, walked[i].Name, whole[i].Name)
		}
	}

	// Past the end is an empty list, never null, and names no next page.
	if code, h, part, raw := ask("/api/v2/devices?after=100000"); code != 200 || len(part) != 0 || strings.TrimSpace(raw) != "[]" || next(h) != "" {
		t.Errorf("past the end: %d %q", code, raw)
	}
	if code, _, _, raw := ask("/api/v2/tags"); code != 200 || !strings.HasPrefix(strings.TrimSpace(raw), "[") {
		t.Errorf("a list that may be empty: %d %q", code, raw)
	}
	for path, says := range map[string]string{
		"/api/v2/devices?limit=0":     "limit is a number from 1 to 5000",
		"/api/v2/devices?limit=5001":  "limit is a number from 1 to 5000",
		"/api/v2/devices?limit=many":  "limit is a number from 1 to 5000",
		"/api/v2/devices?after=-1":    "after is the value the Link header of the answer before gave, and nothing else",
		"/api/v2/devices?after=aa-01": "after is the value the Link header of the answer before gave, and nothing else",
	} {
		if code, _, _, raw := ask(path); code != http.StatusBadRequest || !strings.Contains(raw, says) {
			t.Errorf("%s: %d %s", path, code, raw)
		}
	}
}
