// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

// A device list from a file: names, and the tags each is to carry, as CSV.
//
//	name,tags
//	web-01,web site:berlin
//	db-01,database,site:berlin
//
// Every field after the name is a tag, or several separated by spaces or
// semicolons. A device that is there already gets its tags at once. A name
// that is not is kept with each of its tags, and the device gets them when
// it enrolls under that name. Nothing is taken off a device by a list.

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

const (
	// listMostBytes and listMostLines are how large a list may be.
	listMostBytes = 4 << 20
	listMostLines = 100_000
	// listShown is how many changes a page shows before it is applied.
	listShown = 500
)

// listRow is one device of a list.
type listRow struct {
	Line int
	Name string
	Tags []string
}

// readDeviceList reads a list, and says of each line that could not be read
// what is wrong with it, by its number.
func readDeviceList(data []byte) (rows []listRow, problems []string, err error) {
	if len(data) > listMostBytes {
		return nil, nil, fmt.Errorf("the file is larger than %d MB: split it into several", listMostBytes>>20)
	}
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte("\ufeff"))))
	r.FieldsPerRecord, r.TrimLeadingSpace = -1, true
	seen := map[string]int{}
	for read := 0; ; read++ {
		record, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if read >= listMostLines {
			return nil, nil, fmt.Errorf("the file has more than %d lines: split it into several", listMostLines)
		}
		if err != nil {
			var bad *csv.ParseError
			if !errors.As(err, &bad) {
				return nil, nil, errors.New("the file could not be read")
			}
			problems = append(problems, fmt.Sprintf("line %d: this is not CSV: %v", bad.StartLine, bad.Err))
			continue
		}
		line, _ := r.FieldPos(0)
		name := strings.TrimSpace(record[0])
		if read == 0 && strings.EqualFold(name, "name") {
			continue
		}
		var tags []string
		problem := ""
		for _, field := range record[1:] {
			for _, tag := range strings.FieldsFunc(strings.ToLower(field), func(c rune) bool { return c == ' ' || c == ';' || c == '\t' }) {
				if !model.ValidTag(tag) {
					problem = fmt.Sprintf("%q cannot be a tag's name: %s", text.Clip(tag, 60), model.TagNameWords)
				} else if !slices.Contains(tags, tag) {
					tags = append(tags, tag)
				}
			}
		}
		key := strings.ToLower(name)
		switch {
		case problem != "":
		case name == "":
			problem = "it names no device"
		case len(name) > 255 || pgText(name) != name || strings.ContainsFunc(name, func(c rune) bool { return c < ' ' }):
			problem = "the device's name is too long, or holds characters a name cannot have"
		case len(tags) == 0:
			problem = "it names no tag for " + text.Clip(name, 60)
		case seen[key] > 0:
			problem = fmt.Sprintf("%s is on line %d already", text.Clip(name, 60), seen[key])
		}
		if problem != "" {
			problems = append(problems, fmt.Sprintf("line %d: %s", line, problem))
			continue
		}
		seen[key] = line
		rows = append(rows, listRow{line, name, tags})
	}
	return rows, problems, nil
}

// listChange is what a list would change for one name.
type listChange struct {
	Name string   `json:"name"`
	Tags []string `json:"tags"`
	// Enrolled says there is a device of that name, which gets the tags at
	// once; else they wait for it to enroll.
	Enrolled bool `json:"enrolled"`
}

// listPlan is what a list would do.
type listPlan struct {
	Changes []listChange `json:"changes"`
	NewTags []string     `json:"new_tags"`
	// Same is how many lines change nothing.
	Same     int      `json:"unchanged"`
	Problems []string `json:"problems"`
	Applied  bool     `json:"applied"`
}

// planLocked says what a list would change. Callers hold the lock.
func (p *Portal) planLocked(rows []listRow) listPlan {
	plan := listPlan{Changes: []listChange{}, NewTags: []string{}, Problems: []string{}}
	named := map[string][]*Device{}
	for _, d := range p.devices {
		if !d.Revoked {
			named[strings.ToLower(d.Name)] = append(named[strings.ToLower(d.Name)], d)
		}
	}
	fresh := map[string]bool{}
	for _, row := range rows {
		key := strings.ToLower(row.Name)
		var add []string
		for _, name := range row.Tags {
			tag := p.tags[name]
			switch {
			case tag != nil && tag.Dynamic:
				plan.Problems = append(plan.Problems, fmt.Sprintf("line %d: the tag %s is put on by a rule, so a list cannot put it on", row.Line, name))
				continue
			case tag == nil:
				fresh[name] = true
			}
			missing := false
			if devices := named[key]; len(devices) > 0 {
				for _, d := range devices {
					missing = missing || !model.Has(d.ManualTags, name)
				}
			} else {
				missing = tag == nil || !waitsFor(tag, key)
			}
			if missing {
				add = append(add, name)
			}
		}
		if len(add) == 0 {
			plan.Same++
			continue
		}
		plan.Changes = append(plan.Changes, listChange{row.Name, add, len(named[key]) > 0})
	}
	plan.NewTags = append(plan.NewTags, slices.Sorted(maps.Keys(fresh))...)
	return plan
}

// waitsFor says whether a tag waits for a device of this name, in lower
// case, to enroll.
func waitsFor(t *Tag, name string) bool {
	_, there := slices.BinarySearch(t.Expected, name)
	return there
}

// DeviceList looks over a list and, when apply is so, does what it says.
func (p *Portal) DeviceList(who string, data []byte, apply bool) (listPlan, error) {
	rows, problems, err := readDeviceList(data)
	if err != nil {
		return listPlan{}, err
	}
	p.mu.Lock()
	plan := p.planLocked(rows)
	p.done()
	plan.Problems = append(problems, plan.Problems...)
	if !apply {
		return plan, nil
	}
	for _, name := range plan.NewTags {
		if err := p.SaveTag(who, Tag{Name: name}); err != nil {
			return plan, err
		}
	}
	waiting, on := map[string][]string{}, map[string][]string{}
	for _, c := range plan.Changes {
		for _, tag := range c.Tags {
			if c.Enrolled {
				on[tag] = append(on[tag], strings.ToLower(c.Name))
			} else {
				waiting[tag] = append(waiting[tag], strings.ToLower(c.Name))
			}
		}
	}
	if err := p.expect(who, waiting); err != nil {
		return plan, err
	}
	p.mu.Lock()
	ids := map[string][]string{}
	for id, d := range p.devices {
		ids[strings.ToLower(d.Name)] = append(ids[strings.ToLower(d.Name)], id)
	}
	p.done()
	for _, tag := range slices.Sorted(maps.Keys(on)) {
		var these []string
		for _, name := range on[tag] {
			these = append(these, ids[name]...)
		}
		if _, err := p.TagDevices(who, these, tag, true); err != nil {
			return plan, err
		}
	}
	plan.Applied = true
	return plan, nil
}

// expect adds names to what tags wait for.
func (p *Portal) expect(who string, waiting map[string][]string) error {
	p.mu.Lock()
	defer p.done()
	names := map[string]bool{}
	for _, tag := range slices.Sorted(maps.Keys(waiting)) {
		was := p.tags[tag]
		if was == nil || was.Dynamic {
			continue
		}
		t := *was
		t.Expected = slices.Compact(slices.Sorted(slices.Values(slices.Concat(was.Expected, waiting[tag]))))
		p.tags[tag] = &t
		for _, name := range waiting[tag] {
			names[name] = true
		}
		if err := p.put("tags", tag, &t); err != nil {
			return err
		}
	}
	if len(names) > 0 {
		p.note(who, "Set tags that "+text.Plural(len(names), "device")+" will get on enrolling")
	}
	return nil
}

// expectedOn are the tags that wait for a device of this name. Callers hold
// the lock.
func (p *Portal) expectedOn(name string) []string {
	name = strings.ToLower(name)
	var out []string
	for tag, t := range p.tags {
		if !t.Dynamic && waitsFor(t, name) {
			out = append(out, tag)
		}
	}
	slices.Sort(out)
	return out
}

// ExpectedDevice is a name from a list that no device has yet.
type ExpectedDevice struct {
	Name string   `json:"name"`
	Tags []string `json:"tags"`
}

// Expected is every name a tag waits for that no device has, in order.
func (p *Portal) Expected() []ExpectedDevice {
	p.mu.Lock()
	defer p.done()
	there := map[string]bool{}
	for _, d := range p.devices {
		if !d.Revoked {
			there[strings.ToLower(d.Name)] = true
		}
	}
	tags := map[string][]string{}
	for _, tag := range slices.Sorted(maps.Keys(p.tags)) {
		for _, name := range p.tags[tag].Expected {
			if !there[name] {
				tags[name] = append(tags[name], tag)
			}
		}
	}
	out := make([]ExpectedDevice, 0, len(tags))
	for _, name := range slices.Sorted(maps.Keys(tags)) {
		out = append(out, ExpectedDevice{name, tags[name]})
	}
	return out
}

// Forget takes a name out of what every tag waits for.
func (p *Portal) Forget(who, name string) error {
	name = strings.ToLower(strings.TrimSpace(name))
	p.mu.Lock()
	defer p.done()
	found := false
	for tag, was := range p.tags {
		at, there := slices.BinarySearch(was.Expected, name)
		if !there {
			continue
		}
		t := *was
		t.Expected = slices.Delete(slices.Clone(was.Expected), at, at+1)
		p.tags[tag] = &t
		found = true
		if err := p.put("tags", tag, &t); err != nil {
			return err
		}
	}
	if !found {
		return errDenied
	}
	p.note(who, "Forgot the tags waiting for "+text.Clip(name, 60))
	return nil
}

// webDeviceList serves the page a list is uploaded on.
func (p *Portal) webDeviceList(mux *http.ServeMux) {
	show := func(w http.ResponseWriter, r *http.Request, s *session, plan *listPlan, data, problem string, status int) {
		waiting := p.Expected()
		shown, turned := turn(waiting, listMost, r)
		var changes []listChange
		more := 0
		if plan != nil {
			changes = plan.Changes
			if len(changes) > listShown {
				changes, more = changes[:listShown], len(changes)-listShown
			}
		}
		if status != http.StatusOK {
			w.WriteHeader(status)
		}
		render(w, "devicelist.html", struct {
			view
			Plan    *listPlan
			Changes []listChange
			More    int
			Data    string
			Problem string
			Waiting []ExpectedDevice
			Count   int
			Turn    turning
		}{p.view(r, "Device list", "tags", s), plan, changes, more, data, problem, shown, len(waiting), turned})
	}
	mux.HandleFunc("GET /tags/from-file", p.signedIn(areaTags, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		show(w, r, s, nil, "", "", http.StatusOK)
	}))
	mux.HandleFunc("POST /tags/from-file", p.signedIn(areaTags, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		data := []byte(r.PostFormValue("list"))
		if f, _, err := r.FormFile("file"); err == nil {
			defer f.Close()
			if data, err = io.ReadAll(io.LimitReader(f, listMostBytes+1)); err != nil {
				show(w, r, s, nil, "", "The file could not be read.", http.StatusBadRequest)
				return
			}
		}
		if len(bytes.TrimSpace(data)) == 0 {
			show(w, r, s, nil, "", "Choose a file to read.", http.StatusBadRequest)
			return
		}
		plan, err := p.DeviceList(actor(r), data, r.PostFormValue("apply") != "")
		if err != nil {
			show(w, r, s, nil, "", capital(err.Error())+".", http.StatusBadRequest)
			return
		}
		show(w, r, s, &plan, string(data), "", http.StatusOK)
	}))
	mux.HandleFunc("POST /tags/from-file/forget", p.signedIn(areaTags, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		if err := p.Forget(actor(r), r.PostFormValue("name")); err != nil {
			http.Error(w, "No tag waits for a device of that name.", http.StatusNotFound)
			return
		}
		http.Redirect(w, r, "/tags/from-file", http.StatusSeeOther)
	}))
}

// apiDeviceList serves device lists to the API.
func (p *Portal) apiDeviceList(handle func(pattern, area, level string, h func(r *http.Request, v apiView) (any, int, error))) {
	handle("GET /api/v2/expected-devices", areaTags, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		if no := v.fleetWide("a list of devices is kept for the whole fleet"); no != nil {
			return nil, 0, no
		}
		return paged(r, p.Expected())
	})
	handle("POST /api/v2/tags/from-file", areaTags, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := v.fleetWide("a list of devices is applied to the whole fleet"); no != nil {
			return nil, 0, no
		}
		var in struct {
			CSV   string `json:"csv"`
			Apply bool   `json:"apply"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.CSV == "" {
			return nil, 0, errors.New(`send a JSON object, such as {"csv": "web-01,web\n", "apply": false}`)
		}
		plan, err := p.DeviceList(actor(r), []byte(in.CSV), in.Apply)
		if err != nil {
			return nil, 0, err
		}
		return plan, 0, nil
	})
	handle("DELETE /api/v2/expected-devices/{name}", areaTags, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := v.fleetWide("a list of devices is kept for the whole fleet"); no != nil {
			return nil, 0, no
		}
		if err := p.Forget(actor(r), r.PathValue("name")); err != nil {
			return nil, http.StatusNotFound, errors.New("no tag waits for a device of that name")
		}
		return map[string]string{"name": r.PathValue("name"), "did": "delete"}, 0, nil
	})
}
