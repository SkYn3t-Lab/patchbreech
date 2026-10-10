// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"
)

// What the last readers of every device's list ask the database instead.
//
// The spreadsheet of the vulnerabilities, the API's list of them and the
// Software page's count of the devices an update waits on were each made
// from every pending update of every device, read into the portal to make
// them. The database holds those updates in rows and can answer each
// question itself: the updates that fix some vulnerabilities, with the
// devices they wait on, and for each installed package how many devices
// can install an update for it.

// vulnFix is one pending update that fixes a vulnerability, on one device.
type vulnFix struct {
	DeviceID, Device                       string
	Provider, Name, Current, Target, Takes string
}

// vulnFixesAtOnce is how many vulnerabilities are asked about in one query
// when a whole list is written out.
const vulnFixesAtOnce = 200

// vulnFixes is, for each of some vulnerabilities, the pending updates that
// fix it and the devices they wait on: the devices in the order of their
// names, without regard to case, and a device's updates in the order it
// reported them. With a device, only what waits on that one. A device
// whose access was ended is left out, and an update that names no version
// to install.
func (s *pgStore) vulnFixes(ids []string, device string) (map[string][]vulnFix, error) {
	out := map[string][]vulnFix{}
	if len(ids) == 0 {
		return out, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	rows, err := s.pool.query(ctx, `SELECT k.id, w.device_id, w.device, w.provider, w.name, w.installed, w.available, w.takes
FROM unnest($1::text[]) AS k(id)
CROSS JOIN LATERAL (
	SELECT u.device_id, d.name AS device, u.provider, u.name, u.installed, u.available, u.takes, u.seq
	FROM device_updates u JOIN devices d ON d.id = u.device_id AND NOT d.revoked
	WHERE u.cves @> ARRAY[k.id] AND u.available <> '' AND ($2 = '' OR u.device_id = $2)) w
ORDER BY k.id, lower(w.device) COLLATE "C", w.device_id, w.seq`, pgTextArray(ids), pgText(device))
	if err != nil {
		return nil, err
	}
	for rows.next() {
		var cve string
		var f vulnFix
		if err := rows.scan(&cve, &f.DeviceID, &f.Device, &f.Provider, &f.Name, &f.Current, &f.Target, &f.Takes); err != nil {
			return nil, err
		}
		out[cve] = append(out[cve], f)
	}
	return out, nil
}

// fixesOf is what vulnFixes answers, made from vulnerabilities that hold
// their devices and updates: what a store without rows gives.
func fixesOf(all []vuln, ids []string, device string) map[string][]vulnFix {
	asked := map[string]bool{}
	for _, id := range ids {
		asked[id] = true
	}
	out := map[string][]vulnFix{}
	for _, v := range all {
		if !asked[v.ID] {
			continue
		}
		on := append([]vulnOn(nil), v.Devices...)
		sort.SliceStable(on, func(a, b int) bool {
			if x, y := strings.ToLower(on[a].Name), strings.ToLower(on[b].Name); x != y {
				return x < y
			}
			return on[a].ID < on[b].ID
		})
		for _, d := range on {
			if device != "" && d.ID != device {
				continue
			}
			for _, u := range d.Updates {
				out[v.ID] = append(out[v.ID], vulnFix{d.ID, d.Name, u.Provider, u.Name, u.Current, u.Target, takesWord(u)})
			}
		}
	}
	return out
}

// softwareBehindQuery counts, as behindIn does, for the installed packages
// a page names, the devices that can install an update of each, with the
// names the updates go by and the devices each name waits on, which is
// what tells two branches of one flatpak apart.
//
// It reads the count the database keeps of the devices that wait for each
// update (pending_updates, schema step 009), which has a row for an update
// and not one for every device, so the answer costs what the fleet's
// distinct updates cost and not what its devices do. Read from every
// device's list, as this was, ten thousand devices with three hundred
// updates each took longer than a page may. The devices of a name are the
// sum over the versions it is offered at, which is what the Patches page
// shows for it line by line, so the two pages agree, and which is the
// devices because a device holds an update of one name once: a report
// that names one twice is taken in with it once (onceEach).
//
// The devices themselves are read for one case only: a package on the page
// whose updates go by more than one name, where a device may wait for two
// of them and counts once. Those come through the index by name.
//
// Every name of a package is returned and none is cut off, because the
// button that updates a package everywhere has to name them all; the page
// names a few (severalShown). The package an update is for is named as
// installedAs names it: an apt update without its architecture, a dnf or
// yum update without the architecture after its last full stop, a flatpak
// update without the branch after its first slash, and dnf, yum and zypper
// as rpm.
var softwareBehindQuery = `WITH n AS (
	SELECT kind, name FROM jsonb_to_recordset($1::jsonb) AS n(kind text, name text)
), p AS (
	SELECT CASE WHEN provider IN ('dnf', 'dnf5', 'yum', 'zypper') THEN 'rpm' ELSE provider END AS kind,
		CASE WHEN provider = 'apt' THEN split_part(name, ':', 1)
			WHEN provider IN ('dnf', 'dnf5', 'yum') THEN regexp_replace(name, '^(.+)\.(` + rpmArchPattern + `)$', '\1')
			WHEN provider = 'flatpak' THEN split_part(name, '/', 1)
			ELSE name END AS pkg,
		provider, name, sum(devices)::bigint AS waiting
	FROM pending_updates
	WHERE provider IN ('apt', 'dnf', 'dnf5', 'yum', 'zypper', 'apk', 'pacman', 'opkg', 'pkg', 'snap', 'flatpak')
	GROUP BY provider, name
), m AS MATERIALIZED (
	SELECT p.kind, p.pkg, p.provider, p.name, p.waiting, count(*) OVER (PARTITION BY p.kind, p.pkg) AS names
	FROM p JOIN n ON n.kind = p.kind AND n.name = p.pkg
), g AS (
	SELECT o.kind, o.pkg, count(DISTINCT u.device_id) AS devices
	FROM m o
	JOIN device_updates u ON u.provider = o.provider AND u.name = o.name AND u.available <> '' AND u.blocked = ''
	JOIN devices d ON d.id = u.device_id AND NOT d.revoked
	WHERE o.names > 1
	GROUP BY o.kind, o.pkg
)
SELECT m.kind, m.pkg, m.provider, m.name, m.waiting, COALESCE(g.devices, m.waiting)
FROM m LEFT JOIN g ON g.kind = m.kind AND g.pkg = m.pkg`

// rpmArchPattern is rpmArches as the alternatives of a pattern.
var rpmArchPattern = strings.Join(rpmArches, "|")

// softwareBehindLimit is how long the count may take. It is well under the
// time the server gives a page to be written (portal.go), and under it
// even after the page's names took their own limit to read, so a slow
// count ends as a page that says the count is missing and never as a
// connection closed with nothing said.
const softwareBehindLimit = 20 * time.Second

// softwareBehind is that count for the named packages, by softwareKey.
func (s *pgStore) softwareBehind(names []softwareName) (map[string]*softwareBehind, error) {
	out := map[string]*softwareBehind{}
	if len(names) == 0 {
		return out, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), softwareBehindLimit)
	defer cancel()
	asked, _ := json.Marshal(names)
	rows, err := s.pool.query(ctx, softwareBehindQuery, json.RawMessage(asked))
	if err != nil {
		return nil, err
	}
	for rows.next() {
		var kind, name string
		var item Item
		var waiting, devices int
		if err := rows.scan(&kind, &name, &item.Provider, &item.Name, &waiting, &devices); err != nil {
			return nil, err
		}
		b := out[softwareKey(kind, name)]
		if b == nil {
			b = &softwareBehind{Devices: devices, On: map[Item]int{}}
			out[softwareKey(kind, name)] = b
		}
		b.Items = append(b.Items, item)
		b.On[item] = waiting
	}
	for _, b := range out {
		sortItems(b.Items)
	}
	return out, nil
}

// sortItems puts the names updates go by in one order, whoever made the
// list: by kind, then by name.
func sortItems(items []Item) {
	sort.Slice(items, func(a, b int) bool {
		if items[a].Provider != items[b].Provider {
			return items[a].Provider < items[b].Provider
		}
		return items[a].Name < items[b].Name
	})
}
