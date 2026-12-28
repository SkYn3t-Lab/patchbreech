// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"context"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// A store that answers, can be read and takes no change, as a database
// does whose disk is full: the portal reads everything back once at once,
// and when the next change fails too it leaves the store alone for a
// while, and for longer the time after, where it used to read everything
// back after every failed change.
func TestAStoreThatAnswersAndTakesNoChangeIsLeftAlone(t *testing.T) {
	defer logs.Reset()
	p, st := brittlePortal(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go p.watchStore(ctx)
	change := func(name string) bool {
		return p.saved(func() { p.SaveTag("ann", Tag{Name: name}) })
	}
	state := func() (down bool, relapses int, wait time.Duration, loads int) {
		p.mu.Lock()
		down, relapses, wait = p.down != "", p.relapses, time.Until(p.retryAt)
		p.mu.Unlock()
		st.mu.Lock()
		loads = st.loads
		st.mu.Unlock()
		return
	}
	mended := func(what string) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for {
			if down, _, _, _ := state(); !down {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: the portal did not read its store back", what)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	// now lets the watcher try at once, where the test would otherwise
	// wait out what the rule asks.
	now := func() {
		p.mu.Lock()
		p.retryAt = time.Now()
		p.mu.Unlock()
		p.wake <- struct{}{}
	}

	st.mu.Lock()
	st.full = true
	st.mu.Unlock()
	if change("first") {
		t.Fatal("a change was said to be saved by a store that takes none")
	}
	mended("after the first failure")
	_, relapses, _, loads := state()
	if relapses != 0 {
		t.Errorf("a first failure counted as the trouble come back: %d", relapses)
	}

	if change("second") {
		t.Fatal("a second change was said to be saved")
	}
	time.Sleep(1500 * time.Millisecond)
	down, relapses, wait, again := state()
	if !down || relapses != 1 || again != loads {
		t.Errorf("a failure straight after a reading back: down %v, in a row %d, read back %d more time(s); want down, 1 and none", down, relapses, again-loads)
	}
	if wait < 3*time.Second || wait > 6*time.Second {
		t.Errorf("the store is left alone for another %v, want what is left of six seconds", wait.Round(time.Second))
	}

	now()
	mended("when the wait is over")
	if change("third") {
		t.Fatal("a third change was said to be saved")
	}
	if _, relapses, wait, _ = state(); relapses != 2 || wait < 11*time.Second || wait > 12*time.Second {
		t.Errorf("the next failure: in a row %d, left alone for %v; want 2 and twelve seconds", relapses, wait.Round(time.Second))
	}

	st.mu.Lock()
	st.full = false
	st.mu.Unlock()
	now()
	mended("with room again")
	if !change("fourth") {
		t.Error("with room again, a change was not saved")
	}
	p.mu.Lock()
	kept, lost := p.tags["fourth"] != nil, p.tags["first"] != nil || p.tags["second"] != nil || p.tags["third"] != nil
	p.mu.Unlock()
	if !kept || lost {
		t.Errorf("afterward: the saved change is there: %v; one that was refused is there: %v", kept, lost)
	}
}
