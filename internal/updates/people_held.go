// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// Something of what is installed for one person can only be done in that
// person's session: an account is moved to the new files of a packaged
// application there (winget_packaged.go), and an account whose
// domain does not answer cannot be acted as before. A job does not fail
// for that and nobody is asked to sign in. The agent notes what is left to
// do, sees by itself when that person signs in, and does it then.

// heldUpdate is what is left to do of an update when its person signs in:
// to install an ordinary program, or to move the account to a package.
type heldUpdate struct {
	SID      string    `json:"sid"`
	Who      string    `json:"who"`
	Name     string    `json:"name"`
	Target   string    `json:"target"`
	Ordinary bool      `json:"ordinary,omitempty"`
	Family   string    `json:"family,omitempty"`
	Scoop    bool      `json:"scoop,omitempty"`
	Tries    int       `json:"tries,omitempty"`
	Tried    time.Time `json:"tried,omitzero"`
}

// HeldUpdates holds them, by account and name, written beside the agent's
// identity (HeldFile) so that a restart does not lose one.
var HeldUpdates kept

// Somebody who has not signed in for this long has their updates offered
// anew, and one that failed is tried again after a while and a few times.
const (
	HeldFor   = 90 * 24 * time.Hour
	heldAgain = 10 * time.Minute
	heldTries = 5
)

// HeldFile is where an agent keeps what is to be installed at a sign-in.
func HeldFile(statePath string) string { return statePath + ".held" }

func heldKey(sid, name string) string { return sid + "\n" + name }

// key tells an app of Scoop from a program of winget with the same name.
func (h heldUpdate) key() string {
	if h.Scoop {
		return heldKey(h.SID, scoopRead+h.Name)
	}
	return heldKey(h.SID, h.Name)
}

func holdUpdate(h heldUpdate) {
	if b, err := json.Marshal(h); err == nil {
		HeldUpdates.put(h.key(), string(b))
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
	HeldUpdates.mu.Lock()
	defer HeldUpdates.mu.Unlock()
	out := map[string]heldUpdate{}
	for key, item := range HeldUpdates.what {
		var h heldUpdate
		if time.Since(item.at) <= HeldFor && json.Unmarshal([]byte(item.value), &h) == nil {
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

// InstallHeld installs what is held for the people who are signed in now,
// and reports whether it did anything, so that the machine is looked at
// again. It costs next to nothing while nothing is held.
func InstallHeld(ctx context.Context, proxy string) bool {
	held := heldNow()
	if len(held) == 0 {
		return false
	}
	people, err := Everybody()
	if err != nil {
		logs.Logf("warn", "Who is signed in could not be read, so nothing held for a sign-in was installed", "why", err.Error())
		return false
	}
	did := false
	p := WingetPeopleProvider{proxy}
	for who, list := range dueHeld(held, people, time.Now()) {
		for _, h := range list {
			did = true
			var err error
			if h.Scoop {
				err = scoopProvider{}.installAs(ctx, who, h.Name)
			} else if h.Ordinary {
				err = p.installAs(ctx, who, h.Name)
			} else {
				err = registerAs(ctx, who, h.Family)
			}
			h.Tries, h.Tried = h.Tries+1, time.Now()
			switch {
			case err == nil:
				HeldUpdates.drop(h.key())
				logs.Logf("info", "Installed an update that waited for its person to sign in", "update", h.Name, "version", h.Target, "who", h.Who)
			case errors.Is(err, errAway):
				did = false // signed out again meanwhile
			case h.Tries >= heldTries:
				HeldUpdates.drop(h.key())
				logs.Logf("error", "An update that waited for its person to sign in could not be installed and is offered again", "update", h.Name, "who", h.Who, "tries", h.Tries, "why", err.Error())
			default:
				holdUpdate(h)
				logs.Logf("warn", "An update that waited for its person to sign in was not installed; it is tried again", "update", h.Name, "who", h.Who, "in", heldAgain.String(), "why", err.Error())
			}
		}
	}
	return did
}

// waitsForSignIn is what is said of an update that is to be installed at a
// sign-in, in a job's result.
const waitsForSignIn = "Accepted. It is installed by itself as soon as the person it is installed for signs in."

// movesAtSignIn is what is said of a packaged application whose files are
// installed and which somebody who is signed out has still to be moved to.
const movesAtSignIn = "Installed. The account of anybody who is signed out moves to it as they sign in."

// heldDetail is what a job's result adds to an update that is installed.
func heldDetail(u model.Update) string {
	if u.Provider != wingetPeopleKind && u.Provider != StoreKind {
		return ""
	}
	for _, h := range heldNow() {
		if h.Name == u.Name && h.Target == u.Target && !h.Ordinary {
			return movesAtSignIn
		}
	}
	return ""
}

// heldWhy says the same on the device's page, with whom it is for.
func heldWhy(names []string) string {
	who := names[0]
	switch {
	case len(names) == 2:
		who += " and " + names[1]
	case len(names) > 2:
		who += " and " + strings.Replace(text.Plural(len(names)-1, "other"), "1 other", "one other", 1)
	}
	return text.ClipWords("already accepted: it is installed by itself as soon as "+who+" signs in, because it can only be installed in that person's own session", BlockedMost)
}
