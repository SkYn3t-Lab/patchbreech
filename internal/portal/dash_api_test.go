// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// The API answers what the Dashboard page is drawn from, to a key that
// reads the overview and is for every device.
func TestTheAPIAnswersTheNumbersOfEachDay(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	s.account("alex", "viewer")
	key := func(label string, scope KeyScope) string {
		t.Helper()
		k, err := s.p.NewAPIKey("alex", label, "", scope)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	type answer struct {
		From    string `json:"from"`
		To      string `json:"to"`
		Numbers []struct {
			Day   string `json:"day"`
			Tag   string `json:"tag"`
			Name  string `json:"name"`
			Value int64  `json:"value"`
		} `json:"numbers"`
	}
	ask := func(key, path string, into *answer) int {
		t.Helper()
		req, _ := http.NewRequest("GET", s.srv.URL+path, nil)
		req.Header.Set("Authorization", "Bearer "+key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		if into != nil && resp.StatusCode == 200 {
			if err := json.Unmarshal(raw, into); err != nil {
				t.Fatalf("%s answered what is not JSON: %v\n%s", path, err, raw)
			}
		}
		return resp.StatusCode
	}
	now := time.Now()
	days := dashDays(now.AddDate(0, 0, -1), 30)
	kept := dashRows(days)
	if err := s.p.store.noteNumbers(numberOp{numberSet, kept[:len(kept)-1]}); err != nil {
		t.Fatal(err)
	}
	reader := key("reader", KeyScope{Grants: map[string]string{areaOverview: levelRead}, Devices: devicesAll})
	var got answer
	if code := ask(reader, "/api/v2/numbers", &got); code != 200 {
		t.Fatalf("the numbers: %d", code)
	}
	today, last := numberDay(now), days[len(days)-1]
	if got.To != today || got.From != dashDays(now, 30)[0] {
		t.Errorf("the days answered run from %s to %s", got.From, got.To)
	}
	found := map[string]int64{}
	for _, n := range got.Numbers {
		found[n.Day+" "+n.Tag+" "+n.Name] = n.Value
	}
	for name, want := range map[string]int64{
		last + "  current": 9, last + "  installed": 31, last + "  left:critical:1": 3, last + " site:north devices": 6, today + "  devices": 2,
	} {
		if v, ok := found[name]; !ok || v != want {
			t.Errorf("%q is %d (there: %v), want %d", name, v, ok, want)
		}
	}
	// A longer time holds the same, and anything else asked for is 30 days.
	var year, odd answer
	if code := ask(reader, "/api/v2/numbers?days=365", &year); code != 200 || len(year.Numbers) != len(got.Numbers) || year.From != dashDays(now, 365)[0] {
		t.Errorf("a year: %d, %d numbers from %s", code, len(year.Numbers), year.From)
	}
	if code := ask(reader, "/api/v2/numbers?days=12", &odd); code != 200 || odd.From != got.From {
		t.Errorf("twelve days: %d, from %s", code, odd.From)
	}

	// Not for a key that does not read the overview, nor for one that is
	// for some devices only: the numbers are about every device.
	other := key("other", KeyScope{Grants: map[string]string{areaDevices: levelRead}, Devices: devicesAll})
	if code := ask(other, "/api/v2/numbers", nil); code != http.StatusForbidden {
		t.Errorf("a key without the overview: %d", code)
	}
	own := key("own", KeyScope{Grants: map[string]string{areaOverview: levelRead}, Devices: devicesChosen, IDs: []string{s.device}})
	if code := ask(own, "/api/v2/numbers", nil); code != http.StatusForbidden {
		t.Errorf("a key for one device: %d", code)
	}
}
