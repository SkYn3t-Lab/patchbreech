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

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// Applier is a provider that can install updates as well as find them.
type Applier interface {
	Apply(ctx context.Context, updates []model.Update) error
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
	name        string // the device's name for a target, empty for this machine
	list        []Provider
	admin       bool // may refresh indexes and install
	script      func(ctx context.Context, shell, body string) (int, string)
	needsReboot func(ctx context.Context) bool
	// reboot restarts the machine. It is nil when that is not allowed here.
	reboot func(ctx context.Context) (string, error)
}

// localHost is this machine.
func localHost(list []Provider, caps model.Caps, guests guestKeeper) host {
	h := host{list: list, admin: caps.Root, script: runScript, needsReboot: func(context.Context) bool { return rebootRequired() }}
	if caps.Reboot {
		h.reboot = func(ctx context.Context) (string, error) {
			stopped, err := guests.before(ctx)
			if err != nil {
				return "", err
			}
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
				if stopped > 0 {
					guests.calledOff(ctx)
				}
				return "", fmt.Errorf("%w: %s", err, out)
			}
			if stopped > 0 {
				return fmt.Sprintf("The device restarts in one minute. %s that ran on it %s shut down first, and will be started again after it.", text.Plural(stopped, "virtual machine"), map[bool]string{true: "was", false: "were"}[stopped == 1]), nil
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
func keepClear(ctx context.Context, p Provider, chosen, skipped []model.Update) ([]model.Update, []model.ItemResult) {
	if len(chosen) == 0 || len(skipped) == 0 {
		return chosen, nil
	}
	left := map[string]model.Update{}
	for _, u := range skipped {
		left[u.Name] = u
	}
	leave := func(u model.Update, with string) model.ItemResult {
		return model.ItemResult{Provider: u.Provider, Name: u.Name, From: u.Current, To: u.Target, Status: "left", Detail: "Left: installing it would also install " + with + ", which this job leaves."}
	}
	if p.Name() == "pacman" {
		var out []model.ItemResult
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
	drags := func(us []model.Update) string {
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
	var keep []model.Update
	var out []model.ItemResult
	for _, u := range chosen {
		if with := drags([]model.Update{u}); with != "" {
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
func runTask(ctx context.Context, t model.Task, caps model.Caps, h host) (string, []model.StepResult) {
	list := h.list
	if !t.NotAfter.IsZero() && time.Now().After(t.NotAfter) {
		return "timed-out", nil
	}
	state := "done"
	var results []model.StepResult
	stopped := false
	for _, s := range t.Steps {
		r := model.StepResult{Kind: s.Kind, Name: s.Name, Status: "ok"}
		switch {
		case stopped:
			r.Status = "skipped"
		case s.Kind == "scan":
			// Every piece of work is followed by a fresh report anyway.
		case s.Kind == "refresh":
			for _, p := range list {
				if _, ok := p.(Refresher); ok && p.Present(ctx) {
					if err := lists.refresh(ctx, h.name, p, time.Now()); err != nil {
						r.Status, r.Output = "failed", joinSentences(r.Output, p.Name()+": "+err.Error())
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
		case s.Kind == "check":
			if !caps.Scripts {
				r.Status, r.Output = "refused", "This device's agent was not started with --allow-scripts."
			} else {
				r.Status, r.Exit, r.Output = runPackageCheckStep(ctx, s, h.script)
			}
		case s.Kind == "apply":
			var unchecked bool
			r.Items, r.Output, unchecked = applyStep(ctx, *s.Select, t.Retries, t.RetryDelay, h)
			// An update that failed, and one nobody can say is installed,
			// both make this a step a person has to look at. So does a kind
			// of update that could not be checked: whether it had anything
			// to install is not known.
			if unsure(r.Items) || unchecked {
				r.Status = "failed"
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

// runPackageCheckStep runs a check, and when it does not hold its repair and the check
// again. The status is "failed" when it does not hold at the end.
func runPackageCheckStep(ctx context.Context, s model.Step, script func(ctx context.Context, shell, body string) (int, string)) (status string, exit int, output string) {
	exit, first := script(ctx, s.Shell, s.Body)
	if exit == 0 {
		return "ok", 0, first
	}
	if s.Repair == "" {
		return "failed", exit, first
	}
	repair, did := script(ctx, s.RepairShell, s.Repair)
	exit, then := script(ctx, s.Shell, s.Body)
	said := fmt.Sprintf("\nThe check said:\n%s\nThe repair, which ended with exit status %d, said:\n%s\nThe check said after it:\n%s", text.Clip(first, 3000), repair, text.Clip(did, 3000), text.Clip(then, 3000))
	if exit != 0 {
		return "failed", exit, "It does not hold, and its repair did not change that." + said
	}
	return "ok", 0, checkRepairedWords + said
}

// applyStep installs what a selection covers and then scans again to see
// what actually happened: an update that is still pending did not install,
// whatever the installer said.
func applyStep(ctx context.Context, sel model.Selection, retries, delay int, h host) (items []model.ItemResult, output string, unchecked bool) {
	list := h.list
	var notes bytes.Buffer
	for _, p := range list {
		if !p.Present(ctx) {
			continue
		}
		if _, ok := p.(Refresher); ok && h.admin {
			if err := lists.refresh(ctx, h.name, p, time.Now()); err != nil {
				fmt.Fprintf(&notes, "%s: the list of what can be updated could not be refreshed before installing: %v\n", p.Name(), err)
			}
			if why := lists.old(ctx, h.name, p, time.Now()); why != "" {
				unchecked = true
				fmt.Fprintf(&notes, "%s could not be checked before installing, so this job may have missed updates of it: %s\n", p.Name(), why)
			}
		}
		pending, err := p.Scan(ctx)
		if err != nil {
			unchecked = true
			fmt.Fprintf(&notes, "%s could not be checked before installing, so this job may have missed updates of it: %v\n", p.Name(), err)
		}
		chosen, blocked, skipped := sel.Pick(pending)
		for _, u := range blocked {
			items = append(items, model.ItemResult{Provider: u.Provider, Name: u.Name, From: u.Current, To: u.Target, Status: "blocked", Detail: u.Blocked})
		}
		for _, u := range skipped {
			items = append(items, model.ItemResult{Provider: u.Provider, Name: u.Name, From: u.Current, To: u.Target, Status: "left", Detail: sel.Leaves(u)})
		}
		// Keep clear of every pending update the narrowing rules out, whether
		// or not the job's mode had chosen it: a routine security fix must
		// not bring in a kernel that happens not to be a security fix.
		var avoid []model.Update
		for _, u := range pending {
			if u.Target != "" && u.Blocked == "" && sel.Leaves(u) != "" {
				avoid = append(avoid, u)
			}
		}
		var dragging []model.ItemResult
		chosen, dragging = keepClear(ctx, p, chosen, avoid)
		items = append(items, dragging...)
		if len(chosen) == 0 {
			continue
		}
		ap, ok := p.(Applier)
		if !ok {
			for _, u := range chosen {
				items = append(items, model.ItemResult{Provider: u.Provider, Name: u.Name, From: u.Current, To: u.Target, Status: "failed", Detail: "this agent cannot install " + p.Name() + " updates yet"})
			}
			continue
		}
		left, why := chosen, ""
		// refused is what the last install itself said was not installed.
		// Its word stands over the scan's: an update whose package a failed
		// install took away is no longer listed, and is not installed.
		var refused notInstalled
		// failed is the error of the last install, which carries the end of
		// what the installer printed when it is a command that ran.
		var failed error
		for attempt := 0; attempt <= retries && len(left) > 0; attempt++ {
			if attempt > 0 {
				select {
				case <-ctx.Done():
				case <-time.After(time.Duration(delay) * time.Second):
				}
			}
			refused = nil
			// trouble is what stands in the way of taking a scan's word that
			// an update it no longer lists is installed: the install said it
			// failed, or the scan afterward did not finish.
			trouble := ""
			printed := ""
			if pa, can := p.(printingApplier); can {
				printed, failed = pa.ApplyPrinted(ctx, left)
			} else {
				failed = ap.Apply(ctx, left)
			}
			// A command that failed brings what it printed with it.
			if ran := (*hostos.RanError)(nil); printed == "" && errors.As(failed, &ran) {
				printed = ran.Printed
			}
			if failed != nil {
				why = failed.Error()
				trouble = "The install said: " + why
				errors.As(failed, &refused)
				// An item's reason has room for a summary. The step's own
				// output takes the whole end of what the command printed,
				// once for the command and not once for each update.
				notes.WriteString(printedInFull(p.Name(), failed))
			}
			after, scanned := p.Scan(ctx)
			if scanned != nil && trouble == "" {
				trouble = "The scan after the install did not finish: " + scanned.Error()
			}
			done, next := settledAfter(left, after)
			if trouble != "" {
				var again []model.Update
				done, again = unlisted(ctx, p, done, refused, func(name, found string) string {
					if failed != nil {
						return installDetail(p, name, found, failed)
					}
					return text.Clip(joinSentences(found, trouble), detailMost)
				})
				next = append(next, again...)
				if len(again) == 0 && len(next) == 0 && !unsure(done) {
					fmt.Fprintf(&notes, "%s: the install reported a failure, and every update it was asked for is on the machine. %s\n", p.Name(), trouble)
				}
			}
			// What is installed may still have had something said of it.
			notes.WriteString(remark(p, printed, left, done))
			items = append(items, done...)
			left = next
		}
		for _, u := range left {
			// An update still listed after a command that failed gets the end
			// of what that command printed. Any other error is its own reason.
			reason := why
			var ran *hostos.RanError
			if said, ok := refused[u.Name]; ok {
				reason = said
			} else if errors.As(failed, &ran) {
				reason = installDetail(p, u.Name, "", failed)
			}
			if reason == "" {
				reason = "still pending after the install"
			}
			items = append(items, model.ItemResult{Provider: u.Provider, Name: u.Name, From: u.Current, To: u.Target, Status: "failed", Detail: text.Clip(reason, detailMost)})
		}
	}
	return items, endOfOutput(notes.String()), unchecked
}

// unconfirmed is the state of an update that an install which reported a
// failure was asked for and that a scan no longer lists, when nothing can
// say whether it is on the machine. It is neither installed nor failed: a
// person has to look.
const unconfirmed = "unconfirmed"

// unlisted settles the updates a scan no longer lists when that scan's
// word cannot be taken as it is, because the install reported a failure or
// the scan did not finish. An update the install itself named as not
// installed goes back to be tried again and, in the end, to fail with the
// install's reason. For the rest the kind is asked, if it can look at the
// machine: what it finds there at its target is installed, what it finds
// is not there has failed, with what it found, and is not tried again,
// since a scan no longer offers it. What no kind can speak for is
// unconfirmed, with what stood in the way. One failing package in a run of
// ten does not make failures of the nine that are there.
func unlisted(ctx context.Context, p Provider, gone []model.ItemResult, refused notInstalled, reason func(name, found string) string) (settled []model.ItemResult, again []model.Update) {
	var ask []model.Update
	for _, d := range gone {
		if refused == nil && d.Detail != waitsForRestart {
			ask = append(ask, model.Update{Provider: d.Provider, Name: d.Name, Current: d.From, Target: d.To})
		}
	}
	var said map[string]vouched
	if c, can := p.(Confirmer); can && len(ask) > 0 {
		said = c.Confirm(ctx, ask)
	}
	for _, d := range gone {
		v, spoke := said[d.Name]
		_, named := refused[d.Name]
		switch {
		case named:
			again = append(again, model.Update{Provider: d.Provider, Name: d.Name, Current: d.From, Target: d.To})
		case d.Detail == waitsForRestart, d.Detail == waitsForSignIn, refused != nil, spoke && v.there:
			// Listed as installed and waiting for a restart, or as accepted
			// and waiting for a sign-in; or the install
			// named every update it did not install and this is not one of
			// them; or found on the machine at its target.
			settled = append(settled, d)
		case spoke:
			d.Status, d.Detail = "failed", reason(d.Name, v.why)
			settled = append(settled, d)
		default:
			d.Status, d.Detail = unconfirmed, reason(d.Name, "This update is no longer listed, and that does not show it is installed")
			settled = append(settled, d)
		}
	}
	return settled, again
}

// unsure reports whether any of the items is failed or unconfirmed.
func unsure(items []model.ItemResult) bool {
	for _, i := range items {
		if i.Status == "failed" || i.Status == unconfirmed {
			return true
		}
	}
	return false
}

// waitsForRestart is what is said of an update that is installed and is
// finished by a restart.
const waitsForRestart = "Installed. It is finished when the machine is restarted."

// settledAfter sorts the updates an install was asked for by what a scan
// afterward says of each. One the scan no longer lists is installed. One
// it lists as installed and waiting for a restart is installed too, and
// said to wait (so is one that waits for its person to sign in, which the
// agent then installs): Windows Update goes on listing such an update until the
// machine has restarted, and to call it failed would have it installed
// again and again. Any other is still to be done.
func settledAfter(asked, after []model.Update) (done []model.ItemResult, left []model.Update) {
	still, waits := map[string]bool{}, map[string]string{}
	for _, u := range after {
		if u.Restart == "pending" {
			waits[u.Name+"\x00"+u.Target] = waitsForRestart
		} else if u.Restart == signInPending {
			waits[u.Name+"\x00"+u.Target] = waitsForSignIn
		} else {
			still[u.Name+"\x00"+u.Target] = true
		}
	}
	for _, u := range asked {
		switch key := u.Name + "\x00" + u.Target; {
		case waits[key] != "":
			done = append(done, model.ItemResult{Provider: u.Provider, Name: u.Name, From: u.Current, To: u.Target, Status: "installed", Detail: waits[key]})
		case still[key]:
			left = append(left, u)
		default:
			done = append(done, model.ItemResult{Provider: u.Provider, Name: u.Name, From: u.Current, To: u.Target, Status: "installed", Detail: heldDetail(u)})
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
