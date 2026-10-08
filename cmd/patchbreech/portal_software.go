// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Software across the fleet, read from the database as a page needs it and
// never by going through every device's list. The database keeps a count
// of how many devices have each version of each package (schema step 002
// says how), and the devices that have a package are found by its name.

// softwareDisagree counts the rows by which the count the database keeps
// and a count made afresh from every device's list differ. It is nothing
// when they agree.
//
// Every device's list is read once, into the fresh count by version, and
// the fresh count by name is made from that: a list holds each version of
// a package once for a device, so a name's versions are its rows there and
// its installs their sum. On millions of rows reading the lists is what
// takes the time, and this used to read them four times.
const softwareDisagree = `WITH fresh AS MATERIALIZED (
		SELECT s.kind, s.name, s.version, count(*) AS devices
		FROM device_software s JOIN devices d ON d.id = s.device_id AND NOT d.revoked
		GROUP BY 1, 2, 3),
	fresh_names AS MATERIALIZED (
		SELECT kind, name, count(*) AS versions, sum(devices)::bigint AS installs FROM fresh GROUP BY 1, 2)
	SELECT (SELECT count(*) FROM (
			(SELECT kind, name, version, devices FROM software_versions EXCEPT SELECT kind, name, version, devices FROM fresh)
			UNION ALL
			(SELECT kind, name, version, devices FROM fresh EXCEPT SELECT kind, name, version, devices FROM software_versions)) by_version)
		+ (SELECT count(*) FROM (
			(SELECT kind, name, versions, installs FROM software_names EXCEPT SELECT kind, name, versions, installs FROM fresh_names)
			UNION ALL
			(SELECT kind, name, versions, installs FROM fresh_names EXCEPT SELECT kind, name, versions, installs FROM software_names)) by_name)`

// softwareVersionsShown is how many of a package's versions a row names.
// A fleet can have a version for each device.
const softwareVersionsShown = 20

// softwareAsk is what a page asks about the fleet's software: the names
// that hold Query, already in lower case, of one Kind, the first Limit of
// them. Query and Kind may be empty.
type softwareAsk struct {
	Query, Kind string
	Limit       int
	// From is how many names to pass over first, for the page of names
	// after those. softwareNames alone heeds it.
	From int
}

// softwareFound answers it: the rows, how many names match in all, and,
// whatever was asked, how many packages of each kind the fleet has.
type softwareFound struct {
	Rows  []softwareRow
	Found int
	Kinds map[string]int
	Total int
}

// softwareLine is one package on one device, for a spreadsheet and the API.
type softwareLine struct {
	Device, DeviceID    string
	Kind, Name, Version string
}

// softwareShown is how many of the devices that have a package a row names.
const softwareShown = 6

// softwareWhere is the condition a softwareAsk puts on a table whose name
// and kind columns are prefixed with col, and its parameters, numbered
// from first.
func softwareWhere(a softwareAsk, col string, first int) (string, []any) {
	cond, args := "true", []any{}
	if a.Query != "" {
		args = append(args, pgText(a.Query))
		cond += fmt.Sprintf(" AND position($%d in lower(%sname)) > 0", first+len(args)-1, col)
	}
	if a.Kind != "" {
		args = append(args, pgText(a.Kind))
		cond += fmt.Sprintf(" AND %skind = $%d", col, first+len(args)-1)
	}
	return cond, args
}

// softwareNames reads the fleet's software by name from the count the
// database keeps, with the first few devices that have each.
func (s *pgStore) softwareNames(a softwareAsk) (softwareFound, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out := softwareFound{Kinds: map[string]int{}}
	kinds, err := s.pool.query(ctx, "SELECT kind, sum(installs)::bigint FROM software_names GROUP BY kind")
	if err != nil {
		return out, err
	}
	for kinds.next() {
		var kind string
		var n int
		if err := kinds.scan(&kind, &n); err != nil {
			return out, err
		}
		out.Kinds[kind] = n
		out.Total += n
	}
	where, args := softwareWhere(a, "", 1)
	if err := s.pool.queryRow(ctx, "SELECT count(*) FROM software_names WHERE "+where, args...).scan(&out.Found); err != nil {
		return out, err
	}
	limit := a.Limit
	if limit < 1 {
		limit = 500
	}
	// One order whatever the database's own is: byte by byte, as the
	// program itself compares text.
	rows, err := s.pool.query(ctx, `SELECT kind, name, versions, installs FROM software_names WHERE `+where+`
ORDER BY lower(name) COLLATE "C", kind COLLATE "C" LIMIT `+strconv.Itoa(limit)+` OFFSET `+strconv.Itoa(max(a.From, 0)), args...)
	if err != nil {
		return out, err
	}
	type named struct {
		Kind string `json:"kind"`
		Name string `json:"name"`
	}
	var names []named
	at := map[named]int{}
	for rows.next() {
		var row softwareRow
		var versions int
		if err := rows.scan(&row.Kind, &row.Name, &versions, &row.On); err != nil {
			return out, err
		}
		row.VersionsMore = max(versions-softwareVersionsShown, 0)
		at[named{row.Kind, row.Name}] = len(out.Rows)
		names = append(names, named{row.Kind, row.Name})
		out.Rows = append(out.Rows, row)
	}
	if len(names) == 0 {
		return out, nil
	}
	asked, _ := json.Marshal(names)
	// The first few versions of each name, in one order whatever the
	// database's own is: byte by byte, as the program compares text.
	some, err := s.pool.query(ctx, `SELECT n.kind, n.name, x.version
FROM jsonb_to_recordset($1::jsonb) AS n(kind text, name text)
CROSS JOIN LATERAL (SELECT v.version FROM software_versions v WHERE v.kind = n.kind AND v.name = n.name
	ORDER BY v.version COLLATE "C" LIMIT `+strconv.Itoa(softwareVersionsShown)+`) x ORDER BY n.kind COLLATE "C", n.name COLLATE "C", x.version COLLATE "C"`, json.RawMessage(asked))
	if err != nil {
		return out, err
	}
	for some.next() {
		var n named
		var version string
		if err := some.scan(&n.Kind, &n.Name, &version); err != nil {
			return out, err
		}
		if i, ok := at[n]; ok {
			out.Rows[i].Versions = append(out.Rows[i].Versions, version)
		}
	}
	// The first few devices that have each name, in the order of their
	// IDs, which the index gives without reading the rest.
	on, err := s.pool.query(ctx, `SELECT n.kind, n.name, x.id, x.device, x.version
FROM jsonb_to_recordset($1::jsonb) AS n(kind text, name text)
CROSS JOIN LATERAL (SELECT d.id, d.name AS device, s.version FROM device_software s JOIN devices d ON d.id = s.device_id AND NOT d.revoked
	WHERE s.name = n.name AND s.kind = n.kind ORDER BY s.device_id LIMIT `+strconv.Itoa(softwareShown)+`) x`, json.RawMessage(asked))
	if err != nil {
		return out, err
	}
	for on.next() {
		var n named
		var d softwareOn
		if err := on.scan(&n.Kind, &n.Name, &d.ID, &d.Name, &d.Version); err != nil {
			return out, err
		}
		if i, ok := at[n]; ok {
			out.Rows[i].Devices = append(out.Rows[i].Devices, d)
		}
	}
	return out, nil
}

// softwareLines reads packages on devices in the order of the index: by
// name, kind and device. after is the last line of the page before, as
// softwareCursor made it, or empty for the first. Devices whose access was
// ended are left out.
func (s *pgStore) softwareLines(a softwareAsk, after string) ([]softwareLine, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	where, args := softwareWhere(a, "s.", 1)
	if name, kind, device, ok := softwareAfter(after); ok {
		args = append(args, pgText(name), pgText(kind), pgText(device))
		where += fmt.Sprintf(" AND (s.name, s.kind, s.device_id) > ($%d, $%d, $%d)", len(args)-2, len(args)-1, len(args))
	}
	limit := a.Limit
	if limit < 1 {
		limit = 5000
	}
	rows, err := s.pool.query(ctx, `SELECT d.name, s.device_id, s.kind, s.name, s.version
FROM device_software s JOIN devices d ON d.id = s.device_id AND NOT d.revoked
WHERE `+where+` ORDER BY s.name, s.kind, s.device_id LIMIT `+strconv.Itoa(limit), args...)
	if err != nil {
		return nil, err
	}
	out := make([]softwareLine, 0, rows.count())
	for rows.next() {
		var l softwareLine
		if err := rows.scan(&l.Device, &l.DeviceID, &l.Kind, &l.Name, &l.Version); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, nil
}

// softwareLike turns a rule's pattern, in which * is any run of characters
// and ? any one, into one for LIKE, in lower case, with backslash as the
// character that takes a special meaning away.
func softwareLike(pattern string) string {
	var b strings.Builder
	for _, c := range strings.ToLower(pattern) {
		switch c {
		case '*':
			b.WriteByte('%')
		case '?':
			b.WriteByte('_')
		case '%', '_', '\\':
			b.WriteByte('\\')
			b.WriteRune(c)
		default:
			b.WriteRune(c)
		}
	}
	return b.String()
}

// softwareHaving reads the packages a rule is about with the devices that
// have them. The names are found first in the count the database keeps
// for each name, and the devices of those names then come through the
// index by name, so that neither reads the fleet's software whole.
func (s *pgStore) softwareHaving(kind, pattern string, limit int) ([]softwareLine, bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	found, err := s.pool.query(ctx, `SELECT kind, name FROM software_names
WHERE ($1 = '' OR kind = $1) AND lower(name) LIKE $2 ESCAPE '\' ORDER BY name, kind LIMIT 2001`, pgText(kind), pgText(softwareLike(pattern)))
	if err != nil {
		return nil, false, err
	}
	type named struct {
		Kind string `json:"kind"`
		Name string `json:"name"`
	}
	var names []named
	for found.next() {
		var n named
		if err := found.scan(&n.Kind, &n.Name); err != nil {
			return nil, false, err
		}
		names = append(names, n)
	}
	// More names than this is no rule about a piece of software.
	more := len(names) > 2000
	if more {
		names = names[:2000]
	}
	if len(names) == 0 {
		return nil, false, nil
	}
	asked, _ := json.Marshal(names)
	rows, err := s.pool.query(ctx, `SELECT d.name, s.device_id, s.kind, s.name, s.version
FROM jsonb_to_recordset($1::jsonb) AS n(kind text, name text)
JOIN device_software s ON s.name = n.name AND s.kind = n.kind
JOIN devices d ON d.id = s.device_id AND NOT d.revoked
ORDER BY s.name, s.kind, s.device_id LIMIT `+strconv.Itoa(limit+1), json.RawMessage(asked))
	if err != nil {
		return nil, false, err
	}
	out := make([]softwareLine, 0, rows.count())
	for rows.next() {
		var l softwareLine
		if err := rows.scan(&l.Device, &l.DeviceID, &l.Kind, &l.Name, &l.Version); err != nil {
			return nil, false, err
		}
		out = append(out, l)
	}
	if len(out) > limit {
		out, more = out[:limit], true
	}
	return out, more, nil
}

// softwareCursor names a line, for the page after it to be asked for.
func softwareCursor(l softwareLine) string {
	return l.Name + "\x1f" + l.Kind + "\x1f" + l.DeviceID
}

func softwareAfter(cursor string) (name, kind, device string, ok bool) {
	parts := strings.Split(cursor, "\x1f")
	if len(parts) != 3 {
		return "", "", "", false
	}
	return parts[0], parts[1], parts[2], true
}

// softwareMatches counts the packages on devices that an ask keeps, from
// the count the database keeps.
func (s *pgStore) softwareMatches(a softwareAsk) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	where, args := softwareWhere(a, "", 1)
	n := 0
	err := s.pool.queryRow(ctx, "SELECT COALESCE(sum(devices), 0)::bigint FROM software_versions WHERE "+where, args...).scan(&n)
	return n, err
}

// distinctSoftware is a device's list with each version of each package
// once, in the order it came: what the count of devices relies on.
func distinctSoftware(list []Package) []Package {
	seen := make(map[Package]bool, len(list))
	out := list[:0:0]
	for _, p := range list {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}
