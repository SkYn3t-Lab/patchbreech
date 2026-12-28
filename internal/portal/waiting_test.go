// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// A run that waits to be collected says when its device last asked for
// work: never, a moment ago, or long enough ago that something else is
// going on, which the page then names.
func TestAWaitingRunSaysWhenItsDeviceLastAsked(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	admin := s.signIn(url.Values{"with": {"token"}, "token": {s.adminToken}})
	asked := func(ago time.Duration) {
		s.p.mu.Lock()
		d := s.p.devices[s.device]
		d.LastPoll = time.Time{}
		if ago >= 0 {
			d.LastPoll = time.Now().Add(-ago)
		}
		s.p.savePolled(d)
		s.p.done()
	}
	j := &Job{Title: "Check it", Devices: []string{s.device}, When: "now", Reboot: "never", Enabled: true, Select: model.Selection{Mode: "none"}, Pre: []model.Action{{Kind: "refresh"}}}
	if err := s.p.SaveJob("administrator", j); err != nil {
		t.Fatal(err)
	}
	page := func() string {
		code, body := admin.get("/jobs/" + j.ID)
		if code != 200 {
			t.Fatalf("the job's page: %d", code)
		}
		return body
	}
	asked(-1)
	if p := page(); !strings.Contains(p, "This device has never asked for work") {
		t.Errorf("for a device that never asked, the page does not say so")
	}
	asked(10 * time.Second)
	if p := page(); !strings.Contains(p, "It last asked for work just now, and asks every half minute or so.") || strings.Contains(p, "see whether its agent is running") {
		t.Errorf("for a device that asked ten seconds ago, the page says something else")
	}
	asked(7 * time.Minute)
	if p := page(); !strings.Contains(p, "It last asked for work 7 minutes ago. A device asks every half minute or so, and not while it scans itself") || !strings.Contains(p, "see whether its agent is running") {
		t.Errorf("for a device that asked seven minutes ago, the page does not say what that may mean")
	}
}
