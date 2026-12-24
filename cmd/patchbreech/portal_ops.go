// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/cron"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// A tag's name may have one colon in it. What stands before the colon is
// the tag's group, what kind of tag it is: site:berlin and site:paris are
// both in the group site. A thousand tags can then be browsed a group at
// a time.
var tagName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*(:[a-z0-9][a-z0-9._-]*)?$`)

// tagNameWords says what a tag's name may be, to whoever wrote one that
// is not.
const tagNameWords = "a tag name is 1 to 40 lower-case letters, digits, dots, dashes or underscores, and may have one colon in it after the kind of tag it is, as in site:berlin"

// validTag says whether a name is one a tag may have.
func validTag(name string) bool { return len(name) <= 40 && tagName.MatchString(name) }

// tagGroup is the group a tag's name puts it in, and nothing for a name
// without a colon.
func tagGroup(name string) string {
	group, _, has := strings.Cut(name, ":")
	if !has {
		return ""
	}
	return group
}

// The operator's changes. Each takes the lock, saves, and notes what was
// done in the activity log.

func (p *Portal) SaveScript(who string, id, name, shell, body string) (string, error) {
	name, body = strings.TrimSpace(name), strings.ReplaceAll(body, "\r\n", "\n")
	if name == "" || strings.TrimSpace(body) == "" {
		return "", errors.New("a script needs a name and some text")
	}
	if len(body) > 64<<10 {
		return "", errors.New("a script may be at most 64 KB")
	}
	if shell != "powershell" {
		shell = "sh"
	}
	p.mu.Lock()
	defer p.done()
	s := p.scripts[id]
	if s == nil {
		s = &Script{ID: newSecret(6)}
		p.scripts[s.ID] = s
	}
	s.Name, s.Shell, s.Body, s.Updated = text.Clip(name, 80), shell, body, time.Now()
	p.note(who, "Saved script "+strconv.Quote(s.Name))
	return s.ID, p.put("scripts", s.ID, s)
}

func (p *Portal) DeleteScript(who string, id string) {
	p.mu.Lock()
	defer p.done()
	if s := p.scripts[id]; s != nil {
		delete(p.scripts, id)
		p.drop("scripts", id)
		p.note(who, "Deleted script "+strconv.Quote(s.Name))
	}
}

func (p *Portal) SaveTag(who string, t Tag) error {
	t.Name = strings.ToLower(strings.TrimSpace(t.Name))
	if !validTag(t.Name) {
		return errors.New(tagNameWords)
	}
	if !t.Dynamic {
		t.Rule = Rule{}
	}
	t.Rule.OS, t.Rule.Arch, t.Rule.Name, t.Rule.Provider = text.Clip(t.Rule.OS, 20), text.Clip(t.Rule.Arch, 20), text.Clip(t.Rule.Name, 80), text.Clip(t.Rule.Provider, 32)
	p.mu.Lock()
	defer p.done()
	if p.tags[t.Name] != nil {
		return errors.New("there is already a tag called " + t.Name)
	}
	p.tags[t.Name] = &t
	p.note(who, "Made tag "+t.Name)
	return p.put("tags", t.Name, &t)
}

func (p *Portal) DeleteTag(who string, name string) error {
	p.mu.Lock()
	defer p.done()
	for _, j := range p.jobs {
		if j.Enabled && slices.Contains(j.Order, name) {
			return errors.New("The job " + strconv.Quote(j.Title) + " puts its devices in order by this tag. Disable or delete that job first.")
		}
	}
	if h := p.heldBy(name); h != nil {
		return errors.New("Updates named " + strconv.Quote(h.Pattern) + " are held on the devices with this tag. Delete that hold first, on the Held page.")
	}
	if p.tags[name] != nil {
		delete(p.tags, name)
		p.drop("tags", name)
		p.note(who, "Deleted tag "+name)
	}
	return nil
}

// SetDeviceTags replaces the manual tags on a device.
func (p *Portal) SetDeviceTags(who string, id string, tags []string) error {
	p.mu.Lock()
	defer p.done()
	d := p.devices[id]
	if d == nil {
		return errDenied
	}
	d.ManualTags = nil
	for _, t := range tags {
		if tag := p.tags[t]; tag != nil && !tag.Dynamic {
			d.ManualTags = append(d.ManualTags, t)
		}
	}
	sort.Strings(d.ManualTags)
	p.note(who, fmt.Sprintf("Set the tags of %s to %v", d.Name, d.ManualTags))
	if err := p.saveDevice(d); err != nil {
		return err
	}
	return p.rehold([]string{id})
}

// SaveJob stores a new job. A job that is to run now starts within seconds.
func (p *Portal) SaveJob(who string, j *Job) error {
	j.Title = text.Clip(strings.TrimSpace(j.Title), 120)
	j.Description = text.Clip(strings.TrimSpace(j.Description), 400)
	switch {
	case j.Title == "":
		return errors.New("give the job a title")
	case len(j.Devices) == 0 && len(j.Tags) == 0:
		return errors.New("choose at least one device or tag")
	case len(j.Pre) > 5 || len(j.Post) > 5:
		return errors.New("a job may have at most five actions before and five after")
	case j.Select.Mode == "match" && strings.TrimSpace(j.Select.Match) == "":
		return errors.New("give the pattern that update names must match")
	case j.When == "once" && j.At.IsZero():
		return errors.New("give the date and time for the job")
	}
	if j.Policy {
		if err := checkPolicy(j); err != nil {
			return err
		}
	} else {
		// Only a policy waits, excludes by name or asks first.
		j.MinAgeDays, j.Approve, j.Select.Exclude = 0, false, nil
	}
	j.Select.Young, j.Awaiting = nil, time.Time{}
	if j.When == "recurring" {
		if _, err := cron.Parse(cronSix(j.Cron)); err != nil {
			return fmt.Errorf("the schedule is not valid: %w", err)
		}
	}
	if j.WindowMinutes != 0 && (j.WindowMinutes < 5 || j.WindowMinutes > 10080) {
		return errors.New("a window is between 5 minutes and 7 days")
	}
	if j.Rollout != "" && j.Rollout != "serial" && j.Rollout != "canary" {
		return errors.New("the roll-out is all at once, one at a time, or one first and then the rest")
	}
	if j.Retries < 0 || j.Retries > 5 {
		return errors.New("retry between 0 and 5 times")
	}
	if len(j.Order) > orderMost {
		return fmt.Errorf("an order names at most %d tags", orderMost)
	}
	p.mu.Lock()
	defer p.done()
	for i, tag := range j.Order {
		if p.tags[tag] == nil {
			return errors.New("the order names the tag " + strconv.Quote(text.Clip(tag, 60)) + ", which does not exist")
		}
		if slices.Contains(j.Order[:i], tag) {
			return errors.New("the order names the tag " + tag + " twice")
		}
	}
	j.ID, j.Created = newSecret(6), time.Now()
	p.jobs[j.ID] = j
	p.note(who, "Made job "+strconv.Quote(j.Title))
	if err := p.put("jobs", j.ID, j); err != nil {
		return err
	}
	if j.due(j.Created) {
		p.launch(j, j.Created)
	}
	return nil
}

// JobAction enables, disables, starts, copies or deletes a job. For a copy
// it returns the new job's ID.
func (p *Portal) JobAction(who string, id, action string) (string, error) {
	return p.JobActionIf(who, id, action, nil)
}

// JobActionIf is JobAction for somebody who may not do everything: allowed
// is asked about the job, and the devices as they are at that moment,
// before anything is done, and what it refuses with is the answer.
func (p *Portal) JobActionIf(who string, id, action string, allowed func(j *Job, devices []Device) error) (string, error) {
	p.mu.Lock()
	defer p.done()
	j := p.jobs[id]
	if j == nil {
		return "", errDenied
	}
	if allowed != nil {
		var all []Device
		for _, d := range p.devices {
			all = append(all, p.tagged(d))
		}
		if err := allowed(j, all); err != nil {
			return "", err
		}
	}
	now := time.Now()
	switch action {
	case "enable":
		j.Enabled = true
		if j.When == "recurring" {
			// Count from now, or every run missed while disabled would start at once.
			j.LastRun = now
		}
		p.note(who, "Enabled job "+strconv.Quote(j.Title))
	case "disable":
		j.Enabled = false
		p.note(who, "Disabled job "+strconv.Quote(j.Title))
	case "approve":
		if j.Awaiting.IsZero() {
			return "", errors.New("this policy is not waiting for approval")
		}
		j.Awaiting = time.Time{}
		p.note(who, "Approved policy "+strconv.Quote(j.Title))
		p.launch(j, now)
	case "skip":
		if j.Awaiting.IsZero() {
			return "", errors.New("this policy is not waiting for approval")
		}
		j.Awaiting = time.Time{}
		p.note(who, "Skipped this run of policy "+strconv.Quote(j.Title))
	case "run":
		wasEnabled := j.Enabled
		p.note(who, "Started job "+strconv.Quote(j.Title)+" by hand")
		p.launch(j, now)
		j.Enabled = wasEnabled && j.When == "recurring"
	case "clone":
		c := *j
		c.ID, c.Title, c.Created, c.LastRun, c.Runs, c.Enabled = newSecret(6), text.Clip("Copy of "+j.Title, 120), now, time.Time{}, 0, false
		c.Awaiting = time.Time{}
		p.jobs[c.ID] = &c
		p.note(who, "Copied job "+strconv.Quote(j.Title))
		return c.ID, p.put("jobs", c.ID, &c)
	case "delete":
		delete(p.jobs, id)
		p.drop("jobs", id)
		p.note(who, "Deleted job "+strconv.Quote(j.Title))
		return "", nil
	default:
		return "", errDenied
	}
	return "", p.put("jobs", j.ID, j)
}

// CancelTask withdraws a run that no device has collected yet. A run that
// a device has already started cannot be recalled. It returns the job's ID.
func (p *Portal) CancelTask(who string, id string) (string, error) {
	p.mu.Lock()
	defer p.done()
	t := p.tasks[id]
	if t == nil {
		return "", errDenied
	}
	if t.State != "queued" && t.State != "held" {
		return t.JobID, errors.New("only a run that is still waiting can be canceled")
	}
	t.State, t.Finished = "canceled", time.Now()
	p.checkEnded(t)
	p.note(who, "Canceled a waiting run of "+strconv.Quote(t.JobTitle))
	p.advance(t.Run, time.Now())
	return t.JobID, p.put("tasks", t.ID, t)
}

// snapshot returns copies of everything the pages show.
func (p *Portal) snapshot() (jobs []Job, tasks []Task, scripts []Script, tags []Tag, events []Event) {
	p.mu.Lock()
	defer p.done()
	for _, j := range p.jobs {
		jobs = append(jobs, *j)
	}
	for _, t := range p.tasks {
		tasks = append(tasks, *t)
	}
	for _, s := range p.scripts {
		scripts = append(scripts, *s)
	}
	for _, t := range p.tags {
		tags = append(tags, *t)
	}
	events = append(events, p.events...)
	// Every order ends in something no two things share, so that what ties
	// is in the same order every time a page is made: the runs of one
	// start of a job were all made at the same moment.
	sort.Slice(jobs, func(a, b int) bool {
		if !jobs[a].Created.Equal(jobs[b].Created) {
			return jobs[a].Created.After(jobs[b].Created)
		}
		return jobs[a].ID < jobs[b].ID
	})
	sort.Slice(tasks, func(a, b int) bool {
		x, y := &tasks[a], &tasks[b]
		switch {
		case !x.Created.Equal(y.Created):
			return x.Created.After(y.Created)
		case x.Wave != y.Wave:
			return x.Wave < y.Wave
		}
		return x.ID < y.ID
	})
	sort.Slice(scripts, func(a, b int) bool {
		if scripts[a].Name != scripts[b].Name {
			return scripts[a].Name < scripts[b].Name
		}
		return scripts[a].ID < scripts[b].ID
	})
	sort.Slice(tags, func(a, b int) bool {
		if tags[a].Dynamic != tags[b].Dynamic {
			return !tags[a].Dynamic
		}
		return tags[a].Name < tags[b].Name
	})
	return
}

// jobFromForm reads the job form.
func jobFromForm(r *http.Request) *Job {
	f := r.PostForm
	n := func(key string) int {
		v, _ := strconv.Atoi(strings.TrimSpace(r.PostFormValue(key)))
		return v
	}
	j := &Job{
		Title: r.PostFormValue("title"), Description: r.PostFormValue("description"),
		Devices: f["device"], Tags: f["tag"], TagsAll: r.PostFormValue("tags_all") != "",
		ExcludeTags: f["xtag"], ExcludeDevices: f["xdevice"],
		Select:  Selection{Mode: r.PostFormValue("mode"), Providers: f["provider"], Match: strings.TrimSpace(r.PostFormValue("match"))},
		When:    r.PostFormValue("when"),
		Cron:    strings.TrimSpace(r.PostFormValue("cron")),
		Reboot:  r.PostFormValue("reboot"),
		Rollout: r.PostFormValue("rollout"),
		Enabled: true, ContinueOnFailure: r.PostFormValue("continue") != "",
		WindowMinutes: n("window"), Retries: n("retries"), RetryDelay: n("retry_delay"),
		Policy: r.PostFormValue("policy") != "", MinAgeDays: n("min_age"), Approve: r.PostFormValue("approve") != "",
	}
	// One pattern to a line, or separated by commas or spaces.
	for _, pattern := range strings.FieldsFunc(r.PostFormValue("exclude"), func(c rune) bool { return c == '\n' || c == '\r' || c == ',' || c == ' ' }) {
		j.Select.Exclude = append(j.Select.Exclude, pattern)
	}
	for _, tag := range strings.Split(r.PostFormValue("order"), ",") {
		if tag = strings.TrimSpace(tag); tag != "" {
			j.Order = append(j.Order, tag)
		}
	}
	if j.Policy {
		j.When = "recurring"
	}
	for _, item := range f["item"] {
		if provider, name, ok := strings.Cut(item, "|"); ok {
			j.Select.Items = append(j.Select.Items, Item{provider, name})
		}
	}
	if r.PostFormValue("pre_refresh") != "" {
		j.Pre = append(j.Pre, Action{Kind: "refresh"})
	}
	for _, id := range f["pre_script"] {
		j.Pre = append(j.Pre, Action{Kind: "script", Script: id})
	}
	for _, id := range f["post_script"] {
		j.Post = append(j.Post, Action{Kind: "script", Script: id})
	}
	switch j.Select.Mode {
	case "all", "security", "match", "manual":
	default:
		j.Select.Mode = "none"
	}
	switch only := r.PostFormValue("only"); only {
	case "routine", "no-hands":
		j.Select.Only = only
	default:
		j.Select.Only = ""
	}
	switch j.When {
	case "once":
		j.At, _ = time.ParseInLocation("2006-01-02T15:04", r.PostFormValue("at"), time.Local)
	case "recurring":
	default:
		j.When = "now"
	}
	switch j.Reboot {
	case "if-required", "always":
	default:
		j.Reboot = "never"
	}
	return j
}
