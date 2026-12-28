// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// jobRow is a job as the pages show it.
type jobRow struct {
	Job
	Targets, Schedule, What, Last, Next string
	Counts                              map[string]int
	Total                               int
}

// askedLate is longer than a device that is only waiting for work leaves
// between two askings: an agent asks every half minute unless it was
// started with another pause, and not at all while it scans.
const askedLate = 2 * time.Minute

type taskRow struct {
	model.Task
	Device, When, Took string
	// Behind is the job the device is busy with, when this run is waiting
	// its turn behind it.
	Behind string
	// Asked is when the device last asked for work, in words, for a run
	// that waits to be collected: empty when it never has. AskedLate says
	// that was longer ago than a device that is only waiting leaves it.
	Asked     string
	AskedLate bool
}

type tagRow struct {
	Tag
	Rule string
	// On is how many devices carry the tag.
	On int
}

type patchRow struct {
	// Fixes are the published vulnerabilities it fixes.
	Fixes                  []string
	Provider, Name, Target string
	Security               bool
	// Impact is what installing it takes, worked out from the first device
	// found to need it.
	Impact model.Impact
	// Tick says the row's box starts ticked.
	Tick bool
	// Needed is how many devices need it.
	Needed int
}

func when(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return text.Ago(time.Since(t))
}

func describeJob(j Job, scripts map[string]string, names map[string]string) jobRow {
	row := jobRow{Job: j, Counts: map[string]int{}}
	var to []string
	for _, id := range j.Devices {
		if n := names[id]; n != "" {
			to = append(to, n)
		}
	}
	if len(j.Tags) > 0 {
		join := " or "
		if j.TagsAll {
			join = " and "
		}
		to = append(to, "tagged "+strings.Join(j.Tags, join))
	}
	row.Targets = strings.Join(to, ", ")
	if len(j.ExcludeTags) > 0 {
		row.Targets += ", except tagged " + strings.Join(j.ExcludeTags, " or ")
	}
	if len(j.Within) > 0 {
		row.Targets += ", and only those tagged " + strings.Join(j.Within, " or ")
	}
	switch j.When {
	case "once":
		row.Schedule = "once, " + j.At.Format("2 Jan 2006 15:04")
	case "recurring":
		row.Schedule = "on schedule " + j.Cron
		if n := j.next(); !n.IsZero() {
			row.Next = n.Format("Mon 2 Jan 15:04")
		}
	default:
		row.Schedule = "run once, at once"
	}
	var parts []string
	for _, a := range j.Pre {
		parts = append(parts, actionName(a, scripts))
	}
	kinds := "updates"
	if len(j.Select.Providers) > 0 {
		kinds = strings.Join(j.Select.Providers, " and ") + " updates"
	}
	switch j.Select.Mode {
	case "all":
		parts = append(parts, "install all "+kinds)
	case "security":
		parts = append(parts, "install security "+kinds)
	case "match":
		parts = append(parts, "install "+kinds+" named like "+j.Select.Match)
	case "manual":
		parts = append(parts, "install "+text.Plural(len(j.Select.Items), "chosen update"))
	}
	if j.Select.Mode != "none" && j.Select.Mode != "" && len(parts) > 0 {
		switch j.Select.Only {
		case "routine":
			parts[len(parts)-1] += ", only those that need no restart and no person"
		case "no-hands":
			parts[len(parts)-1] += ", only those that need no person"
		}
		if j.MinAgeDays > 0 {
			parts[len(parts)-1] += ", once they have been available for " + text.Plural(j.MinAgeDays, "day")
		}
		if len(j.Select.Exclude) > 0 {
			parts[len(parts)-1] += ", never " + strings.Join(j.Select.Exclude, " or ")
		}
	}
	if j.Approve {
		parts = append(parts, "after somebody approves each run")
	}
	for _, a := range j.Post {
		parts = append(parts, actionName(a, scripts))
	}
	switch j.Reboot {
	case "always":
		parts = append(parts, "restart")
	case "if-required":
		parts = append(parts, "restart if required")
	}
	if len(parts) == 0 {
		parts = []string{"check for updates"}
	}
	row.What = strings.Join(parts, ", then ")
	row.Last = when(j.LastRun)
	return row
}

func actionName(a model.Action, scripts map[string]string) string {
	switch a.Kind {
	case "refresh":
		return "refresh package lists"
	case "reboot":
		return "restart"
	case "install", "uninstall", "rollback":
		return a.Words()
	}
	if n := scripts[a.Script]; n != "" {
		return "run " + n
	}
	return "run a deleted script"
}

// web2 serves the pages for acting on devices: jobs, scripts, tags, the
// catalog of pending updates, and the activity log.
func (p *Portal) web2(mux *http.ServeMux) {
	page := func(area, level, name string, build func(r *http.Request, v view) (any, int)) http.HandlerFunc {
		return p.signedIn(area, level, func(w http.ResponseWriter, r *http.Request, s *session) {
			data, status := build(r, p.view(r, "", "", s))
			if data == nil {
				http.NotFound(w, r)
				return
			}
			if status != 0 {
				w.WriteHeader(status)
			}
			render(w, name, data)
		})
	}
	act := func(area, level string, do func(r *http.Request) (string, error)) http.HandlerFunc {
		return p.signedIn(area, level, func(w http.ResponseWriter, r *http.Request, _ *session) {
			r.ParseForm()
			next, err := do(r)
			if err != nil {
				status := http.StatusBadRequest
				if no := (*refusal)(nil); errors.As(err, &no) {
					status = http.StatusForbidden
				}
				http.Error(w, err.Error(), status)
				return
			}
			http.Redirect(w, r, next, http.StatusSeeOther)
		})
	}
	lookups := func() (map[string]string, map[string]string, []Device) {
		devices := p.Devices()
		names := map[string]string{}
		for _, d := range devices {
			names[d.ID] = d.Name
		}
		_, _, scripts, _, _ := p.snapshot()
		sn := map[string]string{}
		for _, s := range scripts {
			sn[s.ID] = s.Name
		}
		return sn, names, devices
	}

	mux.HandleFunc("GET /jobs", page(areaJobs, levelRead, "jobs.html", func(r *http.Request, v view) (any, int) {
		v.Title, v.Nav = "Jobs", "jobs"
		jobs, tasks, _, _, _ := p.snapshot()
		sn, names, _ := lookups()
		var rows []jobRow
		for _, j := range jobs {
			if j.Policy {
				continue // policies have a page of their own
			}
			row := describeJob(j, sn, names)
			for _, t := range tasks {
				if t.JobID == j.ID && !t.Created.Before(j.LastRun) && !j.LastRun.IsZero() {
					row.Counts[t.State]++
					row.Total++
				}
			}
			rows = append(rows, row)
		}
		return struct {
			view
			Rows []jobRow
		}{v, rows}, 0
	}))

	jobForm := func(r *http.Request, v view, j *Job, problem string) any {
		if v.Title == "" {
			v.Title, v.Nav = "New job", "jobs"
		}
		if j.Policy {
			v.Title, v.Nav = "New policy", "policies"
		}
		_, _, scripts, tags, _ := p.snapshot()
		// The job to wait for is named by the link that opened the form.
		if after := r.URL.Query().Get("after"); after != "" && p.jobTitle(after) != "" {
			j.AfterJob = after
		}
		until := ""
		if !j.Until.IsZero() {
			until = j.Until.In(time.Local).Format("2006-01-02T15:04")
		}
		// The devices and tags are chosen in pickers. What was ticked when
		// the form was last sent stays ticked, and a device the form was
		// opened for is ticked from the start.
		devices := j.Devices
		if preset := r.URL.Query().Get("device"); preset != "" {
			devices = append(devices[:len(devices):len(devices)], preset)
		}
		every, named := devicePicks(p.Devices()), tagPicks(tags)
		return struct {
			view
			Job                                *Job
			Problem                            string
			Scripts                            []model.Script
			PickDevices, PickTags, PickNotTags picker
			SoftwareSources                    []string
			AfterTitle, Until                  string
			peoplePickers
		}{v, j, problem, scripts,
			pickerOf("devices", "device", "device", every, devices, r.PostFormValue("find_device")),
			pickerOf("tags", "tag", "tag", named, j.Tags, r.PostFormValue("find_tag")),
			pickerOf("tags", "xtag", "tag", named, j.ExcludeTags, r.PostFormValue("find_xtag")), model.Sources, p.jobTitle(j.AfterJob), until,
			p.peoplePickers(r, j.TellAccounts, j.TellWebhooks, j.CoOwners)}
	}
	p.webBulk(mux, jobForm)
	mux.HandleFunc("GET /jobs/new", page(areaJobs, levelWrite, "jobform.html", func(r *http.Request, v view) (any, int) {
		return jobForm(r, v, &Job{Select: model.Selection{Mode: "security"}, When: "now", Reboot: "never"}, ""), 0
	}))
	mux.HandleFunc("POST /jobs", p.signedIn(areaJobs, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		r.ParseForm()
		j := jobFromForm(r)
		// A search in one of the form's pickers shows the form again with
		// the matches. Nothing is saved, and nothing typed is lost.
		if finding(r, "device", "tag", "xtag", "tell_account", "tell_webhook", "co_owner") {
			render(w, "jobform.html", jobForm(r, p.view(r, "", "", s), j, ""))
			return
		}
		err := roleRefusesJob(roleOf(r), j)
		if err != nil {
			w.WriteHeader(http.StatusForbidden)
			render(w, "jobform.html", jobForm(r, p.view(r, "", "", s), j, err.Error()))
			return
		}
		j.TellBase = p.address(r)
		if err := p.SaveJob(actor(r), j); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			render(w, "jobform.html", jobForm(r, p.view(r, "", "", s), j, err.Error()))
			return
		}
		http.Redirect(w, r, "/jobs/"+j.ID, http.StatusSeeOther)
	}))

	mux.HandleFunc("GET /jobs/{id}", page(areaJobs, levelRead, "job.html", func(r *http.Request, v view) (any, int) {
		jobs, tasks, _, _, _ := p.snapshot()
		sn, names, devices := lookups()
		// When each device last asked for work, for the runs that wait.
		asked := map[string]time.Time{}
		for i := range devices {
			asked[devices[i].ID] = devices[i].LastPoll
		}
		for _, j := range jobs {
			if j.ID != r.PathValue("id") {
				continue
			}
			v.Title, v.Nav = j.Title, "jobs"
			var would []previewRow
			if j.Policy {
				v.Nav = "policies"
				would = p.previewOf(&j)
			}
			busy := map[string]string{}
			for _, t := range tasks {
				if t.State == "running" {
					busy[t.DeviceID] = t.JobTitle
				}
			}
			// A search by a device's name narrows both lists.
			q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
			if q != "" {
				kept := would[:0:0]
				for _, row := range would {
					if strings.Contains(strings.ToLower(row.Name), q) {
						kept = append(kept, row)
					}
				}
				would = kept
			}
			covered := len(would)
			would, turnedWould := turnBy(would, listMost, r, "covered")
			// What the policy would do is worked out for the devices this
			// page shows, and for no others.
			if j.Policy {
				p.previewFill(&j, would, time.Now())
			}
			// The runs are counted by how they stand, so that a job on
			// ten thousand devices says how it went before it lists
			// anything, and the list is narrowed to one state and turned
			// a page at a time.
			state := r.URL.Query().Get("state")
			counts := map[string]int{}
			var mine []int
			runs := 0
			for i, t := range tasks {
				if t.JobID == j.ID {
					// The page reloads itself while any run is under
					// way, shown or not.
					if t.State == "queued" || t.State == "running" || t.State == "held" {
						v.Refresh = 4
					}
					if q != "" && !strings.Contains(strings.ToLower(names[t.DeviceID]), q) {
						continue
					}
					runs++
					counts[t.State]++
					if state == "" || t.State == state {
						mine = append(mine, i)
					}
				}
			}
			found := len(mine)
			mine, turned := turn(mine, runsMost, r)
			rows := make([]taskRow, 0, len(mine))
			for _, i := range mine {
				row := taskRowOf(tasks[i], names)
				if tasks[i].State == "queued" {
					row.Behind = busy[tasks[i].DeviceID]
					if at := asked[tasks[i].DeviceID]; !at.IsZero() {
						since := time.Since(at)
						row.Asked, row.AskedLate = text.Ago(since), since > askedLate
					}
				}
				rows = append(rows, row)
			}
			second, had := p.secondFor(j.ID, actor(r))
			type chip struct {
				State, URL string
				Count      int
				On         bool
			}
			to := func(s string) string { return sheetLink("/jobs/"+j.ID, "state", s, "q", q) }
			var chips []chip
			if len(counts) > 1 || state != "" {
				chips = append(chips, chip{"", to(""), runs, state == ""})
				// What needs a person first, then what is under way,
				// then what is over.
				order := []string{"failed", "aborted", "running", "queued", "held", "done", "canceled"}
				for s := range counts {
					if !model.Has(order, s) {
						order = append(order, s)
					}
				}
				sort.Strings(order[7:])
				for _, s := range order {
					if counts[s] > 0 || s == state {
						chips = append(chips, chip{s, to(s), counts[s], state == s})
					}
				}
			}
			return struct {
				view
				Row                 jobRow
				Tasks               []taskRow
				Would               []previewRow
				Query               string
				Runs, Covered, Most int
				// State is the state the runs are narrowed to, Found how
				// many runs that leaves, Chips the states with how many
				// runs stand in each, and Turn where the page stands.
				State string
				Found int
				Chips []chip
				Turn  turning
				// TurnWould is where the page stands among the devices a
				// policy covers.
				TurnWould turning
				// Second is from how many devices on a job that waits needs
				// a second person, when this one does, and Mine that whoever
				// looks at the page is not one.
				Second int
				Mine   bool
				// CoOwner says the reader is one, and Hooks names the
				// webhooks that are told.
				CoOwner bool
				Hooks   []string
			}{v, describeJob(j, sn, names), rows, would, q, runs, covered, listMost, state, found, chips, turned, turnedWould, second, had, slices.Contains(j.CoOwners, actor(r)), p.webhookNames(j.TellWebhooks)}, 0
		}
		return nil, 0
	}))
	// A co-owner of one job may handle it without the permission for every
	// job, so the permission is asked inside.
	mux.HandleFunc("POST /jobs/{id}/{action}", act(areaJobs, levelRead, func(r *http.Request) (string, error) {
		switch {
		case !slices.Contains(coActions, r.PathValue("action")) && !can(r, areaJobs, levelWrite):
			return "", &refusal{why: lacking(roleOf(r), areaJobs, levelWrite)}
		case p.mayHandle(r, r.PathValue("id")) != nil:
			return "", p.mayHandle(r, r.PathValue("id"))
		}
		wasPolicy := false
		for _, j := range func() []Job { jobs, _, _, _, _ := p.snapshot(); return jobs }() {
			wasPolicy = wasPolicy || j.ID == r.PathValue("id") && j.Policy
		}
		// What sets a job going, or makes another like it, needs what the
		// job does; turning it off, skipping a run and deleting it do not.
		action, role := r.PathValue("action"), roleOf(r)
		id, err := p.JobActionIf(actor(r), r.PathValue("id"), action, func(j *Job, _ []Device) error {
			if action == "run" || action == "approve" || action == "enable" || action == "clone" {
				return roleRefusesJob(role, j)
			}
			return nil
		})
		switch {
		case err != nil:
			return "", err
		case r.PathValue("action") == "delete" && wasPolicy:
			return "/policies", nil
		case r.PathValue("action") == "delete":
			return "/jobs", nil
		case id != "":
			return "/jobs/" + id, nil
		}
		return "/jobs/" + r.PathValue("id"), nil
	}))

	p.webPolicies(mux, jobForm, func(j Job) jobRow {
		sn, names, _ := lookups()
		return describeJob(j, sn, names)
	})

	mux.HandleFunc("POST /tasks/{id}/cancel", act(areaJobs, levelRead, func(r *http.Request) (string, error) {
		if err := p.mayHandle(r, p.jobOfTask(r.PathValue("id"))); err != nil {
			return "", err
		}
		job, err := p.CancelTask(actor(r), r.PathValue("id"))
		return "/jobs/" + job, err
	}))

	mux.HandleFunc("GET /scripts", page(areaScripts, levelRead, "scripts.html", func(r *http.Request, v view) (any, int) {
		v.Title, v.Nav = "Scripts", "scripts"
		_, _, scripts, _, _ := p.snapshot()
		edit := &model.Script{Shell: "sh"}
		for i := range scripts {
			if scripts[i].ID == r.URL.Query().Get("edit") {
				edit = &scripts[i]
			}
		}
		return struct {
			view
			Scripts []model.Script
			Edit    *model.Script
		}{v, scripts, edit}, 0
	}))
	mux.HandleFunc("POST /scripts", act(areaScriptEditing, levelWrite, func(r *http.Request) (string, error) {
		_, err := p.SaveScript(actor(r), r.PostFormValue("id"), r.PostFormValue("name"), r.PostFormValue("shell"), r.PostFormValue("body"))
		return "/scripts", err
	}))
	mux.HandleFunc("POST /scripts/{id}/delete", act(areaScriptEditing, levelWrite, func(r *http.Request) (string, error) {
		if check := p.checkUsing(r.PathValue("id")); check != "" {
			return "", errors.New("The package check " + strconv.Quote(check) + " runs this script. Delete that check first.")
		}
		p.DeleteScript(actor(r), r.PathValue("id"))
		return "/scripts", nil
	}))

	mux.HandleFunc("GET /tags", page(areaTags, levelRead, "tags.html", func(r *http.Request, v view) (any, int) {
		v.Title, v.Nav = "Tags", "tags"
		_, _, _, tags, _ := p.snapshot()
		// What each tag is on is counted in one pass over the devices,
		// whatever the number of tags.
		type carried struct {
			names []string
			more  int
		}
		on := map[string]*carried{}
		for _, d := range p.Devices() {
			if d.Revoked {
				continue
			}
			for _, name := range d.Tags {
				c := on[name]
				if c == nil {
					c = &carried{}
					on[name] = c
				}
				if len(c.names) < 6 {
					c.names = append(c.names, d.Name)
				} else {
					c.more++
				}
			}
		}
		// The page is narrowed to a group, to the tags in none ("-"), or
		// by a piece of a name.
		q := strings.ToLower(strings.TrimSpace(text.Clip(r.URL.Query().Get("q"), 200)))
		group := text.Clip(r.URL.Query().Get("group"), 40)
		groups, loose := map[string]int{}, 0
		var rows []tagRow
		for _, t := range tags {
			g := tagGroup(t.Name)
			if g == "" {
				loose++
			} else {
				groups[g]++
			}
			if group == "-" && g != "" || group != "" && group != "-" && g != group || q != "" && !strings.Contains(t.Name, q) {
				continue
			}
			row := tagRow{Tag: t}
			if t.Dynamic {
				row.Rule = t.Rule.describe()
			}
			if c := on[t.Name]; c != nil {
				row.On = len(c.names) + c.more
			}
			rows = append(rows, row)
		}
		type chip struct {
			Label, URL string
			Count      int
			On         bool
		}
		to := func(g string) string { return sheetLink("/tags", "group", g, "q", q) }
		var chips []chip
		// Without a group in any name there is nothing to choose between.
		if len(groups) > 0 {
			chips = append(chips, chip{"every tag", to(""), len(tags), group == ""})
			names := make([]string, 0, len(groups))
			for g := range groups {
				names = append(names, g)
			}
			// The groups with the most tags first, since those are the
			// ones that need narrowing; a group beyond the ones shown is
			// reached by searching for its name.
			sort.Slice(names, func(a, b int) bool {
				if groups[names[a]] != groups[names[b]] {
					return groups[names[a]] > groups[names[b]]
				}
				return names[a] < names[b]
			})
			for i, g := range names {
				if i < pickAll || g == group {
					chips = append(chips, chip{g, to(g), groups[g], group == g})
				}
			}
			if loose > 0 {
				chips = append(chips, chip{"in no group", to("-"), loose, group == "-"})
			}
		}
		const most = 300
		found := len(rows)
		rows, turned := turn(rows, most, r)
		return struct {
			view
			Rows                []tagRow
			Chips               []chip
			Query, Group        string
			Found, Most, Groups int
			// Turn is where the page stands in the list.
			Turn turning
		}{v, rows, chips, q, group, found, most, len(groups), turned}, 0
	}))
	mux.HandleFunc("POST /tags", act(areaTags, levelWrite, func(r *http.Request) (string, error) {
		on := func(k string) bool { return r.PostFormValue(k) != "" }
		t := Tag{Name: r.PostFormValue("name"), Dynamic: r.PostFormValue("kind") == "dynamic", Rule: Rule{
			OS: r.PostFormValue("os"), Arch: r.PostFormValue("arch"), Name: strings.TrimSpace(r.PostFormValue("pattern")),
			Provider: r.PostFormValue("provider"), Security: on("security"), Pending: on("pending"), Reboot: on("reboot"), Clean: on("clean"), Impact: r.PostFormValue("impact"),
		}}
		return "/tags", p.SaveTag(actor(r), t)
	}))
	mux.HandleFunc("POST /tags/{name}/plan", act(areaTags, levelWrite, func(r *http.Request) (string, error) {
		var days Deadlines
		for i, n := range days.days() {
			typed := strings.TrimSpace(r.PostFormValue("days_" + urgencies[i]))
			if typed == "" {
				continue
			}
			var err error
			if *n, err = strconv.Atoi(typed); err != nil {
				return "", errors.New("A deadline is a whole number of days.")
			}
		}
		return "/tags", p.PlanTag(actor(r), r.PathValue("name"), r.PostFormValue("importance"), days)
	}))
	mux.HandleFunc("POST /tags/{name}/delete", act(areaTags, levelWrite, func(r *http.Request) (string, error) {
		return "/tags", p.DeleteTag(actor(r), r.PathValue("name"))
	}))
	mux.HandleFunc("POST /devices/{id}/tags", act(areaTags, levelWrite, func(r *http.Request) (string, error) {
		// A search in the picker saves nothing: the page is shown again
		// with the matches and with what was ticked.
		if finding(r, "tag") {
			back := url.Values{"picking": {"1"}, "find_tag": {strings.TrimSpace(text.Clip(r.PostFormValue("find_tag"), 200))}}
			for i, name := range r.PostForm["tag"] {
				if i < 200 {
					back.Add("tag", text.Clip(name, 200))
				}
			}
			return "/devices/" + r.PathValue("id") + "?" + back.Encode() + "#tags", nil
		}
		return "/devices/" + r.PathValue("id"), p.SetDeviceTags(actor(r), r.PathValue("id"), r.PostForm["tag"])
	}))

	// One button on a device page is a job for that device alone, started
	// at once, so that it shows in the same history as every other job.
	mux.HandleFunc("POST /devices/{id}/act", act(areaDevices, levelRead, func(r *http.Request) (string, error) {
		id := r.PathValue("id")
		_, names, _ := lookups()
		name := names[id]
		if name == "" {
			return "", errDenied
		}
		j := &Job{Devices: []string{id}, When: "now", Reboot: "never", Enabled: true, Select: model.Selection{Mode: "none"}}
		switch r.PostFormValue("do") {
		case "check":
			j.Title = "Check " + name + " for updates"
			j.Pre = []model.Action{{Kind: "refresh"}}
		case "all":
			j.Title, j.Select.Mode = "Install everything pending on "+name, "all"
			j.Pre = []model.Action{{Kind: "refresh"}}
		case "security":
			j.Title, j.Select.Mode = "Install security fixes on "+name, "security"
			j.Pre = []model.Action{{Kind: "refresh"}}
		case "selected":
			sel := jobFromForm(r).Select.Items
			if len(sel) == 0 {
				return "", fmt.Errorf("tick at least one update first")
			}
			j.Title, j.Select = fmt.Sprintf("Install %s on %s", text.Plural(len(sel), "chosen update"), name), model.Selection{Mode: "manual", Items: sel}
		case "script":
			sn, _, _ := lookups()
			sid := r.PostFormValue("script")
			if sn[sid] == "" {
				return "", fmt.Errorf("choose a script")
			}
			j.Title, j.Pre = "Run "+sn[sid]+" on "+name, []model.Action{{Kind: "script", Script: sid}}
		case "reboot":
			j.Title, j.Reboot = "Restart "+name, "always"
		default:
			return "", errDenied
		}
		// Each button is its own permission: checking is writing to devices,
		// installing, running a script and restarting are each their own.
		if err := roleRefusesJob(roleOf(r), j); err != nil {
			return "", err
		}
		if err := p.SaveJob(actor(r), j); err != nil {
			return "", err
		}
		return "/jobs/" + j.ID, nil
	}))

	// A job made from the Patches page: the ticked updates, on every
	// device that needs any of them. It is either started at once or
	// handed to the new-job form, for a schedule, a roll-out or scripts.
	mux.HandleFunc("POST /patches/job", p.signedIn(areaInstall, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		r.ParseForm()
		items := jobFromForm(r).Select.Items
		if len(items) == 0 {
			http.Error(w, "Tick at least one update first.", http.StatusBadRequest)
			return
		}
		wanted := map[model.Item]bool{}
		for _, item := range items {
			wanted[item] = true
		}
		var devices []string
		p.each(p.Devices(), func(d *Device) {
			if d.Revoked || d.Report == nil {
				return
			}
			for _, u := range d.pending() {
				if u.Target != "" && u.Blocked == "" && wanted[model.Item{Provider: u.Provider, Name: u.Name}] {
					devices = append(devices, d.ID)
					break
				}
			}
		})
		if len(devices) == 0 {
			http.Error(w, "No device needs those updates any more.", http.StatusBadRequest)
			return
		}
		j := &Job{
			Title:   fmt.Sprintf("Install %s on %s", text.Plural(len(items), "chosen update"), text.Plural(len(devices), "device")),
			Devices: devices, When: "now", Reboot: "never", Enabled: true,
			Select: model.Selection{Mode: "manual", Items: items},
		}
		if r.PostFormValue("do") == "plan" {
			// Handing the ticked updates to the job form is making a job.
			if !can(r, areaJobs, levelWrite) {
				http.Error(w, lacking(roleOf(r), areaJobs, levelWrite), http.StatusForbidden)
				return
			}
			render(w, "jobform.html", jobForm(r, p.view(r, "", "", s), j, ""))
			return
		}
		if err := p.SaveJob(actor(r), j); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/jobs/"+j.ID, http.StatusSeeOther)
	}))
	// A piece of software chosen on the Software page is handed to the job
	// form, never carried out at a press: the form shows the devices and what
	// will be done before anything is saved.
	mux.HandleFunc("POST /software/job", p.signedIn(areaInstall, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		if !can(r, areaJobs, levelWrite) {
			http.Error(w, lacking(roleOf(r), areaJobs, levelWrite), http.StatusForbidden)
			return
		}
		r.ParseForm()
		a := model.Action{Kind: r.PostFormValue("do"), Source: r.PostFormValue("source"), Name: r.PostFormValue("name")}
		if a.Kind != "uninstall" && a.Kind != "rollback" {
			http.Error(w, "Choose to uninstall or to roll back.", http.StatusBadRequest)
			return
		}
		if err := a.Fits(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		var devices []string
		only := r.PostFormValue("device")
		ids, _, ok := p.devicesOf("software:" + a.Source + "|" + a.Name)
		for _, d := range p.Devices() {
			if !d.Revoked && (d.ID == only || only == "" && ok && ids[d.ID]) {
				devices = append(devices, d.ID)
			}
		}
		if len(devices) == 0 {
			http.Error(w, "No device that takes work has it any more.", http.StatusBadRequest)
			return
		}
		words := a.Words() + " on " + text.Plural(len(devices), "device")
		j := &Job{Title: strings.ToUpper(words[:1]) + words[1:], Devices: devices, When: "now", Reboot: "never", Enabled: true,
			Select: model.Selection{Mode: "none"}, Pre: []model.Action{a}}
		render(w, "jobform.html", jobForm(r, p.view(r, "", "", s), j, ""))
	}))
	mux.HandleFunc("GET /patches", page(areaDevices, levelRead, "patches.html", func(r *http.Request, v view) (any, int) {
		v.Title, v.Nav = "Patches", "patches"
		set := p.patches()
		// The four classes of what installing takes, as filters with counts.
		show := r.URL.Query().Get("impact")
		if !model.Has(model.ImpactClasses, show) {
			show = ""
		}
		// A search by name narrows the list and the counts on the filters.
		q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
		lines, classes := set.Lines, set.Classes
		if q != "" {
			lines, classes = nil, map[string]int{}
			for _, line := range set.Lines {
				if strings.Contains(strings.ToLower(line.Name), q) {
					lines = append(lines, line)
					classes[line.Class]++
				}
			}
		}
		link := func(class, tick string) string {
			v := url.Values{}
			for k, val := range map[string]string{"impact": class, "q": q, "tick": tick} {
				if val != "" {
					v.Set(k, val)
				}
			}
			if len(v) == 0 {
				return "/patches"
			}
			return "/patches?" + v.Encode()
		}
		chips := []chip{{Label: "All", Count: len(lines), On: show == "", URL: link("", "")}}
		for _, class := range model.ImpactClasses {
			chips = append(chips, chip{Label: model.ImpactLabel(class), Count: classes[class], On: show == class, URL: link(class, "")})
		}
		tick := r.URL.Query().Get("tick")
		found := len(lines)
		if show != "" {
			found = classes[show]
		}
		kept := lines
		if show != "" {
			kept = lines[:0:0]
			for _, line := range lines {
				if line.Class == show {
					kept = append(kept, line)
				}
			}
		}
		kept, turned := turn(kept, listMost, r)
		// Ticking stays on the page of the list it was pressed on.
		stay := func(address string) string {
			if turned.First() {
				return address
			}
			join := "?"
			if strings.Contains(address, "?") {
				join = "&"
			}
			return address + join + "from=" + strconv.Itoa(turned.Start-1)
		}
		// Said only where the page would say that nothing is pending.
		unchecked := 0
		if len(set.Lines) == 0 {
			ids, _, _ := overviewOf(p.Devices(), time.Now(), "state", "unchecked")
			unchecked = len(ids)
		}
		var rows []patchRow
		for _, line := range kept {
			rows = append(rows, patchRow{Provider: line.Provider, Name: line.Name, Target: line.Target, Security: line.Security, Impact: line.Impact, Needed: line.Needed, Fixes: line.Fixes,
				Tick: tick == "all" || tick == "security" && line.Security || tick == "routine" && line.Class == model.ImpactRoutine})
		}
		return struct {
			view
			Rows               []patchRow
			Chips              []chip
			Show, Query        string
			Found, Total, Most int
			TickRoutine        string
			TickSecurity       string
			TickAll, TickNone  string
			// Sheet is the spreadsheet of what the search and the filter leave.
			Sheet string
			// Turn is where the page stands in the list.
			Turn turning
			// Unchecked is how many devices could not check everything.
			Unchecked int
		}{v, rows, chips, show, q, found, len(set.Lines), listMost, stay(link(show, "routine")), stay(link(show, "security")), stay(link(show, "all")), stay(link(show, "")), sheetLink("/patches.csv", "impact", show, "q", q), turned, unchecked}, 0
	}))

}

func taskRowOf(t model.Task, names map[string]string) taskRow {
	row := taskRow{Task: t, Device: names[t.DeviceID], When: when(t.Created)}
	if row.Device == "" {
		row.Device = "a removed device"
	}
	if !t.Finished.IsZero() && !t.Started.IsZero() {
		row.Took = t.Finished.Sub(t.Started).Round(time.Second).String()
	}
	return row
}
