// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// wingetTable lays lines out as "winget list" does: each column as wide as
// its widest cell and a space, a line of dashes under the headings, and
// nothing after the last cell of a line.
func wingetTable(rows ...wingetListed) string {
	head := wingetListed{"Name", "Id", "Version", "Source"}
	wide := [3]int{}
	for _, r := range append([]wingetListed{head}, rows...) {
		for i, cell := range []string{r.Name, r.ID, r.Version} {
			if n := wingetWidth(cell) + 1; n > wide[i] {
				wide[i] = n
			}
		}
	}
	pad := func(s string, to int) string { return s + strings.Repeat(" ", to-wingetWidth(s)) }
	line := func(r wingetListed) string {
		return strings.TrimRight(pad(r.Name, wide[0])+pad(r.ID, wide[1])+pad(r.Version, wide[2])+r.Source, " ")
	}
	out := "   - \r   \\ \r" + line(head) + "\r\n" + strings.Repeat("-", wide[0]+wide[1]+wide[2]+6) + "\r\n"
	for _, r := range rows {
		out += line(r) + "\r\n"
	}
	return out
}

// The lines of a made-up machine: programs winget matched, programs it
// did not, a packaged application, one installed for a single person, a
// name with wide characters and a name winget shortened.
var wingetMadeUp = []wingetListed{
	{"Acme Backup Agent", `ARP\Machine\X64\{0F1E2D3C-4B5A-6978-8796-A5B4C3D2E1F0}`, "4.2.0", ""},
	{"Acme Print & Scan Tools", `ARP\Machine\X86\Acme Print & Scan Tools`, "11.0.3", ""},
	{"Example Terminal", "Example.Terminal", "1.25.3551.0", "winget"},
	{"Example Runtime 8.0.34 (x64)", "Example.Runtime.8", "8.0.34", "winget"},
	{"Example.Weather", `MSIX\Example.Weather_4.54.63057.0_x64__8wekyb3d8bbwe`, "4.54.63057.0", ""},
	{"Acme Notes", `ARP\User\X64\AcmeNotes`, "2.1", ""},
	{"日本語の会計ソフト", `ARP\Machine\X64\AcmeKaikei`, "7.0", ""},
	{"Acme Diagnostics and Recovery Toolset for Wor…", `ARP\Machine\X64\{11112222-3333-4444-5555-666677778888}`, "5.5.17.0", ""},
	{"Acme Compatibility Database", `ARP\Machine\X64\{22221111-1111-1111-1111-111111111111}.sdb`, "Unknown", ""},
}

func TestWingetListIsReadByItsColumns(t *testing.T) {
	got := parseWingetList(wingetTable(wingetMadeUp...))
	if !reflect.DeepEqual(got, wingetMadeUp) {
		for i := range got {
			if i < len(wingetMadeUp) && got[i] != wingetMadeUp[i] {
				t.Errorf("line %d: %+v, want %+v", i, got[i], wingetMadeUp[i])
			}
		}
		t.Fatalf("%d lines read of %d", len(got), len(wingetMadeUp))
	}
	// With a line that has an update, winget adds a column before Source.
	with := "Name             Id               Version Available Source\r\n----\r\nExample Terminal Example.Terminal 1.25.0  1.26.1    winget\r\nAcme Notes       ARP\\Machine\\X64\\N 2.1\r\n"
	rows := parseWingetList(with)
	if len(rows) != 2 || rows[0] != (wingetListed{"Example Terminal", "Example.Terminal", "1.25.0", "winget"}) || rows[1] != (wingetListed{"Acme Notes", `ARP\Machine\X64\N`, "2.1", ""}) {
		t.Errorf("with the column Available: %+v", rows)
	}
	if rows := parseWingetList("No installed package found matching input criteria.\r\n"); rows != nil {
		t.Errorf("no table: %+v", rows)
	}
}

func TestOnlyAListingThatReachedASourceNamesWhatNoSourceKnows(t *testing.T) {
	names := func(out string) string {
		var n []string
		for _, r := range wingetNoSource(out) {
			n = append(n, r.Name)
		}
		return strings.Join(n, "|")
	}
	table := wingetTable(wingetMadeUp...)
	want := "Acme Backup Agent|Acme Print & Scan Tools|日本語の会計ソフト|Acme Diagnostics and Recovery Toolset for Wor…|Acme Compatibility Database"
	if got := names(table); got != want {
		t.Errorf("the programs of the whole machine that no source knows: %s", got)
	}
	// winget could not bring its copy of a source up to date and used the
	// copy it had: the listing still stands.
	if got := names("Failed in attempting to update the source: winget\r\n" + table); got != want {
		t.Errorf("after a source that could not be updated: %s", got)
	}
	// winget could not search a source: every program looks unknown.
	if got := names("Failed when searching source; results will not be included: winget\r\n" + table); got != "" {
		t.Errorf("after a source that could not be searched, named: %s", got)
	}
	// No line names a source at all: winget reached none.
	var bare []wingetListed
	for _, r := range wingetMadeUp {
		if r.Source == "" {
			bare = append(bare, r)
		}
	}
	if got := names(wingetTable(bare...)); got != "" {
		t.Errorf("a listing in which nothing has a source named: %s", got)
	}
}

func TestProgramsNoSourceKnowsAreMarkedInTheList(t *testing.T) {
	software := []model.Package{
		{Kind: "windows", Name: "Acme Backup Agent", Version: "4.2.0"},
		{Kind: "windows", Name: "Example Terminal", Version: "1.25.3551.0"},
		{Kind: "windows", Name: "日本語の会計ソフト", Version: "7.0"},
		{Kind: "windows", Name: "Acme Diagnostics and Recovery Toolset for Workstations", Version: "5.5.17.0"},
		{Kind: "windows", Name: "Acme Diagnostics and Recovery Toolset for Workgroups", Version: "5.4"},
		{Kind: "windows", Name: "Acme Compatibility Database"},
		{Kind: "windows", Name: "Acme Notes", Version: "2.1"},
	}
	got := WingetProvider{saysRunner{wingetTable(wingetMadeUp...), nil}, ""}.MarkNoSource(context.Background(), software)
	var marked []string
	for _, p := range got {
		if p.NoSource {
			marked = append(marked, fmt.Sprintf("%s %s", p.Name, p.Version))
		}
	}
	want := []string{"Acme Backup Agent 4.2.0", "日本語の会計ソフト 7.0", "Acme Diagnostics and Recovery Toolset for Workstations 5.5.17.0",
		"Acme Compatibility Database ", "Acme Print & Scan Tools 11.0.3"}
	if !reflect.DeepEqual(marked, want) {
		t.Errorf("marked:\n%q\nwant:\n%q", marked, want)
	}
	if len(got) != len(software)+1 || got[len(got)-1].Kind != "windows" {
		t.Errorf("a program winget names and the list lacks is added once: %d of %d, last %+v", len(got), len(software), got[len(got)-1])
	}
	// A listing that cannot be believed marks nothing.
	for _, p := range (WingetProvider{saysRunner{"Failed when opening source(s); try the 'source reset' command if the problem persists.\r\n" + wingetTable(wingetMadeUp...), nil}, ""}).MarkNoSource(context.Background(), []model.Package{{Kind: "windows", Name: "Acme Backup Agent", Version: "4.2.0"}}) {
		if p.NoSource {
			t.Errorf("marked after a source that could not be opened: %+v", p)
		}
	}
}
