// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"fmt"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

func lookedAfter(from, to int) (out []model.TargetReport) {
	for i := from; i < to; i++ {
		name := fmt.Sprintf("phone%03d", i)
		out = append(out, model.TargetReport{ID: "id-" + name, Name: name, Report: model.Report{Hostname: name, OS: "android"}})
	}
	return out
}

func childrenOf(p *Portal, parent string) map[string]Device {
	out := map[string]Device{}
	for _, d := range p.Devices() {
		if d.Parent == parent {
			out[d.Name] = d
		}
	}
	return out
}

func deviceByID(p *Portal, id string) Device {
	for _, d := range p.Devices() {
		if d.ID == id {
			return d
		}
	}
	return Device{}
}

// More devices than one report carries arrive in parts, and a part changes
// nothing of the agent's own machine.
func TestReportsInParts(t *testing.T) {
	s := newSite(t)
	a, b := newHoldDevice(t, s, "host1"), newHoldDevice(t, s, "host2")
	before := deviceByID(s.p, a.id)

	for _, part := range [][]model.TargetReport{lookedAfter(200, 400), lookedAfter(400, 450)} {
		if err := s.p.Accept(a.id, a.secret, &model.Report{Part: true, Hostname: "other-name", Targets: part}); err != nil {
			t.Fatal(err)
		}
	}
	after := deviceByID(s.p, a.id)
	if after.Name != before.Name || after.Report != before.Report || !after.LastSeen.Equal(before.LastSeen) {
		t.Errorf("a part changed the agent's own device: %+v", after)
	}
	if err := s.p.Accept(a.id, a.secret, &model.Report{Hostname: "host1", OS: "linux", Targets: lookedAfter(0, 200)}); err != nil {
		t.Fatal(err)
	}
	if got := len(childrenOf(s.p, a.id)); got != 450 {
		t.Fatalf("%d devices of 450 arrived", got)
	}

	if err := s.p.Accept(a.id, "wrong", &model.Report{Part: true, Targets: lookedAfter(450, 451)}); err == nil {
		t.Error("a part with a wrong secret was taken")
	}
	if got := len(childrenOf(s.p, a.id)); got != 450 {
		t.Errorf("after the refusal there are %d devices", got)
	}

	// Another agent naming the same device gets one of its own.
	mine := childrenOf(s.p, a.id)["phone000"]
	other := lookedAfter(0, 1)
	other[0].Name = "renamed-by-host2"
	if err := s.p.Accept(b.id, b.secret, &model.Report{Part: true, Targets: other}); err != nil {
		t.Fatal(err)
	}
	if now := childrenOf(s.p, a.id)["phone000"]; now.ID != mine.ID || now.Report != mine.Report {
		t.Error("another agent's part changed this agent's device")
	}
}

// A device with a service's ID stays one device under a new name; one
// without is told apart by its name, as before, and never meets an ID.
func TestLookedAfterDeviceKeepsItsID(t *testing.T) {
	s := newSite(t)
	a := newHoldDevice(t, s, "host1")
	send := func(list ...model.TargetReport) {
		t.Helper()
		if err := s.p.Accept(a.id, a.secret, &model.Report{Part: true, Targets: list}); err != nil {
			t.Fatal(err)
		}
	}
	send(model.TargetReport{ID: "abc", Name: "old name"}, model.TargetReport{Name: "managed/abc"})
	first := childrenOf(s.p, a.id)
	send(model.TargetReport{ID: "abc", Name: "new name"}, model.TargetReport{Name: "managed/abc"})
	now := childrenOf(s.p, a.id)
	if len(now) != 2 || now["new name"].ID != first["old name"].ID || now["managed/abc"].ID == now["new name"].ID {
		t.Errorf("after a rename: %v", now)
	}
}
