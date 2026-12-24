// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package portal

import (
	"context"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// The devices a count stands for.
//
// A page that says how many devices wait for a fix, need an update or have
// a package does not name some of them beside the count: a handful of
// names out of thousands helps nobody, and a list that cannot be searched,
// put in order, ticked or downloaded is no way to work with devices. The
// count leads to the Devices page, which shows exactly those devices and
// can do all of that.
//
// Which devices is said in the address, as of=<kind>:<what>:
//
//	of=cve:CVE-2026-0001        the devices that wait for a fix of it
//	of=update:apt|curl|8.5.0    the devices that need that update
//	of=software:apt|curl        the devices that have that package
//	of=no-settings              the devices that report no security settings
//	of=container-notes          the devices whose reading of their containers
//	                            says something, such as why it failed
//	of=state:current            the devices one count at the head of the
//	                            Dashboard page stands for (overviewStates)
//	of=kind:apt                 the devices with a pending update of that kind
//	of=gap:passed|apt|curl|8.5  the devices where nothing installs that
//	                            update, for the reason named (gaps.go)
//	of=system:linux             the devices that report running that system
//	of=key:<a key's ID>         the devices an API key was made for by name
//	of=setting:failed|ssh-kex   the devices a security check failed on, or
//	                            passed on, could not be read on, or does
//	                            not apply to

// devicesOf is the devices such a filter names, by ID, and the words the
// Devices page says of them. ok is not so for a filter nobody knows, which
// the page then leaves out.
func (p *Portal) devicesOf(of string) (ids map[string]bool, words string, ok bool) {
	kind, what, _ := strings.Cut(of, ":")
	ids = map[string]bool{}
	fail := func(err error) {
		if err != nil {
			logs.Logf("error", "The devices a count stands for could not be read", "of", of, "why", err.Error())
		}
	}
	switch {
	case kind == "cve" && what != "":
		on, err := p.store.vulnWaiting([]string{what}, 0)
		fail(err)
		for _, d := range on[what] {
			ids[d.ID] = true
		}
		return ids, "waiting for a fix of " + what, true
	case kind == "update":
		part := strings.SplitN(what, "|", 3)
		if len(part) != 3 || part[1] == "" {
			return nil, "", false
		}
		key := pendingKey{part[0], part[1], part[2]}
		on, err := p.store.pendingWaiting([]pendingKey{key}, 0)
		fail(err)
		for _, d := range on[key] {
			ids[d.ID] = true
		}
		return ids, "needing " + part[1] + " " + part[2], true
	case kind == "software":
		part := strings.SplitN(what, "|", 2)
		if len(part) != 2 || part[1] == "" {
			return nil, "", false
		}
		on, err := p.store.softwareOn(part[0], part[1])
		fail(err)
		for _, id := range on {
			ids[id] = true
		}
		return ids, "with " + part[1] + " installed", true
	case kind == "setting":
		status, check, _ := strings.Cut(what, "|")
		said := map[string]string{model.ComplianceFailed: "failing ", model.ComplianceNotChecked: "that could not be checked for ",
			model.CompliancePassed: "passing ", model.ComplianceNotApplied: "that are not subject to "}[status]
		if said == "" || check == "" {
			return nil, "", false
		}
		checks, _, _ := settingsOf(p.Devices())
		for _, c := range checks {
			if c.ID == check {
				for _, d := range c.On[status] {
					ids[d.ID] = true
				}
			}
		}
		return ids, said + check, true
	case kind == "key" && what != "":
		// A key is its owner's, and so is the list of its devices.
		p.mu.Lock()
		label, found := "", false
		for _, a := range p.accounts {
			for _, k := range a.Keys {
				if k.ID == what && k.Scope.Devices == devicesChosen {
					label, found = k.Label, true
					for _, id := range k.Scope.IDs {
						ids[id] = true
					}
				}
			}
		}
		p.done()
		if !found {
			return nil, "", false
		}
		return ids, "chosen for the API key " + label, true
	case kind == "gap":
		part := strings.SplitN(what, "|", 4)
		if len(part) != 4 || gapWords(part[0]) == "" || part[2] == "" {
			return nil, "", false
		}
		ids = p.gapOn(time.Now(), gapKey{part[0], part[1], part[2], part[3]})
		return ids, "where nothing installs " + strings.TrimSpace(part[2]+" "+part[3]), true
	case kind == "state", kind == "kind", kind == "system":
		// A count of the Dashboard page, counted as that page counts it.
		return overviewOfWith(p.Devices(), time.Now(), kind, what, p.Cfg().StuckDays)
	case of == "container-notes":
		_, hosts, _ := containersOf(p.Devices())
		for _, h := range notedOf(hosts) {
			ids[h.ID] = true
		}
		return ids, "whose reading of their containers says something", true
	case of == "no-settings":
		_, _, totals := settingsOf(p.Devices())
		for _, d := range totals.Silent {
			ids[d.ID] = true
		}
		return ids, "reporting no security settings", true
	}
	return nil, "", false
}

// devicesAmong keeps the lines of the devices named.
func devicesAmong(rows []deviceRow, ids map[string]bool) []deviceRow {
	kept := make([]deviceRow, 0, len(ids))
	for _, row := range rows {
		if ids[row.ID] {
			kept = append(kept, row)
		}
	}
	return kept
}

// softwareOn is the devices, not ended, that have a package of that kind
// and name installed, in any version.
func (s *pgStore) softwareOn(kind, name string) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT s.device_id
FROM device_software s JOIN devices d ON d.id = s.device_id AND NOT d.revoked
WHERE s.name = $2 AND s.kind = $1 ORDER BY s.device_id`, pgText(kind), pgText(name))
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, rows.Count())
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, nil
}
