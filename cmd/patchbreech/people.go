// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"encoding/json"
	"sort"
	"time"
)

// Somebody with an account of the machine itself can be acted as whether
// they are signed in or not. Somebody whose account is a domain's can be
// only while they are signed in, and a scan runs whether they are or not.
// A packaged application can be updated only while its person is signed in,
// whosever the account is. So what was read as each person is kept, by the account's number, and a
// scan at which somebody cannot be reached still names their updates: as
// ones that wait for them. Without that every such update would leave the
// list each evening and come back each morning, and how long it has been
// pending would start again every day.

// personRead is what was read as one person, the last time they were
// signed in at a scan.
type personRead struct {
	Name    string   `json:"name"`
	Updates []Update `json:"updates,omitempty"`
	// Ordinary are the programs that are no packaged application, and can
	// be updated while the person is not signed in.
	Ordinary map[string]bool `json:"ordinary,omitempty"`
}

// reached reports whether one of a person's programs can be updated now,
// when the person can be acted as at all.
func (r personRead) reached(who person, name string) bool {
	return who.SignedIn || r.Ordinary[name]
}

// peopleRead holds a personRead for each account, written beside the
// agent's identity (peopleFile) so that a restart does not forget them.
var peopleRead kept

// peopleKept is for how long what was read as somebody is still reported
// while they stay away.
const peopleKept = 30 * 24 * time.Hour

// peopleFile is where an agent keeps what it read as each person.
func peopleFile(statePath string) string { return statePath + ".people" }

// keepPerson notes what was just read as somebody.
func keepPerson(sid string, r personRead) {
	b, err := json.Marshal(r)
	if err != nil {
		return
	}
	peopleRead.put(sid, string(b))
}

// peopleKnown is everybody something was read as and is still kept, with
// the day it was read.
func peopleKnown() map[string]personAt {
	peopleRead.mu.Lock()
	defer peopleRead.mu.Unlock()
	out := map[string]personAt{}
	for sid, item := range peopleRead.what {
		var r personRead
		if time.Since(item.at) > peopleKept || json.Unmarshal([]byte(item.value), &r) != nil {
			continue
		}
		out[sid] = personAt{r, item.at}
	}
	return out
}

// personAt is what was read as somebody, and when.
type personAt struct {
	personRead
	At time.Time
}

// waitsFor is why an update is not offered while the only people it is
// installed for cannot be reached.
func waitsFor(names []string, read time.Time) string {
	who := names[0]
	switch {
	case len(names) == 2:
		who += " and " + names[1]
	case len(names) > 2:
		who += " and " + plural(len(names)-1, "other")
	}
	return clip("installed for "+who+" only, and it can be updated only while they are signed in, which they were not at this scan. Last seen pending on "+read.Format("2006-01-02")+". It is offered again at the first scan after they sign in", 255)
}

// peopleUpdates makes one list of what is pending for the people of a
// machine: what was read at this scan as those who could be reached
// (present, by account number), and what is kept of those who could not.
// An update that several people have is one line. It is offered when
// somebody who has it can be reached, and otherwise says whom it waits
// for.
func peopleUpdates(present map[string]person, known map[string]personAt) []Update {
	type entry struct {
		u       Update
		here    bool
		waiting []string
		read    time.Time
	}
	found := map[string]*entry{}
	sids := make([]string, 0, len(known))
	for sid := range known {
		sids = append(sids, sid)
	}
	sort.Strings(sids)
	for _, sid := range sids {
		p := known[sid]
		for _, u := range p.Updates {
			e := found[u.Name]
			if e == nil {
				e = &entry{u: u}
				found[u.Name] = e
			}
			if who, ok := present[sid]; ok && p.reached(who, u.Name) {
				if !e.here {
					e.u = u // the version of somebody who can be updated now
				}
				e.here = true
				continue
			}
			e.waiting = append(e.waiting, p.Name)
			if p.At.After(e.read) {
				e.read = p.At
			}
		}
	}
	names := make([]string, 0, len(found))
	for name := range found {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]Update, 0, len(names))
	for _, name := range names {
		e := found[name]
		if !e.here {
			e.u.Blocked = waitsFor(e.waiting, e.read)
		}
		out = append(out, e.u)
	}
	return out
}
