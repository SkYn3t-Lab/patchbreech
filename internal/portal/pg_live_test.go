// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

// Tests of the portal's store against a real PostgreSQL server. They run
// when PATCHBREECH_PG_TEST_ADDRESS names a server they may make databases
// on (tests/postgres.sh starts one and sets it), and each makes a database
// of its own and drops it afterward.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/postgres"
	"github.com/SkYn3t-Lab/patchbreech/internal/support"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// pgLiveDatabase makes a database for one test and returns its address.
func pgLiveDatabase(t *testing.T) string {
	t.Helper()
	admin := os.Getenv("PATCHBREECH_PG_TEST_ADDRESS")
	if admin == "" {
		t.Skip("CANNOT RUN: no server to test against. Run tests/postgres.sh, which starts one, or set PATCHBREECH_PG_TEST_ADDRESS")
	}
	u, err := url.Parse(admin)
	if err != nil {
		t.Fatal("PATCHBREECH_PG_TEST_ADDRESS cannot be read")
	}
	cfg, err := postgres.ParseAddress(admin)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	c, err := postgres.Connect(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	name := "pbst_" + newSecret(6)
	if _, err := c.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		c, err := postgres.Connect(ctx, cfg)
		if err != nil {
			t.Errorf("the test's database %s was left behind: %v", name, err)
			return
		}
		defer c.Close()
		if _, err := c.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)"); err != nil {
			t.Errorf("the test's database %s was left behind: %v", name, err)
		}
	})
	u.Path = "/" + name
	return u.String()
}

// loadListed is load with each device's list of pending updates, and when
// each was first seen, read back into it, as a device was held before the
// portal let its lists go: for the tests that compare what came back with
// what was stored.
func (s *pgStore) loadListed() (*stored, error) {
	k, err := s.load()
	if err != nil {
		return nil, err
	}
	return k, s.relist(k)
}

// relist reads the lists back into devices that were read without them.
func (s *pgStore) relist(k *stored) error {
	for _, d := range k.Devices {
		if d.Report == nil || !d.Report.Listless {
			continue
		}
		updates, seen, err := s.pendingOf(d.ID)
		if err != nil {
			return err
		}
		r := *d.Report
		r.Updates, r.Sum, r.ListSum, r.Listless = nil, nil, "", false
		if len(updates) > 0 {
			r.Updates = updates
		}
		d.Report = &r
		if len(seen) > 0 {
			d.Seen = seen
		}
	}
	return nil
}

func pgLiveStore(t *testing.T, address string) *pgStore {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	s, err := openPgStore(ctx, address, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.close)
	return s
}

// canon is a value as JSON with everything leveled that a store is allowed
// to level: a moment is given in UTC to the microsecond, and a list or a
// map with nothing in it is the same as none.
func canon(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var tree any
	if err := json.Unmarshal(raw, &tree); err != nil {
		t.Fatal(err)
	}
	var level func(v any) any
	level = func(v any) any {
		switch x := v.(type) {
		case string:
			if at, err := time.Parse(time.RFC3339Nano, x); err == nil && len(x) >= 20 {
				return at.UTC().Truncate(time.Microsecond).Format(time.RFC3339Nano)
			}
		case []any:
			if len(x) == 0 {
				return nil
			}
			for i := range x {
				x[i] = level(x[i])
			}
		case map[string]any:
			// What a portal works out of a list of pending updates, its
			// counts and its sum, is there on one side or the other
			// according to who made the device, and is no part of what is
			// stored: the list is, and is compared.
			if _, report := x["providers"]; report {
				delete(x, "sum")
				delete(x, "list_sum")
			}
			for k, e := range x {
				if e = level(e); e == nil {
					delete(x, k)
				} else {
					x[k] = e
				}
			}
			if len(x) == 0 {
				return nil
			}
		}
		return v
	}
	out, err := json.MarshalIndent(level(tree), "", " ")
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// same fails the test where two values differ, and says where.
func same(t *testing.T, what string, got, want any) {
	t.Helper()
	g, w := canon(t, got), canon(t, want)
	if g == w {
		return
	}
	gl, wl := strings.Split(g, "\n"), strings.Split(w, "\n")
	for i := 0; i < len(gl) && i < len(wl); i++ {
		if gl[i] != wl[i] {
			from := max(0, i-6)
			t.Errorf("%s: what came back differs from what was stored, first at line %d:\n got  %s\n want %s\n after:\n%s", what, i+1, gl[i], wl[i], strings.Join(wl[from:i], "\n"))
			return
		}
	}
	t.Errorf("%s: what came back has %d lines and what was stored has %d", what, len(gl), len(wl))
}

// sampleDataDir makes a data directory the way a portal that keeps files
// makes one: by being used. It holds a little of everything a portal keeps.
func sampleDataDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	p, err := OpenPortal(dir)
	if err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	enroll := func(name string) (string, string) {
		t.Helper()
		token, err := p.NewEnrollToken()
		must(err)
		id, secret, err := p.Enroll(token, name)
		must(err)
		return id, secret
	}
	_, err = p.NewEnrollToken() // one that nobody uses
	must(err)

	web, webSecret := enroll("web-01")
	db, dbSecret := enroll("db-01")
	old, _ := enroll("never-reported")
	must(p.Revoke("administrator", old))
	booted := time.Date(2026, 9, 30, 7, 15, 0, 123456789, time.UTC)
	must(p.Accept(web, webSecret, &model.Report{
		Hostname: "web-01", OS: "linux", Arch: "amd64", Agent: "0.33.0", RebootRequired: true, Interval: 3600,
		Providers: []string{"container", "apt"},
		Updates: []model.Update{
			{Provider: "apt", Name: "openssl", Current: "3.0.13-0ubuntu3.5", Target: "3.0.13-0ubuntu3.6", Security: true, CVEs: []string{"CVE-2026-0001", "CVE-2026-0002"}, Severity: "important"},
			{Provider: "apt", Name: "curl", Current: "8.5.0-2ubuntu10.6", Target: "8.5.0-2ubuntu10.7"},
			{Provider: "container", Name: "paste", Current: "paste/app:stable (e3547da54e43)", Blocked: "pinned by digest; the pin has to be moved by hand"},
			{Provider: "apt", Name: "curl", Current: "8.5.0-2ubuntu10.6", Target: "8.5.0-2ubuntu10.7"}, // the same update twice: it is read in once
		},
		Errors: map[string]string{"snap": "the snap service did not answer"},
		Asset: &model.Asset{Maker: "Dell Inc.", Model: "PowerEdge R350", Serial: "7XK2M04", Firmware: "1.9.2", System: "Ubuntu 24.04.4 LTS", SystemID: "ubuntu", Version: "24.04",
			Kernel: "6.8.0-48-generic", CPU: "Intel(R) Xeon(R) E-2378", Cores: 16, MemoryMB: 65536, Booted: booted,
			Disks: []model.Disk{{Name: "sda", GB: 480}, {Name: "sdb", GB: 1920}},
			Nets:  []model.Net{{Name: "eno1", MAC: "aa:bb:cc:00:11:22", Addrs: []string{"192.0.2.10/24", "2001:db8::10/64"}}, {Name: "lo"}}},
		Guests:   []model.GuestSeen{{Name: "mail", MACs: []string{"aa:bb:cc:00:22:33", "aa:bb:cc:00:22:34"}}, {Name: "files", MACs: []string{"aa:bb:cc:00:22:35"}}},
		Software: []model.Package{{Kind: "apt", Name: "openssl", Version: "3.0.13-0ubuntu3.5"}, {Kind: "apt", Name: "curl", Version: "8.5.0-2ubuntu10.6"}, {Kind: "snap", Name: "core22", Version: "20250822"}},
		Inside: &model.Inside{Note: "two containers were left out", Containers: []model.InsideContainer{
			{Name: "proxy", ID: "5e1bcd7a9c10", Image: "nginx:alpine", ImageID: "sha256:a3f9", System: "Alpine Linux v3.20", SystemID: "alpine", Version: "3.20.3", State: "read", ReadAt: booted.Add(time.Hour),
				Packages: []model.Package{{Kind: "apk", Name: "musl", Version: "1.2.5-r0"}, {Kind: "apk", Name: "busybox", Version: "1.36.1-r29"}}, LeftOut: 3,
				LateAt: time.Date(2026, 12, 24, 1, 2, 3, 0, time.UTC), LateNote: "Only 2 are here.", Late: []model.Update{{Provider: "apk", Name: "musl", Current: "1.2.5-r0", Target: "1.2.5-r9", Security: true, CVEs: []string{"CVE-2025-26519"}, Severity: "important"}, {Provider: "apk", Name: "busybox", Current: "1.36.1-r29", Target: "1.36.1-r31"}}},
			{Name: "paste", ID: "e3547da54e43", Image: "paste/app:stable", ImageID: "sha256:77aa", State: "no-shell", Note: "there is no shell in it to ask", ReadAt: booted.Add(time.Hour)},
		}},
		Log: []string{`time="x" level=info msg="scan done"`},
		Targets: []model.TargetReport{{Name: "attic-switch", Caps: model.Caps{Root: true}, Report: model.Report{OS: "linux", Arch: "mips", Providers: []string{"opkg"},
			Updates: []model.Update{{Provider: "opkg", Name: "dropbear", Current: "2024.85-1", Target: "2024.86-1"}}}}},
	}))
	must(p.Accept(db, dbSecret, &model.Report{Hostname: "db-01", OS: "freebsd", Arch: "arm64", Agent: "0.33.0", Providers: []string{"pkg"}, Updates: []model.Update{}}))
	_, err = p.Poll(web, webSecret, model.Caps{Root: true, Scripts: true, Reboot: true})
	must(err)

	must(p.SaveTag("administrator", Tag{Name: "canary"}))
	must(p.SaveTag("administrator", Tag{Name: "web-servers", Dynamic: true, Rule: Rule{OS: "linux", Name: "web-*", Security: true, Impact: model.ImpactRoutine}}))
	must(p.SaveTag("administrator", Tag{Name: "short-lived"}))
	p.DeleteTag("administrator", "short-lived")
	p.DeleteTag("administrator", "darwin") // a default tag its owner did not want
	must(p.SetDeviceTags("administrator", web, []string{"canary"}))
	script, err := p.SaveScript("administrator", "", "drain", "sh", "echo \"draining\"\nexit 0\n")
	must(err)

	// A job that ran: taken by the device and finished, with what it installed.
	must(p.SaveJob("omar", &Job{Title: "Security fixes now", Description: "The two that matter", Devices: []string{web, web}, Tags: []string{"canary"}, ExcludeTags: []string{"no-such-tag"},
		Pre: []model.Action{{Kind: "refresh"}, {Kind: "script", Script: script}}, Select: model.Selection{Mode: "manual", Providers: []string{"apt"}, Items: []model.Item{{Provider: "apt", Name: "openssl"}, {Provider: "apt", Name: "curl"}}},
		Post: []model.Action{{Kind: "script", Script: script}}, When: "now", Reboot: "if-required", Enabled: true, Retries: 2, RetryDelay: 30, WindowMinutes: 90}))
	tasks, err := p.Poll(web, webSecret, model.Caps{Root: true, Scripts: true, Reboot: true})
	must(err)
	if len(tasks) != 1 {
		t.Fatalf("the sample's job was not handed to its device: %d runs", len(tasks))
	}
	must(p.Finish(web, webSecret, tasks[0].ID, "done", []model.StepResult{
		{Kind: "refresh", Name: "Refresh package lists", Status: "ok"},
		{Kind: "script", Name: "drain", Status: "ok", Output: "draining\n"},
		{Kind: "apply", Name: "Install updates", Status: "failed", Exit: 100, Output: "E: could not get lock", Items: []model.ItemResult{
			{Provider: "apt", Name: "openssl", From: "3.0.13-0ubuntu3.5", To: "3.0.13-0ubuntu3.6", Status: "installed"},
			{Provider: "apt", Name: "curl", From: "8.5.0-2ubuntu10.6", Status: "failed", Detail: "dpkg was interrupted"},
		}},
	}))
	// A roll-out that is under way, a policy that waits, and a job for later.
	must(p.SaveJob("omar", &Job{Title: "One at a time", Tags: []string{"linux", "freebsd"}, Order: []string{"canary", "linux"}, Select: model.Selection{Mode: "security", Only: "routine"}, When: "now", Reboot: "never", Rollout: "serial", Enabled: true, ContinueOnFailure: true}))
	must(p.SaveJob("ada", &Job{Title: "Nightly", Tags: []string{"linux"}, TagsAll: true, ExcludeDevices: []string{db}, Select: model.Selection{Mode: "match", Match: "lib*", Exclude: []string{"libc*", "linux-*"}},
		When: "recurring", Cron: "* * * * *", Reboot: "never", Enabled: true, Policy: true, MinAgeDays: 3, Approve: true}))
	must(p.SaveJob("ada", &Job{Title: "Next week", Devices: []string{db}, Within: []string{"canary"}, Select: model.Selection{Mode: "all"}, When: "once", At: time.Now().Add(7 * 24 * time.Hour), Reboot: "always", Enabled: true}))
	p.tick(time.Now().Add(2 * time.Minute)) // the policy comes due and asks

	must(p.SaveRole("administrator", true, "night-shift", "installs and restarts, makes no jobs", map[string]string{areaDevices: levelWrite, areaInstall: levelWrite}))
	must(p.SaveRole("administrator", true, "short-lived", "", map[string]string{areaDevices: levelRead}))
	must(p.DeleteRole("administrator", "short-lived", ""))
	must(p.AddAccount("administrator", "erin", "admin", "erin-password-123", "erin@example.net"))
	must(p.AddAccount("administrator", "vera", "viewer", "vera-password-123", ""))
	must(p.AddAccount("administrator", "gone", "operator", "gone-password-123", ""))
	must(p.ChangeAccount("administrator", "gone", "delete", ""))
	must(p.ChangeAccount("administrator", "vera", "disable", ""))
	must(p.SetProfile("erin", "Erin  Okafor", "light"))
	must(p.SetPalette("erin", "fern"))
	_, err = p.StartSecondFactor("erin")
	must(err)
	_, err = p.NewAPIKey("erin", "the nightly report", "what it is for", KeyScope{Grants: map[string]string{areaDevices: levelWrite, areaInstall: levelWrite}, Devices: devicesTagged, Tags: []string{"canary"}, Until: time.Now().AddDate(0, 1, 0).Format("2006-01-02")})
	must(err)
	_, err = p.NewAPIKey("erin", "reads only", "", KeyScope{Grants: map[string]string{areaDevices: levelRead}, Devices: devicesAll})
	must(err)
	must(p.SaveView("erin", "The web machines", "/", "tag=web"))
	must(p.SaveView("erin", "Critical", "/vulnerabilities", "rated=critical"))
	must(p.ChangeView("erin", "/", "The web machines", "share"))
	_, err = p.SaveReport("erin", Scheduled{Name: "Pending patches, weekly", Page: "/patches", Query: "impact=routine", Every: "week", Weekday: 1, Hour: 6, Keep: 8})
	must(err)
	_, err = p.SaveReport("erin", Scheduled{Name: "Every device, monthly", Page: "/", Every: "month", Day: 28, Hour: 23})
	must(err)
	must(p.SaveRule("erin", support.Rule{Name: "No telnet anywhere", Pattern: "telnet*", Must: support.Absent}))
	must(p.SaveRule("erin", support.Rule{Kind: "apt", Pattern: "openssl", Must: support.AtLeast, Version: "3.0.13-0ubuntu3"}))
	must(p.SaveProvider("erin", SSOProvider{ID: "acme", Name: "Acme", Kind: kindOIDC, Issuer: "https://idp.example", Client: "portal", Secret: "acme-secret"}, true))
	must(p.SaveProvider("erin", SSOProvider{ID: "corp", Name: "Corp", Kind: kindSAML, Metadata: "https://idp.example/saml/metadata", Off: true}, true))
	must(p.SaveHold("erin", model.Hold{Pattern: "held-everywhere-*", Why: "waits for the vendor"}))
	must(p.SaveHold("erin", model.Hold{Pattern: "held-by-tag", Tag: "canary"}))
	must(p.SaveHold("erin", model.Hold{Pattern: "held-to-another", LimitName: "openssl", LimitDevice: web}))
	must(p.SaveProgram("erin", ReleaseProgram{Tag: "canary", VendorProgram: updates.VendorProgram{Name: "gitleaks", Path: "/usr/local/bin/gitleaks", VersionArgs: []string{"version"}, Repo: "example/gitleaks",
		File: "gitleaks_{version}_linux_x64.tar.gz", Sum: "gitleaks_{version}_checksums.txt", Member: "gitleaks", After: "true", Proof: "gitleaks version"}}))
	must(p.SavePackageCheck("erin", PackageCheck{Name: "Still drains", Package: "openssl", Script: script, Repair: script}))
	_, err = p.SetProvisioning("erin", "acme", "viewer", true, false)
	must(err)
	_, err = p.SaveWebhook("erin", Webhook{Name: "ops", File: "ops", Form: formJSON, Events: []string{onAttention, onDevice}})
	must(err)
	_, err = p.SaveGoal("erin", Goal{Name: "March", What: "critical", Due: "2027-03-01"})
	must(err)
	p.mu.Lock()
	p.Webhooks[0].Waiting = []webhookCall{{ID: "0011", Event: onDevice, At: time.Now(), Text: "web-01 was added.", Data: json.RawMessage(`{"name": "web-01"}`)}}
	p.Webhooks[0].Failed, p.Webhooks[0].Next, p.Webhooks[0].Said = 2, time.Now().Add(time.Minute), "it answered 500"
	must(p.save())
	p.accounts["erin"].SSO = []SSOLink{{Provider: "acme", Issuer: "https://idp.example", Subject: "erin-at-acme"}, {Provider: "corp", Issuer: "https://idp.example/saml", Subject: "erin-at-corp"}}
	p.accounts["erin"].Given = &Given{Provider: "acme", ID: "0a1b2c", External: "erin-at-acme", UserName: "Erin@example.com", Changed: time.Now()}
	must(p.saveAccounts())
	p.done()
	var pic bytes.Buffer
	must(png.Encode(&pic, picture(300, 200)))
	must(p.SetAvatar("erin", pic.Bytes()))
	_, err = p.ChangeSettings("erin", map[string]string{"log_days": "14", "agent_log_level": "debug", "agent_scan_minutes": "15", "sign_in_failures": "5"})
	must(err)

	p.mu.Lock()
	p.sessions[hostos.HashOf("erin's cookie")] = &session{CSRF: newSecret(16), Expires: time.Now().Add(12 * time.Hour), User: "erin"}
	p.sessions[hostos.HashOf("the token's cookie")] = &session{CSRF: newSecret(16), Expires: time.Now().Add(time.Hour)}
	p.note("erin", "Signed in")
	p.saveSessions()
	p.mu.Unlock()
	return dir
}

// fromFiles reads a data directory the way a portal that keeps files does.
func fromFiles(t *testing.T, dir string) (*stored, *fileStore) {
	t.Helper()
	files, err := openFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	k, err := files.load()
	if err != nil {
		t.Fatal(err)
	}
	return k, files
}

func pgLiveCount(t *testing.T, s *pgStore, sql string, args ...any) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	var n int
	if err := s.pool.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestPgLiveStoreImport moves a real data directory into a database and
// proves that everything in it comes back as it was.
func TestPgLiveStoreImport(t *testing.T) {
	address := pgLiveDatabase(t)
	dir := sampleDataDir(t)
	want, files := fromFiles(t, dir)
	wantSoftware, wantPictures := map[string][]model.Package{}, map[string][]byte{}
	for id := range want.Devices {
		wantSoftware[id] = files.software(id)
	}
	for name := range want.Accounts {
		if b, err := files.avatar(name); err == nil {
			wantPictures[name] = b
		}
	}
	lines, err := os.ReadFile(filepath.Join(dir, "activity.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if len(want.Devices) != 4 || len(want.Tasks) < 3 || len(want.Accounts) != 2 || len(want.Sessions) != 2 || len(wantPictures) != 1 || len(want.Jobs) != 4 {
		t.Fatalf("the sample is not what this test expects: %d devices, %d runs, %d accounts, %d sessions, %d pictures, %d jobs",
			len(want.Devices), len(want.Tasks), len(want.Accounts), len(want.Sessions), len(wantPictures), len(want.Jobs))
	}

	s := pgLiveStore(t, address)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	first, err := s.loadListed()
	if err != nil {
		t.Fatal(err)
	}
	if !first.Fresh {
		t.Fatal("a new database was not seen as one")
	}
	did, err := importDataDir(ctx, s, dir)
	if err != nil || !did {
		t.Fatalf("the data directory was not moved in: %v %v", did, err)
	}
	got, err := s.loadListed()
	if err != nil {
		t.Fatal(err)
	}
	if got.Fresh {
		t.Error("after the move the database is still seen as new")
	}
	same(t, "the portal's own state", got.Core, want.Core)
	same(t, "the devices", got.Devices, want.Devices)
	same(t, "the tags", got.Tags, want.Tags)
	same(t, "the roles", got.Roles, want.Roles)
	same(t, "the scripts", got.Scripts, want.Scripts)
	same(t, "the jobs", got.Jobs, want.Jobs)
	same(t, "the runs", got.Tasks, want.Tasks)
	same(t, "the accounts", got.Accounts, want.Accounts)
	same(t, "the sessions", got.Sessions, want.Sessions)
	same(t, "the activity record", got.Events, want.Events)
	for id := range want.Devices {
		same(t, "the software of "+id, s.software(id), wantSoftware[id])
	}
	for name := range want.Accounts {
		b, err := s.avatar(name)
		if wantPictures[name] == nil {
			if err == nil {
				t.Errorf("%s has a picture in the database and had none", name)
			}
			continue
		}
		if err != nil || !bytes.Equal(b, wantPictures[name]) {
			t.Errorf("the picture of %s did not come back as it was: %v", name, err)
		}
	}
	if n, lines := pgLiveCount(t, s, "SELECT count(*) FROM events"), strings.Count(string(lines), "\n"); n != lines {
		t.Errorf("the activity record has %d lines in the database and had %d in its file", n, lines)
	}
	// Every place in the device's report that could be lost by being
	// folded into the device's row is looked at by name, once. Its file
	// names four updates, one of them (apt curl) twice, and it is read in
	// with that one once: three.
	web := ""
	for id, d := range got.Devices {
		if d.Name == "web-01" {
			web = id
		}
	}
	d := got.Devices[web]
	if d == nil || d.Report == nil || d.Report.Asset == nil || d.Report.Inside == nil || len(d.Seen) != 2 || len(d.Report.Updates) != 3 ||
		len(d.Report.Inside.Containers[0].Packages) != 2 || d.Report.Errors["snap"] == "" || !d.Report.Asset.Booted.Equal(time.Date(2026, 9, 30, 7, 15, 0, 123456000, time.UTC)) ||
		d.Report.Asset.Booted.Location() != time.Local || len(d.ManualTags) != 1 || !d.Caps.Scripts {
		t.Errorf("the device that reported everything did not come back whole: %+v", d)
	}

	// The files are still there, under names that say they are done with,
	// and what was never the portal's state is untouched.
	for _, name := range dataDirEntries {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			t.Errorf("%s is still there under its old name", name)
		}
		if _, err := os.Stat(filepath.Join(dir, name+retiredSuffix)); err != nil {
			t.Errorf("%s was not kept under its new name: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "admin-token")); err != nil {
		t.Errorf("the administrator token's file was touched: %v", err)
	}
	if did, err := importDataDir(ctx, s, dir); did || err != nil {
		t.Errorf("a second start moved the directory in again: %v %v", did, err)
	}
	// A database that holds a portal takes in no other.
	e, _, err := readDataDir(sampleDataDir(t))
	if err != nil {
		t.Fatal(err)
	}
	before := pgLiveCount(t, s, "SELECT count(*) FROM devices")
	if err := s.takeIn(ctx, e); err == nil || !strings.Contains(err.Error(), "already holds a portal") {
		t.Errorf("a second portal was moved into a database that holds one: %v", err)
	}
	if after := pgLiveCount(t, s, "SELECT count(*) FROM devices"); after != before {
		t.Errorf("the refused move changed the database: %d devices, then %d", before, after)
	}
}

// TestPgLiveStoreImportRefused proves that a data directory the database
// cannot hold as it is, is refused whole, with the files left alone.
func TestPgLiveStoreImportRefused(t *testing.T) {
	address := pgLiveDatabase(t)
	dir := sampleDataDir(t)
	orphan := model.Task{ID: "00ff00ff00ff00ff", JobID: "x", JobTitle: "A job for a device that is gone", DeviceID: "abcdefabcdef", State: "done"}
	if err := hostos.WriteJSON(filepath.Join(dir, "tasks", orphan.ID+".json"), orphan); err != nil {
		t.Fatal(err)
	}
	s := pgLiveStore(t, address)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	did, err := importDataDir(ctx, s, dir)
	if did || err == nil || !strings.Contains(err.Error(), "A job for a device that is gone") || !strings.Contains(err.Error(), "Nothing was changed") {
		t.Fatalf("a run for a device of which there is no record was not refused in words: %v %v", did, err)
	}
	for _, table := range countedTables {
		if n := pgLiveCount(t, s, "SELECT count(*) FROM "+table); n != 0 {
			t.Errorf("the refused move left %d rows in the table %s", n, table)
		}
	}
	if !hasDataFiles(dir) {
		t.Error("the refused move renamed the files")
	}

	// And one the database itself refuses part-way, with a hundred other
	// things already written in the transaction: nothing of it stays.
	os.Remove(filepath.Join(dir, "tasks", orphan.ID+".json"))
	e, _, err := readDataDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for name, a := range e.Accounts {
		twin := *a
		e.Accounts[name+"-filed-twice"] = &twin
		break
	}
	if err := s.takeIn(ctx, e); err == nil {
		t.Fatal("one account under two names was written")
	}
	for _, table := range countedTables {
		if n := pgLiveCount(t, s, "SELECT count(*) FROM "+table); n != 0 {
			t.Errorf("the move the database refused left %d rows in the table %s", n, table)
		}
	}
}

// TestPgLiveStoreChanges makes every kind of change a portal makes and
// proves, after each batch of them, that a store opened afresh reads back
// exactly what the portal holds.
func TestPgLiveStoreChanges(t *testing.T) {
	address := pgLiveDatabase(t)
	dir := sampleDataDir(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	s := pgLiveStore(t, address)
	if _, err := importDataDir(ctx, s, dir); err != nil {
		t.Fatal(err)
	}
	k, err := s.loadListed()
	if err != nil {
		t.Fatal(err)
	}
	// check commits and compares what a second reading of the database
	// gives with what is held here.
	check := func(what string) {
		t.Helper()
		if err := s.commit(); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		var got *stored
		err := s.pool.Tx(ctx, func(tx *postgres.Tx) error {
			var err error
			got, _, err = pgLoad(ctx, deadlined{tx}, eventsHeld)
			return err
		})
		if err == nil {
			err = s.relist(got)
		}
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		same(t, what+": the portal's own state", got.Core, k.Core)
		same(t, what+": the devices", got.Devices, k.Devices)
		same(t, what+": the tags", got.Tags, k.Tags)
		same(t, what+": the roles", got.Roles, k.Roles)
		same(t, what+": the scripts", got.Scripts, k.Scripts)
		same(t, what+": the jobs", got.Jobs, k.Jobs)
		same(t, what+": the runs", got.Tasks, k.Tasks)
		same(t, what+": the accounts", got.Accounts, k.Accounts)
		same(t, what+": the sessions", got.Sessions, k.Sessions)
	}
	xmin := func(table, id string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		var out string
		column := "device_id"
		if table == "devices" {
			column = "id"
		}
		if err := s.pool.QueryRow(ctx, "SELECT coalesce(min(xmin::text::bigint)::text, 'no rows') FROM "+table+" WHERE "+column+" = $1", id).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	var web *Device
	for _, d := range k.Devices {
		if d.Name == "web-01" {
			web = d
		}
	}

	// A device asks for work: its row changes and nothing else of it is
	// written again.
	updates, software := xmin("device_updates", web.ID), xmin("device_software", web.ID)
	row := xmin("devices", web.ID)
	web.LastPoll = time.Now()
	s.saveDevice(web)
	check("a device asked for work")
	if xmin("device_updates", web.ID) != updates || xmin("device_software", web.ID) != software {
		t.Error("a device that only asked for work had its report written again")
	}
	if xmin("devices", web.ID) == row {
		t.Error("the device's own row was not written")
	}

	// It reports again: fewer updates, one new, the same software.
	web.Report.Updates = append(web.Report.Updates[:1], model.Update{Provider: "apt", Name: "tzdata", Current: "2025a", Target: "2025b"})
	web.LastSeen = time.Now()
	web.remember(web.LastSeen)
	web.Report.Asset.Nets = web.Report.Asset.Nets[:1]
	web.Report.Inside.Containers = web.Report.Inside.Containers[:1]
	web.Report.Errors = nil
	s.saveDevice(web)
	s.saveSoftware(web.ID, []model.Package{{Kind: "apt", Name: "openssl", Version: "3.0.13-0ubuntu3.5"}, {Kind: "apt", Name: "curl", Version: "8.5.0-2ubuntu10.6"}, {Kind: "snap", Name: "core22", Version: "20250822"}})
	check("a device reported again")
	if xmin("device_updates", web.ID) == updates {
		t.Error("the changed updates were not written")
	}
	if xmin("device_software", web.ID) != software {
		t.Error("software that had not changed was written again")
	}
	if n := pgLiveCount(t, s, "SELECT count(*) FROM device_container_packages WHERE device_id = $1", web.ID); n != 2 {
		t.Errorf("the packages inside its containers: %d rows, want 2", n)
	}
	s.saveSoftware(web.ID, []model.Package{{Kind: "apt", Name: "openssl", Version: "3.0.13-0ubuntu3.6"}})
	if err := s.commit(); err != nil {
		t.Fatal(err)
	}
	same(t, "the software after a change", s.software(web.ID), []model.Package{{Kind: "apt", Name: "openssl", Version: "3.0.13-0ubuntu3.6"}})

	// A new device, and one it looks after, in one change.
	parent := &Device{ID: "aaaaaaaaaaaa", SecretHash: hostos.HashOf("x"), Name: "zz-parent", Enrolled: time.Now()}
	child := &Device{ID: "000000000000", Name: "a-child", Parent: parent.ID, Enrolled: time.Now(), Report: &model.Report{OS: "linux"}}
	k.Devices[parent.ID], k.Devices[child.ID] = parent, child
	s.saveDevice(child)
	s.saveDevice(parent)
	check("a device and the one it looks after")

	// Jobs, runs, scripts and tags come, change and go.
	job := &Job{ID: "0123456789ab", Title: "Made here", Devices: []string{web.ID}, Select: model.Selection{Mode: "all"}, When: "now", Reboot: "never", Created: time.Now()}
	k.Jobs[job.ID] = job
	s.put("jobs", job.ID, job)
	var runs []*model.Task
	for i := 0; i < 40; i++ {
		run := &model.Task{ID: fmt.Sprintf("made-here-%06d", i+1), JobID: job.ID, JobTitle: job.Title, DeviceID: web.ID, Created: time.Now(), NotAfter: time.Now().Add(time.Hour), State: "queued", Run: "feedfeedfeed", Wave: i,
			Steps: []model.Step{{Kind: "refresh", Name: "Refresh package lists"}, {Kind: "apply", Name: "Install updates", Select: &model.Selection{Mode: "all+routine", Young: []string{"apt|curl"}}}, {Kind: "reboot", Name: "Restart if required", IfRequired: true}}}
		k.Tasks[run.ID] = run
		s.put("tasks", run.ID, run)
		runs = append(runs, run)
	}
	check("a job started on forty devices")
	runs[0].State, runs[0].Started = "running", time.Now()
	s.put("tasks", runs[0].ID, runs[0])
	check("a device took its run")
	runs[0].State, runs[0].Finished = "done", time.Now()
	runs[0].Results = []model.StepResult{{Kind: "apply", Name: "Install updates", Status: "ok", Items: []model.ItemResult{{Provider: "apt", Name: "curl", From: "1", To: "2", Status: "installed"}}}, {Kind: "reboot", Name: "Restart if required", Status: "skipped"}}
	s.put("tasks", runs[0].ID, runs[0])
	job.LastRun, job.Runs, job.Enabled = time.Now(), 1, false
	s.put("jobs", job.ID, job)
	check("a run finished")
	for _, run := range runs[1:] {
		delete(k.Tasks, run.ID)
		s.drop("tasks", run.ID)
	}
	runs[0].Results = runs[0].Results[:1]
	s.put("tasks", runs[0].ID, runs[0])
	check("runs were removed and one lost a result")
	if n := pgLiveCount(t, s, "SELECT (SELECT count(*) FROM run_steps WHERE run_id <> $1 AND run_id LIKE 'made-here-%') + (SELECT count(*) FROM run_result_items WHERE run_id = $1)", runs[0].ID); n != 1 {
		t.Errorf("removed runs left steps behind, or a kept one lost its items: %d", n)
	}
	delete(k.Jobs, job.ID)
	s.drop("jobs", job.ID)
	for id, sc := range k.Scripts {
		sc.Body, sc.Updated = "echo changed\n", time.Now()
		s.put("scripts", id, sc)
	}
	k.Scripts["ffffffffffff"] = &model.Script{ID: "ffffffffffff", Name: "made and removed", Shell: "sh", Body: "true"}
	s.put("scripts", "ffffffffffff", k.Scripts["ffffffffffff"])
	delete(k.Scripts, "ffffffffffff")
	s.drop("scripts", "ffffffffffff")
	delete(k.Tags, "canary")
	s.drop("tags", "canary")
	k.Roles["made-here"] = &Role{Name: "made-here", About: "x", Grants: map[string]string{areaDevices: levelRead}}
	s.put("roles", "made-here", k.Roles["made-here"])
	delete(k.Roles, "night-shift")
	s.drop("roles", "night-shift")
	k.Tags["back-again"] = &Tag{Name: "back-again"}
	s.drop("tags", "back-again")
	s.put("tags", "back-again", k.Tags["back-again"])
	check("jobs, scripts and tags came and went")

	// Accounts: one changes, one is made with a session and a picture, and
	// then removed, which takes its keys, sessions and picture with it.
	erin := k.Accounts["erin"]
	erin.Keys, erin.Role, erin.Email = erin.Keys[1:], "operator", ""
	k.Accounts["temp"] = &Account{Name: "temp", Role: "viewer", Email: "erin@example.net", Salt: "00", Hash: "11", Rounds: 1, Created: time.Now(), Keys: []APIKey{{ID: "aaaaaaaaaaaa", Hash: "h", Label: "x", Created: time.Now()}}}
	k.Sessions[hostos.HashOf("temp's")] = &session{CSRF: "c", Expires: time.Now().Add(time.Hour), User: "temp"}
	k.Sessions[hostos.HashOf("nobody's")] = &session{CSRF: "c", Expires: time.Now().Add(time.Hour), User: "no-such-account"}
	s.saveAccounts(k.Accounts)
	s.saveSessions(k.Sessions)
	s.saveAvatar("temp", []byte("a picture"))
	s.saveAvatar("no-such-account", []byte("nobody's picture"))
	if err := s.commit(); err != nil {
		t.Fatalf("an account with a session and a picture: %v", err)
	}
	if n := pgLiveCount(t, s, "SELECT (SELECT count(*) FROM sessions WHERE account = 'temp') * 100 + (SELECT count(*) FROM pictures) * 10 + (SELECT count(*) FROM sessions WHERE account = 'no-such-account')"); n != 120 {
		t.Errorf("temp's session and picture, and nobody's: got %d, want 120", n)
	}
	delete(k.Sessions, hostos.HashOf("nobody's"))
	check("an account was made and another changed")
	delete(k.Accounts, "temp")
	delete(k.Sessions, hostos.HashOf("temp's"))
	s.saveAvatar("temp", nil)
	s.saveAccounts(k.Accounts)
	s.saveSessions(k.Sessions)
	check("an account was removed")
	if n := pgLiveCount(t, s, "SELECT (SELECT count(*) FROM sessions WHERE account = 'temp') + (SELECT count(*) FROM pictures WHERE account = 'temp') + (SELECT count(*) FROM api_keys WHERE account = 'temp')"); n != 0 {
		t.Errorf("a removed account left %d rows behind", n)
	}
	for hash := range k.Sessions {
		delete(k.Sessions, hash)
	}
	s.saveSessions(k.Sessions)
	s.saveAvatar("erin", nil)
	check("everybody signed out")
	if n := pgLiveCount(t, s, "SELECT (SELECT count(*) FROM sessions) + (SELECT count(*) FROM pictures)"); n != 0 {
		t.Errorf("signing out and removing a picture left %d rows", n)
	}

	// The portal's own state, and the activity record in its order.
	k.Core.Settings = Settings{LogLevel: "warn", RunningHours: 12}
	k.Core.Tokens = append(k.Core.Tokens[:0], enrollToken{Hash: hostos.HashOf("a"), Expires: time.Now().Add(time.Hour)}, enrollToken{Hash: hostos.HashOf("a"), Expires: time.Now().Add(time.Hour)})
	k.Core.SeededTags = append(k.Core.SeededTags, "a-later-default")
	k.Core.Admin = hostos.HashOf("a new token")
	s.saveCore(k.Core)
	check("settings, tokens and the administrator token changed")
	before := pgLiveCount(t, s, "SELECT count(*) FROM events")
	long := time.Now().AddDate(0, 0, -100)
	for i := 0; i < 700; i++ {
		s.note(Event{long.Add(time.Duration(i) * time.Nanosecond), "portal", fmt.Sprintf("old line %03d", i)})
	}
	for i := 0; i < 700; i++ {
		s.note(Event{time.Now(), "portal", fmt.Sprintf("line %03d", i)})
	}
	if err := s.commit(); err != nil {
		t.Fatal(err)
	}
	if n := pgLiveCount(t, s, "SELECT count(*) FROM events"); n != before+1400 {
		t.Errorf("the activity record has %d lines, want %d", n, before+1400)
	}
	s.prune(time.Now().AddDate(0, 0, -90))
	s.note(Event{time.Now(), "portal", "the last line"})
	if err := s.commit(); err != nil {
		t.Fatal(err)
	}
	if n := pgLiveCount(t, s, "SELECT count(*) FROM events"); n != before+701 {
		t.Errorf("after pruning the activity record has %d lines, want %d", n, before+701)
	}
	s.close()
	again := pgLiveStore(t, address)
	got, err := again.loadListed()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Events) != eventsHeld || got.Events[eventsHeld-1].What != "the last line" || got.Events[eventsHeld-2].What != "line 699" || got.Events[0].What != "line 201" {
		t.Errorf("the newest lines of the activity record did not come back in their order: %d lines, from %q to %q", len(got.Events), got.Events[0].What, got.Events[len(got.Events)-1].What)
	}
	same(t, "a store opened afresh: the devices", got.Devices, k.Devices)
	same(t, "a store opened afresh: the portal's own state", got.Core, k.Core)
	// Nothing is written again by a store opened afresh for what has not
	// changed since it was read.
	updates = xminOf(t, again, "device_updates", web.ID)
	again.saveDevice(got.Devices[web.ID])
	again.saveAccounts(got.Accounts)
	again.saveCore(got.Core)
	if err := again.commit(); err != nil {
		t.Fatal(err)
	}
	if xminOf(t, again, "device_updates", web.ID) != updates {
		t.Error("a store opened afresh wrote a report again that had not changed")
	}
}

func xminOf(t *testing.T, s *pgStore, table, id string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	var out string
	if err := s.pool.QueryRow(ctx, "SELECT coalesce(min(xmin::text::bigint)::text, 'no rows') FROM "+table+" WHERE device_id = $1", id).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestPgLiveStoreRefusals proves what the store refuses: a second portal on
// one database, a database from a newer program or another one, and any
// more changes after one that could not be written.
func TestPgLiveStoreRefusals(t *testing.T) {
	address := pgLiveDatabase(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	s := pgLiveStore(t, address)
	if _, err := openPgStore(ctx, address, 0); !errors.Is(err, errPgStoreBusy) {
		t.Fatalf("a second portal on the same database: %v", err)
	}
	k, err := s.loadListed()
	if err != nil || !k.Fresh {
		t.Fatalf("a new database: %v", err)
	}
	if err := s.commit(); err != nil {
		t.Errorf("a change of nothing: %v", err)
	}

	// A change the database refuses: nothing of it is written, and nothing
	// after it until everything has been read back.
	s.saveCore(core{Admin: hostos.HashOf("t"), Seeded: true})
	s.put("tags", "kept", &Tag{Name: "kept"})
	if err := s.commit(); err != nil {
		t.Fatal(err)
	}
	s.put("tags", "lost", &Tag{Name: "lost"})
	s.saveDevice(&Device{ID: "bbbbbbbbbbbb", Name: "lost"})
	s.put("tasks", "1111111111111111", &model.Task{ID: "1111111111111111", DeviceID: "no-such-device", State: "queued"})
	s.note(Event{time.Now(), "portal", "lost"})
	if err := s.commit(); err == nil {
		t.Fatal("a run for a device that does not exist was written")
	}
	if n := pgLiveCount(t, s, "SELECT (SELECT count(*) FROM tags) * 100 + (SELECT count(*) FROM devices) * 10 + (SELECT count(*) FROM events)"); n != 100 {
		t.Errorf("a refused change left part of itself behind: %d, want 100", n)
	}
	s.put("tags", "after", &Tag{Name: "after"})
	if err := s.commit(); !errors.Is(err, errPgStoreStale) {
		t.Errorf("a change after one that failed: %v", err)
	}
	if err := s.commit(); err != nil {
		t.Errorf("the refused change was kept for another try: %v", err)
	}
	k, err = s.loadListed()
	if err != nil || k.Fresh || len(k.Tags) != 1 || k.Tags["kept"] == nil {
		t.Fatalf("reading back after a failed change: %v, %d tags", err, len(k.Tags))
	}
	s.put("tags", "after", &Tag{Name: "after"})
	if err := s.commit(); err != nil {
		t.Errorf("a change after reading back: %v", err)
	}

	// The connection is lost: nothing is written over it. The database
	// holds exactly what the store last knew it to hold, which the writer's
	// row proves, so a new connection goes on where the old one was and
	// nothing has to be read back.
	s.mu.Lock()
	s.beat = time.Now() // so that the store asks whether it is there, and writes nothing
	s.mu.Unlock()
	var pid int
	if err := s.w.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, "SELECT pg_terminate_backend($1::int)", pid); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for s.alive() && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if s.alive() {
		t.Fatal("the store did not notice that its connection was ended")
	}
	s.put("tags", "while-away", &Tag{Name: "while-away"})
	if err := s.commit(); err == nil {
		t.Fatal("a change was written over a connection that was lost")
	}
	if err := s.reopen(); err != nil {
		t.Fatal(err)
	}
	if !s.settled() {
		t.Fatal("a database that holds exactly what it held is to be read back all the same")
	}
	s.put("tags", "went-on", &Tag{Name: "went-on"})
	if err := s.commit(); err != nil {
		t.Errorf("a change on a new connection to a database that is unchanged: %v", err)
	}
	if k, err = s.loadListed(); err != nil || len(k.Tags) != 3 || k.Tags["while-away"] != nil {
		t.Fatalf("what the database holds after the store went on: %v, %d tags", err, len(k.Tags))
	}

	// Whenever that cannot be proved, everything has to be read back
	// before anything is written. The writer's row bears another moment
	// than the store's last word: something was written that the store
	// does not know of, or the database was put back to an earlier state.
	again := func(why string) {
		t.Helper()
		if err := s.reopen(); err != nil {
			t.Fatalf("%s: %v", why, err)
		}
		if s.settled() {
			t.Fatalf("%s, and the store goes on without reading back", why)
		}
		s.put("tags", "too-soon", &Tag{Name: "too-soon"})
		if err := s.commit(); !errors.Is(err, errPgStoreStale) {
			t.Errorf("%s: a change before reading back: %v", why, err)
		}
		if k, err = s.loadListed(); err != nil || len(k.Tags) != 3 {
			t.Fatalf("%s: reading back: %v, %d tags", why, err, len(k.Tags))
		}
		if err := s.reopen(); err != nil || !s.settled() {
			t.Fatalf("%s: after reading back the store is not sure of its database again: %v", why, err)
		}
	}
	if _, err := s.pool.Exec(ctx, "UPDATE portal_writer SET seen = seen - interval '1 second'"); err != nil {
		t.Fatal(err)
	}
	again("the writer's row bears an earlier moment")
	if _, err := s.pool.Exec(ctx, "UPDATE portal_writer SET seen = seen + interval '1 microsecond'"); err != nil {
		t.Fatal(err)
	}
	again("the writer's row bears a later moment")
	// A commit whose answer never came may have been kept.
	s.mu.Lock()
	s.doubt = true
	s.mu.Unlock()
	again("a commit's answer never came")
	// The store cannot tell which moment the row bears: its own word to
	// the database, between changes, went unanswered.
	s.mu.Lock()
	s.seen = ""
	s.mu.Unlock()
	again("the store's last word went unanswered")
	// A change and the word between changes both move the moment on, and
	// the store keeps up with both.
	s.put("tags", "one-more", &Tag{Name: "one-more"})
	if err := s.commit(); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.beat = time.Time{}
	s.mu.Unlock()
	if !s.alive() {
		t.Fatal("the store's word to its database was not taken")
	}
	if err := s.reopen(); err != nil || !s.settled() {
		t.Fatalf("after a change and a word between changes the store is not sure of its database: %v", err)
	}
	s.drop("tags", "one-more")
	if err := s.commit(); err != nil {
		t.Fatal(err)
	}
	if k, err = s.loadListed(); err != nil || len(k.Tags) != 3 {
		t.Fatalf("reading back at the end: %v, %d tags", err, len(k.Tags))
	}
	if _, err := openPgStore(ctx, address, 0); !errors.Is(err, errPgStoreBusy) {
		t.Errorf("a second portal after the first one's connection was replaced: %v", err)
	}

	// A portal that has not been heard from for a minute may be replaced,
	// and from then on nothing it tries to write is written.
	if _, err := s.pool.Exec(ctx, "UPDATE portal_writer SET seen = now() - interval '61 seconds'"); err != nil {
		t.Fatal(err)
	}
	other, err := openPgStore(ctx, address, 0)
	if err != nil {
		t.Fatalf("a portal after the first was not heard from for a minute: %v", err)
	}
	if _, err := other.loadListed(); err != nil {
		t.Fatal(err)
	}
	s.put("tags", "from-the-one-replaced", &Tag{Name: "from-the-one-replaced"})
	if err := s.commit(); !errors.Is(err, errPgStoreBusy) {
		t.Errorf("a change by a portal that was replaced: %v", err)
	}
	s.beat = time.Time{} // as if ten seconds had passed
	if s.alive() {
		t.Error("a portal that was replaced still thinks it can write")
	}
	if err := s.reopen(); !errors.Is(err, errPgStoreBusy) {
		t.Errorf("a portal that was replaced took its place back while the other runs: %v", err)
	}
	other.put("tags", "from-the-other", &Tag{Name: "from-the-other"})
	if err := other.commit(); err != nil {
		t.Errorf("a change by the portal that took over: %v", err)
	}
	if n := pgLiveCount(t, other, "SELECT count(*) FROM tags WHERE name LIKE 'from-the-%'"); n != 1 {
		t.Errorf("tags written by the two portals: %d, want the one of the portal that took over", n)
	}
	// One that stops says so, and the next need not wait.
	other.close()
	s.close()
	last := pgLiveStore(t, address)
	if _, err := last.loadListed(); err != nil {
		t.Fatal(err)
	}
	last.close()

	// The schema: a step that fails leaves nothing, a database from a newer
	// program, from another program, or with a gap is not touched.
	steps, err := migrations()
	if err != nil || len(steps) == 0 {
		t.Fatal(err)
	}
	cfg, err := postgres.ParseAddress(address)
	if err != nil {
		t.Fatal(err)
	}
	c, err := postgres.Connect(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	broken := append(append([]migration{}, steps...), migration{len(steps) + 1, "half-done", "CREATE TABLE half_done (id text);\nINSERT INTO half_done VALUES ('x');\nALTER TABLE no_such_table ADD COLUMN x text;"})
	if err := pgMigrate(ctx, c, broken); err == nil {
		t.Fatal("a schema step that fails was accepted")
	}
	var n int
	if err := c.QueryRow(ctx, "SELECT (SELECT count(*) FROM pg_tables WHERE tablename = 'half_done') + (SELECT count(*) FROM schema_migrations WHERE version > $1)", len(steps)).Scan(&n); err != nil || n != 0 {
		t.Errorf("a schema step that failed left something behind: %d %v", n, err)
	}
	if err := pgMigrate(ctx, c, steps); err != nil {
		t.Errorf("the schema of a database that is up to date: %v", err)
	}
	if _, err := c.Exec(ctx, "INSERT INTO schema_migrations (version, name) VALUES ($1, 'from-the-future')", len(steps)+1); err != nil {
		t.Fatal(err)
	}
	_, err = openPgStore(ctx, address, 0)
	if err == nil || !strings.Contains(err.Error(), "newer patchbreech") || !strings.Contains(err.Error(), "Nothing was changed") {
		t.Errorf("a database from a newer program: %v", err)
	}
	if _, err := c.Exec(ctx, "UPDATE schema_migrations SET version = version + 5 WHERE name = 'from-the-future'"); err != nil {
		t.Fatal(err)
	}
	if _, err = openPgStore(ctx, address, 0); err == nil || !strings.Contains(err.Error(), "gap") {
		t.Errorf("a record of schema steps with a gap: %v", err)
	}
	if _, err := c.Exec(ctx, "DELETE FROM schema_migrations WHERE name = 'from-the-future'"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Exec(ctx, "UPDATE schema_migrations SET name = 'somebody-elses' WHERE version = 1"); err != nil {
		t.Fatal(err)
	}
	if _, err = openPgStore(ctx, address, 0); err == nil || !strings.Contains(err.Error(), "another program") {
		t.Errorf("a database whose schema is another program's: %v", err)
	}
}

// TestPgLiveStoreHostile stores what a broken or hostile agent could send,
// and proves that none of it can stop a change from being written.
func TestPgLiveStoreHostile(t *testing.T) {
	address := pgLiveDatabase(t)
	s := pgLiveStore(t, address)
	if _, err := s.loadListed(); err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("x", 9000)
	nul := "be\x00fore\\u0000 and \\\\u0000 after \xff\xfe \u2028 \U0001F98A"
	var software []model.Package
	for i := 0; i < 20000; i++ {
		software = append(software, model.Package{Kind: "apt", Name: fmt.Sprintf("package-%05d", i), Version: "1.0-" + nul})
	}
	d := &Device{ID: "cccccccccccc", SecretHash: nul, Name: long, Enrolled: time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC), LastSeen: time.Date(20000, 1, 1, 0, 0, 0, 0, time.UTC),
		ManualTags: []string{"a", "a", nul, ""}, Packages: 1 << 40,
		Report: &model.Report{Hostname: nul, OS: long, Arch: nul, Agent: nul, Interval: -5, Providers: []string{"", nul, long},
			Updates: []model.Update{
				{Provider: long, Name: long, Current: long, Target: long, CVEs: []string{long, nul, ""}, Severity: long, Blocked: nul},
				{Provider: "apt", Name: nul, Target: "2"},
				{},
			},
			Errors: map[string]string{nul: long, "": ""},
			Asset: &model.Asset{Maker: nul, Serial: long, SystemID: long, Version: long, Cores: -1, MemoryMB: 1 << 50, Booted: time.Date(9999, 12, 31, 23, 59, 59, 999999999, time.UTC),
				Disks: []model.Disk{{Name: nul, GB: -1}, {Name: nul, GB: -1}}, Nets: []model.Net{{Name: nul, MAC: long, Addrs: []string{nul, "", long}}}},
			Guests: []model.GuestSeen{{Name: nul, MACs: []string{nul, long}}, {}},
			Inside: &model.Inside{Note: nul, Containers: []model.InsideContainer{{Name: nul, ID: long, ReadAt: time.Date(-50, 1, 1, 0, 0, 0, 0, time.UTC), Packages: []model.Package{{Kind: long, Name: long, Version: nul}}, LateNote: nul, LateAt: time.Date(-50, 1, 1, 0, 0, 0, 0, time.UTC), Late: []model.Update{{Provider: long, Name: nul, Current: long, Target: nul, CVEs: []string{nul}, Severity: long}}}}},
		}}
	d.Seen = map[string]time.Time{seenKey(d.Report.Updates[1]): time.Date(12000, 1, 1, 0, 0, 0, 0, time.UTC), seenKey(d.Report.Updates[0]): time.Now()}
	s.saveCore(core{Admin: nul, Tokens: []enrollToken{{Hash: nul, Expires: time.Time{}}}, SeededTags: []string{nul, nul}})
	s.saveDevice(d)
	s.saveSoftware(d.ID, software)
	s.put("tags", nul, &Tag{Name: nul, Rule: Rule{Name: nul}})
	s.put("scripts", "s1", &model.Script{ID: "s1", Name: nul, Body: nul + long})
	s.put("jobs", "j1", &Job{ID: "j1", Title: nul, Devices: []string{nul, nul}, Pre: []model.Action{{Kind: nul, Script: nul}}, Select: model.Selection{Mode: nul, Items: []model.Item{{Provider: nul, Name: nul}}, Exclude: []string{nul}}, At: time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC)})
	s.put("tasks", "t1", &model.Task{ID: "t1", DeviceID: d.ID, JobTitle: nul, State: nul, Steps: []model.Step{{Kind: nul, Body: nul, Select: &model.Selection{Mode: nul, Young: []string{nul}}}},
		Results: []model.StepResult{{Kind: nul, Output: long + nul, Exit: -1 << 40, Items: []model.ItemResult{{Provider: long, Name: long, Detail: nul}}}}})
	s.saveAccounts(map[string]*Account{"x": {Name: "x", Email: nul, Display: nul, LastStep: 1 << 62, Keys: []APIKey{{ID: nul, Label: nul, About: nul, Scope: KeyScope{Grants: map[string]string{nul: nul}, Devices: nul, Tags: []string{nul}}}, {ID: nul}}}})
	s.saveSessions(map[string]*session{nul: {CSRF: nul, User: "x"}})
	s.saveAvatar("x", []byte{0, 1, 2, 0, 255})
	s.note(Event{time.Date(30000, 1, 1, 0, 0, 0, 0, time.UTC), nul, nul + long})
	if err := s.commit(); err != nil {
		t.Fatalf("a change with everything in it that a database cannot hold as it is: %v", err)
	}
	k, err := s.loadListed()
	if err != nil {
		t.Fatal(err)
	}
	got := k.Devices[d.ID]
	if got == nil || got.Report == nil {
		t.Fatalf("the device did not come back: %+v", got)
	}
	// The zero character is gone and bytes that are no text are marked as
	// such. A backslash in front of u0000 that is text, not an escape, is
	// kept: `\u0000` typed out by somebody is six ordinary characters.
	if want := "before\\u0000 and \\\\u0000 after \uFFFD\uFFFD \u2028 \U0001F98A"; got.Report.Hostname != want {
		t.Errorf("text with a zero character in it came back as %q, want %q", got.Report.Hostname, want)
	}
	if strings.ContainsRune(got.Report.Hostname, 0) || strings.ContainsRune(k.Scripts["s1"].Body, 0) {
		t.Error("a zero character came back out of the database")
	}
	if !got.Enrolled.IsZero() || !got.LastSeen.IsZero() || !got.Report.Inside.Containers[0].ReadAt.IsZero() || got.Report.Asset.Booted.IsZero() || len(got.Seen) != 1 {
		t.Errorf("moments no timestamp can hold were not left empty, or one it can hold was: %v %v %v %v %d", got.Enrolled, got.LastSeen, got.Report.Inside.Containers[0].ReadAt, got.Report.Asset.Booted, len(got.Seen))
	}
	if len(got.Report.Updates) != 3 || len(got.Report.Updates[0].Current) != 9000 || len(got.Report.Updates[0].Name) != 255 || len(got.ManualTags) != 4 || got.Packages != 1<<40 ||
		got.Report.Asset.MemoryMB != 1<<50 || len(got.Report.Inside.Containers[0].Packages) != 1 || len(got.Report.Errors) != 2 {
		t.Errorf("the rest of the device: %d updates, %d-byte version, %d-byte name, %d tags", len(got.Report.Updates), len(got.Report.Updates[0].Current), len(got.Report.Updates[0].Name), len(got.ManualTags))
	}
	if list := s.software(d.ID); len(list) != 20000 || list[19999].Name != "package-19999" {
		t.Errorf("twenty thousand packages: %d came back", len(list))
	}
	if b, err := s.avatar("x"); err != nil || !reflect.DeepEqual(b, []byte{0, 1, 2, 0, 255}) {
		t.Errorf("a picture's bytes: %v %v", b, err)
	}
	if len(k.Accounts["x"].Keys) != 2 || k.Accounts["x"].LastStep != 1<<62 || len(k.Sessions) != 1 || len(k.Tasks["t1"].Results[0].Items) != 1 || k.Tasks["t1"].Results[0].Exit != -1<<40 {
		t.Errorf("the account, its keys and session, or the run: %+v", k.Accounts["x"])
	}
	// The same again changes nothing, so nothing is written: the sums are
	// of what was sent, cleaned, and that is what was read back.
	before := xminOf(t, s, "device_updates", d.ID)
	s.saveDevice(got)
	if err := s.commit(); err != nil {
		t.Fatal(err)
	}
	if xminOf(t, s, "device_updates", d.ID) != before {
		t.Error("a device read back and saved unchanged was written again")
	}
}

// TestPgLiveStoreBackup backs a portal up from one database and restores
// it into another, and proves that the second holds what the first did.
func TestPgLiveStoreBackup(t *testing.T) {
	from, to := pgLiveDatabase(t), pgLiveDatabase(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	s := pgLiveStore(t, from)
	if _, err := importDataDir(ctx, s, sampleDataDir(t)); err != nil {
		t.Fatal(err)
	}
	want, err := s.loadListed()
	if err != nil {
		t.Fatal(err)
	}
	// What a report made is in a backup too. The sample has reports and
	// nothing they made, since files never held any.
	report := want.Accounts["erin"].Reports[0].ID
	first := time.Now().Add(-time.Hour).UTC().Truncate(time.Microsecond)
	for i, sheet := range []string{"device\nweb-01\n", "device\nweb-01\nweb-02\n"} {
		s.saveReportResult(reportResult{Report: report, Account: "erin", Made: first.Add(time.Duration(i) * time.Minute), Lines: i + 1, Size: len(sheet), Gz: []byte(sheet)}, 5)
	}
	// So are the numbers of each day, which no file ever held either.
	s.noteNumbers(numberOp{numberSet, []dayNumber{{"2026-10-01", "", "devices", 4}, {"2026-10-01", "tag:site:north", "current", 2}, {"2026-10-02", "", "devices", 5}}})
	s.noteNumbers(numberOp{numberAdd, []dayNumber{{"2026-10-02", "", "installed", 7}}})
	// And how long devices waited for their fixes, those installed too.
	if _, err := s.pool.Exec(ctx, `INSERT INTO fixes (device_id, provider, name, severity, cves, opened, closed)
SELECT id, 'apt', 'was-waiting', 'critical', '{CVE-2026-1,CVE-2026-2}', now() - interval '9 days', now() - interval '2 days' FROM devices`); err != nil {
		t.Fatal(err)
	}
	// And the source package a device named for what is installed on it.
	if _, err := s.pool.Exec(ctx, "UPDATE device_software SET source = name || '-source'"); err != nil {
		t.Fatal(err)
	}
	if err := s.commit(); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "portal.backup")
	// The backup is made while the store is open, as it is while a portal runs.
	said, err := backupTo(ctx, from, file)
	if err != nil || !strings.Contains(said, "4 devices, 3 installed packages, 4 jobs,") {
		t.Fatalf("the backup: %q %v", said, err)
	}
	if st, err := os.Stat(file); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("the backup's file is not its owner's alone: %v", err)
	}
	if _, err := backupTo(ctx, from, file); err == nil || !strings.Contains(err.Error(), "already there") {
		t.Errorf("a backup over a file that is there: %v", err)
	}
	if _, err := restoreFrom(ctx, from, file); !errors.Is(err, errPgStoreBusy) {
		t.Errorf("a restore into a database a portal is running on: %v", err)
	}
	if _, err := backupTo(ctx, to, file+".none"); err == nil || !strings.Contains(err.Error(), "holds no portal") {
		t.Errorf("a backup of a database that holds nothing: %v", err)
	}
	said, err = restoreFrom(ctx, to, file)
	if err != nil || !strings.Contains(said, "4 devices, 3 installed packages, 4 jobs,") {
		t.Fatalf("the restore: %q %v", said, err)
	}
	r := pgLiveStore(t, to)
	got, err := r.loadListed()
	if err != nil {
		t.Fatal(err)
	}
	same(t, "the portal's own state", got.Core, want.Core)
	same(t, "the devices", got.Devices, want.Devices)
	same(t, "the tags", got.Tags, want.Tags)
	same(t, "the roles", got.Roles, want.Roles)
	same(t, "the scripts", got.Scripts, want.Scripts)
	same(t, "the jobs", got.Jobs, want.Jobs)
	same(t, "the runs", got.Tasks, want.Tasks)
	same(t, "the accounts", got.Accounts, want.Accounts)
	same(t, "the sessions", got.Sessions, want.Sessions)
	same(t, "the activity record", got.Events, want.Events)
	for id := range want.Devices {
		same(t, "the software of "+id, r.software(id), s.software(id))
		for _, one := range r.software(id) {
			if one.Source != one.Name+"-source" {
				t.Errorf("%s: the source package of %s did not come back: %q", id, one.Name, one.Source)
			}
		}
	}
	had, _ := s.reportResults([]string{report})
	have, err := r.reportResults([]string{report})
	if err != nil || len(had[report]) != 2 {
		t.Fatalf("what the report made, before and after: %d and %d, %v", len(had[report]), len(have[report]), err)
	}
	same(t, "what the report made", have[report], had[report])
	for _, m := range had[report] {
		a, errA := s.reportResult(report, m.Made)
		b, errB := r.reportResult(report, m.Made)
		if errA != nil || errB != nil || !bytes.Equal(a, b) || len(a) != m.Size {
			t.Errorf("the spreadsheet made at %s: %d bytes then %d, %v %v", m.Made, len(a), len(b), errA, errB)
		}
	}
	days, errA := s.numbers("2026-01-01", "2026-12-31", true)
	back, errB := r.numbers("2026-01-01", "2026-12-31", true)
	if errA != nil || errB != nil || len(days) != 4 {
		t.Fatalf("the numbers of each day, before and after: %d and %d, %v %v", len(days), len(back), errA, errB)
	}
	same(t, "the numbers of each day", back, days)
	for name := range want.Accounts {
		a, errA := s.avatar(name)
		b, errB := r.avatar(name)
		if (errA == nil) != (errB == nil) || !bytes.Equal(a, b) {
			t.Errorf("the picture of %s: %v, then %v", name, errA, errB)
		}
	}
	for _, table := range append([]string{"fixes"}, countedTables...) {
		if a, b := pgLiveCount(t, s, "SELECT count(*) FROM "+table), pgLiveCount(t, r, "SELECT count(*) FROM "+table); a != b {
			t.Errorf("the table %s holds %d rows where it was backed up and %d where it was restored", table, a, b)
		}
	}
	// A second backup, of the restored portal, is the first one again but
	// for the moment it was made.
	again := file + ".again"
	if _, err := backupTo(ctx, to, again); err != nil {
		t.Fatal(err)
	}
	a, _ := os.ReadFile(file)
	b, _ := os.ReadFile(again)
	_, a, _ = bytes.Cut(a, []byte("\n"))
	_, b, _ = bytes.Cut(b, []byte("\n"))
	if len(a) == 0 || !bytes.Equal(a, b) {
		t.Errorf("a backup of the restored portal differs from the backup it was restored from (%d and %d bytes)", len(a), len(b))
	}
	// With its portal stopped, a database that holds one still takes no other.
	s.close()
	if _, err := restoreFrom(ctx, from, file); err == nil || !strings.Contains(err.Error(), "already holds a portal") {
		t.Errorf("a restore into a database that holds a portal: %v", err)
	}
	if n := pgLiveCount(t, r, "SELECT count(*) FROM devices"); n != 4 {
		t.Errorf("after the refused restore the other database holds %d devices", n)
	}
}
