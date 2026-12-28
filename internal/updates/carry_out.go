// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// abortExit is the exit status with which a script stops the whole job:
// nothing after it runs, and the job is recorded as aborted.
const abortExit = 12

// Host is the machine a piece of work is carried out on: this one, or a
// target this agent looks after.
type Host struct {
	Name        string // the device's name for a target, empty for this machine
	List        []Provider
	Admin       bool // may refresh indexes and install
	Script      func(ctx context.Context, shell, body string) (int, string)
	NeedsReboot func(ctx context.Context) bool
	// Software lists what is installed, which is how a step on named software
	// is judged.
	Software func(ctx context.Context) []model.Package
	// reboot restarts the machine. It is nil when that is not allowed here.
	Reboot func(ctx context.Context) (string, error)
	// Warn tells a person signed in that a restart is coming and returns
	// when it may be made, with what happened. Nil where nobody can be told.
	Warn func(ctx context.Context, countdown time.Duration, defers int) (string, error)
}

// Together names, of each kind, what installing these updates would install:
// the updates themselves and what they need. The second result is the kinds
// that install everything or nothing.
func Together(ctx context.Context, list []Provider, chosen []model.Update) (names map[string][]string, whole map[string]bool) {
	names, whole = map[string][]string{}, map[string]bool{}
	for _, p := range list {
		var of []model.Update
		for _, u := range chosen {
			if u.Provider == p.Name() {
				of = append(of, u)
			}
		}
		if len(of) == 0 {
			continue
		}
		if p.Name() == "pacman" {
			whole["pacman"] = true
		} else if sim, ok := p.(Simulator); ok {
			if would, err := sim.WouldInstall(ctx, of); err == nil {
				names[p.Name()] = would
			}
		}
	}
	return names, whole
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

// restartGiven marks the context of an install after which the job goes on to
// restart the machine, where that is allowed: an installer that restarts it
// by itself may be started then.
type restartGiven struct{}

func mayRestart(ctx context.Context) bool { return ctx.Value(restartGiven{}) != nil }

// RunTask carries out one piece of work from the portal, step by step, and
// returns how it ended and what each step did.
func RunTask(ctx context.Context, t model.Task, caps model.Caps, h Host) (string, []model.StepResult) {
	list := h.List
	if !t.NotAfter.IsZero() && time.Now().After(t.NotAfter) {
		return "timed-out", nil
	}
	state := "done"
	var results []model.StepResult
	stopped := false
	for n, s := range t.Steps {
		r := model.StepResult{Kind: s.Kind, Name: s.Name, Status: "ok"}
		switch {
		case stopped:
			r.Status = "skipped"
		case s.Kind == "scan":
			// Every piece of work is followed by a fresh report anyway.
		case s.Kind == "refresh":
			for _, p := range list {
				if _, ok := p.(Refresher); ok && p.Present(ctx) {
					if err := Lists.refresh(ctx, h.Name, p, time.Now()); err != nil {
						r.Status, r.Output = "failed", joinSentences(r.Output, p.Name()+": "+err.Error())
					}
				}
			}
		case s.Kind == "script":
			if !caps.Scripts {
				r.Status, r.Output = "refused", "This device's agent was not started with --allow-scripts."
			} else {
				r.Exit, r.Output = h.Script(ctx, s.Shell, s.Body)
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
				r.Status, r.Exit, r.Output = runPackageCheckStep(ctx, s, h.Script)
			}
		case s.Kind == "apply":
			var unchecked bool
			then := ctx
			if h.Reboot != nil && slices.ContainsFunc(t.Steps[n+1:], func(later model.Step) bool { return later.Kind == "reboot" }) {
				then = context.WithValue(ctx, restartGiven{}, true)
			}
			r.Items, r.Output, unchecked = applyStep(then, *s.Select, t.Retries, t.RetryDelay, h)
			// An update that failed, and one nobody can say is installed,
			// both make this a step a person has to look at. So does a kind
			// of update that could not be checked: whether it had anything
			// to install is not known.
			if unsure(r.Items) || unchecked {
				r.Status = "failed"
			}
		case model.Changes(s.Kind):
			if !caps.Software {
				r.Status, r.Output = "refused", "This device's agent was not started with --allow-software."
			} else {
				r.Status, r.Items, r.Output = softwareStep(ctx, s, h)
			}
		case s.Kind == "reboot":
			switch {
			case s.IfRequired && !h.NeedsReboot(ctx):
				r.Output = model.NoRestartWords
			case h.Reboot == nil:
				r.Status, r.Output = "refused", "Restarting this device has not been allowed on the agent that looks after it."
			default:
				said := ""
				if t.Warn > 0 && h.Warn != nil {
					var err error
					if said, err = h.Warn(ctx, time.Duration(t.Warn)*time.Minute, t.Defers); err != nil {
						r.Status, r.Output = "failed", joinSentences(said, "The device was not restarted: "+err.Error())
						break
					}
				}
				if msg, err := h.Reboot(ctx); err != nil {
					r.Status, r.Output = "failed", joinSentences(said, err.Error())
				} else {
					r.Output = joinSentences(said, msg)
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
	return "ok", 0, model.CheckRepairedWords + said
}

// applyStep installs what a selection covers and then scans again to see
// what actually happened: an update that is still pending did not install,
// whatever the installer said.
func applyStep(ctx context.Context, sel model.Selection, retries, delay int, h Host) (items []model.ItemResult, output string, unchecked bool) {
	list := h.List
	var notes bytes.Buffer
	// taken is how many updates of the run's limit are used up.
	taken := 0
	for _, p := range list {
		if !p.Present(ctx) {
			continue
		}
		if _, ok := p.(Refresher); ok && h.Admin {
			if err := Lists.refresh(ctx, h.Name, p, time.Now()); err != nil {
				fmt.Fprintf(&notes, "%s: the list of what can be updated could not be refreshed before installing: %v\n", p.Name(), err)
			}
			if why := Lists.old(ctx, h.Name, p, time.Now()); why != "" {
				unchecked = true
				fmt.Fprintf(&notes, "%s could not be checked before installing, so this job may have missed updates of it: %s\n", p.Name(), why)
			}
		}
		pending, err := ScanOf(ctx, p)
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
		// What is installed but for a restart is listed until then, and is not
		// installed a second time.
		chosen = slices.DeleteFunc(chosen, func(u model.Update) bool {
			if u.Restart != "pending" {
				return false
			}
			items = append(items, model.ItemResult{Provider: u.Provider, Name: u.Name, From: u.Current, To: u.Target, Status: "left", Detail: "It is installed already, and a restart of the machine finishes it."})
			return true
		})
		var dragging []model.ItemResult
		chosen, dragging = keepClear(ctx, p, chosen, avoid)
		items = append(items, dragging...)
		if sel.Most > 0 {
			var over []model.Update
			chosen, over = atMost(p.Name(), chosen, max(sel.Most-taken, 0))
			taken += len(chosen)
			for _, u := range over {
				items = append(items, model.ItemResult{Provider: u.Provider, Name: u.Name, From: u.Current, To: u.Target, Status: "left", Detail: overLimit(sel.Most, p.Name())})
			}
		}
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
			after, scanned := ScanOf(ctx, p)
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

// atMost divides what was chosen of one kind into what a run with room for
// this many still installs and what is left for the next run, security
// fixes first. Arch Linux supports only whole-system upgrades, so there it
// is everything or nothing.
func atMost(kind string, chosen []model.Update, room int) (now, later []model.Update) {
	if len(chosen) <= room {
		return chosen, nil
	}
	if kind == "pacman" {
		return nil, chosen
	}
	sorted := slices.Clone(chosen)
	slices.SortStableFunc(sorted, func(a, b model.Update) int {
		switch {
		case a.Security == b.Security:
			return 0
		case a.Security:
			return -1
		}
		return 1
	})
	return sorted[:room], sorted[room:]
}

func overLimit(most int, kind string) string {
	if kind == "pacman" {
		return fmt.Sprintf("Left: this run installs at most %d updates, and Arch Linux upgrades everything or nothing. Raise the limit or install these by a job without one.", most)
	}
	return fmt.Sprintf("Left for the next run: this run installs at most %d updates.", most)
}

// Unconfirmed is the state of an update that an install which reported a
// failure was asked for and that a scan no longer lists, when nothing can
// say whether it is on the machine. It is neither installed nor failed: a
// person has to look.
const Unconfirmed = "unconfirmed"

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
			d.Status, d.Detail = Unconfirmed, reason(d.Name, "This update is no longer listed, and that does not show it is installed")
			settled = append(settled, d)
		}
	}
	return settled, again
}

// unsure reports whether any of the items is failed or unconfirmed.
func unsure(items []model.ItemResult) bool {
	for _, i := range items {
		if i.Status == "failed" || i.Status == Unconfirmed {
			return true
		}
	}
	return false
}

// movedOn says that a program is at a newer version than it was. Versions
// that are not numbers cannot be put in order and count as not moved.
func movedOn(was, is string) bool {
	return numbered.MatchString(was) && numbered.MatchString(is) &&
		model.CompareNumbers(strings.Split(is, "."), strings.Split(was, ".")) > 0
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
// again and again. One that is listed as before with the program itself at a
// newer version than it was is installed as far as it went, and says so:
// winget offers PowerShell 7.7.1 over a copy it can only bring to 7.6.11.
// Any other is still to be done.
func settledAfter(asked, after []model.Update) (done []model.ItemResult, left []model.Update) {
	still, waits, now := map[string]bool{}, map[string]string{}, map[string]string{}
	for _, u := range after {
		if u.Restart == "pending" {
			waits[u.Name+"\x00"+u.Target] = waitsForRestart
		} else if u.Restart == signInPending {
			waits[u.Name+"\x00"+u.Target] = waitsForSignIn
		} else {
			still[u.Name+"\x00"+u.Target] = true
			now[u.Name+"\x00"+u.Target] = u.Current
		}
	}
	for _, u := range asked {
		switch key := u.Name + "\x00" + u.Target; {
		case waits[key] != "":
			done = append(done, model.ItemResult{Provider: u.Provider, Name: u.Name, From: u.Current, To: u.Target, Status: "installed", Detail: waits[key]})
		case still[key] && movedOn(u.Current, now[key]):
			done = append(done, model.ItemResult{Provider: u.Provider, Name: u.Name, From: u.Current, To: now[key], Status: "installed",
				Detail: now[key] + " was installed. " + u.Target + " is offered as well and was not installed over it."})
		case still[key]:
			left = append(left, u)
		default:
			done = append(done, model.ItemResult{Provider: u.Provider, Name: u.Name, From: u.Current, To: u.Target, Status: "installed", Detail: heldDetail(u)})
		}
	}
	return done, left
}
