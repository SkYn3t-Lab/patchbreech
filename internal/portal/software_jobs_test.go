// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"net/url"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// A job made with the form's software box becomes one step for each name,
// needs the permission to install, and waits for a second person like any
// other job on as many devices.
func TestAJobOnNamedSoftware(t *testing.T) {
	s := newSite(t)
	s.set("approve_from", "1")
	j := &Job{Title: "t", Devices: []string{s.device}, When: "now", Reboot: "never", Enabled: true, Select: model.Selection{Mode: "none"},
		Pre: softwareFromForm("uninstall", "apt", "curl\r\n nginx \n\n")}
	if need := jobDoes(j); len(need) != 1 || need[0] != (keyNeed{areaInstall, levelWrite}) {
		t.Errorf("needs %v", need)
	}
	if err := s.p.SaveJob("ann", j); err != nil {
		t.Fatal(err)
	}
	if runs, waits := s.how(j.ID); runs != 0 || !waits {
		t.Errorf("%d runs, waiting %v", runs, waits)
	}
	steps := j.steps(nil)
	if len(steps) != 2 || steps[1].Kind != "uninstall" || steps[1].Package != "nginx" || steps[1].Source != "apt" || steps[1].Name != "Uninstall nginx" {
		t.Errorf("steps %+v", steps)
	}
	if got := j.SoftwareLines(); got != "curl\nnginx" {
		t.Errorf("the form is filled with %q", got)
	}

	for _, c := range []struct{ do, source, lines, want string }{
		{"", "apt", "curl", "choose what to do"},
		{"uninstall", "apt", "curl=1.0", "takes no version"},
		{"install", "nowhere", "curl", "software comes from"},
		{"install", "apt", "-y", "name the software"},
		{"install", "apt", strings.Repeat("a\n", softwareMost+1), "at most"},
	} {
		bad := &Job{Title: "t", Devices: []string{s.device}, When: "now", Select: model.Selection{Mode: "none"}, Pre: softwareFromForm(c.do, c.source, c.lines)}
		if err := bad.fits(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q %q %q: %v, want %q", c.do, c.source, c.lines, err, c.want)
		}
	}
}

// Uninstall on the Software page opens the job form, filled in, and saves
// nothing.
func TestTheSoftwarePageOpensTheJobForm(t *testing.T) {
	s := newSite(t)
	admin := s.signIn(url.Values{"with": {"token"}, "token": {s.adminToken}})
	before, _, _, _, _ := s.p.snapshot()
	code, page := admin.post("/software/job", url.Values{"do": {"uninstall"}, "source": {"apt"}, "name": {"curl"}, "device": {s.device}})
	if code != 200 || !strings.Contains(page, `>curl</textarea>`) || !strings.Contains(page, `value="uninstall" selected`) {
		t.Errorf("%d %s", code, page)
	}
	if after, _, _, _, _ := s.p.snapshot(); len(after) != len(before) {
		t.Error("a job was saved")
	}
}
