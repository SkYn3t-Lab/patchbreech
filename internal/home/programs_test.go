// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package home

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

func quilt(t *testing.T, r model.Report) map[string]Program {
	t.Helper()
	h, err := Open(filepath.Join(t.TempDir(), "home.json"), computer(), time.Now)
	if err != nil {
		t.Fatal(err)
	}
	h.report = &r
	out, seen := map[string]Program{}, map[string]int{}
	for _, p := range h.Programs() {
		out[p.Name] = p
		for _, u := range p.Updates {
			seen[u]++
		}
	}
	for _, u := range r.Updates {
		if seen[keyOf(u)] != 1 {
			t.Errorf("%s is on %d patches", keyOf(u), seen[keyOf(u)])
		}
	}
	return out
}

// The Store's applications go by the names people know, an update of one is on
// its patch whether the Store or winget brings it, and a codec no menu lists is
// a part of the system.
func TestTheStoresApplications(t *testing.T) {
	got := quilt(t, model.Report{
		OS: "windows", Asset: &model.Asset{System: "Microsoft Windows 11 Pro"},
		Software: []model.Package{
			{Kind: "msstore", Name: "Example.PhotoEditor", App: "Example Photos", Version: "1.0"},
			{Kind: "msstore", Name: "MSTeams", App: "Microsoft Teams", Version: "26.1"},
			{Kind: "msstore", Name: "Example.VideoCodec", Version: "1.2"},
		},
		Updates: []model.Update{
			{Provider: "msstore", Name: "Example.PhotoEditor", Current: "1.0", Target: "2.0"},
			{Provider: "winget", Name: "Microsoft.Teams", Current: "26.1", Target: "26.2"},
		},
	})
	if len(got) != 3 {
		t.Errorf("there are %d patches, want the system and two applications", len(got))
	}
	for _, name := range []string{"Example Photos", "Microsoft Teams"} {
		if p := got[name]; p.Kind != store || len(p.Updates) != 1 {
			t.Errorf("%s is %+v", name, p)
		}
	}
	if parts := got["Windows 11 Pro"].Parts; len(parts) != 1 || !strings.Contains(parts[0], "Example.VideoCodec") {
		t.Errorf("the system has the parts %v", parts)
	}
}

func TestTheProgramsOfAWindowsComputer(t *testing.T) {
	got := quilt(t, model.Report{
		OS: "windows", Asset: &model.Asset{System: "Microsoft Windows 11 Pro", Version: "25H2"},
		Software: []model.Package{
			{Kind: "windows", Name: "PowerShell 7.6.11.0-x64", Version: "7.6.11.0", ID: "Microsoft.PowerShell"},
			{Kind: "windows", Name: "Google Chrome", Version: "159.0", ID: "Google.Chrome"},
			{Kind: "windows", Name: "Microsoft Visual C++ 2015-2022 Redistributable (x64) - 14.36.32532", Version: "14.36.32532.0", ID: "Microsoft.VCRedist.2015+.x64"},
			{Kind: "windows", Name: "Microsoft Windows Desktop Runtime - 8.0.34 (x64)", Version: "8.0.34", ID: "Microsoft.DotNet.DesktopRuntime.8"},
			{Kind: "windows", Name: "Microsoft Edge WebView2 Runtime", Version: "159.0"},
			{Kind: "windows", Name: "Example Scanner", Version: "2.1", NoSource: true},
			{Kind: "windows", Name: "Dell Command | Update for Windows Universal", Version: "5.7.2", ID: "Dell.CommandUpdate.Universal"},
		},
		Updates: []model.Update{
			{Provider: "windows-update", Name: "2026-12 Security Update (KB5143580)", Target: "KB5143580", Security: true},
			{Provider: "winget", Name: "Microsoft.PowerShell", Current: "7.6.11.0", Target: "7.7.1.0"},
			{Provider: "winget", Name: "Microsoft.VCRedist.2015+.x64", Current: "14.36", Target: "14.52"},
			{Provider: "winget", Name: "Microsoft.WindowsAppRuntime.1.6", Current: "1.6.7", Target: "1.6.9"},
			{Provider: "msstore", Name: "Example.PhotoEditor", Current: "1.0", Target: "2.0"},
			{Provider: model.DellKind, Name: "Dell Inspiron System BIOS", Target: "4FD1P"},
		},
	})
	for name, want := range map[string]struct {
		kind    string
		area    int
		updates int
		way     string
	}{
		"Windows 11 Pro":            {system, 8, 1, ""},
		"PowerShell":                {local, 1, 1, Automatic},
		"Google Chrome":             {network, 4, 0, Automatic},
		"Visual C++ runtimes":       {group, 2, 1, ""},
		".NET runtimes":             {group, 2, 0, ""},
		"Windows components":        {group, 2, 1, ""},
		"Example Scanner":           {unknown, 1, 0, ""},
		"Photo Editor":              {store, 1, 1, Automatic},
		"Dell Inspiron System BIOS": {driver, 4, 1, Manual},
		"Dell Command | Update":     {local, 1, 0, Automatic},
	} {
		p, there := got[name]
		if !there || p.Kind != want.kind || p.Area != want.area || len(p.Updates) != want.updates || p.Way != want.way {
			t.Errorf("%s: there %v, %+v, want %+v", name, there, p, want)
		}
	}
	if len(got) != 10 {
		t.Errorf("%d patches: %+v", len(got), got)
	}
	if p := got["PowerShell"]; p.Maker != "Microsoft" || p.Version != "7.6.11.0" {
		t.Errorf("PowerShell: %+v", p)
	}
}

// What Chocolatey and Scoop installed was picked by a person, so each is a
// patch of its own, with or without an update; the parts a package brings
// along are not.
func TestTheProgramsOfChocolateyAndScoop(t *testing.T) {
	got := quilt(t, model.Report{
		OS: "windows", Asset: &model.Asset{System: "Microsoft Windows 11 Pro", Version: "25H2"},
		Software: []model.Package{
			{Kind: "chocolatey", Name: "chocolatey", Version: "2.8.0"},
			{Kind: "chocolatey", Name: "chocolatey-core.extension", Version: "1.4.0"},
			{Kind: "chocolatey", Name: "example-tool", Version: "1.0"},
			{Kind: "chocolatey", Name: "example-tool.install", Version: "1.0"},
			{Kind: "scoop", Name: `jq (installed for host1\person)`, Version: "1.8.1"},
			{Kind: "scoop", Name: `ripgrep (installed for host1\person)`, Version: "15.0"},
		},
		Updates: []model.Update{{Provider: "scoop", Name: "jq", Current: "1.8.1", Target: "1.8.2"}},
	})
	for name, updates := range map[string]int{"Windows 11 Pro": 0, "example-tool": 0, "jq": 1, "ripgrep": 0} {
		if p, there := got[name]; !there || len(p.Updates) != updates {
			t.Errorf("%s: there %v, %+v, want %d updates", name, there, p, updates)
		}
	}
	if len(got) != 4 {
		t.Errorf("%d patches: %+v", len(got), got)
	}
}

// A Linux system is thousands of packages: one patch, and those a person
// would name.
// The base system of FreeBSD 15 is packages, and none of them is a program
// somebody would uninstall.
func TestTheProgramsOfAFreeBSDComputer(t *testing.T) {
	got := quilt(t, model.Report{OS: "freebsd",
		Software: []model.Package{
			{Kind: "pkg", Name: "FreeBSD-openssl", Version: "15.1p7"},
			{Kind: "pkg", Name: "xf86-video-vmware", Version: "13.4.0"},
			{Kind: "pkg", Name: "curl", Version: "8.22.0"},
			{Kind: "file", Name: "/usr/local/bin/patchbreech", Version: "changed 2026-12-30"},
		},
		Updates: []model.Update{{Provider: "pkg", Name: "FreeBSD-openssl", Current: "15.1p7", Target: "15.1p8"}},
	})
	if len(got) != 2 || len(got["freebsd"].Parts) != 2 || len(got["freebsd"].Updates) != 1 || got["curl"].Kind != network {
		t.Errorf("got %+v", got)
	}
}

func TestTheProgramsOfALinuxComputer(t *testing.T) {
	r := model.Report{OS: "linux", Asset: &model.Asset{System: "Ubuntu 26.04 LTS"}}
	for i := range 2000 {
		r.Software = append(r.Software, model.Package{Kind: "apt", Name: fmt.Sprintf("libexample%d", i), Version: "1"})
	}
	r.Software = append(r.Software, model.Package{Kind: "apt", Name: "firefox", Version: "146"}, model.Package{Kind: "snap", Name: "example-notes", Version: "3"})
	r.Updates = []model.Update{{Provider: "apt", Name: "libexample7", Target: "2"}, {Provider: "apt", Name: "firefox", Target: "147"}}
	got := quilt(t, r)
	if s := got["Ubuntu 26.04 LTS"]; len(got) != 3 || len(s.Parts) != 2000 || !slices.Equal(s.Updates, []string{"apt|libexample7"}) {
		t.Errorf("%d patches, the system has %d parts and %v", len(got), len(s.Parts), s.Updates)
	}
	if f := got["firefox"]; f.Kind != network || f.Area != 4 || len(f.Updates) != 1 {
		t.Errorf("firefox: %+v", f)
	}
	if n := got["example-notes"]; n.Kind != store {
		t.Errorf("a snap: %+v", n)
	}
}

func TestTitles(t *testing.T) {
	parts := Program{Name: "Visual C++ runtimes", Kind: group, titles: map[string]string{"winget|Example.Runtime.x64": "Example Runtime (x64)"}}
	for _, c := range []struct {
		p    Program
		u    model.Update
		want string
	}{
		{Program{Name: "PowerShell", Kind: local}, model.Update{Provider: "winget", Name: "Microsoft.PowerShell"}, "PowerShell"},
		{parts, model.Update{Provider: "winget", Name: "Example.Runtime.x64"}, "Example Runtime (x64)"},
		{parts, model.Update{Provider: "winget", Name: "Example.OtherRuntime"}, "Other Runtime"},
		{Program{Kind: system}, model.Update{Provider: "windows-update", Name: "Security Intelligence Update for Microsoft Defender Antivirus - KB2267602 (Version 1.467.173.0) - Current Channel (Broad)"}, "Security Intelligence Update for Microsoft Defender Antivirus - KB2267602"},
	} {
		if got := c.p.title(c.u); got != c.want {
			t.Errorf("%s: %q, want %q", c.u.Name, got, c.want)
		}
	}
}

func TestSpoken(t *testing.T) {
	for id, want := range map[string][2]string{
		"Microsoft.WindowsAppRuntime.1.6": {"Microsoft", "Windows App Runtime 1.6"},
		"Git.Git":                         {"Git", "Git"},
		"firefox":                         {"", "firefox"},
		"Dell Inspiron System BIOS":       {"", "Dell Inspiron System BIOS"},
		// Labels of macOS's own updates, as softwareupdate gave them.
		"Safari27.3.1SequoiaAuto-27.3.1": {"", "Safari 27.3.1"},
		"macOS Sequoia 15.8.5-24H350":    {"", "macOS Sequoia 15.8.5-24H350"},
		"cask/firefox":                   {"", "firefox"},
	} {
		if maker, name := spoken(id); maker != want[0] || name != want[1] {
			t.Errorf("%s: %q %q", id, maker, name)
		}
	}
}

func TestCalled(t *testing.T) {
	for name, want := range map[string]string{"Mozilla Firefox (x64 en-US)": "Mozilla Firefox", "Notepad++ (64-bit x64)": "Notepad++", "7-Zip 26.02 (x64)": "7-Zip",
		"Example (Beta)": "Example (Beta)", "Example (x64 de)": "Example", "x64": "x64"} {
		if got := called(name); got != want {
			t.Errorf("%s is called %q, want %q", name, got, want)
		}
	}
}
