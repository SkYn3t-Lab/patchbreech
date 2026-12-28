// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// What nothing here installs.
//
// The Patches page says what is pending. It does not say which of it will
// stay pending: an update on a device that no policy covers, one that no
// policy on its device takes, and one that cannot be installed without a
// person. Each of those waits for somebody to notice, and nothing on any
// other page says that it does. The Not covered page lists them, each with
// why, and a count on the Dashboard page leads there.
//
// The page lists one more thing, which is no pending update and so is on
// no other page at all: what stands where programs are put by hand and
// belongs to no package (updates.KindFile), and on Windows a program that winget
// matched to none of its sources (Package.NoSource). No package manager
// knows of either, so nothing can say whether a newer one exists.
//
// A pending update is covered when a policy that is switched on covers its
// device and would choose it, by Selection.pick. How long a policy waits
// before it installs an update is left out of this: an update a policy
// will take in three days is covered today. So is an update a policy would
// install if somebody approved its run; a run nobody approves is the
// policy's own trouble, and the Policies page says so.

// The reasons an update is not covered, as the page's addresses name them.
const (
	gapNoPolicy = "no-policy" // on a device no policy covers
	gapPassed   = "passed"    // no policy on its device takes it
	gapCannot   = "blocked"   // cannot be installed automatically
	gapUnknown  = "unknown"   // no package manager knows of it
)

// gapReasons is the reasons in the order the page offers them.
var gapReasons = []string{gapNoPolicy, gapPassed, gapCannot, gapUnknown}

// gapWords is a reason in the words of a filter on the page.
func gapWords(reason string) string {
	switch reason {
	case gapNoPolicy:
		return "on a device no policy covers"
	case gapPassed:
		return "taken by no policy on its device"
	case gapCannot:
		return "cannot be installed automatically"
	case gapUnknown:
		return "known to no package manager"
	}
	return ""
}

// cover is a policy as the gaps need it: the devices it covers and what it
// chooses on them.
type cover struct {
	Title  string          `json:"title"`
	IDs    []string        `json:"ids"`
	Select model.Selection `json:"select"`
}

// coversOf is the policies that are switched on, each with the devices it
// covers. The devices come with their tags.
func coversOf(jobs []Job, devices []Device) []cover {
	var out []cover
	for i := range jobs {
		j := &jobs[i]
		if !j.Policy || !j.Enabled {
			continue
		}
		c := cover{Title: j.Title, Select: j.Select}
		// What is filled in for one device when a policy is launched is no
		// part of what the policy chooses.
		c.Select.Young = nil
		for _, d := range j.targets(devices) {
			c.IDs = append(c.IDs, d.ID)
		}
		sort.Strings(c.IDs)
		out = append(out, c)
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Title < out[b].Title })
	return out
}

// coversBy is the covers of each device, by its ID.
func coversBy(covers []cover) map[string][]*cover {
	by := map[string][]*cover{}
	for i := range covers {
		for _, id := range covers[i].IDs {
			by[id] = append(by[id], &covers[i])
		}
	}
	return by
}

// gapOf is why nothing installs a pending update on a device with these
// policies, or nothing when one of them takes it. A package whose
// installation did not finish is no update, and has no reason here.
func gapOf(u model.Update, on []*cover) string {
	switch {
	case u.Unfinished:
		return ""
	case u.Blocked != "" || u.Target == "":
		return gapCannot
	case len(on) == 0:
		return gapNoPolicy
	}
	for _, c := range on {
		if chosen, _, _ := c.Select.Pick([]model.Update{u}); len(chosen) > 0 {
			return ""
		}
	}
	return gapPassed
}

// gapWhy says, of an update no policy on its device takes, why each of
// them leaves it: one sentence a policy.
func gapWhy(u model.Update, on []*cover) []string {
	var out []string
	for _, c := range on {
		sel := c.Select
		mode, _, _ := strings.Cut(sel.Mode, "+")
		why := ""
		switch {
		case len(sel.Providers) > 0 && !slices.Contains(sel.Providers, u.Provider):
			why = "it installs " + strings.Join(sel.Providers, ", ") + " updates only."
		case mode == "security" && !u.Security:
			why = "it installs security fixes only, and this is not marked as one."
		case mode == "match":
			if ok, _ := path.Match(sel.Match, u.Name); !ok {
				why = "it installs only updates whose name matches " + sel.Match + "."
			}
		case mode == "manual":
			if !slices.Contains(sel.Items, model.Item{Provider: u.Provider, Name: u.Name}) {
				why = "it installs only the updates listed in it."
			}
		case mode == "none":
			why = "it installs no updates."
		}
		if why == "" {
			why = sel.Leaves(u)
		}
		if why == "" {
			continue
		}
		// leaves speaks as the policy's own page does; here the policy is named.
		why = strings.TrimPrefix(why, "Never installed by this policy: ")
		out = append(out, c.Title+": "+strings.ToLower(why[:1])+why[1:])
	}
	return out
}

// gapKey is one line of the page: an update of one version, and why
// nothing installs it.
type gapKey struct {
	Reason, Provider, Name, Target string
}

// gapLine is a line with what is counted of it.
type gapLine struct {
	gapKey
	// Blocked is what a device says keeps it from being installed, for a
	// line of that reason: of the devices' words, the first in order.
	Blocked string
	// Security is so when a device reports it as a security fix.
	Security bool
	// Devices is on how many devices it waits for that reason.
	Devices int
	// Since is when the first of them first reported it; unknown is zero.
	Since time.Time
}

// gapSet is everything that is pending and that nothing installs.
type gapSet struct {
	// Lines are those on the most devices first, then by name.
	Lines []gapLine
	// Reasons counts the lines by reason, and Devices the devices with at
	// least one line that is a pending update.
	Reasons map[string]int
	Devices int
	// on is the devices of each line, for a set made from lists in memory.
	on map[gapKey][]string
}

// sortGaps puts security fixes first, then the lines on the most devices,
// and after every pending update what no package manager knows of.
func sortGaps(lines []gapLine) {
	sort.SliceStable(lines, func(a, b int) bool {
		x, y := &lines[a], &lines[b]
		switch {
		case (x.Reason == gapUnknown) != (y.Reason == gapUnknown):
			return y.Reason == gapUnknown
		case x.Security != y.Security:
			return x.Security
		case x.Devices != y.Devices:
			return x.Devices > y.Devices
		case x.Name != y.Name:
			return x.Name < y.Name
		case x.Target != y.Target:
			return x.Target < y.Target
		case x.Provider != y.Provider:
			return x.Provider < y.Provider
		}
		return x.Reason < y.Reason
	})
}

// gapsIn works the set out from the devices' own lists. files is what
// each device has that no package manager knows of, by the device's ID:
// of each its kind and its name.
func gapsIn(devices []Device, each eachDevice, covers []cover, files map[string][]model.Package) *gapSet {
	set := &gapSet{Reasons: map[string]int{}, on: map[gapKey][]string{}}
	by := coversBy(covers)
	at := map[gapKey]int{}
	each(devices, func(d *Device) {
		if d.Revoked {
			return
		}
		named := map[gapKey]bool{}
		for _, f := range files[d.ID] {
			k := gapKey{gapUnknown, f.Kind, f.Name, ""}
			if named[k] {
				continue
			}
			named[k] = true
			i, known := at[k]
			if !known {
				i = len(set.Lines)
				at[k] = i
				set.Lines = append(set.Lines, gapLine{gapKey: k})
				set.Reasons[gapUnknown]++
			}
			set.Lines[i].Devices++
			set.on[k] = append(set.on[k], d.ID)
		}
		if d.Report == nil {
			return
		}
		any := false
		counted := map[gapKey]bool{}
		for _, u := range d.Report.Updates {
			reason := gapOf(u, by[d.ID])
			if reason == "" {
				continue
			}
			any = true
			k := gapKey{reason, u.Provider, u.Name, u.Target}
			i, known := at[k]
			if !known {
				i = len(set.Lines)
				at[k] = i
				set.Lines = append(set.Lines, gapLine{gapKey: k, Blocked: u.Blocked})
				set.Reasons[reason]++
			}
			line := &set.Lines[i]
			if u.Blocked < line.Blocked {
				line.Blocked = u.Blocked
			}
			line.Security = line.Security || u.Security
			// When an update was first seen is kept for one that names a version.
			if first, ok := d.Seen[seenKey(u)]; ok && u.Target != "" && (line.Since.IsZero() || first.Before(line.Since)) {
				line.Since = first
			}
			// A device that names an update twice is one device.
			if !counted[k] {
				counted[k] = true
				line.Devices++
				set.on[k] = append(set.on[k], d.ID)
			}
		}
		if any {
			set.Devices++
		}
	})
	sortGaps(set.Lines)
	return set
}

// gapQuery is the query of every pending update that nothing installs, as
// g(device_id, provider, name, available, blocked, security_fix,
// first_seen, reason), with the values it takes. It says in SQL what gapOf
// says, and a test on a real server holds the two to each other.
// errNotInSQL when a policy chooses in a way a query cannot be sure to
// repeat.
func gapQuery(covers []cover, now time.Time) (string, []any, error) {
	var all []string
	for _, c := range covers {
		all = append(all, c.IDs...)
	}
	args := []any{pgTextArray(all)}
	taken := []string{"false"}
	for _, c := range covers {
		if len(c.IDs) == 0 {
			continue
		}
		args = append(args, pgTextArray(c.IDs))
		where, more, err := chosenQuery(c.Select, 0, now, len(args)+1)
		if err != nil {
			return "", nil, err
		}
		taken = append(taken, fmt.Sprintf("(u.device_id = ANY($%d::text[]) AND %s)", len(args), where))
		args = append(args, more...)
	}
	return `SELECT u.device_id, u.provider, u.name, u.available, u.blocked, u.security_fix, u.first_seen,
	CASE WHEN u.blocked <> '' OR u.available = '' THEN '` + gapCannot + `'
		WHEN NOT (u.device_id = ANY($1::text[])) THEN '` + gapNoPolicy + `'
		ELSE '` + gapPassed + `' END AS reason
FROM device_updates u JOIN devices d ON d.id = u.device_id AND NOT d.revoked
WHERE NOT u.unfinished AND NOT (` + strings.Join(taken, " OR ") + `)
UNION ALL
SELECT s.device_id, s.kind, s.name, '', '', false, NULL, '` + gapUnknown + `'
FROM device_software s JOIN devices d ON d.id = s.device_id AND NOT d.revoked
WHERE s.kind = '` + updates.KindFile + `' OR s.no_source`, args, nil
}

// looseFiles is what every device has that no package manager knows of:
// its software of the kind file and its programs that no source knows, of
// each the kind and the name, by the device's ID.
func (s *pgStore) looseFiles() (map[string][]model.Package, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	rows, err := s.pool.Query(ctx, "SELECT device_id, kind, name FROM device_software WHERE kind = $1 OR no_source ORDER BY device_id, seq", pgText(updates.KindFile))
	if err != nil {
		return nil, err
	}
	out := map[string][]model.Package{}
	for rows.Next() {
		var id, kind, name string
		if err := rows.Scan(&id, &kind, &name); err != nil {
			return nil, err
		}
		out[id] = append(out[id], model.Package{Kind: kind, Name: name})
	}
	return out, nil
}

// gapLines reads the set from the lists the database keeps.
func (s *pgStore) gapLines(covers []cover, now time.Time) (*gapSet, error) {
	inner, args, err := gapQuery(covers, now)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	set := &gapSet{Reasons: map[string]int{}}
	if err := s.pool.QueryRow(ctx, "SELECT count(DISTINCT g.device_id) FROM ("+inner+") g WHERE g.reason <> '"+gapUnknown+"'", args...).Scan(&set.Devices); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT g.reason, g.provider, g.name, g.available, min(g.blocked COLLATE "C"), bool_or(g.security_fix), count(DISTINCT g.device_id), min(g.first_seen)
FROM (`+inner+`) g GROUP BY g.reason, g.provider, g.name, g.available`, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var l gapLine
		var since *time.Time
		if err := rows.Scan(&l.Reason, &l.Provider, &l.Name, &l.Target, &l.Blocked, &l.Security, &l.Devices, &since); err != nil {
			return nil, err
		}
		if since != nil {
			l.Since = *since
		}
		set.Lines = append(set.Lines, l)
		set.Reasons[l.Reason]++
	}
	sortGaps(set.Lines)
	return set, nil
}

// gapDevices is the devices one line of the set stands for, by ID.
func (s *pgStore) gapDevices(covers []cover, now time.Time, k gapKey) ([]string, error) {
	inner, args, err := gapQuery(covers, now)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	n := len(args)
	args = append(args, k.Reason, pgText(k.Provider), pgText(k.Name), pgText(k.Target))
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`SELECT DISTINCT g.device_id FROM (`+inner+`) g
WHERE g.reason = $%d AND g.provider = $%d AND g.name = $%d AND g.available = $%d ORDER BY g.device_id`, n+1, n+2, n+3, n+4), args...)
	if err != nil {
		return nil, err
	}
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, nil
}

// gapsKept is the set as it was last worked out, and what it was worked
// out from: the count of changes to devices and the policies as they were.
type gapsKept struct {
	mu   sync.Mutex
	has  bool
	at   uint64
	from [sha256.Size]byte
	set  *gapSet
	// covers are the policies the set was made with.
	covers []cover
}

// gaps is everything pending that nothing installs, and the policies it
// was measured against. It is worked out again when a device or a policy
// has changed, and by the database where the database can: a policy that
// chooses by a pattern a query cannot repeat sends it to the lists.
// Callers must not hold the lock.
func (p *Portal) gaps(now time.Time) (*gapSet, []cover) {
	k := &p.keptGaps
	k.mu.Lock()
	defer k.mu.Unlock()
	p.mu.Lock()
	var jobs []Job
	for _, j := range p.jobs {
		if j.Policy && j.Enabled {
			jobs = append(jobs, *j)
		}
	}
	programs := slices.Clone(p.Programs)
	p.done()
	devices, at := p.devicesAt()
	covers := coversOf(jobs, devices)
	b, _ := json.Marshal([]any{covers, programs})
	from := sha256.Sum256(b)
	if k.has && k.at == at && k.from == from {
		return k.set, k.covers
	}
	set, err := p.store.gapLines(covers, now)
	if err != nil {
		if !errors.Is(err, errNotInSQL) {
			logs.Logf("error", "What nothing installs could not be counted by the database; it is counted from the devices' lists", "why", err.Error())
		}
		set = gapsIn(devices, p.each, covers, p.looseFiles())
	} else if defined := p.defined(); len(defined) > 0 {
		set.without(defined)
	}
	k.set, k.covers, k.at, k.from, k.has = set, covers, at, from, true
	return set, covers
}

// looseFiles is what each device has that no package manager knows of,
// and nothing where it cannot be read, which the log then says.
func (p *Portal) looseFiles() map[string][]model.Package {
	files, err := p.store.looseFiles()
	if err != nil {
		logs.Logf("error", "What no package manager knows of could not be read", "why", err.Error())
	}
	for name, on := range p.definedAmong(files) {
		for id := range on {
			files[id] = slices.DeleteFunc(slices.Clone(files[id]), func(f model.Package) bool { return f.Name == name })
		}
	}
	return files
}

// definedAmong is which of these have a definition of where they come from,
// by name, with the devices that are given it: a program whose maker's
// release page is known is updated from there.
func (p *Portal) definedAmong(files map[string][]model.Package) map[string]map[string]bool {
	p.mu.Lock()
	defer p.done()
	found := map[string]map[string]bool{}
	if len(p.Programs) == 0 {
		return found
	}
	for id, list := range files {
		known := p.programsFor(id)
		for _, f := range list {
			if !slices.ContainsFunc(known, func(v updates.VendorProgram) bool { return f.Name == v.Path || strings.EqualFold(f.Name, v.Name) }) {
				continue
			}
			if found[f.Name] == nil {
				found[f.Name] = map[string]bool{}
			}
			found[f.Name][id] = true
		}
	}
	return found
}

// defined is definedAmong everything no package manager knows of, and
// reads that only when there are definitions.
func (p *Portal) defined() map[string]map[string]bool {
	p.mu.Lock()
	none := len(p.Programs) == 0
	p.done()
	if none {
		return nil
	}
	files, err := p.store.looseFiles()
	if err != nil {
		logs.Logf("error", "What no package manager knows of could not be read", "why", err.Error())
	}
	return p.definedAmong(files)
}

// without takes the devices a program is defined for off its line, and the
// line off the set when none is left.
func (s *gapSet) without(defined map[string]map[string]bool) {
	s.Lines = slices.DeleteFunc(s.Lines, func(l gapLine) bool {
		if l.Reason != gapUnknown || len(defined[l.Name]) < l.Devices {
			return false
		}
		s.Reasons[gapUnknown]--
		return true
	})
	for i := range s.Lines {
		if l := &s.Lines[i]; l.Reason == gapUnknown {
			l.Devices -= len(defined[l.Name])
		}
	}
	if s.Reasons[gapUnknown] == 0 {
		delete(s.Reasons, gapUnknown)
	}
}

// gapOn is the devices one line stands for, by ID.
func (p *Portal) gapOn(now time.Time, key gapKey) map[string]bool {
	set, covers := p.gaps(now)
	ids := map[string]bool{}
	if set.on != nil {
		for _, id := range set.on[key] {
			ids[id] = true
		}
		return ids
	}
	on, err := p.store.gapDevices(covers, now, key)
	if err != nil {
		logs.Logf("error", "The devices an update waits on, uninstalled, could not be read", "why", err.Error())
	}
	for _, id := range on {
		ids[id] = true
	}
	if key.Reason == gapUnknown {
		for id := range p.defined()[key.Name] {
			delete(ids, id)
		}
	}
	return ids
}

// gapOnDevice is one thing nothing installs on a device, with why: of an
// update no policy there takes, one sentence for each policy.
type gapOnDevice struct {
	Update model.Update
	Reason string
	Why    []string
}

// gapsOfDevice works that out from the device's own list.
func gapsOfDevice(d *Device, covers []cover) []gapOnDevice {
	if d.Report == nil {
		return nil
	}
	on := coversBy(covers)[d.ID]
	var out []gapOnDevice
	for _, u := range d.Report.Updates {
		g := gapOnDevice{Update: u, Reason: gapOf(u, on)}
		switch g.Reason {
		case "":
			continue
		case gapCannot:
			g.Why = []string{u.Blocked}
			if u.Blocked == "" {
				g.Why = []string{"it names no version to move to"}
			}
		case gapNoPolicy:
			g.Why = []string{"no policy covers this device"}
		case gapPassed:
			g.Why = gapWhy(u, on)
		}
		out = append(out, g)
	}
	return out
}
