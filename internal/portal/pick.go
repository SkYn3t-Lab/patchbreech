// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// Picking from a list that may be very long: the devices a job is for, the
// tags an API key is held to. A form used to show every device and every
// tag as a tick box, which is a page nobody can use at a thousand tags and
// cannot be sent at a million devices.
//
// A picker shows what is chosen, a box to search in, and the first few
// matches, in a pane that scrolls. Up to pickAll choices it is the plain
// row of tick boxes it always was. It works with scripts off: the Search
// button sends the form back to be shown again with the matches, nothing
// saved and nothing typed lost. With scripts on, web/static/picker.js
// asks the endpoints below while the person types, and nothing reloads.
// Either way what is chosen is sent as the same tick boxes as before, so
// whatever reads the form reads it as it always did.

const (
	// pickAll is how many choices a form still shows whole.
	pickAll = 30
	// pickMost is how many matches a picker shows at a time.
	pickMost = 50
)

// pick is one thing that can be chosen.
type pick struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Note  string `json:"note,omitempty"`
	// On says it is chosen, for a picker that shows every choice.
	On bool `json:"-"`
}

// picker is one list to choose from, as a form shows it.
type picker struct {
	// Kind is what is picked, "devices" or "tags", and the end of the
	// address the script asks; Name is the form field a choice is sent as;
	// One is what a single choice is called.
	Kind, Name, One string
	// All is every choice, when there are few enough to show.
	All []pick
	// Chosen is what is chosen, Found the first matches of Query that are
	// not, and More how many matches there are beyond those.
	Chosen, Found []pick
	Query         string
	Total, More   int
}

// matching is the choices whose label holds a piece of text, without
// regard to case, in the order they came.
func matching(all []pick, q string) []pick {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return all
	}
	var out []pick
	for _, c := range all {
		if strings.Contains(strings.ToLower(c.Label), q) {
			out = append(out, c)
		}
	}
	return out
}

// pickerOf makes a picker from every choice there is, the IDs chosen and
// the text searched for.
func pickerOf(kind, name, one string, all []pick, chosen []string, query string) picker {
	p := picker{Kind: kind, Name: name, One: one, Total: len(all), Query: strings.TrimSpace(text.Clip(query, 200))}
	on := map[string]bool{}
	for _, id := range chosen {
		on[id] = true
	}
	// One control whatever the number: a fleet of ten chooses as a fleet
	// of ten thousand does, so that nothing has to be learned again, or
	// found wanting, when it grows.
	for _, c := range all {
		if on[c.ID] {
			p.Chosen = append(p.Chosen, c)
		}
	}
	for _, c := range matching(all, p.Query) {
		switch {
		case on[c.ID]:
		case len(p.Found) < pickMost:
			p.Found = append(p.Found, c)
		default:
			p.More++
		}
	}
	return p
}

// finding says whether a form that was sent is a search in one of its
// pickers and not the form itself: its Search button was pressed, or the
// text in its box is not the text its matches were shown for, which is
// what pressing Enter in the box sends.
func finding(r *http.Request, names ...string) bool {
	for _, name := range names {
		if r.PostFormValue("find") == name || strings.TrimSpace(r.PostFormValue("find_"+name)) != r.PostFormValue("found_"+name) {
			return true
		}
	}
	return false
}

// devicePicks is every device that can be chosen, by name: those whose
// access has not been ended.
func devicePicks(devices []Device) []pick {
	out := make([]pick, 0, len(devices))
	for _, d := range devices {
		if !d.Revoked {
			out = append(out, pick{ID: d.ID, Label: d.Name})
		}
	}
	sort.Slice(out, func(a, b int) bool { return strings.ToLower(out[a].Label) < strings.ToLower(out[b].Label) })
	return out
}

// tagPicks is every tag: the ones a person made first, then those that follow a
// rule, each by name. There is a rule for every kind of update, and a picker
// that began with those would hide a person's own.
func tagPicks(tags []Tag) []pick {
	out := make([]pick, 0, len(tags))
	for _, t := range tags {
		c := pick{ID: t.Name, Label: t.Name}
		if t.Dynamic {
			c.Note = "dynamic"
		}
		out = append(out, c)
	}
	sort.Slice(out, func(a, b int) bool {
		if (out[a].Note == "") != (out[b].Note == "") {
			return out[a].Note == ""
		}
		return strings.ToLower(out[a].Label) < strings.ToLower(out[b].Label)
	})
	return out
}

// manualPicks is every tag a person puts on a device, by name.
func manualPicks(tags []Tag) []pick {
	var manual []Tag
	for _, t := range tags {
		if !t.Dynamic {
			manual = append(manual, t)
		}
	}
	return tagPicks(manual)
}

// answerPick answers a picker's script: the choices whose name holds ?q=,
// pickMost at a time from ?after= on, with where the next ones begin and
// how many there are. area is the one the list belongs to; the list is
// also for whoever may use a form that has such a picker, which is a
// person who makes jobs or makes API keys.
func answerPick(w http.ResponseWriter, r *http.Request, area string, all []pick) {
	if !can(r, area, levelRead) && !can(r, areaJobs, levelWrite) && !can(r, areaKeys, levelWrite) {
		http.Error(w, "Your role may not read this list.", http.StatusForbidden)
		return
	}
	found := matching(all, text.Clip(r.URL.Query().Get("q"), 200))
	from, _ := strconv.Atoi(r.URL.Query().Get("after"))
	if from < 0 || from > len(found) {
		from = len(found)
	}
	end := min(from+pickMost, len(found))
	next := ""
	if end < len(found) {
		next = strconv.Itoa(end)
	}
	items := found[from:end]
	if items == nil {
		items = []pick{}
	}
	w.Header().Set("Cache-Control", "no-store")
	reply(w, map[string]any{"items": items, "next": next, "total": len(found)})
}

// webPick serves what a picker's script asks for. Anybody signed in may
// ask; answerPick decides by the list.
func (p *Portal) webPick(mux *http.ServeMux) {
	p.webPeople(mux)
	p.webGoals(mux)
	p.webGroupRoles(mux)
	p.webDeviceList(mux)
	mux.HandleFunc("GET /pick/devices", p.signedIn(areaKey, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		answerPick(w, r, areaDevices, devicePicks(p.Devices()))
	}))
	mux.HandleFunc("GET /pick/tags", p.signedIn(areaKey, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		_, _, _, tags, _ := p.snapshot()
		answerPick(w, r, areaTags, tagPicks(tags))
	}))
	mux.HandleFunc("GET /pick/manual-tags", p.signedIn(areaKey, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		_, _, _, tags, _ := p.snapshot()
		answerPick(w, r, areaTags, manualPicks(tags))
	}))
}
