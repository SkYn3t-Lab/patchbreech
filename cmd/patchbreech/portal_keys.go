// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"errors"
	"sort"
	"strings"
	"time"
)

// What a key may do, where and until when.
//
// Every endpoint of the API states the one thing it needs, and every answer
// is drawn through an apiView, which shows a key its own devices only. Both
// come down to one function, refuses: from the key, what is asked and the
// device it is asked of, to allowed or the reason not. Nothing else in the
// portal decides what a key may do.

// The things an endpoint can need. Reading is needed by all of them.
const (
	needRead    = "read"
	needCheck   = "check"
	needInstall = "install"
	needRestart = "restart"
	needScripts = "scripts"
	needJobs    = "jobs"
)

// keyActions are the things a key can be allowed besides reading, in the
// order the account page offers them, each in the words a refusal uses.
var keyActions = []struct{ ID, Words string }{
	{needCheck, "check devices for updates"},
	{needInstall, "install updates"},
	{needRestart, "restart devices"},
	{needScripts, "run saved scripts on devices"},
	{needJobs, "make, change and run jobs and policies"},
}

func keyActionWords(id string) string {
	for _, a := range keyActions {
		if a.ID == id {
			return a.Words
		}
	}
	return ""
}

// KeyScope is what a person chooses when making a key.
type KeyScope struct {
	May   []string // from keyActions; none means the key only reads
	Tags  []string // none means every device
	Until string   // the last day the key works, as 2006-01-02; empty means no end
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

// refuses is the one place that decides. It returns nil when a key may do
// what is needed, on the device if one is given, and the reason when it
// may not. Whatever it does not know, it refuses.
func (g apiGrant) refuses(need string, d *Device, now time.Time) *refusal {
	k := g.Key
	if k.Until != "" && now.Format("2006-01-02") > k.Until {
		return &refusal{why: "this key ended on " + k.Until}
	}
	switch need {
	case needRead:
		if roleRank[g.Role] < roleRank["viewer"] {
			return &refusal{why: "this key's account has no role"}
		}
	case needCheck, needInstall, needRestart, needScripts, needJobs:
		// A key never does more than its owner may at this moment.
		if roleRank[g.Role] < roleRank["operator"] {
			return &refusal{why: "this key's account has the role " + g.Role + ", and this needs the role operator"}
		}
		if k.Scoped && !has(k.May, need) {
			return &refusal{why: "this key may not " + keyActionWords(need)}
		}
	default:
		return &refusal{why: "this part of the API does not say what it needs, so no key may use it"}
	}
	if d != nil && k.Scoped && len(k.Tags) > 0 {
		for _, t := range k.Tags {
			if has(d.Tags, t) {
				return nil
			}
		}
		return &refusal{why: errNoSuchThing.Error(), hidden: true}
	}
	return nil
}

// limited reports whether the key is for some devices only.
func (g apiGrant) limited() bool { return g.Key.Scoped && len(g.Key.Tags) > 0 }

// jobDoes names what a job does to its devices, beyond being a job.
func jobDoes(j *Job) []string {
	var out []string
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
			out = append(out, needInstall)
		}
	}
	switch {
	case j.Select.Mode != "" && j.Select.Mode != "none":
		out = append(out, needInstall)
	case refreshes:
		out = append(out, needCheck)
	}
	if restarts {
		out = append(out, needRestart)
	}
	if scripts {
		out = append(out, needScripts)
	}
	return out
}

// refusesJob decides whether a key may set a job going: it must be allowed
// everything the job does, and every device the job would touch must be
// one of its own.
func (g apiGrant) refusesJob(j *Job, devices []Device, now time.Time) *refusal {
	for _, need := range append([]string{needRead}, jobDoes(j)...) {
		if no := g.refuses(need, nil, now); no != nil {
			return no
		}
	}
	for _, d := range j.targets(devices) {
		if g.refuses(needRead, &d, now) != nil {
			return &refusal{why: "this key is for devices tagged " + strings.Join(g.Key.Tags, " or ") + " only, and this job would reach others"}
		}
	}
	return nil
}

// seesJob reports whether a job is one the key may know of: every device
// it would touch is the key's own, and it has such a device or can never
// have another.
func (g apiGrant) seesJob(j *Job, devices []Device, now time.Time) bool {
	if !g.limited() {
		return g.refuses(needRead, nil, now) == nil
	}
	targets := j.targets(devices)
	for _, d := range targets {
		if g.refuses(needRead, &d, now) != nil {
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
		if !has(g.Key.Tags, t) {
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

// devices are the key's devices, by name.
func (v apiView) devices() []Device {
	out := []Device{}
	for _, d := range v.p.Devices() {
		if v.g.refuses(needRead, &d, v.now) == nil {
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
		if _, ok := mine[t.DeviceID]; ok || !v.g.limited() {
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
	if !v.g.limited() {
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
	if v.g.limited() {
		return nil, &refusal{why: "this key is for devices tagged " + strings.Join(v.g.Key.Tags, " or ") + " only, and the activity record is about every device"}
	}
	_, _, _, _, events := v.p.snapshot()
	return events, nil
}

// start makes a job for the key, if the key may set it going. A job made
// by a key that is for some devices only is held to those devices for as
// long as it exists.
func (v apiView) start(j *Job) *refusal {
	if no := v.g.refusesJob(j, v.p.Devices(), v.now); no != nil {
		return no
	}
	if v.g.limited() {
		j.Within = append([]string{}, v.g.Key.Tags...)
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

// Words for the account page, the activity record and GET /api/v2.

func (k APIKey) MayWords() string {
	if !k.Scoped {
		return "everything you may do"
	}
	if len(k.May) == 0 {
		return "read only"
	}
	var w []string
	for _, a := range keyActions {
		if has(k.May, a.ID) {
			w = append(w, a.Words)
		}
	}
	return "read; " + strings.Join(w, "; ")
}

func (k APIKey) WhereWords() string {
	if !k.Scoped || len(k.Tags) == 0 {
		return "every device"
	}
	return "devices tagged " + strings.Join(k.Tags, " or ")
}

func (k APIKey) UntilWords() string {
	if k.Until == "" {
		return "no end"
	}
	return k.Until
}

// Ended reports whether the key's last day has passed.
func (k APIKey) Ended() bool {
	return k.Until != "" && time.Now().Format("2006-01-02") > k.Until
}

// checkScope makes a chosen scope tidy, or says what is wrong with it.
func checkScope(s KeyScope, role string, tags map[string]*Tag, now time.Time) (KeyScope, error) {
	var out KeyScope
	for _, a := range keyActions {
		if has(s.May, a.ID) {
			out.May = append(out.May, a.ID)
		}
	}
	if len(out.May) != len(s.May) {
		return out, errors.New("a key may check, install, restart, and work with jobs: nothing else")
	}
	if len(out.May) > 0 && roleRank[role] < roleRank["operator"] {
		return out, errors.New("your role is " + role + ", so a key of yours can only read")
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
