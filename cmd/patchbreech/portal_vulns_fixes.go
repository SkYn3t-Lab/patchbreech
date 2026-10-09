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

// softwareBehindQuery counts, as behindIn does, for every installed
// package an update waits for, the devices that can install one, with the
// names the updates go by and the devices each name waits on, which is
// what tells two branches of one flatpak apart. Every name is returned and
// none is cut off, because the button that updates a package everywhere
// has to name them all; the page names a few (severalShown). The names of
// one package are as many as the architectures and branches its publisher
// ships, whatever the number of devices. The package an update is for is named as
// installedAs names it: an apt update without its architecture, a dnf
// update without the architecture after its last full stop, a flatpak
// update without the branch after its first slash, and both dnf and
// zypper as rpm.
var softwareBehindQuery = `WITH f AS (
	SELECT u.device_id, u.provider, u.name,
		CASE WHEN u.provider IN ('dnf', 'dnf5', 'zypper') THEN 'rpm' ELSE u.provider END AS kind,
		CASE WHEN u.provider = 'apt' THEN split_part(u.name, ':', 1)
			WHEN u.provider IN ('dnf', 'dnf5') THEN regexp_replace(u.name, '^(.+)\.(` + rpmArchPattern + `)$', '\1')
			WHEN u.provider = 'flatpak' THEN split_part(u.name, '/', 1)
			ELSE u.name END AS pkg
	FROM device_updates u JOIN devices d ON d.id = u.device_id AND NOT d.revoked
	WHERE u.available <> '' AND u.blocked = ''
		AND u.provider IN ('apt', 'dnf', 'dnf5', 'zypper', 'apk', 'pacman', 'opkg', 'pkg', 'snap', 'flatpak')
), i AS (
	SELECT kind, pkg, provider, name, count(DISTINCT device_id) AS n FROM f GROUP BY kind, pkg, provider, name
)
SELECT f.kind, f.pkg, count(DISTINCT f.device_id),
	(SELECT to_json(array_agg(jsonb_build_array(i.provider, i.name, i.n::text)))::text FROM i WHERE i.kind = f.kind AND i.pkg = f.pkg)
FROM f GROUP BY f.kind, f.pkg`

// rpmArchPattern is rpmArches as the alternatives of a pattern.
var rpmArchPattern = strings.Join(rpmArches, "|")

// softwareBehind is that count, by softwareKey.
func (s *pgStore) softwareBehind() (map[string]*softwareBehind, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	rows, err := s.pool.query(ctx, softwareBehindQuery)
	if err != nil {
		return nil, err
	}
	out := make(map[string]*softwareBehind, rows.count())
	for rows.next() {
		var kind, name, items string
		b := &softwareBehind{On: map[Item]int{}}
		if err := rows.scan(&kind, &name, &b.Devices, &items); err != nil {
			return nil, err
		}
		// Each is a kind, a name and a count, the count as text so that
		// the three are of one type.
		var each [][3]string
		if err := json.Unmarshal([]byte(items), &each); err != nil {
			return nil, err
		}
		for _, one := range each {
			item := Item{one[0], one[1]}
			b.Items = append(b.Items, item)
			b.On[item], _ = strconv.Atoi(one[2])
		}
		sortItems(b.Items)
		out[softwareKey(kind, name)] = b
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
