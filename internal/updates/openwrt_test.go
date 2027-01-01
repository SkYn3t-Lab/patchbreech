// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"encoding/json"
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
		{"24.10.5", "25.12.7"}, // from the series before the stable one in one step
		{"24.10.8", "25.12.7"},
		{"25.12.1", "25.12.7"}, // behind in the stable series
		{"25.12.7", ""},        // the newest there is
		{"25.12.9", ""},        // newer than the list knows
		{"23.05.0", "24.10.8"}, // from further back one series at a time
		{"22.03.2", "23.05.6"},
		{"21.02.3", "22.03.7"},  // a series the list no longer has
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

// openwrtWrites is in the command that writes the image, and in no other.
const openwrtWrites = "sleep 3; sysupgrade " + openwrtImage

// openwrtPublished is what OpenWrt publishes of one target, cut down.
const openwrtPublished = `{"default_packages":["dropbear"],"profiles":{
"example_box":{"supported_devices":["example,box"],"images":[{"name":"openwrt-x-example_box-squashfs-sysupgrade.bin","type":"sysupgrade","filesystem":"squashfs","sha256":"cdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcd"}]},
"example_box-ubi":{"supported_devices":["example,box-ubi"],"device_packages":["kmod-usb3"],"images":[
 {"name":"openwrt-x-example_box-ubi-initramfs-recovery.itb","type":"kernel","filesystem":"initramfs","sha256":"cdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcd"},
 {"name":"openwrt-x-example_box-ubi-squashfs-sysupgrade.itb","type":"sysupgrade","filesystem":"squashfs","sha256":"abababababababababababababababababababababababababababababababab"}]}}}`

// openwrtMachine answers as a machine that runs OpenWrt does.
type openwrtMachine struct {
	release string // the text of /etc/openwrt_release
	list    string // what the fetch prints, or nothing when it fails
	fetched int

	ran      []string
	board    string            // what it says it is, or an emulated computer
	sum      string            // what its image adds up to, or what OpenWrt publishes
	check    error             // what sysupgrade says of the image
	top      string            // packages no other one needs
	owners   map[string]string // the package behind a file
	serves   string            // programs it gets its names from and is reached by
	missing  []string          // what each try to put packages back leaves missing
	offline  int               // how many of those find no internet
	after    string            // the release it runs once an image was written
	settings string            // what it hands over as its settings
	said     string            // what the tool wrote when it did not write the image
	down     int               // how many times it does not answer after that
	cutOff   bool              // no internet from the moment a release was written
}

func (m *openwrtMachine) Run(_ context.Context, name string, args ...string) (string, error) {
	line := name + " " + strings.Join(args, " ")
	m.ran = append(m.ran, line)
	switch {
	case line == "ubus call system board":
		if m.board != "" {
			return m.board, nil
		}
		return `{"board_name":"example,box-ubi","rootfs_type":"squashfs","release":{"target":"mediatek/mt7622"}}`, nil
	case line == "ubus call network.interface dump":
		return `{"interface":[{"interface":"lan","proto":"static","device":"br-lan","l3_device":"br-lan","route":[]},
			{"interface":"wan","proto":"qmi","device":"wwan0","l3_device":"wwan0","route":[{"target":"0.0.0.0","mask":0}]}]}`, nil
	case name == "test":
		return "", errors.New("exit status 1")
	case strings.Contains(line, "profiles.json"):
		return openwrtPublished, nil
	case strings.HasSuffix(line, ".manifest"):
		return "base-files - 1\nluci - 2\nlibubox20240329 - 3\n", nil
	case strings.Contains(line, openwrtTop):
		return m.top, nil
	case strings.Contains(line, openwrtServers):
		return m.serves, nil
	case strings.Contains(line, openwrtDrivers):
		return "qmi_wwan\n", nil
	case strings.Contains(line, openwrtOwners):
		for file, owner := range m.owners {
			if strings.Contains(line, file) {
				return owner + "\n", nil
			}
		}
		return "", nil
	case strings.Contains(line, openwrtPutBack):
		if m.offline > 0 {
			m.offline--
			return "", errors.New("exit status 9")
		}
		return strings.Join(m.missing, "\n"), nil
	case strings.Contains(line, "sh "+openwrtImage+" "):
		return "", nil
	case line == "sha256sum "+openwrtImage:
		if m.sum != "" {
			return m.sum + "  x\n", nil
		}
		return strings.Repeat("ab", 32) + "  x\n", nil
	case line == "sysupgrade -T "+openwrtImage:
		return "", m.check
	case strings.Contains(line, "sysupgrade -b"):
		if m.settings == "" {
			return "half of a secret", errors.New("exit status 1: half of a secret")
		}
		return m.settings, nil
	case strings.Contains(line, openwrtWrites):
		if m.after != "" {
			m.release = openwrtReleaseFile("OpenWrt", m.after)
		} else {
			m.down = 0
		}
		return "", nil
	case strings.Contains(line, "patchbreech-install.log"):
		return m.said, nil
	case name == "rm":
		return "", nil
	case line == "cat /proc/sys/kernel/hostname":
		return "a router/../x\n", nil
	case name == "cat" && len(args) == 1 && args[0] == "/etc/openwrt_release":
		if m.down > 0 && strings.Contains(strings.Join(m.ran, "\n"), openwrtWrites) {
			m.down--
			return "", errors.New("ssh: no route to host")
		}
		if m.release == "" {
			return "", errors.New("cat: can't open '/etc/openwrt_release': No such file or directory")
		}
		return m.release, nil
	case name == "sh" && strings.Contains(strings.Join(args, " "), openwrtVersions):
		m.fetched++
		if m.list == "" || m.cutOff && strings.Contains(strings.Join(m.ran, "\n"), openwrtWrites) {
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
	if err != nil || len(got) != 1 || got[0].Name != "openwrt" || got[0].Current != "24.10.5" || got[0].Target != "25.12.7" || got[0].Blocked != "" {
		t.Fatalf("a machine on 24.10.5: %+v, %v", got, err)
	}
	// An agent on the device itself would be written over.
	if why := (openwrtProvider{hostos.Local{}}).stands(); why != openwrtByAnother {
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
	openwrtWaits.every, openwrtWaits.most, openwrtWaits.online = time.Millisecond, 200*time.Millisecond, 50*time.Millisecond
	OpenWrtSettings = filepath.Join(t.TempDir(), "settings")
	for after, want := range map[string]string{"25.12.7": "installed", "24.10.5": "failed"} {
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
	openwrtWaits.every, openwrtWaits.most, openwrtWaits.online = time.Millisecond, 200*time.Millisecond, 50*time.Millisecond
	OpenWrtSettings = filepath.Join(t.TempDir(), "settings")
	may := context.WithValue(context.Background(), restartGiven{}, true)
	router := func() *openwrtMachine {
		return &openwrtMachine{release: openwrtReleaseFile("OpenWrt", "24.10.5"), list: openwrtList, after: "25.12.7", settings: "\x1f\x8bsettings", down: 3}
	}
	want := []model.Update{{Provider: "openwrt", Name: "openwrt", Current: "24.10.5", Target: "25.12.7"}}
	wrote := func(m *openwrtMachine) bool {
		return strings.Contains(strings.Join(m.ran, "\n"), openwrtWrites)
	}

	m := router()
	if err := (openwrtProvider{m}).Apply(may, want); err != nil || !wrote(m) || !slices.Contains(m.ran, "sysupgrade -T "+openwrtImage) {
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
	m.sum = strings.Repeat("cd", 32)
	if err := (openwrtProvider{m}).Apply(may, want); err == nil || !strings.Contains(err.Error(), "does not have the sum OpenWrt publishes") || wrote(m) {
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
	if err := (openwrtProvider{m}).Apply(may, want); err == nil || !strings.Contains(err.Error(), "restarted and runs 24.10.5, not 25.12.7. Its settings") {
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

// What somebody added is put back, and what cannot be is said, though the
// release is installed. A device that would not be back on the internet
// without an added package is left alone.
func TestThePackagesOfAnOpenWrtDeviceArePutBack(t *testing.T) {
	waits, folder := openwrtWaits, OpenWrtSettings
	defer func() { openwrtWaits, OpenWrtSettings = waits, folder }()
	openwrtWaits.every, openwrtWaits.most, openwrtWaits.online = time.Millisecond, 200*time.Millisecond, 50*time.Millisecond
	OpenWrtSettings = filepath.Join(t.TempDir(), "settings")
	may := context.WithValue(context.Background(), restartGiven{}, true)
	to := []model.Update{{Provider: "openwrt", Name: "openwrt", Current: "24.10.5", Target: "25.12.7"}}
	// The image's own, the device's own, and two that somebody added.
	const top = "base-files base-files\nlibubox libubox20240329\nkmod-usb3 kmod-usb3\ndropbear dropbear\nlibustream-openssl libustream-openssl20201210\ntcpdump tcpdump\n$(reboot) x\n"
	for name, c := range map[string]struct {
		change func(*openwrtMachine)
		err    string // what the install says, or nothing
		wrote  bool
	}{
		"all are back":       {func(*openwrtMachine) {}, "", true},
		"after some waiting": {func(m *openwrtMachine) { m.offline = 3 }, "", true},
		"one is gone":        {func(m *openwrtMachine) { m.missing = []string{"tcpdump"} }, "could not be put back, which OpenWrt may call something else in it or no longer have: tcpdump", true},
		"never online":       {func(m *openwrtMachine) { m.offline = 1 << 30 }, "are not back: libustream-openssl, tcpdump", true},
		"its modem":          {func(m *openwrtMachine) { m.owners = map[string]string{"proto/qmi": "tcpdump"} }, "its way to the internet needs the package tcpdump", false},
		"its driver":         {func(m *openwrtMachine) { m.owners = map[string]string{"/qmi[-_]wwan": "tcpdump"} }, "its way to the internet needs the package tcpdump", false},
		"its name server":    {func(m *openwrtMachine) { m.serves, m.owners = "smartdns\n", map[string]string{"/smartdns$": "tcpdump"} }, "from the package tcpdump", false},
		"the image's driver": {func(m *openwrtMachine) { m.owners = map[string]string{"proto/qmi": "base-files"} }, "", true},
		"another device": {func(m *openwrtMachine) {
			m.board = `{"board_name":"nobody,knows","release":{"target":"mediatek/mt7622"}}`
		}, "does not name one image", false},
		"an image refused": {func(m *openwrtMachine) { m.check = errors.New("exit status 1: Device not supported") }, "the device's own check refused the image", false},
	} {
		m := &openwrtMachine{release: openwrtReleaseFile("OpenWrt", "24.10.5"), list: openwrtList, after: "25.12.7", settings: "\x1f\x8bsettings", down: 3, top: top}
		c.change(m)
		err := (openwrtProvider{m}).Apply(may, to)
		if c.err == "" && err != nil || c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)) {
			t.Errorf("%s: %v", name, err)
		}
		ran := strings.Join(m.ran, "\n")
		if strings.Contains(ran, openwrtWrites) != c.wrote {
			t.Errorf("%s: written: %v", name, !c.wrote)
		}
		if c.wrote && !strings.HasSuffix(ran, " sh libustream-openssl tcpdump") {
			t.Errorf("%s: the last command was %q", name, m.ran[len(m.ran)-1])
		}
		if !strings.Contains(ran, "-example_box-ubi-squashfs-sysupgrade.itb") && name != "another device" && !strings.HasPrefix(name, "its ") {
			t.Errorf("%s: not the image of this device: %q", name, ran)
		}
	}
}

// The one image for any computer is chosen by how it starts and by its disk.
func TestTheImageOfAnEmulatedOpenWrtDevice(t *testing.T) {
	sum := strings.Repeat("ab", 32)
	var l openwrtProfiles
	if err := json.Unmarshal([]byte(`{"profiles":{"generic":{"supported_devices":[],"images":[
		{"name":"openwrt-s.img.gz","type":"combined","filesystem":"squashfs","sha256":"`+sum+`"},{"name":"openwrt-se.img.gz","type":"combined-efi","filesystem":"squashfs","sha256":"`+sum+`"},
		{"name":"openwrt-e.img.gz","type":"combined","filesystem":"ext4","sha256":"`+sum+`"},{"name":"openwrt-r.img.gz","type":"rootfs","filesystem":"ext4","sha256":"`+sum+`"}]}}}`), &l); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		b    openwrtBoard
		want string
	}{
		{openwrtBoard{Board: "pc", Filesystem: "ext4"}, "openwrt-e.img.gz"},
		{openwrtBoard{Board: "pc", Filesystem: "squashfs"}, "openwrt-s.img.gz"},
		{openwrtBoard{Board: "pc", Filesystem: "squashfs", efi: true}, "openwrt-se.img.gz"},
		{openwrtBoard{Board: "pc"}, ""}, // two would do, so neither is taken
	} {
		p, err := l.of(c.b)
		if err != nil {
			t.Fatal(err)
		}
		if got, _, err := p.image(c.b); got != c.want || (err == nil) != (c.want != "") {
			t.Errorf("%+v: %q, %v", c.b, got, err)
		}
	}
}
