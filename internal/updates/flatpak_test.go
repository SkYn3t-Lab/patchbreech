// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// flatpakMachine answers as flatpak does when asked for an ID, an
// architecture, a branch, a version and a build, with tabs between, and
// notes what it was asked.
type flatpakMachine struct {
	pending, installed string
	ran                []string
}

func (m *flatpakMachine) Run(_ context.Context, name string, args ...string) (string, error) {
	line := name + " " + strings.Join(args, " ")
	m.ran = append(m.ran, line)
	switch {
	case strings.HasPrefix(line, "flatpak remote-ls"):
		return m.pending, nil
	case strings.HasPrefix(line, "flatpak list"):
		return m.installed, nil
	}
	return "", nil
}

const (
	flatpakAsksPending   = "flatpak remote-ls --system --updates --all --columns=application,arch,branch,version,commit"
	flatpakAsksInstalled = "flatpak list --system --all --columns=application,arch,branch,version,active"
)

// A scan asks flatpak for everything that is installed, the extensions of
// a runtime among it: flatpak updates those too, and leaves them out of
// its lists unless asked for all. A flatpak with no version is known by
// its build. One that is the only one installed under its ID goes by the
// ID alone, is matched to its installed package by that name, and is
// installed by its exact architecture and branch.
func TestFlatpakScansEverythingInstalled(t *testing.T) {
	m := &flatpakMachine{
		pending: "org.freedesktop.Platform.ffmpeg-full\tx86_64\t23.08\t\tb9c44178a07e\n" +
			"org.gnome.Calculator\tx86_64\tstable\t47.1\t0123456789ab\n",
		installed: "org.freedesktop.Platform.ffmpeg-full\tx86_64\t23.08\t\tbd53ea8d6230\n" +
			"org.gnome.Calculator\tx86_64\tstable\t47.0\tfedcba987654\n" +
			"org.gnome.Platform\tx86_64\t47\t\t111111111111\n",
	}
	p := flatpakProvider{m}
	found, err := p.Scan(context.Background())
	if err != nil || len(found) != 2 {
		t.Fatalf("%d updates, %v: %+v", len(found), err, found)
	}
	if want := []string{flatpakAsksPending, flatpakAsksInstalled}; !reflect.DeepEqual(m.ran, want) {
		t.Errorf("a scan asked\n%q, want\n%q", m.ran, want)
	}
	if u := found[0]; u.Name != "org.freedesktop.Platform.ffmpeg-full" || u.Current != "bd53ea8d6230" || u.Target != "b9c44178a07e" {
		t.Errorf("an extension of a runtime: %+v", u)
	}
	if u := found[1]; u.Name != "org.gnome.Calculator" || u.Current != "47.0" || u.Target != "47.1" {
		t.Errorf("an application: %+v", u)
	}
	if kind, name, ok := InstalledAs(found[1]); !ok || kind != "flatpak" || name != "org.gnome.Calculator" {
		t.Errorf("an application's update is for %q %q (%v)", kind, name, ok)
	}
	m.ran = nil
	if err := p.Apply(context.Background(), found); err != nil {
		t.Fatal(err)
	}
	want := []string{flatpakAsksInstalled, "flatpak update --system -y --noninteractive org.freedesktop.Platform.ffmpeg-full/x86_64/23.08 org.gnome.Calculator/x86_64/stable"}
	if !reflect.DeepEqual(m.ran, want) {
		t.Errorf("installing asked\n%q, want\n%q", m.ran, want)
	}
}

// Two branches of one ID are two flatpaks, each with its own versions and
// its own update, and choosing one installs that one alone. The same goes
// for one branch built for two processors. Both are matched to the one
// name the list of installed software has for them.
func TestFlatpakTellsBranchesApart(t *testing.T) {
	m := &flatpakMachine{
		pending: "org.freedesktop.Platform\tx86_64\t23.08\t\taaaaaaaaaaaa\n" +
			"org.freedesktop.Platform\tx86_64\t24.08\tfreedesktop-sdk-24.08.9\tbbbbbbbbbbbb\n" +
			"org.freedesktop.Platform.Compat.i386\ti386\t24.08\t\tcccccccccccc\n" +
			"org.freedesktop.Platform.GL.default\ti386\t24.08\t25.0.2\tdddddddddddd\n" +
			"org.freedesktop.Platform.GL.default\tx86_64\t24.08\t25.0.2\teeeeeeeeeeee\n",
		installed: "org.freedesktop.Platform\tx86_64\t23.08\t\t111111111111\n" +
			"org.freedesktop.Platform\tx86_64\t24.08\tfreedesktop-sdk-24.08.8\t222222222222\n" +
			"org.freedesktop.Platform.Compat.i386\ti386\t24.08\t\t333333333333\n" +
			"org.freedesktop.Platform.GL.default\ti386\t24.08\t25.0.1\t444444444444\n" +
			"org.freedesktop.Platform.GL.default\tx86_64\t24.08\t25.0.1\t555555555555\n" +
			"org.freedesktop.Platform.GL.default\tx86_64\t23.08\t24.3.4\t666666666666\n",
	}
	p := flatpakProvider{m}
	found, err := p.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []model.Update{
		{Provider: "flatpak", Name: "org.freedesktop.Platform.Compat.i386", Current: "333333333333", Target: "cccccccccccc"},
		{Provider: "flatpak", Name: "org.freedesktop.Platform.GL.default/i386/24.08", Current: "25.0.1", Target: "25.0.2"},
		{Provider: "flatpak", Name: "org.freedesktop.Platform.GL.default/x86_64/24.08", Current: "25.0.1", Target: "25.0.2"},
		{Provider: "flatpak", Name: "org.freedesktop.Platform//23.08", Current: "111111111111", Target: "aaaaaaaaaaaa"},
		{Provider: "flatpak", Name: "org.freedesktop.Platform//24.08", Current: "freedesktop-sdk-24.08.8", Target: "freedesktop-sdk-24.08.9"},
	}
	if !reflect.DeepEqual(found, want) {
		t.Fatalf("a scan found\n%+v, want\n%+v", found, want)
	}
	for _, u := range found {
		id, _, _ := strings.Cut(u.Name, "/")
		if kind, name, ok := InstalledAs(u); !ok || kind != "flatpak" || name != id || strings.Contains(name, "/") {
			t.Errorf("the update %s is for %q %q (%v)", u.Name, kind, name, ok)
		}
	}
	for _, c := range []struct {
		chosen []model.Update
		asked  string
	}{
		{found[3:4], "org.freedesktop.Platform/x86_64/23.08"},
		{found[4:5], "org.freedesktop.Platform/x86_64/24.08"},
		{found[1:2], "org.freedesktop.Platform.GL.default/i386/24.08"},
		{found, "org.freedesktop.Platform.Compat.i386/i386/24.08 org.freedesktop.Platform.GL.default/i386/24.08 org.freedesktop.Platform.GL.default/x86_64/24.08 org.freedesktop.Platform/x86_64/23.08 org.freedesktop.Platform/x86_64/24.08"},
	} {
		m.ran = nil
		if err := p.Apply(context.Background(), c.chosen); err != nil {
			t.Fatal(err)
		}
		if want := []string{flatpakAsksInstalled, "flatpak update --system -y --noninteractive " + c.asked}; !reflect.DeepEqual(m.ran, want) {
			t.Errorf("installing asked\n%q, want\n%q", m.ran, want)
		}
	}
}

// A name that stopped meaning one installed flatpak between the scan and
// the installing is not handed to flatpak, which would take an ID alone
// as every branch of it: the rest is installed and the job hears of it.
func TestFlatpakInstallsNothingLooserThanChosen(t *testing.T) {
	m := &flatpakMachine{installed: "org.freedesktop.Platform\tx86_64\t23.08\t\t111111111111\n" +
		"org.freedesktop.Platform\tx86_64\t24.08\t\t222222222222\n" +
		"org.gnome.Calculator\tx86_64\tstable\t47.0\tfedcba987654\n"}
	err := (flatpakProvider{m}).Apply(context.Background(), []model.Update{
		{Provider: "flatpak", Name: "org.freedesktop.Platform", Target: "aaaaaaaaaaaa"},
		{Provider: "flatpak", Name: "org.gnome.Calculator", Target: "47.1"},
	})
	if err == nil || !strings.Contains(err.Error(), "org.freedesktop.Platform") {
		t.Errorf("a name that means two flatpaks: %v", err)
	}
	if last := m.ran[len(m.ran)-1]; last != "flatpak update --system -y --noninteractive org.gnome.Calculator/x86_64/stable" {
		t.Errorf("installing asked %q", last)
	}
	m.ran = nil
	if err := (flatpakProvider{m}).Apply(context.Background(), []model.Update{{Provider: "flatpak", Name: "org.freedesktop.Platform"}}); err == nil || len(m.ran) != 1 {
		t.Errorf("nothing left to install: %v, asked %q", err, m.ran)
	}
}

// The releases of AppStream data stand newest first; what is claimed is what
// lies after the installed version up to the one the update brings.
func TestFlatpakFixes(t *testing.T) {
	doc := `<components><component><id>org.example.App</id><bundle type="flatpak">app/org.example.App/x86_64/stable</bundle><releases>
<release version="4"><issues><issue type="cve">CVE-2026-0004</issue></issues></release>
<release version="3"><issues><issue type="cve">CVE-2026-0003</issue><issue>bz#1</issue></issues></release>
<release version="2"><issues><issue type="cve">CVE-2026-0002</issue></issues></release>
<release version="1"><issues><issue type="cve">CVE-2026-0001</issue></issues></release></releases></component></components>`
	ref := flatpakRef{"org.example.App", "x86_64", "stable"}
	for name, c := range map[string]struct {
		from, to string
		want     []string
	}{
		"two releases":    {"1", "3", []string{"CVE-2026-0002", "CVE-2026-0003"}},
		"same version":    {"3", "3", nil},
		"unknown version": {"0.5", "3", nil},
		"unknown target":  {"1", "9", nil},
	} {
		list := fixList{}
		appstreamFixes(strings.NewReader(doc), map[flatpakRef]model.Update{ref: {Name: "org.example.App", Current: c.from, Target: c.to}}, list)
		found := []model.Update{{Name: "org.example.App"}}
		list.mark(found, byName)
		if !slices.Equal(found[0].CVEs, c.want) {
			t.Errorf("%s: %v", name, found[0].CVEs)
		}
	}
}
