// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package solo

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const token = "a-token-made-up-for-this-test"

var boxes = []Container{{Name: "web-1", Image: "nginx:1.30", ImageID: "sha256:1", Running: true}, {Name: "web-2", Image: "nginx:1.30", ImageID: "sha256:1"}, {Name: "db", Image: "registry.example/team/postgres:17", ImageID: "sha256:2", Running: true}}

// site is a server whose runs find an update for every container they are
// asked about. A run waits for hold when there is one.
func site(t *testing.T, hold chan struct{}) (*Server, *httptest.Server) {
	s, err := New(token)
	if err != nil {
		t.Fatal(err)
	}
	s.Config = map[string]any{"cleanup": true}
	s.List = func(context.Context) ([]Container, error) { return append([]Container{}, boxes...), nil }
	s.Do = func(ctx context.Context, a Ask) Run {
		if hold != nil {
			<-hold
		}
		r := Run{Began: time.Now(), Took: 1500 * time.Millisecond, Look: a.Look}
		for _, c := range boxes {
			if a.Only != nil && !a.Only(c.Name, c.Image) {
				continue
			}
			r.Result.Scanned++
			c.State = "updated"
			if a.Look {
				c.State, c.Update = "available", true
				r.Result.Available++
			} else {
				r.Result.Updated++
			}
			r.Containers = append(r.Containers, c)
		}
		return r
	}
	h := httptest.NewServer(s.Handler())
	t.Cleanup(h.Close)
	return s, h
}

func ask(t *testing.T, method, at, with string) (int, map[string]any, string) {
	t.Helper()
	req, _ := http.NewRequest(method, at, nil)
	if with != "" {
		req.Header.Set("Authorization", "Bearer "+with)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	var v map[string]any
	json.Unmarshal(b, &v)
	return resp.StatusCode, v, string(b)
}

func TestOnlyTheTokenLetsIn(t *testing.T) {
	if _, err := New("short"); err == nil {
		t.Error("a token of five characters was taken")
	}
	_, h := site(t, nil)
	if status, _, _ := ask(t, "GET", h.URL+"/v1/health", ""); status != 200 {
		t.Errorf("health without a token: %d", status)
	}
	for _, at := range []string{"POST /v1/update", "POST /v1/check", "GET /v1/containers", "GET /v1/images", "GET /v1/status", "GET /v1/history", "GET /v1/config", "GET /v1/metrics", "GET /v1/events"} {
		method, path, _ := strings.Cut(at, " ")
		if status, _, _ := ask(t, method, h.URL+path, "a-token-made-up-for-this-tesT"); status != 401 {
			t.Errorf("%s with a wrong token: %d", at, status)
		}
	}
	// A tenth guess, and then not even the right one for the rest of a minute.
	ask(t, "GET", h.URL+"/v1/status", "")
	if status, _, _ := ask(t, "GET", h.URL+"/v1/status", token); status != 429 {
		t.Errorf("after ten wrong ones: %d", status)
	}
}

func TestARunForWhatIsNamed(t *testing.T) {
	_, h := site(t, nil)
	for query, want := range map[string]float64{"": 3, "?container=web-1": 1, "?container=^web-.*": 2, "?image=nginx": 2, "?image=nginx:1.29": 0,
		"?image=registry.example/team/postgres,nginx:1.30": 3, "?container=web-.*&image=registry.example/team/postgres": 0} {
		status, v, body := ask(t, "POST", h.URL+"/v1/update"+query, token)
		if status != 200 || v["summary"].(map[string]any)["updated"] != want {
			t.Errorf("%q: %d %s", query, status, body)
		}
	}
	for _, query := range []string{"?container=(", "?timeout=soon"} {
		if status, _, _ := ask(t, "POST", h.URL+"/v1/update"+query, token); status != 400 {
			t.Errorf("%q: %d", query, status)
		}
	}
	if status, _, _ := ask(t, "GET", h.URL+"/v1/update", token); status == 200 {
		t.Error("reading an address started a run")
	}
}

func TestWhatALookFoundIsTold(t *testing.T) {
	_, h := site(t, nil)
	if _, v, _ := ask(t, "GET", h.URL+"/v1/status", token); v["summary"] != nil {
		t.Errorf("before the first run: %v", v)
	}
	ask(t, "POST", h.URL+"/v1/check?container=db", token)
	_, v, body := ask(t, "GET", h.URL+"/v1/containers", token)
	list := v["containers"].([]any)
	if len(list) != 3 || list[2].(map[string]any)["update_available"] != true || list[0].(map[string]any)["update_available"] != false {
		t.Error(body)
	}
	_, v, body = ask(t, "GET", h.URL+"/v1/images", token)
	if v["count"] != 2.0 || v["images"].([]any)[0].(map[string]any)["containers"] != 2.0 {
		t.Error(body)
	}
	ask(t, "POST", h.URL+"/v1/update", token)
	_, v, body = ask(t, "GET", h.URL+"/v1/history?limit=1", token)
	if v["count"] != 1.0 || v["entries"].([]any)[0].(map[string]any)["updated"] != 3.0 {
		t.Error(body)
	}
	if _, v, _ = ask(t, "GET", h.URL+"/v1/history?until=2020-01-01T00:00:00Z", token); v["count"] != 0.0 {
		t.Errorf("runs before there were any: %v", v)
	}
	_, _, body = ask(t, "GET", h.URL+"/v1/metrics", token)
	if !strings.Contains(body, "\npatchbreech_containers_updated 3\n") || !strings.Contains(body, "\npatchbreech_scans_total 2\n") {
		t.Error(body)
	}
}

func TestOneRunAtATime(t *testing.T) {
	hold := make(chan struct{})
	s, h := site(t, hold)
	if status, _, _ := ask(t, "POST", h.URL+"/v1/update?async=true", token); status != 202 {
		t.Fatalf("not begun: %d", status)
	}
	for len(s.turn) == 0 {
		time.Sleep(time.Millisecond)
	}
	if status, _, _ := ask(t, "POST", h.URL+"/v1/update", token); status != 429 {
		t.Errorf("a second whole run: %d", status)
	}
	if status, _, _ := ask(t, "POST", h.URL+"/v1/update?container=db&timeout=50ms", token); status != 503 {
		t.Errorf("one container's, whose turn did not come: %d", status)
	}
	if _, ran := s.Scheduled(context.Background()); ran {
		t.Error("the schedule ran beside it")
	}
	hold <- struct{}{}
	go func() { hold <- struct{}{} }()
	if status, _, _ := ask(t, "POST", h.URL+"/v1/update?container=db", token); status != 200 {
		t.Errorf("one that waited its turn: %d", status)
	}
	if _, _, body := ask(t, "GET", h.URL+"/v1/metrics", token); !strings.Contains(body, "\npatchbreech_scans_skipped_total 1\n") {
		t.Error(body)
	}
}

func TestEventsAreHeard(t *testing.T) {
	s, h := site(t, nil)
	req, _ := http.NewRequest("GET", h.URL+"/v1/events", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	go s.Run(context.Background(), Ask{}, true)
	var kinds []string
	lines := bufio.NewScanner(resp.Body)
	for lines.Scan() && len(kinds) < 5 {
		if kind, ok := strings.CutPrefix(lines.Text(), "event: "); ok {
			kinds = append(kinds, kind)
		}
		if len(kinds) == 5 {
			break
		}
	}
	if got := strings.Join(kinds, " "); got != "scan_started container_updated container_updated container_updated scan_completed" {
		t.Errorf("heard: %s", got)
	}
}

func TestHealthAndAnEngineThatIsAway(t *testing.T) {
	s, h := site(t, nil)
	s.Alive = func() error { return errors.New("the schedule has stopped") }
	if status, _, body := ask(t, "GET", h.URL+"/v1/health", ""); status != 503 || !strings.Contains(body, "the schedule has stopped") {
		t.Errorf("%d %s", status, body)
	}
	s.List = func(context.Context) ([]Container, error) { return nil, errors.New("no answer") }
	if status, _, _ := ask(t, "GET", h.URL+"/v1/containers", token); status != 502 {
		t.Errorf("without an engine: %d", status)
	}
}
