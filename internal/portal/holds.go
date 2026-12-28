// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"errors"
	"fmt"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// The Held page: names of updates that are never to be installed, on every
// device, on the devices with one tag, or on one device, whatever job,
// policy or button asks.
//
// A held update is marked in the device's list as one that cannot be
// installed, with why. Everything that counts, chooses or shows updates
// goes by that already. The agent scans anew before it installs, so the
// names go with every piece of work it is handed as well.

const (
	// holdsMost is how many holds a portal has.
	holdsMost = 200
)

// holdsOn is the holds for a device as it is after a report. Callers hold
// the lock.
func (p *Portal) holdsOn(d *Device, r *model.Report) []model.Hold {
	if len(p.Holds) == 0 {
		return nil
	}
	with := *d
	with.Report = r
	tags := p.effective(&with)
	var out []model.Hold
	for _, h := range p.Holds {
		if h.Covers(d.ID, tags) {
			if h.LimitDevice != "" {
				h.LimitOn = "a device that is here no more"
				if of := p.devices[h.LimitDevice]; of != nil {
					h.LimitOn = of.Name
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
func markHeld(updates []model.Update, holds []model.Hold) bool {
	changed := false
	for i := range updates {
		u := &updates[i]
		if u.Unfinished {
			continue
		}
		was := u.Blocked
		if strings.HasPrefix(u.Blocked, model.HeldMark) {
			u.Blocked = heldBecause(u, holds)
		} else if u.Blocked == "" {
			u.Blocked = heldBecause(u, holds)
		}
		changed = changed || u.Blocked != was
	}
	return changed
}

// heldBecause is why an update is held, or nothing.
func heldBecause(u *model.Update, holds []model.Hold) string {
	for _, h := range holds {
		if why := h.Says(u.Name, u.Target); why != "" {
			return text.ClipWords(why, updates.BlockedMost)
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

// withHolds is a piece of work as it is handed out: every step that
// installs is told what is held on its device. Callers hold the lock.
func (p *Portal) withHolds(t model.Task) model.Task {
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
			held := s.Holding(holds)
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
func (p *Portal) SaveHold(who string, h model.Hold) error {
	h.Pattern, h.Tag, h.Why = strings.TrimSpace(h.Pattern), strings.TrimSpace(h.Tag), text.Clip(strings.Join(strings.Fields(h.Why), " "), model.HeldLong)
	switch _, err := path.Match(h.Pattern, "x"); {
	case h.Pattern == "":
		return errors.New("Give the name to hold, or a pattern for names.")
	case len(h.Pattern) > model.HeldLong:
		return fmt.Errorf("A name to hold is at most %d characters.", model.HeldLong)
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
		return errors.New("Choose the device that has " + strconv.Quote(text.Clip(h.LimitName, model.HeldLong)) + ".")
	case len(h.LimitName) > model.HeldLong:
		return fmt.Errorf("A name to hold is at most %d characters.", model.HeldLong)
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
		var in *model.Inside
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
func (p *Portal) heldBy(tag string) *model.Hold {
	for i := range p.Holds {
		if p.Holds[i].Tag == tag {
			return &p.Holds[i]
		}
	}
	return nil
}

// holdRow is one hold as the page shows it.
type holdRow struct {
	model.Hold
	Where string
	// LimitOn is the device a limit is read on, by name.
	LimitOn string
	// On is on how many devices it is, and Holding on how many of them it
	// keeps something back at the moment.
	On, Holding int
}

// DueNow says whether the day to look at the hold again has come.
func (h holdRow) DueNow() bool { return !h.Review.IsZero() && !time.Now().Before(h.Review) }

func (p *Portal) webHolds(mux *http.ServeMux) {
	show := func(w http.ResponseWriter, r *http.Request, s *session, typed model.Hold, problem string, status int) {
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
					if !rows[i].Covers(d.ID, d.Tags) {
						continue
					}
					rows[i].On++
					if d.Report != nil && slices.ContainsFunc(d.Report.Updates, func(u model.Update) bool {
						return strings.HasPrefix(u.Blocked, model.HeldMark) && rows[i].Says(u.Name, u.Target) != ""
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
			Typed   model.Hold
			Problem string
			Tags    []pick
			Devices []Device
			Most    int
		}{p.view(r, "Held", "holds", s), rows, typed, problem, tagPicks(tags), picks, holdsMost})
	}
	mux.HandleFunc("GET /held", p.signedIn(areaDevices, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		show(w, r, s, model.Hold{Pattern: text.Clip(r.URL.Query().Get("name"), model.HeldLong), Device: r.URL.Query().Get("device")}, "", 0)
	}))
	mux.HandleFunc("POST /settings/held", p.signedIn(areaSettings, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		h := model.Hold{Pattern: r.PostFormValue("pattern"), Tag: r.PostFormValue("tag"), Device: r.PostFormValue("device"), Why: r.PostFormValue("why"),
			LimitName: r.PostFormValue("limit_name"), LimitDevice: r.PostFormValue("limit_device")}
		var err error
		if h.Review, err = reviewDay(r.PostFormValue("review")); err == nil {
			err = p.SaveHold(actor(r), h)
		}
		if err != nil {
			show(w, r, s, h, err.Error(), http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/held", http.StatusSeeOther)
	}))
	mux.HandleFunc("POST /settings/held/{id}/change", p.signedIn(areaSettings, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		review, err := reviewDay(r.PostFormValue("review"))
		if err == nil {
			err = p.ChangeHold(actor(r), r.PathValue("id"), r.PostFormValue("why"), review)
		}
		switch {
		case errors.Is(err, errDenied):
			http.Error(w, "There is no such hold.", http.StatusNotFound)
		case err != nil:
			show(w, r, s, model.Hold{}, err.Error(), http.StatusBadRequest)
		default:
			http.Redirect(w, r, "/held", http.StatusSeeOther)
		}
	}))
	mux.HandleFunc("POST /settings/held/{id}/delete", p.signedIn(areaSettings, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		if err := p.DeleteHold(actor(r), r.PathValue("id")); err != nil {
			http.Error(w, "There is no such hold.", http.StatusNotFound)
			return
		}
		http.Redirect(w, r, "/held", http.StatusSeeOther)
	}))
}

// reviewDay reads the day a hold is to be looked at again; nothing is never.
func reviewDay(typed string) (time.Time, error) {
	if typed = strings.TrimSpace(typed); typed == "" {
		return time.Time{}, nil
	}
	day, err := time.Parse("2006-01-02", typed)
	if err != nil {
		return time.Time{}, errors.New("The day to look at it again is written like 2026-12-31.")
	}
	return day, nil
}

// dayOf is a day as reviewDay reads it.
func dayOf(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format("2006-01-02")
}

// holdsDue counts the holds whose day to be looked at again has come.
// Callers hold the lock.
func (p *Portal) holdsDue(now time.Time) int {
	n := 0
	for _, h := range p.Holds {
		if !h.Review.IsZero() && !now.Before(h.Review) {
			n++
		}
	}
	return n
}

// ChangeHold says anew why something is held and when to look at it again.
func (p *Portal) ChangeHold(who, id, why string, review time.Time) error {
	p.mu.Lock()
	defer p.done()
	at := slices.IndexFunc(p.Holds, func(h model.Hold) bool { return h.ID == id })
	if at < 0 {
		return errDenied
	}
	all := slices.Clone(p.Holds)
	all[at].Why, all[at].Review = text.Clip(strings.Join(strings.Fields(why), " "), model.HeldLong), review
	p.Holds = all
	p.note(who, "Changed why, or until when, updates named "+strconv.Quote(all[at].Pattern)+" are held")
	return p.save()
}
