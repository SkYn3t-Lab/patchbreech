// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

func TestParseInventory(t *testing.T) {
	out := "maker\tDell Inc.\n" +
		"model\tExample Desktop 100\n" +
		"serial\tABC1234\n" +
		"firmware\t1.31.0 02/14/2026\n" +
		"system\tUbuntu 24.04.5 LTS\n" +
		"systemid\tUbuntu\n" +
		"version\t24.04\n" +
		"cpu\t13th Gen Intel(R)   Core(TM) i5-13500T\n" +
		"cores\t20\n" +
		"memkb\t16303828\n" +
		"booted\t1791300000\n" +
		"disksectors\tnvme0n1 1000215216\n" +
		"disksectors\tsda 7814037168\n" +
		"virtual\tnone\n" +
		"net\teth0 00:00:5e:00:53:10 192.0.2.17/24 2001:db8::17/64 \n" +
		"net\twg0  \n" +
		"kernel\tLinux 6.8.0-137-generic\n" +
		"pkg\tapt\tcurl\t8.5.0-2ubuntu10.7\n" +
		"pkg\tapt\tcurl\t8.5.0-2ubuntu10.7\n" +
		"pkg\tsnap\tsnapd\t2.77.1\n" +
		"pkg\tapt\t\t1.0\n" +
		"pkg\twindows\tSome Program\t\n" +
		"nonsense line\n"
	a, software := parseInventory(out)
	if a.Maker != "Dell Inc." || a.Model != "Example Desktop 100" || a.Serial != "ABC1234" || a.System != "Ubuntu 24.04.5 LTS" || a.SystemID != "ubuntu" || a.Version != "24.04" {
		t.Errorf("the asset is %+v", a)
	}
	if a.CPU != "13th Gen Intel(R) Core(TM) i5-13500T" || a.Cores != 20 || a.MemoryMB != 15921 || a.Virtual != "" || a.Booted.IsZero() {
		t.Errorf("the processor, memory or start are %q %d %d %q %v", a.CPU, a.Cores, a.MemoryMB, a.Virtual, a.Booted)
	}
	if len(a.Disks) != 2 || a.Disks[0] != (model.Disk{Name: "nvme0n1", GB: 477}) || a.Disks[1] != (model.Disk{Name: "sda", GB: 3726}) {
		t.Errorf("the disks are %+v", a.Disks)
	}
	if len(a.Nets) != 2 || a.Nets[0].MAC != "00:00:5e:00:53:10" || strings.Join(a.Nets[0].Addrs, " ") != "192.0.2.17/24 2001:db8::17/64" || a.Nets[1].Name != "wg0" || a.Nets[1].MAC != "" {
		t.Errorf("the interfaces are %+v", a.Nets)
	}
	if len(software) != 3 || software[0] != (model.Package{Kind: "apt", Name: "curl", Version: "8.5.0-2ubuntu10.7"}) || software[1] != (model.Package{Kind: "snap", Name: "snapd", Version: "2.77.1"}) || software[2] != (model.Package{Kind: "windows", Name: "Some Program", Version: ""}) {
		t.Errorf("the software is %+v", software)
	}

	// A guest is known by its maker even when nothing says so outright, and
	// what firmware puts where it has nothing to say is dropped.
	b, _ := parseInventory("maker\tVMware, Inc.\nmodel\tVMware20,1\nserial\tTo Be Filled By O.E.M.\nmembytes\t4294967296\ndiskbytes\tada0 21474836480\n")
	if b.Virtual != "VMware" || b.Serial != "" || b.MemoryMB != 4096 || len(b.Disks) != 1 || b.Disks[0].GB != 20 {
		t.Errorf("the guest is %+v", b)
	}
}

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
	containers := make([]model.InsideContainer, insideMaxContainers+7)
	for i := range containers {
		containers[i] = model.InsideContainer{Name: long, ID: long, Image: long, ImageID: long, System: long,
			SystemID: long, Version: long, State: model.InsideRead, Note: long}
	}
	containers[0].Packages, containers[0].LeftOut = many(insideMaxEach+3), -9
	containers[1].State = "made-up"
	for i := 2; i < 8; i++ {
		containers[i].Packages = many(insideMaxEach)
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
	if len(in.Note) != 1000 || len(in.Containers) != insideMaxContainers {
		t.Fatalf("note %d long, %d containers", len(in.Note), len(in.Containers))
	}
	k := in.Containers[0]
	if len(k.Name) != 255 || len(k.Image) != 255 || len(k.ID) != 128 || len(k.ImageID) != 128 || len(k.System) != 120 ||
		len(k.SystemID) != 32 || len(k.Version) != 64 || len(k.Note) != 1000 {
		t.Errorf("a container kept at the sender's lengths: %d %d %d %d %d %d %d %d", len(k.Name), len(k.Image), len(k.ID), len(k.ImageID), len(k.System), len(k.SystemID), len(k.Version), len(k.Note))
	}
	if len(k.Packages) != insideMaxEach || k.LeftOut != 3 {
		t.Errorf("one container: %d packages, %d left out, want %d and 3", len(k.Packages), k.LeftOut, insideMaxEach)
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
	if kept != insideMaxPackages || left != 3+2*insideMaxEach {
		t.Errorf("%d packages kept and %d left out, want %d and %d", kept, left, insideMaxPackages, 3+2*insideMaxEach)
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
	if st, err := os.Stat(filepath.Join(dir, "software", d.ID+".json")); err != nil || st.Mode().Perm() != 0o600 {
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
