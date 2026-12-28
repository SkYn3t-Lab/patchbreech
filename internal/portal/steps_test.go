// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

func TestTurnsOfARollOutInSteps(t *testing.T) {
	var ten []Device
	for _, n := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"} {
		ten = append(ten, Device{ID: n, Name: n})
	}
	for _, c := range []struct {
		j    Job
		want []int
	}{
		{Job{Rollout: "canary"}, []int{0, 1, 1, 1, 1, 1, 1, 1, 1, 1}},
		{Job{Rollout: "canary", StepFirst: 2, StepShare: 30}, []int{0, 0, 1, 1, 1, 2, 2, 2, 3, 3}},
		{Job{Rollout: "canary", StepFirst: 20}, []int{0, 0, 0, 0, 0, 0, 0, 0, 0, 0}},
		{Job{Rollout: "serial"}, []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}},
		{Job{}, []int{0, 0, 0, 0, 0, 0, 0, 0, 0, 0}},
	} {
		if got := c.j.inTurn(slices.Clone(ten)); !slices.Equal(got, c.want) {
			t.Errorf("%+v: %v, want %v", c.j, got, c.want)
		}
	}
}

func TestSettingsThatMeanNothingArePutAway(t *testing.T) {
	j := &Job{StepFirst: 3, StepWait: 5, Defers: 2}
	if err := j.stepsFit(); err != nil || j.StepFirst != 0 || j.StepWait != 0 || j.Defers != 0 {
		t.Errorf("%v %+v", err, j)
	}
	for _, bad := range []Job{{AheadHours: 1000}, {WarnMinutes: 61}, {Rollout: "canary", StepShare: 101}, {AfterJob: "x", AfterPercent: 101}} {
		if bad.stepsFit() == nil {
			t.Errorf("%+v was taken", bad)
		}
	}
}

func TestStartTimesAreSpreadTheSameEveryTime(t *testing.T) {
	window := time.Hour
	a, b := spreadOf("job", "one", window), spreadOf("job", "two", window)
	if a != spreadOf("job", "one", window) || a == b || a < 0 || a >= window || b >= window {
		t.Errorf("%v %v", a, b)
	}
}

// oneJob is a job that restarts nothing and installs everything.
func oneJob(title string, devices ...*holdDevice) *Job {
	j := &Job{Title: title, When: "now", Reboot: "never", Enabled: true, Select: model.Selection{Mode: "all"}}
	for _, d := range devices {
		j.Devices = append(j.Devices, d.id)
	}
	return j
}

func take(t *testing.T, s *site, d *holdDevice, caps model.Caps) *model.Task {
	t.Helper()
	got, err := s.p.Poll(d.id, d.secret, caps)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 {
		return nil
	}
	return &got[0]
}

func end(t *testing.T, s *site, d *holdDevice, task *model.Task, state string) {
	t.Helper()
	if task == nil {
		t.Fatal("no work was handed out")
	}
	if err := s.p.Finish(d.id, d.secret, task.ID, state, nil); err != nil {
		t.Fatal(err)
	}
}

func save(t *testing.T, s *site, j *Job) {
	t.Helper()
	if err := s.p.SaveJob("ann", j); err != nil {
		t.Fatal(err)
	}
}

func TestTheNextStepWaits(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	a, b := newHoldDevice(t, s, "a"), newHoldDevice(t, s, "b")
	j := oneJob("slow", a, b)
	j.Rollout, j.StepWait = "serial", 30
	save(t, s, j)
	end(t, s, a, take(t, s, a, model.Caps{}), "done")
	if take(t, s, b, model.Caps{}) != nil {
		t.Fatal("the second device did not wait")
	}
	for _, task := range s.p.tasks {
		if task.DeviceID == b.id {
			if wait := time.Until(task.NotBefore); wait < 29*time.Minute || wait > 30*time.Minute || task.NotAfter.Sub(task.NotBefore) != 24*time.Hour {
				t.Errorf("waits %v, window %v", wait, task.NotAfter.Sub(task.NotBefore))
			}
		}
	}
}

func TestAJobWaitsForEnoughOfAnEarlierOne(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	a, b := newHoldDevice(t, s, "a"), newHoldDevice(t, s, "b")
	first := oneJob("first", a, b)
	save(t, s, first)
	for _, c := range []struct {
		percent int
		starts  bool
	}{{50, true}, {100, false}} {
		second := oneJob("second", a)
		second.AfterJob, second.AfterPercent = first.ID, c.percent
		save(t, s, second)
		s.p.tick(time.Now())
		if c.percent == 50 {
			if len(s.p.latestRun(second.ID, time.Time{})) != 0 {
				t.Fatal("it did not wait")
			}
			end(t, s, a, take(t, s, a, model.Caps{}), "done")
			end(t, s, b, take(t, s, b, model.Caps{}), "failed")
			s.p.tick(time.Now())
		}
		if got := len(s.p.latestRun(second.ID, time.Time{})) == 1; got != c.starts {
			t.Errorf("%d%%: started %v", c.percent, got)
		}
		if !c.starts && s.p.jobs[second.ID].Enabled {
			t.Error("a job passed over is still waiting")
		}
	}
	circle := *first
	circle.AfterJob = first.ID
	if err := s.p.ChangeJob("ann", first.ID, &circle); err == nil || !strings.Contains(err.Error(), "circle") {
		t.Errorf("a job waiting for itself: %v", err)
	}
}

func TestDevicesThatJoinLaterOrComeBack(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	a := newHoldDevice(t, s, "a")
	j := oneJob("open")
	j.Tags, j.Until, j.WindowMinutes = []string{"linux"}, time.Now().Add(48*time.Hour), 5
	save(t, s, j)
	runsOf := func(d *holdDevice) (n int, state string) {
		for _, task := range s.p.tasks {
			if task.JobID == j.ID && task.DeviceID == d.id {
				n, state = n+1, task.State
			}
		}
		return n, state
	}
	b := newHoldDevice(t, s, "b")
	s.p.tick(time.Now())
	if n, state := runsOf(b); n != 1 || state != "queued" {
		t.Fatalf("the device that joined: %d %s", n, state)
	}
	// Away past the window, and then back.
	s.p.tick(time.Now().Add(10 * time.Minute))
	if _, state := runsOf(a); state != "timed-out" {
		t.Fatalf("%s", state)
	}
	s.p.tick(time.Now())
	if _, state := runsOf(a); state != "timed-out" {
		t.Fatal("given work again without having come back")
	}
	s.p.devices[a.id].LastPoll = time.Now().Add(time.Hour)
	s.p.tick(time.Now())
	if n, state := runsOf(a); n != 1 || state != "queued" {
		t.Fatalf("back: %d %s", n, state)
	}
	s.p.tick(time.Now().Add(49 * time.Hour))
	if s.p.jobs[j.ID].Enabled {
		t.Error("still taking in after its date")
	}
}

func TestDownloadingAheadIsAskedOnce(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	a := newHoldDevice(t, s, "a")
	j := oneJob("tonight", a)
	j.When, j.At, j.AheadHours = "once", time.Now().Add(2*time.Hour), 3
	save(t, s, j)
	if take(t, s, a, model.Caps{Root: true}) != nil {
		t.Fatal("an agent that cannot download ahead was asked to")
	}
	got := take(t, s, a, model.Caps{Root: true, Ahead: true})
	if got == nil || !got.Ahead || len(got.Steps) != 1 || got.Steps[0].Kind != "apply" {
		t.Fatalf("%+v", got)
	}
	if take(t, s, a, model.Caps{Root: true, Ahead: true}) != nil || len(s.p.tasks) != 0 {
		t.Error("asked twice, or kept as a run")
	}
}

func TestTheNewSettingsAreReadAndWrittenAlike(t *testing.T) {
	in := jobExtras{StepShare: 10, AfterJob: "x", TakeUntil: "2026-10-08T03:00:00Z", Spread: true, WarnMinutes: 5, Defers: 1, MaxChanges: 3}
	j := &Job{}
	if err := in.put(j); err != nil {
		t.Fatal(err)
	}
	if got := extrasOf(j); !reflect.DeepEqual(got, in) {
		t.Errorf("%+v", got)
	}
	in.TakeUntil = "tomorrow"
	if in.put(j) == nil {
		t.Error("a date that is none was taken")
	}
}

// A job that is no policy keeps its limit all the way to the device.
func TestAJobsLimitReachesTheDevice(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	a := newHoldDevice(t, s, "a")
	j := oneJob("limited", a)
	j.Select.Most = 1
	save(t, s, j)
	task := take(t, s, a, model.Caps{})
	if task == nil {
		t.Fatal("no work was handed out")
	}
	for _, step := range task.Steps {
		if step.Kind == "apply" && step.Select != nil && step.Select.Most == 1 {
			return
		}
	}
	t.Errorf("the limit was lost on the way: %+v", task.Steps)
}
