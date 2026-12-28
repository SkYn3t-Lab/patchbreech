// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// The activity record's size of page is its own, a hundred lines and five
// hundred at most, and what is asked of it beyond that is refused as it is
// for any other list, where it was once answered a hundred lines and no
// word. A day that is no day is refused too.
func TestTheAPIsActivityRecordRefusesALimitItCannotKeep(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	for i := 0; i < 120; i++ {
		s.p.note("robot", fmt.Sprintf("Did thing number %03d", i))
	}
	s.account("vera", "viewer")
	key, err := s.p.NewAPIKey("vera", "reader", "", KeyScope{Grants: map[string]string{areaActivity: levelRead}, Devices: devicesAll})
	if err != nil {
		t.Fatal(err)
	}
	ask := func(query string) (int, http.Header, string) {
		t.Helper()
		req, _ := http.NewRequest("GET", s.srv.URL+"/api/v2/activity?q=thing+number"+query, nil)
		req.Header.Set("Authorization", "Bearer "+key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, resp.Header, string(raw)
	}
	today := time.Now().Format("2006-01-02")
	for query, want := range map[string]int{"": 100, "&limit=1": 1, "&limit=100": 100, "&limit=119": 119, "&limit=500": 120,
		"&since=" + today + "&until=" + today: 100, "&limit=5&since=" + today: 5} {
		status, h, raw := ask(query)
		if n := strings.Count(raw, `"what"`); status != 200 || n != want || h.Get("X-Total-Count") != "120" {
			t.Errorf("%q: %d, %d lines of %s, want %d of 120", query, status, n, h.Get("X-Total-Count"), want)
		}
		if link := h.Get("Link"); (link != "") != (want < 120) {
			t.Errorf("%q answered %d lines of 120 and named the next page as %q", query, want, link)
		}
	}
	for query, why := range map[string]string{
		"&limit=0":             "limit is a number from 1 to 500",
		"&limit=-1":            "limit is a number from 1 to 500",
		"&limit=501":           "limit is a number from 1 to 500",
		"&limit=5000":          "limit is a number from 1 to 500",
		"&limit=many":          "limit is a number from 1 to 500",
		"&limit=1.5":           "limit is a number from 1 to 500",
		"&since=yesterday":     "since is a day as 2026-10-08",
		"&until=2026-13-40":    "until is a day as 2026-10-08",
		"&limit=5&since=10/08": "since is a day as 2026-10-08",
	} {
		status, _, raw := ask(query)
		var said struct {
			Error string `json:"error"`
		}
		if json.Unmarshal([]byte(raw), &said); status != http.StatusBadRequest || said.Error != why {
			t.Errorf("%q: %d %s, want 400 and %q", query, status, raw, why)
		}
	}
}
