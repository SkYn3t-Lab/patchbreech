// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// TestARefusedChangeCostsNoReadingBack holds the portal to carrying on
// without reading everything back when a change was refused whole and its
// store, reached again, holds exactly what it held: on a large fleet the
// reading back is minutes of answering nothing, for a database that was
// only slow for a moment. And it holds the portal to reading everything
// back in every case where that cannot be known.
func TestARefusedChangeCostsNoReadingBack(t *testing.T) {
	defer logs.Reset()
	p, st := brittlePortal(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	token, err := p.NewEnrollToken()
	must(err)
	id, secret, err := p.Enroll(token, "web-01")
	must(err)
	must(p.Accept(id, secret, &model.Report{Hostname: "web-01", OS: "linux", Providers: []string{"apt"},
		Updates: []model.Update{{Provider: "apt", Name: "curl", Current: "1", Target: "2"}}}))
	must(p.SaveTag("ann", Tag{Name: "before"}))
	lost := func(name string) {
		t.Helper()
		if p.saved(func() { p.SaveTag("ann", Tag{Name: name}) }) {
			t.Fatalf("the change %q was taken by a store that is away", name)
		}
		if _, err := os.Stat(filepath.Join(p.dir, "tags", name+".json")); err == nil {
			t.Fatalf("the refused change %q was written all the same", name)
		}
		p.mu.Lock()
		_, held := p.tags[name]
		p.mu.Unlock()
		if held {
			t.Fatalf("the refused change %q is still in memory", name)
		}
	}
	holds := func(when string) {
		t.Helper()
		p.mu.Lock()
		_, tag := p.tags["before"]
		d := p.devices[id]
		p.mu.Unlock()
		if !tag || d == nil || d.Report == nil || d.Report.Summed().Unblocked != 1 {
			t.Fatalf("%s the portal no longer holds what it held", when)
		}
	}

	// The store is away for one change and says, back again, that it holds
	// exactly what it held: nothing is read back.
	st.mu.Lock()
	st.sure = true
	st.mu.Unlock()
	st.set(true)
	lost("refused")
	st.set(false)
	if n := mended(t, p, st); n != 0 {
		t.Errorf("after a change refused whole, by a store that holds what it held, everything was read back %d times", n)
	}
	holds("after carrying on without reading back")
	must(p.SaveTag("ann", Tag{Name: "after"}))
	if _, err := os.Stat(filepath.Join(p.dir, "tags", "after.json")); err != nil {
		t.Errorf("the portal carried on and its next change was not written: %v", err)
	}
	if p.reread {
		t.Error("the portal still thinks it has to read everything back")
	}

	// A commit whose answer never came may have been kept: everything is
	// read back, whatever the store says of itself.
	st.mu.Lock()
	st.doubt = true
	st.mu.Unlock()
	if p.saved(func() { p.SaveTag("ann", Tag{Name: "in-doubt"}) }) {
		t.Fatal("a commit whose answer was lost was taken as saved")
	}
	st.set(false)
	if n := mended(t, p, st); n != 1 {
		t.Errorf("after a commit whose answer never came everything was read back %d times, want once", n)
	}
	p.mu.Lock()
	_, kept := p.tags["in-doubt"]
	p.mu.Unlock()
	if !kept {
		t.Error("the change that was written after all is not what the portal holds after reading back")
	}

	// A change one of whose own steps failed may have had its other steps
	// written: everything is read back.
	p.mu.Lock()
	p.tags["half"] = &Tag{Name: "half"}
	p.touch("tags/half")
	p.store.put("tags", "half", Tag{Name: "half"})
	p.failed = os.ErrDeadlineExceeded
	func() {
		defer func() { recover() }()
		p.done()
	}()
	if !p.reread {
		t.Error("a change with a failed step, whose other steps were committed, is not marked to be read back")
	}
	if n := mended(t, p, st); n != 1 {
		t.Errorf("after a change with a failed step everything was read back %d times, want once", n)
	}

	// A store that cannot say it holds what it held: everything is read back.
	st.mu.Lock()
	st.sure = false
	st.mu.Unlock()
	st.set(true)
	lost("refused-again")
	st.set(false)
	if n := mended(t, p, st); n != 1 {
		t.Errorf("after a change refused by a store that cannot say what it holds everything was read back %d times, want once", n)
	}
	holds("after reading back")
}
