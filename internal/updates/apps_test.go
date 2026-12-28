// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"maps"
	"strings"
	"testing"
)

func TestMenuName(t *testing.T) {
	for entry, want := range map[string]string{
		"[Desktop Entry]\nType=Application\nName=Image Editor\nName[de]=Bildbearbeitung\n[Desktop Action new]\nName=New Window\n": "Image Editor",
		"[Desktop Entry]\nName=Hidden One\nType=Application\nNoDisplay=true\n":                                                    "",
		"[Desktop Entry]\nName=A Page\nType=Link\n":                                                                               "",
		"nothing": "",
	} {
		if got := menuName(strings.NewReader(entry)); got != want {
			t.Errorf("%q is called %q, want %q", entry, got, want)
		}
	}
}

func TestWhichPackageAnEntryIsOf(t *testing.T) {
	asked := []string{"/usr/share/applications/a.desktop", "/usr/share/applications/b.desktop"}
	for kind, c := range map[string]struct {
		out  string
		want map[string]string
	}{
		"apt":    {"image-editor: " + asked[0] + "\nlib-b:amd64: " + asked[1] + "\ndpkg-query: no path found matching pattern /x\n", map[string]string{asked[0]: "image-editor", asked[1]: "lib-b"}},
		"rpm":    {"image-editor\nfile " + asked[1] + " is not owned by any package\n", map[string]string{asked[0]: "image-editor"}},
		"pacman": {asked[0] + " is owned by image-editor 3.0.4-2\nerror: No package owns " + asked[1] + "\n", map[string]string{asked[0]: "image-editor"}},
		"apk":    {asked[0] + " is owned by image-editor-3.0.4-r1\n", map[string]string{asked[0]: "image-editor"}},
	} {
		for _, p := range packageOwners {
			if p.kind == kind {
				if got := p.read(c.out, asked); !maps.Equal(got, c.want) {
					t.Errorf("%s: %v, want %v", kind, got, c.want)
				}
			}
		}
	}
}
