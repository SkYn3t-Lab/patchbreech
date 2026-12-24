// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

const testVmx = `.encoding = "windows-1252"
displayName = "web"
ethernet0.present = "TRUE"
ethernet0.addressType = "generated"
ethernet0.generatedAddress = "00:0C:29:00:53:01"
ethernet0.generatedAddressOffset = "0"
ethernet1.addressType = "static"
ethernet1.address = "00:50:56:00:53:02"
uuid.bios = "56 4d 00 0c 29 00 53 01-00 00 00 00 00 00 00 00"
`

// madeUpGuests is a host whose list of guests is made up.
type madeUpGuests struct {
	guestHost
	all []guest
	err error
}

func (m madeUpGuests) running(context.Context) ([]guest, error) { return m.all, m.err }

type virshSays string

func (v virshSays) Run(context.Context, string, ...string) (string, error) { return string(v), nil }

func TestTheCardsOfAGuest(t *testing.T) {
	file := filepath.Join(t.TempDir(), "web.vmx")
	if err := os.WriteFile(file, []byte(testVmx), 0o600); err != nil {
		t.Fatal(err)
	}
	list := virshSays(` Interface   Type      Source    Model    MAC
-----------------------------------------------------------
 vnet3       bridge    br0       virtio   52:54:00:00:53:0A

`)
	got := guestsSeen(context.Background(), list, madeUpGuests{all: []guest{{Kind: "vmware", Name: file}, {Kind: "libvirt", Name: "db"}, {Kind: "vmware", Name: file + ".gone"}}})
	if len(got) != 2 || got[0].Name != "web" || got[1].Name != "db" ||
		!slices.Equal(got[0].MACs, []string{"00:0c:29:00:53:01", "00:50:56:00:53:02"}) || !slices.Equal(got[1].MACs, []string{"52:54:00:00:53:0a"}) {
		t.Errorf("%+v", got)
	}
	if got := guestsSeen(context.Background(), list, madeUpGuests{err: errGuestUnknown}); got != nil {
		t.Errorf("a list that could not be read: %+v", got)
	}
}

// house is a host with two guests on it and a machine that stands alone,
// each a device of a site.
type house struct {
	s                      *site
	host, web, db, another *holdDevice
}

func newHouse(t *testing.T) house {
	t.Helper()
	s := newSite(t)
	h := house{s, newHoldDevice(t, s, "a-host"), newHoldDevice(t, s, "web"), newHoldDevice(t, s, "db"), newHoldDevice(t, s, "another")}
	card := func(mac string) string { return `,"asset":{"nets":[{"name":"eth0","mac":"` + mac + `"}]}` }
	siemReport(t, h.host, "a-host", "", card("00:00:5e:00:53:01")+`,"guests":[{"name":"web","macs":["00:00:5E:00:53:02"]},{"name":"db","macs":["00:00:5e:00:53:03"]},{"name":"no-agent","macs":["00:00:5e:00:53:04"]}]`)
	siemReport(t, h.web, "web", "", card("00-00-5e-00-53-02"))
	siemReport(t, h.db, "db", "", card("00:00:5e:00:53:03"))
	siemReport(t, h.another, "another", "", card("00:00:5e:00:53:05"))
	return h
}

func (h house) start(t *testing.T, reboot, rollout string, order ...string) {
	t.Helper()
	j := &Job{Title: "Everything", Devices: []string{h.host.id, h.web.id, h.db.id, h.another.id}, Select: model.Selection{Mode: "all"},
		When: "now", Reboot: reboot, Rollout: rollout, Enabled: true, Order: order}
	if err := h.s.p.SaveJob("ann", j); err != nil {
		t.Fatal(err)
	}
}

func (h house) work(t *testing.T, d *holdDevice) *model.Task {
	t.Helper()
	got, err := h.s.p.Poll(d.id, d.secret, model.Caps{Root: true, Reboot: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 {
		return nil
	}
	return &got[0]
}

func (h house) finish(t *testing.T, d *holdDevice, task *model.Task, state string) {
	t.Helper()
	if err := h.s.p.Finish(d.id, d.secret, task.ID, state, nil); err != nil {
		t.Fatal(err)
	}
}

// ends says how a piece of work ends: "restart", "restart if required", or
// "none".
func ends(task *model.Task) string {
	switch last := task.Steps[len(task.Steps)-1]; {
	case last.Kind != "reboot":
		return "none"
	case last.IfRequired:
		return "restart if required"
	default:
		return "restart"
	}
}

func canRestart(t *testing.T, h house) {
	t.Helper()
	for _, d := range []*holdDevice{h.host, h.web, h.db, h.another} {
		if h.work(t, d) != nil {
			t.Fatal("there is work already")
		}
	}
}

func TestAHostGoesAfterItsGuestsAndRestartsForThem(t *testing.T) {
	defer logs.Reset()
	for _, c := range []struct {
		name, reboot string
		needs        bool   // whether a guest needs a restart afterward
		web          string // how the work of one guest ends
		want         string
	}{
		{"a guest needs a restart", "if-required", true, "done", "restart"},
		{"no guest needs one", "if-required", false, "done", "restart if required"},
		{"always", "always", false, "done", "restart"},
		{"a guest failed", "if-required", true, "failed", "none"},
	} {
		h := newHouse(t)
		canRestart(t, h) // each says what it can do
		h.start(t, c.reboot, "")
		if h.work(t, h.host) != nil {
			t.Fatalf("%s: the host has work before its guests are done", c.name)
		}
		alone := h.work(t, h.another)
		if alone == nil || ends(alone) == "none" {
			t.Fatalf("%s: a machine by itself: %+v", c.name, alone)
		}
		web, db := h.work(t, h.web), h.work(t, h.db)
		if web == nil || db == nil || ends(web) != "none" || ends(db) != "none" {
			t.Fatalf("%s: the guests restart by themselves: %+v, %+v", c.name, web, db)
		}
		h.finish(t, h.db, db, "done")
		if h.work(t, h.host) != nil {
			t.Fatalf("%s: the host has work while a guest is at its own", c.name)
		}
		if c.needs {
			siemReport(t, h.db, "db", "", `,"reboot_required":true,"asset":{"nets":[{"name":"eth0","mac":"00:00:5e:00:53:03"}]}`)
		}
		h.finish(t, h.web, web, c.web)
		host := h.work(t, h.host) // the machine by itself is still at its work
		if host == nil {
			t.Fatalf("%s: the host has no work once its guests are done", c.name)
		}
		if got := ends(host); got != c.want {
			t.Errorf("%s: the host's work ends with %q, want %q", c.name, got, c.want)
		}
		if host.Steps[0].Kind != "apply" {
			t.Errorf("%s: the host installs nothing: %+v", c.name, host.Steps)
		}
	}
}

func TestAHostAndItsGuestsInTurns(t *testing.T) {
	defer logs.Reset()
	// One at a time: by name the host would be the first.
	h := newHouse(t)
	canRestart(t, h)
	h.start(t, "if-required", "serial")
	var order []string
	for range 4 {
		for name, d := range map[string]*holdDevice{"host": h.host, "web": h.web, "db": h.db, "another": h.another} {
			if task := h.work(t, d); task != nil {
				order = append(order, name+" "+ends(task))
				h.finish(t, d, task, "done")
				break
			}
		}
	}
	if got := strings.Join(order, ", "); got != "another restart if required, db none, web none, host restart if required" {
		t.Errorf("one at a time: %s", got)
	}

	// The job's own order puts the host first: each restarts for itself.
	h = newHouse(t)
	canRestart(t, h)
	if err := h.s.p.SaveTag("ann", Tag{Name: "first"}); err != nil {
		t.Fatal(err)
	}
	if err := h.s.p.SetDeviceTags("ann", h.host.id, []string{"first"}); err != nil {
		t.Fatal(err)
	}
	h.start(t, "if-required", "", "first")
	host := h.work(t, h.host)
	if host == nil || ends(host) != "restart if required" {
		t.Fatalf("the host that goes first: %+v", host)
	}
	h.finish(t, h.host, host, "done")
	if web := h.work(t, h.web); web == nil || ends(web) != "restart if required" {
		t.Errorf("its guest, after it: %+v", web)
	}

	// A host that may not be restarted leaves its guests their own.
	h = newHouse(t)
	h.start(t, "if-required", "")
	if web := h.work(t, h.web); web == nil || ends(web) != "restart if required" {
		t.Errorf("a guest on a host that may not be restarted: %+v", web)
	}
}

func TestADevicesPageSaysWhatItRunsOn(t *testing.T) {
	defer logs.Reset()
	h := newHouse(t)
	admin := h.s.account("the-admin", "admin")
	if _, page := admin.get("/devices/" + h.web.id); !strings.Contains(page, "<dt>Runs on</dt><dd>a-host</dd>") {
		t.Error("a guest's page does not name its host")
	}
	if _, page := admin.get("/devices/" + h.host.id); !strings.Contains(page, "<dt>Runs here</dt><dd>db, web</dd>") {
		t.Error("the host's page does not name its guests")
	}
}
