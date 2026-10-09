// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// The Dashboard page counts the devices that report by the tags of one
// group, and each count leads to the devices it counts.
func TestTheDashboardCountsByAGroupOfTags(t *testing.T) {
	defer logReset()
	s := newSite(t)
	for _, name := range []string{"site:berlin", "site:paris", "site:empty", "ring:canary", "production"} {
		if err := s.p.SaveTag("test", Tag{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	// Six devices report: four in Berlin with one update each, one of them
	// a security fix; two in Paris with three updates each. One more is
	// tagged Berlin and has never reported.
	device := func(name string, updates int, security bool, tags ...string) {
		t.Helper()
		tok, _ := s.p.NewEnrollToken()
		id, secret, err := s.p.Enroll(tok, name)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.p.SetDeviceTags("test", id, tags); err != nil {
			t.Fatal(err)
		}
		if updates < 0 {
			return
		}
		var list []string
		for i := 0; i < updates; i++ {
			list = append(list, fmt.Sprintf(`{"provider":"apt","name":"pkg-%d","current":"1","target":"2","security":%v}`, i, security && i == 0))
		}
		body := `{"hostname":"` + name + `","os":"linux","arch":"amd64","agent":"0.39.0","interval":3600,"providers":["apt"],"updates":[` + strings.Join(list, ",") + `]}`
		req, _ := http.NewRequest("POST", s.srv.URL+"/api/v1/report", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+id+"."+secret)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("the report of %s: %v %v", name, resp, err)
		}
		resp.Body.Close()
	}
	for i := 0; i < 4; i++ {
		device(fmt.Sprintf("ber-%d", i), 1, i == 0, "site:berlin", "production")
	}
	device("par-0", 3, false, "site:paris", "ring:canary")
	device("par-1", 3, false, "site:paris")
	device("ber-silent", -1, false, "site:berlin")

	admin := s.account("the-admin", "admin")
	_, page := admin.get("/dashboard")
	// The first group by name is ring.
	if !strings.Contains(page, `The tags of the group ring <span class="count">1</span>`) || !strings.Contains(page, `<a class="chip on" href="/dashboard?by=ring&amp;days=30#by-tag" aria-current="true">ring</a>`) || !strings.Contains(page, `<a class="chip" href="/dashboard?by=site&amp;days=30#by-tag">site</a>`) {
		t.Error("the Dashboard page does not count by the first group there is, or does not offer the other")
	}
	_, page = admin.get("/dashboard?by=site")
	paris := `<a href="/?tag=site%3aparis">site:paris</a></td><td data-label="Devices">2</td><td data-label="With a security fix pending">0</td><td data-label="Updates pending">6</td>`
	berlin := `<a href="/?tag=site%3aberlin">site:berlin</a></td><td data-label="Devices">4</td><td data-label="With a security fix pending"><span class="label danger">1</span></td><td data-label="Updates pending">4</td>`
	if !strings.Contains(page, paris) || !strings.Contains(page, berlin) {
		at := strings.Index(page, "The tags of the group")
		t.Errorf("the counts by site are not 2 devices with 6 updates in Paris and 4 with 4, one of them a security fix, in Berlin: %s", clip(page[max(at, 0):], 1600))
	}
	if strings.Index(page, "site:paris") > strings.Index(page, "site:berlin") {
		t.Error("the tag with the most pending is not first")
	}
	if strings.Contains(page, "site:empty") || !strings.Contains(page, `The tags of the group site <span class="count">2</span>`) {
		t.Error("a tag no reporting device carries is counted")
	}
	if _, page := admin.get("/dashboard?by=no-such-group"); !strings.Contains(page, "No device that reports carries a tag in the group no-such-group, and none did in these 30 days.") {
		t.Error("a group that is not one is not said to be empty")
	}
	if _, devices := admin.get("/?tag=site:paris"); strings.Count(devices, `<td class="name"><a href="/devices/`) != 2 {
		t.Error("the count of a tag does not lead to the devices it counts")
	}
	if !strings.Contains(page, `<a href="/?q=linux">linux</a>`) {
		t.Error("the count of a system does not lead to its devices")
	}

	// A portal with no tag in any group shows no such table.
	plain := newSite(t)
	if _, page := plain.account("the-admin", "admin").get("/dashboard"); strings.Contains(page, "The tags of the group") || !strings.Contains(page, "No tag belongs to a group yet.") {
		t.Error("a portal without a tag in any group counts by one")
	}
}
