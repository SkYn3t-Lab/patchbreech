// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/postgres"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// How long security fixes take, by how important the device is and how urgent
// the fix (NIST SP 800-40r4, section 3.6 and its table 1).
//
// The database keeps one row for each fix a device waits for or waited for
// (migration 023). It is written with the list of what is pending, in the
// same transaction, and never read into memory: a fleet has millions.

// The importance a tag can give the devices that carry it, least first. A
// device has the highest of its tags', and moderate when none says.
var importances = []string{"low", "moderate", "high"}

const importanceUnsaid = "moderate"

// fixKeptDays is how long a fix that was installed is remembered.
const fixKeptDays = 400

// urgencies are what a security fix is counted under, most urgent first.
// One that fixes a vulnerability attackers are known to use is "exploited"
// whatever its severity, and one nobody rated has no deadline.
var urgencies = []string{"exploited", "critical", "high", "medium", "low", "not rated"}

// Deadlines are how many days a security fix may wait, counted from the first
// report that named it. Zero is no deadline.
type Deadlines struct {
	Exploited int `json:"exploited,omitempty"`
	Critical  int `json:"critical,omitempty"`
	High      int `json:"high,omitempty"`
	Medium    int `json:"medium,omitempty"`
	Low       int `json:"low,omitempty"`
}

// days are the numbers in the order of urgencies.
func (d *Deadlines) days() []*int {
	return []*int{&d.Exploited, &d.Critical, &d.High, &d.Medium, &d.Low}
}

// tighter is the shorter of two deadlines for each urgency.
func (d Deadlines) tighter(than Deadlines) Deadlines {
	theirs := than.days()
	for i, n := range d.days() {
		if t := *theirs[i]; t > 0 && (*n == 0 || t < *n) {
			*n = t
		}
	}
	return d
}

// or fills what is zero from the portal's own deadlines.
func (d Deadlines) or(own Deadlines) Deadlines {
	theirs := own.days()
	for i, n := range d.days() {
		if *n == 0 {
			*n = *theirs[i]
		}
	}
	return d
}

// A careFor is what one device's tags say of it.
type careFor struct {
	Device     string `json:"device"`
	Importance string `json:"importance"`
	Deadlines
}

// careOf is how important a device is and which deadlines hold there: of its
// tags the highest importance and, for each urgency, the shortest deadline;
// where no tag has one, the portal's. Callers hold the lock.
func (p *Portal) careOf(id string, tags []string) careFor {
	c, said := careFor{Device: id}, -1
	for _, name := range tags {
		t := p.tags[name]
		if t == nil {
			continue
		}
		said = max(said, slices.Index(importances, t.Importance))
		c.Deadlines = c.Deadlines.tighter(t.Deadlines)
	}
	c.Importance = importanceUnsaid
	if said >= 0 {
		c.Importance = importances[said]
	}
	set := p.cfg()
	c.Deadlines = c.Deadlines.or(Deadlines{set.DueExploited, set.DueCritical, set.DueHigh, set.DueMedium, set.DueLow})
	return c
}

// A fixCell is one cell of the table: the fixes of one urgency on the devices
// of one importance.
type fixCell struct {
	Importance string `json:"importance"`
	Urgency    string `json:"urgency"`
	// Fixed were installed in the time asked about, on average after Mean
	// days and half of them within Median.
	Fixed  int     `json:"fixed"`
	Mean   float64 `json:"mean_days"`
	Median float64 `json:"median_days"`
	// Due are those with a deadline that were fixed or are past it, and
	// InTime those fixed by it.
	Due    int `json:"due"`
	InTime int `json:"in_time"`
	// Open wait now, Late of them past their deadline, and Held of the late
	// ones because somebody said not to install them.
	Open int `json:"open"`
	Late int `json:"late"`
	Held int `json:"held"`
}

// Share is how many of a hundred were fixed by their deadline, or -1 when
// none had one that has come.
func (c fixCell) Share() float64 {
	if c.Due == 0 {
		return -1
	}
	return 100 * float64(c.InTime) / float64(c.Due)
}

// keepFixes brings the rows of one device to what its list of pending
// updates, written just before, says. failed are the kinds its scan could not
// check: what they do not name may well be waiting still.
func keepFixes(ctx context.Context, q postgres.Querier, device string, failed []string) error {
	if _, err := q.Exec(ctx, `INSERT INTO fixes (device_id, provider, name, severity, cves, opened)
SELECT DISTINCT ON (provider, name) device_id, provider, name, severity, cves, coalesce(first_seen, now())
FROM device_updates WHERE device_id = $1 AND security_fix ORDER BY provider, name, first_seen NULLS LAST
ON CONFLICT (device_id, provider, name) WHERE closed IS NULL DO UPDATE SET severity = excluded.severity, cves = excluded.cves
WHERE fixes.severity <> excluded.severity OR fixes.cves <> excluded.cves`, pgText(device)); err != nil {
		return fmt.Errorf("noting the fixes that wait: %w", err)
	}
	if _, err := q.Exec(ctx, `UPDATE fixes f SET closed = now() WHERE f.device_id = $1 AND f.closed IS NULL
AND f.provider NOT IN (SELECT jsonb_array_elements_text($2::jsonb))
AND NOT EXISTS (SELECT 1 FROM device_updates u WHERE u.device_id = f.device_id AND u.provider = f.provider AND u.name = f.name AND u.security_fix)`,
		pgText(device), pgIDs(failed)); err != nil {
		return fmt.Errorf("noting the fixes that are in: %w", err)
	}
	return nil
}

// keptFix is one row of the table fixes, as a backup carries it.
type keptFix struct {
	Provider string     `json:"provider"`
	Name     string     `json:"name"`
	Severity string     `json:"severity"`
	CVEs     []string   `json:"cves"`
	Opened   time.Time  `json:"opened"`
	Closed   *time.Time `json:"closed,omitempty"`
}

// fixesKept is every fix one device waited for, the oldest first.
func fixesKept(ctx context.Context, q postgres.Querier, device string) ([]keptFix, error) {
	rows, err := q.Query(ctx, `SELECT provider, name, severity, to_json(cves)::text, opened, closed FROM fixes
WHERE device_id = $1 ORDER BY opened, provider COLLATE "C", name COLLATE "C", closed`, pgText(device))
	if err != nil {
		return nil, err
	}
	var out []keptFix
	for rows.Next() {
		var one keptFix
		var cves string
		var opened, closed *time.Time
		if err := rows.Scan(&one.Provider, &one.Name, &one.Severity, &cves, &opened, &closed); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(cves), &one.CVEs); err != nil {
			return nil, err
		}
		one.Opened = moment(opened).UTC()
		if closed != nil {
			at := closed.UTC()
			one.Closed = &at
		}
		out = append(out, one)
	}
	return out, nil
}

// putFixes writes what a backup carried in place of what was entered for
// those devices as their lists of updates were written, which knows of no
// fix that has been installed. A backup without any leaves that as it is.
func putFixes(ctx context.Context, q postgres.Querier, all map[string][]keptFix) error {
	for _, id := range text.SortedKeys(all) {
		b, err := json.Marshal(all[id])
		if err != nil {
			return err
		}
		if _, err := q.Exec(ctx, "DELETE FROM fixes WHERE device_id = $1", pgText(id)); err != nil {
			return fmt.Errorf("clearing the table fixes: %w", err)
		}
		if _, err := q.Exec(ctx, `INSERT INTO fixes (device_id, provider, name, severity, cves, opened, closed)
SELECT $1::text, r.provider, r.name, r.severity, coalesce(r.cves, '{}'), r.opened, r.closed
FROM jsonb_to_recordset($2::jsonb) AS r(provider text, name text, severity text, cves text[], opened timestamptz, closed timestamptz)`, pgText(id), json.RawMessage(pgCleanJSON(b))); err != nil {
			return fmt.Errorf("writing to the table fixes: %w", err)
		}
	}
	return nil
}

// fixTable counts the fixes of some devices, those installed since a moment
// and those that wait.
func (s *pgStore) fixTable(care []careFor, known []string, since, now time.Time) ([]fixCell, error) {
	if len(care) == 0 {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	asked, err := json.Marshal(care)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `WITH care AS (
	SELECT * FROM jsonb_to_recordset($1::jsonb) AS c(device text, importance text, exploited int, critical int, high int, medium int, low int)
), used AS (
	SELECT coalesce(array_agg(id), '{}') AS ids FROM jsonb_array_elements_text($2::jsonb) AS id
), rated AS (
	SELECT f.device_id, f.provider, f.name, f.opened, f.closed, c.importance, c.exploited, c.critical, c.high, c.medium, c.low,
		CASE WHEN f.cves && used.ids THEN 'exploited' WHEN f.severity IN ('critical', 'high', 'medium', 'low') THEN f.severity ELSE 'not rated' END AS urgency
	FROM fixes f JOIN care c ON c.device = f.device_id CROSS JOIN used
	WHERE f.closed IS NULL OR f.closed >= $3
), one AS (
	SELECT *, extract(epoch FROM closed - opened) / 86400.0 AS took,
		opened + interval '1 day' * coalesce(CASE urgency WHEN 'exploited' THEN nullif(exploited, 0) WHEN 'critical' THEN nullif(critical, 0)
			WHEN 'high' THEN nullif(high, 0) WHEN 'medium' THEN nullif(medium, 0) WHEN 'low' THEN nullif(low, 0) END, NULL) AS due
	FROM rated
)
SELECT importance, urgency, count(closed)::bigint,
	coalesce(avg(took), 0)::float8, coalesce(percentile_cont(0.5) WITHIN GROUP (ORDER BY took::float8), 0)::float8,
	count(*) FILTER (WHERE due IS NOT NULL AND (closed IS NOT NULL OR due < $4))::bigint,
	count(*) FILTER (WHERE closed <= due)::bigint,
	count(*) FILTER (WHERE closed IS NULL)::bigint,
	count(*) FILTER (WHERE closed IS NULL AND due < $4)::bigint,
	count(*) FILTER (WHERE closed IS NULL AND due < $4 AND EXISTS (SELECT 1 FROM device_updates u
		WHERE u.device_id = one.device_id AND u.provider = one.provider AND u.name = one.name AND starts_with(u.blocked, $5)))::bigint
FROM one GROUP BY importance, urgency`, json.RawMessage(pgCleanJSON(asked)), pgIDs(known), since.UTC(), now.UTC(), pgText(model.HeldMark))
	if err != nil {
		return nil, err
	}
	var out []fixCell
	for rows.Next() {
		var c fixCell
		if err := rows.Scan(&c.Importance, &c.Urgency, &c.Fixed, &c.Mean, &c.Median, &c.Due, &c.InTime, &c.Open, &c.Late, &c.Held); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}
