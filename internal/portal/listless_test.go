// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// The portal does not hold a device's list of pending updates once it is
// written. These follow one device through everything that could lose the
// list or get it wrong: the first report, another change to the device,
// the same list again, a changed list, a save that fails, and a start
// from what is stored.
func TestADevicesListIsLetGoAndNotLost(t *testing.T) {
	defer logs.Reset()
	p, st := brittlePortal(t)
	token, err := p.NewEnrollToken()
	if err != nil {
		t.Fatal(err)
	}
	id, secret, err := p.Enroll(token, "web-01")
	if err != nil {
		t.Fatal(err)
	}
	apt := func(name, target string) model.Update {
		return model.Update{Provider: "apt", Name: name, Current: "1", Target: target}
	}
	fix := apt("openssl", "3")
	fix.Security, fix.CVEs = true, []string{"CVE-2026-0001"}
	report := func(updates ...model.Update) error {
		return p.Accept(id, secret, &model.Report{Hostname: "web-01", OS: "linux", Arch: "amd64", Providers: []string{"apt"}, Updates: updates})
	}
	// held is the device as the portal holds it; with is the device with
	// its list, as a page about it reads it.
	held := func() Device {
		t.Helper()
		for _, d := range p.Devices() {
			if d.ID == id {
				return d
			}
		}
		t.Fatal("the device is gone")
		return Device{}
	}
	names := func(d *Device) string {
		var out []string
		for _, u := range d.pending() {
			out = append(out, u.Name+">"+u.Target)
		}
		return strings.Join(out, " ")
	}
	list := func() string {
		d := held()
		return names(p.listed(&d))
	}
	seenAt := func(key model.Update) time.Time {
		d := held()
		return p.listed(&d).Seen[seenKey(key)]
	}
	loads := func() int {
		st.mu.Lock()
		defer st.mu.Unlock()
		return st.loads
	}

	if err := report(apt("curl", "2"), fix); err != nil {
		t.Fatal(err)
	}
	d := held()
	if d.Report == nil || !d.Report.Listless || len(d.Report.Updates) != 0 || d.Seen != nil {
		t.Fatalf("after a report the portal still holds the list: %+v, first seen %v", d.Report, d.Seen)
	}
	if s := d.Report.Summed(); s.Unblocked != 2 || s.Security != 1 || s.Installable != 2 {
		t.Errorf("the counts kept of a list that was let go: %+v", s)
	}
	if got := list(); got != "curl>2 openssl>3" {
		t.Errorf("the list as a page reads it: %q", got)
	}
	first := seenAt(fix)
	if first.IsZero() {
		t.Fatal("when the fix was first seen was not kept")
	}

	// Another change to the device writes the device again, and must not
	// write its list away.
	if err := p.Revoke("ann", id); err != nil {
		t.Fatal(err)
	}
	if got := list(); got != "curl>2 openssl>3" {
		t.Errorf("after the device was ended its list reads %q", got)
	}
	if !seenAt(fix).Equal(first) {
		t.Errorf("after the device was ended, when the fix was first seen changed")
	}

	// A second device, so that reports can go on: the first was ended.
	token, _ = p.NewEnrollToken()
	id, secret, err = p.Enroll(token, "web-02")
	if err != nil {
		t.Fatal(err)
	}
	if err := report(apt("curl", "2"), fix); err != nil {
		t.Fatal(err)
	}
	first = seenAt(fix)
	sum := held().Report.Sum

	// The same list again is known by its sum and nothing of it is held
	// or counted anew.
	time.Sleep(5 * time.Millisecond)
	if err := report(apt("curl", "2"), fix); err != nil {
		t.Fatal(err)
	}
	d = held()
	if !d.Report.Listless || d.Report.Sum != sum {
		t.Errorf("the same list again was taken as a new one: listless %v, the same counts %v", d.Report.Listless, d.Report.Sum == sum)
	}
	if got := list(); got != "curl>2 openssl>3" || !seenAt(fix).Equal(first) {
		t.Errorf("after the same list again: %q, first seen unchanged: %v", got, seenAt(fix).Equal(first))
	}

	// A changed list: what stays keeps the moment it was first seen, and
	// what is new gets this one.
	time.Sleep(5 * time.Millisecond)
	if err := report(fix, apt("zlib", "2")); err != nil {
		t.Fatal(err)
	}
	if got := list(); got != "openssl>3 zlib>2" {
		t.Errorf("after a changed list: %q", got)
	}
	if !seenAt(fix).Equal(first) {
		t.Errorf("an update that stayed is said to have been first seen at %v, and was at %v", seenAt(fix), first)
	}
	if !seenAt(apt("zlib", "2")).After(first) {
		t.Errorf("a new update is said to have been first seen no later than the old one")
	}
	if s := held().Report.Summed(); s.Unblocked != 2 || s.Security != 1 {
		t.Errorf("the counts after a changed list: %+v", s)
	}

	// A save that fails: the new list is nowhere, and the old one and its
	// counts are what the portal answers with.
	st.set(true)
	saved := p.saved(func() { report(apt("bash", "9")) })
	if saved {
		t.Fatal("a report was said to be saved by a store that is away")
	}
	st.set(false)
	d = held()
	if d.Report == nil || !d.Report.Listless || d.Report.Summed().Unblocked != 2 {
		t.Errorf("after a save that failed the device is held as %+v", d.Report)
	}
	st.mu.Lock()
	st.pending, st.stale = nil, false
	st.mu.Unlock()
	if got := list(); got != "openssl>3 zlib>2" {
		t.Errorf("after a save that failed the list reads %q", got)
	}

	// Started again from what is stored: the lists are counted and let go.
	before := loads()
	again, err := openPortal(p.dir, st)
	if err != nil {
		t.Fatal(err)
	}
	if loads() == before {
		t.Fatal("the second portal read nothing from the store")
	}
	for _, d := range again.Devices() {
		if d.ID != id {
			continue
		}
		again.mu.Lock()
		own := again.devices[id]
		again.done()
		with := again.listed(&d)
		if got := fmt.Sprint(names(with), " ", with.Report.Summed().Unblocked); got != "openssl>3 zlib>2 2" {
			t.Errorf("read back from what is stored: %s", got)
		}
		if !own.Report.Listless || len(own.Report.Updates) != 0 {
			t.Errorf("after its first change a portal started again still holds a list: %+v", own.Report)
		}
	}
}
