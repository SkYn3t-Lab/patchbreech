// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/postgres"
)

// The numbers of each day, which the Dashboard page is drawn from.
//
// A number is kept for a day under a name, for the whole fleet or for a
// tag. How things stood (devices, how many are current, vulnerabilities
// open) is written over through the day, so that what a past day holds is
// how it ended. How much happened (runs finished, updates installed,
// updates that left a device's list and how long they had waited) is
// added to as it happens, in the same change that records the thing
// itself, so the two cannot disagree. The longest wait of a day is kept
// as the greatest seen.

// dayNumber is one number of one day.
type dayNumber struct {
	Day   string `json:"day"` // 2026-10-08
	Scope string `json:"scope"`
	Name  string `json:"name"`
	Value int64  `json:"value"`
}

// How a number is written: over what is there, added to it, or kept as
// the greater of the two. How things stand is written over what is there
// and in place of every number of a tag the day had, so that a tag which
// has lost its last device is not left standing as it was.
const (
	numberSet   = "set"
	numberAdd   = "add"
	numberMax   = "max"
	numberStand = "stand"
)

// numberOp is some numbers of one day written one way.
type numberOp struct {
	How  string
	Rows []dayNumber
}

// numberDay is the day a moment falls on, where the portal runs.
func numberDay(t time.Time) string { return t.Format("2006-01-02") }

// waitBuckets are the lengths of wait, in days, that updates which left a
// device's list are counted by: within a day, three, a week, two weeks, a
// month, three months, and longer.
var waitBuckets = []int{1, 3, 7, 14, 30, 90}

// waitBucket is the count a wait of that many days falls in: the first
// bucket it is within, or 0 for longer than any.
func waitBucket(days int) int {
	for _, b := range waitBuckets {
		if days <= b {
			return b
		}
	}
	return 0
}

// ratings are the classes an update that left a list is counted under: a
// security fix by how its publisher rated it, "unrated" when it gave no
// rating, and "other" for an update that is no security fix.
var ratings = []string{"critical", "important", "moderate", "low", "unrated", "other"}

// ratingOf is that class for an update.
func ratingOf(u model.Update) string {
	switch {
	case !u.Security:
		return "other"
	case model.Has(ratings[:4], u.Severity):
		return u.Severity
	}
	return "unrated"
}

// count adds to one of today's numbers for the fleet. Callers hold the
// lock: it is part of the change they are making.
func (p *Portal) count(now time.Time, name string, n int) {
	if n != 0 {
		p.store.noteNumbers(numberOp{numberAdd, []dayNumber{{numberDay(now), "", name, int64(n)}}})
	}
}

// left records the updates that were pending on a device and are in its
// new list under no version: how many, by class and by how long they had
// waited, and the longest wait of each class. An update whose version
// moved on is still pending and is not one of them. Callers hold the lock.
func (p *Portal) left(now time.Time, was []model.Update, seen map[string]time.Time, is []model.Update) {
	still := map[string]bool{}
	for _, u := range is {
		still[u.Provider+"|"+u.Name] = true
	}
	// The earliest any version of an update was seen, and the update as
	// it last stood, for each that is gone.
	type gone struct {
		u     model.Update
		first time.Time
	}
	found := map[string]*gone{}
	for _, u := range was {
		key := u.Provider + "|" + u.Name
		if u.Target == "" || u.Blocked != "" || still[key] {
			continue
		}
		at, ok := seen[seenKey(u)]
		if !ok {
			continue
		}
		g := found[key]
		if g == nil {
			g = &gone{u: u, first: at}
			found[key] = g
		}
		if at.Before(g.first) {
			g.first = at
		}
	}
	if len(found) == 0 {
		return
	}
	day := numberDay(now)
	adds, most := map[string]int64{}, map[string]int64{}
	for _, g := range found {
		days := int(now.Sub(g.first) / (24 * time.Hour))
		rating := ratingOf(g.u)
		adds["left:"+rating+":"+strconv.Itoa(waitBucket(days))]++
		adds["left_days:"+rating] += int64(days)
		if int64(days) > most["left_longest:"+rating] {
			most["left_longest:"+rating] = int64(days)
		}
	}
	rows := func(m map[string]int64) []dayNumber {
		out := make([]dayNumber, 0, len(m))
		for name, v := range m {
			out = append(out, dayNumber{day, "", name, v})
		}
		sort.Slice(out, func(a, b int) bool { return out[a].Name < out[b].Name })
		return out
	}
	p.store.noteNumbers(numberOp{numberAdd, rows(adds)})
	p.store.noteNumbers(numberOp{numberMax, rows(most)})
}

// gaugeTags is how many tags at most are counted by day: the ones with
// the most devices.
const gaugeTags = 200

// gauges is how things stand now, as the numbers a day keeps: for the
// fleet, and for each tag of a group the three that are asked by tag.
func gauges(devices []Device, totals vulnTotals, now time.Time) []dayNumber {
	day := numberDay(now)
	rows, _ := deviceRows(devices, now)
	// Every number of the fleet is written, nought too: one left out
	// would stand as it was written earlier in the day.
	fleet := map[string]int64{}
	for _, name := range gaugeNames {
		fleet[name] = 0
	}
	type tagged struct{ devices, current, secure int64 }
	tags := map[string]*tagged{}
	for i := range devices {
		d, row := &devices[i], rows[i]
		if d.Revoked {
			continue
		}
		fleet["devices"]++
		if !row.Reported {
			continue
		}
		// A device that has stopped reporting is counted as that and as
		// nothing else: what its last report said is not known to be so
		// any more, and nobody can patch by it.
		if row.State == "not reporting" {
			fleet["silent"]++
			continue
		}
		fleet["reporting"]++
		current, secure := row.current(), row.secure()
		if current {
			fleet["current"]++
		}
		if secure {
			fleet["secure"]++
		}
		if row.Reboot {
			fleet["restart"]++
		}
		fleet["updates"] += int64(row.Pending)
		fleet["security_updates"] += int64(row.Security)
		for _, name := range d.Tags {
			if tagGroup(name) == "" {
				continue
			}
			t := tags[name]
			if t == nil {
				t = &tagged{}
				tags[name] = t
			}
			t.devices++
			if current {
				t.current++
			}
			if secure {
				t.secure++
			}
		}
	}
	fleet[gaugeReportingOnly] = 1
	fleet["vulns"] = int64(totals.Vulns)
	fleet["vuln_devices"] = int64(totals.Devices)
	for rating, n := range totals.By {
		if rating == "" {
			rating = "unrated"
		}
		fleet["vulns:"+rating] += int64(n)
	}
	out := make([]dayNumber, 0, len(fleet)+3*len(tags))
	for name, v := range fleet {
		out = append(out, dayNumber{day, "", name, v})
	}
	names := make([]string, 0, len(tags))
	for name := range tags {
		names = append(names, name)
	}
	sort.Slice(names, func(a, b int) bool {
		if tags[names[a]].devices != tags[names[b]].devices {
			return tags[names[a]].devices > tags[names[b]].devices
		}
		return names[a] < names[b]
	})
	if len(names) > gaugeTags {
		names = names[:gaugeTags]
	}
	for _, name := range names {
		t := tags[name]
		out = append(out, dayNumber{day, "tag:" + name, "devices", t.devices}, dayNumber{day, "tag:" + name, "current", t.current}, dayNumber{day, "tag:" + name, "secure", t.secure})
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].Scope != out[b].Scope {
			return out[a].Scope < out[b].Scope
		}
		return out[a].Name < out[b].Name
	})
	return out
}

// gaugeNames are the numbers of how the fleet stands that are written
// whatever they are. Vulnerabilities of a rating nobody foresaw are
// written beside them when there are any.
var gaugeNames = []string{"devices", "reporting", "current", "secure", "restart", "silent", "updates", "security_updates", "vulns", "vuln_devices",
	"vulns:critical", "vulns:important", "vulns:moderate", "vulns:low", "vulns:unrated", gaugeReportingOnly}

// gaugeReportingOnly is a number that is 1 on every day whose numbers
// count only the devices that were reporting: "reporting" is those,
// "silent" the ones that had stopped, and "current", "secure", "restart",
// the updates and the numbers of each tag are of those that were
// reporting. A day kept before this number was, by a portal up to 0.69.0,
// counted a device that had stopped as reporting too, by its last report.
// The numbers of such a day are not rewritten, since what they would have
// been is not known; the page says from which day they are counted this
// way when it shows days of both kinds.
const gaugeReportingOnly = "reporting_only"

// isGauge says whether a number of the fleet is one of how things stood,
// which gauges writes, and not one of how much happened.
func isGauge(name string) bool {
	return model.Has(gaugeNames, name) || strings.HasPrefix(name, "vulns:")
}

// gaugeEvery is how often how things stand is written over today's
// numbers, so that a day ends holding how it ended.
const gaugeEvery = 15 * time.Minute

// recordGauges writes how things stand over today's numbers, when that
// was last done long enough ago or on another day. The counting is done
// without the lock; the writing is one change. It says whether it wrote.
func (p *Portal) recordGauges(now time.Time) bool {
	p.mu.Lock()
	due := p.down == "" && (numberDay(p.gauged) != numberDay(now) || now.Sub(p.gauged) >= gaugeEvery)
	p.done()
	if !due {
		return false
	}
	rows := gauges(p.Devices(), p.vulnTotals(), now)
	if !p.saved(func() {
		p.mu.Lock()
		defer p.done()
		p.store.noteNumbers(numberOp{numberStand, rows})
	}) {
		// Not written: it is tried again at the next asking, and not left
		// for a quarter of an hour.
		return false
	}
	p.mu.Lock()
	p.gauged = now
	p.done()
	return true
}

// noteNumbers keeps some numbers with the change in progress.
func (s *pgStore) noteNumbers(op numberOp) error {
	if len(op.Rows) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.b.numbers = append(s.b.numbers, op)
	return nil
}

// writeNumbers writes them: over what is there, added to it, or as the
// greater of the two.
func writeNumbers(ctx context.Context, q postgres.Querier, ops []numberOp) error {
	for _, op := range ops {
		how := "EXCLUDED.value"
		switch op.How {
		case numberAdd:
			how = "n.value + EXCLUDED.value"
		case numberMax:
			how = "greatest(n.value, EXCLUDED.value)"
		case numberStand:
			// The tags of the days written go first, and are written anew.
			seen := map[string]bool{}
			for _, r := range op.Rows {
				if seen[r.Day] {
					continue
				}
				seen[r.Day] = true
				if _, err := q.Exec(ctx, "DELETE FROM daily_numbers WHERE day = $1::date AND scope <> ''", r.Day); err != nil {
					return err
				}
			}
		}
		rows := make([]dayNumber, len(op.Rows))
		for i, r := range op.Rows {
			rows[i] = dayNumber{r.Day, pgText(r.Scope), pgText(r.Name), r.Value}
		}
		b, err := json.Marshal(rows)
		if err != nil {
			return err
		}
		// Rows of one name are added up first: a statement may not change
		// one row twice.
		if _, err := q.Exec(ctx, `INSERT INTO daily_numbers AS n (day, scope, name, value)
SELECT r.day::date, r.scope, r.name, `+map[string]string{numberAdd: "sum(r.value)", numberMax: "max(r.value)", numberSet: "max(r.value)", numberStand: "max(r.value)"}[op.How]+`
FROM jsonb_to_recordset($1::jsonb) AS r(day text, scope text, name text, value bigint)
GROUP BY r.day, r.scope, r.name
ON CONFLICT (day, scope, name) DO UPDATE SET value = `+how, json.RawMessage(pgCleanJSON(b))); err != nil {
			return err
		}
	}
	return nil
}

// numbers reads the numbers of the days from one to another, both
// included, for the fleet and, when tags is so, for every tag too: oldest
// day first.
func (s *pgStore) numbers(from, to string, tags bool) ([]dayNumber, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	scope := "scope = ''"
	if tags {
		scope = "true"
	}
	rows, err := s.pool.Query(ctx, "SELECT to_char(day, 'YYYY-MM-DD'), scope, name, value FROM daily_numbers WHERE day BETWEEN $1::date AND $2::date AND "+scope+" ORDER BY day, scope, name", from, to)
	if err != nil {
		return nil, err
	}
	out := make([]dayNumber, 0, rows.Count())
	for rows.Next() {
		var n dayNumber
		if err := rows.Scan(&n.Day, &n.Scope, &n.Name, &n.Value); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}
