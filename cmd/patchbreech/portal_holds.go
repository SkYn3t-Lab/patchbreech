// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"errors"
	"fmt"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// The Held page: names of updates that are never to be installed, on every
// device, on the devices with one tag, or on one device, whatever job,
// policy or button asks.
//
// A held update is marked in the device's list as one that cannot be
// installed, with why. Everything that counts, chooses or shows updates
// goes by that already. The agent scans anew before it installs, so the
// names go with every piece of work it is handed as well.

// Hold is one name, or a pattern for names, and where it is held.
type Hold struct {
	ID      string    `json:"id"`
	Pattern string    `json:"pattern"`
	Tag     string    `json:"tag,omitempty"`
	Device  string    `json:"device,omitempty"` // by its ID
	Why     string    `json:"why,omitempty"`
	By      string    `json:"by"`
	Made    time.Time `json:"made"`
	// With LimitDevice it is a limit (portal_limits.go): it holds only what
	// is newer than LimitName is on that device, which was at LimitVersion
	// when it last reported. limitOn is that device's name.
	LimitName    string `json:"limit_name,omitempty"`
	LimitDevice  string `json:"limit_device,omitempty"`
	LimitVersion string `json:"limit_version,omitempty"`
	limitOn      string
}

// limit is a hold that is a limit, as an agent is told it. The names are
// cut so that the reason fits into what a portal keeps of one.
func (h Hold) limit() Limit {
	return Limit{Pattern: h.Pattern, Max: text.Clip(h.LimitVersion, 30), Of: clipWords(h.LimitName, 60) + " on " + clipWords(h.limitOn, 40)}
}

const (
	// holdsMost is how many holds a portal has.
	holdsMost = 200
	// heldLong is how long a held name, and the word on why, may be: both
	// have to fit into what a portal keeps of why an update is held back.
	heldLong = 100
	// heldMark begins why a held update is not installed, and tells the
	// portal's own mark from what an agent says of an update.
	heldMark = "held on this portal"
)

func (h Hold) matches(name string) bool {
	ok, _ := path.Match(strings.ToLower(h.Pattern), strings.ToLower(name))
	return ok
}

// says is why an update is held, in words, or nothing when it is not.
func (h Hold) says(name, target string) string {
	if !h.matches(name) {
		return ""
	}
	s := heldMark + ": its name matches " + h.Pattern
	if h.LimitDevice != "" {
		over := h.limit().over(name, target)
		if over == "" {
			return ""
		}
		return heldMark + ": " + over
	}
	if h.Why != "" {
		s += " (" + h.Why + ")"
	}
	return s
}

// on reports whether a hold is for a device with these tags.
func (h Hold) on(d *Device, tags []string) bool {
	switch {
	case h.LimitDevice == d.ID && h.matches(h.LimitName):
		return false // it would wait for itself
	case h.Device != "":
		return h.Device == d.ID
	case h.Tag != "":
		return slices.Contains(tags, h.Tag)
	}
	return true
}

// holdsOn is the holds for a device as it is after a report. Callers hold
// the lock.
func (p *Portal) holdsOn(d *Device, r *Report) []Hold {
	if len(p.Holds) == 0 {
		return nil
	}
	with := *d
	with.Report = r
	tags := p.effective(&with)
	var out []Hold
	for _, h := range p.Holds {
		if h.on(d, tags) {
			if h.LimitDevice != "" {
				h.limitOn = "a device that is here no more"
				if of := p.devices[h.LimitDevice]; of != nil {
					h.limitOn = of.Name
				}
			}
			out = append(out, h)
		}
	}
	return out
}

// markHeld marks the updates that are held, and takes the mark off those
// that are no more. What an agent says of an update stays. It reports
// whether it changed anything.
func markHeld(updates []Update, holds []Hold) bool {
	changed := false
	for i := range updates {
		u := &updates[i]
		if u.Unfinished {
			continue
		}
		was := u.Blocked
		if strings.HasPrefix(u.Blocked, heldMark) {
			u.Blocked = heldBecause(u, holds)
		} else if u.Blocked == "" {
			u.Blocked = heldBecause(u, holds)
		}
		changed = changed || u.Blocked != was
	}
	return changed
}

// heldBecause is why an update is held, or nothing.
func heldBecause(u *Update, holds []Hold) string {
	for _, h := range holds {
		if why := h.says(u.Name, u.Target); why != "" {
			return clipWords(why, blockedMost)
		}
	}
	return ""
}

// rehold goes over the lists of some devices again after a change to the
// holds or to their tags. Callers hold the lock.
func (p *Portal) rehold(ids []string) error {
	for at := 0; at < len(ids); at += eachReads {
		some := ids[at:min(at+eachReads, len(ids))]
		var stored []string
		for _, id := range some {
			if d := p.devices[id]; d != nil && d.Report != nil && d.Report.Listless {
				stored = append(stored, id)
			}
		}
		lists, _, err := p.store.pendingOfMany(stored)
		if err != nil {
			return p.wrote(err)
		}
		for _, id := range some {
			d := p.devices[id]
			if d == nil || d.Report == nil {
				continue
			}
			// The report is replaced and never changed: a reader may still
			// hold the old one.
			r := *d.Report
			r.Updates = slices.Clone(r.Updates)
			if r.Listless {
				r.Updates, r.Listless = slices.Clone(lists[id]), false
			}
			if !markHeld(r.Updates, p.holdsOn(d, &r)) {
				continue
			}
			p.newList(d, &r)
			d.Report = &r
			if !r.Listless {
				d.remember(d.LastSeen)
			}
			if err := p.saveDevice(d); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *Portal) everyDevice() []string {
	ids := make([]string, 0, len(p.devices))
	for id := range p.devices {
		ids = append(ids, id)
	}
	return ids
}

// holding is a selection that leaves these names, however it chooses. An
// agent that does not know of holds leaves them as names a policy never
// installs, and one that does not know of those either does not recognize
// the mode and installs nothing.
func (s Selection) holding(holds []Hold) Selection {
	if len(holds) == 0 {
		return s
	}
	s.Exclude = slices.Clone(s.Exclude)
	for _, h := range holds {
		if h.LimitDevice != "" {
			s.Limits = append(s.Limits, h.limit())
			continue
		}
		s.Held = append(s.Held, h.Pattern)
		s.Exclude = append(s.Exclude, h.Pattern)
	}
	if !strings.Contains(s.Mode, "+") {
		s = s.wire()
	}
	if len(s.Limits) > 0 {
		// An agent that does not know of limits takes this for a narrowing
		// it does not know, and installs nothing.
		s.Mode += limitedMode
	}
	return s
}

// withHolds is a piece of work as it is handed out: every step that
// installs is told what is held on its device. Callers hold the lock.
func (p *Portal) withHolds(t Task) Task {
	d := p.devices[t.DeviceID]
	if d == nil {
		return t
	}
	holds := p.holdsOn(d, d.Report)
	if len(holds) == 0 {
		return t
	}
	t.Steps = slices.Clone(t.Steps)
	for i := range t.Steps {
		if s := t.Steps[i].Select; s != nil {
			held := s.holding(holds)
			t.Steps[i].Select = &held
		}
	}
	return t
}

// goesByPending reports whether a tag comes and goes with what is pending
// on a device. A hold changes what is, so it cannot go by such a tag.
func (t Tag) goesByPending() bool {
	return t.Dynamic && (t.Rule.Security || t.Rule.Pending || t.Rule.Clean || t.Rule.Impact != "")
}

// SaveHold keeps a new hold and marks what it holds at once.
func (p *Portal) SaveHold(who string, h Hold) error {
	h.Pattern, h.Tag, h.Why = strings.TrimSpace(h.Pattern), strings.TrimSpace(h.Tag), text.Clip(strings.Join(strings.Fields(h.Why), " "), heldLong)
	switch _, err := path.Match(h.Pattern, "x"); {
	case h.Pattern == "":
		return errors.New("Give the name to hold, or a pattern for names.")
	case len(h.Pattern) > heldLong:
		return fmt.Errorf("A name to hold is at most %d characters.", heldLong)
	case err != nil:
		return errors.New("The name " + strconv.Quote(h.Pattern) + " is not a pattern that can be read.")
	case h.Tag != "" && h.Device != "":
		return errors.New("Choose a tag or a device, not both.")
	}
	h.LimitName, h.LimitVersion = strings.TrimSpace(h.LimitName), ""
	switch {
	case h.LimitName == "" && h.LimitDevice != "":
		return errors.New("Give the name of what is on that device, which the update must not be newer than.")
	case h.LimitName != "" && h.LimitDevice == "":
		return errors.New("Choose the device that has " + strconv.Quote(text.Clip(h.LimitName, heldLong)) + ".")
	case len(h.LimitName) > heldLong:
		return fmt.Errorf("A name to hold is at most %d characters.", heldLong)
	}
	if h.LimitDevice != "" {
		// Read before the lock is taken: the list is in the database.
		own := p.softwareOf(h.LimitDevice)
		p.mu.Lock()
		d := p.devices[h.LimitDevice]
		if d == nil || d.Revoked {
			p.done()
			return errors.New("There is no such device.")
		}
		var in *Inside
		if d.Report != nil {
			in = d.Report.Inside
		}
		on := d.Name
		p.done()
		if h.LimitVersion = text.Clip(versionThere(h.LimitName, own, in), 255); h.LimitVersion == "" {
			return errors.New(on + " reports nothing called " + strconv.Quote(h.LimitName) + " that has a version: no package of its own, none in its containers, and no container.")
		}
	}
	p.mu.Lock()
	defer p.done()
	if len(p.Holds) >= holdsMost {
		return fmt.Errorf("A portal has %d holds. Delete one first.", holdsMost)
	}
	where := "every device"
	if h.Tag != "" {
		tag := p.tags[h.Tag]
		if tag == nil {
			return errors.New("There is no tag called " + strconv.Quote(h.Tag) + ".")
		}
		if tag.goesByPending() {
			return errors.New("The tag " + h.Tag + " is on a device because of what is pending there, which a hold changes. Choose another tag.")
		}
		where = "the devices tagged " + h.Tag
	}
	if h.Device != "" {
		d := p.devices[h.Device]
		if d == nil || d.Revoked {
			return errors.New("There is no such device.")
		}
		where = d.Name
	}
	for _, have := range p.Holds {
		if strings.EqualFold(have.Pattern, h.Pattern) && have.Tag == h.Tag && have.Device == h.Device &&
			strings.EqualFold(have.LimitName, h.LimitName) && have.LimitDevice == h.LimitDevice {
			return errors.New("That is held there already.")
		}
	}
	h.ID, h.By, h.Made = newSecret(6), who, time.Now()
	p.Holds = append(p.Holds[:len(p.Holds):len(p.Holds)], h)
	what := "Held updates named " + strconv.Quote(h.Pattern) + " on " + where
	if h.LimitDevice != "" {
		what += " to the version of " + h.LimitName + " on " + p.devices[h.LimitDevice].Name
	}
	p.note(who, what)
	if err := p.save(); err != nil {
		return err
	}
	return p.rehold(p.everyDevice())
}

// DeleteHold lets go of what a hold held.
func (p *Portal) DeleteHold(who, id string) error {
	p.mu.Lock()
	defer p.done()
	for i, h := range p.Holds {
		if h.ID != id {
			continue
		}
		p.Holds = slices.Concat(p.Holds[:i], p.Holds[i+1:])
		p.note(who, "Let go of updates named "+strconv.Quote(h.Pattern))
		if err := p.save(); err != nil {
			return err
		}
		return p.rehold(p.everyDevice())
	}
	return errDenied
}

// heldBy is the first hold that goes by a tag, or nothing. A tag that a
// hold needs is not deleted: what is held would be let go without a word.
// Callers hold the lock.
func (p *Portal) heldBy(tag string) *Hold {
	for i := range p.Holds {
		if p.Holds[i].Tag == tag {
			return &p.Holds[i]
		}
	}
	return nil
}

// holdRow is one hold as the page shows it.
type holdRow struct {
	Hold
	Where string
	// LimitOn is the device a limit is read on, by name.
	LimitOn string
	// On is on how many devices it is, and Holding on how many of them it
	// keeps something back at the moment.
	On, Holding int
}

func (p *Portal) webHolds(mux *http.ServeMux) {
	show := func(w http.ResponseWriter, r *http.Request, s *session, typed Hold, problem string, status int) {
		devices := p.Devices()
		p.mu.Lock()
		holds := slices.Clone(p.Holds)
		p.done()
		rows := make([]holdRow, len(holds))
		names := map[string]string{}
		var picks []Device
		for _, d := range devices {
			names[d.ID] = d.Name
			if !d.Revoked {
				picks = append(picks, d)
			}
		}
		for i, h := range holds {
			rows[i] = holdRow{Hold: h, Where: "every device", LimitOn: names[h.LimitDevice]}
			switch {
			case h.Tag != "":
				rows[i].Where = "devices tagged " + h.Tag
			case h.Device != "" && names[h.Device] == "":
				rows[i].Where = "a device that is here no more"
			case h.Device != "":
				rows[i].Where = names[h.Device]
			}
		}
		if len(holds) > 0 {
			p.each(devices, func(d *Device) {
				if d.Revoked {
					return
				}
				for i := range rows {
					if !rows[i].on(d, d.Tags) {
						continue
					}
					rows[i].On++
					if d.Report != nil && slices.ContainsFunc(d.Report.Updates, func(u Update) bool {
						return strings.HasPrefix(u.Blocked, heldMark) && rows[i].says(u.Name, u.Target) != ""
					}) {
						rows[i].Holding++
					}
				}
			})
		}
		_, _, _, tags, _ := p.snapshot()
		tags = slices.DeleteFunc(slices.Clone(tags), func(t Tag) bool { return t.goesByPending() })
		if status != 0 {
			w.WriteHeader(status)
		}
		render(w, "holds.html", struct {
			view
			Rows    []holdRow
			Typed   Hold
			Problem string
			Tags    []pick
			Devices []Device
			Most    int
		}{p.view(r, "Held", "holds", s), rows, typed, problem, tagPicks(tags), picks, holdsMost})
	}
	mux.HandleFunc("GET /held", p.signedIn(areaDevices, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		show(w, r, s, Hold{Pattern: text.Clip(r.URL.Query().Get("name"), heldLong), Device: r.URL.Query().Get("device")}, "", 0)
	}))
	mux.HandleFunc("POST /settings/held", p.signedIn(areaSettings, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		h := Hold{Pattern: r.PostFormValue("pattern"), Tag: r.PostFormValue("tag"), Device: r.PostFormValue("device"), Why: r.PostFormValue("why"),
			LimitName: r.PostFormValue("limit_name"), LimitDevice: r.PostFormValue("limit_device")}
		if err := p.SaveHold(actor(r), h); err != nil {
			show(w, r, s, h, err.Error(), http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/held", http.StatusSeeOther)
	}))
	mux.HandleFunc("POST /settings/held/{id}/delete", p.signedIn(areaSettings, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		if err := p.DeleteHold(actor(r), r.PathValue("id")); err != nil {
			http.Error(w, "There is no such hold.", http.StatusNotFound)
			return
		}
		http.Redirect(w, r, "/held", http.StatusSeeOther)
	}))
}
