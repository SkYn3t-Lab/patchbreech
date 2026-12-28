// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"strings"
	"testing"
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
