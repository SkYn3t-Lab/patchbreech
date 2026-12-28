// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package guests

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// pretendGuests is a machine with guests, on a clock of its own.
type pretendGuests struct {
	clock    time.Time
	started  time.Time
	up       []string
	stopping map[string]time.Duration // how long each takes; below zero never
	asked    map[string]time.Time
	held     bool
	refuses  bool // to start any
	restarts int
	pending  bool
	working  bool
	did      []string
}

func (p *pretendGuests) settle() {
	p.up = slices.DeleteFunc(p.up, func(n string) bool {
		at, ok := p.asked[n]
		if takes := p.stopping[n]; !ok || takes < 0 || p.clock.Sub(at) < takes {
			return false
		}
		delete(p.asked, n)
		return true
	})
}

func (p *pretendGuests) running(context.Context) ([]guest, error) {
	p.settle()
	var all []guest
	for _, n := range p.up {
		all = append(all, guest{Kind: "vmware", Name: n})
	}
	return all, nil
}
func (p *pretendGuests) stop(_ context.Context, g guest) error {
	p.did, p.asked[g.Name] = append(p.did, "stop "+g.Name), p.clock
	return nil
}
func (p *pretendGuests) start(_ context.Context, g guest) error {
	p.did = append(p.did, "start "+g.Name)
	if p.refuses {
		return errors.New("no")
	}
	p.up = append(p.up, g.Name)
	return nil
}
func (p *pretendGuests) hold(context.Context) (string, error) { p.held = true; return "Auto", nil }
func (p *pretendGuests) release(_ context.Context, was string) error {
	if was != "Auto" {
		return errors.New("was not told how it was")
	}
	p.held = false
	return nil
}

func pretendKeeper(t *testing.T, p *pretendGuests) Keeper {
	p.clock = time.Date(2026, 12, 24, 3, 0, 0, 0, time.UTC)
	p.started = p.clock.Add(-24 * time.Hour)
	p.asked = map[string]time.Time{}
	return Keeper{host: p, file: guestsFile(t.TempDir() + "/agent.json"), quiet: guestsQuiet,
		now: func() time.Time { return p.clock }, booted: func() time.Time { return p.started },
		wait:    func(_ context.Context, d time.Duration) error { p.clock = p.clock.Add(d); return nil },
		busy:    func(context.Context) bool { return p.working },
		owed:    func() bool { return p.pending },
		restart: func(context.Context) error { p.restarts++; p.boot(); return nil }}
}

// boot is the machine being started again.
func (p *pretendGuests) boot() {
	p.clock = p.clock.Add(time.Minute)
	p.started = p.clock
	p.up = nil
}

func TestGuestsAreShutDownForARestartAndStartedAfterIt(t *testing.T) {
	defer logs.Reset()
	ctx := context.Background()
	p := &pretendGuests{up: []string{`V:\a\a.vmx`, `V:\b\b.vmx`}, stopping: map[string]time.Duration{`V:\a\a.vmx`: time.Minute, `V:\b\b.vmx`: 7 * time.Minute}}
	k := pretendKeeper(t, p)
	if n, err := k.Before(ctx); n != 2 || err != nil {
		t.Fatalf("%d, %v", n, err)
	}
	if len(p.up) != 0 || !p.held {
		t.Fatalf("before the restart %v run, held %v", p.up, p.held)
	}
	k.After(ctx)
	if len(p.up) != 0 {
		t.Fatal("started before the restart came")
	}
	p.boot()
	// Windows works on, asks for another restart, and works on again.
	p.working = true
	p.clock = p.clock.Add(time.Minute)
	k.After(ctx)
	p.pending = true
	k.After(ctx)
	p.pending = false
	if p.restarts != 1 || len(p.up) != 0 || !p.held {
		t.Fatalf("restarted %d times, %v run, held %v", p.restarts, p.up, p.held)
	}
	p.clock = p.clock.Add(guestsQuiet + time.Second)
	k.After(ctx)
	if len(p.up) != 0 {
		t.Error("started while an update is installed")
	}
	p.working = false
	k.After(ctx)
	if len(p.up) != 2 || p.held {
		t.Errorf("after it %v run, held %v", p.up, p.held)
	}
	if _, err := os.Stat(k.file); err == nil {
		t.Error("what was stopped is still written down")
	}
	did := len(p.did)
	k.After(ctx)
	if len(p.did) != did {
		t.Error("something was done with nothing to do")
	}
}

func TestAGuestThatStaysUpCallsTheRestartOff(t *testing.T) {
	defer logs.Reset()
	p := &pretendGuests{up: []string{`V:\a\a.vmx`, `V:\stuck\stuck.vmx`}, stopping: map[string]time.Duration{`V:\stuck\stuck.vmx`: -1}}
	k := pretendKeeper(t, p)
	n, err := k.Before(context.Background())
	if n != 0 || err == nil || !strings.Contains(err.Error(), "still running: stuck") {
		t.Fatalf("%d, %v", n, err)
	}
	if len(p.up) != 2 || p.held {
		t.Errorf("afterward %v run, held %v", p.up, p.held)
	}
	if _, err := os.Stat(k.file); err == nil {
		t.Error("it is still written down")
	}
}

func TestARestartThatCannotBeMadeStartsTheGuestsAtOnce(t *testing.T) {
	defer logs.Reset()
	p := &pretendGuests{up: []string{"a", "b"}, stopping: map[string]time.Duration{}}
	k := pretendKeeper(t, p)
	k.CalledOff(context.Background()) // nothing was stopped: nothing to do
	if _, err := k.Before(context.Background()); err != nil || len(p.up) != 0 {
		t.Fatal(p.up, err)
	}
	k.CalledOff(context.Background())
	if len(p.up) != 2 || p.held {
		t.Errorf("%v run, held %v", p.up, p.held)
	}
}

func TestARestartThatNeverComesStartsTheGuestsAgain(t *testing.T) {
	defer logs.Reset()
	p := &pretendGuests{up: []string{"a"}, stopping: map[string]time.Duration{}}
	k := pretendKeeper(t, p)
	if _, err := k.Before(context.Background()); err != nil {
		t.Fatal(err)
	}
	p.clock = p.clock.Add(guestsNoRestart + time.Second)
	k.After(context.Background())
	if len(p.up) != 1 || p.held {
		t.Errorf("%v run, held %v", p.up, p.held)
	}
}

func TestTheMachineIsNotRestartedForEver(t *testing.T) {
	defer logs.Reset()
	p := &pretendGuests{up: []string{"a"}, stopping: map[string]time.Duration{}, pending: true, working: true}
	k := pretendKeeper(t, p)
	if _, err := k.Before(context.Background()); err != nil {
		t.Fatal(err)
	}
	p.boot()
	for range 100 {
		p.clock = p.clock.Add(time.Minute)
		k.After(context.Background())
	}
	if p.restarts != guestsAgain || len(p.up) != 1 {
		t.Errorf("restarted %d times, %v run", p.restarts, p.up)
	}
	// One that cannot be started is given up on, and said.
	p = &pretendGuests{up: []string{"a"}, stopping: map[string]time.Duration{}, refuses: true}
	k = pretendKeeper(t, p)
	k.Before(context.Background())
	p.boot()
	for range 100 {
		p.clock = p.clock.Add(time.Minute)
		k.After(context.Background())
	}
	if n := len(slices.DeleteFunc(p.did, func(s string) bool { return s != "start a" })); n != guestsTries {
		t.Errorf("it was tried %d times", n)
	}
}

func TestGuestsAreReadFromWhatTheyPrint(t *testing.T) {
	all, err := parseGuests("vmware\tV:\\web one\\web one.vmx\r\nvmware\tV:\\b\\b.vmx\r\ndone\r\n")
	if err != nil || len(all) != 2 || all[0].short() != "web one" {
		t.Errorf("%v, %v", all, err)
	}
	if _, err := parseGuests("vmware\tV:\\b\\b.vmx\r\n"); err == nil {
		t.Error("an answer that was cut short was taken")
	}
	if _, err := parseGuests("vmware\tV:\\b\\b.vmx\nunknown\tVBoxHeadless.exe\ndone\n"); !errors.Is(err, errGuestUnknown) {
		t.Errorf("one that cannot be shut down: %v", err)
	}
}
