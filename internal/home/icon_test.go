// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package home

import (
	"strconv"
	"testing"
	"time"
)

// The icon beside the clock says what is most pressing.
func TestWhatTheIconShows(t *testing.T) {
	bug, safe, critical := Waiting{Key: "a", Title: "Player", To: "2", Grade: 1}, Waiting{Key: "b", Title: "Browser", To: "2", Grade: 2}, Waiting{Key: "c", Title: "System", To: "2", Grade: 3}
	left := []Waiting{{To: "2", Grade: 3, Way: "excluded"}, {To: "2", Grade: 3, Skipped: true}, {To: "2", Grade: 3, Blocked: "why"}, {Grade: 3}}
	for _, c := range []struct {
		s           *State
		icon, words string
	}{
		{nil, "off", "patchbreech does not answer"},
		{&State{}, "calm", "Not checked for updates yet"},
		{&State{Looked: time.Now()}, "calm", "This computer is up to date"},
		{&State{Looked: time.Now(), Updates: left}, "calm", "This computer is up to date"},
		{&State{Looking: true, Updates: []Waiting{critical}}, "work", "Checking for updates"},
		{&State{Updates: []Waiting{bug}}, "update", "1 update available"},
		{&State{Updates: []Waiting{bug, safe}}, "security", "2 updates available, with security updates"},
		{&State{Updates: []Waiting{safe}}, "security", "1 security update available"},
		{&State{Updates: []Waiting{critical}}, "critical", "1 update available for a critical vulnerability"},
		{&State{Updates: []Waiting{bug, critical, safe}}, "critical", "3 updates available, at least one for a critical vulnerability"},
		{&State{Restart: true, Updates: []Waiting{critical}}, "restart", "A restart is required to finish installing"},
		{&State{Restart: true, Work: &Work{Keys: []string{"a", "b"}, Of: []Waiting{bug, safe}, State: map[string]string{"a": "installed", "b": "installing"}}}, "work", "Installing Browser, 2 of 2"},
		{&State{Work: &Work{Keys: []string{"a"}, Of: []Waiting{bug}, State: map[string]string{"a": "pending"}}}, "work", "Installing, 1 of 1"},
		{&State{Looked: time.Now(), Work: &Work{Keys: []string{"a"}, State: map[string]string{"a": "installed"}, Done: true}}, "calm", "This computer is up to date"},
	} {
		icon, words := Shows(c.s)
		if icon != c.icon || words != c.words {
			t.Errorf("%+v: %s, %q, want %s, %q", c.s, icon, words, c.icon, c.words)
		}
		if len(words) > 127 {
			t.Errorf("%q does not fit where Windows shows it", words)
		}
		if icon != "work" {
			if _, err := web.ReadFile("web/icon-" + icon + ".ico"); err != nil {
				t.Error(err)
			}
		}
	}
	for i := range turns {
		if _, err := web.ReadFile("web/icon-work" + strconv.Itoa(i) + ".ico"); err != nil {
			t.Error(err)
		}
	}
}
