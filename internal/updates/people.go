// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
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
	Name    string         `json:"name"`
	Updates []model.Update `json:"updates,omitempty"`
	// Ordinary are the programs that are no packaged application, and can
	// be updated while the person is not signed in.
	Ordinary map[string]bool `json:"ordinary,omitempty"`
	// Programs is everything installed for this person that is no packaged
	// application.
	Programs []model.Package `json:"programs,omitempty"`
	// IDs is what winget calls those of them it knows, by their names.
	IDs map[string]string `json:"ids,omitempty"`
	// Family is the family of packages each packaged application is of.
	Family map[string]string `json:"family,omitempty"`
}

// PeopleRead holds a personRead for each account, written beside the
// agent's identity (PeopleFile) so that a restart does not forget them.
var PeopleRead kept

// PeopleKept is for how long what was read as somebody is still reported
// while they stay away.
const PeopleKept = 30 * 24 * time.Hour

// PeopleFile is where an agent keeps what it read as each person.
func PeopleFile(statePath string) string { return statePath + ".people" }

// keepPerson notes what was just read as somebody.
func keepPerson(sid string, r personRead) {
	for _, one := range r.Programs {
		if one.ID != "" {
			if r.IDs == nil {
				r.IDs = map[string]string{}
			}
			r.IDs[one.Name] = one.ID
		}
	}
	b, err := json.Marshal(r)
	if err != nil {
		return
	}
	PeopleRead.put(sid, string(b))
}

// peopleKnown is everybody something was read as and is still kept, with
// the day it was read.
func peopleKnown() map[string]personAt {
	PeopleRead.mu.Lock()
	defer PeopleRead.mu.Unlock()
	out := map[string]personAt{}
	for sid, item := range PeopleRead.what {
		var r personRead
		if strings.HasPrefix(sid, scoopRead) || time.Since(item.at) > PeopleKept || json.Unmarshal([]byte(item.value), &r) != nil {
			continue
		}
		out[sid] = personAt{r, item.at}
	}
	return out
}

// PeoplePrograms is what is installed for each person, for the list of the
// machine's software, with whose it is in the name.
func PeoplePrograms() []model.Package {
	var out []model.Package
	for _, p := range peopleKnown() {
		for _, one := range p.Programs {
			one.ID = p.IDs[one.Name]
			one.Name = text.Clip(one.Name+" (installed for "+p.Name+")", 255)
			out = append(out, one)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// installedFor is a name of PeoplePrograms again: the program, and whose it is.
var installedFor = regexp.MustCompile(`^(.+) \(installed for ([^()]+)\)$`)

// InstalledFor takes the name of a program in the machine's list apart. For is
// nothing for one that is installed for everybody.
func InstalledFor(listed string) (name, who string) {
	if m := installedFor.FindStringSubmatch(listed); m != nil {
		return m[1], m[2]
	}
	return listed, ""
}

// personAt is what was read as somebody, and when.
type personAt struct {
	personRead
	At time.Time
}

// peopleUpdates makes one list of what is pending for the people of a
// machine. An update that several people have is one line. It is offered
// as long as somebody has it for whom it was not installed or accepted. A
// packaged application whose files are installed is done, as far as
// anybody here can do it, and is not listed; an ordinary program that is
// held for everybody who has it says that it waits for a sign-in.
func peopleUpdates(known map[string]personAt, held map[string]heldUpdate) []model.Update {
	type entry struct {
		u       model.Update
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
			if h, ok := held[heldKey(sid, u.Name)]; ok && h.Target == u.Target {
				if h.Ordinary {
					e.waiting = append(e.waiting, p.Name)
				}
				continue
			}
			if !e.open || e.u.Blocked != "" && u.Blocked == "" {
				e.u, e.open = u, true // the version of somebody it is still to be accepted for
			}
		}
	}
	names := make([]string, 0, len(found))
	for name := range found {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]model.Update, 0, len(names))
	for _, name := range names {
		e := found[name]
		if !e.open && len(e.waiting) == 0 {
			continue
		}
		if !e.open {
			e.u.Restart, e.u.Blocked = signInPending, heldWhy(e.waiting)
		}
		out = append(out, e.u)
	}
	return out
}
