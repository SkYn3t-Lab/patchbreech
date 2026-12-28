// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"reflect"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// winLine is one line of the scan script: an identity, an article number
// and a title, with the fields between them left empty.
func winLine(id, article, title string) string {
	return id + "\tFalse\t" + article + "\t\t\t\t\t" + title + "\n"
}

func winNames(found []model.Update) []string {
	var names []string
	for _, u := range found {
		names = append(names, u.Name)
	}
	return names
}

// Two Windows updates that share a title are two updates. Each is named by
// the title with what tells it apart: the article number where the two
// differ in it, and a short form of the identity where they have none or
// share that too. An update whose title nothing shares keeps the title.
func TestWindowsUpdatesOfOneTitleAreToldApart(t *testing.T) {
	found := parseWinUpdates(
		winLine("11111111-0000-4000-8000-000000000001", "KB5000001", "Display driver update") +
			winLine("22222222-0000-4000-8000-000000000002", "KB5000002", "Display driver update") +
			winLine("33333333-0000-4000-8000-000000000003", "", "Sound driver update") +
			winLine("44444444-0000-4000-8000-000000000004", "", "Sound driver update") +
			winLine("55555555-0000-4000-8000-000000000005", "KB5000009", "Platform update") +
			winLine("66666666-0000-4000-8000-000000000006", "KB5000009", "Platform update") +
			winLine("77777777-0000-4000-8000-000000000007", "KB5000010", "Platform update") +
			winLine("88888888-0000-4000-8000-000000000008", "KB5000020", "Cumulative update"))
	want := []string{
		"Cumulative update",
		"Display driver update (KB5000001)",
		"Display driver update (KB5000002)",
		"Platform update (KB5000010)",
		"Platform update (update 55555555)",
		"Platform update (update 66666666)",
		"Sound driver update (update 33333333)",
		"Sound driver update (update 44444444)",
	}
	if got := winNames(found); !reflect.DeepEqual(got, want) {
		t.Errorf("the updates are named\n%q, want\n%q", got, want)
	}
	// And so a report of them holds every one.
	if kept := OnceEach("desk-01", found); len(kept) != len(want) {
		t.Errorf("a report of %d Windows updates is kept as %d", len(want), len(kept))
	}
}

// The report of an agent from before this, which names both by the title
// alone: the portal keeps both where their article numbers or identities
// differ, which the target of a Windows update holds, and keeps one where
// they do not, as it does for every other kind. Another kind of update is
// never renamed.
func TestAReportKeepsTwoWindowsUpdatesOfOneTitle(t *testing.T) {
	defer logs.Reset()
	if err := logs.Setup("portal", "warn", t.TempDir(), 90); err != nil {
		t.Fatal(err)
	}
	got := OnceEach("desk-01", []model.Update{
		{Provider: "windows-update", Name: "Display driver update", Target: "KB5000001"},
		{Provider: "windows-update", Name: "Display driver update", Target: "KB5000002"},
		{Provider: "windows-update", Name: "Sound driver update", Target: "update 33333333"},
		{Provider: "windows-update", Name: "Sound driver update", Target: "update 44444444"},
		{Provider: "windows-update", Name: "Cumulative update", Target: "KB5000020"},
		{Provider: "windows-update", Name: "Cumulative update", Target: "KB5000020"},
		{Provider: "snap", Name: "core22", Target: "b"},
		{Provider: "snap", Name: "core22", Target: "a"},
	})
	want := []model.Update{
		{Provider: "windows-update", Name: "Display driver update (KB5000001)", Target: "KB5000001"},
		{Provider: "windows-update", Name: "Display driver update (KB5000002)", Target: "KB5000002"},
		{Provider: "windows-update", Name: "Sound driver update (update 33333333)", Target: "update 33333333"},
		{Provider: "windows-update", Name: "Sound driver update (update 44444444)", Target: "update 44444444"},
		{Provider: "windows-update", Name: "Cumulative update", Target: "KB5000020"},
		{Provider: "snap", Name: "core22", Target: "a"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the report is kept as\n%+v, want\n%+v", got, want)
	}
	// Taken in again, as a list kept from before would be, nothing changes.
	if again := OnceEach("desk-01", got); !reflect.DeepEqual(again, want) {
		t.Errorf("taken in a second time the report is\n%+v", again)
	}
}

// The install script installs what a name names: by the title alone, or by
// the title with the article number or the short identity, the two forms a
// scan gives to updates that share a title.
func TestTheWindowsInstallScriptKnowsBothFormsOfAName(t *testing.T) {
	for _, form := range []string{
		`$title + ' (update ' + $u.Identity.UpdateID.Substring(0, 8) + ')'`,
		`$title + ' (KB' + $k + ')'`,
		`$wanted -contains $n`,
	} {
		if !strings.Contains(winUpdateApply, form) {
			t.Errorf("the install script does not hold %q", form)
		}
	}
}
