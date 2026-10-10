// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"time"
)

// Applier is a provider that can install updates as well as find them.
type Applier interface {
	Apply(ctx context.Context, updates []Update) error
}

// Refresher is a provider with a local index of what is available that can
// be brought up to date before a scan.
type Refresher interface {
	Refresh(ctx context.Context) error
}

// abortExit is the exit status with which a script stops the whole job:
// nothing after it runs, and the job is recorded as aborted.
const abortExit = 12

// host is the machine a piece of work is carried out on: this one, or a
// target this agent looks after.
type host struct {
	list        []Provider
	admin       bool // may refresh indexes and install
	script      func(ctx context.Context, shell, body string) (int, string)
	needsReboot func(ctx context.Context) bool
	// reboot restarts the machine. It is nil when that is not allowed here.
	reboot func(ctx context.Context) (string, error)
}

// localHost is this machine.
func localHost(list []Provider, caps Caps) host {
	h := host{list: list, admin: caps.Root, script: runScript, needsReboot: func(context.Context) bool { return rebootRequired() }}
	if caps.Reboot {
		h.reboot = func(ctx context.Context) (string, error) {
			// A minute's delay leaves time to send the result first.
			cmd := exec.CommandContext(ctx, "shutdown", "-r", "+1")
			if runtime.GOOS == "windows" {
				cmd = exec.CommandContext(ctx, "shutdown", "/r", "/t", "60")
			} else if _, err := exec.LookPath("shutdown"); err != nil {
				// Alpine and OpenWrt have no shutdown, only a reboot that acts
				// at once, so the wait is done here, in a shell left behind.
				cmd = exec.CommandContext(ctx, "sh", "-c", "command -v reboot >/dev/null || exit 127; (sleep 60; reboot) >/dev/null 2>&1 &")
			}
			if out, err := cmd.CombinedOutput(); err != nil {
				return "", fmt.Errorf("%w: %s", err, out)
			}
			return "The device restarts in one minute.", nil
		}
	}
	return h
}

// keepClear takes out of the chosen updates every one whose installation
// would also install an update the job leaves out, and returns those as
// items that were left, each saying what it would have brought with it.
//
// A package manager installs what a package depends on, at the version it
// depends on: choosing a library can bring in the program it belongs to.
// So the chosen set is tried without changing anything, and whatever would
// drag a left update along is left as well. A kind of update that installs
// everything together, as Arch's does, installs nothing while anything of
// its kind is left. A kind that cannot be tried is installed as chosen.
func keepClear(ctx context.Context, p Provider, chosen, skipped []Update) ([]Update, []ItemResult) {
	if len(chosen) == 0 || len(skipped) == 0 {
		return chosen, nil
	}
	left := map[string]Update{}
	for _, u := range skipped {
		left[u.Name] = u
	}
	leave := func(u Update, with string) ItemResult {
		return ItemResult{u.Provider, u.Name, u.Current, u.Target, "left", "Left: installing it would also install " + with + ", which this job leaves."}
	}
	if p.Name() == "pacman" {
		var out []ItemResult
		for _, u := range chosen {
			out = append(out, leave(u, skipped[0].Name))
		}
		return nil, out
	}
	sim, ok := p.(Simulator)
	if !ok {
		return chosen, nil
	}
	// drags names a left update that installing these would install, or
	// nothing. If the trial itself fails, the answer is the cautious one.
	drags := func(us []Update) string {
		names, err := sim.WouldInstall(ctx, us)
		if err != nil {
			return skipped[0].Name
		}
		for _, n := range names {
			if _, is := left[n]; is {
				return n
			}
		}
		return ""
	}
	if drags(chosen) == "" {
		return chosen, nil
	}
	var keep []Update
	var out []ItemResult
	for _, u := range chosen {
		if with := drags([]Update{u}); with != "" {
			out = append(out, leave(u, with))
		} else {
			keep = append(keep, u)
		}
	}
	// Each is clear alone; together they must be too.
	if len(keep) > 0 {
		if with := drags(keep); with != "" {
			for _, u := range keep {
				out = append(out, leave(u, with))
			}
			keep = nil
		}
	}
	return keep, out
}

// runTask carries out one piece of work from the portal, step by step, and
// returns how it ended and what each step did.
func runTask(ctx context.Context, t Task, caps Caps, h host) (string, []StepResult) {
	list := h.list
	if !t.NotAfter.IsZero() && time.Now().After(t.NotAfter) {
		return "timed-out", nil
	}
	state := "done"
	var results []StepResult
	stopped := false
	for _, s := range t.Steps {
		r := StepResult{Kind: s.Kind, Name: s.Name, Status: "ok"}
		switch {
		case stopped:
			r.Status = "skipped"
		case s.Kind == "scan":
			// Every piece of work is followed by a fresh report anyway.
		case s.Kind == "refresh":
			for _, p := range list {
				if rf, ok := p.(Refresher); ok && p.Present(ctx) {
					if err := rf.Refresh(ctx); err != nil {
						r.Status, r.Output = "failed", p.Name()+": "+err.Error()
					}
				}
			}
		case s.Kind == "script":
			if !caps.Scripts {
				r.Status, r.Output = "refused", "This device's agent was not started with --allow-scripts."
			} else {
				r.Exit, r.Output = h.script(ctx, s.Shell, s.Body)
				switch r.Exit {
				case 0:
				case abortExit:
					r.Status = "aborted"
				default:
					r.Status = "failed"
				}
			}
		case s.Kind == "apply":
			r.Items, r.Output = applyStep(ctx, *s.Select, t.Retries, t.RetryDelay, h)
			for _, it := range r.Items {
				if it.Status == "failed" {
					r.Status = "failed"
				}
			}
		case s.Kind == "reboot":
			switch {
			case s.IfRequired && !h.needsReboot(ctx):
				r.Output = noRestartWords
			case h.reboot == nil:
				r.Status, r.Output = "refused", "Restarting this device has not been allowed on the agent that looks after it."
			default:
				if msg, err := h.reboot(ctx); err != nil {
					r.Status, r.Output = "failed", err.Error()
				} else {
					r.Output = msg
				}
			}
		default:
			r.Status, r.Output = "refused", "This agent does not know the step "+s.Kind+"."
		}
		switch r.Status {
		case "aborted":
			state, stopped = "aborted", true
		case "failed", "refused":
			state = "failed"
			stopped = !t.ContinueOnFailure
		}
		results = append(results, r)
	}
	return state, results
}

// applyStep installs what a selection covers and then scans again to see
// what actually happened: an update that is still pending did not install,
// whatever the installer said.
func applyStep(ctx context.Context, sel Selection, retries, delay int, h host) ([]ItemResult, string) {
	list := h.list
	var items []ItemResult
	var notes bytes.Buffer
	for _, p := range list {
		if !p.Present(ctx) {
			continue
		}
		if rf, ok := p.(Refresher); ok && h.admin {
			rf.Refresh(ctx)
		}
		pending, err := p.Scan(ctx)
		if err != nil {
			fmt.Fprintf(&notes, "%s: the scan before installing did not finish: %v\n", p.Name(), err)
		}
		chosen, blocked, skipped := sel.pick(pending)
		for _, u := range blocked {
			items = append(items, ItemResult{u.Provider, u.Name, u.Current, u.Target, "blocked", u.Blocked})
		}
		for _, u := range skipped {
			items = append(items, ItemResult{u.Provider, u.Name, u.Current, u.Target, "left", sel.leaves(u)})
		}
		// Keep clear of every pending update the narrowing rules out, whether
		// or not the job's mode had chosen it: a routine security fix must
		// not bring in a kernel that happens not to be a security fix.
		var avoid []Update
		for _, u := range pending {
			if u.Target != "" && u.Blocked == "" && sel.leaves(u) != "" {
				avoid = append(avoid, u)
			}
		}
		var dragging []ItemResult
		chosen, dragging = keepClear(ctx, p, chosen, avoid)
		items = append(items, dragging...)
		if len(chosen) == 0 {
			continue
		}
		ap, ok := p.(Applier)
		if !ok {
			for _, u := range chosen {
				items = append(items, ItemResult{u.Provider, u.Name, u.Current, u.Target, "failed", "this agent cannot install " + p.Name() + " updates yet"})
			}
			continue
		}
		left, why := chosen, ""
		// refused is what the last install itself said was not installed.
		// Its word stands over the scan's: an update whose package a failed
		// install took away is no longer listed, and is not installed.
		var refused notInstalled
		for attempt := 0; attempt <= retries && len(left) > 0; attempt++ {
			if attempt > 0 {
				select {
				case <-ctx.Done():
				case <-time.After(time.Duration(delay) * time.Second):
				}
			}
			refused = nil
			if err := ap.Apply(ctx, left); err != nil {
				why = err.Error()
				errors.As(err, &refused)
			}
			after, _ := p.Scan(ctx)
			done, next := settledAfter(left, after)
			for _, d := range done {
				if _, not := refused[d.Name]; not {
					next = append(next, Update{Provider: d.Provider, Name: d.Name, Current: d.From, Target: d.To})
					continue
				}
				items = append(items, d)
			}
			left = next
		}
		for _, u := range left {
			reason := why
			if said, ok := refused[u.Name]; ok {
				reason = said
			}
			if reason == "" {
				reason = "still pending after the install"
			}
			items = append(items, ItemResult{u.Provider, u.Name, u.Current, u.Target, "failed", clip(reason, 400)})
		}
	}
	return items, notes.String()
}

// waitsForRestart is what is said of an update that is installed and is
// finished by a restart.
const waitsForRestart = "Installed. It is finished when the machine is restarted."

// settledAfter sorts the updates an install was asked for by what a scan
// afterward says of each. One the scan no longer lists is installed. One
// it lists as installed and waiting for a restart is installed too, and
// said to wait: Windows Update goes on listing such an update until the
// machine has restarted, and to call it failed would have it installed
// again and again. Any other is still to be done.
func settledAfter(asked, after []Update) (done []ItemResult, left []Update) {
	still, waits := map[string]bool{}, map[string]bool{}
	for _, u := range after {
		if u.Restart == "pending" {
			waits[u.Name+"\x00"+u.Target] = true
		} else {
			still[u.Name+"\x00"+u.Target] = true
		}
	}
	for _, u := range asked {
		switch key := u.Name + "\x00" + u.Target; {
		case waits[key]:
			done = append(done, ItemResult{u.Provider, u.Name, u.Current, u.Target, "installed", waitsForRestart})
		case still[key]:
			left = append(left, u)
		default:
			done = append(done, ItemResult{u.Provider, u.Name, u.Current, u.Target, "installed", ""})
		}
	}
	return done, left
}

// runScript runs a script from the portal and returns its exit status and
// its output. The longest a script may run is fifteen minutes.
func runScript(ctx context.Context, shell, body string) (int, string) {
	pattern, argv := "patchbreech-*.sh", []string{"/bin/sh"}
	if shell == "powershell" {
		pattern, argv = "patchbreech-*.ps1", []string{"powershell", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File"}
	}
	f, err := os.CreateTemp("", pattern)
	if err != nil {
		return 1, "The script could not be written to a temporary file: " + err.Error()
	}
	defer os.Remove(f.Name())
	f.Chmod(0o700)
	f.WriteString(body)
	f.Close()

	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], append(argv[1:], f.Name())...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err = cmd.Run()
	text := out.String()
	if len(text) > 16000 {
		text = "[earlier output cut]\n" + text[len(text)-15900:]
	}
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0, text
	case ctx.Err() != nil:
		return 1, text + "\nThe script was stopped after fifteen minutes."
	case errors.As(err, &exit):
		return exit.ExitCode(), text
	}
	return 1, text + "\n" + err.Error()
}
