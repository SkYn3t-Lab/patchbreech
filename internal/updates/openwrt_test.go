// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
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
	for _, c := range []struct{ have, target string }{
		{"24.10.5", "24.10.8"}, // the newest of its own series first
		{"24.10.8", "25.12.7"}, // then the stable release
		{"25.12.1", "25.12.7"}, // behind in the stable series
		{"25.12.7", ""},        // the newest there is
		{"25.12.9", ""},        // newer than the list knows
		{"23.05.6", "25.12.7"}, // the last of an old series
		{"22.03.2", "22.03.7"},
		{"21.02.3", "25.12.7"},  // a series the list no longer has
		{"24.10.10", "25.12.7"}, // numbers are compared as numbers
	} {
		u, stable, err := openwrtNewer(c.have, openwrtList)
		switch {
		case err != nil:
			t.Errorf("%s: %v", c.have, err)
		case c.target == "" && u != nil:
			t.Errorf("%s: told of %s", c.have, u.Target)
		case c.target == "":
		case u == nil:
			t.Errorf("%s: told of nothing, want %s", c.have, c.target)
		case u.Target != c.target || u.Current != c.have || u.Provider != "openwrt" || stable != "25.12.7":
			t.Errorf("%s: %+v, want %s", c.have, *u, c.target)
		}
	}
	for _, odd := range []string{"", "<html>", `{"stable_version":"SNAPSHOT"}`, `{"versions_list":["25.12.7"]}`} {
		if u, _, err := openwrtNewer("24.10.5", odd); err == nil || u != nil {
			t.Errorf("a list that reads %q: %+v, %v", odd, u, err)
		}
	}
}

// openwrtMachine answers as a machine that runs OpenWrt does.
type openwrtMachine struct {
	release string // the text of /etc/openwrt_release
	list    string // what the fetch prints, or nothing when it fails
	fetched int

	ran      []string
	download error  // what the tool that builds the image ends with
	after    string // the release it runs once an image was written
	settings string // what it hands over as its settings
	said     string // what the tool wrote when it did not write the image
	down     int    // how many times it does not answer after that
	cutOff   bool   // no internet from the moment a release was written
}

func (m *openwrtMachine) Run(_ context.Context, name string, args ...string) (string, error) {
	line := name + " " + strings.Join(args, " ")
	m.ran = append(m.ran, line)
	switch {
	case strings.HasPrefix(line, "owut download"):
		return "", m.download
	case strings.Contains(line, "sysupgrade -b"):
		if m.settings == "" {
			return "half of a secret", errors.New("exit status 1: half of a secret")
		}
		return m.settings, nil
	case strings.Contains(line, "owut install --image"):
		if m.after != "" {
			m.release = openwrtReleaseFile("OpenWrt", m.after)
		} else {
			m.down = 0
		}
		return "", nil
	case strings.Contains(line, "patchbreech-install.log"):
		return m.said, nil
	case strings.Contains(line, "command -v owut"), name == "rm":
		return "", nil
	case line == "cat /proc/sys/kernel/hostname":
		return "a router/../x\n", nil
	case name == "cat" && len(args) == 1 && args[0] == "/etc/openwrt_release":
		if m.down > 0 && strings.Contains(strings.Join(m.ran, "\n"), "owut install") {
			m.down--
			return "", errors.New("ssh: no route to host")
		}
		if m.release == "" {
			return "", errors.New("cat: can't open '/etc/openwrt_release': No such file or directory")
		}
		return m.release, nil
	case name == "sh" && strings.Contains(strings.Join(args, " "), openwrtVersions):
		m.fetched++
		if m.list == "" || m.cutOff && strings.Contains(strings.Join(m.ran, "\n"), "owut install --image") {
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
	if err != nil || len(got) != 1 || got[0].Name != "openwrt" || got[0].Current != "24.10.5" || got[0].Target != "24.10.8" || got[0].Blocked != "" {
		t.Fatalf("a machine on 24.10.5: %+v, %v", got, err)
	}
	// What owut does not run on is told how, and of the stable release.
	m.release = openwrtReleaseFile("OpenWrt", "22.03.2")
	if got, err := p.Scan(ctx); err != nil || len(got) != 1 || !strings.HasPrefix(got[0].Blocked, openwrtByImage) || !strings.HasSuffix(got[0].Blocked, "is 25.12.7") {
		t.Errorf("a machine on 22.03.2: %+v, %v", got, err)
	}
	// An agent on the device itself would be written over.
	if why := (openwrtProvider{hostos.Local{}}).stands("24.10.5"); why != openwrtByAnother {
		t.Errorf("on the device itself: %q", why)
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

// A router that has just restarted may have no way out yet, so the list of
// releases cannot be read. What it runs says that the install worked.
func TestAnInstalledReleaseOfOpenWrtIsConfirmedWithoutTheInternet(t *testing.T) {
	waits, folder := openwrtWaits, OpenWrtSettings
	defer func() { openwrtWaits, OpenWrtSettings = waits, folder }()
	openwrtWaits.every, openwrtWaits.most = time.Millisecond, 200*time.Millisecond
	OpenWrtSettings = filepath.Join(t.TempDir(), "settings")
	for after, want := range map[string]string{"24.10.8": "installed", "24.10.5": "failed"} {
		m := &openwrtMachine{release: openwrtReleaseFile("OpenWrt", "24.10.5"), list: openwrtList, after: after, settings: "\x1f\x8bsettings", down: 3, cutOff: true}
		h := Host{List: []Provider{openwrtProvider{m}}, Admin: true, NeedsReboot: func(context.Context) bool { return false }, Reboot: func(context.Context) (string, error) { return "", nil }}
		_, steps := RunTask(context.Background(), model.Task{Steps: []model.Step{
			{Kind: "apply", Select: &model.Selection{Mode: "all", Providers: []string{"openwrt"}}},
			{Kind: "reboot", IfRequired: true},
		}}, model.Caps{Root: true, Reboot: true}, h)
		if len(steps) == 0 || len(steps[0].Items) != 1 || steps[0].Items[0].Status != want || (steps[0].Status == "ok") != (want == "installed") {
			t.Errorf("it runs %s afterward: %+v", after, steps)
		}
	}
}

func TestAReleaseOfOpenWrtIsInstalledFromAnotherMachine(t *testing.T) {
	waits, folder := openwrtWaits, OpenWrtSettings
	defer func() { openwrtWaits, OpenWrtSettings = waits, folder }()
	openwrtWaits.every, openwrtWaits.most = time.Millisecond, 200*time.Millisecond
	OpenWrtSettings = filepath.Join(t.TempDir(), "settings")
	may := context.WithValue(context.Background(), restartGiven{}, true)
	router := func() *openwrtMachine {
		return &openwrtMachine{release: openwrtReleaseFile("OpenWrt", "24.10.5"), list: openwrtList, after: "24.10.8", settings: "\x1f\x8bsettings", down: 3}
	}
	want := []model.Update{{Provider: "openwrt", Name: "openwrt", Current: "24.10.5", Target: "24.10.8"}}
	wrote := func(m *openwrtMachine) bool {
		return strings.Contains(strings.Join(m.ran, "\n"), "owut install --image")
	}

	m := router()
	if err := (openwrtProvider{m}).Apply(may, want); err != nil || !wrote(m) || !slices.Contains(m.ran, "owut download --force --version-to 24.10.8 --image "+openwrtImage) {
		t.Errorf("%v, ran %q", err, m.ran)
	}
	kept, _ := os.ReadDir(OpenWrtSettings)
	if len(kept) != 1 || !strings.HasPrefix(kept[0].Name(), "a-router-..-x-24.10.5-") {
		t.Fatalf("the settings kept: %v", kept)
	}
	if b, _ := os.ReadFile(filepath.Join(OpenWrtSettings, kept[0].Name())); string(b) != m.settings {
		t.Errorf("the settings read %q", b)
	}

	// A job that may not restart the device changes nothing on it.
	m = router()
	if err := (openwrtProvider{m}).Apply(context.Background(), want); err == nil || !strings.Contains(err.Error(), "may restart it") || len(m.ran) != 0 {
		t.Errorf("%v, ran %q", err, m.ran)
	}
	// Nor does an image that could not be had, or settings that could not
	// be saved; and no part of the settings is in what is said.
	m = router()
	m.download = errors.New("exit status 1: packages missing")
	if err := (openwrtProvider{m}).Apply(may, want); err == nil || !strings.Contains(err.Error(), "packages missing") || wrote(m) {
		t.Errorf("%v, ran %q", err, m.ran)
	}
	m = router()
	m.settings = ""
	if err := (openwrtProvider{m}).Apply(may, want); err == nil || !strings.Contains(err.Error(), "could not be saved") || strings.Contains(err.Error(), "secret") || wrote(m) {
		t.Errorf("%v, ran %q", err, m.ran)
	}
	// It comes back with what it had, never comes back, or was not written.
	m = router()
	m.after = "24.10.5"
	if err := (openwrtProvider{m}).Apply(may, want); err == nil || !strings.Contains(err.Error(), "restarted and runs 24.10.5, not 24.10.8. Its settings") {
		t.Errorf("%v", err)
	}
	m = router()
	m.down = 1 << 30
	if err := (openwrtProvider{m}).Apply(may, want); err == nil || !strings.Contains(err.Error(), "has not answered since") {
		t.Errorf("%v", err)
	}
	m = router()
	m.after, m.said = "", "Image check failed"
	if err := (openwrtProvider{m}).Apply(may, want); err == nil || !strings.Contains(err.Error(), "runs 24.10.5 as before: Image check failed") {
		t.Errorf("%v", err)
	}
}
