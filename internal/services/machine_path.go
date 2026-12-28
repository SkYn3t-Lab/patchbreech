// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package services

import "strings"

// On Windows a program is typed by its name only when its folder is in the
// machine's PATH, and no installer of Windows puts one there by itself. The
// two functions here work on that value as text, so that they are tried on
// every system; machine_path_windows.go reads and writes it.
//
// The value belongs to the machine and to everything installed on it, so it
// is never written anew: a folder is added at its end, where it can stand in
// front of nothing of Windows, and taken out again, and every other entry
// stays as it was, byte for byte.

// samePathEntry says whether an entry of PATH names a folder: Windows tells
// neither upper from lower case nor a closing backslash, and an entry may
// stand in quotes.
func samePathEntry(entry, dir string) bool {
	clean := func(s string) string {
		return strings.TrimRight(strings.Trim(strings.TrimSpace(s), `"`), `\`)
	}
	return clean(dir) != "" && strings.EqualFold(clean(entry), clean(dir))
}

// pathWith is a PATH with the folder at its end, and whether that changed
// it: a folder that is in it already is not added a second time.
func pathWith(path, dir string) (string, bool) {
	for _, entry := range strings.Split(path, ";") {
		if samePathEntry(entry, dir) {
			return path, false
		}
	}
	if path == "" {
		return dir, true
	}
	// Behind a semicolon of its own even where the PATH ends in one, so that
	// taking the folder out again leaves exactly what was there.
	return path + ";" + dir, true
}

// pathWithout is a PATH without the folder, and whether that changed it. An
// entry in quotes may hold a semicolon of its own, so a PATH with a quote in
// it is cut only at its very end, which is where pathWith put the folder.
func pathWithout(path, dir string) (string, bool) {
	if strings.Contains(path, `"`) {
		at := strings.LastIndex(path, ";")
		if at < 0 || !samePathEntry(path[at+1:], dir) {
			return path, false
		}
		return path[:at], true
	}
	entries := strings.Split(path, ";")
	kept := entries[:0:0]
	for _, entry := range entries {
		if !samePathEntry(entry, dir) {
			kept = append(kept, entry)
		}
	}
	if len(kept) == len(entries) {
		return path, false
	}
	return strings.Join(kept, ";"), true
}
