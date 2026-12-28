// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// The samples below are what the real programs printed on the test
// machines, shortened.

func TestDnfAdvisories(t *testing.T) {
	out := `CVE-2024-3661   Moderate/Sec.  NetworkManager-1:1.48.10-5.el9_5.x86_64
RLSA-2025:0377  Moderate/Sec.  NetworkManager-1:1.48.10-5.el9_5.x86_64
RHSA-2025:0377  Moderate/Sec.  NetworkManager-1:1.48.10-5.el9_5.x86_64
CC-BY-4.0       Moderate/Sec.  NetworkManager-1:1.48.10-5.el9_5.x86_64
CVE-2025-9615   Low/Sec.       NetworkManager-1:1.54.3-2.el9.x86_64
CVE-2026-10805  Important/Sec. NetworkManager-1:1.54.3-5.el9_8.x86_64
CVE-2026-10805  Important/Sec. NetworkManager-libnm-1:1.54.3-5.el9_8.x86_64
CVE-2024-1111   Low/Sec.       python3-libs-3.9.18-3.el9_4.1.x86_64
`
	list := parseDnfAdvisories(out)
	nm := list["NetworkManager.x86_64"]
	if nm == nil || strings.Join(nm.cves, " ") != "CVE-2024-3661 CVE-2025-9615 CVE-2026-10805" || nm.severity != "important" {
		t.Errorf("NetworkManager: %+v", nm)
	}
	if f := list["NetworkManager-libnm.x86_64"]; f == nil || len(f.cves) != 1 {
		t.Errorf("NetworkManager-libnm: %+v", f)
	}
	if f := list["python3-libs.x86_64"]; f == nil || f.severity != "low" {
		t.Errorf("python3-libs: %+v", f)
	}
	found := []model.Update{{Provider: "dnf", Name: "NetworkManager.x86_64"}, {Provider: "dnf", Name: "zlib.x86_64"}}
	list.mark(found, byName)
	if !found[0].Security || len(found[0].CVEs) != 3 || found[1].Security || found[1].CVEs != nil {
		t.Errorf("marked: %+v", found)
	}
}

func TestDnf5Advisories(t *testing.T) {
	out := `[{"advisory_name":"FEDORA-2026-1","advisory_type":"security","advisory_severity":"Critical","advisory_buildtime":1,
	"nevra":"openssl-libs-1:3.2.2-3.fc41.x86_64","references":[{"reference_id":"CVE-2026-0001","reference_type":"cve"},{"reference_id":"2300001","reference_type":"bugzilla"}]}]`
	f := parseDnf5Advisories(out)["openssl-libs.x86_64"]
	if f == nil || !reflect.DeepEqual(f.cves, []string{"CVE-2026-0001"}) || f.severity != "critical" {
		t.Errorf("dnf 5: %+v", f)
	}
	if len(parseDnf5Advisories("not json")) != 0 {
		t.Error("something was read from what is not a list")
	}
}

func TestNevraKey(t *testing.T) {
	for in, want := range map[string]string{
		"NetworkManager-1:1.48.10-5.el9_5.x86_64": "NetworkManager.x86_64",
		"python3-libs-3.9.18-3.el9_4.1.x86_64":    "python3-libs.x86_64",
		"tzdata-2026a-1.el9.noarch":               "tzdata.noarch",
		"nonsense":                                "",
	} {
		if got := nevraKey(in); got != want {
			t.Errorf("nevraKey(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestZypperFixes(t *testing.T) {
	patches := `<?xml version='1.0'?>
<stream>
<update-status version="0.6">
<update-list>
<update kind="patch" name="openSUSE-SLE-15.6-2024-2222" edition="1" arch="noarch" status="needed" category="recommended" severity="important"><issue-list><issue type="bugzilla" id="1212476"><title>x</title></issue></issue-list></update>
<update kind="patch" name="openSUSE-SLE-15.6-2026-1980" edition="1" arch="noarch" status="needed" category="security" severity="important"><summary>Security update for cloud-init</summary><issue-list><issue type="bugzilla" id="1233649"><title>y</title></issue><issue type="cve" id="CVE-2024-11584"><title>z</title></issue><issue type="cve" id="CVE-2024-6174"/></issue-list></update>
<update kind="patch" name="openSUSE-SLE-15.6-2026-1715" edition="1" arch="noarch" status="needed" category="security" severity="moderate"><issue-list><issue type="cve" id="CVE-2026-6100"/></issue-list></update>
</update-list>
</update-status>
</stream>`
	about := securityPatches(patches)
	if len(about) != 2 {
		t.Fatalf("patches kept: %v", about)
	}
	info := `Information for patch openSUSE-SLE-15.6-2026-1980:
--------------------------------------------------
Severity    : important
Conflicts   : [28]
    cloud-init.noarch < 25.1.3-150400.15.7.6
    srcpackage:cloud-init < 25.1.3-150400.15.7.6
Information for patch openSUSE-SLE-15.6-2026-1715:
--------------------------------------------------
Conflicts   : [67]
    python3.x86_64 < 3.6.15-150300.10.100.1
    libpython3_6m1_0.x86_64 < 3.6.15-150300.10.100.1
`
	secure, list := zypperFixes(about, info)
	if !secure["cloud-init"] || !secure["python3"] || secure["xz"] {
		t.Errorf("secure = %v", secure)
	}
	if f := list["cloud-init"]; f == nil || strings.Join(f.cves, " ") != "CVE-2024-11584 CVE-2024-6174" || f.severity != "important" {
		t.Errorf("cloud-init: %+v", f)
	}
	if f := list["libpython3_6m1_0"]; f == nil || strings.Join(f.cves, " ") != "CVE-2026-6100" || f.severity != "moderate" {
		t.Errorf("libpython: %+v", f)
	}
}

func TestPkgAudit(t *testing.T) {
	out := `sudo-1.9.5 is vulnerable:
  sudo -- Multiple vulnerabilities
  CVE: CVE-2021-3156
  WWW: https://vuxml.FreeBSD.org/freebsd/f3cf4b33-6013-11eb-9a0e-206a8a720317.html

  sudo -- privilege escalation vulnerability through host and chroot options
  CVE: CVE-2025-32463
  CVE: CVE-2025-32462
  WWW: https://vuxml.FreeBSD.org/freebsd/24f4b495-56a1-11f0-9621-93abbef07693.html

nameless-1.0 is vulnerable:
  nameless -- a problem with no number
  WWW: https://vuxml.FreeBSD.org/freebsd/x.html

2 problem(s) in 2 package(s) found.
`
	got := parsePkgAudit(out)
	if strings.Join(got["sudo-1.9.5"], " ") != "CVE-2021-3156 CVE-2025-32462 CVE-2025-32463" {
		t.Errorf("sudo: %v", got["sudo-1.9.5"])
	}
	if ids, ok := got["nameless-1.0"]; !ok || len(ids) != 0 {
		t.Errorf("a problem without a number: %v %v", ids, ok)
	}
	if len(parsePkgAudit("0 problem(s) in 0 package(s) found.\n")) != 0 {
		t.Error("a clean audit read as a problem")
	}
	if got := notIn([]string{"a", "b", "c"}, []string{"b"}); strings.Join(got, "") != "ac" {
		t.Errorf("notIn = %v", got)
	}
}

func TestChangelogFixes(t *testing.T) {
	text := `Get:1 https://changelogs.ubuntu.com curl 8.5.0-2ubuntu10.9 Changelog [47.0 kB]
curl (8.5.0-2ubuntu10.9) noble-security; urgency=medium

  * SECURITY UPDATE: something
    - debian/patches/CVE-2026-1965.patch: fix it.
    - CVE-2026-1965

 -- Somebody <s@example.com>  Mon, 31 Aug 2026 09:19:49 -0300

curl (8.5.0-2ubuntu10.8) noble; urgency=medium

  * A fix with no number (LP: #2104373)

 -- Somebody <s@example.com>  Tue, 03 Mar 2026 12:37:33 +0100

curl (8.5.0-2ubuntu10.7) noble-security; urgency=medium

  * SECURITY UPDATE: two more
    - CVE-2025-14017
    - CVE-2025-13034

 -- Somebody <s@example.com>  Tue, 03 Feb 2026 12:37:33 +0100

curl (8.5.0-2ubuntu10.6) noble-security; urgency=medium

  * SECURITY UPDATE: already installed
    - CVE-2024-0853
`
	ids, ok := changelogFixes(text, "8.5.0-2ubuntu10.6", "8.5.0-2ubuntu10.9")
	if !ok || strings.Join(ids, " ") != "CVE-2025-13034 CVE-2025-14017 CVE-2026-1965" {
		t.Errorf("fixes = %v %v", ids, ok)
	}
	// Installed between two entries: only what is newer counts.
	if ids, _ := changelogFixes(text, "8.5.0-2ubuntu10.7+local1", "8.5.0-2ubuntu10.9"); strings.Join(ids, " ") != "CVE-2026-1965" {
		t.Errorf("between entries = %v", ids)
	}
	// The changelog of some other version says nothing about this update.
	if _, ok := changelogFixes(text, "1.0", "9.9"); ok {
		t.Error("a changelog for another version was believed")
	}
	if _, ok := changelogFixes("E: Failed to fetch\n", "1", "2"); ok {
		t.Error("an error was read as a changelog")
	}
}

func TestDebCompare(t *testing.T) {
	// Each pair is older, newer.
	for _, p := range [][2]string{
		{"1.0", "1.1"},
		{"1.9", "1.10"},
		{"1.0-1", "1.0-2"},
		{"1.0", "1.0-1"},
		{"2.0", "1:1.0"},
		{"1.0~rc1", "1.0"},
		{"1.0~rc1", "1.0~rc2"},
		{"1.0", "1.0+dfsg"},
		{"1.0a", "1.0b"},
		{"1.0a", "1.0+"},
		{"3.0.13-0ubuntu3.5", "3.0.13-0ubuntu3.6"},
		{"1.1.2-8ubuntu1~24.04.2", "1.1.2-8ubuntu1~24.04.3"},
		{"1.1.2-8ubuntu1~24.04.3", "1.1.2-8ubuntu1"},
		{"6.8.0-137.137", "6.8.0-146.146"},
		{"1:9.6p1-3ubuntu13.5", "1:9.6p1-3ubuntu13.11"},
	} {
		if debCompare(p[0], p[1]) >= 0 || debCompare(p[1], p[0]) <= 0 {
			t.Errorf("%s should be older than %s", p[0], p[1])
		}
	}
	for _, v := range []string{"1.0", "1:2.3-4", "1.00"} {
		if debCompare(v, v) != 0 {
			t.Errorf("%s is not equal to itself", v)
		}
	}
	if debCompare("1.0", "1.00") != 0 || debCompare("0:1.0", "1.0") != 0 {
		t.Error("leading zeros or a zero epoch made a difference")
	}
}

func TestApkCompare(t *testing.T) {
	for _, p := range [][2]string{
		{"1.36.1-r0", "1.36.1-r1"},
		{"1.36.1-r29", "1.37.0-r0"},
		{"3.3.0-r2", "3.3.7-r0"},
		{"1.2", "1.2.1"},
		{"1.2_rc1", "1.2"},
		{"1.2_alpha2", "1.2_beta1"},
		{"1.2", "1.2_p1"},
		{"1.2_p1", "1.2_p2"},
		{"1.2a", "1.2b"},
		{"1.9-r0", "1.10-r0"},
		{"0", "1.0-r0"},
		{"2.12.7-r0", "2.12.7_git20240101-r0"},
	} {
		a, ok1 := apkCompare(p[0], p[1])
		b, ok2 := apkCompare(p[1], p[0])
		if !ok1 || !ok2 || a >= 0 || b <= 0 {
			t.Errorf("%s should be older than %s (%d %d)", p[0], p[1], a, b)
		}
	}
	if _, ok := apkCompare("not a version", "1.0"); ok {
		t.Error("nonsense was compared")
	}
	if _, ok := apkCompare("1.0_strange1", "1.0"); ok {
		t.Error("an unknown suffix was compared")
	}
}

func TestApkFixes(t *testing.T) {
	listing := `libssl3-3.3.7-r0 x86_64 {openssl} (Apache-2.0) [upgradable from: libssl3-3.3.0-r2]
busybox-1.36.1-r31 x86_64 {busybox} (GPL-2.0-only) [upgradable from: busybox-1.36.1-r29]
tzdata-2026a-r0 x86_64 {tzdata} (Public-Domain) [upgradable from: tzdata-2024a-r1]
`
	found := parseApk(listing)
	db := alpineFixes(`{"packages":[
	 {"pkg":{"name":"openssl","secfixes":{"3.3.0-r1":["CVE-2024-2511"],"3.3.0-r3":["CVE-2024-4741 OSSL-SA-2024-05-28"],"3.3.2-r0":["CVE-2024-6119 CVE-2024-5535"],"3.3.8-r0":["CVE-2099-0001"]}}},
	 {"pkg":{"name":"busybox","secfixes":{"0":["CVE-2021-42373"],"1.36.1-r29":["CVE-2023-42366"],"1.36.1-r31":["CVE-2023-42363"]}}}]}`)
	apkFixes(found, apkOrigins(listing), db)
	by := map[string]model.Update{}
	for _, u := range found {
		by[u.Name] = u
	}
	if got := strings.Join(by["libssl3"].CVEs, " "); got != "CVE-2024-4741 CVE-2024-5535 CVE-2024-6119" || !by["libssl3"].Security {
		t.Errorf("libssl3 fixes %q", got)
	}
	if got := strings.Join(by["busybox"].CVEs, " "); got != "CVE-2023-42363" {
		t.Errorf("busybox fixes %q", got)
	}
	if by["tzdata"].CVEs != nil || by["tzdata"].Security {
		t.Errorf("tzdata: %+v", by["tzdata"])
	}
	for in, want := range map[string]string{"3.20.10\n": "v3.20", "3.21_alpha20240923": "edge", "garbage": "", "": ""} {
		if got := alpineBranch(in); got != want {
			t.Errorf("alpineBranch(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSeverity(t *testing.T) {
	if SeverityOf("Important") != "important" || SeverityOf("High") != "important" || SeverityOf("None") != "" || SeverityOf("Unspecified") != "" {
		t.Error("a rating was misread")
	}
	if Worse("low", "critical") != "critical" || Worse("important", "") != "important" || Worse("", "") != "" {
		t.Error("the worse of two ratings is wrong")
	}
	if got := TidyCVEs([]string{"cve-2024-1 ", "CVE-2024-0001", "CVE-2024-0001", "x", "CVE-2023-12345"}); strings.Join(got, " ") != "CVE-2023-12345 CVE-2024-0001" {
		t.Errorf("tidyCVEs = %v", got)
	}
}

// noChangelogs is a machine whose apt cannot fetch any changelog.
type noChangelogs struct {
	mu    sync.Mutex
	asked int
}

func (n *noChangelogs) Run(_ context.Context, name string, args ...string) (string, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.asked++
	return "", errors.New("E: Failed to fetch the changelog")
}

func TestChangelogsThatCannotBeFetched(t *testing.T) {
	Changelogs, changelogsFailed, changelogsQuiet = kept{}, kept{}, kept{}
	var found []model.Update
	for i := 0; i < 40; i++ {
		found = append(found, model.Update{Provider: "apt", Name: "pkg" + string(rune('a'+i%26)) + string(rune('a'+i/26)), Current: "1.0-1", Target: "1.0-2"})
	}
	machine := &noChangelogs{}
	p := aptProvider{x: machine}
	start := time.Now()
	p.fixed(context.Background(), found, nil)
	first := machine.asked
	if first < 6 || first > 12 {
		t.Errorf("asked %d times before giving up, want a handful", first)
	}
	// The next check asks for nothing at all, and is quick.
	p.fixed(context.Background(), found, nil)
	if machine.asked != first {
		t.Errorf("asked again at the next check: %d more", machine.asked-first)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("two checks took %s", took)
	}
	for _, u := range found {
		if u.CVEs != nil || u.Security {
			t.Fatalf("something was claimed about %s", u.Name)
		}
	}
	Changelogs, changelogsFailed, changelogsQuiet = kept{}, kept{}, kept{}
}

// oneChangelog is a machine that fetches every changelog, and each names
// one fixed problem.
type oneChangelog struct{ name string }

func (o oneChangelog) Run(context.Context, string, ...string) (string, error) {
	return "pkg (1.0-2) stable; urgency=high\n\n  * Fix CVE-2026-0001\n\n -- A <a@example.com>  Mon, 01 Jun 2026 10:00:00 +0000\n\npkg (1.0-1) stable; urgency=low\n", nil
}

// TestOnePlaceWithoutChangelogsSilencesNoOther: a container that cannot
// fetch any is left alone for a while, and the machine it runs on goes on
// asking, for the very same packages too.
func TestOnePlaceWithoutChangelogsSilencesNoOther(t *testing.T) {
	clean := func() { Changelogs, changelogsFailed, changelogsQuiet = kept{}, kept{}, kept{} }
	clean()
	t.Cleanup(clean)
	list := func() (found []model.Update) {
		for i := 0; i < 20; i++ {
			found = append(found, model.Update{Provider: "apt", Name: "pkg" + string(rune('a'+i)), Current: "1.0-1", Target: "1.0-2"})
		}
		return found
	}
	container := aptProvider{x: &noChangelogs{}}
	container.fixed(context.Background(), list(), nil)
	if _, silent := changelogsQuiet.get(place(container.x), time.Hour); !silent {
		t.Fatal("the container that got none is not left alone")
	}
	found := list()
	aptProvider{x: oneChangelog{"the machine"}}.fixed(context.Background(), found, nil)
	for _, u := range found {
		if len(u.CVEs) != 1 || !u.Security {
			t.Errorf("what %s fixes was not read on the machine: %+v", u.Name, u)
		}
	}
}

// alpineOffline is an Alpine machine that cannot reach the security database.
type alpineOffline struct{ fetches int }

func (a *alpineOffline) Run(_ context.Context, name string, args ...string) (string, error) {
	if name == "cat" {
		return "3.20.10\n", nil
	}
	a.fetches++
	return "", errors.New("wget: bad address")
}

func TestAlpineDatabaseThatCannotBeFetched(t *testing.T) {
	secdbs, secdbsFailed = kept{}, kept{}
	machine := &alpineOffline{}
	p := apkProvider{x: machine}
	found := []model.Update{{Provider: "apk", Name: "busybox", Current: "1.36.1-r28", Target: "1.36.1-r31"}}
	for i := 0; i < 5; i++ {
		p.fixed(context.Background(), found, "")
	}
	if machine.fetches != 1 {
		t.Errorf("asked %d times in five checks, want once", machine.fetches)
	}
	if found[0].CVEs != nil || found[0].Security {
		t.Errorf("something was claimed: %+v", found[0])
	}
	secdbs, secdbsFailed = kept{}, kept{}
}
