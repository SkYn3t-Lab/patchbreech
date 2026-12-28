// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

// Package home is patchbreech on one's own computer, without a portal: a
// page that this computer alone can open, on top of the agent's own scan and
// its own way of installing.
package home

import (
	"errors"
	"slices"
	"time"
)

// Schedule is when updates are installed without anybody asking for it.
type Schedule struct {
	// Mode is "plan" (at the times below), "now" (as soon as an update is
	// found), "safe" (security updates alone, as Security says) or "off".
	Mode string `json:"mode"`
	// Every is "day", "week", "two" (every second week) or "month".
	Every string `json:"every"`
	// Days are the days of the week, Sunday 0, for "week" and "two".
	Days []int `json:"days"`
	// Nth and Day name one day of a month: the second Wednesday is 2 and 3.
	// The fifth is the last one there is.
	Nth int `json:"nth"`
	Day int `json:"day"`
	// From is when a run starts, and after Until none is begun: "03:00".
	From  string `json:"from"`
	Until string `json:"until"`
	// Security says when security updates are installed: "now", "day" (each
	// day at From) or "plan" (with the others, or at the times above when
	// they are the only ones).
	Security string `json:"security"`
	// Wake has the computer woken when a run is due.
	Wake bool `json:"wake"`
	// Hold names what a run waits for the end of; see holds.
	Hold []string `json:"hold"`
	// Late has a run that was missed made up for after the next start.
	Late bool `json:"late"`
	// Since is the week that every second week is counted from.
	Since time.Time `json:"since"`
}

// Standard is the schedule of a computer nobody has set one on.
func Standard(now time.Time) Schedule {
	return Schedule{Mode: "plan", Every: "week", Days: []int{0}, Nth: 2, Day: 3, From: "03:00", Until: "06:00", Security: "now", Wake: true, Late: true, Hold: slices.Clone(everyHold), Since: now}
}

func clock(s string) (hour, minute int, err error) {
	t, err := time.Parse("15:04", s)
	return t.Hour(), t.Minute(), err
}

// Check says what is wrong with a schedule somebody asked for, or nothing.
func (p Schedule) Check() error {
	if !slices.Contains([]string{"plan", "now", "safe", "off"}, p.Mode) || !slices.Contains([]string{"day", "week", "two", "month"}, p.Every) || !slices.Contains([]string{"now", "day", "plan"}, p.Security) {
		return errors.New("The schedule names something patchbreech does not know.")
	}
	if _, _, err := clock(p.From); err != nil {
		return errors.New("The start time is no time of the day.")
	}
	if _, _, err := clock(p.Until); err != nil {
		return errors.New("The latest start is no time of the day.")
	}
	if p.From == p.Until {
		return errors.New("The latest start has to differ from the start time.")
	}
	for _, d := range append([]int{p.Day}, p.Days...) {
		if d < 0 || d > 6 {
			return errors.New("The schedule names a day of the week that does not exist.")
		}
	}
	for _, r := range p.Hold {
		if holds[r] == "" {
			return errors.New("The schedule names a reason to wait that does not exist.")
		}
	}
	if p.Nth < 1 || p.Nth > 5 {
		return errors.New("The schedule names a week of the month that does not exist.")
	}
	if p.planned() && (p.Every == "week" || p.Every == "two") && len(p.Days) == 0 {
		return errors.New("Select at least one day.")
	}
	return nil
}

// week counts the weeks, beginning on Monday, since a fixed one. It counts
// days of the calendar, so that a change to summer time moves nothing.
func week(t time.Time) int {
	days := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC).Unix() / 86400
	return int((days + 3) / 7) // January 1, 1970 was a Thursday
}

// on says whether a run starts on the day t is in.
func (p Schedule) on(t time.Time) bool {
	day := int(t.Weekday())
	switch p.Every {
	case "day":
		return true
	case "month":
		if day != p.Day {
			return false
		}
		if p.Nth == 5 {
			return t.AddDate(0, 0, 7).Month() != t.Month()
		}
		return (t.Day()-1)/7+1 == p.Nth
	case "two":
		return slices.Contains(p.Days, day) && (week(t)-week(p.Since))%2 == 0
	}
	return slices.Contains(p.Days, day)
}

// at is the run of the day that is some days away from now.
func (p Schedule) at(now time.Time, days int) time.Time {
	h, m, _ := clock(p.From)
	return time.Date(now.Year(), now.Month(), now.Day()+days, h, m, 0, 0, now.Location())
}

// planned says whether the days and times above are for anything.
func (p Schedule) planned() bool {
	return p.Mode == "plan" || p.Mode == "safe" && p.Security == "plan"
}

// Next is the first start after now. There is none when nothing is planned.
func (p Schedule) Next(now time.Time) (time.Time, bool) {
	if !p.planned() {
		return time.Time{}, false
	}
	for i := 0; i < 70; i++ {
		if t := p.at(now, i); t.After(now) && p.on(t) {
			return t, true
		}
	}
	return time.Time{}, false
}

// Last is the newest start that is not after now.
func (p Schedule) Last(now time.Time) (time.Time, bool) {
	if !p.planned() {
		return time.Time{}, false
	}
	for i := 0; i < 70; i++ {
		if t := p.at(now, -i); !t.After(now) && p.on(t) {
			return t, true
		}
	}
	return time.Time{}, false
}

// closes is when no more is begun of the run that started at start. A latest
// start that is earlier in the day than the start is on the day after.
func (p Schedule) closes(start time.Time) time.Time {
	h, m, _ := clock(p.Until)
	t := time.Date(start.Year(), start.Month(), start.Day(), h, m, 0, 0, start.Location())
	if !t.After(start) {
		t = time.Date(start.Year(), start.Month(), start.Day()+1, h, m, 0, 0, start.Location())
	}
	return t
}

// Due says whether a run has to begin now, when the last one began at ran and
// this program has been running since up. A run whose time passed while the
// computer was off is made up for once, if that is wanted.
func (p Schedule) Due(now, ran, up time.Time) bool {
	start, any := p.Last(now)
	if !any || !ran.Before(start) {
		return false
	}
	if now.Before(p.closes(start)) {
		return true
	}
	return p.Late && up.After(start)
}
