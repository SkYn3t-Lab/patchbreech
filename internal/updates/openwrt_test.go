// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package updates

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// openwrtList is the file OpenWrt publishes, as it read on 2026-12-23 with
// the releases before 22.03 left out.
const openwrtList = `{
"stable_version": "25.12.7",
"oldstable_version": "24.10.8",
"upcoming_version": "",
"versions_list": ["25.12.7","25.12.6","25.12.1","25.12.0-rc5","25.12.0","24.10.8","24.10.7","24.10.5","24.10.0-rc7","24.10.0","23.05.6","23.05.5","23.05.0","22.03.7"]
}`

func TestAnOpenWrtReleaseIsMeasuredAgainstTheListOpenWrtPublishes(t *testing.T) {
	for _, c := range []struct{ have, target, says string }{
		{"24.10.5", "24.10.8", "The stable release of OpenWrt is 25.12.7"}, // the newest of its own series first
		{"24.10.8", "25.12.7", ""}, // then the stable release
		{"25.12.1", "25.12.7", ""}, // behind in the stable series
		{"25.12.7", "", ""},        // the newest there is
		{"25.12.9", "", ""},        // newer than the list knows
		{"23.05.6", "25.12.7", ""}, // the last of an old series
		{"22.03.2", "22.03.7", "The stable release of OpenWrt is 25.12.7"},
		{"21.02.3", "25.12.7", ""},  // a series the list no longer has
		{"24.10.10", "25.12.7", ""}, // numbers are compared as numbers
	} {
		u, err := openwrtNewer(c.have, openwrtList)
		switch {
		case err != nil:
			t.Errorf("%s: %v", c.have, err)
		case c.target == "" && u != nil:
			t.Errorf("%s: told of %s", c.have, u.Target)
		case c.target == "":
		case u == nil:
			t.Errorf("%s: told of nothing, want %s", c.have, c.target)
		case u.Target != c.target || u.Current != c.have || u.Provider != "openwrt" || !strings.HasPrefix(u.Blocked, openwrtByImage) ||
			strings.HasSuffix(u.Blocked, c.says) != true || (c.says == "") != (u.Blocked == openwrtByImage):
			t.Errorf("%s: %+v, want %s and %q", c.have, *u, c.target, c.says)
		}
	}
	for _, odd := range []string{"", "<html>", `{"stable_version":"SNAPSHOT"}`, `{"versions_list":["25.12.7"]}`} {
		if u, err := openwrtNewer("24.10.5", odd); err == nil || u != nil {
			t.Errorf("a list that reads %q: %+v, %v", odd, u, err)
		}
	}
}

// openwrtMachine answers as a machine that runs OpenWrt does.
type openwrtMachine struct {
	release string // the text of /etc/openwrt_release
	list    string // what the fetch prints, or nothing when it fails
	fetched int
}

func (m *openwrtMachine) Run(_ context.Context, name string, args ...string) (string, error) {
	switch {
	case name == "cat" && len(args) == 1 && args[0] == "/etc/openwrt_release":
		if m.release == "" {
			return "", errors.New("cat: can't open '/etc/openwrt_release': No such file or directory")
		}
		return m.release, nil
	case name == "sh" && strings.Contains(strings.Join(args, " "), openwrtVersions):
		m.fetched++
		if m.list == "" {
			return "", errors.New("exit status 4")
		}
		return m.list, nil
	}
	return "", errors.New("not a command of this machine: " + name)
}

func openwrtReleaseFile(id, release string) string {
	return "DISTRIB_ID='" + id + "'\nDISTRIB_RELEASE='" + release + "'\nDISTRIB_REVISION='r28427-6df0e3d02a'\nDISTRIB_TARGET='mediatek/mt7622'\nDISTRIB_ARCH='aarch64_cortex-a53'\n"
}

func TestAScanOfOpenWrtSaysWhenANewerReleaseExists(t *testing.T) {
	ctx := context.Background()
	m := &openwrtMachine{release: openwrtReleaseFile("OpenWrt", "24.10.5"), list: openwrtList}
	p := openwrtProvider{m}
	if !p.Present(ctx) {
		t.Fatal("a machine that runs OpenWrt is not taken for one")
	}
	got, err := p.Scan(ctx)
	if err != nil || len(got) != 1 || got[0].Name != "openwrt" || got[0].Current != "24.10.5" || got[0].Target != "24.10.8" || got[0].Blocked == "" {
		t.Fatalf("a machine on 24.10.5: %+v, %v", got, err)
	}
	// Nothing here installs a release.
	if _, can := Provider(p).(Applier); can {
		t.Error("the kind openwrt can be asked to install")
	}
	// The newest release: nothing pending, and no error.
	m.release = openwrtReleaseFile("OpenWrt", "25.12.7")
	if got, err := p.Scan(ctx); err != nil || len(got) != 0 {
		t.Errorf("a machine on the stable release: %+v, %v", got, err)
	}
	// A snapshot is measured against nothing, and nothing is fetched for it.
	before := m.fetched
	m.release = openwrtReleaseFile("OpenWrt", "SNAPSHOT")
	if got, err := p.Scan(ctx); err != nil || len(got) != 0 || m.fetched != before {
		t.Errorf("a snapshot: %+v, %v, fetched %d times", got, err, m.fetched-before)
	}
	// The list cannot be fetched: that is an error, never "nothing pending".
	m.release, m.list = openwrtReleaseFile("OpenWrt", "24.10.5"), ""
	if got, err := p.Scan(ctx); err == nil || got != nil || !strings.Contains(err.Error(), "could not be fetched") {
		t.Errorf("without the list: %+v, %v", got, err)
	}
	// A system built from OpenWrt under its own name, and a machine that is
	// not OpenWrt at all, are not asked.
	for _, release := range []string{openwrtReleaseFile("ImmortalWrt", "24.10.4"), ""} {
		if (openwrtProvider{&openwrtMachine{release: release, list: openwrtList}}).Present(ctx) {
			t.Errorf("taken for OpenWrt: %q", release)
		}
	}
}
