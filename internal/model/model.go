// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

// Package model holds the shapes that travel between an agent and a portal,
// and what is worked out from them alone.
package model

import (
	"errors"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// TargetReport is what one target looked like, sent inside the agent's own
// report.
type TargetReport struct {
	// ID is a management service's own unchanging name for a device it
	// lists. With it, a device that is renamed stays the same device.
	ID     string `json:"id,omitempty"`
	Name   string `json:"name"`
	Caps   Caps   `json:"caps"`
	Report Report `json:"report"`
}

// InsideContainer is one running container and what is installed in it.
type InsideContainer struct {
	Name    string `json:"name"`
	ID      string `json:"id"`
	Image   string `json:"image"`
	ImageID string `json:"image_id"`
	// System, SystemID and Version say what the container is built on, in
	// the words an Asset uses for a machine's system.
	System   string `json:"system,omitempty"`
	SystemID string `json:"system_id,omitempty"`
	Version  string `json:"version,omitempty"`
	// State is "read", "no-shell", "no-packages" or "not-read", and Note
	// says in words what that means for this container.
	State    string    `json:"state"`
	Note     string    `json:"note,omitempty"`
	ReadAt   time.Time `json:"read_at"`
	Packages []Package `json:"packages,omitempty"`
	// LeftOut counts the packages a limit kept out of this report.
	LeftOut int `json:"left_out,omitempty"`
	// Late are the packages its system has a newer version of, LateAt when
	// that was asked, and LateNote why it is not known, or not all of it.
	// Without a time nobody has asked yet: that is not "nothing".
	Late     []Update  `json:"late,omitempty"`
	LateAt   time.Time `json:"late_at,omitzero"`
	LateNote string    `json:"late_note,omitempty"`
	// PatchedAt is when its packages were updated in place, and PatchLostAt
	// when that had been, of a container made again since (internal/updates/update_inside.go).
	PatchedAt   time.Time `json:"patched_at,omitzero"`
	PatchLostAt time.Time `json:"patch_lost_at,omitzero"`
}

// Inside is what a scan found inside the machine's running containers.
type Inside struct {
	Containers []InsideContainer `json:"containers"`
	// Note says what a limit cut from the whole, when one did.
	Note string `json:"note,omitempty"`
}

// Asset is one machine as a thing that is owned.
type Asset struct {
	Maker    string `json:"maker,omitempty"`
	Model    string `json:"model,omitempty"`
	Serial   string `json:"serial,omitempty"`
	Firmware string `json:"firmware,omitempty"`
	// Virtual names the hypervisor when the machine is a guest.
	Virtual  string    `json:"virtual,omitempty"`
	System   string    `json:"system,omitempty"`    // "Ubuntu 24.04.4 LTS"
	SystemID string    `json:"system_id,omitempty"` // "ubuntu"
	Version  string    `json:"version,omitempty"`   // "24.04"
	Kernel   string    `json:"kernel,omitempty"`
	CPU      string    `json:"cpu,omitempty"`
	Cores    int       `json:"cores,omitempty"`
	MemoryMB int       `json:"memory_mb,omitempty"`
	Disks    []Disk    `json:"disks,omitempty"`
	Nets     []Net     `json:"nets,omitempty"`
	Booted   time.Time `json:"booted,omitempty"`
}

// Disk is one disk and its size.
type Disk struct {
	Name string `json:"name"`
	GB   int    `json:"gb,omitempty"`
}

// Net is one network interface with its addresses.
type Net struct {
	Name  string   `json:"name"`
	MAC   string   `json:"mac,omitempty"`
	Addrs []string `json:"addrs,omitempty"`
}

// Package is one installed piece of software.
type Package struct {
	Kind    string `json:"kind"` // "apt", "rpm", "apk", "pacman", "opkg", "pkg", "snap", "flatpak", "windows", "brew", "macos-app", or "file" (kindFile)
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
	// NoSource says of a program on Windows that winget matched it to none
	// of its sources, so that nothing can say whether a newer one exists
	// (markNoSource).
	NoSource bool `json:"no_source,omitempty"`
	// ID is what winget calls a program it knows, which is the name its
	// updates go by. It stays on the machine: no portal is told of it.
	ID string `json:"-"`
	// App is what the menu of a Linux system calls a package that has an
	// entry there (MarkApps). It stays on the machine as well.
	App string `json:"-"`
	// Source is the source package of a package of dpkg's, by the name the
	// publishers' security data uses, and empty where the package goes by
	// that name itself. A portal keeps it with the device that said it.
	Source string `json:"source,omitempty"`
}

// Caps is what an agent says it is able and allowed to do.
type Caps struct {
	Root    bool `json:"root"`
	Scripts bool `json:"scripts"`
	Reboot  bool `json:"reboot"`
	// Software says that a job may install, uninstall and roll back named
	// software. The agent alone reads it, so it is not sent to the portal.
	Software bool `json:"-"`
	// Ahead says that the agent can download updates before their time, so
	// that a portal asks only agents that understand it.
	Ahead bool `json:"ahead,omitempty"`
}

// Holding is a selection that leaves these names, however it chooses. An
// agent that does not know of holds leaves them as names a policy never
// installs, and one that does not know of those either does not recognize
// the mode and installs nothing.
func (s Selection) Holding(holds []Hold) Selection {
	if len(holds) == 0 {
		return s
	}
	s.Exclude = slices.Clone(s.Exclude)
	for _, h := range holds {
		if h.LimitDevice != "" {
			s.Limits = append(s.Limits, h.limit())
			continue
		}
		s.Held = append(s.Held, h.Pattern)
		s.Exclude = append(s.Exclude, h.Pattern)
	}
	if !strings.Contains(s.Mode, "+") {
		s = s.Wire()
	}
	if len(s.Limits) > 0 {
		// An agent that does not know of limits takes this for a narrowing
		// it does not know, and installs nothing.
		s.Mode += limitedMode
	}
	return s
}

// Script is a saved script that a job can run on a device before or after
// installing updates, or on its own.
type Script struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Shell   string    `json:"shell"` // "sh" or "powershell"
	Body    string    `json:"body"`
	Updated time.Time `json:"updated"`
	// By is who last changed what it does.
	By string `json:"by,omitempty"`
}

// Action is one thing a job does besides installing updates.
type Action struct {
	Kind   string `json:"kind"`             // "refresh", "script", "reboot", "install", "uninstall" or "rollback"
	Script string `json:"script,omitempty"` // the script's ID, for "script"
	// Source, Name and Version say what "install", "uninstall" and
	// "rollback" work on. Version is empty for the newest, or, to roll back,
	// for the one before.
	Source  string `json:"source,omitempty"`
	Name    string `json:"name,omitempty"`
	Version string `json:"version,omitempty"`
}

// Sources are where named software comes from, as a job names them. "rpm"
// stands for whichever of dnf, zypper and yum the device has, and "windows"
// for a program by the name Windows lists it under.
var Sources = []string{"apt", "dnf", "yum", "zypper", "rpm", "apk", "pacman", "opkg", "pkg", "openbsd-pkg", "pkgin", "xbps", "portage", "slackpkg", "snap", "flatpak", "winget", "windows"}

// Changes reports whether an action or a step puts software on a device,
// takes it off or puts another version in its place.
func Changes(kind string) bool { return kind == "install" || kind == "uninstall" || kind == "rollback" }

// Fits says what is wrong with an action on named software.
func (a Action) Fits() error {
	switch {
	case !slices.Contains(Sources, a.Source):
		return errors.New("software comes from one of " + strings.Join(Sources, ", "))
	case a.Name == "" || len(a.Name) > 255 || strings.HasPrefix(a.Name, "-") || strings.ContainsFunc(a.Name, unicode.IsControl):
		return errors.New("name the software to " + a.verb())
	case len(a.Version) > 255 || strings.HasPrefix(a.Version, "-") || strings.ContainsFunc(a.Version, unicode.IsControl):
		return errors.New("the version of " + a.Name + " is not a version")
	case a.Kind == "uninstall" && a.Version != "":
		return errors.New("uninstalling takes no version: all of " + a.Name + " is uninstalled")
	}
	return nil
}

func (a Action) verb() string {
	if a.Kind == "rollback" {
		return "roll back"
	}
	return a.Kind
}

// Words is an action on named software as a person reads it.
func (a Action) Words() string {
	switch {
	case a.Kind == "rollback" && a.Version != "":
		return "roll back " + a.Name + " to " + a.Version
	case a.Kind == "rollback":
		return "roll back " + a.Name
	case a.Version != "":
		return a.Kind + " " + a.Name + " " + a.Version
	}
	return a.Kind + " " + a.Name
}

// Item names one update on one kind of provider.
type Item struct {
	Provider string `json:"provider"`
	Name     string `json:"name"`
}

// Selection says which pending updates a job installs.
type Selection struct {
	// Mode is "none" (the job only runs actions), "all", "security",
	// "match" (names matching a pattern) or "manual" (the listed items).
	Mode      string   `json:"mode"`
	Providers []string `json:"providers,omitempty"` // empty means every kind
	Match     string   `json:"match,omitempty"`
	Items     []Item   `json:"items,omitempty"`
	// Only narrows the choice by what installing takes: "routine" keeps
	// what needs no restart and no person, "no-hands" what needs no person.
	Only string `json:"only,omitempty"`
	// Exclude holds patterns for the names of updates never to install.
	Exclude []string `json:"exclude,omitempty"`
	// Held is the same for the names held on the device the work is handed
	// to (internal/portal/holds.go). It is no part of what a job chooses.
	Held []string `json:"held,omitempty"`
	// Limits are the names held to the version of something on another
	// device (internal/portal/limits.go), no part of what a job chooses either.
	Limits []Limit `json:"limits,omitempty"`
	// Young names, as "kind|name", the updates to leave on one device
	// because they have not been pending there long enough. The portal
	// fills it in for each device when a policy that waits is launched.
	Young []string `json:"young,omitempty"`
	// Most is how many updates one run installs at the most; 0 for no
	// limit. The rest stay pending and the next run takes them.
	Most int `json:"most,omitempty"`
}

// Narrowing is what a selection leaves out by what installing takes:
// "routine", "no-hands" or nothing. It reads both forms, the field and the
// one joined to the mode that reaches an agent.
func (s Selection) Narrowing() string {
	if _, only, joined := strings.Cut(strings.TrimSuffix(s.Mode, limitedMode), "+"); joined {
		return only
	}
	return s.Only
}

// Pick returns the updates a selection covers, those it would cover but for
// something blocking them, and those it leaves out because of what
// installing them takes.
//
// A job that narrows its choice reaches the agent with the narrowing joined
// to the mode, as in "security+routine". An agent too old to know about it
// sees a mode it does not recognize and installs nothing, which is the safe
// way for "only the routine ones" to fail.
func (s Selection) Pick(pending []Update) (chosen, blocked, skipped []Update) {
	mode, _, _ := strings.Cut(s.Mode, "+")
	only := s.Narrowing()
	kinds := map[string]bool{}
	for _, p := range s.Providers {
		kinds[p] = true
	}
	wanted := map[Item]bool{}
	for _, i := range s.Items {
		wanted[i] = true
	}
	for _, u := range pending {
		// A package whose installation did not finish is no update, and
		// no job has anything to say of it.
		if u.Unfinished || len(kinds) > 0 && !kinds[u.Provider] {
			continue
		}
		ok := false
		switch mode {
		case "all":
			ok = true
		case "security":
			ok = u.Security
		case "match":
			ok, _ = path.Match(s.Match, u.Name)
		case "manual":
			ok = wanted[Item{u.Provider, u.Name}]
		}
		switch {
		case !ok && s.heldAs(u) != "":
			// Not asked for, and named all the same: what is left out is
			// kept from coming in with something that is installed.
			skipped = append(skipped, u)
		case !ok:
		case u.Blocked != "" || u.Target == "":
			blocked = append(blocked, u)
		case !ImpactAllowed(only, ImpactOf(u)) || s.Leaves(u) != "":
			skipped = append(skipped, u)
		default:
			chosen = append(chosen, u)
		}
	}
	return chosen, blocked, skipped
}

// Step is one instruction sent to an agent. There are these kinds and no
// others; a script step carries its text and runs only on a device whose
// agent was started with scripts allowed, and one that installs, uninstalls
// or rolls back named software only where that was allowed.
type Step struct {
	Kind string `json:"kind"` // "scan", "refresh", "script", "check", "apply", "reboot", "install", "uninstall" or "rollback"
	// Source, Package and Version are what "install", "uninstall" and
	// "rollback" work on, as in an Action.
	Source     string     `json:"source,omitempty"`
	Package    string     `json:"package,omitempty"`
	Version    string     `json:"version,omitempty"`
	Name       string     `json:"name,omitempty"`
	Shell      string     `json:"shell,omitempty"`
	Body       string     `json:"body,omitempty"`
	Select     *Selection `json:"select,omitempty"`
	IfRequired bool       `json:"if_required,omitempty"`
	// Repair is, for a "check", the script to run when the first one says
	// that something does not hold; the first one then runs again.
	RepairShell string `json:"repair_shell,omitempty"`
	Repair      string `json:"repair,omitempty"`
}

// ItemResult is what happened to one update.
type ItemResult struct {
	Provider string `json:"provider"`
	Name     string `json:"name"`
	From     string `json:"from,omitempty"`
	To       string `json:"to,omitempty"`
	Status   string `json:"status"` // "installed", "removed", "failed", "unconfirmed", "blocked" or "left"
	Detail   string `json:"detail,omitempty"`
}

// StepResult is what happened to one step.
type StepResult struct {
	Kind   string       `json:"kind"`
	Name   string       `json:"name,omitempty"`
	Status string       `json:"status"` // "ok", "failed", "refused", "skipped" or "aborted"
	Exit   int          `json:"exit,omitempty"`
	Output string       `json:"output,omitempty"`
	Items  []ItemResult `json:"items,omitempty"`
}

// Task is one job on one device, once.
type Task struct {
	ID       string `json:"id"`
	JobID    string `json:"job_id"`
	JobTitle string `json:"job_title"`
	DeviceID string `json:"device_id"`
	// Target names the device to work on when it is one an agent looks after
	// rather than the agent's own machine. The portal fills it in on hand-over.
	Target string `json:"target,omitempty"`

	Created  time.Time `json:"created"`
	NotAfter time.Time `json:"not_after"`
	Started  time.Time `json:"started,omitempty"`
	Finished time.Time `json:"finished,omitempty"`

	// State is "held", "queued", "running", "done", "failed", "aborted",
	// "timed-out", "canceled" or "skipped". A held run waits for the devices
	// before it in a roll-out; a skipped one never started because one of
	// them did not finish cleanly.
	State string `json:"state"`
	// Run names the launch this belongs to, Wave its turn in that launch's
	// roll-out, and Window how many seconds it has to start once its turn
	// comes.
	Run    string `json:"run,omitempty"`
	Wave   int    `json:"wave,omitempty"`
	Window int    `json:"window,omitempty"`
	// After is the runs this one waits for, by their IDs: those of the
	// guests of the machine it is for (internal/portal/together.go).
	After []string `json:"after,omitempty"`
	// NotBefore holds a queued run back: a wait between the steps of a
	// roll-out, or this device's own start time in a spread one.
	NotBefore time.Time `json:"not_before,omitzero"`
	// Warn is how many minutes a person signed in to the device is told
	// ahead of a restart, and Defers how often they may put it off.
	Warn   int `json:"warn,omitempty"`
	Defers int `json:"defers,omitempty"`
	// Ahead marks work that only downloads what its steps would install,
	// before its time. It changes nothing and reports nothing.
	Ahead bool `json:"ahead,omitempty"`
	// Check is the check tied to a package that this run is of, by its ID.
	// Such a run belongs to no job.
	Check string `json:"check,omitempty"`

	Steps             []Step       `json:"steps"`
	ContinueOnFailure bool         `json:"continue_on_failure,omitempty"`
	Retries           int          `json:"retries,omitempty"`
	RetryDelay        int          `json:"retry_delay,omitempty"`
	Results           []StepResult `json:"results,omitempty"`
}

// A tag's name may have one colon in it. What stands before the colon is
// the tag's group, what kind of tag it is: site:berlin and site:paris are
// both in the group site. A thousand tags can then be browsed a group at
// a time.
var tagName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*(:[a-z0-9][a-z0-9._-]*)?$`)

// TagNameWords says what a tag's name may be, to whoever wrote one that
// is not.
const TagNameWords = "a tag name is 1 to 40 lower-case letters, digits, dots, dashes or underscores, and may have one colon in it after the kind of tag it is, as in site:berlin"

// ValidTag says whether a name is one a tag may have.
func ValidTag(name string) bool { return len(name) <= 40 && tagName.MatchString(name) }

// Leaves says why a selection leaves an update that its mode would have
// chosen, or nothing if it does not leave it. It is worked out the same way
// by the portal, to show what a policy would do, and by the agent that
// carries it out.
func (s Selection) Leaves(u Update) string {
	if why := s.heldAs(u); why != "" {
		return "Held on the portal: " + why + "."
	}
	if why := s.Unnamed(u); why != "" {
		return why
	}
	for _, p := range s.Exclude {
		if ok, _ := path.Match(strings.ToLower(p), strings.ToLower(u.Name)); ok {
			return "Never installed by this policy: its name matches " + p + "."
		}
	}
	for _, y := range s.Young {
		if y == u.Provider+"|"+u.Name {
			return "Not yet: it has not been available on this device for as long as the policy waits."
		}
	}
	if imp := ImpactOf(u); !ImpactAllowed(s.Narrowing(), imp) {
		return "Left for a job that allows it: " + imp.Reason()
	}
	return ""
}

// heldAs is why an update is held on the device the work is for, or nothing.
func (s Selection) heldAs(u Update) string {
	for _, p := range s.Held {
		if (Hold{Pattern: p}).Matches(u.Name) {
			return "its name matches " + p
		}
	}
	for _, l := range s.Limits {
		if why := l.Over(u.Name, u.Target); why != "" {
			return why
		}
	}
	return ""
}

// Wire is the selection as it is sent to an agent. Whatever narrows the
// choice makes the mode one that an agent too old to narrow does not
// recognize, so that it installs nothing rather than everything.
func (s Selection) Wire() Selection {
	if s.Only != "" || len(s.Exclude) > 0 || len(s.Young) > 0 || len(s.Held) > 0 || len(s.Limits) > 0 || s.Most > 0 {
		s.Mode, s.Only = s.Mode+"+"+s.Only, ""
	}
	return s
}

// PendingSum is what the pages about many devices need of one device's
// pending updates: a handful of counts, where the list they are counted
// from is hundreds of entries. It is worked out once, when a report is
// taken and when a device is read back from the store, so that the list
// of devices, the overview and the rules of tags need no device's list.
type PendingSum struct {
	// Unblocked is every update that nothing holds back, Security how many
	// of those are security fixes, and Blocked the ones held back: what
	// the list of devices shows for each.
	Unblocked, Security, Blocked int
	// Unfinished is the packages whose installation did not finish. A
	// device with one is not up to date, whatever else it has pending.
	Unfinished int
	// Installable is the unblocked updates that name the version they
	// bring, which is what can be installed, and InstallableSecurity the
	// security fixes among them: what a rule about pending updates asks.
	Installable, InstallableSecurity int
	// Kinds counts the unblocked updates by kind, and Takes the
	// installable ones by what installing them takes on this device.
	Kinds, Takes map[string]int
	// Chosen counts the installable updates by kind, by what installing
	// takes and by whether they are security fixes (ChosenKey): what a
	// job that chooses by those three would install here.
	Chosen map[string]int
}

// Countable says the selection chooses by nothing but the kind of an
// update, what installing it takes and whether it is a security fix, so
// that what it would install on a device is in the device's counts. A
// choice by name, a list of names never to install, or a wait since an
// update was first seen needs the device's list.
func (s Selection) Countable(minAgeDays int) bool {
	mode, _, _ := strings.Cut(s.Mode, "+")
	return (mode == "all" || mode == "security" || mode == "none" || mode == "") && len(s.Exclude) == 0 && len(s.Young) == 0 && minAgeDays <= 0
}

// Count is how many updates a countable selection would install on a
// device with these counts: what pick would choose from its list.
func (s Selection) Count(sum *PendingSum) int {
	mode, _, _ := strings.Cut(s.Mode, "+")
	if mode != "all" && mode != "security" {
		return 0
	}
	only, n := s.Narrowing(), 0
	for key, have := range sum.Chosen {
		kind, rest, _ := strings.Cut(key, "|")
		class, security, _ := strings.Cut(rest, "|")
		if len(s.Providers) > 0 && !Has(s.Providers, kind) {
			continue
		}
		if mode == "security" && security == "" {
			continue
		}
		if only == "routine" && class != ImpactRoutine || only == "no-hands" && class != ImpactRoutine && class != ImpactRestart || only != "" && only != "routine" && only != "no-hands" {
			continue
		}
		n += have
	}
	return n
}

// GuestSeen is a virtual machine that ran on a machine when it reported.
type GuestSeen struct {
	Name string   `json:"name"`
	MACs []string `json:"macs"`
}

// Report is everything one scan of one device found.
type Report struct {
	// Part marks a report that carries only devices an agent looks after,
	// for those that did not fit into its ordinary report.
	Part           bool   `json:"part,omitempty"`
	Hostname       string `json:"hostname"`
	OS             string `json:"os"`
	Arch           string `json:"arch"`
	Agent          string `json:"agent"`
	RebootRequired bool   `json:"reboot_required"`
	// Interval is how often, in seconds, the agent means to report.
	Interval  int      `json:"interval,omitempty"`
	Providers []string `json:"providers"`
	Updates   []Update `json:"updates"`
	// Sum, ListSum and Listless are a portal's own (internal/portal/summary.go) and
	// no part of what an agent sends: the counts it keeps of Updates, a
	// sum of the list by which the same list is known again, and whether
	// the list has been let go, to be read from the store when wanted.
	Sum      *PendingSum `json:"sum,omitempty"`
	ListSum  string      `json:"list_sum,omitempty"`
	Listless bool        `json:"listless,omitempty"`
	// Errors names each provider that could not finish its scan, and why.
	Errors map[string]string `json:"errors,omitempty"`
	// Asset is the machine as a thing that is owned, and Software every
	// package installed on it.
	Asset    *Asset    `json:"asset,omitempty"`
	Software []Package `json:"software,omitempty"`
	// Log is the agent's own recent log, newest last, for the portal to show.
	Log []string `json:"log,omitempty"`
	// Targets holds the devices this agent looks after on their behalf.
	Targets []TargetReport `json:"targets,omitempty"`
	// Lists is how old the list is that each kind's updates were found in:
	// when its publisher made it, where the list says so, or else when this
	// agent last refreshed it. A kind that is not in it has no list, or it
	// is not known.
	Lists map[string]time.Time `json:"lists,omitempty"`
	// Inside is what is installed inside the running containers.
	Inside *Inside `json:"inside,omitempty"`
	// Guests is the virtual machines that run on this one.
	Guests []GuestSeen `json:"guests,omitempty"`
}

// Update is one thing a scan found: something with a newer version, or
// something that cannot be kept current as it stands. It carries names and
// versions only, never settings.
type Update struct {
	Provider string `json:"provider"`
	Name     string `json:"name"`
	Current  string `json:"current,omitempty"`
	Target   string `json:"target,omitempty"`
	Security bool   `json:"security,omitempty"`
	// CVEs are the published vulnerabilities this update fixes, as its
	// publisher states them. Empty means not stated, never "none".
	CVEs []string `json:"cves,omitempty"`
	// Exploited are those of them that attackers are known to use, by CISA's
	// list. Empty means not on it, or that the list was not looked at.
	Exploited []string `json:"exploited,omitempty"`
	// Likelihood is the highest of their scores of how likely each is to be
	// attacked in the next 30 days (EPSS), from 0 to 1. The home version notes
	// it for its own page; a portal looks the scores up itself and reads none
	// from an agent.
	Likelihood float32 `json:"likelihood,omitempty"`
	// Severity is the publisher's own rating of the worst of them: low,
	// moderate, important or critical, or nothing when it gives none.
	Severity string `json:"severity,omitempty"`
	// Restart is what the publisher's own record of this update says about
	// restarting: "never", "may" or "always", or "pending" when the update is
	// installed and waits for a restart, or signInPending when it was
	// accepted and is installed at a sign-in. Empty means the record says nothing,
	// never "no restart". Windows Update is the one publisher that states it.
	Restart string `json:"restart,omitempty"`
	// Blocked says why this will not be applied automatically, if it will not.
	Blocked string `json:"blocked,omitempty"`
	// Unfinished marks an entry that is no update at all: a package that is
	// on the machine and whose installation did not finish. It names no
	// version to move to, and Blocked says what state it is in and what to
	// do. A portal that does not know the mark shows it as an item held
	// back, which is the nearest thing it has.
	Unfinished bool `json:"unfinished,omitempty"`
}

// Unnamed says why a selection leaves an update of a kind that has to be
// named, or nothing.
func (s Selection) Unnamed(u Update) string {
	mode, _, _ := strings.Cut(s.Mode, "+")
	if !OnlyWhenNamed[u.Provider] || mode == "manual" || slices.Contains(s.Providers, u.Provider) {
		return ""
	}
	if u.Provider == InsideKind {
		return "The packages inside a running container are updated only by a job or a policy that names the kind " + u.Provider + "."
	}
	return "Firmware and drivers are installed only by a job or a policy that names the kind " + u.Provider + "."
}

// Hold is one name, or a pattern for names, and where it is held.
type Hold struct {
	ID      string    `json:"id"`
	Pattern string    `json:"pattern"`
	Tag     string    `json:"tag,omitempty"`
	Device  string    `json:"device,omitempty"` // by its ID
	Why     string    `json:"why,omitempty"`
	By      string    `json:"by"`
	Made    time.Time `json:"made"`
	// Review is the day somebody is to look again at whether it is still
	// needed; zero is never.
	Review time.Time `json:"review,omitzero"`
	// With LimitDevice it is a limit (internal/portal/limits.go): it holds only what
	// is newer than LimitName is on that device, which was at LimitVersion
	// when it last reported. limitOn is that device's name.
	LimitName    string `json:"limit_name,omitempty"`
	LimitDevice  string `json:"limit_device,omitempty"`
	LimitVersion string `json:"limit_version,omitempty"`
	LimitOn      string `json:"-"`
}

// limit is a hold that is a limit, as an agent is told it. The names are
// cut so that the reason fits into what a portal keeps of one.
func (h Hold) limit() Limit {
	return Limit{Pattern: h.Pattern, Max: text.Clip(h.LimitVersion, 30), Of: text.ClipWords(h.LimitName, 60) + " on " + text.ClipWords(h.LimitOn, 40)}
}

func (h Hold) Matches(name string) bool {
	ok, _ := path.Match(strings.ToLower(h.Pattern), strings.ToLower(name))
	return ok
}

// Says is why an update is held, in words, or nothing when it is not.
func (h Hold) Says(name, target string) string {
	if !h.Matches(name) {
		return ""
	}
	s := HeldMark + ": its name matches " + h.Pattern
	if h.LimitDevice != "" {
		over := h.limit().Over(name, target)
		if over == "" {
			return ""
		}
		return HeldMark + ": " + over
	}
	if h.Why != "" {
		s += " (" + h.Why + ")"
	}
	return s
}

// Covers reports whether a hold is for a device with these tags.
func (h Hold) Covers(device string, tags []string) bool {
	switch {
	case h.LimitDevice == device && h.Matches(h.LimitName):
		return false // it would wait for itself
	case h.Device != "":
		return h.Device == device
	case h.Tag != "":
		return slices.Contains(tags, h.Tag)
	}
	return true
}

// limitedMode ends the mode of work for a device that has limits.
const limitedMode = "+limits"

// Limit is one limit as an agent is told it.
type Limit struct {
	Pattern string `json:"pattern"`
	// Max is the version that may not be passed, and Of says what has it.
	Max string `json:"max"`
	Of  string `json:"of"`
}

// Over is why an update is above the limit, or nothing.
func (l Limit) Over(name, target string) string {
	if target == "" || !(Hold{Pattern: l.Pattern}).Matches(name) {
		return ""
	}
	most, ok := NumbersOf(l.Max)
	if !ok { // what is kept of a version is always one that can be compared
		return "it must not be newer than " + l.Of + ", whose version is not known"
	}
	next, ok := NumbersOf(target)
	if !ok {
		return "it must not be newer than " + l.Of + ", at " + l.Max + ", and its own new version cannot be compared with that"
	}
	if CompareNumbers(next, most) > 0 {
		return "it must not be newer than " + l.Of + ", which is at " + l.Max
	}
	return ""
}

// OnlyWhenNamed are the kinds a job has to name to install any of them.
var OnlyWhenNamed = map[string]bool{FwupdKind: true, DellKind: true, HPKind: true, LenovoKind: true, InsideKind: true, "openwrt": true, "portage": true}

// Drivers and optional updates that Windows Update offers are kinds of
// their own, beside "windows-update".
const (
	WindowsDriverKind   = "windows-driver"
	WindowsOptionalKind = "windows-optional"
)

// WindowsUpdateKinds are the kinds Windows Update offers and installs.
var WindowsUpdateKinds = []string{"windows-update", WindowsDriverKind, WindowsOptionalKind}

// IsWindowsUpdate reports whether a kind is one of them.
func IsWindowsUpdate(kind string) bool { return Has(WindowsUpdateKinds, kind) }

// InsideKind is what this kind of update is called.
const InsideKind = "container-packages"

// HeldMark begins why a held update is not installed, and tells the
// portal's own mark from what an agent says of an update.
const HeldMark = "held on this portal"

// NumbersOf is the numbers of a version, "4.14.12" of "1:4.14.12-1". What
// begins with a number a letter follows is a version only when it has a dot,
// as OpenSSH's 9.9p1 does: the sum of an image, 5e1bcd7a, is none.
func NumbersOf(version string) ([]string, bool) {
	m := versionNumbers.FindStringSubmatch(version)
	if m == nil {
		return nil, false
	}
	if c := m[2]; c != "" && (c[0]|0x20 >= 'a' && c[0]|0x20 <= 'z') && !strings.Contains(m[1], ".") {
		return nil, false
	}
	return strings.Split(m[1], "."), true
}

func CompareNumbers(a, b []string) int {
	for i := 0; i < len(a) && i < len(b); i++ {
		if c := NumberCompare(a[i], b[i]); c != 0 {
			return c
		}
	}
	return len(a) - len(b)
}

// DellKind is what this kind of update is called.
const DellKind = "dell-update"

// HPKind is what this kind of update is called.
const HPKind = "hp-update"

// LenovoKind is what this kind of update is called.
const LenovoKind = "lenovo-update"

// FwupdKind is what this kind of update is called.
const FwupdKind = "fwupd"

// versionNumbers is the beginning of a version: an epoch or a "v", which
// are left out, and its numbers.
var versionNumbers = regexp.MustCompile(`^(?:\d+:|[vV])?(\d+(?:\.\d+)*)(.?)`)

// NumberCompare orders two runs of digits as numbers of any length.
func NumberCompare(a, b string) int {
	a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
	if len(a) != len(b) {
		return len(a) - len(b)
	}
	return strings.Compare(a, b)
}

// Unread counts the containers of one report whose packages are not listed.
func (in *Inside) Unread() int {
	n := 0
	for _, c := range in.Containers {
		if c.State != InsideRead {
			n++
		}
	}
	return n
}

// ChosenKey is the name of one of PendingSum.Chosen's counts.
func ChosenKey(kind, class string, security bool) string {
	if security {
		return kind + "|" + class + "|s"
	}
	return kind + "|" + class + "|"
}

// PendingSumOf counts a list.
func PendingSumOf(updates []Update) *PendingSum {
	s := &PendingSum{Kinds: map[string]int{}, Takes: map[string]int{}, Chosen: map[string]int{}}
	for i := range updates {
		u := &updates[i]
		// A package whose installation did not finish is counted by
		// itself: it is no update, pending or held back.
		if u.Unfinished {
			s.Unfinished++
			continue
		}
		if u.Blocked != "" {
			s.Blocked++
			continue
		}
		s.Unblocked++
		s.Kinds[u.Provider]++
		if u.Security {
			s.Security++
		}
		if u.Target != "" {
			s.Installable++
			if u.Security {
				s.InstallableSecurity++
			}
			class := ImpactOf(*u).Class()
			s.Takes[class]++
			s.Chosen[ChosenKey(u.Provider, class, u.Security)]++
		}
	}
	return s
}

// Summed is the counts of the report's pending updates: the ones kept with
// it, or, for a report that came without, the ones its list gives. Nothing
// is written, so any number of readers may ask at once.
func (r *Report) Summed() *PendingSum {
	if r == nil {
		return PendingSumOf(nil)
	}
	if r.Sum != nil {
		return r.Sum
	}
	return PendingSumOf(r.Updates)
}

// The four things a reading of one container can come to.
const (
	InsideRead       = "read"        // its packages are listed
	InsideNoShell    = "no-shell"    // nothing in it can be asked
	InsideNoPackages = "no-packages" // a shell answered, and no package manager
	InsideNotRead    = "not-read"    // it could not be read this time; Note says why
)
