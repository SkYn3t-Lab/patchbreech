// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

// Moving a portal that kept its state as files into a database: once, in
// one transaction, with every row counted afterward, and with the files
// left where they were under names that say they are no longer used.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/postgres"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// wholePortal is all a portal keeps, as it is carried from a data directory
// or a backup file into a database. Its Events are every line of the
// activity record, not only the newest.
type wholePortal struct {
	stored
	Software map[string][]model.Package
	Pictures map[string][]byte
	// Results are what scheduled reports made. Only a backup has any.
	Results []reportResult
	// Numbers are the numbers of each day. Only a backup has any.
	Numbers []dayNumber
	// Fixes is how long each device waited for its security fixes. Only a
	// backup has any, and one from before they were kept has none.
	Fixes map[string][]keptFix
}

// retiredSuffix is added to the name of each file and directory that was
// moved into a database.
const retiredSuffix = ".moved-to-the-database"

// dataDirEntries are the files and directories a portal kept its state in.
// The logs are not among them: they stay files. Nor is the file that holds
// a new portal's administrator token for its owner to read once.
var dataDirEntries = []string{"portal.json", "accounts.json", "sessions.json", "activity.jsonl", "devices", "software", "scripts", "jobs", "tasks", "tags", "roles", "avatars"}

// hasDataFiles says whether a directory holds a portal's state as files.
func hasDataFiles(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "portal.json"))
	return err == nil
}

// readDataDir reads a portal's state from its files. What the portal itself
// would not have read, a file that is not JSON, is left out here too, and
// named in skipped so that it does not go missing without a word.
func readDataDir(dir string) (e *wholePortal, skipped []string, err error) {
	e = &wholePortal{Software: map[string][]model.Package{}, Pictures: map[string][]byte{}}
	e.Devices, e.Scripts, e.Jobs, e.Tasks = map[string]*Device{}, map[string]*model.Script{}, map[string]*Job{}, map[string]*model.Task{}
	e.Tags, e.Accounts, e.Sessions = map[string]*Tag{}, map[string]*Account{}, map[string]*session{}
	e.Roles = map[string]*Role{}

	b, err := os.ReadFile(filepath.Join(dir, "portal.json"))
	if err != nil {
		return nil, nil, err
	}
	if err := json.Unmarshal(coreAsNow(b), &e.Core); err != nil {
		return nil, nil, fmt.Errorf("portal.json cannot be read: %w", err)
	}
	each := func(sub string, keep func(file string, b []byte) bool) error {
		files, err := filepath.Glob(filepath.Join(dir, sub, "*.json"))
		if err != nil {
			return err
		}
		sort.Strings(files)
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				return err
			}
			if !keep(f, b) {
				skipped = append(skipped, filepath.Join(sub, filepath.Base(f)))
			}
		}
		return nil
	}
	if err := each("devices", func(_ string, b []byte) bool {
		var v Device
		if json.Unmarshal(b, &v) != nil || v.ID == "" {
			return false
		}
		e.Devices[v.ID] = &v
		return true
	}); err != nil {
		return nil, nil, err
	}
	if err := each("scripts", func(_ string, b []byte) bool {
		var v model.Script
		if json.Unmarshal(b, &v) != nil {
			return false
		}
		e.Scripts[v.ID] = &v
		return true
	}); err != nil {
		return nil, nil, err
	}
	if err := each("jobs", func(_ string, b []byte) bool {
		var v Job
		if json.Unmarshal(b, &v) != nil {
			return false
		}
		e.Jobs[v.ID] = &v
		return true
	}); err != nil {
		return nil, nil, err
	}
	if err := each("tasks", func(_ string, b []byte) bool {
		var v model.Task
		if json.Unmarshal(b, &v) != nil {
			return false
		}
		e.Tasks[v.ID] = &v
		return true
	}); err != nil {
		return nil, nil, err
	}
	if err := each("tags", func(_ string, b []byte) bool {
		var v Tag
		if json.Unmarshal(b, &v) != nil {
			return false
		}
		e.Tags[v.Name] = &v
		return true
	}); err != nil {
		return nil, nil, err
	}
	if err := each("roles", func(_ string, b []byte) bool {
		var v Role
		if json.Unmarshal(b, &v) != nil || v.Name == "" {
			return false
		}
		e.Roles[v.Name] = &v
		return true
	}); err != nil {
		return nil, nil, err
	}
	if err := each("software", func(file string, b []byte) bool {
		id := strings.TrimSuffix(filepath.Base(file), ".json")
		var v []model.Package
		if json.Unmarshal(b, &v) != nil {
			return false
		}
		if e.Devices[id] == nil {
			return false
		}
		e.Software[id] = v
		return true
	}); err != nil {
		return nil, nil, err
	}

	if b, err := os.ReadFile(filepath.Join(dir, "accounts.json")); err == nil {
		if err := json.Unmarshal(b, &e.Accounts); err != nil {
			return nil, nil, fmt.Errorf("accounts.json cannot be read: %w", err)
		}
		if e.Accounts == nil {
			e.Accounts = map[string]*Account{}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, nil, err
	}
	for name, a := range e.Accounts {
		if a == nil {
			delete(e.Accounts, name)
			continue
		}
		// The file names each account twice, and the portal goes by the
		// name it is filed under.
		a.Name = name
	}
	// A browser that was signed in is signed in again after the move, but
	// a file of sessions that cannot be read costs nobody more than
	// signing in once.
	if b, err := os.ReadFile(filepath.Join(dir, "sessions.json")); err == nil {
		if json.Unmarshal(b, &e.Sessions) != nil || e.Sessions == nil {
			e.Sessions = map[string]*session{}
			skipped = append(skipped, "sessions.json")
		}
	}
	for name := range e.Accounts {
		b, err := os.ReadFile(filepath.Join(dir, "avatars", name+".png"))
		if err == nil {
			e.Pictures[name] = b
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, nil, err
		}
	}

	b, err = os.ReadFile(filepath.Join(dir, "activity.jsonl"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, nil, err
	}
	bad := 0
	for _, line := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var ev Event
		if json.Unmarshal([]byte(line), &ev) != nil {
			bad++
			continue
		}
		e.Events = append(e.Events, ev)
	}
	if bad > 0 {
		skipped = append(skipped, fmt.Sprintf("activity.jsonl (%s that cannot be read)", text.Plural(bad, "line")))
	}
	e.tidy()
	return e, skipped, nil
}

// check says what in everything a database would refuse, in words that name
// the thing, before anything is written.
func (e *wholePortal) check() error {
	for _, id := range text.SortedKeys(e.Devices) {
		if parent := e.Devices[id].Parent; parent != "" && e.Devices[parent] == nil {
			return fmt.Errorf("the device %s (%s) is looked after by the device %s, of which there is no record", id, e.Devices[id].Name, parent)
		}
	}
	for _, id := range text.SortedKeys(e.Tasks) {
		if t := e.Tasks[id]; e.Devices[t.DeviceID] == nil {
			return fmt.Errorf("the run %s of the job %q is for the device %s, of which there is no record", id, t.JobTitle, t.DeviceID)
		}
	}
	seen := map[string]string{}
	for _, name := range text.SortedKeys(e.Accounts) {
		if email := e.Accounts[name].Email; email != "" {
			if other, taken := seen[email]; taken {
				return fmt.Errorf("the accounts %s and %s have the same email address, and a person signs in with theirs", other, name)
			}
			seen[email] = name
		}
	}
	return nil
}

// batch is everything as one change for a store to write.
func (e *wholePortal) batch() *pgBatch {
	c := e.Core
	b := &pgBatch{
		core: &c, devices: e.Devices, software: e.Software,
		puts:     map[string]map[string]any{"tags": {}, "scripts": {}, "jobs": {}, "tasks": {}, "roles": {}},
		accounts: e.Accounts, accountsSet: true, sessions: e.Sessions, sessionsSet: true,
		pictures: e.Pictures, events: e.Events,
	}
	for _, r := range e.Results {
		b.results = append(b.results, reportKept{r, 0})
	}
	if len(e.Numbers) > 0 {
		b.numbers = []numberOp{{numberSet, e.Numbers}}
	}
	for id, v := range e.Tags {
		b.puts["tags"][id] = v
	}
	for id, v := range e.Roles {
		b.puts["roles"][id] = v
	}
	for id, v := range e.Scripts {
		b.puts["scripts"][id] = v
	}
	for id, v := range e.Jobs {
		b.puts["jobs"][id] = v
	}
	for id, v := range e.Tasks {
		b.puts["tasks"][id] = v
	}
	return b
}

// counts is how many rows of each table everything comes to.
func (e *wholePortal) counts() map[string]int {
	n := map[string]int{
		"portal": 1, "seeded_tags": len(e.Core.SeededTags), "enroll_tokens": len(e.Core.Tokens), "software_rules": len(e.Core.Rules), "sso_providers": len(e.Core.Providers), "holds": len(e.Core.Holds), "package_checks": len(e.Core.PackageChecks), "vendor_programs": len(e.Core.Programs), "webhooks": len(e.Core.Webhooks), "goals": len(e.Core.Goals), "sso_provisioning": len(e.Core.Provisioners),
		"tags": len(e.Tags), "roles": len(e.Roles), "scripts": len(e.Scripts), "jobs": len(e.Jobs), "runs": len(e.Tasks),
		"accounts": len(e.Accounts), "sessions": len(e.Sessions), "pictures": len(e.Pictures),
		"devices": len(e.Devices), "events": len(e.Events),
	}
	for _, a := range e.Accounts {
		n["api_keys"] += len(a.Keys)
		n["account_sso"] += len(a.SSO)
		if a.Given != nil {
			n["account_given"]++
		}
		n["saved_views"] += len(a.Views)
		n["reports"] += len(a.Reports)
	}
	for _, d := range e.Devices {
		n["device_package_checks"] += len(d.PackageChecks)
		r := d.Report
		if r == nil {
			continue
		}
		n["device_updates"] += len(r.Updates)
		if r.Asset != nil {
			n["device_assets"]++
			n["device_disks"] += len(r.Asset.Disks)
			n["device_nets"] += len(r.Asset.Nets)
		}
		n["device_guests"] += len(r.Guests)
		if r.Inside != nil {
			n["device_containers"] += len(r.Inside.Containers)
			for _, c := range r.Inside.Containers {
				n["device_container_packages"] += len(c.Packages)
				n["device_container_updates"] += len(c.Late)
			}
		}
	}
	for _, list := range e.Software {
		// Each version of a package once, as the store writes a list.
		n["device_software"] += len(distinctSoftware(list))
	}
	for _, t := range e.Tasks {
		n["run_steps"] += len(t.Steps)
		n["run_results"] += len(t.Results)
		for _, r := range t.Results {
			n["run_result_items"] += len(r.Items)
		}
	}
	return n
}

// countedTables are the tables counts speaks of, which is every table that
// holds what a portal keeps but the settings, whose rows are only those
// that differ from their defaults.
var countedTables = []string{"portal", "seeded_tags", "enroll_tokens", "software_rules", "sso_providers", "holds", "package_checks", "vendor_programs", "webhooks", "goals", "sso_provisioning", "account_sso", "account_given", "tags", "roles", "scripts", "jobs", "runs", "run_steps", "run_results", "run_result_items",
	"accounts", "api_keys", "saved_views", "reports", "sessions", "pictures", "devices", "device_updates", "device_assets", "device_disks", "device_nets", "device_guests", "device_package_checks", "device_software",
	"device_containers", "device_container_packages", "device_container_updates", "events"}

// takeIn fills a database that holds no portal yet with everything, in one
// transaction, and counts the rows of every table before it commits. Either
// all of it is in the database afterward or none of it is.
func (s *pgStore) takeIn(ctx context.Context, e *wholePortal) error {
	if err := e.check(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.w == nil {
		return postgres.ErrConnClosed
	}
	want := e.counts()
	err := s.w.Tx(ctx, func(tx *postgres.Tx) error {
		if _, err := s.held(ctx, tx); err != nil {
			return err
		}
		var portals int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM portal").Scan(&portals); err != nil {
			return err
		}
		if portals != 0 {
			return errors.New("the database already holds a portal")
		}
		if err := pgWrite(ctx, tx, e.batch(), map[string][32]byte{}, map[string][32]byte{}, map[string]bool{}); err != nil {
			return err
		}
		if err := putFixes(ctx, tx, e.Fixes); err != nil {
			return err
		}
		for _, table := range countedTables {
			var got int
			if err := tx.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&got); err != nil {
				return err
			}
			if got != want[table] {
				return fmt.Errorf("the table %s holds %d rows where %d were written", table, got, want[table])
			}
		}
		return nil
	})
	s.stale = true // load reads back what is there now
	return err
}

// importDataDir moves a portal's files into the database, if the directory
// holds any and the database holds no portal. It says whether it did.
func importDataDir(ctx context.Context, s *pgStore, dir string) (bool, error) {
	if !hasDataFiles(dir) {
		return false, nil
	}
	began := time.Now()
	e, skipped, err := readDataDir(dir)
	if err != nil {
		return false, fmt.Errorf("the files in %s could not be read, so nothing was moved into the database: %w", dir, err)
	}
	if err := s.takeIn(ctx, e); err != nil {
		return false, fmt.Errorf("the files in %s could not be moved into the database. Nothing was changed, in the database or in the files: %w", dir, err)
	}
	for _, name := range skipped {
		logs.Logf("warn", "A file the portal could not read was not moved into the database", "file", filepath.Join(dir, name))
	}
	// From here on the database is what counts. A file that cannot be
	// renamed is said, and is no reason not to start.
	for _, name := range dataDirEntries {
		from := filepath.Join(dir, name)
		if _, err := os.Lstat(from); err != nil {
			continue
		}
		if err := os.Rename(from, from+retiredSuffix); err != nil {
			logs.Logf("error", "A file that was moved into the database could not be renamed; it is no longer used", "file", from, "why", err.Error())
		}
	}
	n := e.counts()
	logs.Logf("info", "Moved this portal's files into the database. The files are kept, renamed, and are no longer used",
		"directory", dir, "renamed_with", retiredSuffix, "devices", fmt.Sprint(n["devices"]), "jobs", fmt.Sprint(n["jobs"]), "runs", fmt.Sprint(n["runs"]),
		"accounts", fmt.Sprint(n["accounts"]), "activity_lines", fmt.Sprint(n["events"]), "took", time.Since(began).Round(time.Millisecond).String())
	return true, nil
}
