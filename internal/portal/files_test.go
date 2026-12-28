// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

// A store that keeps a portal's state as files in a directory, the way the
// portal itself did before it kept everything in PostgreSQL. It lives on in
// the tests, for two things: it gives the tests of everything but the store
// itself a portal without a database server, and it reads a data directory
// exactly as the old portal read it, which is what a move into a database
// is checked against.

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/support"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// OpenPortal opens a portal that keeps its state as files in a directory,
// which is how the tests of everything but the store itself get a portal
// without a database server.
func OpenPortal(dir string) (*Portal, error) {
	files, err := openFileStore(dir)
	if err != nil {
		return nil, err
	}
	return openPortal(dir, files)
}

// fileStore keeps everything as JSON files in one directory: one file for
// each device, script, job, run and tag, and one each for the portal's own
// state, the accounts, the sessions and the activity record. Every file is
// written whole beside the old one and then moved over it.
type fileStore struct {
	dir string
	// results are what reports made, which is kept in memory.
	results []reportResult
	// days are the numbers of each day, by day, scope and name.
	days map[dayNumber]int64
	// fixes is what fixTable answers.
	fixes []fixCell
	// held is what open_test.go keeps.
	held openHeld
}

func openFileStore(dir string) (*fileStore, error) {
	for _, sub := range []string{"devices", "software", "scripts", "jobs", "tasks", "tags", "roles"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o700); err != nil {
			return nil, err
		}
	}
	return &fileStore{dir: dir}, nil
}

// readDir reads every JSON file in one of the store's directories.
func readDir[T any](s *fileStore, name string, keep func(*T)) {
	files, _ := filepath.Glob(filepath.Join(s.dir, name, "*.json"))
	for _, f := range files {
		var v T
		if b, err := os.ReadFile(f); err == nil && json.Unmarshal(b, &v) == nil {
			keep(&v)
		}
	}
}

func (s *fileStore) load() (*stored, error) {
	k := &stored{
		Devices: map[string]*Device{}, Scripts: map[string]*model.Script{}, Jobs: map[string]*Job{}, Tasks: map[string]*model.Task{},
		Tags: map[string]*Tag{}, Roles: map[string]*Role{}, Accounts: map[string]*Account{}, Sessions: map[string]*session{},
	}
	b, err := os.ReadFile(filepath.Join(s.dir, "portal.json"))
	switch {
	case errors.Is(err, os.ErrNotExist):
		k.Fresh = true
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(b, &k.Core); err != nil {
			return nil, fmt.Errorf("portal.json: %w", err)
		}
	}
	readDir(s, "scripts", func(v *model.Script) { k.Scripts[v.ID] = v })
	readDir(s, "jobs", func(v *Job) { k.Jobs[v.ID] = v })
	readDir(s, "tasks", func(v *model.Task) { k.Tasks[v.ID] = v })
	readDir(s, "tags", func(v *Tag) { k.Tags[v.Name] = v })
	readDir(s, "roles", func(v *Role) {
		if v.Name != "" {
			k.Roles[v.Name] = v
		}
	})
	readDir(s, "devices", func(v *Device) {
		if v.ID != "" {
			k.Devices[v.ID] = v
		}
	})
	if b, err := os.ReadFile(filepath.Join(s.dir, "activity.jsonl")); err == nil {
		lines := strings.Split(strings.TrimSpace(string(b)), "\n")
		if len(lines) > eventsHeld {
			lines = lines[len(lines)-eventsHeld:]
		}
		for _, l := range lines {
			var e Event
			if json.Unmarshal([]byte(l), &e) == nil {
				k.Events = append(k.Events, e)
			}
		}
	}
	if b, err := os.ReadFile(filepath.Join(s.dir, "accounts.json")); err == nil {
		json.Unmarshal(b, &k.Accounts)
		if k.Accounts == nil {
			k.Accounts = map[string]*Account{}
		}
	}
	if b, err := os.ReadFile(filepath.Join(s.dir, "sessions.json")); err == nil {
		json.Unmarshal(b, &k.Sessions)
		if k.Sessions == nil {
			k.Sessions = map[string]*session{}
		}
	}
	return k, nil
}

// A file is written when the portal says what changed, so there is nothing
// left for commit to do, and files are always there.
func (s *fileStore) commit() error { return nil }
func (s *fileStore) alive() bool   { return true }
func (s *fileStore) reopen() error { return nil }

// A store of files cannot say that nothing changed under it.
func (s *fileStore) settled() bool { return false }
func (s *fileStore) close()        {}

func (s *fileStore) saveCore(c core) error {
	return hostos.WriteJSON(filepath.Join(s.dir, "portal.json"), c)
}

// saveDevice writes a device with its list of pending updates. One whose
// list has been let go keeps the list the file has, as the database keeps
// its rows.
func (s *fileStore) saveDevice(d *Device) error {
	path := filepath.Join(s.dir, "devices", d.ID+".json")
	if d.Report == nil || !d.Report.Listless {
		return hostos.WriteJSON(path, d)
	}
	with, report := *d, *d.Report
	var old Device
	if b, err := os.ReadFile(path); err == nil && json.Unmarshal(b, &old) == nil && old.Report != nil {
		report.Updates, with.Seen = old.Report.Updates, old.Seen
	}
	report.Listless = false
	with.Report = &report
	return hostos.WriteJSON(path, &with)
}

func (s *fileStore) saveSoftware(id string, list []model.Package) error {
	return hostos.WriteJSON(filepath.Join(s.dir, "software", id+".json"), list)
}

func (s *fileStore) software(id string) []model.Package {
	b, err := os.ReadFile(filepath.Join(s.dir, "software", id+".json"))
	if err != nil {
		return nil
	}
	var out []model.Package
	json.Unmarshal(b, &out)
	return out
}

// The three below read every device's list as the database store reads
// its count: by going through all of them, which a test's handful allows.
func (s *fileStore) everySoftware(a softwareAsk) []softwareLine {
	var out []softwareLine
	files, _ := os.ReadDir(filepath.Join(s.dir, "devices"))
	for _, f := range files {
		var d Device
		b, err := os.ReadFile(filepath.Join(s.dir, "devices", f.Name()))
		if err != nil || json.Unmarshal(b, &d) != nil || d.Revoked {
			continue
		}
		for _, p := range distinctSoftware(s.software(d.ID)) {
			if a.Kind != "" && p.Kind != a.Kind || a.Query != "" && !strings.Contains(strings.ToLower(p.Name), a.Query) {
				continue
			}
			out = append(out, softwareLine{d.Name, d.ID, p.Kind, p.Name, p.Version})
		}
	}
	sort.Slice(out, func(x, y int) bool { return softwareCursor(out[x]) < softwareCursor(out[y]) })
	return out
}

// everyPending is what patchesOf makes of every device the files hold,
// which is how the database's count is made afresh too.
func (s *fileStore) everyPending() *patchSet {
	var devices []Device
	files, _ := os.ReadDir(filepath.Join(s.dir, "devices"))
	for _, f := range files {
		var d Device
		b, err := os.ReadFile(filepath.Join(s.dir, "devices", f.Name()))
		if err != nil || json.Unmarshal(b, &d) != nil {
			continue
		}
		devices = append(devices, d)
	}
	sort.Slice(devices, func(x, y int) bool { return devices[x].ID < devices[y].ID })
	return patchesOf(devices)
}

func (s *fileStore) pendingOf(id string) ([]model.Update, map[string]time.Time, error) {
	var d Device
	b, err := os.ReadFile(filepath.Join(s.dir, "devices", id+".json"))
	if err != nil || json.Unmarshal(b, &d) != nil || d.Report == nil {
		return nil, map[string]time.Time{}, nil
	}
	seen := map[string]time.Time{}
	for k, at := range d.Seen {
		seen[k] = at
	}
	return d.Report.Updates, seen, nil
}

func (s *fileStore) pendingOfMany(ids []string) (map[string][]model.Update, map[string]map[string]time.Time, error) {
	lists, seen := map[string][]model.Update{}, map[string]map[string]time.Time{}
	for _, id := range ids {
		if updates, at, _ := s.pendingOf(id); len(updates) > 0 {
			lists[id], seen[id] = updates, at
		}
	}
	return lists, seen, nil
}

// chosenCount has no database to ask: it says so, and the portal counts
// from the lists, which is what this store's answer would have to be.
func (s *fileStore) vulnCounts() (vulnTotals, error) { return vulnTotals{}, errNotInSQL }

// The vulnerabilities are worked out from the devices' files, as the
// updates that are pending are.
// everyDevice is the devices as their files hold them, by ID.
func (s *fileStore) everyDevice() []Device {
	var devices []Device
	files, _ := os.ReadDir(filepath.Join(s.dir, "devices"))
	for _, f := range files {
		var d Device
		b, err := os.ReadFile(filepath.Join(s.dir, "devices", f.Name()))
		if err != nil || json.Unmarshal(b, &d) != nil {
			continue
		}
		devices = append(devices, d)
	}
	sort.Slice(devices, func(x, y int) bool { return devices[x].ID < devices[y].ID })
	return devices
}

func (s *fileStore) everyVuln() []vuln {
	rows, _ := vulnsOf(s.everyDevice())
	return rows
}

func (s *fileStore) vulnLines() ([]vulnLine, error) { return linesOf(s.everyVuln()), nil }

func (s *fileStore) vulnFixes(ids []string, device string) (map[string][]vulnFix, error) {
	return fixesOf(s.everyVuln(), ids, device), nil
}

func (s *fileStore) softwareBehind(names []softwareName) (map[string]*softwareBehind, error) {
	var devices []Device
	files, _ := os.ReadDir(filepath.Join(s.dir, "devices"))
	for _, f := range files {
		var d Device
		if b, err := os.ReadFile(filepath.Join(s.dir, "devices", f.Name())); err == nil && json.Unmarshal(b, &d) == nil {
			devices = append(devices, d)
		}
	}
	all, out := behindOf(devices), map[string]*softwareBehind{}
	for _, n := range names {
		if b := all[softwareKey(n.Kind, n.Name)]; b != nil {
			sortItems(b.Items)
			out[softwareKey(n.Kind, n.Name)] = b
		}
	}
	return out, nil
}

func (s *fileStore) softwareOn(kind, name string) ([]string, error) {
	var out []string
	files, _ := os.ReadDir(filepath.Join(s.dir, "devices"))
	for _, f := range files {
		var d Device
		b, err := os.ReadFile(filepath.Join(s.dir, "devices", f.Name()))
		if err != nil || json.Unmarshal(b, &d) != nil || d.Revoked {
			continue
		}
		for _, pkg := range s.software(d.ID) {
			if pkg.Kind == kind && pkg.Name == name {
				out = append(out, d.ID)
				break
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

func (s *fileStore) vulnsOn(id string) (map[string]bool, string, error) {
	on, name := map[string]bool{}, ""
	for _, v := range s.everyVuln() {
		for _, d := range v.Devices {
			if d.ID == id {
				on[v.ID], name = true, d.Name
			}
		}
	}
	return on, name, nil
}

func (s *fileStore) vulnWaiting(ids []string, most int) (map[string][]patchOn, error) {
	out := map[string][]patchOn{}
	for _, v := range s.everyVuln() {
		if !model.Has(ids, v.ID) {
			continue
		}
		var on []patchOn
		for _, d := range v.Devices {
			on = append(on, patchOn{d.ID, d.Name})
		}
		sort.Slice(on, func(a, b int) bool { return on[a].ID < on[b].ID })
		if most > 0 && len(on) > most {
			on = on[:most]
		}
		out[v.ID] = on
	}
	return out, nil
}

func (s *fileStore) chosenCount(model.Selection, int, time.Time, []string) (int, int, error) {
	return 0, 0, errNotInSQL
}

// fixTable has no rows of fixes: a test that wants some says which.
func (s *fileStore) fixTable(care []careFor, known []string, since, now time.Time) ([]fixCell, error) {
	return s.fixes, nil
}

// gapLines and gapDevices have no database to ask either.
func (s *fileStore) gapLines([]cover, time.Time) (*gapSet, error) { return nil, errNotInSQL }
func (s *fileStore) gapDevices([]cover, time.Time, gapKey) ([]string, error) {
	return nil, errNotInSQL
}

func (s *fileStore) looseFiles() (map[string][]model.Package, error) {
	out := map[string][]model.Package{}
	files, _ := os.ReadDir(filepath.Join(s.dir, "devices"))
	for _, f := range files {
		var d Device
		b, err := os.ReadFile(filepath.Join(s.dir, "devices", f.Name()))
		if err != nil || json.Unmarshal(b, &d) != nil || d.Revoked {
			continue
		}
		for _, p := range distinctSoftware(s.software(d.ID)) {
			if p.Kind == updates.KindFile || p.NoSource {
				out[d.ID] = append(out[d.ID], model.Package{Kind: p.Kind, Name: p.Name})
			}
		}
	}
	return out, nil
}

// The numbers of each day are kept in memory, as this store keeps what
// reports made.
func (s *fileStore) noteNumbers(op numberOp) error {
	if s.days == nil {
		s.days = map[dayNumber]int64{}
	}
	if op.How == numberStand {
		for _, r := range op.Rows {
			for key := range s.days {
				if key.Day == r.Day && key.Scope != "" {
					delete(s.days, key)
				}
			}
		}
	}
	for _, r := range op.Rows {
		key := dayNumber{Day: r.Day, Scope: r.Scope, Name: r.Name}
		switch op.How {
		case numberAdd:
			s.days[key] += r.Value
		case numberMax:
			if have, ok := s.days[key]; !ok || r.Value > have {
				s.days[key] = r.Value
			}
		default:
			s.days[key] = r.Value
		}
	}
	return nil
}

func (s *fileStore) numbers(from, to string, tags bool) ([]dayNumber, error) {
	var out []dayNumber
	for key, v := range s.days {
		if key.Day >= from && key.Day <= to && (tags || key.Scope == "") {
			key.Value = v
			out = append(out, key)
		}
	}
	sort.Slice(out, func(a, b int) bool {
		x, y := out[a], out[b]
		if x.Day != y.Day {
			return x.Day < y.Day
		}
		if x.Scope != y.Scope {
			return x.Scope < y.Scope
		}
		return x.Name < y.Name
	})
	return out, nil
}

func (s *fileStore) pendingLines() ([]pendingLine, error) {
	var out []pendingLine
	for _, l := range s.everyPending().Lines {
		out = append(out, pendingLine{pendingKey{l.Provider, l.Name, l.Target}, l.Current, l.Security, l.Fixes, l.Rated, l.Recorded, l.Needed})
	}
	return out, nil
}

func (s *fileStore) pendingWaiting(keys []pendingKey, most int) (map[pendingKey][]patchOn, error) {
	set, out := s.everyPending(), map[pendingKey][]patchOn{}
	for _, l := range set.Lines {
		for _, k := range keys {
			if k == (pendingKey{l.Provider, l.Name, l.Target}) {
				on := set.on[l]
				if most > 0 && len(on) > most {
					on = on[:most]
				}
				out[k] = on
			}
		}
	}
	return out, nil
}

func (s *fileStore) softwareHaving(kind, pattern string, limit int) ([]softwareLine, bool, error) {
	var out []softwareLine
	for _, l := range s.everySoftware(softwareAsk{Kind: kind}) {
		if support.Match(pattern, l.Name, true) {
			out = append(out, l)
		}
	}
	if len(out) > limit {
		return out[:limit], true, nil
	}
	return out, false, nil
}

func (s *fileStore) softwareNames(a softwareAsk) (softwareFound, error) {
	out := softwareFound{Kinds: map[string]int{}}
	for _, l := range s.everySoftware(softwareAsk{}) {
		out.Kinds[l.Kind]++
		out.Total++
	}
	at := map[string]int{}
	for _, l := range s.everySoftware(a) {
		key := l.Kind + "\x00" + l.Name
		i, ok := at[key]
		if !ok {
			i = len(out.Rows)
			at[key] = i
			out.Rows = append(out.Rows, softwareRow{Kind: l.Kind, Name: l.Name})
		}
		row := &out.Rows[i]
		row.On++
		if !model.Has(row.Versions, l.Version) {
			row.Versions = append(row.Versions, l.Version)
		}
	}
	for i := range out.Rows {
		sort.Strings(out.Rows[i].Versions)
		if n := len(out.Rows[i].Versions); n > softwareVersionsShown {
			out.Rows[i].Versions, out.Rows[i].VersionsMore = out.Rows[i].Versions[:softwareVersionsShown], n-softwareVersionsShown
		}
	}
	sort.SliceStable(out.Rows, func(x, y int) bool {
		if a, b := strings.ToLower(out.Rows[x].Name), strings.ToLower(out.Rows[y].Name); a != b {
			return a < b
		}
		return out.Rows[x].Kind < out.Rows[y].Kind
	})
	out.Found = len(out.Rows)
	out.Rows = out.Rows[min(max(a.From, 0), len(out.Rows)):]
	if a.Limit > 0 && len(out.Rows) > a.Limit {
		out.Rows = out.Rows[:a.Limit]
	}
	return out, nil
}

func (s *fileStore) softwareLines(a softwareAsk, after string) ([]softwareLine, error) {
	var out []softwareLine
	for _, l := range s.everySoftware(a) {
		if after != "" && softwareCursor(l) <= after {
			continue
		}
		if a.Limit > 0 && len(out) == a.Limit {
			break
		}
		out = append(out, l)
	}
	return out, nil
}

func (s *fileStore) softwareMatches(a softwareAsk) (int, error) {
	return len(s.everySoftware(a)), nil
}

// fileOf is the file something of that name is kept in. The names of tag
// groups hold a colon, which Windows takes in no file name.
func fileOf(id string) string { return strings.ReplaceAll(id, ":", "%3A") + ".json" }

func (s *fileStore) put(kind, id string, v any) error {
	return hostos.WriteJSON(filepath.Join(s.dir, kind, fileOf(id)), v)
}

func (s *fileStore) drop(kind, id string) error {
	if err := os.Remove(filepath.Join(s.dir, kind, fileOf(id))); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (s *fileStore) saveAccounts(all map[string]*Account) error {
	return hostos.WriteJSON(filepath.Join(s.dir, "accounts.json"), all)
}

func (s *fileStore) saveSessions(all map[string]*session) error {
	return hostos.WriteJSON(filepath.Join(s.dir, "sessions.json"), all)
}

// What reports made is kept in memory: the files a portal once kept
// never held any.
func (s *fileStore) saveReportResult(r reportResult, keep int) error {
	s.results = append(s.results, r)
	// Newest first, by when each was made.
	sort.SliceStable(s.results, func(a, b int) bool { return s.results[a].Made.After(s.results[b].Made) })
	if keep > 0 {
		kept, of := s.results[:0:0], 0
		for _, have := range s.results {
			if have.Report == r.Report {
				if of++; of > keep {
					continue
				}
			}
			kept = append(kept, have)
		}
		s.results = kept
	}
	return nil
}

func (s *fileStore) dropReportResults(report string) error {
	kept := s.results[:0:0]
	for _, r := range s.results {
		if r.Report != report {
			kept = append(kept, r)
		}
	}
	s.results = kept
	return nil
}

func (s *fileStore) reportResults(reports []string) (map[string][]reportResult, error) {
	out := map[string][]reportResult{}
	for _, r := range s.results {
		if model.Has(reports, r.Report) {
			r.Gz = nil
			out[r.Report] = append(out[r.Report], r)
		}
	}
	return out, nil
}

func (s *fileStore) reportResult(report string, made time.Time) ([]byte, error) {
	for _, r := range s.results {
		if r.Report == report && r.Made.Equal(made) {
			return r.Gz, nil
		}
	}
	return nil, errors.New("there is no such result")
}

func (s *fileStore) avatarPath(name string) string {
	return filepath.Join(s.dir, "avatars", name+".png")
}

func (s *fileStore) saveAvatar(name string, png []byte) error {
	if png == nil {
		os.Remove(s.avatarPath(name))
		return nil
	}
	if err := os.MkdirAll(filepath.Join(s.dir, "avatars"), 0o700); err != nil {
		return err
	}
	tmp := s.avatarPath(name) + ".tmp"
	if err := os.WriteFile(tmp, png, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.avatarPath(name))
}

func (s *fileStore) avatar(name string) ([]byte, error) { return os.ReadFile(s.avatarPath(name)) }

func (s *fileStore) note(e Event) error {
	f, err := os.OpenFile(filepath.Join(s.dir, "activity.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	b, _ := json.Marshal(e)
	_, err = f.Write(append(b, '\n'))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// activity reads the record as the database store does: a line's number
// is its place in the file.
func (s *fileStore) activity(a activityAsk) ([]activityLine, int, error) {
	f, err := os.Open(filepath.Join(s.dir, "activity.jsonl"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	var kept []activityLine
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for id := int64(1); sc.Scan(); id++ {
		var e Event
		if json.Unmarshal(sc.Bytes(), &e) == nil && a.keeps(e) {
			kept = append(kept, activityLine{id, e})
		}
	}
	total := len(kept)
	limit := a.Limit
	if limit < 1 {
		limit = activityPage
	}
	var out []activityLine
	for i := len(kept) - 1; i >= 0 && len(out) < limit; i-- {
		if a.Before == 0 || kept[i].ID < a.Before {
			out = append(out, kept[i])
		}
	}
	return out, total, sc.Err()
}

func (s *fileStore) prune(before time.Time) error {
	path := filepath.Join(s.dir, "activity.jsonl")
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var kept []string
	dropped := 0
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var e Event
		if json.Unmarshal(sc.Bytes(), &e) == nil && e.At.Before(before) {
			dropped++
			continue
		}
		kept = append(kept, sc.Text())
	}
	f.Close()
	if dropped == 0 {
		return nil
	}
	tmp := path + ".tmp"
	body := strings.Join(kept, "\n")
	if body != "" {
		body += "\n"
	}
	if err := os.WriteFile(tmp, []byte(body), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
