// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"net/url"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

func TestTheReadyProgramsOnThePage(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	admin := s.account("the-admin", "admin")
	_, page := admin.get("/vendor-releases")
	for _, r := range updates.ReadyPrograms {
		if !strings.Contains(page, `href="/vendor-releases?ready=`+strings.ReplaceAll(url.QueryEscape(r.Name), "+", "%20")+`"`) {
			t.Errorf("the page does not lead to %s", r.Name)
		}
	}
	_, page = admin.get("/vendor-releases?ready=GitHub%20CLI")
	for _, want := range []string{`value="/usr/local/bin/gh"`, `value="cli/cli"`, `value="gh_{version}_checksums.txt"`, `name="id" value=""`} {
		if !strings.Contains(page, want) {
			t.Errorf("the form does not begin with %s", want)
		}
	}
	if _, page = admin.get("/vendor-releases?ready=nothing"); !strings.Contains(page, "New program") {
		t.Error("a name that is not there spoils the page")
	}
}
