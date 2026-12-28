// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package home

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// finder is a computer that can also look at a publisher's page.
type finder struct {
	*pretend
	follows []updates.VendorProgram
}

func (f *finder) FindSource(_ context.Context, name, address string) (updates.Source, error) {
	if address != "https://example.com/" {
		return updates.Source{}, errors.New("there is nothing")
	}
	return updates.Source{Program: updates.VendorProgram{Name: name, Listed: name}, Version: "2.4", Installed: "2.1", Signer: "Example, Inc."}, nil
}

func (f *finder) Follow(all []updates.VendorProgram) {
	f.follows = all
	for _, v := range all {
		if !v.Public {
			panic("a program followed by a page somebody gave is not held to public addresses: " + v.Name)
		}
	}
}

// A program without a source gets one, is updated like the others from then
// on, also after a restart of the service, and can lose it again.
func TestAnUpdateSource(t *testing.T) {
	const name = "Example Scanner"
	f := &finder{pretend: &pretend{fails: map[string]string{}, software: []model.Package{
		{Kind: "windows", Name: name, Version: "2.1", NoSource: true}, {Kind: "windows", Name: "Known", Version: "1", ID: "Maker.Known"}}}}
	file, now := filepath.Join(t.TempDir(), "home.json"), day(t, "2026-12-25 15:40")
	h, err := Open(file, f, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	h.Look(ctx)
	one := func(h *Home) Program {
		all := h.Programs()
		return all[slices.IndexFunc(all, func(p Program) bool { return p.Name == name })]
	}
	key := one(h).Key
	if p := one(h); !p.Sourceable || !p.NoSource || p.Source != "" {
		t.Fatalf("before: %+v", p)
	}
	if err := h.KeepSource(ctx, key, "https://example.net/"); err == nil || len(f.follows) != 0 {
		t.Error("a page that offers nothing was kept")
	}
	if _, err := h.FindSource(ctx, "winget|Maker.Known", "https://example.com/"); err == nil {
		t.Error("a program with a source of its own was given another")
	}
	if got, err := h.FindSource(ctx, key, "https://example.com/"); err != nil || !got.Newer || got.Signer != "Example, Inc." || len(f.follows) != 0 {
		t.Errorf("looking gave %+v, %v and follows %v", got, err, f.follows)
	}
	if err := h.KeepSource(ctx, key, "https://example.com/"); err != nil || len(f.follows) != 1 || f.follows[0].Listed != name {
		t.Fatalf("keeping gave %v and follows %v", err, f.follows)
	}
	f.follows = nil
	if h, err = Open(file, f, func() time.Time { return now }); err != nil || len(f.follows) != 1 {
		t.Fatalf("after a restart it follows %v, %v", f.follows, err)
	}
	f.mu.Lock()
	f.updates = []model.Update{{Provider: updates.ReleaseKind, Name: name, Current: "2.1", Target: "2.4"}}
	f.mu.Unlock()
	h.Look(ctx)
	if p := one(h); p.NoSource || p.Source != "https://example.com/" || p.Way == "" || len(p.Updates) != 1 {
		t.Errorf("after: %+v", p)
	}
	if err := h.DropSource(ctx, key); err != nil || len(f.follows) != 0 {
		t.Errorf("dropping gave %v and follows %v", err, f.follows)
	}
	if h.DropSource(ctx, key) == nil {
		t.Error("what was dropped was dropped again")
	}
}
