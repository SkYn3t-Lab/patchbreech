// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Settings is everything about the portal that its owner may change while
// it runs. A number left at zero means "the default", so a default that a
// later version changes reaches every portal that never set its own.
type Settings struct {
	LogDays          int    `json:"log_days,omitempty"`
	LogLevel         string `json:"log_level,omitempty"`
	AgentLogLevel    string `json:"agent_log_level,omitempty"`
	AgentScanMinutes int    `json:"agent_scan_minutes,omitempty"`
	SessionHours     int    `json:"session_hours,omitempty"`
	RememberDays     int    `json:"remember_days,omitempty"`
	SignInFailures   int    `json:"sign_in_failures,omitempty"`
	EnrolHours       int    `json:"enrol_hours,omitempty"`
	RunningHours     int    `json:"running_hours,omitempty"`
	JobHistoryDays   int    `json:"job_history_days,omitempty"`
	// The two below are rules for cleaning up; zero is "never".
	SilentEndDays  int `json:"silent_end_days,omitempty"`
	OneTimeJobDays int `json:"one_time_job_days,omitempty"`
	// EndedRemoveDays is a rule for cleaning up that is in force unless
	// its owner says otherwise: as kept, zero is "never set", which is its
	// default, and never is -1. cfg gives it as it is meant, never as 0.
	EndedRemoveDays int `json:"ended_remove_days,omitempty"`
}

// A settingDef describes one setting: where it is on the page, what it
// means, and what it may be. A setting is either a whole number between
// Min and Max or one of Choices.
type settingDef struct {
	Key, Group, Label, Unit, Help string
	Default, Min, Max             int
	// Zero is what a number of zero means, for a setting where zero is a
	// choice of its own rather than "the default". A setting with both a
	// Zero and a Default is one that is in force until somebody chooses
	// zero: see defaulted and never.
	Zero    string
	Choices []settingChoice
	num     func(*Settings) *int
	text    func(*Settings) *string
}

type settingChoice struct{ Value, Label string }

var logLevelChoices = []settingChoice{{"debug", "debug: everything, each command and request"}, {"info", "info: what happened"}, {"warn", "warn: only what went wrong or was refused"}, {"error", "error: only faults"}}

var settingDefs = []settingDef{
	{Key: "log_days", Group: "Logs", Label: "Keep logs for", Unit: "days", Default: defaultLogDays, Min: 1, Max: maxLogDays,
		Help: "How long the portal's own log, each device's log and the activity record are kept. Each agent keeps its own log files for the same time. Older days are deleted, at once if you shorten this.",
		num:  func(s *Settings) *int { return &s.LogDays }},
	{Key: "log_level", Group: "Logs", Label: "The portal writes out",
		Help:    "How much of the portal's own log goes to its log files and standard output. The Logs page shows the newest lines at every level whatever this is.",
		Choices: append([]settingChoice{{"", "what it was started with"}}, logLevelChoices...),
		text:    func(s *Settings) *string { return &s.LogLevel }},
	{Key: "agent_log_level", Group: "Logs", Label: "Agents write out",
		Help:    "Turn this up to debug to have every agent write each command it runs to its own log files, without visiting any machine. An agent takes this up the next time it asks for work. What agents send to the portal is at every level whatever this is.",
		Choices: append([]settingChoice{{"", "what each was started with"}}, logLevelChoices...),
		text:    func(s *Settings) *string { return &s.AgentLogLevel }},

	{Key: "agent_scan_minutes", Group: "Devices", Label: "Agents look for updates every", Unit: "minutes", Min: 5, Max: 10080, Zero: "as each agent was started",
		Help: "How often every agent scans its device and reports. Zero leaves each agent on the interval it was started with, an hour unless set. A device counts as not reporting once two of its intervals and five minutes have passed with no report.",
		num:  func(s *Settings) *int { return &s.AgentScanMinutes }},
	{Key: "enrol_hours", Group: "Devices", Label: "A token for adding a device lasts", Unit: "hours", Default: 24, Min: 1, Max: 720,
		Help: "A token is used once. One that nobody used stops working after this long.",
		num:  func(s *Settings) *int { return &s.EnrolHours }},

	{Key: "session_hours", Group: "Signing in", Label: "Stay signed in for", Unit: "hours", Default: 12, Min: 1, Max: 720,
		Help: "How long after signing in a browser has to sign in again. It applies to sign-ins from now on.",
		num:  func(s *Settings) *int { return &s.SessionHours }},
	{Key: "remember_days", Group: "Signing in", Label: "\"Remember me\" lasts", Unit: "days", Default: 30, Min: 1, Max: 365,
		Help: "How long a person who ticks \"Remember me\" when signing in stays signed in on that browser. Signing out ends it at once. The administrator token is never remembered.",
		num:  func(s *Settings) *int { return &s.RememberDays }},
	{Key: "sign_in_failures", Group: "Signing in", Label: "Pause sign-ins after", Unit: "failures in a minute", Default: 10, Min: 3, Max: 100,
		Help: "After this many wrong sign-ins or wrong tokens in one minute, from anywhere, every sign-in is refused until a minute has passed. It slows guessing to a crawl.",
		num:  func(s *Settings) *int { return &s.SignInFailures }},

	{Key: "running_hours", Group: "Jobs", Label: "Give up on a device after", Unit: "hours", Default: 6, Min: 1, Max: 168,
		Help: "A device that took a job and has sent no result after this long is marked as failed, so that a roll-out is not held up for ever.",
		num:  func(s *Settings) *int { return &s.RunningHours }},
	{Key: "job_history_days", Group: "Jobs", Label: "Keep finished runs for", Unit: "days", Default: 90, Min: 7, Max: maxLogDays,
		Help: "How long what each device did in a job, with its output, stays on the job's page.",
		num:  func(s *Settings) *int { return &s.JobHistoryDays }},

	{Key: "silent_end_days", Group: "Cleaning up", Label: "End a device's access once it has been silent for", Unit: "days", Min: 7, Max: 3650, Zero: "never",
		Help: "A device that has sent no report for this long has its access ended, as the button on its page does: it stays in the list, marked, with everything it last reported, and its agent is refused until the device is added again. Zero never does this.",
		num:  func(s *Settings) *int { return &s.SilentEndDays }},
	{Key: "one_time_job_days", Group: "Cleaning up", Label: "Remove a job that ran once after", Unit: "days", Min: 7, Max: 3650, Zero: "never",
		Help: "A job that was made to run once, has run, and finished this long ago is removed with its runs. Recurring jobs and policies are never removed by this, nor a job with a run still open. Zero never does this.",
		num:  func(s *Settings) *int { return &s.OneTimeJobDays }},
	{Key: "ended_remove_days", Group: "Cleaning up", Label: "Remove a device once its access has been ended for", Unit: "days", Default: 30, Min: 1, Max: 3650, Zero: "never",
		Help: "A device whose access was ended this long ago is removed altogether: it leaves every list, with what it last reported, its runs in every job, and the devices it looked after. The activity record keeps what was written about it and gains a line saying it was removed. A device whose access was ended before the portal kept the day counts from the day the portal first did. Zero never removes one.",
		num:  func(s *Settings) *int { return &s.EndedRemoveDays }},
}

// neverKept is how a choice of zero is kept for a setting whose default is
// not zero: zero itself is kept for "never set".
const neverKept = -1

// defaulted says whether a number that was never set stands for the
// setting's default: every number but those whose only meaning of zero is
// the choice Zero names.
func (d settingDef) defaulted() bool {
	return d.num != nil && (d.Zero == "" || d.Default != 0)
}

// cfg returns the settings in force, with every number that was never set
// replaced by its default, and a kept "never" given as zero. Callers hold
// the lock.
func (p *Portal) cfg() Settings {
	s := p.Settings
	for _, d := range settingDefs {
		if !d.defaulted() {
			continue
		}
		switch *d.num(&s) {
		case 0:
			*d.num(&s) = d.Default
		case neverKept:
			*d.num(&s) = 0
		}
	}
	return s
}

// Cfg is cfg for callers that do not hold the lock.
func (p *Portal) Cfg() Settings {
	p.mu.Lock()
	defer p.done()
	return p.cfg()
}

// shown is a setting's value as its form field holds it.
func (d settingDef) shown(s Settings) string {
	if d.text != nil {
		return *d.text(&s)
	}
	return strconv.Itoa(*d.num(&s))
}

// described is a setting's value as a person would say it.
func (d settingDef) described(v string) string {
	if d.text != nil {
		for _, c := range d.Choices {
			if c.Value == v {
				return c.Label
			}
		}
		return v
	}
	if v == "0" && d.Zero != "" {
		return d.Zero
	}
	return v + " " + d.Unit
}

// check turns what was typed into a value, or says what is wrong with it.
func (d settingDef) check(typed string) (string, error) {
	typed = strings.TrimSpace(typed)
	if d.text != nil {
		for _, c := range d.Choices {
			if c.Value == typed {
				return typed, nil
			}
		}
		return "", fmt.Errorf("Choose one of the listed values.")
	}
	n, err := strconv.Atoi(typed)
	switch {
	case err != nil:
		return "", fmt.Errorf("This must be a whole number.")
	case n == 0 && d.Zero != "":
		return "0", nil
	case n < d.Min || n > d.Max:
		if d.Zero != "" {
			return "", fmt.Errorf("This must be 0, or between %d and %d.", d.Min, d.Max)
		}
		return "", fmt.Errorf("This must be between %d and %d.", d.Min, d.Max)
	}
	return strconv.Itoa(n), nil
}

// ChangeSettings checks every value given and, only if all of them are
// acceptable, puts them in force and records each one that changed. It
// returns what is wrong with each value that is not acceptable, by key.
// A key that is not given keeps its value.
func (p *Portal) ChangeSettings(who string, typed map[string]string) (map[string]string, error) {
	p.mu.Lock()
	defer p.done()
	bad := map[string]string{}
	next := p.cfg()
	before := p.cfg()
	for _, d := range settingDefs {
		v, given := typed[d.Key]
		if !given {
			continue
		}
		good, err := d.check(v)
		if err != nil {
			bad[d.Key] = err.Error()
			continue
		}
		if d.text != nil {
			*d.text(&next) = good
		} else {
			*d.num(&next), _ = strconv.Atoi(good)
		}
	}
	if len(bad) > 0 {
		return bad, nil
	}
	changed := 0
	for _, d := range settingDefs {
		if was, is := d.shown(before), d.shown(next); was != is {
			p.note(who, fmt.Sprintf("Changed the setting %q from %s to %s", d.Label, d.described(was), d.described(is)))
			changed++
		}
	}
	if changed == 0 {
		return nil, nil
	}
	// What equals its default is stored as "never set", and a zero that
	// was chosen where the default is another number as "never".
	for _, d := range settingDefs {
		if !d.defaulted() {
			continue
		}
		switch *d.num(&next) {
		case d.Default:
			*d.num(&next) = 0
		case 0:
			*d.num(&next) = neverKept
		}
	}
	p.Settings = next
	p.applySettings()
	return nil, p.save()
}

// ResetSettings puts every setting back to its default.
func (p *Portal) ResetSettings(who string) error {
	typed := map[string]string{}
	for _, d := range settingDefs {
		typed[d.Key] = d.shown(Settings{})
		if d.defaulted() {
			typed[d.Key] = strconv.Itoa(d.Default)
		}
	}
	_, err := p.ChangeSettings(who, typed)
	return err
}

// applySettings puts into force the settings that something outside the
// portal's own state depends on. Callers hold the lock.
func (p *Portal) applySettings() {
	p.applyLogSettings()
	p.pruneActivity(time.Now())
}

// applyLogSettings is the part of applySettings that writes nothing.
func (p *Portal) applyLogSettings() {
	s := p.cfg()
	logSetDays(s.LogDays)
	level := s.LogLevel
	if level == "" {
		level = p.startLevel
	}
	if level != "" {
		logSetLevel(level)
	}
}

// pruneActivity drops from the activity record every entry older than logs
// are kept for. Callers hold the lock.
func (p *Portal) pruneActivity(now time.Time) {
	cut := now.AddDate(0, 0, -p.cfg().LogDays)
	p.wrote(p.store.prune(cut))
	live := p.events[:0]
	for _, e := range p.events {
		if !e.At.Before(cut) {
			live = append(live, e)
		}
	}
	p.events = live
}

// webSettings serves the Settings page, for an admin.
func (p *Portal) webSettings(mux *http.ServeMux) {
	type row struct {
		settingDef
		Value, Problem, DefaultText string
		Changed                     bool
	}
	type group struct {
		Name string
		Rows []row
		// Note is said under the group's settings.
		Note string
	}
	show := func(w http.ResponseWriter, r *http.Request, s *session, typed, bad map[string]string, saved bool, status int) {
		cfg := p.Cfg()
		var groups []group
		for _, d := range settingDefs {
			if len(groups) == 0 || groups[len(groups)-1].Name != d.Group {
				groups = append(groups, group{Name: d.Group})
			}
			standard := d.shown(Settings{})
			if d.defaulted() {
				standard = strconv.Itoa(d.Default)
			}
			v := d.shown(cfg)
			changed := v != standard
			if t, ok := typed[d.Key]; ok {
				v = t // what was typed comes back, right or wrong
			}
			g := &groups[len(groups)-1]
			g.Rows = append(g.Rows, row{d, v, bad[d.Key], d.described(standard), changed})
		}
		for i := range groups {
			if groups[i].Name == "Cleaning up" {
				groups[i].Note = p.PurgePreview()
			}
		}
		if status != http.StatusOK {
			w.WriteHeader(status)
		}
		render(w, "settings.html", struct {
			view
			Groups []group
			Saved  bool
			Wrong  int
		}{p.view(r, "Settings", "settings", s), groups, saved, len(bad)})
	}
	mux.HandleFunc("GET /settings", p.signedIn(areaSettings, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		show(w, r, s, nil, nil, r.URL.Query().Get("saved") == "1", http.StatusOK)
	}))
	mux.HandleFunc("POST /settings", p.signedIn(areaSettings, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		typed := map[string]string{}
		for _, d := range settingDefs {
			if _, given := r.PostForm[d.Key]; given {
				typed[d.Key] = clip(r.PostFormValue(d.Key), 64)
			}
		}
		bad, err := p.ChangeSettings(actor(r), typed)
		if err != nil {
			http.Error(w, "The settings are in force but could not be saved: "+err.Error(), http.StatusInternalServerError)
			return
		}
		if len(bad) > 0 {
			show(w, r, s, typed, bad, false, http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/settings?saved=1", http.StatusSeeOther)
	}))
	mux.HandleFunc("POST /settings/reset", p.signedIn(areaSettings, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		if err := p.ResetSettings(actor(r)); err != nil {
			http.Error(w, "The defaults are in force but could not be saved: "+err.Error(), http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, "/settings?saved=1", http.StatusSeeOther)
	}))
}
