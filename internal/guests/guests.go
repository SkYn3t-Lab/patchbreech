// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

// Package guests shuts the virtual machines of a machine down before it
// restarts, and starts them again after it.
package guests

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// Restarting a machine that runs virtual machines.
//
// VMware Workstation does not shut its guests down when its host restarts:
// they lose their power. libvirt does only where a service of its own is
// switched on. So before the agent restarts a machine it shuts the running
// guests down from inside, and does not restart it when one stays up. Hyper-V
// and Proxmox VE see to their guests themselves and are left to it.
//
// After the restart it starts the guests it stopped, and no others. On
// Windows not at once: installing updates can take a second restart, which
// Windows makes by itself a minute or two after the first, and a guest that
// is starting by then loses its power after all. So the guests are kept from
// starting until Windows has been quiet for a while.
//
// The portal may run on one of the guests. Then the agent has nobody to
// tell until they are up again, and tells it then: a result that could not
// be delivered is kept (internal/agent/agent.go).

// guest is one virtual machine that runs on this one.
type guest struct {
	Kind string `json:"kind"` // "vmware", "libvirt", "virtualbox" or "xcp-ng"
	Name string `json:"name"` // its .vmx file, or its name
	// ID and Owner are of VirtualBox: the number of the guest, and the
	// account it belongs to. XCP-ng's have an ID too, since names repeat there.
	ID    string `json:"id,omitempty"`
	Owner string `json:"owner,omitempty"`
}

// short is what a guest is called in a message.
func (g guest) short() string {
	name := g.Name[strings.LastIndexAny(g.Name, `/\`)+1:]
	return strings.TrimSuffix(name, ".vmx")
}

// guestHost is what looks after the guests of a machine.
type guestHost interface {
	// running lists the guests that run. One it can see and not stop is
	// an error, because a restart would cut its power.
	running(ctx context.Context) ([]guest, error)
	// stop asks a guest to shut down; it may return before it has.
	stop(ctx context.Context, g guest) error
	start(ctx context.Context, g guest) error
	// hold keeps guests from starting with the machine and says how that
	// was set, and release sets it back.
	hold(ctx context.Context) (string, error)
	release(ctx context.Context, was string) error
}

const (
	// guestsStop is how long guests have to shut down. A server with many
	// services was seen to take seven minutes.
	guestsStop = 15 * time.Minute
	// guestsQuiet is how long a Windows machine has to be up, with nothing
	// being installed, before its guests are started. It was seen to restart
	// by itself 93 seconds after a start. guestsLatest is when they are
	// started whatever Windows is doing.
	guestsQuiet  = 5 * time.Minute
	guestsLatest = 15 * time.Minute
	// guestsNoRestart is how long a restart that was asked for may take to
	// begin. After that it is not coming, and the guests are started again.
	guestsNoRestart = 10 * time.Minute
	// guestsAgain is how many more times the machine is restarted when the
	// updates ask for it, while no guest runs.
	guestsAgain = 3
	// guestsTries is how often starting them is tried.
	guestsTries = 10
)

// stoppedGuests is what the agent writes down before it restarts the
// machine, and goes by after.
type stoppedGuests struct {
	Guests  []guest   `json:"guests"`
	Was     string    `json:"was,omitempty"` // what hold said
	Booted  time.Time `json:"booted"`        // when the machine had started
	Stopped time.Time `json:"stopped"`
	Again   int       `json:"again,omitempty"`
	Tries   int       `json:"tries,omitempty"`
}

func guestsFile(statePath string) string { return statePath + ".guests" }

// Keeper is the guests of this machine with what a test puts in its
// place.
type Keeper struct {
	host   guestHost
	file   string
	now    func() time.Time
	booted func() time.Time
	wait   func(ctx context.Context, d time.Duration) error
	// busy says whether an update is being installed, and owed whether the
	// machine asks for another restart. restart makes one at once.
	quiet   time.Duration // how long the machine has to be up first
	busy    func(ctx context.Context) bool
	owed    func() bool
	restart func(ctx context.Context) error
}

// Before shuts the running guests down ahead of a restart, and writes down
// which. It returns how many, or an error when the machine must not restart.
func (k Keeper) Before(ctx context.Context) (int, error) {
	all, err := k.host.running(ctx)
	if err != nil {
		return 0, fmt.Errorf("the virtual machines running here could not all be seen to, and a restart would cut their power: %w", err)
	}
	if len(all) == 0 {
		return 0, nil
	}
	s := stoppedGuests{Guests: all, Booted: k.booted(), Stopped: k.now()}
	if s.Was, err = k.host.hold(ctx); err != nil {
		return 0, fmt.Errorf("the virtual machines here could not be kept from starting too early: %w", err)
	}
	// Written before the first is stopped: whatever happens to the agent
	// from here on, it knows which to start.
	if err := k.keep(s); err != nil {
		k.host.release(ctx, s.Was)
		return 0, fmt.Errorf("which virtual machines run here could not be written down: %w", err)
	}
	var why []string
	for _, g := range all {
		logs.Logf("info", "Shutting a virtual machine down before the restart", "name", g.short())
		if err := k.host.stop(ctx, g); err != nil {
			why = append(why, g.short()+": "+err.Error())
		}
	}
	up := all
	for until := k.now().Add(guestsStop); ; {
		now, err := k.host.running(ctx)
		if err == nil {
			up = now
		}
		if err == nil && len(up) == 0 {
			s.Stopped = k.now()
			return len(all), k.keep(s)
		}
		// One that could not even be asked will not stop by itself.
		if len(why) > 0 || !k.now().Before(until) {
			break
		}
		if err := k.wait(ctx, 5*time.Second); err != nil {
			why = append(why, err.Error())
			break
		}
	}
	// Called off: whatever had stopped is started again.
	back, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Minute)
	defer cancel()
	k.startAll(back, s)
	var names []string
	for _, g := range up {
		names = append(names, g.short())
	}
	said := "still running: " + strings.Join(names, ", ")
	if len(why) > 0 {
		said += " (" + strings.Join(why, "; ") + ")"
	}
	return 0, fmt.Errorf("not every virtual machine here shut down, and a restart would have cut its power. %s. Those that had shut down were started again", said)
}

// CalledOff starts the guests again after a restart that could not be made.
func (k Keeper) CalledOff(ctx context.Context) {
	b, err := os.ReadFile(k.file)
	var s stoppedGuests
	if err == nil && json.Unmarshal(b, &s) == nil {
		k.startAll(ctx, s)
	}
}

// After goes on with what before began, whenever the agent looks. It never
// waits, and costs a look at one file while there is nothing to do.
func (k Keeper) After(ctx context.Context) {
	b, err := os.ReadFile(k.file)
	if err != nil {
		return
	}
	var s stoppedGuests
	if json.Unmarshal(b, &s) != nil || len(s.Guests) == 0 {
		os.Remove(k.file)
		return
	}
	booted := k.booted()
	// The clock is set right during a start, so two readings of when that
	// was can differ by a little.
	if d := booted.Sub(s.Booted).Abs(); d < 30*time.Second {
		if k.now().Sub(s.Stopped) < guestsNoRestart {
			return
		}
		logs.Logf("warn", "The restart the virtual machines were shut down for did not come; they are started again")
		k.startAll(ctx, s)
		return
	}
	up := k.now().Sub(booted)
	if up < guestsLatest {
		if k.owed() && s.Again < guestsAgain {
			running, err := k.host.running(ctx)
			if err != nil || len(running) > 0 {
				logs.Logf("warn", "The machine asks for another restart and a virtual machine runs already; it is not restarted")
				k.startAll(ctx, s)
				return
			}
			s.Again, s.Booted, s.Stopped = s.Again+1, booted, k.now()
			if err := k.keep(s); err != nil {
				logs.Logf("error", "What was shut down for a restart could not be written down", "why", err.Error())
				return
			}
			logs.Logf("info", "The updates ask for another restart; it is made now, while no virtual machine runs", "time", s.Again)
			if err := k.restart(ctx); err != nil {
				logs.Logf("error", "The machine could not be restarted", "why", err.Error())
				k.startAll(ctx, s)
			}
			return
		}
		if k.busy(ctx) || up < k.quiet {
			return
		}
	}
	k.startAll(ctx, s)
}

// startAll sets back what hold set and starts the guests that do not run.
// It forgets them when all do, and tries again at the next look otherwise.
func (k Keeper) startAll(ctx context.Context, s stoppedGuests) {
	if err := k.host.release(ctx, s.Was); err != nil {
		logs.Logf("warn", "What starts virtual machines with this one could not be set back", "why", err.Error())
	}
	missing := func() []guest {
		running, err := k.host.running(ctx)
		if err != nil {
			return s.Guests
		}
		return slices.DeleteFunc(slices.Clone(s.Guests), func(g guest) bool { return slices.Contains(running, g) })
	}
	var why []string
	for _, g := range missing() {
		if err := k.host.start(ctx, g); err != nil {
			why = append(why, g.short()+": "+err.Error())
		}
	}
	left := missing()
	if len(left) == 0 {
		os.Remove(k.file)
		logs.Logf("info", "The virtual machines that were shut down run again", "machines", len(s.Guests))
		return
	}
	s.Tries++
	if s.Tries >= guestsTries {
		os.Remove(k.file)
		for _, g := range left {
			logs.Logf("error", "A virtual machine that was shut down for a restart could not be started again; start it by hand", "name", g.short(), "why", strings.Join(why, "; "))
		}
		return
	}
	k.keep(s)
	logs.Logf("warn", "Not every virtual machine runs again yet; it is tried again", "missing", len(left), "why", strings.Join(why, "; "))
}

func (k Keeper) keep(s stoppedGuests) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err := os.WriteFile(k.file+".new", b, 0o600); err != nil {
		return err
	}
	return os.Rename(k.file+".new", k.file)
}

// errGuestUnknown is a guest that is seen running and cannot be stopped
// from here.
var errGuestUnknown = errors.New("a virtual machine runs here that patchbreech cannot shut down")

var errGuestsCutShort = errors.New("the list of virtual machines that run was cut short")

// Here is the keeper of the guests of this machine.
func Here(statePath string) Keeper {
	return Keeper{host: Local(), file: guestsFile(statePath), now: time.Now, booted: startedAt, wait: hostos.Pause,
		quiet: guestsSettle, busy: installing, owed: updates.RebootRequired, restart: restartNow}
}
