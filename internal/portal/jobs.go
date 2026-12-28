// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/cron"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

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
	// How many devices a turn of a "canary" roll-out takes.
	size := func(turn int) int {
		switch {
		case turn == 0:
			return max(j.StepFirst, 1)
		case j.StepShare > 0:
			return max((len(targets)*j.StepShare+99)/100, 1)
		}
		return len(targets)
	}
	turns := make([]int, len(targets))
	in := 1
	for i := 1; i < len(targets); i++ {
		turns[i] = turns[i-1]
		if j.Rollout == "serial" || j.Rollout == "canary" && in >= size(turns[i]) || place(&targets[i]) != place(&targets[i-1]) {
			turns[i]++
			in = 0
		}
		in++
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

	Pre    []model.Action  `json:"pre,omitempty"`
	Select model.Selection `json:"select"`
	Post   []model.Action  `json:"post,omitempty"`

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

	// StepFirst and StepShare size the steps of a "canary" roll-out:
	// StepFirst devices go first (0 is one), then StepShare percent of the
	// devices at a time (0 is all the rest). StepWait is how many minutes
	// pass between one turn's end and the next one's start.
	StepFirst int `json:"step_first,omitempty"`
	StepShare int `json:"step_share,omitempty"`
	StepWait  int `json:"step_wait,omitempty"`
	// AfterJob is a job whose latest run must have finished, with at least
	// AfterPercent of its devices succeeding, before this one starts.
	AfterJob     string `json:"after_job,omitempty"`
	AfterPercent int    `json:"after_percent,omitempty"`
	// Until is how long the latest run also takes in devices that join
	// later or come back after being away (steps.go).
	Until time.Time `json:"take_until,omitzero"`
	// Spread gives each device a start time of its own inside the window.
	Spread bool `json:"spread,omitempty"`
	// AheadHours is how long before the job is due its devices download
	// what it will install.
	AheadHours int `json:"ahead_hours,omitempty"`
	// WarnMinutes is the countdown shown to a person signed in before a
	// restart, and Defers how often they may put it off by an hour.
	WarnMinutes int `json:"warn_minutes,omitempty"`
	Defers      int `json:"defers,omitempty"`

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

	// By is who made the job or last changed it, and Changed when. AskedBy
	// is who asked for the run that waits, if a person did. Approved is what
	// the job did when a second person said yes to it, as sumOf tells it,
	// and ApprovedBy who that was (approvals.go).
	By         string    `json:"by,omitempty"`
	Changed    time.Time `json:"changed,omitempty"`
	AskedBy    string    `json:"asked_by,omitempty"`
	Approved   string    `json:"approved,omitempty"`
	ApprovedBy string    `json:"approved_by,omitempty"`

	// TellAccounts are accounts sent mail, and TellWebhooks the IDs of
	// webhooks called, when a run starts and ends. TellBase is the portal's
	// address for the links, Outbox the mail that still waits, and
	// TellProblem why the last of it could not be sent (tells.go).
	TellAccounts []string    `json:"tell_accounts,omitempty"`
	TellWebhooks []string    `json:"tell_webhooks,omitempty"`
	TellBase     string      `json:"tell_base,omitempty"`
	Outbox       []jobLetter `json:"outbox,omitempty"`
	TellProblem  string      `json:"tell_problem,omitempty"`

	// CoOwners are accounts that may run, approve, skip, turn on and off
	// this job or policy, and cancel its runs, without the permission to do
	// so to every job (coowners.go).
	CoOwners []string `json:"co_owners,omitempty"`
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
func (j *Job) steps(scripts map[string]*model.Script) []model.Step {
	var out []model.Step
	add := func(actions []model.Action) {
		for _, a := range actions {
			switch a.Kind {
			case "refresh":
				out = append(out, model.Step{Kind: "refresh", Name: "Refresh package lists"})
			case "reboot":
				out = append(out, model.Step{Kind: "reboot", Name: "Restart"})
			case "install", "uninstall", "rollback":
				words := a.Words()
				out = append(out, model.Step{Kind: a.Kind, Name: strings.ToUpper(words[:1]) + words[1:], Source: a.Source, Package: a.Name, Version: a.Version})
			case "script":
				if s := scripts[a.Script]; s != nil {
					out = append(out, model.Step{Kind: "script", Name: s.Name, Shell: s.Shell, Body: s.Body})
				}
			}
		}
	}
	add(j.Pre)
	if j.Select.Mode != "" && j.Select.Mode != "none" {
		sel := j.Select.Wire()
		out = append(out, model.Step{Kind: "apply", Name: "Install updates", Select: &sel})
	}
	add(j.Post)
	switch j.Reboot {
	case "always":
		out = append(out, model.Step{Kind: "reboot", Name: "Restart"})
	case "if-required":
		out = append(out, model.Step{Kind: "reboot", Name: "Restart if required", IfRequired: true})
	}
	if len(out) == 0 {
		out = append(out, model.Step{Kind: "scan", Name: "Check for updates"})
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
