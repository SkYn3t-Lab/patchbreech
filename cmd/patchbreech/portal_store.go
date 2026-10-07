// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Everything the portal keeps goes through a store. The portal works from
// what it holds in memory, under its one lock; the store is where each
// change is written so that it is still there after a restart, and where
// everything is read back from when the portal starts.

// core is what the portal keeps about itself: the hash of the administrator
// token, the tokens for adding devices that nobody has used yet, which
// default tags it has been given, and its settings.
type core struct {
	Admin      string       `json:"admin_hash"`
	Tokens     []enrolToken `json:"enrol_tokens"`
	Seeded     bool         `json:"seeded"`
	SeededTags []string     `json:"seeded_tags,omitempty"`
	Settings   Settings     `json:"settings"`
}

// stored is everything a store hands back when the portal starts. The lists
// of software are not in it: each is read when a page asks for it.
type stored struct {
	// Fresh says nothing was kept yet: this is the portal's first start.
	Fresh    bool
	Core     core
	Devices  map[string]*Device
	Scripts  map[string]*Script
	Jobs     map[string]*Job
	Tasks    map[string]*Task
	Tags     map[string]*Tag
	Roles    map[string]*Role
	Accounts map[string]*Account
	Sessions map[string]*session
	// Events are the newest lines of the activity record, oldest first, at
	// most as many as the portal holds in memory.
	Events []Event
}

// eventsHeld is how many lines of the activity record the portal holds in
// memory, which is as many as its pages show.
const eventsHeld = 500

// store is what the portal asks of the place it keeps things. The kinds
// that put and drop take are "scripts", "jobs", "tasks", "tags" and "roles",
// with a *Script, *Job, *Task, *Tag or *Role. The portal calls a store only while it
// holds its lock, except for software and avatar, which only read.
type store interface {
	load() (*stored, error)
	saveCore(c core) error
	saveDevice(d *Device) error
	// saveSoftware replaces the list of software a device last reported,
	// and software reads it.
	saveSoftware(id string, list []Package) error
	software(id string) []Package
	put(kind, id string, v any) error
	drop(kind, id string)
	// saveAccounts and saveSessions are given every account and every
	// session there is: what is not among them no longer exists.
	saveAccounts(all map[string]*Account) error
	saveSessions(all map[string]*session)
	// saveAvatar keeps an account's picture, or removes it when png is nil.
	saveAvatar(name string, png []byte) error
	avatar(name string) ([]byte, error)
	// note adds a line to the activity record, and prune drops every line
	// from before a moment.
	note(e Event)
	prune(before time.Time)
}

// fileStore keeps everything as JSON files in one directory: one file for
// each device, script, job, run and tag, and one each for the portal's own
// state, the accounts, the sessions and the activity record. Every file is
// written whole beside the old one and then moved over it.
type fileStore struct{ dir string }

func openFileStore(dir string) (*fileStore, error) {
	for _, sub := range []string{"devices", "software", "scripts", "jobs", "tasks", "tags", "roles"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o700); err != nil {
			return nil, err
		}
	}
	return &fileStore{dir: dir}, nil
}

// writeJSON replaces a file in one step, readable by its owner alone.
func writeJSON(path string, v any) error {
	err := func() error {
		b, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return err
		}
		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, b, 0o600); err != nil {
			return err
		}
		return os.Rename(tmp, path)
	}()
	if err != nil {
		logf("error", "Could not save the portal's state: what changed is in memory only and will be lost on a restart", "file", path, "why", err.Error())
	}
	return err
}

// readDir reads every JSON file in one of the store's directories.
func readDir[T any](s *fileStore, name string, keep func(*T)) {
	files, _ := filepath.Glob(filepath.Join(s.dir, name, "*.json"))
	for _, f := range files {
		var v T
		if b, err := os.ReadFile(f); err == nil && json.Unmarshal(b, &v) == nil {
			keep(&v)
		}
	}
}

func (s *fileStore) load() (*stored, error) {
	k := &stored{
		Devices: map[string]*Device{}, Scripts: map[string]*Script{}, Jobs: map[string]*Job{}, Tasks: map[string]*Task{},
		Tags: map[string]*Tag{}, Roles: map[string]*Role{}, Accounts: map[string]*Account{}, Sessions: map[string]*session{},
	}
	b, err := os.ReadFile(filepath.Join(s.dir, "portal.json"))
	switch {
	case errors.Is(err, os.ErrNotExist):
		k.Fresh = true
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(b, &k.Core); err != nil {
			return nil, fmt.Errorf("portal.json: %w", err)
		}
	}
	readDir(s, "scripts", func(v *Script) { k.Scripts[v.ID] = v })
	readDir(s, "jobs", func(v *Job) { k.Jobs[v.ID] = v })
	readDir(s, "tasks", func(v *Task) { k.Tasks[v.ID] = v })
	readDir(s, "tags", func(v *Tag) { k.Tags[v.Name] = v })
	readDir(s, "roles", func(v *Role) {
		if v.Name != "" {
			k.Roles[v.Name] = v
		}
	})
	readDir(s, "devices", func(v *Device) {
		if v.ID != "" {
			k.Devices[v.ID] = v
		}
	})
	if b, err := os.ReadFile(filepath.Join(s.dir, "activity.jsonl")); err == nil {
		lines := strings.Split(strings.TrimSpace(string(b)), "\n")
		if len(lines) > eventsHeld {
			lines = lines[len(lines)-eventsHeld:]
		}
		for _, l := range lines {
			var e Event
			if json.Unmarshal([]byte(l), &e) == nil {
				k.Events = append(k.Events, e)
			}
		}
	}
	if b, err := os.ReadFile(filepath.Join(s.dir, "accounts.json")); err == nil {
		json.Unmarshal(b, &k.Accounts)
		if k.Accounts == nil {
			k.Accounts = map[string]*Account{}
		}
	}
	if b, err := os.ReadFile(filepath.Join(s.dir, "sessions.json")); err == nil {
		json.Unmarshal(b, &k.Sessions)
		if k.Sessions == nil {
			k.Sessions = map[string]*session{}
		}
	}
	return k, nil
}

func (s *fileStore) saveCore(c core) error { return writeJSON(filepath.Join(s.dir, "portal.json"), c) }

func (s *fileStore) saveDevice(d *Device) error {
	return writeJSON(filepath.Join(s.dir, "devices", d.ID+".json"), d)
}

func (s *fileStore) saveSoftware(id string, list []Package) error {
	return writeJSON(filepath.Join(s.dir, "software", id+".json"), list)
}

func (s *fileStore) software(id string) []Package {
	b, err := os.ReadFile(filepath.Join(s.dir, "software", id+".json"))
	if err != nil {
		return nil
	}
	var out []Package
	json.Unmarshal(b, &out)
	return out
}

func (s *fileStore) put(kind, id string, v any) error {
	return writeJSON(filepath.Join(s.dir, kind, id+".json"), v)
}

func (s *fileStore) drop(kind, id string) { os.Remove(filepath.Join(s.dir, kind, id+".json")) }

func (s *fileStore) saveAccounts(all map[string]*Account) error {
	return writeJSON(filepath.Join(s.dir, "accounts.json"), all)
}

func (s *fileStore) saveSessions(all map[string]*session) {
	writeJSON(filepath.Join(s.dir, "sessions.json"), all)
}

func (s *fileStore) avatarPath(name string) string {
	return filepath.Join(s.dir, "avatars", name+".png")
}

func (s *fileStore) saveAvatar(name string, png []byte) error {
	if png == nil {
		os.Remove(s.avatarPath(name))
		return nil
	}
	if err := os.MkdirAll(filepath.Join(s.dir, "avatars"), 0o700); err != nil {
		return err
	}
	tmp := s.avatarPath(name) + ".tmp"
	if err := os.WriteFile(tmp, png, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.avatarPath(name))
}

func (s *fileStore) avatar(name string) ([]byte, error) { return os.ReadFile(s.avatarPath(name)) }

func (s *fileStore) note(e Event) {
	if f, err := os.OpenFile(filepath.Join(s.dir, "activity.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		b, _ := json.Marshal(e)
		f.Write(append(b, '\n'))
		f.Close()
	}
}

func (s *fileStore) prune(before time.Time) {
	path := filepath.Join(s.dir, "activity.jsonl")
	f, err := os.Open(path)
	if err != nil {
		return
	}
	var kept []string
	dropped := 0
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var e Event
		if json.Unmarshal(sc.Bytes(), &e) == nil && e.At.Before(before) {
			dropped++
			continue
		}
		kept = append(kept, sc.Text())
	}
	f.Close()
	if dropped == 0 {
		return
	}
	tmp := path + ".tmp"
	body := strings.Join(kept, "\n")
	if body != "" {
		body += "\n"
	}
	if os.WriteFile(tmp, []byte(body), 0o600) == nil {
		os.Rename(tmp, path)
	}
}
