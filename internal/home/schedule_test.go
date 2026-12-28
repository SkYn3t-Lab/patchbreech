// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package home

import (
	"testing"
	"time"
)

func day(t *testing.T, s string) time.Time {
	t.Helper()
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip("no time zones here")
	}
	at, err := time.ParseInLocation("2006-01-02 15:04", s, zone)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

// The next run of every kind of plan, as a calendar has it.
func TestScheduleNext(t *testing.T) {
	now := day(t, "2026-12-25 15:40") // a Friday
	for _, c := range []struct {
		name   string
		change func(*Schedule)
		from   string
		want   string
	}{
		{"Sundays", func(p *Schedule) {}, "", "2026-12-27 03:00"},
		{"Mondays and Fridays, today being over", func(p *Schedule) { p.Days = []int{1, 5} }, "", "2026-12-28 03:00"},
		{"Mondays and Fridays, later today", func(p *Schedule) { p.Days, p.From, p.Until = []int{1, 5}, "17:30", "20:00" }, "", "2026-12-25 17:30"},
		{"every day", func(p *Schedule) { p.Every = "day" }, "", "2026-12-26 03:00"},
		{"every second week, this one counted", func(p *Schedule) { p.Every, p.Days = "two", []int{6} }, "", "2026-12-26 03:00"},
		{"every second week, this one over", func(p *Schedule) { p.Every, p.Days = "two", []int{5} }, "", "2027-01-08 03:00"},
		{"the second Wednesday", func(p *Schedule) { p.Every = "month" }, "", "2027-01-13 03:00"},
		{"the last Thursday", func(p *Schedule) { p.Every, p.Nth, p.Day = "month", 5, 4 }, "", "2026-12-31 03:00"},
		{"the last Friday, when it is the fourth", func(p *Schedule) { p.Every, p.Nth, p.Day = "month", 5, 5 }, "2027-02-01 00:00", "2027-02-26 03:00"},
		{"a night that summer time begins in", func(p *Schedule) { p.Every, p.From = "day", "03:30" }, "2027-03-13 12:00", "2027-03-14 03:30"},
	} {
		p := Standard(now)
		c.change(&p)
		if err := p.Check(); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		from := now
		if c.from != "" {
			from = day(t, c.from)
		}
		if got, ok := p.Next(from); !ok || !got.Equal(day(t, c.want)) {
			t.Errorf("%s: %s, want %s", c.name, got.Format("2006-01-02 15:04"), c.want)
		}
	}
	for _, mode := range []string{"now", "off"} {
		p := Standard(now)
		p.Mode = mode
		if _, ok := p.Next(now); ok {
			t.Errorf("%s has a next run", mode)
		}
	}
}

// When a run begins: in its window, once, and later only if it was missed
// because the computer was off and somebody wants it made up for.
func TestScheduleDue(t *testing.T) {
	set := day(t, "2026-12-25 15:40")
	for _, c := range []struct {
		name         string
		now, ran, up string
		change       func(*Schedule)
		want         bool
	}{
		{"before the start", "2026-12-27 02:59", "2026-12-20 03:00", "2026-12-25 08:00", nil, false},
		{"at the start", "2026-12-27 03:00", "2026-12-20 03:00", "2026-12-25 08:00", nil, true},
		{"it has run", "2026-12-27 04:00", "2026-12-27 03:00", "2026-12-25 08:00", nil, false},
		{"started in the window", "2026-12-27 05:59", "2026-12-20 03:00", "2026-12-27 05:50", nil, true},
		{"past the window, and the computer was on", "2026-12-27 06:00", "2026-12-20 03:00", "2026-12-25 08:00", nil, false},
		{"past the window, and the computer was off", "2026-12-27 09:00", "2026-12-20 03:00", "2026-12-27 08:55", nil, true},
		{"the same, not to be made up for", "2026-12-27 09:00", "2026-12-20 03:00", "2026-12-27 08:55", func(p *Schedule) { p.Late = false }, false},
		{"a window over midnight", "2026-12-28 00:30", "2026-12-20 23:00", "2026-12-25 08:00", func(p *Schedule) { p.From, p.Until = "23:00", "01:00" }, true},
		{"after a window over midnight", "2026-12-28 01:00", "2026-12-20 23:00", "2026-12-25 08:00", func(p *Schedule) { p.From, p.Until = "23:00", "01:00" }, false},
		{"switched off", "2026-12-27 03:00", "2026-12-20 03:00", "2026-12-25 08:00", func(p *Schedule) { p.Mode = "off" }, false},
	} {
		p := Standard(set)
		if c.change != nil {
			c.change(&p)
		}
		if got := p.Due(day(t, c.now), day(t, c.ran), day(t, c.up)); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

// What a page could send that is no schedule.
func TestScheduleCheck(t *testing.T) {
	for name, change := range map[string]func(*Schedule){
		"no day":          func(p *Schedule) { p.Days = nil },
		"an eighth day":   func(p *Schedule) { p.Days = []int{7} },
		"a sixth week":    func(p *Schedule) { p.Nth = 6 },
		"no time":         func(p *Schedule) { p.From = "25:00" },
		"no latest start": func(p *Schedule) { p.Until = "" },
		"no window":       func(p *Schedule) { p.Until = p.From },
		"another mode":    func(p *Schedule) { p.Mode = "sometimes" },
		"another repeat":  func(p *Schedule) { p.Every = "year" },
	} {
		p := Standard(time.Now())
		change(&p)
		if p.Check() == nil {
			t.Errorf("%s was taken", name)
		}
	}
}

func TestSecurityUpdatesOnDaysOfTheirOwn(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC) // a Friday
	p := Standard(now)
	p.Mode, p.Security, p.Days, p.From, p.Until = "safe", "plan", []int{3}, "22:30", "01:30"
	if err := p.Check(); err != nil {
		t.Fatal(err)
	}
	next, ok := p.Next(now)
	if want := time.Date(2026, 12, 30, 22, 30, 0, 0, time.UTC); !ok || !next.Equal(want) {
		t.Errorf("next is %v, want %v", next, want)
	}
	if p.Days = nil; p.Check() == nil {
		t.Error("a schedule without a day was taken")
	}
	if p.Security = "now"; p.Check() != nil {
		t.Error("without a schedule no day has to be chosen")
	}
	if _, ok := p.Next(now); ok {
		t.Error("what is installed at once has no next time")
	}
}
