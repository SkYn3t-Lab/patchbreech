// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package home

import (
	"context"
	"errors"
	"slices"

	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// Followed is a program that has no update source of its own, with the page
// somebody gave for it.
type Followed struct {
	Name    string                `json:"name"`
	Address string                `json:"address"`
	Program updates.VendorProgram `json:"program"`
}

// sourcer is a machine that can work out how a program is kept up to date
// from its publisher's page.
type sourcer interface {
	FindSource(ctx context.Context, name, address string) (updates.Source, error)
	Follow([]updates.VendorProgram)
}

// Found is what a page offers, for whoever gave its address to judge.
type Found struct {
	Version   string `json:"version"`
	Installed string `json:"installed"`
	Newer     bool   `json:"newer"`
	// Signer is who the download has to be signed by. Without one it is held
	// to the sum GitHub keeps of it.
	Signer string `json:"signer"`

	source updates.Source
	name   string
}

// follow hands the pages over to what scans and installs.
func (h *Home) follow() {
	m, finds := h.machine.(sourcer)
	if !finds {
		return
	}
	all := make([]updates.VendorProgram, 0, len(h.kept.Sources))
	for _, f := range h.kept.Sources {
		// Also one kept by a version that did not mark it yet.
		f.Program.Public = true
		all = append(all, f.Program)
	}
	m.Follow(all)
}

// sourceOf is the page given for a program, or nothing. The caller holds mu.
func (h *Home) sourceOf(name string) string {
	for _, f := range h.kept.Sources {
		if f.Name == name {
			return f.Address
		}
	}
	return ""
}

// FindSource looks at a publisher's page for a program that has no source,
// and changes nothing.
func (h *Home) FindSource(ctx context.Context, key, address string) (Found, error) {
	m, finds := h.machine.(sourcer)
	at := slices.IndexFunc(h.Programs(), func(p Program) bool { return p.Key == key && (p.Sourceable || p.Source != "") })
	if !finds || at < 0 {
		return Found{}, errors.New("This program cannot be given an update source.")
	}
	name := h.listedName(key)
	s, err := m.FindSource(ctx, name, address)
	if err != nil {
		return Found{}, err
	}
	return Found{Version: s.Version, Installed: s.Installed, Newer: updates.Newer(s.Version, s.Installed), Signer: s.Signer, source: s, name: name}, nil
}

// listedName is the name Windows lists a program under, which is not always
// the one the page shows.
func (h *Home) listedName(key string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.report != nil {
		for _, s := range h.report.Software {
			if Key(s.Kind, s.Name) == key {
				return s.Name
			}
		}
	}
	return ""
}

// KeepSource follows a program by a page from now on, and checks at once.
func (h *Home) KeepSource(ctx context.Context, key, address string) error {
	f, err := h.FindSource(ctx, key, address)
	if err != nil {
		return err
	}
	err = h.change(func(k *kept) error {
		k.Sources = append(slices.DeleteFunc(slices.Clone(k.Sources), func(o Followed) bool { return o.Name == f.name }), Followed{Name: f.name, Address: address, Program: f.source.Program})
		return nil
	})
	if err != nil {
		return err
	}
	h.mu.Lock()
	h.follow()
	h.mu.Unlock()
	go h.Look(ctx)
	return nil
}

// DropSource follows a program no longer.
func (h *Home) DropSource(ctx context.Context, key string) error {
	name := h.listedName(key)
	err := h.change(func(k *kept) error {
		n := len(k.Sources)
		k.Sources = slices.DeleteFunc(slices.Clone(k.Sources), func(o Followed) bool { return o.Name == name })
		if len(k.Sources) == n {
			return errors.New("This program has no update source of its own.")
		}
		return nil
	})
	if err != nil {
		return err
	}
	h.mu.Lock()
	h.follow()
	h.mu.Unlock()
	go h.Look(ctx)
	return nil
}
