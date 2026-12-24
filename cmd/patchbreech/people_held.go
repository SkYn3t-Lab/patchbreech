// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Some updates of what is installed for one person can only be done in
// that person's session: Windows installs a packaged application into an
// account while its person is signed in, and an account whose domain does
// not answer cannot be acted as before that. A job that is to install one
// does not fail and asks nobody to sign in. The agent notes that it is
// wanted, sees by itself when that person signs in, and installs it then.

// heldUpdate is an update that is wanted and is installed as soon as its
// person signs in.
type heldUpdate struct {
	SID      string    `json:"sid"`
	Who      string    `json:"who"`
	Name     string    `json:"name"`
	Target   string    `json:"target"`
	Ordinary bool      `json:"ordinary,omitempty"`
	Tries    int       `json:"tries,omitempty"`
	Tried    time.Time `json:"tried,omitzero"`
}

// heldUpdates holds them, by account and name, written beside the agent's
// identity (heldFile) so that a restart does not lose one.
var heldUpdates kept

// Somebody who has not signed in for this long has their updates offered
// anew, and one that failed is tried again after a while and a few times.
const (
	heldFor   = 90 * 24 * time.Hour
	heldAgain = 10 * time.Minute
	heldTries = 5
)

// heldFile is where an agent keeps what is to be installed at a sign-in.
func heldFile(statePath string) string { return statePath + ".held" }

func heldKey(sid, name string) string { return sid + "\n" + name }

func holdUpdate(h heldUpdate) {
	if b, err := json.Marshal(h); err == nil {
		heldUpdates.put(heldKey(h.SID, h.Name), string(b))
	}
}

func (k *kept) drop(key string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, ok := k.what[key]; ok {
		delete(k.what, key)
		k.changed = true
	}
}

// heldNow is what is held, by heldKey.
func heldNow() map[string]heldUpdate {
	heldUpdates.mu.Lock()
	defer heldUpdates.mu.Unlock()
	out := map[string]heldUpdate{}
	for key, item := range heldUpdates.what {
		var h heldUpdate
		if time.Since(item.at) <= heldFor && json.Unmarshal([]byte(item.value), &h) == nil {
			out[key] = h
		}
	}
	return out
}

// dueHeld is what of it can be installed now: its person is signed in, and
// it has not just been tried.
func dueHeld(held map[string]heldUpdate, people []person, now time.Time) map[person][]heldUpdate {
	due := map[person][]heldUpdate{}
	for _, who := range people {
		if !who.SignedIn {
			continue
		}
		for _, h := range held {
			if h.SID == who.SID && now.Sub(h.Tried) >= heldAgain {
				due[who] = append(due[who], h)
			}
		}
	}
	return due
}

// installHeld installs what is held for the people who are signed in now,
// and reports whether it did anything, so that the machine is looked at
// again. It costs next to nothing while nothing is held.
func installHeld(ctx context.Context, proxy string) bool {
	held := heldNow()
	if len(held) == 0 {
		return false
	}
	people, err := everybody()
	if err != nil {
		logf("warn", "Who is signed in could not be read, so nothing held for a sign-in was installed", "why", err.Error())
		return false
	}
	did := false
	p := wingetPeopleProvider{proxy}
	for who, list := range dueHeld(held, people, time.Now()) {
		for _, h := range list {
			did = true
			err := p.installAs(ctx, who, h.Name, h.Ordinary)
			h.Tries, h.Tried = h.Tries+1, time.Now()
			switch {
			case err == nil:
				heldUpdates.drop(heldKey(h.SID, h.Name))
				logf("info", "Installed an update that waited for its person to sign in", "update", h.Name, "version", h.Target, "who", h.Who)
			case errors.Is(err, errAway):
				did = false // signed out again meanwhile
			case h.Tries >= heldTries:
				heldUpdates.drop(heldKey(h.SID, h.Name))
				logf("error", "An update that waited for its person to sign in could not be installed and is offered again", "update", h.Name, "who", h.Who, "tries", h.Tries, "why", err.Error())
			default:
				holdUpdate(h)
				logf("warn", "An update that waited for its person to sign in was not installed; it is tried again", "update", h.Name, "who", h.Who, "in", heldAgain.String(), "why", err.Error())
			}
		}
	}
	return did
}

// waitsForSignIn is what is said of an update that is to be installed at a
// sign-in, in a job's result.
const waitsForSignIn = "Accepted. It is installed by itself as soon as the person it is installed for signs in."

// heldWhy says the same on the device's page, with whom it is for.
func heldWhy(names []string) string {
	who := names[0]
	switch {
	case len(names) == 2:
		who += " and " + names[1]
	case len(names) > 2:
		who += " and " + strings.Replace(plural(len(names)-1, "other"), "1 other", "one other", 1)
	}
	return clipWords("already accepted: it is installed by itself as soon as "+who+" signs in, because it can only be installed in that person's own session", blockedMost)
}
