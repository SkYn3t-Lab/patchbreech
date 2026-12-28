// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package home

import (
	"context"
	"testing"
	"time"
)

// moody is a computer that also tells how the moment is.
type moody struct {
	*pretend
	strains []string
	wake    time.Time
	awake   int
	most    int
}

func (m *moody) Strains() []string   { return m.strains }
func (m *moody) WakeAt(at time.Time) { m.wake = at }
func (m *moody) Awake() func() {
	m.awake++
	m.most = max(m.most, m.awake)
	return func() { m.awake-- }
}

func openMoody(t *testing.T, at string) (*Home, *moody, *time.Time) {
	t.Helper()
	p := computer()
	h, now := open(t, p, at)
	m := &moody{pretend: p}
	h.machine = m
	return h, m, now
}

// A run that is due waits for the end of a game, a call, the battery and a
// metered connection, and is made up for afterward, even past its latest start.
func TestARunWaitsForABetterMoment(t *testing.T) {
	for _, reason := range everyHold {
		t.Run(reason, func(t *testing.T) {
			h, m, now := openMoody(t, "2026-12-25 15:40")
			h.kept.Schedule.Security = "plan"
			under := func(yes bool) {
				m.strains = nil
				if err := h.SetEngaged(nil); err != nil {
					t.Fatal(err)
				}
				if !yes {
					return
				}
				if reason == "screen" || reason == "microphone" {
					if err := h.SetEngaged([]string{reason}); err != nil {
						t.Fatal(err)
					}
				} else {
					m.strains = []string{reason}
				}
			}
			*now = day(t, "2026-12-27 03:01")
			under(true)
			h.Tick(context.Background())
			if len(m.ran) != 0 || h.waits != holds[reason] || !h.kept.Owed {
				t.Fatalf("it installed %q and waits because %q, owed %v", said(m.pretend), h.waits, h.kept.Owed)
			}
			*now = day(t, "2026-12-27 21:00")
			under(true)
			h.Tick(context.Background())
			if len(m.ran) != 0 {
				t.Fatalf("it did not go on waiting: %s", said(m.pretend))
			}
			under(false)
			h.Tick(context.Background())
			if len(m.ran) == 0 || h.waits != "" || h.kept.Owed {
				t.Fatalf("afterward it installed %q and waits because %q, owed %v", said(m.pretend), h.waits, h.kept.Owed)
			}
			if m.awake != 0 || m.most == 0 {
				t.Errorf("the computer was kept awake %d times at most and still is %d times", m.most, m.awake)
			}
		})
	}
}

// Without leave to make up for a missed run, one that waited past its latest
// start is left out.
func TestAWaitPastTheLatestStartIsLeftOut(t *testing.T) {
	h, m, now := openMoody(t, "2026-12-25 15:40")
	h.kept.Schedule.Security, h.kept.Schedule.Late = "plan", false
	*now = day(t, "2026-12-27 03:01")
	m.strains = []string{"battery"}
	h.Tick(context.Background())
	m.strains = nil
	*now = day(t, "2026-12-27 21:00")
	h.Tick(context.Background())
	if len(m.ran) != 0 {
		t.Errorf("it installed %s", said(m.pretend))
	}
}

// What the person turned off is not waited for, and what they install
// themselves waits for nothing.
func TestWhatDoesNotWait(t *testing.T) {
	h, m, now := openMoody(t, "2026-12-25 15:40")
	h.kept.Schedule.Security = "plan"
	m.strains = []string{"battery"}
	h.Look(context.Background())
	if err := h.Install(context.Background(), []string{"winget|7-Zip"}, "you"); err != nil {
		t.Fatal(err)
	}
	if said(m.pretend) != "7-Zip" {
		t.Errorf("by hand it installed %q", said(m.pretend))
	}
	p := h.kept.Schedule
	p.Hold = []string{}
	if err := h.SetSchedule(p); err != nil {
		t.Fatal(err)
	}
	*now = day(t, "2026-12-27 03:01")
	h.Tick(context.Background())
	if len(m.ran) < 2 {
		t.Errorf("it waited for what was turned off: %s", h.waits)
	}
}

// What the icon said holds for a while only, so that one that is gone holds
// nothing up.
func TestWhatTheIconSaidEnds(t *testing.T) {
	h, _, now := openMoody(t, "2026-12-25 15:40")
	if err := h.SetEngaged([]string{"screen"}); err != nil {
		t.Fatal(err)
	}
	if h.held() == "" {
		t.Error("a full screen holds nothing")
	}
	*now = now.Add(engagedFor)
	if why := h.held(); why != "" {
		t.Errorf("it still waits because %s", why)
	}
	if h.SetEngaged([]string{"weather"}) == nil {
		t.Error("the weather is taken as a reason")
	}
}

// The computer is woken for the next run, for a time that was chosen if that
// is sooner, and not at all when that is off.
func TestTheComputerIsWoken(t *testing.T) {
	h, m, now := openMoody(t, "2026-12-25 15:40")
	h.setWake()
	if want := day(t, "2026-12-27 03:00"); !m.wake.Equal(want) {
		t.Errorf("it is woken at %s, want %s", m.wake, want)
	}
	h.kept.Once = &Once{At: now.Add(time.Hour)}
	h.setWake()
	if !m.wake.Equal(now.Add(time.Hour)) {
		t.Errorf("for a chosen time it is woken at %s", m.wake)
	}
	h.kept.Schedule.Wake = false
	h.setWake()
	if !m.wake.IsZero() {
		t.Errorf("turned off, it is woken at %s", m.wake)
	}
}

// A schedule that says nothing of waiting, as one from before there was such
// a choice, waits for everything.
func TestAScheduleWithoutTheChoiceWaits(t *testing.T) {
	h, _, _ := openMoody(t, "2026-12-25 15:40")
	p := h.kept.Schedule
	p.Hold = nil
	if err := h.SetSchedule(p); err != nil {
		t.Fatal(err)
	}
	if len(h.kept.Schedule.Hold) != len(everyHold) {
		t.Errorf("it waits for %v", h.kept.Schedule.Hold)
	}
	p.Hold = []string{"weather"}
	if h.SetSchedule(p) == nil {
		t.Error("the weather is taken as a reason")
	}
}
