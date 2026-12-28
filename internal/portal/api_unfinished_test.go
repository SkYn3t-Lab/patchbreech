// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// A package whose installation did not finish comes in a device's report
// beside its updates and is no update. The API answers it under a name of
// its own, counts it apart, and never lists it as an update, which has a
// version to install and this has none.
func TestTheAPIAnswersUnfinishedPackagesApartFromUpdates(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	ids := map[string]string{}
	for _, name := range []string{"app-01", "app-02"} {
		tok, _ := s.p.NewEnrollToken()
		id, secret, err := s.p.Enroll(tok, name)
		if err != nil {
			t.Fatal(err)
		}
		ids[name] = id
		updates := []model.Update{{Provider: "apt", Name: "openssl", Current: "1", Target: "2", Security: true}}
		if name == "app-01" {
			updates = append([]model.Update{{Provider: "apt", Name: "libfoo1", Current: "1.2", Unfinished: true, Blocked: "dpkg has this package as half-configured"}}, updates...)
		}
		if err := s.p.Accept(id, secret, &model.Report{Hostname: name, OS: "linux", Arch: "amd64", Agent: "a", Providers: []string{"apt"}, Updates: updates}); err != nil {
			t.Fatal(err)
		}
	}
	s.account("alex", "admin")
	key, err := s.p.NewAPIKey("alex", "reader", "", KeyScope{Grants: map[string]string{areaDevices: levelRead}, Devices: devicesAll})
	if err != nil {
		t.Fatal(err)
	}
	type device struct {
		ID         string `json:"id"`
		Name       string `json:"name"`
		Pending    int    `json:"pending"`
		Security   int    `json:"security_pending"`
		Blocked    int    `json:"blocked"`
		Unfinished *int   `json:"unfinished"`
		Updates    []struct {
			Name      string `json:"name"`
			Available string `json:"available"`
		} `json:"updates"`
		NotWhole []struct {
			Kind      string `json:"kind"`
			Name      string `json:"name"`
			Installed string `json:"installed"`
			Detail    string `json:"detail"`
		} `json:"unfinished_packages"`
	}
	ask := func(path string, into any) string {
		t.Helper()
		req, _ := http.NewRequest("GET", s.srv.URL+path, nil)
		req.Header.Set("Authorization", "Bearer "+key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		if err := json.Unmarshal(raw, into); resp.StatusCode != 200 || err != nil {
			t.Fatalf("%s: %d %v\n%s", path, resp.StatusCode, err, raw)
		}
		return string(raw)
	}

	// The list of devices counts them, and counts no update more for one.
	var all []device
	ask("/api/v2/devices", &all)
	seen := 0
	for _, d := range all {
		want, ours := map[string]int{"app-01": 1, "app-02": 0}[d.Name]
		if !ours {
			continue
		}
		seen++
		if d.Unfinished == nil || *d.Unfinished != want || d.Pending != 1 || d.Security != 1 || d.Blocked != 0 || d.Updates != nil || d.NotWhole != nil {
			t.Errorf("%s in the list of devices: %+v, want %d unfinished beside one update", d.Name, d, want)
		}
	}
	if seen != 2 {
		t.Fatalf("the list of devices has %d of the two devices", seen)
	}

	// One device's answer has the package under its own name, with what
	// its package manager said, and has the update alone as an update.
	var one device
	ask("/api/v2/devices/"+ids["app-01"], &one)
	if len(one.Updates) != 1 || one.Updates[0].Name != "openssl" || one.Updates[0].Available != "2" {
		t.Errorf("the updates of a device with a package that did not finish: %+v", one.Updates)
	}
	if one.Unfinished == nil || *one.Unfinished != 1 || len(one.NotWhole) != 1 || one.NotWhole[0].Kind != "apt" || one.NotWhole[0].Name != "libfoo1" ||
		one.NotWhole[0].Installed != "1.2" || one.NotWhole[0].Detail != "dpkg has this package as half-configured" {
		t.Errorf("the packages that did not finish: %v %+v", one.Unfinished, one.NotWhole)
	}

	// A device with none says so with a nought and no list.
	var other device
	if raw := ask("/api/v2/devices/"+ids["app-02"], &other); other.Unfinished == nil || *other.Unfinished != 0 || other.NotWhole != nil || len(other.Updates) != 1 {
		t.Errorf("a device with every package whole: %s", raw)
	}
}
