// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// A program reads the settings, changes one, is refused what the page would
// refuse, and puts them all back.
func TestTheAPIReadsAndChangesSettings(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	s.account("alex", "admin")
	ask := s.asker(s.key("alex", KeyScope{Grants: map[string]string{areaSettings: levelWrite}, Devices: devicesAll}))

	var all []apiSetting
	if code, said := ask("GET", "/api/v2/settings", "", &all); code != 200 || len(all) != len(settingDefs) {
		t.Fatalf("the settings: %d, %d of %d: %s", code, len(all), len(settingDefs), said)
	}
	at := slices.IndexFunc(all, func(x apiSetting) bool { return x.Key == "session_hours" })
	if at < 0 || all[at].Changed || all[at].Value != all[at].Default || all[at].Least == nil || all[at].Most == nil || all[at].Label == "" || all[at].Group == "" {
		t.Fatalf("a setting nobody changed: %+v", all)
	}
	if level := slices.IndexFunc(all, func(x apiSetting) bool { return x.Key == "log_level" }); level < 0 || len(all[level].Choices) == 0 || all[level].Least != nil {
		t.Errorf("a setting that is one of some values does not say which")
	}
	var one apiSetting
	if code, said := ask("PUT", "/api/v2/settings/session_hours", `{"value": " 8 "}`, &one); code != 200 || one.Key != "session_hours" || one.Value != "8" || !one.Changed {
		t.Errorf("a setting changed: %d %s", code, said)
	}
	if s.p.Cfg().SessionHours != 8 {
		t.Errorf("the setting is not in force: %d", s.p.Cfg().SessionHours)
	}
	for body, why := range map[string]string{
		`{"value": "100000"}`: "nothing was changed. This must be",
		`{"value": "soon"}`:   "nothing was changed. This must be a whole number",
		`{}`:                  "send the value as text",
		`value=8`:             "send the value as text",
	} {
		if code, said := ask("PUT", "/api/v2/settings/session_hours", body, nil); code != http.StatusBadRequest || !strings.Contains(said, why) {
			t.Errorf("%s: %d %s, want 400 with %q", body, code, said, why)
		}
	}
	if s.p.Cfg().SessionHours != 8 {
		t.Errorf("a refused value changed the setting: %d", s.p.Cfg().SessionHours)
	}
	if code, said := ask("PUT", "/api/v2/settings/no_such", `{"value": "1"}`, nil); code != 404 || !strings.Contains(said, "there is no setting called") {
		t.Errorf("a setting that is not there: %d %s", code, said)
	}
	// alex has no address, so there is nowhere to send a test message.
	if code, said := ask("POST", "/api/v2/settings/mail-test", "", nil); code != http.StatusBadRequest || !strings.Contains(said, "has no email address") {
		t.Errorf("a test message for an account without an address: %d %s", code, said)
	}
	if code, said := ask("POST", "/api/v2/settings/reset", "", &all); code != 200 || len(all) != len(settingDefs) ||
		slices.ContainsFunc(all, func(x apiSetting) bool { return x.Changed }) {
		t.Errorf("every setting put back: %d %s", code, said)
	}
	_, _, _, _, events := s.p.snapshot()
	record := 0
	for _, e := range events {
		if e.Who == "alex" {
			record++
		}
	}
	if record < 2 {
		t.Errorf("the activity record has %d lines under the key's owner", record)
	}
}

// A program reads the portal's log and a device's.
func TestTheAPIReadsLogs(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	s.account("alex", "admin")
	ask := s.asker(s.key("alex", KeyScope{Grants: map[string]string{areaLogs: levelRead, areaDevices: levelRead}, Devices: devicesAll}))

	var log apiLog
	if code, said := ask("GET", "/api/v2/logs", "", &log); code != 200 || log.Of != "portal" || log.Day != "now" || log.Level != "info" || log.Lines == nil || log.Days == nil {
		t.Errorf("the portal's log: %d %s", code, said)
	}
	if code, said := ask("GET", "/api/v2/logs?level=debug&limit=1", "", &log); code != 200 || log.Level != "debug" || len(log.Lines) > 1 {
		t.Errorf("the portal's log at another level, one line: %d %s", code, said)
	}
	if code, said := ask("GET", "/api/v2/logs?level=loud", "", nil); code != http.StatusBadRequest || !strings.Contains(said, "debug, info, warn or error") {
		t.Errorf("a level that is none: %d %s", code, said)
	}
	if code, _ := ask("GET", "/api/v2/logs?day=1999-01-01", "", nil); code != 404 {
		t.Errorf("a day there is no log of: %d", code)
	}
	log = apiLog{}
	if code, said := ask("GET", "/api/v2/logs?of="+s.device, "", &log); code != 200 || log.Of != "web-01" || log.Device != s.device || log.Lines == nil || log.Days == nil {
		t.Errorf("a device's log: %d %s", code, said)
	}
	if code, said := ask("GET", "/api/v2/logs?day=now&of="+s.device, "", nil); code != http.StatusBadRequest || !strings.Contains(said, "the portal's own log") {
		t.Errorf("a device's log of now: %d %s", code, said)
	}
	if code, _ := ask("GET", "/api/v2/logs?of=nothing", "", nil); code != 404 {
		t.Errorf("the log of a device that is not there: %d", code)
	}
}

// A program sets up a report for its account, has it made, turns it off and
// on and removes it; another account's key sees it and may not touch it.
func TestTheAPISetsUpReports(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	s.account("alex", "admin")
	s.account("sam", "admin")
	ask := s.asker(s.key("alex", KeyScope{Grants: map[string]string{areaReports: levelWrite, areaDevices: levelRead}, Devices: devicesAll}))
	other := s.asker(s.key("sam", KeyScope{Grants: map[string]string{areaReports: levelWrite, areaDevices: levelRead}, Devices: devicesAll}))

	var made apiReport
	if code, said := ask("POST", "/api/v2/reports", `{"name": " Patches,  weekly ", "page": "/patches", "every": "week", "weekday": 1, "hour": 0}`, &made); code != http.StatusCreated ||
		made.ID == "" || made.Name != "Patches, weekly" || made.Owner != "alex" || !made.Mine || made.Every != "week" || made.Weekday != 1 || made.Hour != 0 ||
		made.Keep != reportKeepUsual || made.Off || made.Made == nil || len(made.Made) != 0 {
		t.Fatalf("a report set up: %d %s", code, said)
	}
	for body, why := range map[string]string{
		`{"name": "Patches, weekly", "page": "/patches", "every": "day", "hour": 6}`: "you already have a report called",
		`{"name": "x", "page": "/nowhere", "every": "day", "hour": 6}`:               `\"page\" is one of`,
		`{"name": "x", "page": "/patches", "every": "day"}`:                          "the hour a report is made at is from 0 to 23",
		`{"name": "x", "page": "/patches", "every": "year", "hour": 6}`:              "every day, every week or every month",
		`{"name": "x", "page": "/patches", "every": "month", "day": 31, "hour": 6}`:  "a day from 1 to 28",
		`name=x`: "send a JSON object",
	} {
		if code, said := ask("POST", "/api/v2/reports", body, nil); code != http.StatusBadRequest || !strings.Contains(said, why) {
			t.Errorf("%s: %d %s, want 400 with %q", body, code, said, why)
		}
	}
	// The key does not read the activity record, so no report of it.
	if code, said := ask("POST", "/api/v2/reports", `{"name": "x", "page": "/activity", "every": "day", "hour": 6}`, nil); code != http.StatusForbidden {
		t.Errorf("a report of a page the key may not read: %d %s", code, said)
	}
	var now apiReport
	if code, said := ask("POST", "/api/v2/reports/"+made.ID+"/now", "", &now); code != 200 || len(now.Made) != 1 || now.Made[0].Size == 0 || now.Last == nil || now.Problem != "" {
		t.Errorf("a report made now: %d %s", code, said)
	}
	if code, said := ask("POST", "/api/v2/reports/"+made.ID+"/off", "", &now); code != 200 || !now.Off {
		t.Errorf("a report turned off: %d %s", code, said)
	}
	if code, said := ask("POST", "/api/v2/reports/"+made.ID+"/on", "", &now); code != 200 || now.Off {
		t.Errorf("a report turned on: %d %s", code, said)
	}
	if code, said := ask("POST", "/api/v2/reports/"+made.ID+"/remove", "", nil); code != http.StatusBadRequest || !strings.Contains(said, "now, off, on") {
		t.Errorf("an action that is none: %d %s", code, said)
	}

	// Another account's key sees it, as not its own, and changes nothing of it.
	var listed []apiReport
	if code, said := other("GET", "/api/v2/reports", "", &listed); code != 200 || len(listed) != 1 || listed[0].ID != made.ID || listed[0].Mine || listed[0].Owner != "alex" || len(listed[0].Made) != 1 {
		t.Errorf("another account's list of reports: %d %s", code, said)
	}
	for _, r := range [][2]string{{"POST", "/now"}, {"POST", "/off"}, {"DELETE", ""}} {
		if code, said := other(r[0], "/api/v2/reports/"+made.ID+r[1], "", nil); code != 404 {
			t.Errorf("another account's key, %s%s: %d %s", r[0], r[1], code, said)
		}
	}
	if code, _ := ask("GET", "/api/v2/reports", "", &listed); code != 200 || len(listed) != 1 || !listed[0].Mine || listed[0].Off {
		t.Errorf("the report after another's tries: %d %+v", code, listed)
	}

	var gone apiDeleted
	if code, said := ask("DELETE", "/api/v2/reports/"+made.ID, "", &gone); code != 200 || gone.ID != made.ID {
		t.Errorf("a report removed: %d %s", code, said)
	}
	if code, _ := ask("DELETE", "/api/v2/reports/"+made.ID, "", nil); code != 404 {
		t.Errorf("removed twice: %d", code)
	}
	if kept, _ := s.p.store.reportResults([]string{made.ID}); len(kept[made.ID]) != 0 {
		t.Errorf("what a removed report made is still kept: %d", len(kept[made.ID]))
	}
}

// Who may: a key that only reads changes nothing, and a key for some devices
// is refused all of it, since none of it is one device's.
func TestWhoMayReachSettingsLogsAndReports(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	s.account("alex", "admin")
	all := map[string]string{areaSettings: levelWrite, areaLogs: levelRead, areaReports: levelWrite, areaDevices: levelRead}
	changes := []struct{ method, path, body string }{
		{"PUT", "/api/v2/settings/session_hours", `{"value": "8"}`},
		{"POST", "/api/v2/settings/reset", ""},
		{"POST", "/api/v2/settings/mail-test", ""},
		{"POST", "/api/v2/reports", `{"name": "x", "page": "/patches", "every": "day", "hour": 6}`},
		{"POST", "/api/v2/reports/nothing/now", ""},
		{"DELETE", "/api/v2/reports/nothing", ""},
	}
	reads := []struct{ method, path, body string }{
		{"GET", "/api/v2/settings", ""}, {"GET", "/api/v2/logs", ""}, {"GET", "/api/v2/reports", ""},
	}
	looks := s.asker(s.key("alex", KeyScope{Grants: map[string]string{areaSettings: levelRead, areaLogs: levelRead, areaReports: levelRead, areaDevices: levelRead}, Devices: devicesAll}))
	for _, r := range reads {
		if code, said := looks(r.method, r.path, r.body, nil); code != 200 {
			t.Errorf("a key that reads: %s %s: %d %s", r.method, r.path, code, said)
		}
	}
	for _, r := range changes {
		if code, said := looks(r.method, r.path, r.body, nil); code != http.StatusForbidden || !strings.Contains(said, "this key needs the permission") {
			t.Errorf("a key that reads: %s %s: %d %s", r.method, r.path, code, said)
		}
	}
	for name, scope := range map[string]KeyScope{
		"tagged devices": {Grants: all, Devices: devicesTagged, Tags: []string{"web"}},
		"chosen devices": {Grants: all, Devices: devicesChosen, IDs: []string{s.device}},
	} {
		some := s.asker(s.key("alex", scope))
		for _, r := range append(changes, reads...) {
			if code, said := some(r.method, r.path, r.body, nil); code != http.StatusForbidden || !strings.Contains(said, "only, and this is kept for the whole fleet") {
				t.Errorf("a key for %s: %s %s: %d %s", name, r.method, r.path, code, said)
			}
		}
	}
	// Nothing above changed a setting.
	if s.p.Cfg().SessionHours == 8 {
		t.Error("a refused request changed a setting")
	}
}
