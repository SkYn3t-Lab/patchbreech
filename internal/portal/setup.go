// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/support"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// What a person set up on the portal, as one document that can be kept in a
// file, looked over as a change to that file, and applied.
//
// Everything in it goes by its name, never by an ID: a job names its tags,
// its devices and its scripts, so a file fits another portal too. What is
// not in it is what is not set up but happens (devices, runs, activity),
// what is a person's own (accounts, keys, reports), and every secret.
//
// Applying a document compares it with what the portal has and does only
// what differs, through the functions the pages' forms go through. A section
// that is not in the document is left alone; what a section that is does not
// name stays too, unless the caller asks for it to be deleted. All of it is
// looked over before anything is changed.

// setupMost is how large a document may be: scripts are in it.
const setupMost = 8 << 20

// setupPath is where the document is read and applied.
const setupPath = "/api/v2/setup"

type setupDoc struct {
	Settings       *map[string]string `json:"settings,omitempty"`
	Roles          *[]setupRole       `json:"roles,omitempty"`
	Tags           *[]setupTag        `json:"tags,omitempty"`
	Scripts        *[]setupScript     `json:"scripts,omitempty"`
	Held           *[]setupHold       `json:"held,omitempty"`
	SoftwareRules  *[]setupRule       `json:"software_rules,omitempty"`
	PackageChecks  *[]setupCheck      `json:"package_checks,omitempty"`
	VendorReleases *[]setupProgram    `json:"vendor_releases,omitempty"`
	Webhooks       *[]setupWebhook    `json:"webhooks,omitempty"`
	Jobs           *[]setupJob        `json:"jobs,omitempty"`
	// LeftOut names the sections the key that read this may not read. It
	// says nothing when the document is applied.
	LeftOut []string `json:"left_out,omitempty"`
}

type setupRole struct {
	Name   string            `json:"name"`
	About  string            `json:"about,omitempty"`
	Grants map[string]string `json:"grants"`
}

// setupTag is a tag as POST /api/v2/tags takes one.
type setupTag struct {
	Name       string `json:"name"`
	ByRule     bool   `json:"by_rule,omitempty"`
	OS         string `json:"os,omitempty"`
	Arch       string `json:"arch,omitempty"`
	DeviceName string `json:"device_name,omitempty"`
	Kind       string `json:"kind,omitempty"`
	Security   bool   `json:"security,omitempty"`
	Pending    bool   `json:"pending,omitempty"`
	Restart    bool   `json:"restart,omitempty"`
	Clean      bool   `json:"clean,omitempty"`
	Impact     string `json:"impact,omitempty"`

	Importance    string `json:"importance,omitempty"`
	DaysExploited int    `json:"days_exploited,omitempty"`
	DaysCritical  int    `json:"days_critical,omitempty"`
	DaysHigh      int    `json:"days_high,omitempty"`
	DaysMedium    int    `json:"days_medium,omitempty"`
	DaysLow       int    `json:"days_low,omitempty"`
}

type setupScript struct {
	Name  string `json:"name"`
	Shell string `json:"shell"`
	Body  string `json:"body"`
}

type setupHold struct {
	Pattern     string `json:"pattern"`
	Tag         string `json:"tag,omitempty"`
	Device      string `json:"device,omitempty"`
	Why         string `json:"why,omitempty"`
	LimitName   string `json:"limit_name,omitempty"`
	LimitDevice string `json:"limit_device,omitempty"`
	Review      string `json:"review,omitempty"`
}

type setupRule struct {
	Name    string `json:"name,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Pattern string `json:"pattern"`
	Must    string `json:"must"`
	Version string `json:"version,omitempty"`
	Tag     string `json:"tag,omitempty"`
}

type setupCheck struct {
	Name    string `json:"name"`
	Package string `json:"package"`
	Tag     string `json:"tag,omitempty"`
	Device  string `json:"device,omitempty"`
	Script  string `json:"script"`
	Repair  string `json:"repair,omitempty"`
}

type setupProgram struct {
	// ID hides the definition's own, which is the portal's and in no file.
	ID string `json:"id,omitempty"`
	updates.VendorProgram
	Tag    string `json:"tag,omitempty"`
	Device string `json:"device,omitempty"`
}

// setupWebhook is a webhook by the name of the file that holds its address.
type setupWebhook struct {
	Name   string   `json:"name"`
	File   string   `json:"file"`
	Form   string   `json:"form,omitempty"`
	Events []string `json:"events"`
	Off    bool     `json:"off,omitempty"`
}

// setupStep is something a job does before or after it installs: "refresh",
// "script" with the script's name, or "restart".
type setupStep struct {
	Do     string `json:"do"`
	Script string `json:"script,omitempty"`
	// For "install", "uninstall" and "rollback".
	Source  string `json:"source,omitempty"`
	Name    string `json:"name,omitempty"`
	Version string `json:"version,omitempty"`
}

// setupJob is a job on a schedule, a policy among them. A job that runs once
// is work and no arrangement, so it is in no document.
type setupJob struct {
	Title             string       `json:"title"`
	Description       string       `json:"description,omitempty"`
	Policy            bool         `json:"policy,omitempty"`
	Off               bool         `json:"off,omitempty"`
	Schedule          string       `json:"schedule"`
	WindowMinutes     int          `json:"window_minutes,omitempty"`
	Tags              []string     `json:"tags,omitempty"`
	TagsAll           bool         `json:"tags_all,omitempty"`
	Devices           []string     `json:"devices,omitempty"`
	ExcludeTags       []string     `json:"exclude_tags,omitempty"`
	ExcludeDevices    []string     `json:"exclude_devices,omitempty"`
	Within            []string     `json:"within,omitempty"`
	Before            []setupStep  `json:"before,omitempty"`
	Updates           string       `json:"updates"`
	Match             string       `json:"match,omitempty"`
	Kinds             []string     `json:"kinds,omitempty"`
	Only              string       `json:"only,omitempty"`
	Items             []model.Item `json:"items,omitempty"`
	Exclude           []string     `json:"exclude,omitempty"`
	MinAgeDays        int          `json:"min_age_days,omitempty"`
	Approve           bool         `json:"approve,omitempty"`
	After             []setupStep  `json:"after,omitempty"`
	Restart           string       `json:"restart"`
	Rollout           string       `json:"rollout,omitempty"`
	Order             []string     `json:"order,omitempty"`
	ContinueOnFailure bool         `json:"continue_on_failure,omitempty"`
	Retries           int          `json:"retries,omitempty"`
	RetryDelay        int          `json:"retry_delay,omitempty"`
	// Here after_job is the title of the job waited for.
	jobExtras
}

// setupChange is one thing that applying a document did, or would do. Did is
// "add", "change" or "delete", and Fields what differs in a change.
type setupChange struct {
	Section string   `json:"section"`
	Name    string   `json:"name"`
	Did     string   `json:"did"`
	Fields  []string `json:"fields,omitempty"`
}

// setupAnswer is what applying a document came to. NotInFile is what the
// portal has in the document's sections and the document does not name,
// which stays unless the caller asks for it to be deleted.
type setupAnswer struct {
	DryRun    bool          `json:"dry_run"`
	Changes   []setupChange `json:"changes"`
	NotInFile []setupChange `json:"not_in_file"`
}

// setupEntry is one thing of a section: what it goes by, the ID the portal
// has it under, and the thing as a document says it.
type setupEntry struct {
	name, id string
	doc      any
}

// setupPart is one section: its entries in the portal and in the document,
// what reading and changing it needs, and how an entry is looked over, kept
// and deleted. given is nil for a section the document does not have.
type setupPart struct {
	name        string
	read, write string
	have, given []setupEntry
	inFile      bool
	fits        func(doc any) error
	save        func(was *setupEntry, doc any) error
	drop        func(was setupEntry) error
}

// setupWork is one reading or applying of a document: the portal, the key it
// is done with, and the names things go by.
type setupWork struct {
	p   *Portal
	v   apiView
	who string
	// address is the portal's own, as whoever applies the document knows it.
	address string

	deviceName map[string]string   // by ID
	deviceID   map[string][]string // by name; more than one has it when a machine enrolled twice
	scriptName map[string]string
	scriptID   map[string][]string
	tags       map[string]bool
	// coming are the scripts and the tags the document itself makes.
	comingScripts, comingTags map[string]bool
	comingHooks               map[string]bool
	comingJobs                map[string]bool
}

// setupBusy keeps two documents from being applied at the same time.
var setupBusy sync.Mutex

// look reads the names things go by.
func (w *setupWork) look() {
	w.deviceName, w.deviceID = map[string]string{}, map[string][]string{}
	w.scriptName, w.scriptID, w.tags = map[string]string{}, map[string][]string{}, map[string]bool{}
	w.p.mu.Lock()
	defer w.p.done()
	for id, d := range w.p.devices {
		if !d.Revoked {
			w.deviceName[id] = d.Name
			w.deviceID[d.Name] = append(w.deviceID[d.Name], id)
		}
	}
	for id, s := range w.p.scripts {
		w.scriptName[id] = s.Name
		w.scriptID[s.Name] = append(w.scriptID[s.Name], id)
	}
	for name := range w.p.tags {
		w.tags[name] = true
	}
}

// device is a device's ID by its name.
func (w *setupWork) device(name string) (string, error) {
	switch ids := w.deviceID[name]; {
	case name == "":
		return "", nil
	case len(ids) == 0:
		return "", errors.New("there is no device called " + strconv.Quote(text.Clip(name, 60)))
	case len(ids) > 1:
		return "", fmt.Errorf("%d devices are called %q, so the name does not say which is meant", len(ids), name)
	default:
		return ids[0], nil
	}
}

// script is a script's ID by its name. One the document itself makes has no
// ID while the document is looked over, and its name stands in for it.
func (w *setupWork) script(name string) (string, error) {
	switch ids := w.scriptID[name]; {
	case len(ids) == 1:
		return ids[0], nil
	case len(ids) > 1:
		return "", fmt.Errorf("%d scripts are called %q, so the name does not say which is meant", len(ids), name)
	case w.comingScripts[name]:
		return "coming:" + name, nil
	case name == "":
		return "", errors.New("it names no script: give the script's name")
	default:
		return "", errors.New("there is no script called " + strconv.Quote(text.Clip(name, 60)))
	}
}

func (w *setupWork) tagsFit(names ...string) error {
	for _, name := range names {
		if name != "" && !w.tags[name] && !w.comingTags[name] {
			return errors.New("there is no tag called " + strconv.Quote(text.Clip(name, 60)))
		}
	}
	return nil
}

// namesOf are the names of devices, in order. One that is gone is left out.
func (w *setupWork) namesOf(ids []string) []string {
	var out []string
	for _, id := range ids {
		if name := w.deviceName[id]; name != "" {
			out = append(out, name)
		}
	}
	return inOrder(out)
}

// inOrder is a list whose order says nothing, sorted and each once, so that
// two that say the same are the same.
func inOrder(list []string) []string {
	if len(list) == 0 {
		return nil
	}
	return slices.Compact(slices.Sorted(slices.Values(list)))
}

// setupWhere says for which devices something is.
func setupWhere(tag, device string) string {
	switch {
	case tag != "":
		return " on the tag " + tag
	case device != "":
		return " on " + device
	}
	return ""
}

func (h setupHold) name() string {
	out := h.Pattern + setupWhere(h.Tag, h.Device)
	if h.LimitDevice != "" {
		out += " to the version of " + h.LimitName + " on " + h.LimitDevice
	}
	return out
}

func (r setupRule) name() string {
	return support.RuleSays(support.Rule{Kind: r.Kind, Pattern: r.Pattern, Must: r.Must, Version: r.Version, Tag: r.Tag}) + setupWhere(r.Tag, "")
}

func (one setupProgram) name() string { return one.Name + setupWhere(one.Tag, one.Device) }

// tidy is a job as the portal would keep it, so that the two compare.
func (j setupJob) tidy() setupJob {
	j.Title, j.Description = text.Clip(strings.TrimSpace(j.Title), 120), text.Clip(strings.TrimSpace(j.Description), 400)
	for _, list := range []*[]string{&j.Tags, &j.Devices, &j.ExcludeTags, &j.ExcludeDevices, &j.Within, &j.Kinds, &j.Exclude, &j.TellByMail, &j.TellWebhooks, &j.CoOwners} {
		*list = inOrder(*list)
	}
	if len(j.Items) > 0 && j.Updates == "" {
		j.Updates = "manual"
	}
	if j.Updates == "" {
		j.Updates = "none"
	}
	if j.Restart == "" {
		j.Restart = "never"
	}
	return j
}

func (w *setupWork) stepsOut(actions []model.Action) []setupStep {
	var out []setupStep
	for _, a := range actions {
		s := setupStep{Do: a.Kind, Source: a.Source, Name: a.Name, Version: a.Version}
		switch a.Kind {
		case "reboot":
			s.Do = "restart"
		case "script":
			s.Script = w.scriptName[a.Script]
		}
		out = append(out, s)
	}
	return out
}

func (w *setupWork) stepsIn(steps []setupStep) ([]model.Action, error) {
	var out []model.Action
	for _, s := range steps {
		switch s.Do {
		case "refresh":
			out = append(out, model.Action{Kind: "refresh"})
		case "restart":
			out = append(out, model.Action{Kind: "reboot"})
		case "install", "uninstall", "rollback":
			out = append(out, model.Action{Kind: s.Do, Source: s.Source, Name: s.Name, Version: s.Version})
		case "script":
			id, err := w.script(s.Script)
			if err != nil {
				return nil, err
			}
			out = append(out, model.Action{Kind: "script", Script: id})
		default:
			return nil, errors.New(`a step does "refresh", "script", "restart", "install", "uninstall" or "rollback", not ` + strconv.Quote(text.Clip(s.Do, 40)))
		}
	}
	return out, nil
}

func (w *setupWork) jobOut(j *Job) setupJob {
	x := extrasOf(j)
	x.TellWebhooks = w.p.webhookNames(j.TellWebhooks)
	if j.AfterJob != "" {
		x.AfterJob = w.p.jobTitle(j.AfterJob)
	}
	return setupJob{jobExtras: x, Title: j.Title, Description: j.Description, Policy: j.Policy, Off: !j.Enabled, Schedule: j.Cron, WindowMinutes: j.WindowMinutes,
		Tags: j.Tags, TagsAll: j.TagsAll, Devices: w.namesOf(j.Devices), ExcludeTags: j.ExcludeTags, ExcludeDevices: w.namesOf(j.ExcludeDevices), Within: j.Within,
		Before: w.stepsOut(j.Pre), Updates: j.Select.Mode, Match: j.Select.Match, Kinds: j.Select.Providers, Only: j.Select.Only, Items: j.Select.Items,
		Exclude: j.Select.Exclude, MinAgeDays: j.MinAgeDays, Approve: j.Approve, After: w.stepsOut(j.Post), Restart: j.Reboot, Rollout: j.Rollout,
		Order: slices.Clone(j.Order), ContinueOnFailure: j.ContinueOnFailure, Retries: j.Retries, RetryDelay: j.RetryDelay}.tidy()
}

// jobIn is the job a document describes, looked over as far as it can be
// before it is kept.
func (w *setupWork) jobIn(in setupJob) (*Job, error) {
	j := &Job{Title: in.Title, Description: in.Description, Policy: in.Policy, Enabled: !in.Off, When: "recurring", Cron: in.Schedule, WindowMinutes: in.WindowMinutes,
		Tags: in.Tags, TagsAll: in.TagsAll, ExcludeTags: in.ExcludeTags, Within: in.Within, Reboot: in.Restart, Rollout: in.Rollout, Order: in.Order,
		MinAgeDays: in.MinAgeDays, Approve: in.Approve, ContinueOnFailure: in.ContinueOnFailure, Retries: in.Retries, RetryDelay: in.RetryDelay,
		Select: model.Selection{Mode: in.Updates, Match: in.Match, Providers: in.Kinds, Only: in.Only, Items: in.Items, Exclude: in.Exclude}}
	switch {
	case !slices.Contains([]string{"none", "all", "security", "match", "manual"}, in.Updates):
		return nil, errors.New(`"updates" is "security", "all", "match" or "none", or give "items"`)
	case (in.Updates == "manual") != (len(in.Items) > 0):
		return nil, errors.New(`"items" and "updates": "manual" go together`)
	case !slices.Contains([]string{"", "routine", "no-hands"}, in.Only):
		return nil, errors.New(`"only" is "routine" or "no-hands"`)
	case !slices.Contains([]string{"never", "if-required", "always"}, in.Restart):
		return nil, errors.New(`"restart" is "never", "if-required" or "always"`)
	case !in.Policy && (in.MinAgeDays != 0 || in.Approve || len(in.Exclude) > 0):
		return nil, errors.New(`"min_age_days", "approve" and "exclude" are for a policy: say "policy": true`)
	}
	if err := w.tagsFit(slices.Concat(in.Tags, in.ExcludeTags, in.Within, in.Order)...); err != nil {
		return nil, err
	}
	if err := in.jobExtras.put(j); err != nil {
		return nil, err
	}
	if in.AfterJob != "" {
		id, found := w.p.jobTitled(in.AfterJob)
		if found != 1 && !(found == 0 && w.comingJobs[in.AfterJob]) {
			return nil, fmt.Errorf("after_job names the job %s, and there is not exactly one job with that title: put the job waited for earlier in the list", strconv.Quote(text.Clip(in.AfterJob, 60)))
		}
		j.AfterJob = id
	}
	var err error
	for _, list := range []struct {
		names []string
		into  *[]string
	}{{in.Devices, &j.Devices}, {in.ExcludeDevices, &j.ExcludeDevices}} {
		for _, name := range list.names {
			id, err := w.device(name)
			if err != nil {
				return nil, err
			}
			*list.into = append(*list.into, id)
		}
	}
	if j.Pre, err = w.stepsIn(in.Before); err != nil {
		return nil, err
	}
	if j.Post, err = w.stepsIn(in.After); err != nil {
		return nil, err
	}
	if err := j.fits(); err != nil {
		return nil, err
	}
	// Who is told and who else owns it are looked over now, so that a name
	// nothing answers to is said before anything is changed. A webhook that
	// comes with the same file is found when the job is saved.
	named := *j
	named.TellWebhooks = slices.DeleteFunc(slices.Clone(j.TellWebhooks), func(name string) bool { return w.comingHooks[name] })
	w.p.mu.Lock()
	err = w.p.tellFits(&named)
	if err == nil {
		err = w.p.ownersFit(&named)
	}
	w.p.mu.Unlock()
	if err != nil {
		return nil, err
	}
	j.TellBase = w.address
	// What a job does to its devices needs its own permissions: a file is no
	// way around them.
	if no := w.v.start(j); no != nil {
		return nil, no
	}
	return j, nil
}

// entries are a section's things with what each goes by.
func entries[T any](list []T, name func(T) string, id func(int) string) []setupEntry {
	out := make([]setupEntry, 0, len(list))
	for i, one := range list {
		e := setupEntry{name: name(one), doc: one}
		if id != nil {
			e.id = id(i)
		}
		out = append(out, e)
	}
	return out
}

// parts are the sections in the order they are applied in: a job comes after
// the scripts and the tags it names.
func (w *setupWork) parts(doc setupDoc) []setupPart {
	p, who := w.p, w.who

	// What the portal has, read at one moment.
	p.mu.Lock()
	var roles []setupRole
	for _, r := range p.roles {
		roles = append(roles, setupRole{Name: r.Name, About: r.About, Grants: maps.Clone(r.Grants)})
	}
	var tags []setupTag
	for _, t := range p.tags {
		tags = append(tags, setupTag{t.Name, t.Dynamic, t.Rule.OS, t.Rule.Arch, t.Rule.Name, t.Rule.Provider, t.Rule.Security, t.Rule.Pending, t.Rule.Reboot, t.Rule.Clean, t.Rule.Impact,
			t.Importance, t.Deadlines.Exploited, t.Deadlines.Critical, t.Deadlines.High, t.Deadlines.Medium, t.Deadlines.Low})
	}
	var scripts []model.Script
	for _, s := range p.scripts {
		scripts = append(scripts, *s)
	}
	var jobs []*Job
	for _, j := range p.jobs {
		if j.When == "recurring" {
			one := *j
			jobs = append(jobs, &one)
		}
	}
	holds, rules, checks, programs := slices.Clone(p.Holds), slices.Clone(p.Rules), slices.Clone(p.PackageChecks), slices.Clone(p.Programs)
	webhooks := slices.Clone(p.Webhooks)
	p.done()
	slices.SortFunc(roles, func(a, b setupRole) int { return strings.Compare(a.Name, b.Name) })
	slices.SortFunc(tags, func(a, b setupTag) int { return strings.Compare(a.Name, b.Name) })
	slices.SortFunc(scripts, func(a, b model.Script) int { return strings.Compare(a.Name+a.ID, b.Name+b.ID) })
	slices.SortFunc(jobs, func(a, b *Job) int { return strings.Compare(a.Title+a.ID, b.Title+b.ID) })

	var out []setupPart

	// The settings, each by its key. None is ever deleted.
	settings := setupPart{name: "settings", read: areaSettings, write: areaSettings}
	cfg := p.Cfg()
	for _, d := range settingDefs {
		settings.have = append(settings.have, setupEntry{name: d.Key, id: d.Key, doc: map[string]string{"value": d.shown(cfg)}})
	}
	if doc.Settings != nil {
		settings.inFile = true
		for _, key := range slices.Sorted(maps.Keys(*doc.Settings)) {
			value := (*doc.Settings)[key]
			if at := slices.IndexFunc(settingDefs, func(d settingDef) bool { return d.Key == key }); at >= 0 {
				if tidy, err := settingDefs[at].check(value); err == nil {
					value = tidy
				}
			}
			settings.given = append(settings.given, setupEntry{name: key, doc: map[string]string{"value": value}})
		}
	}
	setting := func(doc any) string { return doc.(map[string]string)["value"] }
	settings.save = func(was *setupEntry, doc any) error {
		bad, err := p.ChangeSettings(who, map[string]string{was.name: setting(doc)})
		if err == nil && bad[was.name] != "" {
			err = errors.New(bad[was.name])
		}
		return err
	}
	out = append(out, settings)

	// The roles people made. The built-in ones are the program's.
	role := setupPart{name: "roles", read: areaAccounts, write: areaAccounts}
	role.have = entries(roles, func(r setupRole) string { return r.Name }, func(i int) string { return roles[i].Name })
	if doc.Roles != nil {
		role.inFile = true
		given := slices.Clone(*doc.Roles)
		for i := range given {
			given[i].Name, given[i].About = strings.ToLower(strings.TrimSpace(given[i].Name)), strings.Join(strings.Fields(given[i].About), " ")
			if tidy, err := checkGrants(given[i].Grants); err == nil {
				given[i].Grants = tidy
			}
		}
		role.given = entries(given, func(r setupRole) string { return r.Name }, nil)
	}
	role.fits = func(doc any) error {
		if _, fixed := builtInRoles[doc.(setupRole).Name]; fixed {
			return errors.New("viewer, operator and admin are built in and are in no file")
		}
		_, err := checkGrants(doc.(setupRole).Grants)
		return err
	}
	role.save = func(was *setupEntry, doc any) error {
		r := doc.(setupRole)
		return p.SaveRole(who, was == nil, r.Name, r.About, r.Grants)
	}
	role.drop = func(was setupEntry) error { return p.DeleteRole(who, was.id, "") }
	out = append(out, role)

	tag := setupPart{name: "tags", read: areaTags, write: areaTags}
	tag.have = entries(tags, func(t setupTag) string { return t.Name }, func(i int) string { return tags[i].Name })
	if doc.Tags != nil {
		tag.inFile = true
		given := slices.Clone(*doc.Tags)
		for i := range given {
			given[i].Name = strings.ToLower(strings.TrimSpace(given[i].Name))
		}
		tag.given = entries(given, func(t setupTag) string { return t.Name }, nil)
	}
	tagIn := func(doc any) Tag {
		t := doc.(setupTag)
		return Tag{Name: t.Name, Dynamic: t.ByRule, Rule: Rule{OS: t.OS, Arch: t.Arch, Name: t.DeviceName, Provider: t.Kind,
			Security: t.Security, Pending: t.Pending, Reboot: t.Restart, Clean: t.Clean, Impact: t.Impact},
			Importance: t.Importance, Deadlines: Deadlines{t.DaysExploited, t.DaysCritical, t.DaysHigh, t.DaysMedium, t.DaysLow}}
	}
	tag.fits = func(doc any) error {
		t := tagIn(doc)
		switch {
		case !t.Dynamic && t.Rule != (Rule{}):
			return errors.New(`a rule was given without "by_rule": true, and a tag without it is put on devices by hand`)
		case t.Dynamic && t.Rule == (Rule{}):
			return errors.New(`a tag by a rule needs what the rule asks, such as "os": "linux" or "security": true`)
		case t.Rule.Impact != "" && !slices.Contains(model.ImpactClasses, t.Rule.Impact):
			return fmt.Errorf("\"impact\" is one of %v", model.ImpactClasses)
		}
		return t.fits()
	}
	tag.save = func(was *setupEntry, doc any) error {
		if was == nil {
			return p.SaveTag(who, tagIn(doc))
		}
		return p.ChangeTag(who, tagIn(doc))
	}
	tag.drop = func(was setupEntry) error { return p.DeleteTag(who, was.id) }
	out = append(out, tag)

	script := setupPart{name: "scripts", read: areaScripts, write: areaScriptEditing}
	var kept []setupScript
	for _, s := range scripts {
		kept = append(kept, setupScript{s.Name, s.Shell, s.Body})
	}
	script.have = entries(kept, func(s setupScript) string { return s.Name }, func(i int) string { return scripts[i].ID })
	if doc.Scripts != nil {
		script.inFile = true
		given := slices.Clone(*doc.Scripts)
		for i := range given {
			s := &given[i]
			s.Name, s.Body = text.Clip(strings.TrimSpace(s.Name), 80), strings.ReplaceAll(s.Body, "\r\n", "\n")
			if s.Shell == "" {
				s.Shell = "sh"
			}
		}
		script.given = entries(given, func(s setupScript) string { return s.Name }, nil)
	}
	script.fits = func(doc any) error {
		s := doc.(setupScript)
		switch {
		case s.Shell != "sh" && s.Shell != "powershell":
			return errors.New(`"shell" is "sh" or "powershell"`)
		case strings.TrimSpace(s.Body) == "":
			return errors.New("a script needs some text")
		case len(s.Body) > 64<<10:
			return errors.New("a script may be at most 64 KB")
		}
		return nil
	}
	script.save = func(was *setupEntry, doc any) error {
		s, id := doc.(setupScript), ""
		if was != nil {
			id = was.id
		}
		_, err := p.SaveScript(who, id, s.Name, s.Shell, s.Body)
		return err
	}
	script.drop = func(was setupEntry) error {
		if check := p.checkUsing(was.id); check != "" {
			return errors.New("the package check " + strconv.Quote(check) + " runs this script")
		}
		if job := p.jobUsing(was.id); job != "" {
			return errors.New("the job " + strconv.Quote(job) + " runs this script")
		}
		p.DeleteScript(who, was.id)
		return nil
	}
	out = append(out, script)

	// forDevices looks over for which devices something is.
	forDevices := func(tag, device string) (string, error) {
		if tag != "" && device != "" {
			return "", errors.New("name a tag or a device, not both")
		}
		if err := w.tagsFit(tag); err != nil {
			return "", err
		}
		return w.device(device)
	}
	pattern := func(s, what string) error {
		if _, err := path.Match(s, "x"); err != nil || s == "" || len(s) > model.HeldLong {
			return fmt.Errorf("%s is a name, or a pattern for names, of at most %d characters", what, model.HeldLong)
		}
		return nil
	}

	hold := setupPart{name: "held", read: areaDevices, write: areaSettings}
	var heldNow []setupHold
	var heldIDs []string
	for _, h := range holds {
		// A hold for a device that is gone, or up to one, holds nothing.
		if h.Device != "" && w.deviceName[h.Device] == "" || h.LimitDevice != "" && w.deviceName[h.LimitDevice] == "" {
			continue
		}
		heldNow, heldIDs = append(heldNow, setupHold{h.Pattern, h.Tag, w.deviceName[h.Device], h.Why, h.LimitName, w.deviceName[h.LimitDevice], dayOf(h.Review)}), append(heldIDs, h.ID)
	}
	hold.have = entries(heldNow, setupHold.name, func(i int) string { return heldIDs[i] })
	if doc.Held != nil {
		hold.inFile = true
		given := slices.Clone(*doc.Held)
		for i := range given {
			h := &given[i]
			h.Pattern, h.Tag, h.LimitName = strings.TrimSpace(h.Pattern), strings.TrimSpace(h.Tag), strings.TrimSpace(h.LimitName)
			h.Why = text.Clip(strings.Join(strings.Fields(h.Why), " "), model.HeldLong)
		}
		hold.given = entries(given, setupHold.name, nil)
	}
	holdIn := func(doc any) (model.Hold, error) {
		in := doc.(setupHold)
		h := model.Hold{Pattern: in.Pattern, Tag: in.Tag, Why: in.Why, LimitName: in.LimitName}
		if err := pattern(in.Pattern, `"pattern"`); err != nil {
			return h, err
		}
		var bad error
		if h.Review, bad = reviewDay(in.Review); bad != nil {
			return h, bad
		}
		if (in.LimitName == "") != (in.LimitDevice == "") {
			return h, errors.New(`"limit_name" and "limit_device" go together`)
		}
		var err error
		if h.Device, err = forDevices(in.Tag, in.Device); err != nil {
			return h, err
		}
		h.LimitDevice, err = w.device(in.LimitDevice)
		return h, err
	}
	hold.fits = func(doc any) error { _, err := holdIn(doc); return err }
	hold.save = func(was *setupEntry, doc any) error {
		if was != nil {
			h, err := holdIn(doc)
			if err != nil {
				return err
			}
			return p.ChangeHold(who, was.id, h.Why, h.Review)
		}
		h, err := holdIn(doc)
		if err != nil {
			return err
		}
		return p.SaveHold(who, h)
	}
	hold.drop = func(was setupEntry) error { return p.DeleteHold(who, was.id) }
	out = append(out, hold)

	rule := setupPart{name: "software_rules", read: areaInventory, write: areaSettings}
	ruleOut := func(r support.Rule) setupRule { return setupRule{r.Name, r.Kind, r.Pattern, r.Must, r.Version, r.Tag} }
	ruleIn := func(r setupRule) support.Rule {
		return support.Rule{Name: r.Name, Kind: r.Kind, Pattern: r.Pattern, Must: r.Must, Version: r.Version, Tag: r.Tag}
	}
	var ruled []setupRule
	for _, r := range rules {
		ruled = append(ruled, ruleOut(r))
	}
	rule.have = entries(ruled, setupRule.name, func(i int) string { return rules[i].ID })
	if doc.SoftwareRules != nil {
		rule.inFile = true
		given := slices.Clone(*doc.SoftwareRules)
		for i := range given {
			given[i] = ruleOut(support.RuleTidy(ruleIn(given[i])))
		}
		rule.given = entries(given, setupRule.name, nil)
	}
	rule.fits = func(doc any) error {
		r := ruleIn(doc.(setupRule))
		if wrong := support.RuleCheck(r); len(wrong) > 0 {
			return errors.New(strings.Join(wrong, " "))
		}
		return w.tagsFit(r.Tag)
	}
	rule.save = func(was *setupEntry, doc any) error {
		if was != nil {
			return p.RenameRule(who, was.id, doc.(setupRule).Name)
		}
		return p.SaveRule(who, ruleIn(doc.(setupRule)))
	}
	rule.drop = func(was setupEntry) error { return p.DeleteRule(who, was.id) }
	out = append(out, rule)

	check := setupPart{name: "package_checks", read: areaScripts, write: areaScripts}
	var checked []setupCheck
	for _, c := range checks {
		checked = append(checked, setupCheck{c.Name, c.Package, c.Tag, w.deviceName[c.Device], w.scriptName[c.Script], w.scriptName[c.Repair]})
	}
	check.have = entries(checked, func(c setupCheck) string { return c.Name }, func(i int) string { return checks[i].ID })
	if doc.PackageChecks != nil {
		check.inFile = true
		given := slices.Clone(*doc.PackageChecks)
		for i := range given {
			c := &given[i]
			c.Name, c.Package, c.Tag = text.Clip(strings.Join(strings.Fields(c.Name), " "), 80), strings.TrimSpace(c.Package), strings.TrimSpace(c.Tag)
		}
		check.given = entries(given, func(c setupCheck) string { return c.Name }, nil)
	}
	checkIn := func(doc any) (PackageCheck, error) {
		in := doc.(setupCheck)
		c := PackageCheck{Name: in.Name, Package: in.Package, Tag: in.Tag}
		if err := pattern(in.Package, `"package"`); err != nil {
			return c, err
		}
		var err error
		if c.Device, err = forDevices(in.Tag, in.Device); err != nil {
			return c, err
		}
		if c.Script, err = w.script(in.Script); err != nil {
			return c, err
		}
		if in.Repair != "" {
			c.Repair, err = w.script(in.Repair)
		}
		return c, err
	}
	check.fits = func(doc any) error { _, err := checkIn(doc); return err }
	check.save = func(was *setupEntry, doc any) error {
		c, err := checkIn(doc)
		if err != nil {
			return err
		}
		// The new one first: two may stand side by side for a moment, and
		// none may be missing.
		if err := p.SavePackageCheck(who, c); err != nil || was == nil {
			return err
		}
		return p.DeletePackageCheck(who, was.id)
	}
	check.drop = func(was setupEntry) error { return p.DeletePackageCheck(who, was.id) }
	out = append(out, check)

	program := setupPart{name: "vendor_releases", read: areaScripts, write: areaScripts}
	var defined []setupProgram
	for _, r := range programs {
		one := setupProgram{VendorProgram: r.VendorProgram, Tag: r.Tag, Device: w.deviceName[r.Device]}
		one.VendorProgram.ID = ""
		defined = append(defined, one)
	}
	program.have = entries(defined, setupProgram.name, func(i int) string { return programs[i].ID })
	if doc.VendorReleases != nil {
		program.inFile = true
		program.given = entries(*doc.VendorReleases, setupProgram.name, nil)
	}
	programIn := func(doc any) (ReleaseProgram, error) {
		in := doc.(setupProgram)
		r := ReleaseProgram{VendorProgram: in.VendorProgram, Tag: in.Tag}
		if in.ID != "" {
			return r, errors.New("a definition goes by its name here, and has no ID")
		}
		if err := r.Check(); err != nil {
			return r, err
		}
		var err error
		r.Device, err = forDevices(in.Tag, in.Device)
		return r, err
	}
	program.fits = func(doc any) error { _, err := programIn(doc); return err }
	program.save = func(was *setupEntry, doc any) error {
		r, err := programIn(doc)
		if err != nil {
			return err
		}
		if was != nil {
			r.ID = was.id
		}
		return p.SaveProgram(who, r)
	}
	program.drop = func(was setupEntry) error { return p.DeleteProgram(who, was.id) }
	out = append(out, program)

	hook := setupPart{name: "webhooks", read: areaSettings, write: areaSettings}
	hookIn := func(doc any) Webhook {
		in := doc.(setupWebhook)
		return Webhook{Name: in.Name, File: in.File, Form: in.Form, Events: slices.Clone(in.Events), Off: in.Off}
	}
	hookOut := func(w Webhook) setupWebhook { return setupWebhook{w.Name, w.File, w.Form, w.Events, w.Off} }
	var called []setupWebhook
	for _, one := range webhooks {
		called = append(called, hookOut(one))
	}
	hook.have = entries(called, func(h setupWebhook) string { return h.Name }, func(i int) string { return webhooks[i].ID })
	if doc.Webhooks != nil {
		hook.inFile = true
		given := slices.Clone(*doc.Webhooks)
		for i := range given {
			// As the portal would keep it, so that the two compare.
			if one := hookIn(given[i]); one.fits() == nil {
				given[i] = hookOut(one)
			}
		}
		w.comingHooks = map[string]bool{}
		for _, h := range *doc.Webhooks {
			w.comingHooks[h.Name] = true
		}
		hook.given = entries(given, func(h setupWebhook) string { return h.Name }, nil)
	}
	hook.fits = func(doc any) error {
		one := hookIn(doc)
		return one.fits()
	}
	hook.save = func(was *setupEntry, doc any) error {
		one := hookIn(doc)
		if was != nil {
			one.ID = was.id
		} else {
			one.Base = w.address
		}
		_, err := p.SaveWebhook(who, one)
		return err
	}
	hook.drop = func(was setupEntry) error { return p.DeleteWebhook(who, was.id) }
	out = append(out, hook)

	job := setupPart{name: "jobs", read: areaJobs, write: areaJobs}
	var planned []setupJob
	for _, j := range jobs {
		planned = append(planned, w.jobOut(j))
	}
	job.have = entries(planned, func(j setupJob) string { return j.Title }, func(i int) string { return jobs[i].ID })
	if doc.Jobs != nil {
		job.inFile = true
		var given []setupJob
		w.comingJobs = map[string]bool{}
		for _, j := range *doc.Jobs {
			given = append(given, j.tidy())
			w.comingJobs[given[len(given)-1].Title] = true
		}
		job.given = entries(given, func(j setupJob) string { return j.Title }, nil)
	}
	job.fits = func(doc any) error { _, err := w.jobIn(doc.(setupJob)); return err }
	job.save = func(was *setupEntry, doc any) error {
		j, err := w.jobIn(doc.(setupJob))
		if err != nil {
			return err
		}
		if was != nil {
			return p.ChangeJob(who, was.id, j)
		}
		return p.SaveJob(who, j)
	}
	job.drop = func(was setupEntry) error { _, err := p.JobAction(who, was.id, "delete"); return err }
	return append(out, job)
}

// jobUsing is the title of a job on a schedule that runs a script, or
// nothing.
func (p *Portal) jobUsing(script string) string {
	p.mu.Lock()
	defer p.done()
	for _, j := range p.jobs {
		if j.When != "recurring" {
			continue
		}
		for _, a := range slices.Concat(j.Pre, j.Post) {
			if a.Script == script {
				return j.Title
			}
		}
	}
	return ""
}

// setupDiffers names the fields in which two things differ, in order.
func setupDiffers(a, b any) []string {
	fields := func(v any) map[string]json.RawMessage {
		out := map[string]json.RawMessage{}
		raw, err := json.Marshal(v)
		if err == nil {
			err = json.Unmarshal(raw, &out)
		}
		if err != nil {
			panic("a section of the setup document is no JSON object: " + err.Error())
		}
		return out
	}
	x, y := fields(a), fields(b)
	var out []string
	for name := range x {
		if !bytes.Equal(x[name], y[name]) {
			out = append(out, name)
		}
	}
	for name := range y {
		if _, both := x[name]; !both {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// setupDo is one thing to be done, and with what.
type setupDo struct {
	setupChange
	part *setupPart
	was  *setupEntry
	doc  any
}

// setupPlan compares a document with the portal and looks all of it over.
// What is wrong is said all at once, each with where it is.
func setupPlan(parts []setupPart, prune bool) (do []setupDo, unnamed []setupChange, wrong []string) {
	for i := range parts {
		part := &parts[i]
		if !part.inFile {
			continue
		}
		have := map[string]*setupEntry{}
		twice := map[string]bool{}
		for at := range part.have {
			e := &part.have[at]
			twice[e.name] = have[e.name] != nil
			have[e.name] = e
		}
		named := map[string]bool{}
		for _, e := range part.given {
			say := func(why string) { wrong = append(wrong, part.name+", "+strconv.Quote(text.Clip(e.name, 80))+": "+why) }
			was := have[e.name]
			switch {
			case e.name == "":
				wrong = append(wrong, part.name+": something has no name")
				continue
			case named[e.name]:
				say("the document has this twice")
				continue
			case twice[e.name]:
				say("the portal has more than one that goes by this name: rename or delete one of them first")
				continue
			case was == nil && part.name == "settings":
				say("there is no such setting")
				continue
			}
			named[e.name] = true
			change := setupChange{Section: part.name, Name: e.name, Did: "add"}
			if was != nil {
				if change.Did, change.Fields = "change", setupDiffers(was.doc, e.doc); len(change.Fields) == 0 {
					continue
				}
			}
			if part.name == "settings" {
				at := slices.IndexFunc(settingDefs, func(d settingDef) bool { return d.Key == e.name })
				if _, err := settingDefs[at].check(e.doc.(map[string]string)["value"]); err != nil {
					say(err.Error())
					continue
				}
			}
			if part.fits != nil {
				if err := part.fits(e.doc); err != nil {
					say(err.Error())
					continue
				}
			}
			do = append(do, setupDo{change, part, was, e.doc})
		}
	}
	// What the document does not name goes last and in the other order: a job
	// before the script it runs.
	for i := range slices.Backward(parts) {
		part := &parts[i]
		if !part.inFile || part.drop == nil {
			continue
		}
		named := map[string]bool{}
		for _, e := range part.given {
			named[e.name] = true
		}
		for at := range part.have {
			e := &part.have[at]
			if named[e.name] {
				continue
			}
			gone := setupChange{Section: part.name, Name: e.name, Did: "delete"}
			if prune {
				do = append(do, setupDo{gone, part, e, nil})
			} else {
				gone.Did = "keep"
				unnamed = append(unnamed, gone)
			}
		}
	}
	return do, unnamed, wrong
}

// setupWrongMost is how many things that are wrong an answer names.
const setupWrongMost = 20

// apiSetup registers the two requests.
func (p *Portal) apiSetup(handle func(pattern, area, level string, h func(r *http.Request, v apiView) (any, int, error))) {
	may := func(v apiView, part setupPart, level string) *refusal {
		if no := v.g.refuses(part.read, levelRead, nil, v.now); no != nil {
			return no
		}
		if level == levelWrite {
			return v.g.refuses(part.write, levelWrite, nil, v.now)
		}
		return nil
	}
	handle("GET "+setupPath, areaSettings, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		if no := v.fleetWide("this is kept for the whole fleet"); no != nil {
			return nil, 0, no
		}
		w := &setupWork{p: p, v: v, who: actor(r), address: p.address(r)}
		w.look()
		out := map[string]any{}
		var leftOut []string
		for _, part := range w.parts(setupDoc{}) {
			if may(v, part, levelRead) != nil {
				leftOut = append(leftOut, part.name)
				continue
			}
			if part.name == "settings" {
				all := map[string]string{}
				for _, e := range part.have {
					all[e.name] = e.doc.(map[string]string)["value"]
				}
				out[part.name] = all
				continue
			}
			list := make([]any, 0, len(part.have))
			for _, e := range part.have {
				list = append(list, e.doc)
			}
			out[part.name] = list
		}
		if len(leftOut) > 0 {
			out["left_out"] = leftOut
		}
		return out, 0, nil
	})
	handle("PUT "+setupPath, areaSettings, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := v.fleetWide("this is kept for the whole fleet"); no != nil {
			return nil, 0, no
		}
		var doc setupDoc
		dec := json.NewDecoder(r.Body)
		// A word that is misspelled is refused: it would be left out in
		// silence otherwise, and the file would say what is not so.
		dec.DisallowUnknownFields()
		if err := dec.Decode(&doc); err != nil {
			return nil, 0, errors.New("send a document such as GET " + setupPath + " answers with: " + err.Error())
		}
		if _, err := dec.Token(); err != io.EOF {
			return nil, 0, errors.New("there is something after the end of the document")
		}
		flag := func(name string) (bool, error) {
			switch r.URL.Query().Get(name) {
			case "", "false":
				return false, nil
			case "true":
				return true, nil
			}
			return false, errors.New(name + " is true or false")
		}
		prune, err := flag("prune")
		if err != nil {
			return nil, 0, err
		}
		dry, err := flag("dry_run")
		if err != nil {
			return nil, 0, err
		}
		if !setupBusy.TryLock() {
			return nil, http.StatusConflict, errors.New("another document is being applied at this moment: try again when it is done")
		}
		defer setupBusy.Unlock()

		w := &setupWork{p: p, v: v, who: actor(r), address: p.address(r), comingScripts: map[string]bool{}, comingTags: map[string]bool{}}
		w.look()
		parts := w.parts(doc)
		for _, part := range parts {
			if !part.inFile {
				continue
			}
			if no := may(v, part, levelWrite); no != nil {
				return nil, 0, &refusal{why: "the document has the section " + part.name + ", and " + no.why}
			}
			for _, e := range part.given {
				switch part.name {
				case "scripts":
					w.comingScripts[e.name] = true
				case "tags":
					w.comingTags[e.name] = true
				}
			}
		}
		do, unnamed, wrong := setupPlan(parts, prune)
		if len(wrong) > 0 {
			more := ""
			if len(wrong) > setupWrongMost {
				more = fmt.Sprintf(" (and %d more)", len(wrong)-setupWrongMost)
				wrong = wrong[:setupWrongMost]
			}
			return nil, 0, errors.New("nothing was changed. " + strings.Join(wrong, "; ") + more)
		}
		answer := setupAnswer{DryRun: dry, Changes: []setupChange{}, NotInFile: append([]setupChange{}, unnamed...)}
		for i, one := range do {
			if !dry {
				var err error
				if one.Did == "delete" {
					err = one.part.drop(*one.was)
				} else {
					err = one.part.save(one.was, one.doc)
				}
				if err != nil {
					return nil, http.StatusConflict, fmt.Errorf("%s, %q could not be done (%s): %w. %s before it: apply the document again when that is mended, and it goes on from there",
						one.Section, one.Name, one.Did, err, text.Plural(i, "change")+" of "+strconv.Itoa(len(do))+" made")
				}
				if one.part.name == "scripts" || one.part.name == "tags" {
					// What comes next names them, by IDs they have only now.
					w.look()
				}
			}
			answer.Changes = append(answer.Changes, one.setupChange)
		}
		return answer, 0, nil
	})
}
