// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"path"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/cron"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// Script is a saved script that a job can run on a device before or after
// installing updates, or on its own.
type Script struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Shell   string    `json:"shell"` // "sh" or "powershell"
	Body    string    `json:"body"`
	Updated time.Time `json:"updated"`
}

// Action is one thing a job does besides installing updates.
type Action struct {
	Kind   string `json:"kind"`             // "refresh", "script" or "reboot"
	Script string `json:"script,omitempty"` // the script's ID, for "script"
}

// Item names one update on one kind of provider.
type Item struct {
	Provider string `json:"provider"`
	Name     string `json:"name"`
}

// Selection says which pending updates a job installs.
type Selection struct {
	// Mode is "none" (the job only runs actions), "all", "security",
	// "match" (names matching a pattern) or "manual" (the listed items).
	Mode      string   `json:"mode"`
	Providers []string `json:"providers,omitempty"` // empty means every kind
	Match     string   `json:"match,omitempty"`
	Items     []Item   `json:"items,omitempty"`
	// Only narrows the choice by what installing takes: "routine" keeps
	// what needs no restart and no person, "no-hands" what needs no person.
	Only string `json:"only,omitempty"`
	// Exclude holds patterns for the names of updates never to install.
	Exclude []string `json:"exclude,omitempty"`
	// Held is the same for the names held on the device the work is handed
	// to (portal_holds.go). It is no part of what a job chooses.
	Held []string `json:"held,omitempty"`
	// Limits are the names held to the version of something on another
	// device (portal_limits.go), no part of what a job chooses either.
	Limits []Limit `json:"limits,omitempty"`
	// Young names, as "kind|name", the updates to leave on one device
	// because they have not been pending there long enough. The portal
	// fills it in for each device when a policy that waits is launched.
	Young []string `json:"young,omitempty"`
}

// narrowing is what a selection leaves out by what installing takes:
// "routine", "no-hands" or nothing. It reads both forms, the field and the
// one joined to the mode that reaches an agent.
func (s Selection) narrowing() string {
	if _, only, joined := strings.Cut(strings.TrimSuffix(s.Mode, limitedMode), "+"); joined {
		return only
	}
	return s.Only
}

// limitedMode ends the mode of work for a device that has limits.
const limitedMode = "+limits"

// pick returns the updates a selection covers, those it would cover but for
// something blocking them, and those it leaves out because of what
// installing them takes.
//
// A job that narrows its choice reaches the agent with the narrowing joined
// to the mode, as in "security+routine". An agent too old to know about it
// sees a mode it does not recognize and installs nothing, which is the safe
// way for "only the routine ones" to fail.
func (s Selection) pick(pending []Update) (chosen, blocked, skipped []Update) {
	mode, _, _ := strings.Cut(s.Mode, "+")
	only := s.narrowing()
	kinds := map[string]bool{}
	for _, p := range s.Providers {
		kinds[p] = true
	}
	wanted := map[Item]bool{}
	for _, i := range s.Items {
		wanted[i] = true
	}
	for _, u := range pending {
		// A package whose installation did not finish is no update, and
		// no job has anything to say of it.
		if u.Unfinished || len(kinds) > 0 && !kinds[u.Provider] {
			continue
		}
		ok := false
		switch mode {
		case "all":
			ok = true
		case "security":
			ok = u.Security
		case "match":
			ok, _ = path.Match(s.Match, u.Name)
		case "manual":
			ok = wanted[Item{u.Provider, u.Name}]
		}
		switch {
		case !ok && s.heldAs(u) != "":
			// Not asked for, and named all the same: what is left out is
			// kept from coming in with something that is installed.
			skipped = append(skipped, u)
		case !ok:
		case u.Blocked != "" || u.Target == "":
			blocked = append(blocked, u)
		case !impactAllowed(only, impactOf(u)) || s.leaves(u) != "":
			skipped = append(skipped, u)
		default:
			chosen = append(chosen, u)
		}
	}
	return chosen, blocked, skipped
}

// orderMost is how many tags an order names.
const orderMost = 20

// inTurn puts a run's devices in the order they take their turn in, by the
// job's order of tags and then by name, and says which turn each has: the
// ones that share a turn work at the same time, and a turn begins when
// every device of the one before has finished cleanly.
func (j *Job) inTurn(targets []Device) []int {
	place := func(d *Device) int {
		if i := slices.IndexFunc(j.Order, func(tag string) bool { return slices.Contains(d.Tags, tag) }); i >= 0 {
			return i
		}
		return len(j.Order)
	}
	// A machine that others in the run live on goes after them.
	hosts := map[string]bool{}
	for _, host := range hostsAmong(targets) {
		hosts[host] = true
	}
	sort.Slice(targets, func(a, b int) bool {
		if x, y := place(&targets[a]), place(&targets[b]); x != y {
			return x < y
		}
		if x, y := hosts[targets[a].ID], hosts[targets[b].ID]; x != y {
			return y
		}
		return targets[a].Name < targets[b].Name
	})
	turns := make([]int, len(targets))
	for i := 1; i < len(targets); i++ {
		turns[i] = turns[i-1]
		if j.Rollout == "serial" || j.Rollout == "canary" && i == 1 || place(&targets[i]) != place(&targets[i-1]) {
			turns[i]++
		}
	}
	return turns
}

// Job is a piece of work for one or more devices: optional actions, a
// selection of updates to install, more optional actions, and when to do it.
type Job struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`

	// Which devices: those listed, plus those carrying any (or all) of the
	// tags, minus the exclusions.
	Devices        []string `json:"devices,omitempty"`
	Tags           []string `json:"tags,omitempty"`
	TagsAll        bool     `json:"tags_all,omitempty"`
	ExcludeDevices []string `json:"exclude_devices,omitempty"`
	ExcludeTags    []string `json:"exclude_tags,omitempty"`
	// Within holds a job made with an API key that is for some devices
	// only to those devices: whatever else the job says, it never touches
	// a device that carries none of these tags.
	Within []string `json:"within,omitempty"`

	Pre    []Action  `json:"pre,omitempty"`
	Select Selection `json:"select"`
	Post   []Action  `json:"post,omitempty"`

	// When is "now", "once" (at At) or "recurring" (on Cron).
	When string    `json:"when"`
	At   time.Time `json:"at,omitempty"`
	Cron string    `json:"cron,omitempty"`
	// WindowMinutes: a device that has not started the work this long after
	// it was due does not start it at all. Zero means a day.
	WindowMinutes int `json:"window_minutes,omitempty"`

	// Rollout is how a run spreads over its devices: "" for all at once,
	// "serial" for one device at a time, "canary" for one device first and
	// then the rest together. A roll-out stops at the first device that does
	// not finish cleanly.
	Rollout string `json:"rollout,omitempty"`
	// Order is tags, first to last: the devices with the first one take
	// their turn before those with the second, and devices with none of
	// them come after all of those.
	Order []string `json:"order,omitempty"`

	Reboot            string `json:"reboot"` // "never", "if-required" or "always"
	ContinueOnFailure bool   `json:"continue_on_failure,omitempty"`
	Retries           int    `json:"retries,omitempty"`
	RetryDelay        int    `json:"retry_delay,omitempty"` // seconds

	// Policy marks a job that stands and patches by itself. MinAgeDays is
	// how long an update must have been pending on a device before the
	// policy installs it there. Approve makes each run wait for a person,
	// and Awaiting is since when it has been waiting.
	Policy     bool      `json:"policy,omitempty"`
	MinAgeDays int       `json:"min_age_days,omitempty"`
	Approve    bool      `json:"approve,omitempty"`
	Awaiting   time.Time `json:"awaiting,omitempty"`

	// Trouble is why a policy is not doing its work, as watch.go keeps it,
	// and TroubleSince since when; both empty while it does.
	Trouble      string    `json:"trouble,omitempty"`
	TroubleSince time.Time `json:"trouble_since,omitempty"`

	Enabled bool      `json:"enabled"`
	Created time.Time `json:"created"`
	LastRun time.Time `json:"last_run,omitempty"`
	Runs    int       `json:"runs,omitempty"`
}

// Step is one instruction sent to an agent. There are five kinds and no
// others; a script step carries its text and runs only on a device whose
// agent was started with scripts allowed.
type Step struct {
	Kind       string     `json:"kind"` // "scan", "refresh", "script", "check", "apply" or "reboot"
	Name       string     `json:"name,omitempty"`
	Shell      string     `json:"shell,omitempty"`
	Body       string     `json:"body,omitempty"`
	Select     *Selection `json:"select,omitempty"`
	IfRequired bool       `json:"if_required,omitempty"`
	// Repair is, for a "check", the script to run when the first one says
	// that something does not hold; the first one then runs again.
	RepairShell string `json:"repair_shell,omitempty"`
	Repair      string `json:"repair,omitempty"`
}

// ItemResult is what happened to one update.
type ItemResult struct {
	Provider string `json:"provider"`
	Name     string `json:"name"`
	From     string `json:"from,omitempty"`
	To       string `json:"to,omitempty"`
	Status   string `json:"status"` // "installed", "failed", "unconfirmed", "blocked" or "left"
	Detail   string `json:"detail,omitempty"`
}

// noRestartWords is what a restart step says when it found no restart
// required and so began none. The portal counts a restart by it.
const noRestartWords = "No restart is required."

// StepResult is what happened to one step.
type StepResult struct {
	Kind   string       `json:"kind"`
	Name   string       `json:"name,omitempty"`
	Status string       `json:"status"` // "ok", "failed", "refused", "skipped" or "aborted"
	Exit   int          `json:"exit,omitempty"`
	Output string       `json:"output,omitempty"`
	Items  []ItemResult `json:"items,omitempty"`
}

// Task is one job on one device, once.
type Task struct {
	ID       string `json:"id"`
	JobID    string `json:"job_id"`
	JobTitle string `json:"job_title"`
	DeviceID string `json:"device_id"`
	// Target names the device to work on when it is one an agent looks after
	// rather than the agent's own machine. The portal fills it in on hand-over.
	Target string `json:"target,omitempty"`

	Created  time.Time `json:"created"`
	NotAfter time.Time `json:"not_after"`
	Started  time.Time `json:"started,omitempty"`
	Finished time.Time `json:"finished,omitempty"`

	// State is "held", "queued", "running", "done", "failed", "aborted",
	// "timed-out", "canceled" or "skipped". A held run waits for the devices
	// before it in a roll-out; a skipped one never started because one of
	// them did not finish cleanly.
	State string `json:"state"`
	// Run names the launch this belongs to, Wave its turn in that launch's
	// roll-out, and Window how many seconds it has to start once its turn
	// comes.
	Run    string `json:"run,omitempty"`
	Wave   int    `json:"wave,omitempty"`
	Window int    `json:"window,omitempty"`
	// After is the runs this one waits for, by their IDs: those of the
	// guests of the machine it is for (portal_together.go).
	After []string `json:"after,omitempty"`
	// Check is the check tied to a package that this run is of, by its ID.
	// Such a run belongs to no job.
	Check string `json:"check,omitempty"`

	Steps             []Step       `json:"steps"`
	ContinueOnFailure bool         `json:"continue_on_failure,omitempty"`
	Retries           int          `json:"retries,omitempty"`
	RetryDelay        int          `json:"retry_delay,omitempty"`
	Results           []StepResult `json:"results,omitempty"`
}

// Event is one line of the activity log.
type Event struct {
	At   time.Time `json:"at"`
	Who  string    `json:"who"` // an account, "administrator", "portal" or a device name
	What string    `json:"what"`
}

// targets returns the devices a job applies to.
func (j *Job) targets(devices []Device) []Device {
	has := func(list []string, v string) bool {
		for _, x := range list {
			if x == v {
				return true
			}
		}
		return false
	}
	tagged := func(d Device, tags []string, all bool) bool {
		if len(tags) == 0 {
			return false
		}
		n := 0
		for _, t := range tags {
			if has(d.Tags, t) {
				n++
			}
		}
		if all {
			return n == len(tags)
		}
		return n > 0
	}
	var out []Device
	for _, d := range devices {
		if d.Revoked || has(j.ExcludeDevices, d.ID) || tagged(d, j.ExcludeTags, false) {
			continue
		}
		if len(j.Within) > 0 && !tagged(d, j.Within, false) {
			continue
		}
		if has(j.Devices, d.ID) || tagged(d, j.Tags, j.TagsAll) {
			out = append(out, d)
		}
	}
	return out
}

// steps turns a job into the instructions for one device.
func (j *Job) steps(scripts map[string]*Script) []Step {
	var out []Step
	add := func(actions []Action) {
		for _, a := range actions {
			switch a.Kind {
			case "refresh":
				out = append(out, Step{Kind: "refresh", Name: "Refresh package lists"})
			case "reboot":
				out = append(out, Step{Kind: "reboot", Name: "Restart"})
			case "script":
				if s := scripts[a.Script]; s != nil {
					out = append(out, Step{Kind: "script", Name: s.Name, Shell: s.Shell, Body: s.Body})
				}
			}
		}
	}
	add(j.Pre)
	if j.Select.Mode != "" && j.Select.Mode != "none" {
		sel := j.Select.wire()
		out = append(out, Step{Kind: "apply", Name: "Install updates", Select: &sel})
	}
	add(j.Post)
	switch j.Reboot {
	case "always":
		out = append(out, Step{Kind: "reboot", Name: "Restart"})
	case "if-required":
		out = append(out, Step{Kind: "reboot", Name: "Restart if required", IfRequired: true})
	}
	if len(out) == 0 {
		out = append(out, Step{Kind: "scan", Name: "Check for updates"})
	}
	return out
}

// due reports whether a job should start now.
func (j *Job) due(now time.Time) bool {
	if !j.Enabled {
		return false
	}
	switch j.When {
	case "now":
		return j.LastRun.IsZero()
	case "once":
		return j.LastRun.IsZero() && !now.Before(j.At)
	case "recurring":
		next := j.next()
		return !next.IsZero() && !now.Before(next)
	}
	return false
}

// next is when a recurring job runs next, or the zero time.
func (j *Job) next() time.Time {
	if j.When != "recurring" || !j.Enabled {
		return time.Time{}
	}
	c, err := cron.Parse(cronSix(j.Cron))
	if err != nil {
		return time.Time{}
	}
	from := j.LastRun
	if from.IsZero() {
		from = j.Created
	}
	return c.Next(from)
}

// cronSix accepts the usual five-field form as well as the six-field one.
func cronSix(spec string) string {
	if len(strings.Fields(spec)) == 5 {
		return "0 " + spec
	}
	return spec
}

func splitList(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\t' }) {
		f = text.Clip(strings.ToLower(strings.TrimSpace(f)), 40)
		if f != "" && !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	sort.Strings(out)
	return out
}
