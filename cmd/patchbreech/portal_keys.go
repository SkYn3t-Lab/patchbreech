// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// What a key may do, where and until when.
//
// The portal is divided into areas. A key has a level in each: none, read,
// or write, which includes reading. Every endpoint of the API names the one
// area it belongs to and the level it needs, and every answer is drawn
// through an apiView, which shows a key its own devices only. Both come
// down to one function, refuses: from the key, the area, the level and the
// device, to allowed or the reason not. Nothing else in the portal decides
// what a key may do.

// The levels a key can have in an area. No level at all is no access.
const (
	levelRead  = "read"
	levelWrite = "write"
)

// The areas. areaKey is not one a person chooses: every key that works has
// it, and it is knowing what the key itself is and which devices are its
// own.
const (
	areaKey       = "key"
	areaDevices   = "devices"
	areaInstall   = "install"
	areaRestart   = "restart"
	areaScripts   = "scripts"
	areaJobs      = "jobs"
	areaInventory = "inventory"
	areaVulns     = "vulnerabilities"
	areaTags      = "tags"
	areaActivity  = "activity"
	areaOverview  = "overview"
)

// keyArea is one area: Read and Write say what that level lets a key do,
// and an empty one means the area has no such level.
type keyArea struct{ ID, Name, Read, Write string }

// keyAreas are the areas a key can be given, in the order the account page
// offers them. An area added here is no access for every key that exists:
// a key has only the levels written into it when it was made.
var keyAreas = []keyArea{
	{areaDevices, "Devices and their updates", "see the devices, the updates pending on each and the patches across them", "have a device check for updates"},
	{areaInstall, "Installing updates", "", "install updates on devices"},
	{areaRestart, "Restarting devices", "", "restart devices"},
	{areaScripts, "Saved scripts", "", "run saved scripts on devices, as steps of a job"},
	{areaJobs, "Jobs and policies", "see jobs, policies and their runs", "make, run, approve, skip, enable and disable jobs and policies"},
	{areaInventory, "Inventory", "see the hardware and the installed software of each device", ""},
	{areaVulns, "Vulnerabilities", "see the published vulnerabilities that pending updates fix", ""},
	{areaTags, "Tags", "see the tags, their rules and the devices that carry them", ""},
	{areaActivity, "Activity record", "see who did what", ""},
	{areaOverview, "Overview", "see the counts of the Overview page", ""},
}

func keyAreaOf(id string) *keyArea {
	for i := range keyAreas {
		if keyAreas[i].ID == id {
			return &keyAreas[i]
		}
	}
	return nil
}

// has reports whether the area has that level.
func (a *keyArea) has(level string) bool {
	return a != nil && (level == levelRead && a.Read != "" || level == levelWrite && a.Write != "")
}

// words are a level of this area as the account page says it.
func (a *keyArea) words(level string) string {
	switch {
	case !a.has(level):
		return "no access"
	case level == levelWrite && a.Read != "":
		return "read and write"
	}
	return level
}

// covers reports whether having one level is enough where another is
// needed. Write includes read; no level covers nothing.
func covers(have, need string) bool {
	return have != "" && (have == need || have == levelWrite)
}

// roleLevel is the highest level a role has in an area, or "" for none. It
// is the one place that says what a role may do through a key: a key's
// level in an area is compared with its owner's, and nothing about keys
// asks for a role's rank anywhere else. Today it answers from the three
// fixed roles: a viewer reads, an operator or an admin also writes.
func roleLevel(role, area string) string {
	a := keyAreaOf(area)
	switch {
	case roleRank[role] >= roleRank["operator"] && a.has(levelWrite):
		return levelWrite
	case roleRank[role] >= roleRank["viewer"] && (area == areaKey || a.has(levelRead)):
		return levelRead
	}
	return ""
}

// The three ways a key's devices are chosen.
const (
	devicesAll    = "all"
	devicesTagged = "tags"
	devicesChosen = "chosen"
)

// KeyScope is everything a key is held to. It is chosen when the key is
// made and never changed afterwards.
type KeyScope struct {
	// Grants is the level in each area, by the area's ID. An area that is
	// not here is no access.
	Grants map[string]string `json:"grants,omitempty"`
	// Devices says which devices the key is for: devicesAll, devicesTagged
	// (those carrying one of Tags) or devicesChosen (those whose ID is in
	// IDs). Anything else is no device, and a key that does nothing.
	Devices string   `json:"devices"`
	Tags    []string `json:"tags,omitempty"`
	IDs     []string `json:"ids,omitempty"`
	// Until is the last day the key works, as 2006-01-02; empty is no end.
	Until string `json:"until,omitempty"`
	// From marks a key made before areas existed, for the account page
	// only: scopeFromBefore sets it, and nothing is decided by it.
	From string `json:"from,omitempty"`
}

// How a key was kept before areas existed.
const (
	fromBeforeScopes = "before-scopes" // no scope at all: everything its owner may do
	fromActions      = "actions"       // reading everything, and chosen actions
)

// scopeFromBefore is the scope of a key kept in the earlier way, in today's
// terms: exactly what that key could do, no more and no less. The areas are
// written out and not taken from keyAreas, so that an area added later is
// not given to such a key.
func scopeFromBefore(scoped bool, may, tags []string, until string) KeyScope {
	s := KeyScope{From: fromActions, Devices: devicesAll, Until: until, Grants: map[string]string{
		areaDevices: levelRead, areaJobs: levelRead, areaInventory: levelRead, areaVulns: levelRead,
		areaTags: levelRead, areaActivity: levelRead, areaOverview: levelRead,
	}}
	if !scoped {
		may, tags, s.From = []string{"check", "install", "restart", "scripts", "jobs"}, nil, fromBeforeScopes
	}
	for _, m := range may {
		switch m {
		case "check":
			s.Grants[areaDevices] = levelWrite
		case "install":
			s.Grants[areaInstall] = levelWrite
		case "restart":
			s.Grants[areaRestart] = levelWrite
		case "scripts":
			s.Grants[areaScripts] = levelWrite
		case "jobs":
			s.Grants[areaJobs] = levelWrite
		}
	}
	if len(tags) > 0 {
		s.Devices, s.Tags = devicesTagged, append([]string{}, tags...)
	}
	return s
}

// UnmarshalJSON reads a key as it is kept now, with its scope in one
// field, and as it was kept before, when it reads the scope out of the
// fields of that time.
func (k *APIKey) UnmarshalJSON(b []byte) error {
	type plain APIKey
	var in struct {
		plain
		Scope  *KeyScope `json:"scope"`
		Scoped bool      `json:"scoped"`
		May    []string  `json:"may"`
		Tags   []string  `json:"tags"`
		Until  string    `json:"until"`
	}
	if err := json.Unmarshal(b, &in); err != nil {
		return err
	}
	*k = APIKey(in.plain)
	if in.Scope != nil {
		k.Scope = *in.Scope
	} else {
		k.Scope = scopeFromBefore(in.Scoped, in.May, in.Tags, in.Until)
	}
	return nil
}

// level is the key's level in an area: levelRead, levelWrite or "". A level
// the area does not have is none.
func (s KeyScope) level(area string) string {
	if l := s.Grants[area]; keyAreaOf(area).has(l) {
		return l
	}
	return ""
}

// limited reports whether the key is for some devices only.
func (s KeyScope) limited() bool { return s.Devices != devicesAll }

// only says which devices a key for some devices is for, for a refusal.
func (s KeyScope) only() string {
	if s.Devices == devicesTagged {
		return "devices tagged " + strings.Join(s.Tags, " or ")
	}
	return "chosen devices"
}

// apiGrant is what one request is made with: a key, and its owner's role
// at this moment.
type apiGrant struct {
	Owner, Role string
	Key         APIKey
}

// refusal is why a request is not allowed. A hidden one is about a device
// the key may not know of: it is answered as if the device did not exist.
type refusal struct {
	why    string
	hidden bool
}

func (r *refusal) Error() string { return r.why }

var errNoSuchThing = errors.New("there is nothing with that ID")

// refuses is the one place that decides. It returns nil when a key has the
// level in the area, for the device if one is given, and the reason when
// it has not. Whatever it does not know, it refuses.
func (g apiGrant) refuses(area, level string, d *Device, now time.Time) *refusal {
	s := g.Key.Scope
	if s.Until != "" && now.Format("2006-01-02") > s.Until {
		return &refusal{why: "this key ended on " + s.Until}
	}
	if s.Devices != devicesAll && s.Devices != devicesTagged && s.Devices != devicesChosen {
		return &refusal{why: "this key does not say which devices it is for, so it is for none"}
	}
	if !(area == areaKey && level == levelRead) && !keyAreaOf(area).has(level) {
		return &refusal{why: "this part of the API does not say what it needs, so no key may use it"}
	}
	// A key never does more than its owner may at this moment: the level
	// the owner's role has in the area must cover what is asked, as the
	// key's own level must.
	switch {
	case covers(roleLevel(g.Role, area), level):
	case level == levelRead:
		return &refusal{why: "this key's account has no role"}
	default:
		return &refusal{why: "this key's account has the role " + g.Role + ", and this needs the role operator"}
	}
	if area != areaKey {
		switch have := s.level(area); {
		case covers(have, level):
		case have == "":
			return &refusal{why: "this key needs the permission " + area + " at the level " + level + ", and has no access to it"}
		default:
			return &refusal{why: "this key needs the permission " + area + " at the level " + level + ", and has it at the level " + have}
		}
	}
	if d != nil {
		own := s.Devices == devicesAll || s.Devices == devicesChosen && has(s.IDs, d.ID)
		if s.Devices == devicesTagged {
			for _, t := range s.Tags {
				own = own || has(d.Tags, t)
			}
		}
		if !own {
			return &refusal{why: errNoSuchThing.Error(), hidden: true}
		}
	}
	return nil
}

// owns reports whether a device is one of the key's own.
func (g apiGrant) owns(d *Device, now time.Time) bool {
	return g.refuses(areaKey, levelRead, d, now) == nil
}

// keyNeed is one area and the level in it.
type keyNeed struct{ Area, Level string }

// jobDoes names what a job does to its devices, beyond being a job.
func jobDoes(j *Job) []keyNeed {
	var out []keyNeed
	refreshes, scripts, restarts := false, false, j.Reboot != "" && j.Reboot != "never"
	for _, a := range append(append([]Action{}, j.Pre...), j.Post...) {
		switch a.Kind {
		case "refresh":
			refreshes = true
		case "script":
			scripts = true
		case "reboot":
			restarts = true
		default:
			// A step this does not know could do anything: it needs everything.
			scripts, restarts = true, true
			out = append(out, keyNeed{areaInstall, levelWrite})
		}
	}
	switch {
	case j.Select.Mode != "" && j.Select.Mode != "none":
		out = append(out, keyNeed{areaInstall, levelWrite})
	case refreshes:
		out = append(out, keyNeed{areaDevices, levelWrite})
	}
	if restarts {
		out = append(out, keyNeed{areaRestart, levelWrite})
	}
	if scripts {
		out = append(out, keyNeed{areaScripts, levelWrite})
	}
	return out
}

// refusesJob decides whether a key may set a job going: it must have the
// level for everything the job does, and every device the job would touch
// must be one of its own. A key for chosen devices sets going only a job
// that names its devices, because one that chooses them by tag would reach
// whatever device is given the tag later.
func (g apiGrant) refusesJob(j *Job, devices []Device, now time.Time) *refusal {
	if no := g.refuses(areaKey, levelRead, nil, now); no != nil {
		return no
	}
	for _, need := range jobDoes(j) {
		if no := g.refuses(need.Area, need.Level, nil, now); no != nil {
			return no
		}
	}
	s := g.Key.Scope
	if s.Devices == devicesChosen && len(j.Tags) > 0 {
		return &refusal{why: "this key is for chosen devices only, and this job chooses its devices by tag"}
	}
	for _, d := range j.targets(devices) {
		if !g.owns(&d, now) {
			return &refusal{why: "this key is for " + s.only() + " only, and this job would reach others"}
		}
	}
	return nil
}

// seesJob reports whether a job is one the key may know of: every device
// it would touch is the key's own, and it has such a device or can never
// have another.
func (g apiGrant) seesJob(j *Job, devices []Device, now time.Time) bool {
	if !g.Key.Scope.limited() {
		return g.refuses(areaKey, levelRead, nil, now) == nil
	}
	targets := j.targets(devices)
	for _, d := range targets {
		if !g.owns(&d, now) {
			return false
		}
	}
	if len(targets) > 0 {
		return true
	}
	if len(j.Within) == 0 {
		return false
	}
	for _, t := range j.Within {
		if !has(g.Key.Scope.Tags, t) {
			return false
		}
	}
	return true
}

// apiView is everything the API answers from, as one key may see it. The
// endpoints read through it and never from the portal itself.
type apiView struct {
	p   *Portal
	g   apiGrant
	now time.Time
}

// reads reports whether the key has read access to another area than the
// one its endpoint named, for the part of an answer that belongs there.
func (v apiView) reads(area string) bool {
	return v.g.refuses(area, levelRead, nil, v.now) == nil
}

// devices are the key's devices, by name.
func (v apiView) devices() []Device {
	out := []Device{}
	for _, d := range v.p.Devices() {
		if v.g.owns(&d, v.now) {
			out = append(out, d)
		}
	}
	return out
}

func (v apiView) device(id string) (Device, bool) {
	for _, d := range v.devices() {
		if d.ID == id {
			return d, true
		}
	}
	return Device{}, false
}

// names maps the ID of each of the key's devices to its name.
func (v apiView) names() map[string]string {
	m := map[string]string{}
	for _, d := range v.devices() {
		m[d.ID] = d.Name
	}
	return m
}

func (v apiView) software(d Device) []Package {
	out := v.p.softwareOf(d.ID)
	if out == nil {
		out = []Package{}
	}
	return out
}

// jobs are the jobs the key may know of, and the runs on its devices.
func (v apiView) jobs() ([]Job, []Task) {
	all, runs, _, _, _ := v.p.snapshot()
	every := v.p.Devices()
	mine := v.names()
	jobs, tasks := []Job{}, []Task{}
	for _, j := range all {
		if v.g.seesJob(&j, every, v.now) {
			jobs = append(jobs, j)
		}
	}
	for _, t := range runs {
		if _, ok := mine[t.DeviceID]; ok || !v.g.Key.Scope.limited() {
			tasks = append(tasks, t)
		}
	}
	return jobs, tasks
}

func (v apiView) job(id string) (Job, []Task, bool) {
	jobs, tasks := v.jobs()
	for _, j := range jobs {
		if j.ID == id {
			return j, tasks, true
		}
	}
	return Job{}, nil, false
}

func (v apiView) scriptNames() map[string]string {
	_, _, scripts, _, _ := v.p.snapshot()
	m := map[string]string{}
	for _, s := range scripts {
		m[s.ID] = s.Name
	}
	return m
}

// tags are the tags the key may know of: all of them, or for a key that is
// for some devices only, the ones those devices carry.
func (v apiView) tags() []Tag {
	_, _, _, all, _ := v.p.snapshot()
	if !v.g.Key.Scope.limited() {
		return all
	}
	out := []Tag{}
	devices := v.devices()
	for _, t := range all {
		for _, d := range devices {
			if has(d.Tags, t.Name) {
				out = append(out, t)
				break
			}
		}
	}
	return out
}

// events is the activity record. It is about every device and every
// person, so a key that is for some devices only may not read it.
func (v apiView) events() ([]Event, *refusal) {
	if s := v.g.Key.Scope; s.limited() {
		return nil, &refusal{why: "this key is for " + s.only() + " only, and the activity record is about every device"}
	}
	_, _, _, _, events := v.p.snapshot()
	return events, nil
}

// start makes a job for the key, if the key may set it going. A job made
// by a key that is for tagged devices only is held to those tags for as
// long as it exists; one made by a key for chosen devices names its
// devices, which refusesJob has seen to.
func (v apiView) start(j *Job) *refusal {
	if no := v.g.refusesJob(j, v.p.Devices(), v.now); no != nil {
		return no
	}
	if s := v.g.Key.Scope; s.Devices == devicesTagged {
		j.Within = append([]string{}, s.Tags...)
	}
	return nil
}

// jobAction does something to a job, if the key may know of the job and,
// for what sets it going, may do what it does. It is decided at the moment
// the job is acted on, not before.
func (v apiView) jobAction(id, action string) error {
	_, err := v.p.JobActionIf(v.g.Owner, id, action, func(j *Job, devices []Device) error {
		if !v.g.seesJob(j, devices, v.now) {
			return errDenied
		}
		if action == "run" || action == "approve" || action == "enable" {
			if no := v.g.refusesJob(j, devices, v.now); no != nil {
				return no
			}
		}
		return nil
	})
	return err
}

// Words for the account page and the activity record.

// GrantWords are the areas the key has a level in, each with the level.
func (s KeyScope) GrantWords() string {
	var w []string
	for _, a := range keyAreas {
		if l := s.level(a.ID); l != "" {
			w = append(w, a.ID+": "+a.words(l))
		}
	}
	if len(w) == 0 {
		return "no access to anything"
	}
	return strings.Join(w, "; ")
}

// WhereWords are the key's devices. names maps a device's ID to its name;
// a chosen device that is not in it has been removed since.
func (s KeyScope) WhereWords(names map[string]string) string {
	switch s.Devices {
	case devicesAll:
		return "every device"
	case devicesTagged:
		return "devices tagged " + strings.Join(s.Tags, " or ")
	case devicesChosen:
		var w []string
		gone := 0
		for _, id := range s.IDs {
			if n, ok := names[id]; ok {
				w = append(w, n)
			} else {
				gone++
			}
		}
		sort.Strings(w)
		if gone > 0 {
			w = append(w, plural(gone, "device")+" removed since")
		}
		return "only " + strings.Join(w, ", ")
	}
	return "no device"
}

func (s KeyScope) UntilWords() string {
	if s.Until == "" {
		return "no end"
	}
	return s.Until
}

// daysLeft is how many days a key still works after today: 0 on its last
// day, less when it has ended. ok is false for a key with no end.
func (s KeyScope) daysLeft(now time.Time) (days int, ok bool) {
	last, err := time.ParseInLocation("2006-01-02", s.Until, now.Location())
	if err != nil {
		return 0, false
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	return int(math.Round(last.Sub(today).Hours() / 24)), true
}

// Ended reports whether the key's last day has passed.
func (k APIKey) Ended() bool {
	return k.Scope.Until != "" && time.Now().Format("2006-01-02") > k.Scope.Until
}

// keySoon is how close to its end a key is marked on the account page.
const keySoon = 7

// keyRow is one key as the account page lists it.
type keyRow struct {
	APIKey
	Granted     string
	Permissions []struct{ Name, Level string }
	Where       string
	Ends        string // empty, or how soon the key ends
	From        string // empty, or how a key from before areas was made
}

func keyRows(keys []APIKey, names map[string]string, now time.Time) []keyRow {
	var out []keyRow
	for _, k := range keys {
		row := keyRow{APIKey: k, Granted: k.Scope.GrantWords(), Where: k.Scope.WhereWords(names)}
		for _, a := range keyAreas {
			row.Permissions = append(row.Permissions, struct{ Name, Level string }{a.Name, a.words(k.Scope.level(a.ID))})
		}
		if days, ok := k.Scope.daysLeft(now); ok && days >= 0 && days <= keySoon {
			row.Ends = "ends in " + plural(days, "day")
			if days == 0 {
				row.Ends = "ends today"
			}
		}
		switch k.Scope.From {
		case fromBeforeScopes:
			row.From = "made before keys had a scope: it does everything you may do"
		case fromActions:
			row.From = "made before keys had permissions: it reads everything, and does what is listed"
		}
		out = append(out, row)
	}
	return out
}

// keyEnd is the last day of a key from what the form says: a number of
// days from today, a date of one's own, or no end.
func keyEnd(ends, date string, now time.Time) (string, error) {
	date = strings.TrimSpace(date)
	if ends != "date" && date != "" {
		return "", errors.New("choose a number of days, a date of your own, or no end: not a date and another of them")
	}
	switch ends {
	case "7", "30", "60", "90":
		n, _ := strconv.Atoi(ends)
		return now.AddDate(0, 0, n).Format("2006-01-02"), nil
	case "date":
		if date == "" {
			return "", errors.New("give the date of the key's last day")
		}
		return date, nil
	case "never":
		return "", nil
	}
	return "", errors.New("say when the key ends: in 7, 30, 60 or 90 days, on a date of your own, or never")
}

// checkScope makes a chosen scope tidy, or says what is wrong with it.
// devices maps the ID of every device that can be chosen to its name.
func checkScope(s KeyScope, role string, tags map[string]*Tag, devices map[string]string, now time.Time) (KeyScope, error) {
	out := KeyScope{Grants: map[string]string{}}
	for id, level := range s.Grants {
		a := keyAreaOf(id)
		switch {
		case a == nil:
			return out, errors.New("there is no permission named " + clip(id, 40))
		case level == "" || level == "none":
			continue
		case !a.has(level):
			return out, errors.New("the permission " + id + " has no level " + clip(level, 20))
		case !covers(roleLevel(role, id), level):
			return out, errors.New("your role is " + role + ", so a key of yours can only read")
		}
		out.Grants[id] = level
	}
	if len(out.Grants) == 0 {
		return out, errors.New("give the key at least one permission: with none it can do nothing")
	}
	switch s.Devices {
	case devicesAll:
		if len(s.Tags)+len(s.IDs) > 0 {
			return out, errors.New("choose every device, tags, or devices by name: not more than one of them")
		}
	case devicesTagged:
		if len(s.Tags) == 0 || len(s.IDs) > 0 {
			return out, errors.New("choose at least one tag, and no devices by name")
		}
		for _, t := range s.Tags {
			if tags[t] == nil {
				return out, errors.New("there is no tag named " + clip(t, 40))
			}
			if !has(out.Tags, t) {
				out.Tags = append(out.Tags, t)
			}
		}
		sort.Strings(out.Tags)
	case devicesChosen:
		if len(s.IDs) == 0 || len(s.Tags) > 0 {
			return out, errors.New("choose at least one device, and no tags")
		}
		for _, id := range s.IDs {
			if _, ok := devices[id]; !ok {
				return out, errors.New("there is no device with the ID " + strconv.Quote(clip(id, 40)))
			}
			if !has(out.IDs, id) {
				out.IDs = append(out.IDs, id)
			}
		}
		sort.Strings(out.IDs)
	default:
		return out, errors.New("say which devices the key is for: every device, those with chosen tags, or devices chosen by name")
	}
	out.Devices = s.Devices
	if s.Until != "" {
		day, err := time.Parse("2006-01-02", s.Until)
		if err != nil {
			return out, errors.New("the last day of a key is a date such as 2026-11-01")
		}
		out.Until = day.Format("2006-01-02")
		if out.Until < now.Format("2006-01-02") {
			return out, errors.New("the last day of a key is today or later")
		}
	}
	return out, nil
}
