// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

func TestStepsCarryTheNarrowingInTheMode(t *testing.T) {
	j := &Job{Select: model.Selection{Mode: "security", Only: "routine"}}
	found := false
	for _, s := range j.steps(nil) {
		if s.Kind == "apply" {
			found = true
			if s.Select.Mode != "security+routine" || s.Select.Only != "" {
				t.Errorf("the step's selection is %+v", *s.Select)
			}
		}
	}
	if !found {
		t.Error("no install step")
	}
	if j.Select.Mode != "security" || j.Select.Only != "routine" {
		t.Errorf("the job itself was changed: %+v", j.Select)
	}
}

func TestTagRuleByImpact(t *testing.T) {
	d := &Device{Report: &model.Report{Updates: []model.Update{
		{Provider: "apt", Name: "curl", Current: "8.5.0-1", Target: "8.5.0-2"},
		{Provider: "apt", Name: "linux-image-generic", Current: "6.8.0-60", Target: "6.8.0-61"},
		{Provider: "apt", Name: "openssh-server", Current: "1:9.6p1-1", Blocked: "kept back"},
	}}}
	for class, want := range map[string]bool{model.ImpactRoutine: true, model.ImpactRestart: true, model.ImpactHands: false, model.ImpactRestartHands: false} {
		if got := (Rule{Impact: class}).matches(d); got != want {
			t.Errorf("a device with a routine and a restart update pending matches %q: %v, want %v", class, got, want)
		}
	}
	if (Rule{Impact: model.ImpactRoutine}).matches(&Device{}) {
		t.Error("a device that has never reported matches")
	}
}

// fakeKind is a kind of update whose packages bring others with them.
type fakeKind struct {
	name string
	with map[string][]string // installing the key also installs these
	fail bool
}

func (f fakeKind) Name() string                                 { return f.name }
func (f fakeKind) Present(context.Context) bool                 { return true }
func (f fakeKind) Scan(context.Context) ([]model.Update, error) { return nil, nil }
func (f fakeKind) WouldInstall(_ context.Context, us []model.Update) ([]string, error) {
	if f.fail {
		return nil, errors.New("the trial failed")
	}
	var out []string
	for _, u := range us {
		out = append(out, u.Name)
		out = append(out, f.with[u.Name]...)
	}
	return out, nil
}

// plainKind cannot be tried.
type plainKind struct{ name string }

func (p plainKind) Name() string                                 { return p.name }
func (p plainKind) Present(context.Context) bool                 { return true }
func (p plainKind) Scan(context.Context) ([]model.Update, error) { return nil, nil }

func TestKeepClearOfWhatAJobLeaves(t *testing.T) {
	ctx := context.Background()
	u := func(names ...string) []model.Update {
		var out []model.Update
		for _, n := range names {
			out = append(out, model.Update{Provider: "apt", Name: n, Current: "1.1", Target: "1.2"})
		}
		return out
	}
	list := func(us []model.Update) string { return strings.Join(names(us), " ") }
	left := func(items []model.ItemResult) string {
		var out []string
		for _, i := range items {
			if i.Status != "left" {
				t.Errorf("%s has the status %q", i.Name, i.Status)
			}
			out = append(out, i.Name)
		}
		return strings.Join(out, " ")
	}
	apt := fakeKind{name: "apt", with: map[string][]string{"libnetplan1": {"netplan.io"}, "netplan-generator": {"netplan.io"}, "curl": {"libcurl4"}}}

	// The library that would bring the left program with it is left too.
	keep, items := keepClear(ctx, apt, u("curl", "libnetplan1", "tzdata", "netplan-generator"), u("netplan.io"))
	if list(keep) != "curl tzdata" || left(items) != "libnetplan1 netplan-generator" {
		t.Errorf("kept [%s], left [%s]", list(keep), left(items))
	}
	if len(items) > 0 && !strings.Contains(items[0].Detail, "would also install netplan.io") {
		t.Errorf("the reason is %q", items[0].Detail)
	}
	// Nothing left, or nothing dragged: everything chosen is installed.
	if keep, items := keepClear(ctx, apt, u("curl", "libnetplan1"), nil); list(keep) != "curl libnetplan1" || items != nil {
		t.Errorf("with nothing left, kept [%s]", list(keep))
	}
	if keep, items := keepClear(ctx, apt, u("curl", "tzdata"), u("netplan.io")); list(keep) != "curl tzdata" || items != nil {
		t.Errorf("with nothing dragged, kept [%s]", list(keep))
	}
	// A trial that fails installs nothing rather than risk it.
	if keep, items := keepClear(ctx, fakeKind{name: "apt", fail: true}, u("curl", "tzdata"), u("netplan.io")); len(keep) != 0 || left(items) != "curl tzdata" {
		t.Errorf("after a failed trial, kept [%s]", list(keep))
	}
	// Arch installs everything together, so nothing while anything is left.
	if keep, items := keepClear(ctx, plainKind{"pacman"}, u("curl", "tzdata"), u("linux")); len(keep) != 0 || left(items) != "curl tzdata" {
		t.Errorf("pacman kept [%s]", list(keep))
	}
	// A kind that cannot be tried is installed as chosen.
	if keep, items := keepClear(ctx, plainKind{"winget"}, u("curl"), u("other")); list(keep) != "curl" || items != nil {
		t.Errorf("a kind that cannot be tried kept [%s]", list(keep))
	}
}
