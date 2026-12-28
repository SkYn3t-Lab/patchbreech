// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/cron"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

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
		s = &model.Script{ID: newSecret(6)}
		p.scripts[s.ID] = s
	}
	if s.Shell != shell || s.Body != body {
		s.By = who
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
	if err := t.fits(); err != nil {
		return err
	}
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

// softwareMost is how many pieces of software one job names.
const softwareMost = 20

// others counts the actions that are not on named software.
func others(actions []model.Action) (n int) {
	for _, a := range actions {
		if !model.Changes(a.Kind) {
			n++
		}
	}
	return n
}

// named are the job's actions on named software.
func (j *Job) named() (out []model.Action) {
	for _, a := range slices.Concat(j.Pre, j.Post) {
		if a.Kind != "refresh" && a.Kind != "script" && a.Kind != "reboot" {
			out = append(out, a)
		}
	}
	return out
}

// SoftwareDo, SoftwareSource and SoftwareLines fill the job form again with
// the software a job names.
func (j *Job) SoftwareDo() string {
	for _, a := range j.named() {
		return a.Kind
	}
	return ""
}

func (j *Job) SoftwareSource() string {
	for _, a := range j.named() {
		return a.Source
	}
	return ""
}

func (j *Job) SoftwareLines() string {
	var out []string
	for _, a := range j.named() {
		if a.Version != "" {
			a.Name += "=" + a.Version
		}
		out = append(out, a.Name)
	}
	return strings.Join(out, "\n")
}

// softwareFromForm reads the software a job form names: one to a line, as
// "name" or "name=version".
func softwareFromForm(do, source, lines string) (out []model.Action) {
	for _, line := range strings.Split(lines, "\n") {
		name, version, _ := strings.Cut(strings.TrimSpace(line), "=")
		if name = strings.TrimSpace(name); name != "" && len(out) <= softwareMost {
			out = append(out, model.Action{Kind: do, Source: source, Name: name, Version: strings.TrimSpace(version)})
		}
	}
	return out
}

// fits tidies a job and says what is wrong with it, as far as the job
// itself shows that.
func (j *Job) fits() error {
	j.Title = text.Clip(strings.TrimSpace(j.Title), 120)
	j.Description = text.Clip(strings.TrimSpace(j.Description), 400)
	switch {
	case j.Title == "":
		return errors.New("give the job a title")
	case len(j.Devices) == 0 && len(j.Tags) == 0:
		return errors.New("choose at least one device or tag")
	case others(j.Pre) > 5 || others(j.Post) > 5:
		return errors.New("a job may have at most five actions before and five after")
	case len(j.Pre)-others(j.Pre)+len(j.Post)-others(j.Post) > softwareMost:
		return fmt.Errorf("a job may name at most %d pieces of software to install, uninstall or roll back", softwareMost)
	case j.Select.Mode == "match" && strings.TrimSpace(j.Select.Match) == "":
		return errors.New("give the pattern that update names must match")
	case j.When == "once" && j.At.IsZero():
		return errors.New("give the date and time for the job")
	}
	for _, a := range slices.Concat(j.Pre, j.Post) {
		switch {
		case model.Changes(a.Kind):
			if err := a.Fits(); err != nil {
				return err
			}
		case a.Kind != "refresh" && a.Kind != "script" && a.Kind != "reboot":
			return errors.New("choose what to do with the software named: install, uninstall or roll back")
		}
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
	if err := j.stepsFit(); err != nil {
		return err
	}
	if j.Retries < 0 || j.Retries > 5 {
		return errors.New("retry between 0 and 5 times")
	}
	if len(j.Order) > orderMost {
		return fmt.Errorf("an order names at most %d tags", orderMost)
	}
	return nil
}

// orderFits says what is wrong with the tags a job puts its devices in
// order by. Callers hold the lock.
func (p *Portal) orderFits(j *Job) error {
	for i, tag := range j.Order {
		if p.tags[tag] == nil {
			return errors.New("the order names the tag " + strconv.Quote(text.Clip(tag, 60)) + ", which does not exist")
		}
		if slices.Contains(j.Order[:i], tag) {
			return errors.New("the order names the tag " + tag + " twice")
		}
	}
	return nil
}

// ChangeJob puts a job in the place of the one with this ID. What that one
// has run stays its own. One that waited for a person waits no more: what
// was to be approved is not what the job does now.
func (p *Portal) ChangeJob(who, id string, j *Job) error {
	if err := j.fits(); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.done()
	was := p.jobs[id]
	if was == nil {
		return errDenied
	}
	if err := p.orderFits(j); err != nil {
		return err
	}
	if err := p.afterFits(id, j); err != nil {
		return err
	}
	if err := p.tellFits(j); err != nil {
		return err
	}
	if err := p.ownersFit(j); err != nil {
		return err
	}
	j.ID, j.Created, j.LastRun, j.Runs = was.ID, was.Created, was.LastRun, was.Runs
	j.Outbox, j.TellProblem = was.Outbox, was.TellProblem
	if j.TellBase == "" {
		j.TellBase = was.TellBase
	}
	j.By, j.Changed, j.Approved, j.ApprovedBy = who, time.Now(), was.Approved, was.ApprovedBy
	if j.Enabled && (!was.Enabled || was.Cron != j.Cron) {
		// Counted from now, or a run the new schedule had in the past would
		// start at once.
		j.LastRun = time.Now()
	}
	p.jobs[id] = j
	p.note(who, "Changed job "+strconv.Quote(j.Title))
	return p.put("jobs", id, j)
}

// SaveJob stores a new job. A job that is to run now starts within seconds.
func (p *Portal) SaveJob(who string, j *Job) error {
	if err := j.fits(); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.done()
	if err := p.orderFits(j); err != nil {
		return err
	}
	if err := p.afterFits("", j); err != nil {
		return err
	}
	if err := p.tellFits(j); err != nil {
		return err
	}
	if err := p.ownersFit(j); err != nil {
		return err
	}
	j.Outbox, j.TellProblem = nil, ""
	j.ID, j.Created = newSecret(6), time.Now()
	j.By, j.Changed = who, j.Created
	p.jobs[j.ID] = j
	p.note(who, "Made job "+strconv.Quote(j.Title))
	if err := p.put("jobs", j.ID, j); err != nil {
		return err
	}
	// One that waits for an earlier job is started by the scheduler.
	if j.AfterJob == "" && j.due(j.Created) {
		p.start(j, who, j.Created)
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
		if err := p.approve(j, who, now); err != nil {
			return "", err
		}
	case "skip":
		if j.Awaiting.IsZero() {
			return "", errors.New("this " + j.kind() + " is not waiting for approval")
		}
		j.Awaiting, j.AskedBy = time.Time{}, ""
		if j.When != "recurring" {
			j.Enabled = false
		}
		p.note(who, "Skipped this run of "+j.kind()+" "+strconv.Quote(j.Title))
	case "run":
		wasEnabled := j.Enabled
		p.note(who, "Started job "+strconv.Quote(j.Title)+" by hand")
		p.start(j, who, now)
		j.Enabled = wasEnabled && (j.When == "recurring" || now.Before(j.Until))
	case "clone":
		c := *j
		c.ID, c.Title, c.Created, c.LastRun, c.Runs, c.Enabled = newSecret(6), text.Clip("Copy of "+j.Title, 120), now, time.Time{}, 0, false
		c.Awaiting, c.AskedBy, c.Approved, c.ApprovedBy = time.Time{}, "", "", ""
		c.Outbox, c.TellProblem, c.CoOwners = nil, "", nil
		c.By, c.Changed = who, now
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
func (p *Portal) snapshot() (jobs []Job, tasks []model.Task, scripts []model.Script, tags []Tag, events []Event) {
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
		Select:  model.Selection{Mode: r.PostFormValue("mode"), Providers: f["provider"], Match: strings.TrimSpace(r.PostFormValue("match"))},
		When:    r.PostFormValue("when"),
		Cron:    strings.TrimSpace(r.PostFormValue("cron")),
		Reboot:  r.PostFormValue("reboot"),
		Rollout: r.PostFormValue("rollout"),
		Enabled: true, ContinueOnFailure: r.PostFormValue("continue") != "",
		WindowMinutes: n("window"), Retries: n("retries"), RetryDelay: n("retry_delay"),
		Policy: r.PostFormValue("policy") != "", MinAgeDays: n("min_age"), Approve: r.PostFormValue("approve") != "",
	}
	j.StepFirst, j.StepShare, j.StepWait = n("step_first"), n("step_share"), n("step_wait")
	j.AfterJob, j.AfterPercent = r.PostFormValue("after_job"), n("after_percent")
	j.Spread, j.AheadHours = r.PostFormValue("spread") != "", n("ahead_hours")
	j.WarnMinutes, j.Defers, j.Select.Most = n("warn_minutes"), n("defers"), n("max_changes")
	j.TellAccounts, j.TellWebhooks, j.CoOwners = f["tell_account"], f["tell_webhook"], f["co_owner"]
	if until := r.PostFormValue("take_until"); until != "" {
		var err error
		if j.Until, err = time.ParseInLocation("2006-01-02T15:04", until, time.Local); err != nil {
			j.Until = time.Unix(0, 0) // refused by stepsFit
		}
	}
	// One pattern to a line, or separated by commas or spaces.
	j.Select.Exclude = append(j.Select.Exclude, strings.FieldsFunc(r.PostFormValue("exclude"), func(c rune) bool { return c == '\n' || c == '\r' || c == ',' || c == ' ' })...)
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
			j.Select.Items = append(j.Select.Items, model.Item{Provider: provider, Name: name})
		}
	}
	if r.PostFormValue("pre_refresh") != "" {
		j.Pre = append(j.Pre, model.Action{Kind: "refresh"})
	}
	for _, id := range f["pre_script"] {
		j.Pre = append(j.Pre, model.Action{Kind: "script", Script: id})
	}
	j.Pre = append(j.Pre, softwareFromForm(r.PostFormValue("sw_do"), r.PostFormValue("sw_source"), r.PostFormValue("sw_names"))...)
	for _, id := range f["post_script"] {
		j.Post = append(j.Post, model.Action{Kind: "script", Script: id})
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

// fits tidies a tag and says what is wrong with its name.
func (t *Tag) fits() error {
	t.Name = strings.ToLower(strings.TrimSpace(t.Name))
	if !model.ValidTag(t.Name) {
		return errors.New(model.TagNameWords)
	}
	if !t.Dynamic {
		t.Rule = Rule{}
	}
	if t.Importance != "" && !slices.Contains(importances, t.Importance) {
		return fmt.Errorf("the importance of a tag's devices is one of %v", importances)
	}
	for _, n := range t.Deadlines.days() {
		if *n < 0 || *n > 3650 {
			return errors.New("a deadline is a whole number of days from 1 to 3650, or 0 for the portal's own")
		}
	}
	t.Rule.OS, t.Rule.Arch, t.Rule.Name, t.Rule.Provider = text.Clip(t.Rule.OS, 20), text.Clip(t.Rule.Arch, 20), text.Clip(t.Rule.Name, 80), text.Clip(t.Rule.Provider, 32)
	return nil
}

// PlanTag says how important the devices with a tag are and how long their
// security fixes may wait.
func (p *Portal) PlanTag(who, name, importance string, days Deadlines) error {
	p.mu.Lock()
	defer p.done()
	was := p.tags[name]
	if was == nil {
		return errDenied
	}
	t := *was
	t.Importance, t.Deadlines = importance, days
	if err := t.fits(); err != nil {
		return err
	}
	p.tags[t.Name] = &t
	p.note(who, "Changed the importance and deadlines of tag "+t.Name)
	return p.put("tags", t.Name, &t)
}

// ChangeTag gives a tag that is put on by a rule another rule.
func (p *Portal) ChangeTag(who string, t Tag) error {
	if err := t.fits(); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.done()
	was := p.tags[t.Name]
	switch {
	case was == nil:
		return errors.New("there is no tag called " + t.Name)
	case was.Dynamic != t.Dynamic:
		return errors.New("the tag " + t.Name + " cannot change between one that is put on by hand and one that is put on by a rule: delete it first")
	}
	if t.goesByPending() {
		if h := p.heldBy(t.Name); h != nil {
			return errors.New("updates named " + strconv.Quote(h.Pattern) + " are held on the devices with the tag " + t.Name + ", so it cannot go by what is pending, which a hold changes")
		}
	}
	t.Expected = was.Expected
	p.tags[t.Name] = &t
	p.note(who, "Changed the rule of tag "+t.Name)
	if err := p.put("tags", t.Name, &t); err != nil {
		return err
	}
	// Whatever is held on the tag's devices may be held on others now.
	return p.rehold(p.everyDevice())
}
