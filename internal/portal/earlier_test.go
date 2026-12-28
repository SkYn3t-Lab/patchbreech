// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"net/http"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/environ"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// What was typed, sent or stored under the spelling used until 0.55.0 is
// still understood: an agent of that time enrolls, a role saved then
// keeps what it gave, and a run canceled then is read as canceled.
func TestTheEarlierSpellingIsStillRead(t *testing.T) {
	defer logs.Reset()
	for now, was := range map[string]string{"enroll-file": "enrol-file", "enroll": "enrol", "ENROLL_FILE": "ENROL_FILE", "ENROLL_TOKEN": "ENROL_TOKEN",
		"enrollment": "enrolment", "canceled": "cancelled", "portal": "portal"} {
		if got := environ.Earlier(now); got != was {
			t.Errorf("%q was spelled %q, and earlier says %q", now, was, got)
		}
	}
	if stateNow("cancelled") != "canceled" || stateNow("canceled") != "canceled" || stateNow("done") != "done" {
		t.Error("a run's state as it was stored is not read as it is called now")
	}

	// A role saved before the change gives the area under its old name.
	old := Role{Name: "helper", Grants: map[string]string{"enrolment": levelWrite, areaDevices: levelRead}}
	if got := roleLevel(old, areaEnrollment); got != levelWrite {
		t.Errorf("a role saved with the earlier name of the area gives %q there, want %q", got, levelWrite)
	}
	if got := roleLevel(Role{Name: "new", Grants: map[string]string{areaEnrollment: levelWrite}}, areaEnrollment); got != levelWrite {
		t.Errorf("a role saved with the name of today gives %q there, want %q", got, levelWrite)
	}

	// An agent of that time enrolls at the address as it was spelled then.
	s := newSite(t)
	for _, path := range []string{"/api/v1/enroll", "/api/v1/enrol"} {
		tok, _ := s.p.NewEnrollToken()
		resp, err := http.Post(s.srv.URL+path, "application/json", strings.NewReader(`{"token":"`+tok+`","hostname":"old-agent"}`))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("an agent that enrolls at %s is answered %d", path, resp.StatusCode)
		}
	}
}
