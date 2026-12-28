// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// The API's list of pending updates can be asked for by a piece of a name,
// so that one update is found without walking every page of the list.
func TestTheAPIsPatchesAreAskedForByName(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	tok, _ := s.p.NewEnrollToken()
	id, secret, err := s.p.Enroll(tok, "gamma-03")
	if err != nil {
		t.Fatal(err)
	}
	body := `{"hostname":"gamma-03","os":"linux","arch":"amd64","agent":"0.39.0","interval":3600,"providers":["apt"],"updates":[
		{"provider":"apt","name":"yy-Marker-one","current":"1","target":"2","security":true},
		{"provider":"apt","name":"yy-marker-two","current":"1","target":"2"},
		{"provider":"apt","name":"xx-other","current":"1","target":"2"}]}`
	req, _ := http.NewRequest("POST", s.srv.URL+"/api/v1/report", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+id+"."+secret)
	req.Header.Set("Content-Type", "application/json")
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != 200 {
		t.Fatalf("the report: %v %v", resp, err)
	}
	s.account("alex", "viewer")
	key, err := s.p.NewAPIKey("alex", "reader", "", KeyScope{Grants: map[string]string{areaDevices: levelRead}, Devices: devicesAll})
	if err != nil {
		t.Fatal(err)
	}
	names := func(path string) (string, string) {
		t.Helper()
		req, _ := http.NewRequest("GET", s.srv.URL+path, nil)
		req.Header.Set("Authorization", "Bearer "+key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		var list []struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(raw, &list); err != nil {
			t.Fatalf("%s: %v\n%s", path, err, raw)
		}
		var out []string
		for _, u := range list {
			out = append(out, u.Name)
		}
		return strings.Join(out, " "), resp.Header.Get("X-Total-Count")
	}
	// Security fixes first, then by name; the count is of what was asked for.
	if got, total := names("/api/v2/patches?name=YY-MARKER"); got != "yy-Marker-one yy-marker-two" || total != "2" {
		t.Errorf("by a piece of a name, whatever the case: %q, a total of %s", got, total)
	}
	if got, total := names("/api/v2/patches?name=yy-marker&limit=1"); got != "yy-Marker-one" || total != "2" {
		t.Errorf("by name, a page of one: %q, a total of %s", got, total)
	}
	if got, total := names("/api/v2/patches?name=no-update-is-called-this"); got != "" || total != "0" {
		t.Errorf("a name no update has: %q, a total of %s", got, total)
	}
	if got, _ := names("/api/v2/patches"); !strings.Contains(got, "xx-other") || !strings.Contains(got, "yy-marker-two") {
		t.Errorf("with no name asked for, everything: %q", got)
	}
}
