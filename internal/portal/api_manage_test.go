// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"net/http"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// A program saves a script, reads it back, changes it and deletes it, and a
// script that a check runs is not deleted.
func TestTheAPIKeepsScripts(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	s.account("alex", "admin")
	ask := s.asker(s.key("alex", KeyScope{Grants: map[string]string{areaScripts: levelWrite, areaScriptEditing: levelWrite}, Devices: devicesAll}))

	var made apiScript
	if code, said := ask("POST", "/api/v2/scripts", `{"name": "restart nginx", "body": "systemctl restart nginx\r\n"}`, &made); code != http.StatusCreated ||
		made.ID == "" || made.Name != "restart nginx" || made.Shell != "sh" || made.Body == nil || *made.Body != "systemctl restart nginx\n" || made.Size != len(*made.Body) {
		t.Fatalf("a script saved: %d %s", code, said)
	}
	var listed []apiScript
	if code, said := ask("GET", "/api/v2/scripts", "", &listed); code != 200 || len(listed) != 2 || listed[0].Body != nil || listed[1].Body != nil {
		t.Errorf("the list of scripts, which has no text: %d %s", code, said)
	}
	var one apiScript
	if code, said := ask("GET", "/api/v2/scripts/"+made.ID, "", &one); code != 200 || one.Body == nil || *one.Body != *made.Body {
		t.Errorf("one script with its text: %d %s", code, said)
	}
	if code, said := ask("PUT", "/api/v2/scripts/"+made.ID, `{"name": "restart nginx", "shell": "powershell", "body": "Restart-Service nginx"}`, &one); code != 200 ||
		one.ID != made.ID || one.Shell != "powershell" || *one.Body != "Restart-Service nginx" {
		t.Errorf("a script changed: %d %s", code, said)
	}
	for body, why := range map[string]string{
		`{"name": "", "body": "true"}`:                   "needs a name and some text",
		`{"name": "x", "body": " "}`:                     "needs a name and some text",
		`{"name": "x", "shell": "fish", "body": "true"}`: `\"shell\" is \"sh\" or \"powershell\"`,
		`name=x`: "send a JSON object",
	} {
		if code, said := ask("POST", "/api/v2/scripts", body, nil); code != http.StatusBadRequest || !strings.Contains(said, why) {
			t.Errorf("%s: %d %s, want 400 with %q", body, code, said, why)
		}
	}
	if code, _ := ask("PUT", "/api/v2/scripts/nothing", `{"name": "x", "body": "true"}`, nil); code != 404 {
		t.Errorf("a script that is not there, changed: %d", code)
	}
	if code, _ := ask("GET", "/api/v2/scripts/nothing", "", nil); code != 404 {
		t.Errorf("a script that is not there: %d", code)
	}

	// A check runs it: it stays until the check is gone.
	var check apiCheck
	if code, said := ask("POST", "/api/v2/package-checks", `{"name": "nginx answers", "package": "nginx*", "script": "`+made.ID+`"}`, &check); code != http.StatusCreated || check.Script != made.ID {
		t.Fatalf("a check made: %d %s", code, said)
	}
	if code, said := ask("DELETE", "/api/v2/scripts/"+made.ID, "", nil); code != http.StatusConflict || !strings.Contains(said, "nginx answers") {
		t.Errorf("a script a check runs, deleted: %d %s", code, said)
	}
	var gone apiDeleted
	if code, said := ask("DELETE", "/api/v2/package-checks/"+check.ID, "", &gone); code != 200 || gone.ID != check.ID || gone.Did != "deleted" {
		t.Errorf("the check deleted: %d %s", code, said)
	}
	if code, said := ask("DELETE", "/api/v2/scripts/"+made.ID, "", &gone); code != 200 || gone.ID != made.ID {
		t.Errorf("the script deleted: %d %s", code, said)
	}
	if code, _ := ask("DELETE", "/api/v2/scripts/"+made.ID, "", nil); code != 404 {
		t.Errorf("deleted twice: %d", code)
	}
	_, _, _, _, events := s.p.snapshot()
	record := 0
	for _, e := range events {
		if e.Who == "alex" {
			record++
		}
	}
	if record < 5 {
		t.Errorf("the activity record has %d lines under the key's owner", record)
	}
}

// A program holds a name and lets it go, and makes a rule about software
// and deletes it; what a form would refuse is refused in the form's words.
func TestTheAPIHoldsNamesAndMakesRules(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	s.account("alex", "admin")
	ask := s.asker(s.key("alex", KeyScope{Grants: map[string]string{areaSettings: levelWrite, areaDevices: levelRead, areaInventory: levelRead}, Devices: devicesAll}))

	var hold apiHold
	if code, said := ask("POST", "/api/v2/held", `{"pattern": " postgresql-* ", "tag": "web", "why": "the upgrade  is planned"}`, &hold); code != http.StatusCreated ||
		hold.ID == "" || hold.Pattern != "postgresql-*" || hold.Tag != "web" || hold.Why != "the upgrade is planned" || hold.By != "alex" {
		t.Fatalf("a hold made: %d %s", code, said)
	}
	for body, why := range map[string]string{
		`{"pattern": "postgresql-*", "tag": "web"}`: "held there already",
		`{"pattern": ""}`: "Give the name to hold",
		`{"pattern": "x", "tag": "web", "device": "y"}`:        "a tag or a device, not both",
		`{"pattern": "[", "tag": "web"}`:                       "not a pattern that can be read",
		`{"pattern": "x", "limit_device": "` + s.device + `"}`: "Give the name of what is on that device",
	} {
		if code, said := ask("POST", "/api/v2/held", body, nil); code != http.StatusBadRequest || !strings.Contains(said, why) {
			t.Errorf("%s: %d %s, want 400 with %q", body, code, said, why)
		}
	}
	var holds []apiHold
	if code, said := ask("GET", "/api/v2/held", "", &holds); code != 200 || len(holds) != 1 || holds[0].ID != hold.ID {
		t.Errorf("the list of holds: %d %s", code, said)
	}
	var gone apiDeleted
	if code, said := ask("DELETE", "/api/v2/held/"+hold.ID, "", &gone); code != 200 || gone.ID != hold.ID {
		t.Errorf("a hold let go: %d %s", code, said)
	}
	if code, _ := ask("DELETE", "/api/v2/held/"+hold.ID, "", nil); code != 404 {
		t.Errorf("let go twice: %d", code)
	}

	var rule apiSoftwareRule
	if code, said := ask("POST", "/api/v2/software-rules", `{"pattern": "telnetd", "must": "absent", "name": "no telnet"}`, &rule); code != http.StatusCreated ||
		rule.ID == "" || rule.Pattern != "telnetd" || rule.Must != "absent" || rule.Name != "no telnet" {
		t.Fatalf("a rule made: %d %s", code, said)
	}
	for body, why := range map[string]string{
		`{"pattern": "telnetd", "must": "absent"}`:             "already a rule that says exactly this",
		`{"pattern": "", "must": "absent"}`:                    "Say which software the rule is about",
		`{"pattern": "x", "must": "absent", "tag": "nothing"}`: "There is no tag called",
	} {
		if code, said := ask("POST", "/api/v2/software-rules", body, nil); code != http.StatusBadRequest || !strings.Contains(said, why) {
			t.Errorf("%s: %d %s, want 400 with %q", body, code, said, why)
		}
	}
	var rules []apiSoftwareRule
	if code, said := ask("GET", "/api/v2/software-rules", "", &rules); code != 200 || len(rules) != 1 || rules[0].ID != rule.ID {
		t.Errorf("the list of rules: %d %s", code, said)
	}
	if code, said := ask("DELETE", "/api/v2/software-rules/"+rule.ID, "", &gone); code != 200 || gone.ID != rule.ID {
		t.Errorf("a rule deleted: %d %s", code, said)
	}
	if code, _ := ask("DELETE", "/api/v2/software-rules/"+rule.ID, "", nil); code != 404 {
		t.Errorf("deleted twice: %d", code)
	}
}

// A program says where a program comes from, changes that and deletes it,
// and has a check run again.
func TestTheAPIKeepsChecksAndWhereProgramsComeFrom(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	s.account("alex", "admin")
	ask := s.asker(s.key("alex", KeyScope{Grants: map[string]string{areaScripts: levelWrite}, Devices: devicesAll}))

	const tool = `"name": "tool", "path": "/usr/local/bin/tool", "repo": "team/tool", "file": "tool_{version}.tar.gz", "sum": "checksums.txt", "member": "tool"`
	var made apiProgram
	if code, said := ask("POST", "/api/v2/vendor-releases", `{"id": "chosen-by-the-caller", `+tool+`, "tag": "web"}`, &made); code != http.StatusCreated ||
		made.ID == "" || made.ID == "chosen-by-the-caller" || made.Name != "tool" || made.Tag != "web" || made.By != "alex" || made.Repo != "team/tool" {
		t.Fatalf("where a program comes from, saved: %d %s", code, said)
	}
	if code, said := ask("POST", "/api/v2/vendor-releases", `{`+tool+`, "tag": "web"}`, nil); code != http.StatusBadRequest || !strings.Contains(said, "for the same devices already") {
		t.Errorf("the same again: %d %s", code, said)
	}
	if code, said := ask("POST", "/api/v2/vendor-releases", `{`+tool+`, "tag": "web", "device": "`+s.device+`"}`, nil); code != http.StatusBadRequest || !strings.Contains(said, "a tag or a device, not both") {
		t.Errorf("a tag and a device: %d %s", code, said)
	}
	var changed apiProgram
	if code, said := ask("PUT", "/api/v2/vendor-releases/"+made.ID, `{`+tool+`, "device": "`+s.device+`"}`, &changed); code != 200 || changed.ID != made.ID || changed.Tag != "" || changed.Device != s.device {
		t.Errorf("changed: %d %s", code, said)
	}
	if code, _ := ask("PUT", "/api/v2/vendor-releases/nothing", `{`+tool+`}`, nil); code != 404 {
		t.Errorf("one that is not there, changed: %d", code)
	}
	var all []apiProgram
	if code, said := ask("GET", "/api/v2/vendor-releases", "", &all); code != 200 || len(all) != 1 || all[0].Device != s.device {
		t.Errorf("the list: %d %s", code, said)
	}
	var gone apiDeleted
	if code, said := ask("DELETE", "/api/v2/vendor-releases/"+made.ID, "", &gone); code != 200 || gone.ID != made.ID {
		t.Errorf("deleted: %d %s", code, said)
	}
	if code, _ := ask("DELETE", "/api/v2/vendor-releases/"+made.ID, "", nil); code != 404 {
		t.Errorf("deleted twice: %d", code)
	}

	var check apiCheck
	if code, said := ask("POST", "/api/v2/package-checks", `{"name": "curl works", "package": "curl", "script": "`+s.script+`", "device": "`+s.device+`"}`, &check); code != http.StatusCreated ||
		check.ID == "" || check.Device != s.device || check.By != "alex" {
		t.Fatalf("a check made: %d %s", code, said)
	}
	for body, why := range map[string]string{
		`{"name": "x", "package": "curl", "script": "nothing"}`:                            "Choose the script",
		`{"name": "", "package": "curl", "script": "` + s.script + `"}`:                    "Give the check a name",
		`{"name": "x", "package": "curl", "script": "` + s.script + `", "tag": "nothing"}`: "There is no tag called",
	} {
		if code, said := ask("POST", "/api/v2/package-checks", body, nil); code != http.StatusBadRequest || !strings.Contains(said, why) {
			t.Errorf("%s: %d %s, want 400 with %q", body, code, said, why)
		}
	}
	var checks []apiCheck
	if code, said := ask("GET", "/api/v2/package-checks", "", &checks); code != 200 || len(checks) != 1 || checks[0].ID != check.ID {
		t.Errorf("the list of checks: %d %s", code, said)
	}
	var ran apiRan
	if code, said := ask("POST", "/api/v2/package-checks/"+check.ID+"/run", "", &ran); code != 200 || ran.Check != check.ID {
		t.Errorf("a check run again: %d %s", code, said)
	}
	if code, _ := ask("POST", "/api/v2/package-checks/nothing/run", "", nil); code != 404 {
		t.Errorf("a check that is not there, run: %d", code)
	}
	if code, said := ask("DELETE", "/api/v2/package-checks/"+check.ID, "", &gone); code != 200 || gone.ID != check.ID {
		t.Errorf("a check deleted: %d %s", code, said)
	}
}

// What is kept for the whole fleet is refused a key that is for some
// devices only, and a key that may only read changes none of it.
func TestWhoMayArrangeThroughTheAPI(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	s.account("alex", "admin")
	all := map[string]string{areaScripts: levelWrite, areaScriptEditing: levelWrite, areaSettings: levelWrite, areaDevices: levelRead, areaInventory: levelRead}
	changes := []struct{ method, path, body string }{
		{"POST", "/api/v2/scripts", `{"name": "x", "body": "true"}`},
		{"PUT", "/api/v2/scripts/" + s.script, `{"name": "x", "body": "true"}`},
		{"DELETE", "/api/v2/scripts/" + s.script, ""},
		{"POST", "/api/v2/held", `{"pattern": "x"}`},
		{"DELETE", "/api/v2/held/nothing", ""},
		{"POST", "/api/v2/software-rules", `{"pattern": "x", "must": "absent"}`},
		{"DELETE", "/api/v2/software-rules/nothing", ""},
		{"POST", "/api/v2/package-checks", `{"name": "x", "package": "x", "script": "` + s.script + `"}`},
		{"DELETE", "/api/v2/package-checks/nothing", ""},
		{"POST", "/api/v2/package-checks/nothing/run", ""},
		{"POST", "/api/v2/vendor-releases", `{"name": "x", "path": "/x", "repo": "a/b", "file": "x"}`},
		{"PUT", "/api/v2/vendor-releases/nothing", `{"name": "x", "path": "/x", "repo": "a/b", "file": "x"}`},
		{"DELETE", "/api/v2/vendor-releases/nothing", ""},
	}
	reads := []struct{ method, path, body string }{
		{"GET", "/api/v2/scripts", ""}, {"GET", "/api/v2/scripts/" + s.script, ""}, {"GET", "/api/v2/held", ""},
		{"GET", "/api/v2/software-rules", ""}, {"GET", "/api/v2/package-checks", ""}, {"GET", "/api/v2/vendor-releases", ""},
	}
	looks := s.asker(s.key("alex", KeyScope{Grants: map[string]string{areaScripts: levelRead, areaDevices: levelRead, areaInventory: levelRead}, Devices: devicesAll}))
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
	// Nothing a refused request asked for was done.
	_, _, scripts, _, _ := s.p.snapshot()
	if len(scripts) != 1 || scripts[0].Name != "tidy" || len(s.p.rules()) != 0 {
		t.Errorf("a refused request changed something: %d scripts, %d rules", len(scripts), len(s.p.rules()))
	}
	// An operator may run scripts and may not write them: so has no key that does.
	s.account("sam", "operator")
	if _, err := s.p.NewAPIKey("sam", "a program", "", KeyScope{Grants: map[string]string{areaScriptEditing: levelWrite}, Devices: devicesAll}); err == nil {
		t.Error("an operator made a key that writes scripts")
	}
	if _, err := s.p.NewAPIKey("sam", "a program", "", KeyScope{Grants: map[string]string{areaSettings: levelWrite}, Devices: devicesAll}); err == nil {
		t.Error("an operator made a key that changes settings")
	}
}
