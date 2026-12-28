// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// A key is answered its share of requests in a minute and no more, each key
// by itself, and has all of it again in the next minute.
func TestAKeysShareOfAMinute(t *testing.T) {
	s := newSite(t)
	p := s.p
	p.mu.Lock()
	defer p.mu.Unlock()
	minute := time.Unix(1_800_000_000, 0) // the first second of a minute
	for i := range keyCallsAMinute {
		if wait := p.keyBusy("one", minute.Add(time.Duration(i%45)*time.Second)); wait != 0 {
			t.Fatalf("request %d of the minute has to wait %d seconds", i+1, wait)
		}
	}
	if wait := p.keyBusy("one", minute.Add(45*time.Second)); wait != 15 {
		t.Errorf("the request past the share waits %d seconds, want the 15 the minute has left", wait)
	}
	if wait := p.keyBusy("two", minute.Add(45*time.Second)); wait != 0 {
		t.Errorf("another key waits %d seconds for this one's requests", wait)
	}
	if wait := p.keyBusy("one", minute.Add(time.Minute)); wait != 0 {
		t.Errorf("the next minute begins with a wait of %d seconds", wait)
	}
}

// What a key is answered is kept by nothing between, a key that has had its
// share is told how long to wait, and a body is JSON by what it holds:
// programs written to this API send one without naming its kind.
func TestTheAPIsLimits(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	s.account("alex", "admin")
	key, err := s.p.NewAPIKey("alex", "a program", "", KeyScope{Grants: map[string]string{areaOverview: levelRead, areaJobs: levelWrite}, Devices: devicesAll})
	if err != nil {
		t.Fatal(err)
	}
	ask := func(method, path, key, kind, body string) (*http.Response, string) {
		t.Helper()
		req, _ := http.NewRequest(method, s.srv.URL+path, strings.NewReader(body))
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		if kind != "" {
			req.Header.Set("Content-Type", kind)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		said, _ := io.ReadAll(resp.Body)
		return resp, string(said)
	}
	for name, with := range map[string]string{"with a key": key, "without one": ""} {
		if resp, _ := ask("GET", "/api/v2/overview", with, "", ""); resp.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("an answer %s may be kept: Cache-Control %q", name, resp.Header.Get("Cache-Control"))
		}
	}

	for name, kind := range map[string]string{"nothing": "", "a form": "application/x-www-form-urlencoded", "JSON": "application/json; charset=utf-8"} {
		if resp, said := ask("POST", "/api/v2/jobs", key, kind, `title=t&devices=all`); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("a form sent as %s was read: %d %s", name, resp.StatusCode, said)
		}
		if resp, said := ask("POST", "/api/v2/jobs", key, kind, `{"title":""}`); resp.StatusCode != http.StatusBadRequest || !strings.Contains(said, "title") {
			t.Errorf("JSON sent as %s, asking for a job with no name: %d %s", name, resp.StatusCode, said)
		}
	}
	if resp, said := ask("POST", "/api/v2/jobs", key, "application/json", `{"title":"`+strings.Repeat("x", 2<<20)+`"}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("a request of 2 MB was read: %d %.100s", resp.StatusCode, said)
	}

	id := strings.Split(key, "_")[1]
	for try := 0; ; try++ {
		minute := time.Now().Unix() / 60
		s.p.mu.Lock()
		s.p.keyCalls = map[string]keyCount{id: {minute: minute, n: keyCallsAMinute}}
		s.p.mu.Unlock()
		resp, said := ask("GET", "/api/v2/overview", key, "", "")
		if time.Now().Unix()/60 != minute && try == 0 {
			continue // the minute ended between the two: once more
		}
		wait, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
		if resp.StatusCode != http.StatusTooManyRequests || wait < 1 || wait > 60 || !strings.Contains(said, "which is its share") {
			t.Errorf("a key past its share: %d, Retry-After %q, %s", resp.StatusCode, resp.Header.Get("Retry-After"), said)
		}
		break
	}
	// A wrong key is not counted against anybody's share, and is refused as before.
	if resp, _ := ask("GET", "/api/v2/overview", "pb_"+id+"_"+strings.Repeat("0", 48), "", ""); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("a wrong secret for a busy key: %d", resp.StatusCode)
	}
}
