// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"reflect"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// apk lists every version of a package that is newer than the installed
// one and in a repository it may come from, so a machine with two releases'
// repositories is shown one package several times. The highest is the one
// an upgrade installs, and the one a report keeps, wherever it stands in
// the list.
func TestApkListsEveryNewerVersionAndTheHighestIsKept(t *testing.T) {
	defer logs.Reset()
	if err := logs.Setup("portal", "warn", t.TempDir(), 90); err != nil {
		t.Fatal(err)
	}
	found := parseApk("busybox-1.36.1-r29 x86_64 {busybox} (GPL-2.0-only) [upgradable from: busybox-1.36.1-r2]\n" +
		"busybox-1.37.0-r12 x86_64 {busybox} (GPL-2.0-only) [upgradable from: busybox-1.36.1-r2]\n" +
		"busybox-1.36.1-r5 x86_64 {busybox} (GPL-2.0-only) [upgradable from: busybox-1.36.1-r2]\n" +
		"zlib-1.3.1-r1 x86_64 {zlib} (Zlib) [upgradable from: zlib-1.3.1-r0]\n")
	if len(found) != 4 {
		t.Fatalf("apk's list is read as %d updates: %+v", len(found), found)
	}
	want := []model.Update{
		{Provider: "apk", Name: "busybox", Current: "1.36.1-r2", Target: "1.37.0-r12"},
		{Provider: "apk", Name: "zlib", Current: "1.3.1-r0", Target: "1.3.1-r1"},
	}
	if got := OnceEach("edge-01", found); !reflect.DeepEqual(got, want) {
		t.Errorf("the report is kept as %+v, want %+v", got, want)
	}
}

// zypper names an update without its architecture, so a package installed
// for two architectures is listed twice under one name, at one new
// version. A report keeps it once.
func TestZypperListsOneNameForTwoArchitecturesAndOneIsKept(t *testing.T) {
	defer logs.Reset()
	if err := logs.Setup("portal", "warn", t.TempDir(), 90); err != nil {
		t.Fatal(err)
	}
	found, err := parseZypper(`<?xml version='1.0'?><stream><update-status version="0.6"><update-list>` +
		`<update name="libfoo1" edition="2.4-150600.3.1" arch="x86_64" kind="package" edition-old="2.3-150600.1.1"/>` +
		`<update name="libfoo1" edition="2.4-150600.3.1" arch="i586" kind="package" edition-old="2.3-150600.1.1"/>` +
		`<update name="zlib" edition="1.2.13-2" arch="x86_64" kind="package" edition-old="1.2.13-1"/>` +
		`</update-list></update-status></stream>`)
	if err != nil || len(found) != 3 {
		t.Fatalf("zypper's list is read as %d updates, %v", len(found), err)
	}
	want := []model.Update{
		{Provider: "zypper", Name: "libfoo1", Current: "2.3-150600.1.1", Target: "2.4-150600.3.1"},
		{Provider: "zypper", Name: "zlib", Current: "1.2.13-1", Target: "1.2.13-2"},
	}
	if got := OnceEach("app-01", found); !reflect.DeepEqual(got, want) {
		t.Errorf("the report is kept as %+v, want %+v", got, want)
	}
}
