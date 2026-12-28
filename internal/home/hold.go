// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package home

import (
	"errors"
	"slices"
	"time"
)

// holds are the things an installation nobody is asked about waits for the
// end of, with what the page says while it does.
var holds = map[string]string{
	"screen":     "a program fills the screen",
	"microphone": "the microphone is in use",
	"battery":    "the computer runs on its battery",
	"metered":    "the internet connection is metered",
}

// everyHold is what is waited for unless somebody chose otherwise.
var everyHold = []string{"screen", "microphone", "battery", "metered"}

// engagedFor is how long what the icon said of the person's screen holds. It
// says it again more often than that, and one that is gone says nothing.
const engagedFor = 2 * time.Minute

// moment is a machine that tells how the moment is, and that can be woken.
type moment interface {
	// Strains are those of the holds the machine itself is under.
	Strains() []string
	// WakeAt has the machine woken at a time, or not at all for none.
	WakeAt(time.Time)
	// Awake keeps the machine from sleeping until done is called.
	Awake() (done func())
}

// SetEngaged takes down what the person at the computer is in the middle of,
// as the icon beside the clock sees it.
func (h *Home) SetEngaged(reasons []string) error {
	for _, r := range reasons {
		if r != "screen" && r != "microphone" {
			return errors.New("There is no such reason to wait.")
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.engaged, h.engagedAt = slices.Clone(reasons), h.now()
	return nil
}

// checkHolds asks the machine how it is, which takes a moment and is done
// without holding anything else up.
func (h *Home) checkHolds() {
	m, tells := h.machine.(moment)
	if !tells {
		return
	}
	strains := m.Strains()
	h.mu.Lock()
	defer h.mu.Unlock()
	h.strains = strains
}

// held is what an installation nobody is asked about waits for now, or
// nothing. The caller holds mu.
func (h *Home) held() string {
	now := h.strains
	if h.now().Sub(h.engagedAt) < engagedFor {
		now = append(slices.Clone(h.engaged), now...)
	}
	for _, r := range everyHold {
		if slices.Contains(h.kept.Schedule.Hold, r) && slices.Contains(now, r) {
			return holds[r]
		}
	}
	return ""
}

// setWake has the machine woken for the next thing that is planned.
func (h *Home) setWake() {
	m, tells := h.machine.(moment)
	if !tells {
		return
	}
	h.mu.Lock()
	var at time.Time
	if h.kept.SetUp && h.kept.Schedule.Wake {
		if next, planned := h.kept.Schedule.Next(h.now()); planned {
			at = next
		}
		if o := h.kept.Once; o != nil && o.At.After(h.now()) && (at.IsZero() || o.At.Before(at)) {
			at = o.At
		}
	}
	h.mu.Unlock()
	m.WakeAt(at)
}

// awake keeps the machine from sleeping while something is installed.
func (h *Home) awake() (done func()) {
	if m, tells := h.machine.(moment); tells {
		return m.Awake()
	}
	return func() {}
}
