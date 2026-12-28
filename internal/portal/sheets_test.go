// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"encoding/csv"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// sheetOf reads a spreadsheet a visitor downloads: its heading and its lines.
func sheetOf(t *testing.T, v *visitor, path string) ([]string, [][]string) {
	t.Helper()
	status, body := v.get(path)
	if status != 200 {
		t.Fatalf("%s: %d", path, status)
	}
	rows, err := csv.NewReader(strings.NewReader(body)).ReadAll()
	if err != nil || len(rows) == 0 {
		t.Fatalf("%s is not a spreadsheet with a heading: %v", path, err)
	}
	return rows[0], rows[1:]
}

// found is the number a page shows beside its title.
func found(t *testing.T, page string) int {
	t.Helper()
	m := regexp.MustCompile(`</h1><span class="count">(\d+)</span>`).FindStringSubmatch(page)
	if m == nil {
		t.Fatal("the page has no count beside its title")
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

// The Devices page's spreadsheet holds the devices the page's search and tag
// leave, all of them and no others, and the page's link to it carries both.
func TestTheDevicesSheetHoldsWhatThePageFound(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	for i := 0; i < 12; i++ {
		tok, _ := s.p.NewEnrollToken()
		name := fmt.Sprintf("rack-%02d", i)
		if i >= 8 {
			name = fmt.Sprintf("=db-%02d", i)
		}
		if _, _, err := s.p.Enroll(tok, name); err != nil {
			t.Fatal(err)
		}
	}
	v := s.account("vera", "viewer")
	_, all := v.get("/")
	heading, lines := sheetOf(t, v, "/devices.csv")
	if len(lines) != found(t, all) || heading[0] != "device" || heading[len(heading)-1] != "tags" {
		t.Errorf("the whole sheet has %d lines and the page counts %d; its heading is %v", len(lines), found(t, all), heading)
	}
	if !strings.Contains(all, `href="/devices.csv">Download everything as a spreadsheet</a>`) {
		t.Error("the page with no filter does not offer everything")
	}
	_, some := v.get("/?q=rack-0")
	_, lines = sheetOf(t, v, "/devices.csv?q=rack-0")
	if n := found(t, some); n != 8 || len(lines) != 8 {
		t.Fatalf("a search for rack-0: the page counts %d and the sheet has %d lines, want 8 and 8", n, len(lines))
	}
	for _, line := range lines {
		if !strings.HasPrefix(line[0], "rack-0") || len(line) != len(heading) {
			t.Errorf("a line the search should not have left, or one of another width: %v", line)
		}
	}
	if !strings.Contains(some, `href="/devices.csv?q=rack-0">Download these 8 as a spreadsheet</a>`) {
		t.Error("the searched page's link does not carry the search, or does not say how many")
	}
	// A name that a spreadsheet would read as a formula is kept as text.
	_, lines = sheetOf(t, v, "/devices.csv?q=%3Ddb-")
	if len(lines) != 4 || !strings.HasPrefix(lines[0][0], "'=db-") {
		t.Errorf("names that begin like a formula: %v", lines)
	}
	if _, lines = sheetOf(t, v, "/devices.csv?tag=nothing-carries-this"); len(lines) != 0 {
		t.Errorf("a tag nothing carries leaves %d lines", len(lines))
	}
	// Who may not see the devices does not get the sheet either.
	if err := s.p.SaveRole(builtIn, true, "keeper", "", map[string]string{areaInventory: levelRead}); err != nil {
		t.Fatal(err)
	}
	if status, body := s.account("kim", "keeper").get("/devices.csv"); status != 403 || strings.Contains(body, "rack-0") {
		t.Errorf("an account without the devices asked for the sheet: %d", status)
	}
}
