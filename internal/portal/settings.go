// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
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
	// IdleMinutes signs out a browser nobody used; zero is "never".
	IdleMinutes int `json:"idle_minutes,omitempty"`
	// SecondFactor is factorRequired where every account has to have one.
	SecondFactor string `json:"second_factor,omitempty"`
	// PasswordSignIn is passwordsOff where the portal takes no passwords.
	PasswordSignIn string `json:"password_sign_in,omitempty"`
	// PasswordWords are the organization's own words, which count for
	// nothing in a new password.
	PasswordWords  string `json:"password_words,omitempty"`
	EnrollHours    int    `json:"enroll_hours,omitempty"`
	RunningHours   int    `json:"running_hours,omitempty"`
	JobHistoryDays int    `json:"job_history_days,omitempty"`
	// ApproveFrom is on how many devices a job needs a second person's yes;
	// zero is "never".
	ApproveFrom int `json:"approve_from,omitempty"`
	// The two below are rules for cleaning up; zero is "never".
	SilentEndDays  int `json:"silent_end_days,omitempty"`
	OneTimeJobDays int `json:"one_time_job_days,omitempty"`
	// Deadlines of security fixes, in days; zero is "none".
	DueExploited int `json:"due_exploited_days,omitempty"`
	DueCritical  int `json:"due_critical_days,omitempty"`
	DueHigh      int `json:"due_high_days,omitempty"`
	DueMedium    int `json:"due_medium_days,omitempty"`
	DueLow       int `json:"due_low_days,omitempty"`
	// EndedRemoveDays is a rule for cleaning up that is in force unless
	// its owner says otherwise: as kept, zero is "never set", which is its
	// default, and never is -1. cfg gives it as it is meant, never as 0.
	EndedRemoveDays int `json:"ended_remove_days,omitempty"`
	// What counts as needing attention. StuckDays is in force unless its
	// owner says otherwise, as EndedRemoveDays is.
	StuckDays      int `json:"stuck_days,omitempty"`
	SilentHours    int `json:"alert_silent_hours,omitempty"`
	UncheckedHours int `json:"alert_unchecked_hours,omitempty"`
	// Mail: the server the portal sends through, and as whom. The password
	// is not a setting: it is given in a file when the portal starts.
	MailHost     string `json:"mail_host,omitempty"`
	MailPort     int    `json:"mail_port,omitempty"`
	MailSecurity string `json:"mail_security,omitempty"`
	MailFrom     string `json:"mail_from,omitempty"`
	MailUser     string `json:"mail_user,omitempty"`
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
	// words, for a setting that is text and not one of Choices, checks
	// what was typed and gives it back as it is kept. Empty is "not set".
	words func(string) (string, error)
	// Example is shown in an empty field of such a setting.
	Example string
}

// Free says the setting is text a person types, not one of a few choices.
func (d settingDef) Free() bool { return d.words != nil }

type settingChoice struct{ Value, Label string }

// factorRequired is the setting that asks a second factor of every account.
const factorRequired = "required"

var logLevelChoices = []settingChoice{{"debug", "debug: everything, each command and request"}, {"info", "info: what happened"}, {"warn", "warn: only what went wrong or was refused"}, {"error", "error: only faults"}}

var settingDefs = []settingDef{
	{Key: "log_days", Group: "Logs", Label: "Keep logs for", Unit: "days", Default: logs.DefaultLogDays, Min: 1, Max: logs.MaxLogDays,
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
		Help: "How often every agent scans its device and reports. Zero leaves each agent on the interval it was started with, an hour unless set. A device counts as having stopped reporting once two of its intervals and five minutes have passed with no report.",
		num:  func(s *Settings) *int { return &s.AgentScanMinutes }},
	{Key: "enroll_hours", Group: "Devices", Label: "A token for adding a device lasts", Unit: "hours", Default: 24, Min: 1, Max: 720,
		Help: "How long a token for one machine lasts. It is used once, and one that nobody used stops working after this long. A token for many machines is given its own length of time when it is made.",
		num:  func(s *Settings) *int { return &s.EnrollHours }},

	{Key: "session_hours", Group: "Signing in", Label: "Stay signed in for", Unit: "hours", Default: 12, Min: 1, Max: 720,
		Help: "How long after signing in a browser has to sign in again. It applies to sign-ins from now on.",
		num:  func(s *Settings) *int { return &s.SessionHours }},
	{Key: "remember_days", Group: "Signing in", Label: "\"Remember me\" lasts", Unit: "days", Default: 30, Min: 1, Max: 365,
		Help: "How long a person who ticks \"Remember me\" when signing in stays signed in on that browser. Signing out ends it at once. The administrator token is never remembered.",
		num:  func(s *Settings) *int { return &s.RememberDays }},
	{Key: "idle_minutes", Group: "Signing in", Label: "Sign out a browser nobody has used for", Unit: "minutes", Min: 5, Max: 10080, Zero: "never",
		Help: "A browser that opened no page and sent no form for this long has to sign in again, however much of its time is left, one that is remembered too. A job's page that renews itself does not count as use. Zero never does this.",
		num:  func(s *Settings) *int { return &s.IdleMinutes }},
	{Key: "second_factor", Group: "Signing in", Label: "A second factor at the sign-in is",
		Help:    "Required: an account without one that signs in with its password sets one up before it can open any other page. A person who signs in through a sign-in provider is asked for factors there, so nothing more is asked here. API keys go on working.",
		Choices: []settingChoice{{"", "each person's own choice"}, {factorRequired, "required of every account"}},
		text:    func(s *Settings) *string { return &s.SecondFactor }},
	{Key: "password_sign_in", Group: "Signing in", Label: "People sign in with",
		Help:    "A sign-in provider alone: no account can sign in with a password, and no password can be set. Only an administrator who is signed in through a provider at that moment can choose this. The administrator token still signs in. Passwords are kept and work again if you choose them again.",
		Choices: []settingChoice{{"", "a password or a sign-in provider"}, {passwordsOff, "a sign-in provider alone"}},
		text:    func(s *Settings) *string { return &s.PasswordSignIn }},
	{Key: "password_words", Group: "Signing in", Label: "Words that count for nothing in a password", Example: "acme, rocketworks, springfield",
		Help:  "What somebody guessing would try first: the names of your organization, its products and its towns, with commas between them. A new password needs 12 characters beside them. The account's own name and address and the name patchbreech never count, listed or not.",
		words: checkPasswordWords, text: func(s *Settings) *string { return &s.PasswordWords }},
	{Key: "sign_in_failures", Group: "Signing in", Label: "Pause sign-ins from an address, or for an account, after", Unit: "failures in a minute", Default: 10, Min: 3, Max: 100,
		Help: "After this many wrong sign-ins, keys or tokens in one minute from one address, or for one account, that address or that account is refused until a minute has passed. Ten times as many from everywhere pause sign-ins for all. It slows guessing to a crawl.",
		num:  func(s *Settings) *int { return &s.SignInFailures }},

	{Key: "due_exploited_days", Group: "Deadlines", Label: "Fix a vulnerability that attackers are known to use within", Unit: "days", Min: 1, Max: 3650, Zero: "no deadline",
		Help: "How long a security update may wait on a device, counted from the first report that named it. The Patching times page counts what was fixed in time and what is late. The five deadlines install nothing: a policy does. A tag can give its devices shorter or longer ones. CISA's directive for federal agencies gives two weeks for these.",
		num:  func(s *Settings) *int { return &s.DueExploited }},
	{Key: "due_critical_days", Group: "Deadlines", Label: "Fix one rated critical within", Unit: "days", Min: 1, Max: 3650, Zero: "no deadline",
		Help: "For a security update whose worst vulnerability is rated critical.",
		num:  func(s *Settings) *int { return &s.DueCritical }},
	{Key: "due_high_days", Group: "Deadlines", Label: "Fix one rated high within", Unit: "days", Min: 1, Max: 3650, Zero: "no deadline",
		Help: "For a security update whose worst vulnerability is rated high.",
		num:  func(s *Settings) *int { return &s.DueHigh }},
	{Key: "due_medium_days", Group: "Deadlines", Label: "Fix one rated medium within", Unit: "days", Min: 1, Max: 3650, Zero: "no deadline",
		Help: "For a security update whose worst vulnerability is rated medium.",
		num:  func(s *Settings) *int { return &s.DueMedium }},
	{Key: "due_low_days", Group: "Deadlines", Label: "Fix one rated low within", Unit: "days", Min: 1, Max: 3650, Zero: "no deadline",
		Help: "For a security update whose worst vulnerability is rated low.",
		num:  func(s *Settings) *int { return &s.DueLow }},

	{Key: "approve_from", Group: "Jobs", Label: "A job waits for a second person when it is on", Unit: "devices or more", Min: 1, Max: 1000000, Zero: "never waits",
		Help: "Such a job does not run until somebody other than who made it, and other than who asked for the run, approves it on the job's page. One on a schedule is approved once, and again after it or a script it runs is changed. Zero lets one person start a job on any number of devices.",
		num:  func(s *Settings) *int { return &s.ApproveFrom }},
	{Key: "running_hours", Group: "Jobs", Label: "Give up on a device after", Unit: "hours", Default: 6, Min: 1, Max: 168,
		Help: "A device that took a job and has sent no result after this long is marked as failed, so that a roll-out is not held up for ever.",
		num:  func(s *Settings) *int { return &s.RunningHours }},
	{Key: "job_history_days", Group: "Jobs", Label: "Keep finished runs for", Unit: "days", Default: 90, Min: 7, Max: logs.MaxLogDays,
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

	{Key: "stuck_days", Group: "Watching", Label: "An update has waited too long after", Unit: "days", Default: 30, Min: 1, Max: 365, Zero: "never",
		Help: "A device on which an update has been pending for this long is counted on the Dashboard page as one where updates wait too long, whatever the reason: no policy covers it, the update is held back, or what should install it has stopped. Zero never counts any.",
		num:  func(s *Settings) *int { return &s.StuckDays }},
	{Key: "alert_silent_hours", Group: "Watching", Label: "Send mail about a device once it has been silent for", Unit: "hours", Default: 24, Min: 1, Max: 720,
		Help: "The pages call a device stopped as soon as it has missed two scans. Mail about it, to those who asked on their account page to be told when updating stops, waits this long, so that a machine switched off overnight is not news.",
		num:  func(s *Settings) *int { return &s.SilentHours }},
	{Key: "alert_unchecked_hours", Group: "Watching", Label: "Send mail about a kind of update once it could not be checked for", Unit: "hours", Default: 24, Min: 1, Max: 720,
		Help: "A package source that does not answer for an hour is not news either. Mail about a device whose scans cannot check some kind of update waits this long.",
		num:  func(s *Settings) *int { return &s.UncheckedHours }},

	{Key: "mail_host", Group: "Mail", Label: "Mail server", Example: "mail.example.org",
		Help:  "The server the portal hands its mail to: a name or an address, without the port. Left empty, the portal sends no mail. The password for it is not set here: it is a secret, given in a file when the portal is started, with --mail-password-file.",
		words: checkMailHost, text: func(s *Settings) *string { return &s.MailHost }},
	{Key: "mail_port", Group: "Mail", Label: "Its port", Unit: "", Default: 465, Min: 1, Max: 65535,
		Help: "465 is where a mail server takes mail over TLS from the first byte, and 587 where it takes it with STARTTLS.",
		num:  func(s *Settings) *int { return &s.MailPort }},
	{Key: "mail_security", Group: "Mail", Label: "The connection is protected by",
		Help:    "TLS from the first byte is what a server offers on port 465. STARTTLS begins in the clear and switches to TLS, as on port 587; the portal gives up when the server does not offer it, and sends nothing in the clear. Either way the server's certificate must be valid for its name. No protection is allowed only to a mail server on this same machine.",
		Choices: []settingChoice{{"", "TLS from the first byte"}, {"starttls", "STARTTLS"}, {"none", "nothing: this same machine only"}},
		text:    func(s *Settings) *string { return &s.MailSecurity }},
	{Key: "mail_from", Group: "Mail", Label: "Mail is sent from", Example: "patchbreech@example.org",
		Help:  "The address the portal's mail is from. Nobody reads what is sent to it unless you see to that.",
		words: checkMailFrom, text: func(s *Settings) *string { return &s.MailFrom }},
	{Key: "mail_user", Group: "Mail", Label: "Sign in to the mail server as", Example: "patchbreech@example.org",
		Help:  "The name the mail server knows the portal by. Left empty, the portal does not sign in, which few servers allow from anywhere but themselves.",
		words: checkMailUser, text: func(s *Settings) *string { return &s.MailUser }},
}

// checkMailHost is a mail server's name or address as it is kept.
func checkMailHost(s string) (string, error) {
	if len(s) > 253 || strings.ContainsAny(s, " \t/@") || strings.Contains(s, "://") {
		return "", fmt.Errorf("Give the server's name or address alone, such as mail.example.org.")
	}
	if ip := net.ParseIP(strings.Trim(s, "[]")); ip != nil {
		return ip.String(), nil
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-') {
			return "", fmt.Errorf("Give the server's name or address alone, such as mail.example.org.")
		}
	}
	return strings.ToLower(s), nil
}

// checkMailFrom is the address mail is from as it is kept.
func checkMailFrom(s string) (string, error) {
	a, err := checkEmail(s)
	if err != nil || a == "" {
		return "", fmt.Errorf("Give one email address, such as patchbreech@example.org.")
	}
	return a, nil
}

// checkPasswordWords is the list of an organization's own words as it is kept:
// in lower case, each once, with commas between them.
func checkPasswordWords(s string) (string, error) {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r' }) {
		if len(w) < 3 || len(w) > 40 {
			return "", fmt.Errorf("A word is 3 to 40 characters: %q is not.", text.Clip(w, 40))
		}
		if !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	if len(out) > 200 {
		return "", fmt.Errorf("Give at most 200 words.")
	}
	return strings.Join(out, ", "), nil
}

// checkMailUser is the name to sign in with as it is kept.
func checkMailUser(s string) (string, error) {
	if len(s) > 255 {
		return "", fmt.Errorf("That is longer than any name a mail server knows.")
	}
	for _, r := range s {
		if r < ' ' || r == 0x7f {
			return "", fmt.Errorf("A name to sign in with holds no line break or control character.")
		}
	}
	return s, nil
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
		if d.words != nil && v == "" {
			return "not set"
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
	if d.words != nil {
		if typed == "" {
			return "", nil
		}
		return d.words(typed)
	}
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
	return p.changeSettings(who, "", typed)
}

// changeSettings is ChangeSettings for a browser, whose session says which
// sign-in provider it came through.
func (p *Portal) changeSettings(who, through string, typed map[string]string) (map[string]string, error) {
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
	ends := next.PasswordSignIn == passwordsOff && before.PasswordSignIn != passwordsOff
	if ends {
		if err := p.mayEndPasswordsLocked(who, through); err != nil {
			bad["password_sign_in"] = err.Error()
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
	if ends {
		p.endPasswordSessionsLocked()
	}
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
	logs.SetDays(s.LogDays)
	level := s.LogLevel
	if level == "" {
		level = p.startLevel
	}
	if level != "" {
		logs.SetLevel(level)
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
			// Mail and MailBad are what a test message came to.
			Mail, MailBad string
		}{p.view(r, "Settings", "settings", s), groups, saved, len(bad), text.Clip(r.URL.Query().Get("mail"), 400), text.Clip(r.URL.Query().Get("mailbad"), 600)})
	}
	mux.HandleFunc("GET /settings", p.signedIn(areaSettings, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		show(w, r, s, nil, nil, r.URL.Query().Get("saved") == "1", http.StatusOK)
	}))
	mux.HandleFunc("POST /settings", p.signedIn(areaSettings, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		typed := map[string]string{}
		for _, d := range settingDefs {
			if _, given := r.PostForm[d.Key]; given {
				typed[d.Key] = text.Clip(r.PostFormValue(d.Key), 255)
			}
		}
		bad, err := p.changeSettings(actor(r), s.Through, typed)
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
	// A test message, to the address of whoever asks: the only way to know
	// that the mail settings work before a report depends on them.
	mux.HandleFunc("POST /settings/mail-test", p.signedIn(areaSettings, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		to := p.emailOf(s.User)
		said := ""
		setup, err := p.mailSetupOf()
		switch {
		case to == "":
			said = "Your account has no email address to send a test message to: sign in with an account that has one."
		case err != nil:
			said = capital(err.Error()) + "."
		default:
			text := "This is a test message from patchbreech, sent because " + actor(r) + " asked for one on the Settings page.\n\nIf you are reading it, the portal can send mail.\n"
			if err := sendMail(r.Context(), setup, letter{To: to, Subject: "Test message from patchbreech", Text: text}); err != nil {
				said = "The test message was not sent: " + err.Error() + "."
			}
		}
		p.mu.Lock()
		if said == "" {
			p.note(actor(r), "Sent a test message to "+to+" through the mail server "+setup.Host)
		} else {
			p.note(actor(r), "Tried to send a test message and could not: "+text.Clip(said, 300))
		}
		p.save()
		p.done()
		if said == "" {
			http.Redirect(w, r, "/settings?mail="+url.QueryEscape("A test message was handed to the mail server for "+to+"."), http.StatusSeeOther)
			return
		}
		http.Redirect(w, r, "/settings?mailbad="+url.QueryEscape(said), http.StatusSeeOther)
	}))
}
