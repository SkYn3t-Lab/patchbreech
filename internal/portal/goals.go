// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

// Goals with a due date: "no device with a critical update pending by
// March 1", for every device or for those with one tag. The Reports page
// says how far along each one is, and so does the mail about a report.
//
// A device counts as clear when its last report lists no pending update of
// the goal's kind. A device that has never reported is counted apart: what
// it has pending is not known.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// Goal is one of them.
type Goal struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// What is which pending updates keep a device from being clear:
	// "critical", "security" or "exploited".
	What string `json:"what"`
	// Tag is the tag of the devices it is for; empty for every device.
	Tag string `json:"tag,omitempty"`
	// Due is the last day it may be reached on, as 2027-03-01.
	Due  string    `json:"due"`
	By   string    `json:"by,omitempty"`
	Made time.Time `json:"made"`
}

const goalsMost = 20

// goalKinds are what a goal can be about, in words.
var goalKinds = []struct{ ID, Name string }{
	{"critical", "no critical update pending"},
	{"security", "no security update pending"},
	{"exploited", "no update pending for a vulnerability that attackers are known to use"},
}

func goalWords(what string) string {
	for _, k := range goalKinds {
		if k.ID == what {
			return k.Name
		}
	}
	return what
}

// GoalProgress is how far along a goal is.
type GoalProgress struct {
	Goal
	// Devices are those the goal is for that have reported, Clear those of
	// them with nothing of its kind pending, and Unheard those that have
	// never reported.
	Devices int `json:"devices"`
	Clear   int `json:"clear"`
	Unheard int `json:"never_reported"`
}

// DaysLeft is how many days there are until the end of the due day; below
// zero when it has passed.
func (g GoalProgress) daysLeft(now time.Time) int {
	due, err := time.ParseInLocation("2006-01-02", g.Due, now.Location())
	if err != nil {
		return 0
	}
	y, m, d := now.Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	y, m, d = due.Date()
	return int(time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Sub(today).Hours() / 24)
}

// Words says how far along it is in one sentence.
func (g GoalProgress) Words() string { return g.words(time.Now()) }

func (g GoalProgress) words(now time.Time) string {
	left := g.daysLeft(now)
	when := ""
	switch {
	case left > 1:
		when = fmt.Sprintf("%d days left", left)
	case left == 1:
		when = "due tomorrow"
	case left == 0:
		when = "due today"
	case left == -1:
		when = "the date passed yesterday"
	default:
		when = fmt.Sprintf("the date passed %d days ago", -left)
	}
	var out string
	switch {
	case g.Devices == 0:
		out = "No device it is for has reported yet; " + when + "."
	case g.Clear == g.Devices:
		out = fmt.Sprintf("Reached: all %d devices that have reported are clear; %s.", g.Devices, when)
	default:
		out = fmt.Sprintf("%d of %d devices are clear (%d%%), %d to go; %s.", g.Clear, g.Devices, g.Clear*100/g.Devices, g.Devices-g.Clear, when)
	}
	if g.Unheard > 0 {
		out += fmt.Sprintf(" %s never reported.", map[bool]string{true: "1 device has", false: strconv.Itoa(g.Unheard) + " devices have"}[g.Unheard == 1])
	}
	return out
}

func (g *Goal) fits() error {
	g.Name, g.Tag, g.Due = text.Clip(strings.Join(strings.Fields(g.Name), " "), 80), strings.ToLower(strings.TrimSpace(g.Tag)), strings.TrimSpace(g.Due)
	if g.Name == "" {
		return errors.New("give the goal a name, such as Critical updates before March")
	}
	if !slices.ContainsFunc(goalKinds, func(k struct{ ID, Name string }) bool { return k.ID == g.What }) {
		return errors.New("a goal is about critical, security or exploited updates")
	}
	if _, err := time.Parse("2006-01-02", g.Due); err != nil {
		return errors.New("the due date is a day, such as 2027-03-01")
	}
	return nil
}

// SaveGoal adds a goal.
func (p *Portal) SaveGoal(who string, g Goal) (Goal, error) {
	if err := g.fits(); err != nil {
		return g, err
	}
	p.mu.Lock()
	defer p.done()
	switch {
	case g.Tag != "" && p.tags[g.Tag] == nil:
		return g, errors.New("there is no tag called " + strconv.Quote(text.Clip(g.Tag, 60)))
	case len(p.Goals) >= goalsMost:
		return g, fmt.Errorf("a portal has at most %d goals: remove one first", goalsMost)
	case slices.ContainsFunc(p.Goals, func(have Goal) bool { return strings.EqualFold(have.Name, g.Name) }):
		return g, errors.New("there is a goal called " + strconv.Quote(g.Name) + " already")
	}
	g.ID, g.By, g.Made = newSecret(6), who, time.Now()
	p.Goals = append(slices.Clone(p.Goals), g)
	p.note(who, "Set the goal "+strconv.Quote(g.Name))
	return g, p.save()
}

// DeleteGoal forgets a goal.
func (p *Portal) DeleteGoal(who, id string) error {
	p.mu.Lock()
	defer p.done()
	at := slices.IndexFunc(p.Goals, func(g Goal) bool { return g.ID == id })
	if at < 0 {
		return errDenied
	}
	p.note(who, "Removed the goal "+strconv.Quote(p.Goals[at].Name))
	p.Goals = slices.Concat(p.Goals[:at], p.Goals[at+1:])
	return p.save()
}

// GoalList is every goal, in the order they were set.
func (p *Portal) GoalList() []Goal {
	p.mu.Lock()
	defer p.done()
	return slices.Clone(p.Goals)
}

// keepsFrom says whether a pending update keeps a device from being clear
// of a kind of goal.
func (p *Portal) keepsFrom(what string, u model.Update) bool {
	switch what {
	case "critical":
		return u.Severity == "critical"
	case "exploited":
		return len(exploitedOf(p.known(), u.CVEs)) > 0
	}
	return u.Security
}

// goalOn says whether a goal is for a device.
func goalOn(g Goal, d *Device) bool {
	return !d.Revoked && (g.Tag == "" || slices.Contains(d.Tags, g.Tag))
}

// progressOf counts every goal in one reading of the devices. open, when it
// is not nil, is told of each device that is not yet clear.
func (p *Portal) progressOf(goals []Goal, devices []Device, open func(goal int, d *Device)) []GoalProgress {
	out := make([]GoalProgress, len(goals))
	for i, g := range goals {
		out[i].Goal = g
	}
	p.each(devices, func(d *Device) {
		for i, g := range goals {
			if !goalOn(g, d) {
				continue
			}
			if d.Report == nil {
				out[i].Unheard++
				continue
			}
			out[i].Devices++
			if slices.ContainsFunc(d.pending(), func(u model.Update) bool { return p.keepsFrom(g.What, u) }) {
				if open != nil {
					open(i, d)
				}
				continue
			}
			out[i].Clear++
		}
	})
	return out
}

// goalsKept is the last count, so that a page that is loaded again and again
// does not read every device each time.
type goalsKept struct {
	mu    sync.Mutex
	of    string
	at    time.Time
	count []GoalProgress
}

// Progress says how far along each goal is, counted at most a minute ago.
func (p *Portal) Progress() []GoalProgress {
	goals := p.GoalList()
	if len(goals) == 0 {
		return nil
	}
	p.counted.mu.Lock()
	defer p.counted.mu.Unlock()
	of := fmt.Sprint(goals)
	if of != p.counted.of || time.Since(p.counted.at) >= time.Minute {
		p.counted.count, p.counted.of, p.counted.at = p.progressOf(goals, p.Devices(), nil), of, time.Now()
	}
	return p.counted.count
}

// goalRow is a goal as the Reports page lists it.
type goalRow struct {
	GoalProgress
	About string
	ToGo  int
}

func (p *Portal) goalRows() []goalRow {
	var out []goalRow
	for _, g := range p.Progress() {
		where := "every device"
		if g.Tag != "" {
			where = "devices tagged " + g.Tag
		}
		out = append(out, goalRow{g, goalWords(g.What) + ", on " + where, g.Devices - g.Clear})
	}
	return out
}

// goalLines are the goals as the mail about a report says them.
func (p *Portal) goalLines() string {
	var b strings.Builder
	for _, g := range p.Progress() {
		where := "every device"
		if g.Tag != "" {
			where = "devices tagged " + g.Tag
		}
		fmt.Fprintf(&b, "- %s (%s on %s by %s): %s\n", g.Name, goalWords(g.What), where, g.Due, g.Words())
	}
	if b.Len() == 0 {
		return ""
	}
	return "Goals:\n" + b.String() + "\n"
}

// webGoals serves the forms of the goals; the Reports page lists them.
func (p *Portal) webGoals(mux *http.ServeMux) {
	mux.HandleFunc("POST /reports/goals", p.signedIn(areaReports, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		if _, err := p.SaveGoal(actor(r), Goal{Name: r.PostFormValue("name"), What: r.PostFormValue("what"), Tag: r.PostFormValue("tag"), Due: r.PostFormValue("due")}); err != nil {
			http.Error(w, capital(err.Error())+".", http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/reports", http.StatusSeeOther)
	}))
	mux.HandleFunc("POST /reports/goals/{id}/delete", p.signedIn(areaReports, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		if err := p.DeleteGoal(actor(r), r.PathValue("id")); err != nil {
			http.Error(w, "There is no such goal.", http.StatusNotFound)
			return
		}
		http.Redirect(w, r, "/reports", http.StatusSeeOther)
	}))
}

// apiGoals serves the goals to the API.
func (p *Portal) apiGoals(handle func(pattern, area, level string, h func(r *http.Request, v apiView) (any, int, error))) {
	handle("GET /api/v2/goals", areaReports, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		// A key for some devices is counted over those alone.
		out := p.progressOf(p.GoalList(), v.devices(), nil)
		return paged(r, out)
	})
	handle("POST /api/v2/goals", areaReports, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		var in struct {
			Name string `json:"name"`
			What string `json:"what"`
			Tag  string `json:"tag"`
			Due  string `json:"due"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			return nil, 0, errors.New(`send a JSON object, such as {"name": "critical before March", "what": "critical", "due": "2027-03-01"}`)
		}
		g, err := p.SaveGoal(actor(r), Goal{Name: in.Name, What: in.What, Tag: in.Tag, Due: in.Due})
		if err != nil {
			return nil, 0, err
		}
		return g, http.StatusCreated, nil
	})
	handle("DELETE /api/v2/goals/{id}", areaReports, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if err := p.DeleteGoal(actor(r), r.PathValue("id")); err != nil {
			return nil, http.StatusNotFound, errors.New("there is no goal with that ID")
		}
		return map[string]string{"goal": r.PathValue("id"), "did": "delete"}, 0, nil
	})
}
