// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// The updates that are pending across the fleet, read from the count the
// database keeps of them (pending_updates, schema step 9) where they were
// worked out from every device's list held in memory.

// pendingDisagree counts the rows in which the count the database keeps of
// the devices waiting for each update differs from one made afresh from
// every device's list. It is nought, and a test and "portal test-database"
// say so when it is not.
const pendingDisagree = `WITH fresh AS MATERIALIZED (
		SELECT u.provider, u.name, u.available, count(*) AS devices
		FROM device_updates u JOIN devices d ON d.id = u.device_id AND NOT d.revoked
		WHERE u.available <> '' AND u.blocked = ''
		GROUP BY 1, 2, 3)
	SELECT count(*) FROM (
		(SELECT provider, name, available, devices FROM pending_updates EXCEPT SELECT provider, name, available, devices FROM fresh)
		UNION ALL
		(SELECT provider, name, available, devices FROM fresh EXCEPT SELECT provider, name, available, devices FROM pending_updates)) differing`

// pendingKey names one update at the version it would bring.
type pendingKey struct{ Provider, Name, Target string }

// pendingLine is one update that can be installed somewhere, and how many
// devices wait for it. Installed is the version it would replace on one of
// them, and what else is said of it is as that device reported it.
type pendingLine struct {
	pendingKey
	Installed string
	Security  bool
	CVEs      []string
	Severity  string
	// Restart is what the update's publisher records about restarting.
	Restart string
	Devices int
}

// pendingLines reads every update that is pending somewhere, in no order.
func (s *pgStore) pendingLines() ([]pendingLine, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	rows, err := s.pool.Query(ctx, "SELECT provider, name, available, installed, security_fix, to_jsonb(cves), severity, restart, devices FROM pending_updates")
	if err != nil {
		return nil, err
	}
	out := make([]pendingLine, 0, rows.Count())
	for rows.Next() {
		var l pendingLine
		var cves json.RawMessage
		if err := rows.Scan(&l.Provider, &l.Name, &l.Target, &l.Installed, &l.Security, &cves, &l.Severity, &l.Restart, &l.Devices); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(cves, &l.CVEs); err != nil {
			return nil, err
		}
		if len(l.CVEs) == 0 {
			l.CVEs = nil
		}
		out = append(out, l)
	}
	return out, nil
}

// pendingWaiting reads the devices that wait for each of some updates, in
// the order of their IDs: at most that many for each, or all of them when
// most is nought. A device that names an update twice is there twice, as
// it is counted.
func (s *pgStore) pendingWaiting(keys []pendingKey, most int) (map[pendingKey][]patchOn, error) {
	out := map[pendingKey][]patchOn{}
	if len(keys) == 0 {
		return out, nil
	}
	type asked struct {
		I         int    `json:"i"`
		Provider  string `json:"provider"`
		Name      string `json:"name"`
		Available string `json:"available"`
	}
	list := make([]asked, len(keys))
	for i, k := range keys {
		list[i] = asked{i, pgText(k.Provider), pgText(k.Name), pgText(k.Target)}
	}
	b, err := json.Marshal(list)
	if err != nil {
		return nil, err
	}
	limit := ""
	if most > 0 {
		limit = " LIMIT " + strconv.Itoa(most)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	rows, err := s.pool.Query(ctx, `SELECT k.i, w.device_id, w.name
FROM jsonb_to_recordset($1::jsonb) AS k(i int, provider text, name text, available text)
CROSS JOIN LATERAL (
	SELECT u.device_id, d.name
	FROM device_updates u JOIN devices d ON d.id = u.device_id AND NOT d.revoked
	WHERE u.provider = k.provider AND u.name = k.name AND u.available = k.available AND u.available <> '' AND u.blocked = ''
	ORDER BY u.device_id`+limit+`) w
ORDER BY k.i, w.device_id`, json.RawMessage(pgCleanJSON(b)))
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var i int
		var on patchOn
		if err := rows.Scan(&i, &on.ID, &on.Name); err != nil {
			return nil, err
		}
		if i >= 0 && i < len(keys) {
			out[keys[i]] = append(out[keys[i]], on)
		}
	}
	return out, nil
}

// pendingOf reads one device's pending updates in the order it reported
// them, and when each was first seen there.
func (s *pgStore) pendingOf(id string) ([]model.Update, map[string]time.Time, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	rows, err := pgRead[rowUpdate](ctx, s.pool, "device_updates WHERE device_id = $1 ORDER BY seq", pgText(id))
	if err != nil {
		return nil, nil, err
	}
	out, seen := make([]model.Update, 0, len(rows)), map[string]time.Time{}
	for _, r := range rows {
		u := r.update()
		out = append(out, u)
		if r.FirstSeen != nil {
			seen[seenKey(u)] = moment(r.FirstSeen)
		}
	}
	return out, seen, nil
}

// pendingOfMany reads the pending updates of several devices at once,
// each in the order its device reported them.
func (s *pgStore) pendingOfMany(ids []string) (map[string][]model.Update, map[string]map[string]time.Time, error) {
	lists, seen := map[string][]model.Update{}, map[string]map[string]time.Time{}
	if len(ids) == 0 {
		return lists, seen, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	// The IDs go as one array, which the planner knows the size of and
	// looks up in the table's own index. The columns are read as they are,
	// with no row made into JSON on the way: a page of five hundred devices
	// reads a hundred and fifty thousand of them.
	rows, err := s.pool.Query(ctx, `SELECT device_id, provider, name, installed, available, security_fix, array_to_string(cves, ','), severity, blocked, first_seen, restart, unfinished
FROM device_updates WHERE device_id = ANY($1::text[]) ORDER BY device_id, seq`, pgTextArray(ids))
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var id, cves string
		var u model.Update
		var first *time.Time
		if err := rows.Scan(&id, &u.Provider, &u.Name, &u.Current, &u.Target, &u.Security, &cves, &u.Severity, &u.Blocked, &first, &u.Restart, &u.Unfinished); err != nil {
			return nil, nil, err
		}
		if cves != "" {
			u.CVEs = strings.Split(cves, ",")
		}
		lists[id] = append(lists[id], u)
		if first != nil {
			if seen[id] == nil {
				seen[id] = map[string]time.Time{}
			}
			seen[id][seenKey(u)] = moment(first)
		}
	}
	return lists, seen, nil
}

// pgTextArray is a list of texts as PostgreSQL reads an array of them from
// one value: every element in double quotes, with a backslash before a
// quote or a backslash inside it, so that no text can end its element.
func pgTextArray(list []string) string {
	var b strings.Builder
	b.WriteByte('{')
	for i, s := range list {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteByte('"')
		for _, r := range pgText(s) {
			if r == '"' || r == '\\' {
				b.WriteByte('\\')
			}
			b.WriteRune(r)
		}
		b.WriteByte('"')
	}
	b.WriteByte('}')
	return b.String()
}
