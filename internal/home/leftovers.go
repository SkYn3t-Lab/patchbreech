// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package home

import (
	"errors"
	"slices"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// Left is what one program that was uninstalled from here left behind, until
// somebody deletes it or says that it stays.
type Left struct {
	Key     string       `json:"key"`
	Title   string       `json:"title"`
	At      time.Time    `json:"at"`
	Folders []LeftFolder `json:"folders"`
}

// LeftFolder is one folder of it. Its path is what a person is shown and what
// a request names; what is deleted is the folder that was found.
type LeftFolder struct {
	Path string `json:"path"`
	updates.Leftover
}

// leaver is a computer on which such folders can be looked for.
type leaver interface {
	Leftovers(names, makers, others []string) []updates.Leftover
}

const leftMost = 20 // programs

// findLeft looks for what a program left behind, once it is gone.
func (h *Home) findLeft(p Program) {
	m, looks := h.machine.(leaver)
	if !looks {
		return
	}
	h.mu.Lock()
	gone, others := len(h.kept.History) > 0 && h.kept.History[len(h.kept.History)-1].Status == "removed", []string{}
	if h.report != nil {
		for _, s := range h.report.Software {
			others = append(others, s.Name, s.App)
		}
	}
	h.mu.Unlock()
	if !gone {
		return
	}
	_, spokenName := spoken(p.removal.ID)
	found := m.Leftovers([]string{p.Name, p.removal.Name, spokenName}, []string{p.Maker}, others)
	if len(found) == 0 {
		return
	}
	left := Left{Key: p.Key, Title: p.Name, At: h.now()}
	for _, f := range found {
		left.Folders = append(left.Folders, LeftFolder{f.Path(), f})
	}
	logs.Logf("info", "A program that was uninstalled left folders behind", "program", p.Name, "folders", len(found))
	h.change(func(k *kept) error {
		k.Left = slices.DeleteFunc(k.Left, func(l Left) bool { return l.Key == p.Key })
		k.Left = append(k.Left, left)
		if more := len(k.Left) - leftMost; more > 0 {
			k.Left = slices.Delete(k.Left, 0, more)
		}
		return nil
	})
}

// KeepLeft says that what a program left behind stays.
func (h *Home) KeepLeft(key string) {
	h.change(func(k *kept) error {
		k.Left = slices.DeleteFunc(k.Left, func(l Left) bool { return l.Key == key })
		return nil
	})
}

// DeleteLeft deletes the named folders out of those a program left behind, and
// keeps the others.
func (h *Home) DeleteLeft(key string, paths []string) error {
	h.mu.Lock()
	var chosen []LeftFolder
	for _, l := range h.kept.Left {
		if l.Key == key {
			for _, f := range l.Folders {
				if slices.Contains(paths, f.Path) {
					chosen = append(chosen, f)
				}
			}
		}
	}
	h.mu.Unlock()
	if len(chosen) == 0 || len(chosen) != len(paths) {
		return errors.New("These folders are not among those a program left behind.")
	}
	gone, failed := []string{}, ""
	for _, f := range chosen {
		if err := f.Delete(); err != nil {
			logs.Logf("warn", "A folder a program left behind could not be deleted", "folder", f.Path, "error", err)
			failed = "Not everything could be deleted: " + err.Error()
			continue
		}
		logs.Logf("info", "A folder a program left behind was deleted", "folder", f.Path)
		gone = append(gone, f.Path)
	}
	h.change(func(k *kept) error {
		for i := range k.Left {
			if k.Left[i].Key == key {
				k.Left[i].Folders = slices.DeleteFunc(slices.Clone(k.Left[i].Folders), func(f LeftFolder) bool { return slices.Contains(gone, f.Path) })
			}
		}
		// What was not chosen stays, which is what choosing says.
		k.Left = slices.DeleteFunc(k.Left, func(l Left) bool { return l.Key == key && (failed == "" || len(l.Folders) == 0) })
		return nil
	})
	if failed != "" {
		return errors.New(failed)
	}
	return nil
}
