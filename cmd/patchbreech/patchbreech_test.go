// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"crypto/tls"
	"encoding/hex"
	"net"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/cron"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

func TestCronNext(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	from := time.Date(2026, 10, 6, 23, 50, 0, 0, ny) // a Tuesday
	for spec, want := range map[string]time.Time{
		"0 0 5 * * *":     time.Date(2026, 10, 7, 5, 0, 0, 0, ny),
		"0 */5 * * * *":   time.Date(2026, 10, 6, 23, 55, 0, 0, ny),
		"30 15 4 1 * *":   time.Date(2026, 11, 1, 4, 15, 30, 0, ny),
		"0 0 2 * * 3":     time.Date(2026, 10, 7, 2, 0, 0, 0, ny),
		"0 0 2 * * 7":     time.Date(2026, 10, 11, 2, 0, 0, 0, ny),
		"0 0 0 13 * 5":    time.Date(2026, 10, 9, 0, 0, 0, 0, ny), // Friday comes before the 13th
		"0 0 12 29 2 *":   time.Date(2028, 2, 29, 12, 0, 0, 0, ny),
		"0 10-12 6 * 1 1": time.Date(2027, 1, 4, 6, 10, 0, 0, ny),
	} {
		c, err := cron.Parse(spec)
		if err != nil {
			t.Errorf("%q: %v", spec, err)
			continue
		}
		if got := c.Next(from); !got.Equal(want) {
			t.Errorf("%q: next = %v, want %v", spec, got, want)
		}
	}
	if c, _ := cron.Parse("0 0 0 31 2 *"); !c.Next(from).IsZero() {
		t.Error("the 31st of February should never match")
	}
	for _, bad := range []string{"0 5 * * *", "60 * * * * *", "* * * * * 8", "a * * * * *", "*/0 * * * * *"} {
		if _, err := cron.Parse(bad); err == nil {
			t.Errorf("%q should be rejected", bad)
		}
	}
}

func TestRemote(t *testing.T) {
	got := updates.ParseOpkg("luci-base - 24.10.1 - 24.10.2\nlibustream - 2024.07.28 - 2025.01.04\n\nnot a package line\n")
	want := []model.Update{
		{Provider: "opkg", Name: "libustream", Current: "2024.07.28", Target: "2025.01.04"},
		{Provider: "opkg", Name: "luci-base", Current: "24.10.1", Target: "24.10.2"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseOpkg = %+v, want %+v", got, want)
	}
	// A hostile package name must stay one word on the far side.
	x := SSH{Target{Name: "r", SSH: "admin@192.0.2.1", Sudo: true}}
	if got, want := x.command("opkg", "upgrade", "a b; reboot", "it's"), "sudo -n env LC_ALL=C DEBIAN_FRONTEND=noninteractive 'opkg' 'upgrade' 'a b; reboot' 'it'\\''s'"; got != want {
		t.Errorf("command = %s, want %s", got, want)
	}
	if got := (SSH{Target{SSH: "a@b", Port: 2222, Key: "/k"}}).base(); !reflect.DeepEqual(got[len(got)-6:], []string{"-i", "/k", "-p", "2222", "a@b", "--"}) {
		t.Errorf("ssh arguments = %v", got)
	}
}

func TestServerName(t *testing.T) {
	// A real client hello, made by this language's own TLS client.
	client, server := net.Pipe()
	go tls.Client(client, &tls.Config{ServerName: "portal.example"}).Handshake()
	server.SetReadDeadline(time.Now().Add(5 * time.Second))
	raw, name := clientHello(server)
	client.Close()
	server.Close()
	if name != "portal.example" || len(raw) < 50 {
		t.Errorf("clientHello named %q from %d bytes, want portal.example", name, len(raw))
	}
	if _, name := clientHello(strings.NewReader("GET / HTTP/1.1\r\nHost: x\r\n\r\n")); name != "" {
		t.Errorf("a plain request was read as a client hello for %q", name)
	}
	for cut := 1; cut < len(raw)-5; cut += 7 {
		serverName(raw[5 : 5+cut]) // must not panic on a short message
	}
}

func TestStretch(t *testing.T) {
	// PBKDF2-HMAC-SHA256 test vectors from RFC 7914, section 11.
	for _, c := range []struct {
		password, salt string
		rounds         int
		want           string
	}{
		{"passwd", "salt", 1, "55ac046e56e3089fec1691c22544b605f94185216dde0465e68b9d57c20dacbc49ca9cccf179b645991664b39d77ef317c71b845b1e30bd509112041d3a19783"},
		{"Password", "NaCl", 80000, "4ddcd8f60b98be21830cee5ef22701f9641a4418d04c0414aeff08876b34ab56a1d425a1225833549adb841b51c9b3176a272bdebba1d078478f62b397f33c8d"},
	} {
		if got := hex.EncodeToString(stretch([]byte(c.password), []byte(c.salt), c.rounds, 64)); got != c.want {
			t.Errorf("stretch(%q, %q, %d) = %s, want %s", c.password, c.salt, c.rounds, got, c.want)
		}
	}
}

func TestBuildOverview(t *testing.T) {
	now := time.Now()
	report := func(os string, reboot bool, updates ...model.Update) *model.Report {
		return &model.Report{OS: os, Arch: "amd64", Interval: 3600, RebootRequired: reboot, Updates: updates}
	}
	devices := []Device{
		{ID: "a", Name: "alpha", LastSeen: now, Report: report("linux", false)},
		{ID: "b", Name: "bravo", LastSeen: now, Report: report("linux", true,
			model.Update{Provider: "apt", Name: "curl", Target: "2", Security: true},
			model.Update{Provider: "apt", Name: "vim", Target: "2"},
			model.Update{Provider: "container", Name: "web", Blocked: "pinned"})},
		{ID: "c", Name: "charlie", LastSeen: now.Add(-72 * time.Hour), Report: report("windows", false, model.Update{Provider: "winget", Name: "x", Target: "2"})},
		{ID: "d", Name: "delta"},
		{ID: "e", Name: "echo", Revoked: true, LastSeen: now, Report: report("linux", false, model.Update{Provider: "apt", Name: "y", Target: "2"})},
	}
	tasks := []model.Task{
		{State: "done", Created: now}, {State: "failed", Created: now}, {State: "skipped", Created: now},
		{State: "held", Created: now}, {State: "done", Created: now.Add(-9 * 24 * time.Hour)},
	}
	o := buildOverview(devices, tasks, 0, now)
	// Charlie reported three days ago and has stopped: it is counted as
	// that alone, and what its last report said is in no other count.
	want := []int{4, 2, 1, 1, 1, 1, 1, 1, 2, 1, 2, 1}
	got := []int{o.Devices, o.Reporting, o.Waiting, o.Current, o.Pending, o.Security, o.Restart, o.Silent, o.Updates, o.Done, o.Failed, o.Open}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("overview counts = %v, want %v", got, want)
	}
	if o.Reporting+o.Silent+o.Waiting != o.Devices {
		t.Errorf("reporting, stopped and waiting are %d, %d and %d of %d devices", o.Reporting, o.Silent, o.Waiting, o.Devices)
	}
	if len(o.Kinds) != 1 || o.Kinds[0] != (overviewCount{Name: "apt", Updates: 2, Devices: 1}) || len(o.Systems) != 1 || o.Systems[0].Name != "linux" {
		t.Errorf("kinds = %+v", o.Kinds)
	}
	// By what installing takes, of the same devices in the same pass: its
	// parts are the updates pending, the stopped device's left out.
	takes := 0
	for _, n := range o.Takes {
		takes += n
	}
	if takes != o.Updates || len(o.Takes) == 0 {
		t.Errorf("by what installing takes = %v, of %d updates pending", o.Takes, o.Updates)
	}
	if len(o.Most) != 1 || o.Most[0].Name != "bravo" {
		t.Errorf("most pending = %+v", o.Most)
	}
}

func TestCodeAt(t *testing.T) {
	// Test values from RFC 6238, appendix B, for the SHA-1 key, cut to the
	// six digits that apps show.
	key := []byte("12345678901234567890")
	for at, want := range map[int64]string{59: "287082", 1111111109: "081804", 1111111111: "050471", 1234567890: "005924", 2000000000: "279037"} {
		if got := codeAt(key, uint64(at/30)); got != want {
			t.Errorf("code at %d = %s, want %s", at, got, want)
		}
	}
	secret := keyText.EncodeToString(key)
	now := time.Unix(1111111111, 0)
	if codeStep(secret, "050 471", now) == 0 {
		t.Error("the right code, with a space, was refused")
	}
	if codeStep(secret, "081804", now) == 0 {
		t.Error("the code of the step before was refused")
	}
	if codeStep(secret, "005924", now) != 0 || codeStep(secret, "", now) != 0 || codeStep("not base32!", "050471", now) != 0 {
		t.Error("a wrong code, an empty code or a bad key was accepted")
	}
}

func TestPendingReport(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	rows := pendingReport([]Device{
		{Name: "zulu", LastSeen: now, Report: &model.Report{OS: "linux", Arch: "amd64", Updates: []model.Update{{Provider: "apt", Name: "curl", Current: "1", Target: "2", Security: true}}}},
		{Name: "=cmd|x", LastSeen: now, Report: &model.Report{OS: "linux", Arch: "arm64", Updates: []model.Update{{Provider: "container", Name: "+web", Blocked: "pinned"}}}},
		{Name: "gone", Revoked: true, LastSeen: now, Report: &model.Report{Updates: []model.Update{{Provider: "apt", Name: "x", Target: "2"}}}},
		{Name: "silent"},
	})
	want := [][]string{
		{"device", "system", "last report", "kind", "name", "installed", "available", "security fix", "cannot be applied because", "installing takes", "why"},
		{"'=cmd|x", "linux arm64", "2026-01-02T03:04:05Z", "container", "'+web", "", "", "", "pinned", "", ""},
		{"zulu", "linux amd64", "2026-01-02T03:04:05Z", "apt", "curl", "1", "2", "yes", "", "may need hands", "It moves to a new major version, 1 to 2, which can change how it behaves or what it needs."},
	}
	if !reflect.DeepEqual(rows, want) {
		t.Errorf("pendingReport = %q, want %q", rows, want)
	}
}
