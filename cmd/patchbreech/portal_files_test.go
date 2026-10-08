// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

// A store that keeps a portal's state as files in a directory, the way the
// portal itself did before it kept everything in PostgreSQL. It lives on in
// the tests, for two things: it gives the tests of everything but the store
// itself a portal without a database server, and it reads a data directory
// exactly as the old portal read it, which is what a move into a database
// is checked against.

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

// OpenPortal opens a portal that keeps its state as files in a directory,
// which is how the tests of everything but the store itself get a portal
// without a database server.
func OpenPortal(dir string) (*Portal, error) {
	files, err := openFileStore(dir)
	if err != nil {
		return nil, err
	}
	return openPortal(dir, files)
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

// A file is written when the portal says what changed, so there is nothing
// left for commit to do, and files are always there.
func (s *fileStore) commit() error { return nil }
func (s *fileStore) alive() bool   { return true }
func (s *fileStore) reopen() error { return nil }
func (s *fileStore) close()        {}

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

func (s *fileStore) drop(kind, id string) error {
	if err := os.Remove(filepath.Join(s.dir, kind, id+".json")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (s *fileStore) saveAccounts(all map[string]*Account) error {
	return writeJSON(filepath.Join(s.dir, "accounts.json"), all)
}

func (s *fileStore) saveSessions(all map[string]*session) error {
	return writeJSON(filepath.Join(s.dir, "sessions.json"), all)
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

func (s *fileStore) note(e Event) error {
	f, err := os.OpenFile(filepath.Join(s.dir, "activity.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	b, _ := json.Marshal(e)
	_, err = f.Write(append(b, '\n'))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// activity reads the record as the database store does: a line's number
// is its place in the file.
func (s *fileStore) activity(a activityAsk) ([]activityLine, int, error) {
	f, err := os.Open(filepath.Join(s.dir, "activity.jsonl"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	var kept []activityLine
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for id := int64(1); sc.Scan(); id++ {
		var e Event
		if json.Unmarshal(sc.Bytes(), &e) == nil && a.keeps(e) {
			kept = append(kept, activityLine{id, e})
		}
	}
	total := len(kept)
	limit := a.Limit
	if limit < 1 {
		limit = activityPage
	}
	var out []activityLine
	for i := len(kept) - 1; i >= 0 && len(out) < limit; i-- {
		if a.Before == 0 || kept[i].ID < a.Before {
			out = append(out, kept[i])
		}
	}
	return out, total, sc.Err()
}

func (s *fileStore) prune(before time.Time) error {
	path := filepath.Join(s.dir, "activity.jsonl")
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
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
		return nil
	}
	tmp := path + ".tmp"
	body := strings.Join(kept, "\n")
	if body != "" {
		body += "\n"
	}
	if err := os.WriteFile(tmp, []byte(body), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
