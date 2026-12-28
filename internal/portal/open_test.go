// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// The store that keeps files answers as the database's queries do, from
// what it holds in memory.

type openHeld struct {
	vulns   map[string][]updates.OpenVuln // by release
	fetched map[string]time.Time
	counted []openLine
}

func (s *fileStore) open() *openHeld {
	if s.held.vulns == nil {
		s.held = openHeld{map[string][]updates.OpenVuln{}, map[string]time.Time{}, nil}
	}
	return &s.held
}

func (s *fileStore) openFetched() (map[string]time.Time, error) { return s.open().fetched, nil }

func (s *fileStore) openTouch(release string, at time.Time) error {
	s.open().fetched[release] = at
	return nil
}

func (s *fileStore) openReplace(release string, found []updates.OpenVuln, at time.Time) error {
	s.open().vulns[release], s.open().fetched[release] = found, at
	return nil
}

func (s *fileStore) openForget(keep []string) error {
	for release := range s.open().fetched {
		if !slices.Contains(keep, release) {
			delete(s.open().fetched, release)
			delete(s.open().vulns, release)
		}
	}
	return nil
}

// having is which devices have each open vulnerability, of those named or of
// all, with the lines of them.
func (s *fileStore) having(ids []string) (map[string]*openLine, map[string][]string) {
	h := s.open()
	lines, on := map[string]*openLine{}, map[string][]string{}
	for _, d := range s.everyDevice() {
		if d.Revoked || d.Report == nil || d.Report.Asset == nil || len(ids) > 0 && !slices.Contains(ids, d.ID) {
			continue
		}
		release := d.Report.Asset.SystemID + "/" + d.Report.Asset.Version
		have := map[string]bool{}
		for _, p := range s.software(d.ID) {
			if p.Kind == "apt" {
				source := p.Source
				if source == "" {
					source = p.Name
				}
				have[source] = true
			}
		}
		for _, v := range h.vulns[release] {
			if !have[v.Source] {
				continue
			}
			l := lines[v.CVE]
			if l == nil {
				l = &openLine{ID: v.CVE}
				lines[v.CVE] = l
			}
			if v.Rank > updates.SeverityRank[l.Severity] {
				l.Severity = severityOfRank(v.Rank)
			}
			l.Packages, l.Says = openWords(strings.Join(append(l.Packages, v.Source), " "), strings.TrimPrefix(l.Says+"; "+v.Status+", "+v.Urgency, "; "))
			if !slices.Contains(on[v.CVE], d.ID) {
				on[v.CVE] = append(on[v.CVE], d.ID)
				l.Waiting++
			}
		}
	}
	return lines, on
}

func (s *fileStore) openAmong(ids []string) ([]openLine, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	lines, _ := s.having(ids)
	return listed(lines), nil
}

func listed(lines map[string]*openLine) []openLine {
	var out []openLine
	for _, l := range lines {
		out = append(out, *l)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].ID < out[b].ID })
	return out
}

func (s *fileStore) openRecount() error {
	lines, _ := s.having(nil)
	s.open().counted = listed(lines)
	return nil
}

func (s *fileStore) openLines() ([]openLine, error) { return s.open().counted, nil }

func (s *fileStore) openDevices(cves []string) (map[string][]string, error) {
	_, on := s.having(nil)
	return on, nil
}

// What has no published fix is fetched for the releases there are, shown on
// its own, and counted as nothing to install anywhere.
func TestVulnerabilitiesWithoutAFix(t *testing.T) {
	asked := 0
	data := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		io.WriteString(w, `{"openssl":{"CVE-2026-7001":{"releases":{"bookworm":{"status":"open","urgency":"high"},"trixie":{"status":"open","urgency":"low"}}}},
"zlib":{"CVE-2026-7002":{"releases":{"bookworm":{"status":"open","urgency":"low"}}}}}`)
	}))
	defer data.Close()
	s := newSite(t)
	tok, _ := s.p.NewEnrollToken()
	id, secret, err := s.p.Enroll(tok, "host1")
	if err != nil {
		t.Fatal(err)
	}
	report := `{"hostname":"host1","os":"linux","arch":"amd64","agent":"26.12.40","interval":3600,"providers":["apt"],"updates":[],"asset":{"system_id":"debian","version":"12"},` +
		`"software":[{"kind":"apt","name":"libssl3","version":"3.0","source":"openssl"}]}`
	req, _ := http.NewRequest("POST", s.srv.URL+"/api/v1/report", strings.NewReader(report))
	req.Header.Set("Authorization", "Bearer "+id+"."+secret)
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatal(resp, err)
	}
	resp.Body.Close()
	f := &openFeeds{Debian: data.URL, Ubuntu: "none"}
	now := time.Now()
	s.p.refreshOpen(context.Background(), f, now)
	s.p.refreshOpen(context.Background(), f, now.Add(time.Hour))
	if asked != 1 {
		t.Errorf("asked %d times within a day", asked)
	}
	lines, err := s.p.openFleet()
	if err != nil || len(lines) != 1 || lines[0].ID != "CVE-2026-7001" || lines[0].Severity != "important" || lines[0].Waiting != 1 || !slices.Equal(lines[0].Packages, []string{"openssl"}) {
		t.Fatalf("%+v %v", lines, err)
	}
	admin := s.account("the-admin", "admin")
	for path, want := range map[string]string{
		"/vulnerabilities":                   "nobody has published a fix yet",
		"/devices/" + id:                     "CVE-2026-7001",
		"/vulnerabilities-without-a-fix.csv": "CVE-2026-7001,important",
		"/?of=open:CVE-2026-7001":            "host1",
	} {
		if status, page := admin.get(path); status != 200 || !strings.Contains(page, want) {
			t.Errorf("%s answers %d without %q", path, status, want)
		}
	}
	if _, page := admin.get("/devices/" + id); !strings.Contains(page, "Nothing is pending on this device.") {
		t.Error("the device looks as if something could be installed")
	}
	for _, l := range s.p.vulnLines() {
		if l.ID == "CVE-2026-7001" {
			t.Errorf("counted with the fixes: %+v", l)
		}
	}
	for _, d := range s.p.Devices() {
		if d.ID == id && (d.Report == nil || len(d.Report.Updates) != 0) {
			t.Errorf("the device has something pending: %+v", d.Report)
		}
	}
	status, body := admin.get("/api/v2/vulnerabilities?fix=none")
	if status == 200 && !strings.Contains(body, `"fix_published":false`) {
		t.Errorf("the API: %s", body)
	}
	s.p.refreshOpen(context.Background(), &openFeeds{Debian: "none", Ubuntu: "none"}, now)
	if lines, _ := s.p.openFleet(); len(lines) != 0 {
		t.Errorf("still shown with the data switched off: %+v", lines)
	}
}

// The queries, on a real database: what joins to what is installed, counted
// once for each device, gone with the device's access and with the data.
func TestPgLiveStoreOpenVulnerabilities(t *testing.T) {
	s := pgLiveStore(t, pgLiveDatabase(t))
	if _, err := s.load(); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, one := range []struct {
		name, system, version string
		software              []model.Package
	}{
		{"host1", "debian", "12", []model.Package{{Kind: "apt", Name: "libssl3", Source: "openssl"}, {Kind: "apt", Name: "openssl"}, {Kind: "apt", Name: "zlib"}}},
		{"host2", "debian", "12", []model.Package{{Kind: "apt", Name: "libssl3", Source: "openssl"}}},
		{"host3", "ubuntu", "24.04", []model.Package{{Kind: "apt", Name: "openssl"}}},
		{"host4", "debian", "13", []model.Package{{Kind: "rpm", Name: "zlib"}}},
	} {
		d := &Device{ID: newSecret(6), Name: one.name, Report: &model.Report{Asset: &model.Asset{SystemID: one.system, Version: one.version}}}
		ids = append(ids, d.ID)
		if err := errors.Join(s.saveDevice(d), s.saveSoftware(d.ID, one.software)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.commit(); err != nil {
		t.Fatal(err)
	}
	row := func(release, source, cve string, rank int) updates.OpenVuln {
		return updates.OpenVuln{Release: release, Source: source, CVE: cve, Status: "open", Urgency: "low", Rank: rank}
	}
	at := time.Unix(1800000000, 0)
	for release, rows := range map[string][]updates.OpenVuln{
		// A file can name one twice.
		"debian/12":    {row("debian/12", "openssl", "CVE-2026-1", 1), row("debian/12", "openssl", "CVE-2026-1", 1), row("debian/12", "zlib", "CVE-2026-1", 3), row("debian/12", "zlib", "CVE-2026-2", 0)},
		"ubuntu/24.04": {row("ubuntu/24.04", "openssl", "CVE-2026-1", 1)},
		"debian/13":    {row("debian/13", "zlib", "CVE-2026-3", 1)},
	} {
		if err := s.openReplace(release, rows, at); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := s.openFetched(); err != nil || len(got) != 3 || !got["debian/12"].Equal(at) {
		t.Fatalf("%v %v", got, err)
	}
	if err := s.openRecount(); err != nil {
		t.Fatal(err)
	}
	lines, err := s.openLines()
	if err != nil || len(lines) != 2 {
		t.Fatalf("%+v %v", lines, err)
	}
	sort.Slice(lines, func(a, b int) bool { return lines[a].ID < lines[b].ID })
	// The source is read back with the list.
	if got := s.software(ids[1]); len(got) != 1 || got[0].Source != "openssl" {
		t.Errorf("%+v", got)
	}
	if l := lines[0]; l.ID != "CVE-2026-1" || l.Waiting != 3 || l.Severity != "important" || !slices.Equal(l.Packages, []string{"openssl", "zlib"}) || l.Says != "open, low" {
		t.Errorf("%+v", l)
	}
	if l := lines[1]; l.ID != "CVE-2026-2" || l.Waiting != 1 || l.Severity != "" {
		t.Errorf("%+v", l)
	}
	if got, err := s.openAmong(ids[1:2]); err != nil || len(got) != 1 || got[0].Waiting != 1 {
		t.Errorf("one device: %+v %v", got, err)
	}
	on, err := s.openDevices([]string{"CVE-2026-1", "CVE-2026-3"})
	want := []string{ids[0], ids[1], ids[2]}
	slices.Sort(want)
	if err != nil || !slices.Equal(on["CVE-2026-1"], want) || len(on["CVE-2026-3"]) != 0 {
		t.Errorf("%v %v", on, err)
	}
	if err := s.openTouch("debian/12", at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := s.openForget([]string{"debian/12"}); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(s.openRecount()); err != nil {
		t.Fatal(err)
	}
	if got, err := s.openLines(); err != nil || len(got) != 2 {
		t.Errorf("after the other releases were forgotten: %+v %v", got, err)
	}
	if err := s.openForget(nil); err != nil {
		t.Fatal(err)
	}
	if got, err := s.openFetched(); err != nil || len(got) != 0 {
		t.Errorf("%v %v", got, err)
	}
}

// A device's new agent names source packages in a list that is otherwise the
// one before: nothing was installed or removed, and nothing is said to have
// been.
func TestSourceNamesChangeNothing(t *testing.T) {
	s := newSite(t)
	tok, _ := s.p.NewEnrollToken()
	id, secret, err := s.p.Enroll(tok, "host1")
	if err != nil {
		t.Fatal(err)
	}
	send := func(software string) {
		t.Helper()
		report := `{"hostname":"host1","os":"linux","arch":"amd64","agent":"26.12.40","interval":3600,"providers":["apt"],"updates":[],"asset":{"system_id":"debian","version":"12"},"software":[` + software + `]}`
		req, _ := http.NewRequest("POST", s.srv.URL+"/api/v1/report", strings.NewReader(report))
		req.Header.Set("Authorization", "Bearer "+id+"."+secret)
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != 200 {
			t.Fatal(resp, err)
		}
		resp.Body.Close()
	}
	state := func() (int, int, int, []string) {
		s.p.mu.Lock()
		events, tasks := len(s.p.events), len(s.p.tasks)
		s.p.mu.Unlock()
		var names []string
		packages := 0
		for _, d := range s.p.Devices() {
			if d.ID == id {
				packages = d.Packages
			}
		}
		for _, p := range s.p.softwareOf(id) {
			names = append(names, p.Kind+" "+p.Name+" "+p.Version)
		}
		return events, tasks, packages, names
	}
	send(`{"kind":"apt","name":"libssl3","version":"3.0"},{"kind":"snap","name":"core","version":"1"}`)
	events, tasks, packages, names := state()
	send(`{"kind":"apt","name":"libssl3","version":"3.0","source":"openssl"},{"kind":"apt","name":"libssl3","version":"3.0","source":"other"},{"kind":"snap","name":"core","version":"1","source":"x"}`)
	e2, t2, p2, n2 := state()
	if e2 != events || t2 != tasks || p2 != packages || !slices.Equal(n2, names) {
		t.Errorf("events %d to %d, tasks %d to %d, packages %d to %d, %q to %q", events, e2, tasks, t2, packages, p2, names, n2)
	}
	var sources []string
	for _, p := range s.p.softwareOf(id) {
		sources = append(sources, p.Source)
	}
	slices.Sort(sources)
	if !slices.Equal(sources, []string{"", "openssl"}) {
		t.Errorf("kept %q", sources)
	}
	admin := s.account("the-admin", "admin")
	status, body := admin.get("/api/v2/devices/" + id + "/software")
	if status == 200 && strings.Contains(body, "openssl") {
		t.Errorf("the API shows the source: %s", body)
	}
}

// Ubuntu's data names no open vulnerability of a kernel, and a page that
// lists an Ubuntu device says so; one of Debian alone does not.
func TestUbuntuKernelsAreSaidToBeMissing(t *testing.T) {
	const words = "does not list vulnerabilities of its kernels"
	s := newSite(t)
	ids := map[string]string{}
	admin := s.account("the-admin", "admin")
	for _, system := range []string{"debian", "ubuntu"} {
		tok, _ := s.p.NewEnrollToken()
		id, secret, err := s.p.Enroll(tok, system+"-host")
		if err != nil {
			t.Fatal(err)
		}
		ids[system] = id
		version := map[string]string{"debian": "12", "ubuntu": "24.04"}[system]
		req, _ := http.NewRequest("POST", s.srv.URL+"/api/v1/report", strings.NewReader(`{"hostname":"`+system+`-host","os":"linux","arch":"amd64","agent":"26.12.40","interval":3600,"providers":["apt"],"updates":[],"asset":{"system_id":"`+system+`","version":"`+version+`"}}`))
		req.Header.Set("Authorization", "Bearer "+id+"."+secret)
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != 200 {
			t.Fatal(resp, err)
		}
		resp.Body.Close()
		want := system == "ubuntu" // the fleet, then: Debian alone first
		for path, says := range map[string]bool{"/vulnerabilities": want, "/devices/" + id: want} {
			if _, page := admin.get(path); strings.Contains(page, words) != says {
				t.Errorf("after %s, %s says it: %v", system, path, !says)
			}
		}
	}
	if _, page := admin.get("/devices/" + ids["debian"]); strings.Contains(page, words) {
		t.Error("a Debian device's page speaks of Ubuntu's kernels")
	}
}

// The same list, now with a source package: the counts the database keeps of
// each version are what they were.
func TestPgLiveStoreSourceCountsOnce(t *testing.T) {
	s := pgLiveStore(t, pgLiveDatabase(t))
	if _, err := s.load(); err != nil {
		t.Fatal(err)
	}
	d := &Device{ID: newSecret(6), Name: "host1", Report: &model.Report{}}
	counts := func(p model.Package) string {
		if err := errors.Join(s.saveDevice(d), s.saveSoftware(d.ID, []model.Package{p}), s.commit()); err != nil {
			t.Fatal(err)
		}
		var said string
		if err := s.pool.QueryRow(context.Background(), `SELECT (SELECT string_agg(kind || name || version || devices, ',') FROM software_versions) || ' ' || (SELECT string_agg(name || versions || installs, ',') FROM software_names)`).Scan(&said); err != nil {
			t.Fatal(err)
		}
		return said
	}
	p := model.Package{Kind: "apt", Name: "libssl3", Version: "3.0"}
	before := counts(p)
	p.Source = "openssl"
	if after := counts(p); after != before {
		t.Errorf("%s, then %s", before, after)
	}
}
