// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// Work on many devices at once, from the Devices page: the ones ticked, or
// every one the page's search and tag leave, whether the page shows it or
// not. Each button is what a device's own page can already do, done to
// many: a check for updates is one job for all of them, a job is the job
// form with them filled in, and a tag is put on or taken off.

// bulkMost is how many devices one such piece of work names one by one. A
// job holds the devices it names, so a job for more than this is aimed at
// a tag, which is a name however many devices carry it.
const bulkMost = 2000

// TagDevices puts a manual tag on devices or takes it off them, and says
// how many it changed. A device that already was as asked, or whose access
// has ended, is left alone.
func (p *Portal) TagDevices(who string, ids []string, name string, on bool) (int, error) {
	p.mu.Lock()
	defer p.done()
	if tag := p.tags[name]; tag == nil || tag.Dynamic {
		return 0, errors.New("there is no manual tag called " + strconv.Quote(text.Clip(name, 40)))
	}
	changed := 0
	for _, id := range ids {
		d := p.devices[id]
		if d == nil || d.Revoked || model.Has(d.ManualTags, name) == on {
			continue
		}
		if on {
			d.ManualTags = append(d.ManualTags[:len(d.ManualTags):len(d.ManualTags)], name)
			sort.Strings(d.ManualTags)
		} else {
			kept := make([]string, 0, len(d.ManualTags))
			for _, t := range d.ManualTags {
				if t != name {
					kept = append(kept, t)
				}
			}
			d.ManualTags = kept
		}
		if err := p.saveDevice(d); err != nil {
			return changed, err
		}
		changed++
	}
	if changed > 0 {
		if p.heldBy(name) != nil {
			if err := p.rehold(ids); err != nil {
				return changed, err
			}
		}
		if on {
			p.note(who, fmt.Sprintf("Put the tag %s on %s", name, text.Plural(changed, "device")))
		} else {
			p.note(who, fmt.Sprintf("Took the tag %s off %s", name, text.Plural(changed, "device")))
		}
	}
	return changed, nil
}

// webBulk serves the buttons of the Devices page. jobForm shows the job
// form with a job filled in.
func (p *Portal) webBulk(mux *http.ServeMux, jobForm func(r *http.Request, v view, j *Job, problem string) any) {
	mux.HandleFunc("POST /devices/do", p.signedIn(areaDevices, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		r.ParseForm()
		// Each button is its own permission, asked for before anything
		// else, so that a role without it learns nothing from the answer.
		do := r.PostFormValue("do")
		need := areaDevices
		switch do {
		case "plan":
			need = areaJobs
		case "tag-on", "tag-off":
			need = areaTags
		}
		if !can(r, need, levelWrite) {
			http.Error(w, lacking(roleOf(r), need, levelWrite), http.StatusForbidden)
			return
		}
		q, tag := strings.ToLower(strings.TrimSpace(text.Clip(r.PostFormValue("q"), 200))), text.Clip(r.PostFormValue("tag"), 40)
		every := r.PostFormValue("every") != ""
		of := text.Clip(r.PostFormValue("of"), 400)
		back := sheetLink("/", "q", q, "tag", tag, "of", of)
		// The devices: every one the search and the tag leave, or the ones
		// ticked. Either way only devices there are, whose access has not
		// ended, and each once.
		rows, _ := deviceRows(p.Devices(), time.Now())
		if every {
			rows = devicesMatching(rows, q, tag)
			if ids, _, ok := p.devicesOf(of); ok {
				rows = devicesAmong(rows, ids)
			}
		}
		ticked := map[string]bool{}
		for _, id := range r.PostForm["device"] {
			ticked[id] = true
		}
		var ids []string
		for _, row := range rows {
			if !row.Revoked && (every || ticked[row.ID]) {
				ids = append(ids, row.ID)
			}
		}
		if len(ids) == 0 {
			http.Error(w, "Tick at least one device first, or tick the box for all that match.", http.StatusBadRequest)
			return
		}
		// Every device a tag is on, and nothing else asked: the work is
		// aimed at the tag, however many devices that is.
		byTag := every && q == "" && tag != "" && (do == "check" || do == "plan")
		if len(ids) > bulkMost && !byTag {
			http.Error(w, fmt.Sprintf("That is %d devices, and this works on %d at a time. Narrow the search, or aim a job at a tag: a tag with a rule is on every device the rule fits, however many.", len(ids), bulkMost), http.StatusBadRequest)
			return
		}
		aim := func(j *Job) {
			if byTag {
				j.Tags = []string{tag}
			} else {
				j.Devices = ids
			}
		}
		whom := text.Plural(len(ids), "device")
		if byTag {
			whom = "every device tagged " + tag
		}
		switch do {
		case "check":
			j := &Job{Title: "Check " + whom + " for updates", When: "now", Reboot: "never", Enabled: true, Select: model.Selection{Mode: "none"}, Pre: []model.Action{{Kind: "refresh"}}}
			aim(j)
			if err := roleRefusesJob(roleOf(r), j); err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return
			}
			if err := p.SaveJob(actor(r), j); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			http.Redirect(w, r, "/jobs/"+j.ID, http.StatusSeeOther)
		case "plan":
			// Nothing is saved: the job form opens with the devices in it.
			j := &Job{Select: model.Selection{Mode: "security"}, When: "now", Reboot: "never"}
			aim(j)
			render(w, "jobform.html", jobForm(r, p.view(r, "", "", s), j, ""))
		case "tag-on", "tag-off":
			name := strings.ToLower(strings.TrimSpace(text.Clip(r.PostFormValue("name"), 40)))
			if name == "" {
				http.Error(w, "Say which tag.", http.StatusBadRequest)
				return
			}
			if _, err := p.TagDevices(actor(r), ids, name, do == "tag-on"); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			// Back to what the page showed; a tag just put on is seen on
			// its devices there.
			http.Redirect(w, r, back, http.StatusSeeOther)
		default:
			http.Error(w, "That is not something this page does.", http.StatusBadRequest)
		}
	}))
}
