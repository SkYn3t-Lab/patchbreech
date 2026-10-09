// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The Vulnerabilities page, read from the database.
//
// The page shows one line for each vulnerability: how it is rated, which
// updates fix it, how many devices wait and the first few of them. Made
// from every device's list, that is every list read into the portal, and
// every device and update of every vulnerability held there until a device
// changes: the larger part of what a portal of thousands of devices holds
// after its pages were read. The database makes the lines themselves, one
// row for each vulnerability, and is asked for the devices of the lines a
// page shows and no others.
//
// The spreadsheet and the API's list name every device and every update of
// every vulnerability, and are still made from the lists.

// vulnLine is one vulnerability without its devices: how it is rated, the
// names of the updates that fix it, and how many devices wait.
type vulnLine struct {
	ID       string
	Severity string
	Fixes    []string
	Waiting  int
}

// vulnRow is a line as the page shows it: with the first devices that
// wait, and whether there are more of them.
type vulnRow struct {
	vulnLine
	On   []patchOn
	More bool
}

// vulnShown is how many waiting devices a line names.
const vulnShown = 6

// linesOf is the lines of vulnerabilities that were worked out from the
// lists, in their order.
func linesOf(rows []vuln) []vulnLine {
	out := make([]vulnLine, len(rows))
	for i, v := range rows {
		out[i] = vulnLine{v.ID, v.Severity, v.Fixes, len(v.Devices)}
	}
	return out
}

// sortVulnLines puts lines in the page's order: the worst rated first,
// then the most widespread, then the newest number.
func sortVulnLines(lines []vulnLine) {
	sort.Slice(lines, func(a, b int) bool {
		x, y := lines[a], lines[b]
		if severityRank[x.Severity] != severityRank[y.Severity] {
			return severityRank[x.Severity] > severityRank[y.Severity]
		}
		if x.Waiting != y.Waiting {
			return x.Waiting > y.Waiting
		}
		return cveNewer(x.ID, y.ID)
	})
}

// vulnLinesMatching is the lines a rating, a set of vulnerabilities and a
// search leave, in the order they came. Any of the three may be empty;
// the search is lower case already. With a set, which is what waits on one
// device, each line kept says that one device waits.
func vulnLinesMatching(all []vulnLine, rating string, only map[string]bool, q string) []vulnLine {
	var rows []vulnLine
	for _, v := range all {
		if rating != "" && severityLabel(v.Severity) != rating {
			continue
		}
		if only != nil {
			if !only[v.ID] {
				continue
			}
			v.Waiting = 1
		}
		if q != "" && !strings.Contains(strings.ToLower(v.ID), q) && !strings.Contains(strings.ToLower(strings.Join(v.Fixes, " ")), q) {
			continue
		}
		rows = append(rows, v)
	}
	return rows
}

// vulnLinesQuery makes the lines, as vulnsIn makes them: over the pending
// updates of every device that has not had its access ended, an update
// that names no version to install passed over, a vulnerability rated as
// the worst-rated update that fixes it.
const vulnLinesQuery = `WITH f AS (
	SELECT u.device_id, u.name, u.cves,
		CASE u.severity WHEN 'critical' THEN 4 WHEN 'important' THEN 3 WHEN 'moderate' THEN 2 WHEN 'low' THEN 1 ELSE 0 END AS rank
	FROM device_updates u JOIN devices d ON d.id = u.device_id AND NOT d.revoked
	WHERE u.available <> '' AND cardinality(u.cves) > 0
)
SELECT id, max(f.rank), count(DISTINCT f.device_id), to_json(array_agg(DISTINCT f.name))::text
FROM f CROSS JOIN LATERAL unnest(f.cves) AS id GROUP BY id`

// vulnLines is every vulnerability with a fix waiting, as a line, in the
// page's order.
func (s *pgStore) vulnLines() ([]vulnLine, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	rows, err := s.pool.query(ctx, vulnLinesQuery)
	if err != nil {
		return nil, err
	}
	out := make([]vulnLine, 0, rows.count())
	for rows.next() {
		var v vulnLine
		var rank int
		var fixes string
		if err := rows.scan(&v.ID, &rank, &v.Waiting, &fixes); err != nil {
			return nil, err
		}
		v.Severity = []string{"", "low", "moderate", "important", "critical"}[rank]
		if err := json.Unmarshal([]byte(fixes), &v.Fixes); err != nil {
			return nil, err
		}
		sort.Strings(v.Fixes)
		out = append(out, v)
	}
	sortVulnLines(out)
	return out, nil
}

// vulnsOn is the vulnerabilities a pending update of one device fixes,
// and the device's name; nothing of a device whose access was ended or
// that there is not.
func (s *pgStore) vulnsOn(id string) (map[string]bool, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	rows, err := s.pool.query(ctx, `SELECT DISTINCT c.id, d.name
FROM device_updates u JOIN devices d ON d.id = u.device_id AND NOT d.revoked
CROSS JOIN LATERAL unnest(u.cves) AS c(id)
WHERE u.device_id = $1 AND u.available <> ''`, pgText(id))
	if err != nil {
		return nil, "", err
	}
	on, name := map[string]bool{}, ""
	for rows.next() {
		var cve string
		if err := rows.scan(&cve, &name); err != nil {
			return nil, "", err
		}
		on[cve] = true
	}
	return on, name, nil
}

// vulnWaiting is the devices that wait for a fix of each of some
// vulnerabilities: at most that many for each, or all of them when most is
// nought, in the order of their IDs.
func (s *pgStore) vulnWaiting(ids []string, most int) (map[string][]patchOn, error) {
	out := map[string][]patchOn{}
	if len(ids) == 0 {
		return out, nil
	}
	limit := ""
	if most > 0 {
		limit = " LIMIT " + strconv.Itoa(most)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	rows, err := s.pool.query(ctx, `SELECT k.id, w.device_id, w.name
FROM unnest($1::text[]) AS k(id)
CROSS JOIN LATERAL (
	SELECT DISTINCT u.device_id, d.name
	FROM device_updates u JOIN devices d ON d.id = u.device_id AND NOT d.revoked
	WHERE u.cves @> ARRAY[k.id] AND u.available <> ''
	ORDER BY u.device_id`+limit+`) w
ORDER BY k.id, w.device_id`, pgTextArray(ids))
	if err != nil {
		return nil, err
	}
	for rows.next() {
		var cve string
		var on patchOn
		if err := rows.scan(&cve, &on.ID, &on.Name); err != nil {
			return nil, err
		}
		out[cve] = append(out[cve], on)
	}
	return out, nil
}

// vulnLines is those lines, kept until a device changes.
func (p *Portal) vulnLines() []vulnLine {
	return p.keptVulnLines.ofStore(p, p.store.vulnLines)
}

// vulnRows gives some lines of the page the first devices that wait for
// each. With one device asked about, that device is the one named.
func (p *Portal) vulnRows(lines []vulnLine, only, onName string) []vulnRow {
	out := make([]vulnRow, len(lines))
	var waiting map[string][]patchOn
	if only == "" {
		ids := make([]string, len(lines))
		for i, v := range lines {
			ids[i] = v.ID
		}
		var err error
		if waiting, err = p.store.vulnWaiting(ids, vulnShown); err != nil {
			logf("error", "The devices that wait for a fix could not be read", "why", err.Error())
		}
	}
	for i, v := range lines {
		row := vulnRow{vulnLine: v}
		if only != "" {
			row.On = []patchOn{{only, onName}}
		} else {
			row.On = waiting[v.ID]
		}
		row.More = v.Waiting > len(row.On)
		out[i] = row
	}
	return out
}
