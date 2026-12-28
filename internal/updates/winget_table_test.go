// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"os"
	"reflect"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// testdata/winget-upgrade-1.28.txt is what winget 1.28.240 printed for its
// listing of upgrades on a Windows 11 machine, as the agent asks for it and
// read through a pipe, byte for byte: the progress it draws before the
// table is there, the heading follows it on the same line, and winget has
// shortened two names to fit, ending them with an ellipsis. One row was
// replaced by a made-up application of the same widths. Every upgrade is
// found, by its identifier, with its two versions.
//
// That machine had no pinned package and none that asks to be upgraded only
// when named, so the tables winget prints apart for those are in no real
// listing here, and how they are read is not held by any test.
func TestParseWingetOnARealListing(t *testing.T) {
	raw, err := os.ReadFile("testdata/winget-upgrade-1.28.txt")
	if err != nil {
		t.Fatal(err)
	}
	want := []model.Update{
		{Provider: "winget", Name: "Microsoft.VCRedist.2015+.x86", Current: "14.36.32532.0", Target: "14.51.36247.0"},
		{Provider: "winget", Name: "Example.ToolSet1", Current: "4.14.2", Target: "4.14.5"},
		{Provider: "winget", Name: "Microsoft.VCRedist.2015+.x64", Current: "14.36.32532.0", Target: "14.51.36247.0"},
		{Provider: "winget", Name: "Microsoft.Teams", Current: "24257.205.3165.2029", Target: "26134.1702.4747.7366"},
		{Provider: "winget", Name: "Microsoft.WindowsAppRuntime.1.6", Current: "1.6.7", Target: "1.6.9"},
	}
	if got := parseWinget(string(raw)); !reflect.DeepEqual(got, want) {
		t.Errorf("parseWinget found %d:\n%+v\nwant %d:\n%+v", len(got), got, len(want), want)
	}
}

// winget shortens whichever column is widest. A row whose identifier it
// cut, and a row whose name holds characters two columns wide, are made up
// here after the real listing's layout: the first is reported as held
// back, since the cut identifier names no package, and the second is read
// with its columns where the screen has them.
func TestParseWingetReadsColumnsOfTheScreen(t *testing.T) {
	out := "Name                 Id                              Version Available Source\r\n" +
		"-----------------------------------------------------------------------------\r\n" +
		"Example Editor       Example.Publisher.EditorForEve\u2026 1.2     1.3       winget\r\n" +
		"\u4f8b\u3048\u3070\u30a8\u30c7\u30a3\u30bf       Example.Editor.Wide             2.0     2.1       winget\r\n" +
		"Example Reader\u2026      Example.Reader                  3.0     3.1       winget\r\n" +
		"3 upgrades available.\r\n"
	want := []model.Update{
		{Provider: "winget", Name: "Example.Publisher.EditorForEve\u2026", Current: "1.2", Target: "1.3", Blocked: wingetCutShort},
		{Provider: "winget", Name: "Example.Editor.Wide", Current: "2.0", Target: "2.1"},
		{Provider: "winget", Name: "Example.Reader", Current: "3.0", Target: "3.1"},
	}
	if got := parseWinget(out); !reflect.DeepEqual(got, want) {
		t.Errorf("parseWinget found %d:\n%+v\nwant %d:\n%+v", len(got), got, len(want), want)
	}
	if wingetWidth("\u4f8b\u3048\u3070") != 6 || wingetWidth("Redistr\u2026") != 8 || wingetColumns("\u4f8b\u3048 Id", 5, 7) != "Id" {
		t.Error("the columns of the screen are counted wrongly")
	}
}
