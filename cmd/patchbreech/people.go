// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"encoding/json"
	"sort"
	"time"
)

// What is installed for a person is asked of winget as that person. Most
// people can be acted as at any time (tokenOf); somebody whose domain does
// not answer only while they are signed in, and a scan runs whether they
// are or not. So what was read as each person is kept, by the account's
// number, and a scan at which somebody cannot be reached names what was
// pending for them when they last could.

// personRead is what was read as one person, the last time they were
// signed in at a scan.
type personRead struct {
	Name    string   `json:"name"`
	Updates []Update `json:"updates,omitempty"`
	// Ordinary are the programs that are no packaged application, and can
	// be updated while the person is not signed in.
	Ordinary map[string]bool `json:"ordinary,omitempty"`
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

// peopleUpdates makes one list of what is pending for the people of a
// machine. An update that several people have is one line. It is offered
// as long as somebody has it for whom it was not accepted yet, and once it
// is held for everybody who has it, it says that it waits for a sign-in.
func peopleUpdates(known map[string]personAt, held map[string]heldUpdate) []Update {
	type entry struct {
		u       Update
		open    bool
		waiting []string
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
			if _, ok := held[heldKey(sid, u.Name)]; ok {
				e.waiting = append(e.waiting, p.Name)
				continue
			}
			if !e.open {
				e.u, e.open = u, true // the version of somebody it is still to be accepted for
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
		if !e.open {
			e.u.Restart, e.u.Blocked = signInPending, heldWhy(e.waiting)
		}
		out = append(out, e.u)
	}
	return out
}
