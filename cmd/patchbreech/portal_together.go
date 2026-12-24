// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// A machine and the virtual machines on it, in one run of a job.
//
// Restarting a host restarts its guests as well. So a run that has both
// does the guests first, and leaves their restart to the host, which is
// restarted once when it or one of them needs it. Without that a guest is
// shut down in the middle of its work, or installs a new kernel after its
// host's restart and waits for the next.
//
// Which device is a guest of which is known by the addresses of network
// cards: a host's agent reports those of the guests that run on it.

// GuestSeen is a virtual machine that ran on a machine when it reported.
type GuestSeen struct {
	Name string   `json:"name"`
	MACs []string `json:"macs"`
}

// sameCard is the address of a network card in one way of writing it.
func sameCard(mac string) string { return strings.ToLower(strings.ReplaceAll(mac, "-", ":")) }

// hostsAmong is which device runs on which, by their IDs, a guest's first.
func hostsAmong(devices []Device) map[string]string {
	owner := map[string]string{}
	for i := range devices {
		if r := devices[i].Report; r != nil {
			for _, g := range r.Guests {
				for _, mac := range g.MACs {
					owner[sameCard(mac)] = devices[i].ID
				}
			}
		}
	}
	on := map[string]string{}
	if len(owner) == 0 {
		return on
	}
	for i := range devices {
		if r := devices[i].Report; r != nil && r.Asset != nil {
			for _, n := range r.Asset.Nets {
				if host := owner[sameCard(n.MAC)]; host != "" && host != devices[i].ID {
					on[devices[i].ID] = host
				}
			}
		}
	}
	return on
}

// hostAndGuests is the name of the device another one runs on, and those of
// the devices that run on it.
func (p *Portal) hostAndGuests(id string) (host string, guests []string) {
	on := hostsAmong(p.Devices())
	p.mu.Lock()
	defer p.done()
	for g, h := range on {
		switch id {
		case g:
			if d := p.devices[h]; d != nil {
				host = d.Name
			}
		case h:
			if d := p.devices[g]; d != nil {
				guests = append(guests, d.Name)
			}
		}
	}
	slices.Sort(guests)
	return host, guests
}

// guestsFirst ties the work of the guests in a run to that of their hosts. A
// job that puts a host before its guest, by its order of tags, is left as
// it is: each then restarts for itself.
func guestsFirst(j *Job, targets []Device, made map[string]*Task) {
	for guest, host := range hostsAmong(targets) {
		g, h := made[guest], made[host]
		if h.Wave < g.Wave {
			continue
		}
		h.After = append(h.After, g.ID)
		h.State = "held"
		slices.Sort(h.After)
		at := slices.IndexFunc(targets, func(d Device) bool { return d.ID == host })
		if last := len(g.Steps) - 1; targets[at].Caps.Reboot && j.restarts() {
			g.Steps = slices.Clone(g.Steps[:last])
			if len(g.Steps) == 0 {
				g.Steps = []Step{{Kind: "scan", Name: "Check for updates"}}
			}
		}
	}
}

// restarts reports whether the last step of a job is a restart.
func (j *Job) restarts() bool { return j.Reboot == "always" || j.Reboot == "if-required" }

// began queues work whose turn has come. The restart of a host is by then
// for its guests too: made certain when one of them needs it, and left out
// when one did not finish cleanly, because a machine that is shut down with
// its updates half done may not start again. Callers hold the lock.
func (p *Portal) began(t *Task, now time.Time) {
	t.State, t.NotAfter = "queued", now.Add(time.Duration(t.Window)*time.Second)
	last := len(t.Steps) - 1
	j := p.jobs[t.JobID]
	if len(t.After) == 0 || last < 0 || t.Steps[last].Kind != "reboot" || j != nil && !j.restarts() {
		return
	}
	var unclean, need []string
	for _, id := range t.After {
		g := p.tasks[id]
		if g == nil {
			continue
		}
		d := p.devices[g.DeviceID]
		switch {
		case d == nil:
		case g.State != "done":
			unclean = append(unclean, d.Name)
		case d.Report != nil && d.Report.RebootRequired:
			need = append(need, d.Name)
		}
	}
	t.Steps = slices.Clone(t.Steps)
	host := t.DeviceID
	if d := p.devices[host]; d != nil {
		host = d.Name
	}
	switch {
	case len(unclean) > 0:
		slices.Sort(unclean)
		if t.Steps = t.Steps[:last]; last == 0 {
			t.Steps = []Step{{Kind: "scan", Name: "Check for updates"}}
		}
		p.note("portal", "The job "+strconv.Quote(t.JobTitle)+" does not restart "+host+": "+strings.Join(unclean, ", ")+", which runs on it, did not finish cleanly")
	case len(need) > 0:
		slices.Sort(need)
		t.Steps[last].IfRequired = false
		t.Steps[last].Name = text.Clip("Restart, which "+strings.Join(need, ", ")+" needs too", 120)
	}
}

// afterDone reports whether everything a piece of work comes after has
// ended, however it did. Callers hold the lock.
func (p *Portal) afterDone(t *Task) bool {
	for _, id := range t.After {
		if g := p.tasks[id]; g != nil && (g.State == "held" || g.State == "queued" || g.State == "running") {
			return false
		}
	}
	return true
}
