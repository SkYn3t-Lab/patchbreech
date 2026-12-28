// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package home

import (
	"context"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

func TestTheLastUpdateIsRolledBackAndSkipped(t *testing.T) {
	const key = "winget|Example.Editor"
	m := &pretend{software: []model.Package{{Kind: "windows", Name: "Example Editor", ID: "Example.Editor", Version: "2.0"}, {Kind: "windows", Name: "Other", ID: "Example.Other", Version: "5"}}, stays: map[string]bool{}}
	h, _ := open(t, m, "2026-12-25 12:00")
	ctx := context.Background()
	h.Look(ctx)
	put := func(e Entry) {
		h.change(func(k *kept) error { k.History = append(k.History, e); return nil })
	}

	if err := h.Rollback(ctx, key); err == nil {
		t.Error("a program with no history was accepted")
	}
	put(Entry{Provider: "winget", Name: "Example.Editor", Title: "Example Editor", From: "1.0", To: "2.0", Status: "failed"})
	if err := h.Rollback(ctx, key); err == nil {
		t.Error("an update that failed was accepted")
	}
	put(Entry{Provider: "winget", Name: "Example.Editor", Title: "Example Editor", From: "1.0", To: "2.0", Status: "installed"})
	put(Entry{Provider: "windows", Name: "KB1", Title: "KB1", From: "1", To: "2", Status: "installed"})
	if err := h.Rollback(ctx, "windows|KB1"); err == nil {
		t.Error("an update of Windows was accepted")
	}
	if err := h.Rollback(ctx, key); err != nil {
		t.Fatal(err)
	}
	if err := h.Rollback(ctx, key); err == nil {
		t.Error("a second one began while the first was going on")
	}
	settled(t, h)
	lines, _ := h.History(0, 1)
	if e := lines[0]; e.Status != "rolledback" || e.Why != "rollback" || e.From != "2.0" || e.To != "1.0" {
		t.Errorf("the history has %+v", e)
	}
	h.mu.Lock()
	version, skipped, waiting := h.versionOf("Example.Editor"), h.kept.Skipped[key], len(h.pending())
	h.mu.Unlock()
	if version != "1.0" || skipped != "2.0" || waiting != 0 {
		t.Errorf("version %s, skipped %q, %d waiting", version, skipped, waiting)
	}
	if err := h.Rollback(ctx, key); err == nil {
		t.Error("what was rolled back was rolled back again")
	}

	// One its source has no more: it stays, and nothing is skipped.
	m.stays["Other"] = true
	put(Entry{Provider: "winget", Name: "Example.Other", Title: "Other", From: "4", To: "5", Status: "installed"})
	if err := h.Rollback(ctx, "winget|Example.Other"); err != nil {
		t.Fatal(err)
	}
	settled(t, h)
	lines, _ = h.History(0, 1)
	if e := lines[0]; e.Status != "failed" || e.Detail != "winget does not have version 4 any more" || e.Output == "" || h.kept.Skipped["winget|Example.Other"] != "" {
		t.Errorf("the history has %+v", e)
	}
}
