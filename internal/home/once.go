// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package home

import (
	"errors"
	"slices"
	"time"
)

// Once is an installation asked for at one time of one's choosing: these
// updates, then. The schedule under Settings is for what repeats.
type Once struct {
	At   time.Time `json:"at"`
	Keys []string  `json:"keys"`
}

// onceWithin is how far ahead such a time may be.
const onceWithin = 31 * 24 * time.Hour

// SetOnce has the updates with these keys installed at a time to come. A
// time set before is replaced.
func (h *Home) SetOnce(at time.Time, keys []string) error {
	now := h.now()
	if !at.After(now) {
		return errors.New("That time has passed.")
	}
	if at.Sub(now) > onceWithin {
		return errors.New("That is more than a month away. The schedule under Settings is for what repeats.")
	}
	h.mu.Lock()
	var known []string
	for _, u := range h.pending() {
		if slices.Contains(keys, keyOf(u)) {
			known = append(known, keyOf(u))
		}
	}
	h.mu.Unlock()
	if len(known) == 0 {
		return errors.New("Choose at least one update to schedule.")
	}
	return h.change(func(k *kept) error { k.Once = &Once{At: at, Keys: known}; return nil })
}

// ClearOnce takes such a time back.
func (h *Home) ClearOnce() error {
	return h.change(func(k *kept) error { k.Once = nil; return nil })
}

// onceDue is what a time that has come asks for: the updates of then that
// still wait. The time is forgotten as it is taken, and kept while
// something else is being installed. A computer that was off at that time
// installs at its next start.
func (h *Home) onceDue() []string {
	h.mu.Lock()
	o := h.kept.Once
	if o == nil || h.now().Before(o.At) || h.busy() != nil {
		h.mu.Unlock()
		return nil
	}
	var keys []string
	for _, u := range h.pending() {
		if slices.Contains(o.Keys, keyOf(u)) {
			keys = append(keys, keyOf(u))
		}
	}
	h.mu.Unlock()
	if h.ClearOnce() != nil {
		return nil
	}
	return keys
}
