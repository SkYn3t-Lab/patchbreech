// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// given is the definitions a device is handed when it asks for work.
func (d *holdDevice) given(t *testing.T) []string {
	t.Helper()
	req, _ := http.NewRequest("POST", d.s.srv.URL+"/api/v1/poll", strings.NewReader(`{"caps":{"root":true,"scripts":true}}`))
	req.Header.Set("Authorization", "Bearer "+d.id+"."+d.secret)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var out struct{ Programs *[]updates.VendorProgram }
	if err := json.Unmarshal(body, &out); err != nil || out.Programs == nil {
		t.Fatalf("the answer has no programs: %v, %s", err, body)
	}
	names := []string{}
	for _, v := range *out.Programs {
		names = append(names, v.Name)
	}
	slices.Sort(names)
	return names
}

func TestADeviceIsGivenItsPrograms(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	web, db := newHoldDevice(t, s, "web-a"), newHoldDevice(t, s, "db-a")
	if err := s.p.SaveTag("ann", Tag{Name: "site:web"}); err != nil {
		t.Fatal(err)
	}
	if err := s.p.SetDeviceTags("ann", web.id, []string{"site:web"}); err != nil {
		t.Fatal(err)
	}
	if got := web.given(t); len(got) != 0 {
		t.Errorf("before there are any: %v", got)
	}
	for name, where := range map[string]ReleaseProgram{"everywhere": {}, "tagged": {Tag: "site:web"}, "one": {Device: db.id}} {
		where.VendorProgram = aProgram()
		where.Name = name
		if err := s.p.SaveProgram("ann", where); err != nil {
			t.Fatal(err)
		}
	}
	if got := web.given(t); !slices.Equal(got, []string{"everywhere", "tagged"}) {
		t.Errorf("the tagged device is given %v", got)
	}
	if got := db.given(t); !slices.Equal(got, []string{"everywhere", "one"}) {
		t.Errorf("the other is given %v", got)
	}
}

func TestAProgramWithADefinitionIsCovered(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	d := newHoldDevice(t, s, "web-a")
	siemReport(t, d, "web-a", "", `,"software":[{"kind":"file","name":"/usr/local/bin/tool","version":"changed 2026-03-02"},{"kind":"file","name":"/usr/local/bin/other","version":"changed 2026-03-02"}]`)
	admin := s.account("the-admin", "admin")
	listed := func() (tool, other bool) {
		_, page := admin.get("/not-covered")
		return strings.Contains(page, "/usr/local/bin/tool"), strings.Contains(page, "/usr/local/bin/other")
	}
	if tool, other := listed(); !tool || !other {
		t.Fatalf("before it is defined: %v, %v", tool, other)
	}
	if err := s.p.SaveProgram("ann", ReleaseProgram{VendorProgram: aProgram()}); err != nil {
		t.Fatal(err)
	}
	if tool, other := listed(); tool || !other {
		t.Errorf("once it is defined: %v, %v", tool, other)
	}
	// Counted by the database, the lines have the defined ones in them.
	set := &gapSet{Reasons: map[string]int{gapUnknown: 2}, Lines: []gapLine{
		{gapKey: gapKey{Reason: gapUnknown, Provider: updates.KindFile, Name: "/usr/local/bin/tool"}, Devices: 1},
		{gapKey: gapKey{Reason: gapUnknown, Provider: updates.KindFile, Name: "/usr/local/bin/other"}, Devices: 1},
		{gapKey: gapKey{Reason: gapPassed, Provider: "apt", Name: "/usr/local/bin/tool"}, Devices: 1},
	}}
	set.without(s.p.defined())
	if len(set.Lines) != 2 || set.Reasons[gapUnknown] != 1 || set.Lines[0].Name != "/usr/local/bin/other" || set.Lines[0].Devices != 1 {
		t.Errorf("without the defined one: %+v", set)
	}
}

func TestADefinitionThatCannotBe(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	for want, change := range map[string]func(r *ReleaseProgram){
		"name of letters":    func(r *ReleaseProgram) { r.Name = "a|b" },
		"whole path":         func(r *ReleaseProgram) { r.Path = "tool" },
		"one of them":        func(r *ReleaseProgram) { r.VersionURL = "https://example.com/v" },
		"owner/name":         func(r *ReleaseProgram) { r.Repo = "team/tool/../other" },
		"such as 1.36":       func(r *ReleaseProgram) { r.Line = "v1" },
		"name of the file":   func(r *ReleaseProgram) { r.File = "" },
		"cannot be checked":  func(r *ReleaseProgram) { r.Sum = "" },
		"on Windows only":    func(r *ReleaseProgram) { r.Signer = "Example" },
		"path in it":         func(r *ReleaseProgram) { r.Installer, r.Member = true, "../install" },
		"goes with a repo":   func(r *ReleaseProgram) { r.Repo, r.VersionURL, r.Tags = "", "https://example.com/v", "cli-" },
		"without the other":  func(r *ReleaseProgram) { r.Sig = "tool.sig" },
		"known here. Give":   func(r *ReleaseProgram) { r.Key, r.Sig = "RWshort", "tool.sig" },
		"begin with https":   func(r *ReleaseProgram) { r.File = "http://example.com/tool" },
		"more than one line": func(r *ReleaseProgram) { r.Member = "a\nb" },
		"no tag called":      func(r *ReleaseProgram) { r.Tag = "nowhere" },
		"no such device":     func(r *ReleaseProgram) { r.Device = "0011223344556677" },
		"not here any more":  func(r *ReleaseProgram) { r.ID = "gone" },
		"newest version has": func(r *ReleaseProgram) { r.Repo, r.VersionURL = "", "ftp://example.com/v" },
		"at most 4000":       func(r *ReleaseProgram) { r.After = strings.Repeat("x", 4001) },
		"address of the sum": func(r *ReleaseProgram) {
			r.Repo, r.VersionURL, r.File = "", "https://example.com/v", "https://example.com/f"
		},
	} {
		r := ReleaseProgram{VendorProgram: aProgram()}
		change(&r)
		if err := s.p.SaveProgram("ann", r); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: %v, want %q", r, err, want)
		}
	}
	if len(s.p.Programs) != 0 {
		t.Errorf("something was kept: %+v", s.p.Programs)
	}
}

func TestArgumentsAreSplitAndPutTogether(t *testing.T) {
	for typed, want := range map[string][]string{
		"":                               nil,
		"  version  ":                    {"version"},
		`/s /v"/qn REBOOT=Never" "" end`: {"/s", "/v/qn REBOOT=Never", "", "end"},
	} {
		got := words(typed)
		if !slices.Equal(got, want) {
			t.Errorf("%q: %q, want %q", typed, got, want)
		}
		if again := words(unwords(got)); !slices.Equal(again, got) {
			t.Errorf("%q does not come back: %q", unwords(got), again)
		}
	}
}

func TestTheVendorReleasesPage(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	d := newHoldDevice(t, s, "web-a")
	siemReport(t, d, "web-a", `{"provider":"vendor-release","name":"tool","current":"1.2.3","target":"1.2.4"}`, "")
	admin, viewer := s.account("the-admin", "admin"), s.account("the-viewer", "viewer")
	form := url.Values{"name": {"tool"}, "path": {"/usr/local/bin/tool"}, "version_args": {"--version"}, "repo": {"https://github.com/team/tool/"}, "file": {"tool_{version}.tar.gz"}, "member": {"tool"}}
	if code, page := admin.post("/vendor-releases", form); code != 400 || !strings.Contains(page, "cannot be checked") || !strings.Contains(page, `value="tool_{version}.tar.gz"`) {
		t.Errorf("without a sum: %d, or what was typed is gone", code)
	}
	form.Set("sum", "checksums.txt")
	admin.post("/vendor-releases", form)
	if len(s.p.Programs) != 1 || s.p.Programs[0].Repo != "team/tool" {
		t.Fatalf("kept: %+v", s.p.Programs)
	}
	id := s.p.Programs[0].ID
	_, page := viewer.get("/vendor-releases")
	for _, want := range []string{"github.com/team/tool", "newer version on 1 device", "/usr/local/bin/tool"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page does not say %q", want)
		}
	}
	if strings.Contains(page, `method="post" action="/vendor-releases`) {
		t.Error("a viewer is offered what they may not do")
	}
	if code, _ := viewer.post("/vendor-releases", form); code != 403 {
		t.Errorf("a viewer saves a program: %d", code)
	}
	if _, page := admin.get("/vendor-releases?edit=" + id); !strings.Contains(page, "Change tool") || !strings.Contains(page, `value="--version"`) {
		t.Error("the form is not filled for a change")
	}
	form.Set("id", id)
	form.Set("line", "1.2")
	admin.post("/vendor-releases", form)
	if len(s.p.Programs) != 1 || s.p.Programs[0].Line != "1.2" || s.p.Programs[0].ID != id {
		t.Errorf("after the change: %+v", s.p.Programs)
	}
	admin.post("/vendor-releases/"+id+"/delete", nil)
	if len(s.p.Programs) != 0 {
		t.Error("it is still there")
	}
}

func TestAnAgentKeepsItsPrograms(t *testing.T) {
	defer updates.VendorPrograms.Set(nil)
	defer logs.Reset()
	state := filepath.Join(t.TempDir(), "agent.json")
	all := []updates.VendorProgram{aProgram()}
	if takePrograms(state, all, false) || len(updates.VendorPrograms.List()) != 0 {
		t.Error("an agent that may not run scripts took a program")
	}
	if !takePrograms(state, all, true) || takePrograms(state, all, true) {
		t.Error("the programs are new the first time and not the second")
	}
	updates.VendorPrograms.Set(nil)
	readPrograms(state)
	if got := updates.VendorPrograms.List(); len(got) != 1 || got[0].Name != "tool" {
		t.Errorf("after a restart: %+v", got)
	}
	takePrograms(state, nil, true)
	readPrograms(state)
	if got := updates.VendorPrograms.List(); len(got) != 0 {
		t.Errorf("after the portal took it back: %+v", got)
	}
}

func aProgram() updates.VendorProgram {
	return updates.VendorProgram{Name: "tool", Path: "/usr/local/bin/tool", Repo: "team/tool", File: "tool_{version}.tar.gz", Sum: "checksums.txt", Member: "tool"}
}
