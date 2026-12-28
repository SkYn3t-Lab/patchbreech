// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/postgres"
)

// What a policy would install, counted by the database.
//
// A policy that chooses by the kind of an update, by what installing it
// takes and by security fix is counted from the counts the portal keeps
// for each device (Selection.count). One that chooses by name, leaves
// names out or waits some days is not in those counts: every pending
// update of every device it covers has to be looked at. The lists are in
// the database, so the database looks at them where they are and answers
// with two numbers, where the portal would read millions of rows to add
// them up.
//
// The choosing is Selection.pick's, said again as a query. The two must
// agree, and a test on a real server holds them to it for choices of every
// shape. Where the query cannot say exactly what pick does, a pattern with
// a class of characters or an escape in it, or one that is not plain
// ASCII, it is not tried: errNotInSQL sends the caller to the lists.

// errNotInSQL says a selection's choosing cannot be said as a query that
// is sure to agree with Selection.pick.
var errNotInSQL = errors.New("this choice is not one the database can count")

// globRegex turns a pattern of path.Match into a regular expression that
// matches the same names, for patterns made of plain characters, * and ?.
// path.Match's * is any run of characters but a slash and its ? any one
// character but a slash. A pattern with a class or an escape in it, which
// path.Match also knows, is refused, and so is one that is not ASCII,
// whose letters the database and the portal may not fold alike.
func globRegex(pattern string) (string, error) {
	var b strings.Builder
	b.WriteByte('^')
	for _, r := range pattern {
		switch {
		case r == '[' || r == '\\' || r > 126 || r < 32:
			return "", errNotInSQL
		case r == '*':
			b.WriteString("[^/]*")
		case r == '?':
			b.WriteString("[^/]")
		case strings.ContainsRune(`.^$+(){}|]`, r):
			b.WriteByte('\\')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('$')
	return b.String(), nil
}

// chosenQuery is the WHERE of the updates a selection would install, of a
// policy that leaves an update alone until it has been pending minAgeDays
// days, with the values it takes from $first on.
func chosenQuery(s model.Selection, minAgeDays int, now time.Time, first int) (string, []any, error) {
	mode, _, _ := strings.Cut(s.Mode, "+")
	where := []string{"u.available <> ''", "u.blocked = ''"}
	var args []any
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", first+len(args)-1)
	}
	if len(s.Providers) > 0 {
		where = append(where, "u.provider = ANY("+arg(pgTextArray(s.Providers))+"::text[])")
	}
	switch mode {
	case "all":
	case "security":
		where = append(where, "u.security_fix")
	case "match":
		re, err := globRegex(s.Match)
		if err != nil {
			return "", nil, err
		}
		where = append(where, "u.name ~ "+arg(re))
	case "manual":
		type item struct {
			Provider string `json:"provider"`
			Name     string `json:"name"`
		}
		items := make([]item, 0, len(s.Items))
		for _, i := range s.Items {
			items = append(items, item{pgText(i.Provider), pgText(i.Name)})
		}
		b, err := json.Marshal(items)
		if err != nil {
			return "", nil, err
		}
		where = append(where, "(u.provider, u.name) IN (SELECT i.provider, i.name FROM jsonb_to_recordset("+arg(json.RawMessage(pgCleanJSON(b)))+"::jsonb) AS i(provider text, name text))")
	default:
		// "none", or a mode this program does not know: nothing is chosen.
		where = append(where, "false")
	}
	switch s.Narrowing() {
	case "":
	case "routine":
		where = append(where, "u.takes = "+arg(model.ImpactRoutine))
	case "no-hands":
		where = append(where, "u.takes IN ("+arg(model.ImpactRoutine)+", "+arg(model.ImpactRestart)+")")
	default:
		where = append(where, "false")
	}
	for _, p := range s.Exclude {
		// pick compares the two in lower case.
		re, err := globRegex(strings.ToLower(p))
		if err != nil {
			return "", nil, err
		}
		where = append(where, "lower(u.name) !~ "+arg(re))
	}
	if len(s.Young) > 0 {
		// Filled in for one device when a policy is launched: not a thing
		// a count of many devices is asked with.
		return "", nil, errNotInSQL
	}
	if minAgeDays > 0 {
		// Device.young: an update of that kind and name on the device that
		// names a version and was first seen less than that long ago, or
		// was never noted as seen, keeps every update of the name back.
		cutoff := now.Add(-time.Duration(minAgeDays) * 24 * time.Hour)
		where = append(where, `NOT EXISTS (SELECT 1 FROM device_updates y
	WHERE y.device_id = u.device_id AND y.provider = u.provider AND y.name = u.name AND y.available <> ''
	AND (y.first_seen IS NULL OR y.first_seen > `+arg(cutoff)+`))`)
	}
	return strings.Join(where, " AND "), args, nil
}

// chosenCount is on how many of some devices a selection would install
// something, and how many updates in all.
func (s *pgStore) chosenCount(sel model.Selection, minAgeDays int, now time.Time, ids []string) (devices, updates int, err error) {
	if len(ids) == 0 {
		return 0, 0, nil
	}
	where, args, err := chosenQuery(sel, minAgeDays, now, 2)
	if err != nil {
		return 0, 0, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	all := append([]any{pgTextArray(ids)}, args...)
	err = s.pool.QueryRow(ctx, "SELECT count(DISTINCT u.device_id), count(*) FROM device_updates u WHERE u.device_id = ANY($1::text[]) AND "+where, all...).Scan(&devices, &updates)
	return devices, updates, err
}

// takesWord is what installing a pending update takes, as it is written
// beside the update: nothing for one that cannot be installed.
func takesWord(u model.Update) string {
	if u.Target == "" || u.Blocked != "" {
		return ""
	}
	return model.ImpactOf(u).Class()
}

// writeTakes writes what installing takes beside every update that can be
// installed and has none: the lists that were here before the database
// took the step that added the column. It is done a few thousand rows at
// a time, and until none is left.
func writeTakes(ctx context.Context, q postgres.Querier) (int, error) {
	type row struct {
		Device string `json:"device_id"`
		Seq    int    `json:"seq"`
		Takes  string `json:"takes"`
	}
	done := 0
	for {
		rows, err := q.Query(ctx, `SELECT device_id, seq, provider, name, installed, available, restart
FROM device_updates WHERE available <> '' AND blocked = '' AND takes = '' LIMIT 5000`)
		if err != nil {
			return done, err
		}
		var batch []row
		for rows.Next() {
			var r row
			var u model.Update
			if err := rows.Scan(&r.Device, &r.Seq, &u.Provider, &u.Name, &u.Current, &u.Target, &u.Restart); err != nil {
				return done, err
			}
			r.Takes = takesWord(u)
			batch = append(batch, r)
		}
		if len(batch) == 0 {
			return done, nil
		}
		b, err := json.Marshal(batch)
		if err != nil {
			return done, err
		}
		if _, err := q.Exec(ctx, `UPDATE device_updates u SET takes = t.takes
FROM jsonb_to_recordset($1::jsonb) AS t(device_id text, seq bigint, takes text)
WHERE u.device_id = t.device_id AND u.seq = t.seq`, json.RawMessage(pgCleanJSON(b))); err != nil {
			return done, err
		}
		done += len(batch)
	}
}
