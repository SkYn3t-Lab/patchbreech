// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package portal

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// A report is another machine's word. What it says about security settings
// and about the inside of containers is kept in the device's record, so the
// portal cuts it to size before it keeps it.
func TestPortalBoundsSettingsAndContainerReadings(t *testing.T) {
	long := strings.Repeat("x", 5000)
	results := make([]model.ComplianceResult, keepMaxResults+40)
	for i := range results {
		results[i] = model.ComplianceResult{ID: long, Group: long, Title: long, Why: long, Status: "made-up",
			Found: long, Fix: long, Reason: long, Refs: make([]string, 40)}
		for k := range results[i].Refs {
			results[i].Refs[k] = long
		}
	}
	results[1].Status = model.ComplianceFailed
	many := func(n int) []model.Package {
		out := make([]model.Package, n)
		for i := range out {
			out[i] = model.Package{Kind: long, Name: long, Version: long}
		}
		return out
	}
	containers := make([]model.InsideContainer, updates.InsideMaxContainers+7)
	for i := range containers {
		containers[i] = model.InsideContainer{Name: long, ID: long, Image: long, ImageID: long, System: long,
			SystemID: long, Version: long, State: model.InsideRead, Note: long}
	}
	containers[0].Packages, containers[0].LeftOut = many(updates.InsideMaxEach+3), -9
	containers[1].State = "made-up"
	for i := 2; i < 8; i++ {
		containers[i].Packages = many(updates.InsideMaxEach)
	}
	r := &model.Report{Compliance: &model.Compliance{Catalog: long, Results: results}, Inside: &model.Inside{Containers: containers, Note: long}}
	boundReadings(r)

	c := r.Compliance
	if len(c.Catalog) != 64 || len(c.Results) != keepMaxResults {
		t.Fatalf("catalog %d long, %d results", len(c.Catalog), len(c.Results))
	}
	x := c.Results[0]
	if len(x.ID) != 120 || len(x.Group) != 64 || len(x.Title) != 300 || len(x.Why) != 600 ||
		len(x.Found) != 600 || len(x.Fix) != 600 || len(x.Reason) != 600 || len(x.Refs) != keepMaxRefs || len(x.Refs[0]) != 64 {
		t.Errorf("a result kept at the sender's lengths: %d %d %d %d %d %d %d, %d refs", len(x.ID), len(x.Group), len(x.Title), len(x.Why), len(x.Found), len(x.Fix), len(x.Reason), len(x.Refs))
	}
	if x.Status != model.ComplianceNotChecked || c.Results[1].Status != model.ComplianceFailed {
		t.Errorf("statuses %q and %q, want a status nobody knows kept as not checked and a known one kept", x.Status, c.Results[1].Status)
	}

	in := r.Inside
	if len(in.Note) != 1000 || len(in.Containers) != updates.InsideMaxContainers {
		t.Fatalf("note %d long, %d containers", len(in.Note), len(in.Containers))
	}
	k := in.Containers[0]
	if len(k.Name) != 255 || len(k.Image) != 255 || len(k.ID) != 128 || len(k.ImageID) != 128 || len(k.System) != 120 ||
		len(k.SystemID) != 32 || len(k.Version) != 64 || len(k.Note) != 1000 {
		t.Errorf("a container kept at the sender's lengths: %d %d %d %d %d %d %d %d", len(k.Name), len(k.Image), len(k.ID), len(k.ImageID), len(k.System), len(k.SystemID), len(k.Version), len(k.Note))
	}
	if len(k.Packages) != updates.InsideMaxEach || k.LeftOut != 3 {
		t.Errorf("one container: %d packages, %d left out, want %d and 3", len(k.Packages), k.LeftOut, updates.InsideMaxEach)
	}
	if s := k.Packages[0]; len(s.Kind) != 32 || len(s.Name) != 255 || len(s.Version) != 255 {
		t.Errorf("a package kept at %d %d %d", len(s.Kind), len(s.Name), len(s.Version))
	}
	if in.Containers[1].State != model.InsideNotRead {
		t.Errorf("a state nobody knows was kept as %q", in.Containers[1].State)
	}
	kept, left := 0, 0
	for _, k := range in.Containers {
		kept, left = kept+len(k.Packages), left+k.LeftOut
	}
	if kept != updates.InsideMaxPackages || left != 3+2*updates.InsideMaxEach {
		t.Errorf("%d packages kept and %d left out, want %d and %d", kept, left, updates.InsideMaxPackages, 3+2*updates.InsideMaxEach)
	}

	// A report that says nothing about either is left saying nothing.
	empty := &model.Report{}
	boundReadings(empty)
	if empty.Compliance != nil || empty.Inside != nil {
		t.Errorf("an empty report came back with %v and %v", empty.Compliance, empty.Inside)
	}
}

func TestPortalKeepsSoftwareBesideTheDevice(t *testing.T) {
	defer logs.Reset()
	dir := t.TempDir()
	p, err := OpenPortal(dir)
	if err != nil {
		t.Fatal(err)
	}
	d := &Device{ID: "aaaaaaaaaaaa", Name: "web-01"}
	r := &model.Report{Asset: &model.Asset{Maker: strings.Repeat("x", 500)}, Software: []model.Package{{Kind: "apt", Name: "curl", Version: "1"}, {Kind: "apt", Name: "tzdata", Version: "2"}}}
	p.keepInventory(d, r)
	if r.Software != nil || d.Packages != 2 || len(r.Asset.Maker) != 120 {
		t.Errorf("after keeping: software %v, packages %d, maker %d long", r.Software, d.Packages, len(r.Asset.Maker))
	}
	if got := p.softwareOf(d.ID); len(got) != 2 || got[0].Name != "curl" {
		t.Errorf("read back %v", got)
	}
	if st, err := os.Stat(filepath.Join(dir, "software", d.ID+".json")); err != nil || runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Errorf("the software file: %v", err)
	}
	// A report from an agent too old to send an inventory keeps the last one.
	d.Report = r
	old := &model.Report{}
	p.keepInventory(d, old)
	if old.Asset == nil || d.Packages != 2 || len(p.softwareOf(d.ID)) != 2 {
		t.Errorf("an old agent's report lost the inventory: %+v, %d", old.Asset, d.Packages)
	}
	// A device's ID is used in a file name, so nothing else is accepted as one.
	for _, id := range []string{"../portal", "aaaa", "AAAAAAAAAAAA", "aaaaaaaaaaaa/..", ""} {
		if p.softwareOf(id) != nil {
			t.Errorf("%q was read as a device", id)
		}
	}
}
