// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// A program installed on Windows by its publisher's own installer is on no
// list of pending updates unless one of winget's sources has a package
// that winget can match it to. One that is matched to none is installed
// once and never looked at again: winget cannot say that a newer one
// exists, and neither can anything here.
//
// "winget list" names every installed program, and gives the ones it
// matched an identifier of the package and the source it is from. The
// others it gives an identifier of its own making, which begins ARP (for
// Add or Remove Programs), then Machine or User, then X64 or X86, then the
// name of the program's key in the registry, and no source. Measured as
// the system account with winget 1.30.320, on a machine with 78 lines:
// seven programs installed for the whole machine had such an identifier
// and 45 applications one that begins MSIX, and "winget export" warned of
// exactly those 52 that each "is not available from any source". The ones
// that begin MSIX are packaged applications, a matter of their own, and
// are not named here.

// wingetListed is one line of "winget list".
type wingetListed struct{ Name, ID, Version, Source string }

// parseWingetList reads the table of "winget list". The columns are found
// from where their headings start, as in parseWinget; the columns
// Available and Source are there only when a line has something in them.
func parseWingetList(out string) []wingetListed {
	var rows []wingetListed
	var id, ver, avail, src int
	inTable := false
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		// A progress spinner can leave fragments before the heading.
		if i := strings.LastIndex(line, "Name "); !inTable && i >= 0 && strings.Contains(line, " Id ") && strings.Contains(line, " Version") {
			line = line[i:]
			id, ver = strings.Index(line, " Id ")+1, strings.Index(line, " Version")+1
			avail, src = strings.Index(line, " Available")+1, strings.Index(line, " Source")+1
			inTable = true
			continue
		}
		if !inTable || strings.HasPrefix(line, "---") || strings.TrimSpace(line) == "" {
			continue
		}
		wide := wingetWidth(line)
		if wide <= ver {
			continue
		}
		end := wide // where the version ends: at the next column there is
		for _, next := range []int{src, avail} {
			if next > ver && next < end {
				end = next
			}
		}
		row := wingetListed{
			Name:    strings.TrimSpace(wingetColumns(line, 0, id)),
			ID:      strings.TrimSpace(wingetColumns(line, id, ver)),
			Version: strings.TrimSpace(wingetColumns(line, ver, end)),
		}
		if src > ver && src < wide {
			row.Source = strings.TrimSpace(wingetColumns(line, src, wide))
		}
		if row.Name == "" || row.ID == "" {
			continue
		}
		rows = append(rows, row)
	}
	return rows
}

// wingetNoSource is, of the lines of "winget list", the programs installed
// for the whole machine that winget matched to none of its sources. It is
// nothing when the listing cannot be believed: when winget said it could
// not search or open a source, and when no line at all names a source,
// which is what a listing looks like when winget reached none. Then every
// program would seem to be known to no source, and none is named.
func wingetNoSource(out string) []wingetListed {
	if said := wingetSourceFailed(out); said != "" && !strings.HasPrefix(said, "Failed in attempting to update the source") {
		return nil
	}
	var found []wingetListed
	sourced := false
	for _, row := range parseWingetList(out) {
		switch {
		case row.Source != "":
			sourced = true
		case strings.HasPrefix(row.ID, `ARP\Machine\`):
			found = append(found, row)
		}
	}
	if !sourced {
		return nil
	}
	return found
}

// MarkNoSource asks winget which programs it knows from no source and
// says so of each in the machine's list of software. A program winget
// names and the list does not have is added to it. winget shortens a name
// that does not fit its table and ends it with an ellipsis: such a name is
// the program of the list that begins like it and has its version, when
// there is exactly one.
func (p WingetProvider) MarkNoSource(ctx context.Context, software []model.Package) []model.Package {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	out, _ := p.winget(ctx, "list", "--accept-source-agreements", "--disable-interactivity")
	for _, row := range wingetNoSource(out) {
		version := row.Version
		if version == "Unknown" {
			version = ""
		}
		at, n := -1, 0
		cut := strings.TrimSuffix(row.Name, "…")
		for i, pkg := range software {
			if pkg.Kind != "windows" {
				continue
			}
			if pkg.Name == row.Name || (cut != row.Name && strings.HasPrefix(pkg.Name, cut) && pkg.Version == version) {
				at = i
				n++
			}
		}
		if n == 1 {
			software[at].NoSource = true
			continue
		}
		if n == 0 {
			software = append(software, model.Package{Kind: "windows", Name: text.Clip(row.Name, 255), Version: version, NoSource: true})
			continue
		}
		// The same name more than once, as two versions of one program
		// installed side by side: the one with this version.
		for i, pkg := range software {
			if pkg.Kind == "windows" && pkg.Name == row.Name && pkg.Version == version {
				software[i].NoSource = true
			}
		}
	}
	markIDs(software, parseWingetList(out))
	return software
}

// markIDs writes beside a program what winget calls it, where winget names
// it whole and one program alone fits.
func markIDs(software []model.Package, rows []wingetListed) {
	for _, row := range rows {
		if row.Source == "" || strings.HasSuffix(row.ID, "…") {
			continue
		}
		cut := strings.TrimSuffix(row.Name, "…")
		at, n := -1, 0
		for i, pkg := range software {
			if pkg.Kind == "windows" && (pkg.Name == row.Name || cut != row.Name && strings.HasPrefix(pkg.Name, cut) && pkg.Version == row.Version) {
				at = i
				n++
			}
		}
		if n == 1 {
			software[at].ID = row.ID
		}
	}
}
