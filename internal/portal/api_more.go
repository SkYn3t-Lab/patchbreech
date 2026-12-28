// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// What the Settings and Logs pages do, for a program: the settings read
// and changed, put back to their defaults and the mail among them tried,
// and a day of the portal's log or of a device's. Each asks for the
// permission its page asks for. None of it is one device's, so a key that
// is for some devices only is refused all of it.

// apiSetting is one setting as the API gives it: what it is called on the
// page, its value as text, the value it has when nobody chose one, and
// what it can be.
type apiSetting struct {
	Key     string            `json:"key"`
	Group   string            `json:"group"`
	Label   string            `json:"label"`
	Unit    string            `json:"unit,omitempty"`
	Value   string            `json:"value"`
	Default string            `json:"default"`
	Changed bool              `json:"changed"`
	Least   *int              `json:"least,omitempty"`
	Most    *int              `json:"most,omitempty"`
	Choices map[string]string `json:"choices,omitempty"`
}

// apiSettingIn is a setting's new value, as text. An empty text is a value
// too, so one that was not sent is told from it.
type apiSettingIn struct {
	Value *string `json:"value"`
}

// apiMailTest is what a test message came to.
type apiMailTest struct {
	To  string `json:"to"`
	Did string `json:"did"`
}

// apiLog is a day of a log: whose it is, the day, the days there are, the
// level asked for and the lines, oldest first.
type apiLog struct {
	Of     string   `json:"of"`
	Device string   `json:"device,omitempty"`
	Day    string   `json:"day"`
	Days   []string `json:"days"`
	Level  string   `json:"level"`
	Lines  []string `json:"lines"`
}

// apiLogMost is how many lines of a log one answer holds at most.
const apiLogMost = 2000

// apiReport is a report made on a schedule: whose it is, the page it is
// the spreadsheet of and what that page is narrowed by, when it is made,
// how many of what it made are kept, and what it made, newest first.
type apiReport struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Owner   string    `json:"owner"`
	Mine    bool      `json:"mine"`
	Page    string    `json:"page"`
	Query   string    `json:"query,omitempty"`
	Every   string    `json:"every"`
	Weekday int       `json:"weekday"`
	Day     int       `json:"day"`
	Hour    int       `json:"hour"`
	Keep    int       `json:"keep"`
	Off     bool      `json:"off"`
	Mail    bool      `json:"mail"`
	Attach  bool      `json:"attach"`
	Created time.Time `json:"created"`
	// Last is when it was last made or tried, Problem why that time made
	// nothing, and MailProblem why its last mail was not sent.
	Last        *time.Time      `json:"last,omitempty"`
	Problem     string          `json:"problem,omitempty"`
	MailProblem string          `json:"mail_problem,omitempty"`
	Made        []apiReportMade `json:"made"`
}

// apiReportMade is one making of a report: when, how many lines its
// spreadsheet has under the heading and how many bytes it is.
type apiReportMade struct {
	At    time.Time `json:"at"`
	Lines int       `json:"lines"`
	Size  int       `json:"size"`
}

// apiReportIn is a report to set up. Without an hour it is refused, since
// midnight is an hour too.
type apiReportIn struct {
	Name    string `json:"name"`
	Page    string `json:"page"`
	Query   string `json:"query"`
	Every   string `json:"every"`
	Weekday int    `json:"weekday"`
	Day     int    `json:"day"`
	Hour    *int   `json:"hour"`
	Keep    int    `json:"keep"`
	Mail    bool   `json:"mail"`
	Attach  bool   `json:"attach"`
}

// apiSettings is every setting as it stands.
func (p *Portal) apiSettings() []apiSetting {
	cfg := p.Cfg()
	out := make([]apiSetting, 0, len(settingDefs))
	for _, d := range settingDefs {
		standard := d.shown(Settings{})
		if d.defaulted() {
			standard = strconv.Itoa(d.Default)
		}
		s := apiSetting{Key: d.Key, Group: d.Group, Label: d.Label, Unit: d.Unit, Value: d.shown(cfg), Default: standard}
		s.Changed = s.Value != s.Default
		if d.num != nil && len(d.Choices) == 0 {
			least, most := d.Min, d.Max
			s.Least, s.Most = &least, &most
		}
		if len(d.Choices) > 0 {
			s.Choices = map[string]string{}
			for _, c := range d.Choices {
				s.Choices[c.Value] = c.Label
			}
		}
		out = append(out, s)
	}
	return out
}

// apiMore registers those requests.
func (p *Portal) apiMore(handle func(pattern, area, level string, h func(r *http.Request, v apiView) (any, int, error))) {
	whole := func(v apiView) *refusal { return v.fleetWide("this is kept for the whole fleet") }

	handle("GET /api/v2/settings", areaSettings, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		return p.apiSettings(), 0, nil
	})
	// One setting at a time, by its key: the value is text, as the page
	// takes it, and is checked as the page checks it.
	handle("PUT /api/v2/settings/{key}", areaSettings, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		key := r.PathValue("key")
		at := slices.IndexFunc(settingDefs, func(d settingDef) bool { return d.Key == key })
		if at < 0 {
			return nil, http.StatusNotFound, errors.New("there is no setting called " + strconv.Quote(key) + ": GET /api/v2/settings lists them")
		}
		var in apiSettingIn
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Value == nil {
			return nil, 0, errors.New(`send the value as text in a JSON object, such as {"value": "8"}`)
		}
		if _, err := settingDefs[at].check(*in.Value); err != nil {
			return nil, 0, errors.New("nothing was changed. " + err.Error())
		}
		bad, err := p.ChangeSettings(actor(r), map[string]string{key: *in.Value})
		if err != nil {
			return nil, http.StatusInternalServerError, errors.New("the setting is in force but could not be saved: " + err.Error())
		}
		if bad[key] != "" {
			return nil, 0, errors.New("nothing was changed. " + bad[key])
		}
		all := p.apiSettings()
		return all[slices.IndexFunc(all, func(s apiSetting) bool { return s.Key == key })], 0, nil
	})
	handle("POST /api/v2/settings/reset", areaSettings, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		if err := p.ResetSettings(actor(r)); err != nil {
			return nil, http.StatusInternalServerError, errors.New("the defaults are in force but could not be saved: " + err.Error())
		}
		return p.apiSettings(), 0, nil
	})
	// A test message goes to the address of the account the key is of: the
	// only way to know that the mail settings work before a report depends
	// on them.
	handle("POST /api/v2/settings/mail-test", areaSettings, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		to := p.emailOf(actor(r))
		if to == "" {
			return nil, 0, errors.New("the account this key is of has no email address to send a test message to")
		}
		setup, err := p.mailSetupOf()
		if err != nil {
			return nil, 0, err
		}
		text := "This is a test message from patchbreech, sent because " + actor(r) + " asked for one through the API.\n\nIf you are reading it, the portal can send mail.\n"
		if err := sendMail(r.Context(), setup, letter{To: to, Subject: "Test message from patchbreech", Text: text}); err != nil {
			return nil, http.StatusBadGateway, errors.New("the test message was not sent: " + err.Error())
		}
		p.mu.Lock()
		p.note(actor(r), "Sent a test message to "+to)
		p.done()
		return apiMailTest{To: to, Did: "handed to the mail server"}, 0, nil
	})

	// The portal's log, or with of a device's: the day asked for, or the
	// newest there is. now is what the portal holds in memory, which is
	// the last hour or so at every level.
	handle("GET /api/v2/logs", areaLogs, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		q := r.URL.Query()
		out := apiLog{Of: "portal", Level: q.Get("level"), Day: q.Get("day")}
		if _, ok := logs.Levels[out.Level]; !ok || out.Level == "fatal" {
			if out.Level != "" {
				return nil, 0, errors.New(`"level" is debug, info, warn or error`)
			}
			out.Level = "info"
		}
		name := "portal"
		if id := q.Get("of"); id != "" {
			d, ok := v.device(id)
			if !ok {
				return nil, http.StatusNotFound, errNoSuchThing
			}
			name, out.Of, out.Device = "device-"+d.ID, d.Name, d.ID
		}
		out.Days = logs.DaysOf(name)
		if out.Days == nil {
			out.Days = []string{}
		}
		most := apiLogMost
		if n, err := strconv.Atoi(q.Get("limit")); err == nil && n > 0 && n < most {
			most = n
		}
		switch {
		case out.Day == "now" || out.Day == "" && out.Device == "":
			if out.Device != "" {
				return nil, 0, errors.New(`"now" is the portal's own log: a device's is asked for by its day`)
			}
			out.Day, out.Lines = "now", logs.Tail(0, out.Level)
			if len(out.Lines) > most {
				out.Lines = out.Lines[len(out.Lines)-most:]
			}
		case out.Day == "" && len(out.Days) == 0:
			out.Lines = []string{}
		default:
			if out.Day == "" {
				out.Day = out.Days[0]
			}
			if !slices.Contains(out.Days, out.Day) {
				return nil, http.StatusNotFound, errors.New("there is no log of that day: the days there are come with every answer, as days")
			}
			out.Lines = logs.Read(name, out.Day, out.Level, most)
		}
		if out.Lines == nil {
			out.Lines = []string{}
		}
		return out, 0, nil
	})

	// Reports made on a schedule. A report is an account's: a key sets up,
	// makes now, turns off and removes those of the account it is of, and
	// sees the others of the pages it may read.
	report := func(v apiView, rep Scheduled, owner string, made []reportResult) apiReport {
		out := apiReport{ID: rep.ID, Name: rep.Name, Page: rep.Page, Query: rep.Query, Every: rep.Every, Weekday: rep.Weekday, Day: rep.Day,
			Hour: rep.Hour, Keep: rep.Keep, Off: rep.Off, Mail: rep.Mail, Attach: rep.Attach, Owner: owner, Mine: owner == v.g.Owner, Created: rep.Created,
			Problem: rep.Problem, MailProblem: rep.MailProblem, Made: []apiReportMade{}}
		if !rep.Last.IsZero() {
			last := rep.Last
			out.Last = &last
		}
		for _, m := range made {
			out.Made = append(out.Made, apiReportMade{At: m.Made, Lines: m.Lines, Size: m.Size})
		}
		return out
	}
	reports := func(v apiView) ([]apiReport, error) {
		type one struct {
			rep   Scheduled
			owner string
		}
		var found []one
		var ids []string
		p.mu.Lock()
		for _, a := range p.accounts {
			for _, rep := range a.Reports {
				if sheet, ok := reportSheets[rep.Page]; ok && v.reads(sheet.area) {
					found = append(found, one{rep, a.Name})
					ids = append(ids, rep.ID)
				}
			}
		}
		p.done()
		made, err := p.store.reportResults(ids)
		if err != nil {
			return nil, err
		}
		sort.Slice(found, func(a, b int) bool {
			if found[a].owner != found[b].owner {
				return found[a].owner < found[b].owner
			}
			return strings.ToLower(found[a].rep.Name) < strings.ToLower(found[b].rep.Name)
		})
		out := make([]apiReport, 0, len(found))
		for _, f := range found {
			out = append(out, report(v, f.rep, f.owner, made[f.rep.ID]))
		}
		return out, nil
	}
	own := func(v apiView, id string) (apiReport, bool) {
		all, err := reports(v)
		if err != nil {
			return apiReport{}, false
		}
		at := slices.IndexFunc(all, func(r apiReport) bool { return r.ID == id && r.Mine })
		if at < 0 {
			return apiReport{}, false
		}
		return all[at], true
	}
	handle("GET /api/v2/reports", areaReports, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		all, err := reports(v)
		if err != nil {
			return nil, http.StatusServiceUnavailable, errors.New("what the reports made could not be read: " + err.Error())
		}
		return paged(r, all)
	})
	handle("POST /api/v2/reports", areaReports, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		var in apiReportIn
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			return nil, 0, errors.New(`send a JSON object, such as {"name": "patches every Monday", "page": "/patches", "every": "week", "weekday": 1, "hour": 6}`)
		}
		sheet, ok := reportSheets[in.Page]
		if !ok {
			pages := make([]string, 0, len(reportSheets))
			for page := range reportSheets {
				pages = append(pages, page)
			}
			sort.Strings(pages)
			return nil, 0, errors.New(`"page" is one of: ` + strings.Join(pages, ", "))
		}
		// Nobody has a report made of a page they may not see.
		if no := v.g.refuses(sheet.area, levelRead, nil, v.now); no != nil {
			return nil, 0, no
		}
		rep := Scheduled{Name: in.Name, Page: in.Page, Query: in.Query, Every: in.Every, Weekday: in.Weekday, Day: in.Day, Hour: -1, Keep: in.Keep, Mail: in.Mail, Attach: in.Attach}
		if in.Hour != nil {
			rep.Hour = *in.Hour
		}
		if rep.Mail {
			// Where the link in the mail leads: this portal, as the
			// program that sets the report up knows it.
			rep.Base = "http://" + r.Host
			if p.secure {
				rep.Base = "https://" + r.Host
			}
		}
		id, err := p.SaveReport(actor(r), rep)
		if err != nil {
			return nil, 0, err
		}
		made, _ := own(v, id)
		return made, http.StatusCreated, nil
	})
	handle("POST /api/v2/reports/{id}/{action}", areaReports, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		id, action := r.PathValue("id"), r.PathValue("action")
		if !slices.Contains([]string{"now", "off", "on"}, action) {
			return nil, 0, errors.New("a report can be made now, turned off or turned on: now, off, on")
		}
		if _, ok := own(v, id); !ok {
			return nil, http.StatusNotFound, errNoSuchThing
		}
		if action == "now" {
			// Made at once, as its owner; what it came to is in the answer.
			p.runReport(actor(r), id, v.now)
		} else if err := p.ChangeReport(actor(r), false, id, action); err != nil {
			return nil, 0, err
		}
		after, _ := own(v, id)
		return after, 0, nil
	})
	handle("DELETE /api/v2/reports/{id}", areaReports, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		before, ok := own(v, r.PathValue("id"))
		if !ok {
			return nil, http.StatusNotFound, errNoSuchThing
		}
		if err := p.ChangeReport(actor(r), false, before.ID, "remove"); err != nil {
			return nil, 0, err
		}
		return apiDeleted{ID: before.ID, Did: "removed, with everything it made"}, 0, nil
	})
}
