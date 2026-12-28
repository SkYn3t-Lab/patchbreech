// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

// What a program leaves on the computer when it is uninstalled: its settings
// and data, which uninstallers keep on purpose, and folders they forget.
//
// It is found by name and by nothing else: a folder that is called exactly as
// the program is, in one of the few places where programs keep such folders,
// alone or inside a folder called exactly as its maker. Nothing is guessed from
// a part of a name. What is found is shown, and deleted only when somebody
// chose it.
//
// The one who deletes is the system, and most of the places belong to people
// who are not administrators. So a folder is deleted through the place it was
// found in, opened as a root nothing leads out of: a link planted there is
// removed itself, and what it leads to is left alone.

// Leftover is one folder a program left behind.
type Leftover struct {
	Place  string `json:"place"`  // the folder nothing may lead out of
	Within string `json:"within"` // where in it
	Size   int64  `json:"size"`
	Files  int    `json:"files"`
}

// Path is where it is, for people.
func (l Leftover) Path() string { return filepath.Join(l.Place, l.Within) }

// leftoverPlace is a folder nothing may lead out of, and the folders in it
// where programs keep theirs.
type leftoverPlace struct {
	root string
	in   []string
}

// leftoverPlaces are those of this computer: what is for everybody, and what
// each person has.
func leftoverPlaces(goos string, env func(string) string, homes []string) []leftoverPlace {
	var all []leftoverPlace
	inHome := []string{".config", ".cache", filepath.Join(".local", "share"), filepath.Join(".local", "state")}
	switch goos {
	case "windows":
		inHome = []string{filepath.Join("AppData", "Roaming"), filepath.Join("AppData", "Local"), filepath.Join("AppData", "LocalLow"), filepath.Join("AppData", "Local", "Programs")}
		for _, name := range []string{"ProgramData", "ProgramFiles", "ProgramFiles(x86)"} {
			if dir := env(name); dir != "" {
				all = append(all, leftoverPlace{dir, []string{"."}})
			}
		}
	case "darwin":
		inHome = []string{filepath.Join("Library", "Application Support"), filepath.Join("Library", "Caches"), filepath.Join("Library", "Preferences")}
	}
	for _, home := range homes {
		all = append(all, leftoverPlace{home, inHome})
	}
	return all
}

// shared are names of folders many programs use, which no program is given.
var shared = map[string]bool{"microsoft": true, "windows": true, "windowsapps": true, "common files": true, "packages": true, "package cache": true, "programs": true, "temp": true, "tmp": true,
	"google": true, "apple": true, "adobe": true, "intel": true, "amd": true, "nvidia": true, "nvidia corporation": true, "dell": true, "hp": true, "lenovo": true, "mozilla": true, "python": true, "java": true,
	"applications": true, "fonts": true, "icons": true, "themes": true, "systemd": true, "autostart": true, "mime": true, "gtk-3.0": true, "gtk-4.0": true, "crashdumps": true, "publishers": true, "virtualstore": true, "patchbreech": true, "patchbreech-home": true}

// asides is what stands beside a program's name in Windows' list: a version, a
// processor, a language.
var besideName = regexp.MustCompile(`(?i)\s*(\([^)]*\)|\bv?\d+(\.\d+)+\S*|\b(x64|x86|64-bit|32-bit|arm64)\b|\b(release|version)\s*$|[-,]\s*$)\s*`)

// folderNames are the names a program's own folder can have: the name as it
// is listed, and without what stands beside it.
func folderNames(names ...string) []string {
	var out []string
	add := func(name string) {
		name = strings.ToLower(strings.TrimSpace(name))
		if len(name) < 3 || shared[name] || strings.ContainsAny(name, `/\:*?"<>|`) || strings.Trim(name, ". ") != name || slices.Contains(out, name) {
			return
		}
		out = append(out, name)
	}
	for _, name := range names {
		add(name)
		short := name
		for {
			next := besideName.ReplaceAllString(short, " ")
			if next == short {
				break
			}
			short = next
		}
		add(strings.Join(strings.Fields(short), " "))
	}
	return out
}

// Leftovers are the folders on this computer that are called as a program that
// was uninstalled is. Names are what it is called, makers who made it, and
// others the names of the programs that are still here, whose folders are
// theirs whatever they are called.
func Leftovers(names, makers, others []string) []Leftover {
	theirs := folderNames(others...)
	own := slices.DeleteFunc(folderNames(names...), func(name string) bool { return slices.Contains(theirs, name) })
	if len(own) == 0 {
		return nil
	}
	return findLeftovers(leftoverPlaces(runtime.GOOS, os.Getenv, homeFolders()), own, folderNames(makers...))
}

// findLeftovers looks for folders of these names. Makers are the names a
// folder around it can have.
func findLeftovers(places []leftoverPlace, names, makers []string) []Leftover {
	var all []Leftover
	for _, place := range places {
		root, err := os.OpenRoot(place.root)
		if err != nil {
			continue
		}
		for _, in := range place.in {
			entries, err := fs.ReadDir(root.FS(), filepath.ToSlash(in))
			if err != nil {
				continue
			}
			for _, e := range entries {
				if !e.IsDir() { // nor is a link one
					continue
				}
				name := strings.ToLower(e.Name())
				if slices.Contains(names, name) {
					all = append(all, measured(root, place.root, filepath.Join(in, e.Name())))
					continue
				}
				if !slices.Contains(makers, name) {
					continue
				}
				inner, err := fs.ReadDir(root.FS(), filepath.ToSlash(filepath.Join(in, e.Name())))
				if err != nil {
					continue
				}
				for _, i := range inner {
					if i.IsDir() && slices.Contains(names, strings.ToLower(i.Name())) {
						all = append(all, measured(root, place.root, filepath.Join(in, e.Name(), i.Name())))
					}
				}
			}
		}
		root.Close()
	}
	return all
}

// measured is a folder with how much is in it.
func measured(root *os.Root, place, within string) Leftover {
	l := Leftover{Place: place, Within: within}
	fs.WalkDir(root.FS(), filepath.ToSlash(within), func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if info, err := d.Info(); err == nil && info.Mode().IsRegular() {
			l.Size += info.Size()
			l.Files++
		}
		return nil
	})
	return l
}

// Delete removes what was found, and nothing its place does not hold.
func (l Leftover) Delete() error {
	if l.Place == "" || l.Within == "" || !filepath.IsLocal(l.Within) || filepath.Clean(l.Within) == "." {
		return errors.New("This is not a folder a program left behind.")
	}
	root, err := os.OpenRoot(l.Place)
	if err != nil {
		return err
	}
	defer root.Close()
	return root.RemoveAll(l.Within)
}
