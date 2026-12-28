// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

func TestWhatAContainerWouldGetInPlace(t *testing.T) {
	looks := map[string]imageLook{
		"sha256:a": {found: []model.Update{
			{Provider: "apk", Name: "busybox", Current: "1.36.1-r28", Target: "1.36.1-r29", Security: true, CVEs: []string{"CVE-2024-0002"}, Severity: "low"},
			{Provider: "apk", Name: "musl", Current: "1.2.5-r0", Target: "1.2.5-r9", CVEs: []string{"CVE-2024-0001"}, Severity: "important"},
			{Provider: "npm", Name: "left-pad", Current: "1", Target: "2"}}},
		"sha256:n": {found: []model.Update{{Provider: "npm", Name: "left-pad", Current: "1", Target: "2"}}},
	}
	in := lookInside()
	in.Containers = append(in.Containers, model.InsideContainer{Name: "node", ID: "c4", ImageID: "sha256:n", State: model.InsideRead})
	got := inPlaceOf(in, looks)
	want := []model.Update{
		// The first has musl at the new version already.
		{Provider: model.InsideKind, Name: "web", Current: "web:1", Target: "1 newer package in place", Security: true, CVEs: []string{"CVE-2024-0002"}, Severity: "low"},
		{Provider: model.InsideKind, Name: "web2", Current: "web:1", Target: "2 newer packages in place", Security: true, CVEs: []string{"CVE-2024-0001", "CVE-2024-0002"}, Severity: "important"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	// Nobody gets it without having asked for it by its kind.
	if chosen, _, _ := (model.Selection{Mode: "all"}).Pick(got); len(chosen) != 0 {
		t.Errorf("everything pending takes along %+v", chosen)
	}
	if why := (model.Selection{Mode: "all"}).Unnamed(got[0]); !strings.Contains(why, "names the kind container-packages") {
		t.Errorf("it says %q", why)
	}
	if chosen, _, _ := (model.Selection{Mode: "all", Providers: []string{model.InsideKind}}).Pick(got); len(chosen) != 2 {
		t.Errorf("a job that names the kind takes %+v", chosen)
	}
}

func TestAPatchIsRememberedAndItsLossSaid(t *testing.T) {
	k := &inPlaceKept{File: filepath.Join(t.TempDir(), "agent.json.inside")}
	at := time.Date(2026, 12, 24, 1, 2, 3, 0, time.UTC)
	k.note("web", patchMade{"c1", "sha256:a", at, 3})
	seen := func(id, image string) model.InsideContainer {
		in := &model.Inside{Containers: []model.InsideContainer{{Name: "web", ID: id, ImageID: image}, {Name: "other", ID: "c9", ImageID: "sha256:a"}}}
		k.mark(in)
		if o := in.Containers[1]; !o.PatchedAt.IsZero() || !o.PatchLostAt.IsZero() {
			t.Errorf("another container is marked: %+v", o)
		}
		return in.Containers[0]
	}
	if c := seen("c1", "sha256:a"); !c.PatchedAt.Equal(at) || !c.PatchLostAt.IsZero() {
		t.Errorf("as it was left: %+v", c)
	}
	if c := seen("c2", "sha256:a"); !c.PatchedAt.IsZero() || !c.PatchLostAt.Equal(at) {
		t.Errorf("made again from the same image: %+v", c)
	}
	if c := seen("c3", "sha256:b"); !c.PatchedAt.IsZero() || !c.PatchLostAt.IsZero() {
		t.Errorf("made again from a newer image: %+v", c)
	}
	if c := seen("c4", "sha256:a"); !c.PatchLostAt.IsZero() {
		t.Errorf("a newer image did not end it: %+v", c)
	}
}
