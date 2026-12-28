// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

// Tests of the store's own workings that need no server.

import (
	"encoding/json"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

func TestPgCleanJSON(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"plain", "plain"},
		{"a\x00b", "ab"},
		{"\x00", ""},
		{"\x00\x00x\x00", "x"},
		{`typed out: \u0000`, `typed out: \u0000`},
		{`two backslashes: \\u0000`, `two backslashes: \\u0000`},
		{"a backslash, then the real thing: \\\x00.", `a backslash, then the real thing: \.`},
		{"\\\\\x00\\", `\\\`},
		{"quote \" and \x00 newline \n tab \t", "quote \" and  newline \n tab \t"},
		{"<&> \x00é\U0001F98A", "<&> é\U0001F98A"},
	} {
		raw, err := json.Marshal(map[string]any{"k\x00": []string{c.in}})
		if err != nil {
			t.Fatal(err)
		}
		clean := pgCleanJSON(raw)
		if strings.Contains(string(clean), `\u0000`) && !strings.Contains(c.want, `u0000`) {
			t.Errorf("%q: the escape is still there: %s", c.in, clean)
		}
		var back map[string][]string
		if err := json.Unmarshal(clean, &back); err != nil {
			t.Errorf("%q: what is left is not JSON: %v: %s", c.in, err, clean)
			continue
		}
		if got := back["k"]; len(got) != 1 || got[0] != c.want {
			t.Errorf("%q came back as %q, want %q", c.in, got, c.want)
		}
	}
	untouched := []byte(`{"a":"b"}`)
	if got := pgCleanJSON(untouched); &got[0] != &untouched[0] {
		t.Error("JSON with nothing to take out was copied")
	}
	if got := pgText("a\x00b\xff"); got != "ab�" {
		t.Errorf("pgText: %q", got)
	}
}

func TestPgStamp(t *testing.T) {
	if stamp(time.Time{}) != nil || stamp(time.Date(0, 6, 1, 0, 0, 0, 0, time.UTC)) != nil || stamp(time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)) != nil || stamp(time.Date(-4000, 1, 1, 0, 0, 0, 0, time.UTC)) != nil {
		t.Error("a moment that was never set, or that no timestamp can hold, was given a value")
	}
	// The last moment a timestamp can hold, seen from a zone where the
	// year is already the next one.
	east := time.FixedZone("east", 14*3600)
	last := time.Date(9999, 12, 31, 23, 59, 59, 999999999, time.UTC).In(east)
	got := stamp(last)
	if got == nil || got.Location() != time.UTC || got.Nanosecond() != 999999000 {
		t.Fatalf("the last moment of the year 9999: %v", got)
	}
	if _, err := json.Marshal(got); err != nil {
		t.Errorf("a moment that was stamped cannot be sent: %v", err)
	}
	at := time.Date(2026, 10, 7, 12, 0, 0, 123456789, east)
	if back := moment(stamp(at)); !back.Equal(at.Truncate(time.Microsecond)) || back.Location() != time.Local {
		t.Errorf("a moment there and back: %v", back)
	}
	if !moment(nil).IsZero() {
		t.Error("an empty column is not the moment that was never set")
	}
}

// TestPgRowsMatchSchema reads the schema steps and proves that every row
// type names exactly the columns of its table, in the table's order, so
// that a column added to one and forgotten in the other fails here and not
// at a customer's. A column a later step adds stands after the others.
func TestPgRowsMatchSchema(t *testing.T) {
	steps, err := migrations()
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) == 0 || steps[0].version != 1 {
		t.Fatal("there is no first schema step")
	}
	columns := map[string][]string{}
	table := regexp.MustCompile(`(?s)CREATE TABLE (\w+) \((.*?)\n\);`)
	added := regexp.MustCompile(`^ALTER TABLE (\w+) ADD COLUMN (\w+) `)
	renamed := regexp.MustCompile(`^ALTER TABLE (\w+) RENAME TO (\w+);`)
	recalled := regexp.MustCompile(`^ALTER TABLE (\w+) RENAME COLUMN (\w+) TO (\w+);`)
	dropped := regexp.MustCompile(`^ALTER TABLE (\w+) DROP COLUMN (\w+);`)
	gone := regexp.MustCompile(`^DROP TABLE (\w+);`)
	for _, step := range steps {
		for _, m := range table.FindAllStringSubmatch(step.sql, -1) {
			for _, line := range strings.Split(m[2], "\n") {
				word, _, _ := strings.Cut(strings.TrimSpace(line), " ")
				if word == "" || word == "PRIMARY" || word == "FOREIGN" || word == "CHECK" || word == "UNIQUE" || strings.HasPrefix(word, "--") {
					continue
				}
				columns[m[1]] = append(columns[m[1]], word)
			}
		}
		// A step is read in the order it is written: a table renamed, then
		// columns added to it under its new name, a column renamed.
		for _, line := range strings.Split(step.sql, "\n") {
			if m := renamed.FindStringSubmatch(line); m != nil {
				columns[m[2]] = columns[m[1]]
				delete(columns, m[1])
			}
			if m := gone.FindStringSubmatch(line); m != nil {
				delete(columns, m[1])
			}
			if m := added.FindStringSubmatch(line); m != nil {
				columns[m[1]] = append(columns[m[1]], m[2])
			}
			if m := dropped.FindStringSubmatch(line); m != nil {
				kept := columns[m[1]][:0:0]
				for _, c := range columns[m[1]] {
					if c != m[2] {
						kept = append(kept, c)
					}
				}
				columns[m[1]] = kept
			}
			if m := recalled.FindStringSubmatch(line); m != nil {
				for i, c := range columns[m[1]] {
					if c == m[2] {
						columns[m[1]][i] = m[3]
					}
				}
			}
		}
	}
	// Columns the rows leave to the database or to a statement of their own.
	apart := map[string][]string{"devices": {"software_sum"}, "events": {"id"}}
	for name, row := range map[string]any{
		"portal": rowPortal{}, "settings": rowSetting{}, "seeded_tags": rowSeededTag{}, "software_rules": rowSoftwareRule{}, "sso_providers": rowProvider{}, "holds": rowHold{}, "webhooks": rowWebhook{}, "goals": rowGoal{}, "account_sso": rowAccountSSO{}, "sso_provisioning": rowProvisioner{}, "account_given": rowAccountGiven{}, "enroll_tokens": rowEnrollToken{}, "tags": rowTag{}, "roles": rowRole{},
		"accounts": rowAccount{}, "api_keys": rowAPIKey{}, "saved_views": rowSavedView{}, "reports": rowReport{}, "sessions": rowSession{}, "devices": rowDevice{}, "device_updates": rowUpdate{},
		"device_assets": rowAsset{}, "device_disks": rowDisk{}, "device_nets": rowNet{}, "device_guests": rowGuest{}, "device_package_checks": rowCheckState{}, "package_checks": rowPackageCheck{}, "vendor_programs": rowProgram{}, "device_software": rowSoftware{},
		"device_containers": rowContainer{}, "device_container_packages": rowContainerPackage{}, "device_container_updates": rowContainerUpdate{}, "scripts": rowScript{}, "jobs": rowJob{},
		"runs": rowRun{}, "run_steps": rowRunStep{}, "run_results": rowRunResult{}, "run_result_items": rowRunResultItem{}, "events": rowEvent{},
	} {
		want := columns[name]
		for _, skip := range apart[name] {
			for i, c := range want {
				if c == skip {
					want = append(append([]string{}, want[:i]...), want[i+1:]...)
				}
			}
		}
		if got := pgColumnsOf(reflect.TypeOf(row)); !reflect.DeepEqual(got, want) {
			t.Errorf("the rows of %s have the columns\n  %v\nand the table has\n  %v", name, got, want)
		}
		delete(columns, name)
	}
	delete(columns, "pictures")          // written with a statement of its own
	delete(columns, "portal_writer")     // likewise
	delete(columns, "software_versions") // kept by the database itself, from device_software
	delete(columns, "software_names")    // and this from software_versions
	delete(columns, "pending_updates")   // kept by the database itself, from device_updates
	delete(columns, "report_results")    // written by statements of its own, like pictures
	delete(columns, "daily_numbers")     // likewise
	delete(columns, "fixes")             // likewise, from device_updates
	for _, name := range []string{"open_vulns", "open_vuln_releases", "open_vuln_counts"} {
		delete(columns, name) // likewise, in open.go
	}
	for name := range columns {
		t.Errorf("the table %s has no row type in this test", name)
	}
}

// TestPgEverythingCheck proves that what a database would refuse is named
// in words before anything is written.
func TestPgEverythingCheck(t *testing.T) {
	fresh := func() *wholePortal {
		e := &wholePortal{}
		e.Devices = map[string]*Device{"aa": {ID: "aa", Name: "one"}, "bb": {ID: "bb", Name: "two", Parent: "aa"}}
		e.Tasks = map[string]*model.Task{"t": {ID: "t", DeviceID: "bb", JobTitle: "A job"}}
		e.Accounts = map[string]*Account{"amy": {Name: "amy", Email: "a@example.com"}, "bo": {Name: "bo"}, "cy": {Name: "cy"}}
		return e
	}
	if err := fresh().check(); err != nil {
		t.Errorf("nothing is wrong and it said: %v", err)
	}
	e := fresh()
	e.Devices["bb"].Parent = "zz"
	if err := e.check(); err == nil || !strings.Contains(err.Error(), "two") || !strings.Contains(err.Error(), "zz") {
		t.Errorf("a device looked after by one that is not there: %v", err)
	}
	e = fresh()
	e.Tasks["t"].DeviceID = "zz"
	if err := e.check(); err == nil || !strings.Contains(err.Error(), "A job") {
		t.Errorf("a run for a device that is not there: %v", err)
	}
	e = fresh()
	e.Accounts["cy"].Email = "a@example.com"
	if err := e.check(); err == nil || !strings.Contains(err.Error(), "amy") || !strings.Contains(err.Error(), "cy") {
		t.Errorf("two accounts with one address: %v", err)
	}
}

// TestPgCountsCoverEverything proves that the count made after a move into
// a database leaves no table out.
func TestPgCountsCoverEverything(t *testing.T) {
	steps, err := migrations()
	if err != nil {
		t.Fatal(err)
	}
	// software_versions is kept by the database itself from device_software,
	// which is counted.
	// report_results is what a running portal made, which a data
	// directory never held: a backup carries it, and the test of a backup
	// counts it.
	counted := map[string]bool{"settings": true, "schema_migrations": true, "portal_writer": true, "software_versions": true, "software_names": true, "pending_updates": true, "report_results": true, "daily_numbers": true, "fixes": true,
		// The publishers' data and the counts of it are fetched and made
		// again.
		"open_vulns": true, "open_vuln_releases": true, "open_vuln_counts": true}
	for _, name := range countedTables {
		counted[name] = true
	}
	// The tables there are, each under the name it has now.
	named := map[string]bool{}
	for _, step := range steps {
		for _, m := range regexp.MustCompile(`CREATE TABLE (\w+)`).FindAllStringSubmatch(step.sql, -1) {
			named[m[1]] = true
		}
		for _, m := range regexp.MustCompile(`(?m)^ALTER TABLE (\w+) RENAME TO (\w+);`).FindAllStringSubmatch(step.sql, -1) {
			delete(named, m[1])
			named[m[2]] = true
		}
		for _, m := range regexp.MustCompile(`(?m)^DROP TABLE (\w+);`).FindAllStringSubmatch(step.sql, -1) {
			delete(named, m[1])
		}
	}
	for name := range named {
		if !counted[name] {
			t.Errorf("the table %s is not counted after a move into a database", name)
		}
	}
	dir := sampleDataDir(t)
	e, skipped, err := readDataDir(dir)
	if err != nil || len(skipped) != 0 {
		t.Fatalf("the sample: %v, skipped %v", err, skipped)
	}
	n := e.counts()
	for _, name := range countedTables {
		if n[name] == 0 {
			t.Errorf("the sample has nothing for the table %s, so the tests that use it prove nothing about it", name)
		}
	}
	// What a portal that keeps files reads is what is moved.
	want, _ := fromFiles(t, dir)
	e.Events = e.Events[max(0, len(e.Events)-eventsHeld):]
	same(t, "the data directory read for a move", e.stored, *want)
}
