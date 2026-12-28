// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"encoding/json"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/support"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// Everything the portal keeps goes through a store. The portal works from
// what it holds in memory, under its one lock; the store is where each
// change is written so that it is still there after a restart, and where
// everything is read back from when the portal starts.

// coreAsNow is the portal's own state, as a backup or a folder of files
// holds it, with the two names that were spelled the British way until
// schema step 12 under the names they have now. Anything else, and
// anything that cannot be read, is handed back as it came.
func coreAsNow(raw []byte) []byte {
	var whole map[string]json.RawMessage
	if json.Unmarshal(raw, &whole) != nil {
		return raw
	}
	changed := false
	if was, ok := whole["enrol_tokens"]; ok {
		if _, has := whole["enroll_tokens"]; !has {
			whole["enroll_tokens"] = was
		}
		delete(whole, "enrol_tokens")
		changed = true
	}
	var settings map[string]json.RawMessage
	if json.Unmarshal(whole["settings"], &settings) == nil {
		if was, ok := settings["enrol_hours"]; ok {
			if _, has := settings["enroll_hours"]; !has {
				settings["enroll_hours"] = was
			}
			delete(settings, "enrol_hours")
			if b, err := json.Marshal(settings); err == nil {
				whole["settings"] = b
				changed = true
			}
		}
	}
	if !changed {
		return raw
	}
	b, err := json.Marshal(whole)
	if err != nil {
		return raw
	}
	return b
}

// core is what the portal keeps about itself: the hash of the administrator
// token, the tokens for adding devices that nobody has used yet, which
// default tags it has been given, and its settings.
type core struct {
	Admin      string        `json:"admin_hash"`
	Tokens     []enrollToken `json:"enroll_tokens"`
	Seeded     bool          `json:"seeded"`
	SeededTags []string      `json:"seeded_tags,omitempty"`
	Settings   Settings      `json:"settings"`
	// Rules are the rules about software.
	Rules []support.Rule `json:"software_rules,omitempty"`
	// Providers are the identity providers people may sign in through.
	Providers []SSOProvider `json:"sso_providers,omitempty"`
	Holds     []model.Hold  `json:"holds,omitempty"`
	// PackageChecks are the checks tied to a package.
	PackageChecks []PackageCheck `json:"package_checks,omitempty"`
	// Programs are the programs updated from their makers' release pages.
	Programs []ReleaseProgram `json:"vendor_programs,omitempty"`
	// Webhooks are the addresses called when something happens.
	Webhooks []Webhook `json:"webhooks,omitempty"`
	// Provisioners are the sign-in providers that are let make accounts.
	Provisioners []Provisioner `json:"provisioners,omitempty"`
	// Goals are what is to be reached by a date.
	Goals []Goal `json:"goals,omitempty"`
}

// stored is everything a store hands back when the portal starts. The lists
// of software are not in it: each is read when a page asks for it.
type stored struct {
	// Fresh says nothing was kept yet: this is the portal's first start.
	Fresh    bool
	Core     core
	Devices  map[string]*Device
	Scripts  map[string]*model.Script
	Jobs     map[string]*Job
	Tasks    map[string]*model.Task
	Tags     map[string]*Tag
	Roles    map[string]*Role
	Accounts map[string]*Account
	Sessions map[string]*session
	// Events are the newest lines of the activity record, oldest first, at
	// most as many as the portal holds in memory.
	Events []Event
}

// eventsHeld is how many lines of the activity record the portal holds in
// memory, which is as many as its pages show.
const eventsHeld = 500

// store is what the portal asks of the place it keeps things. The kinds
// that put and drop take are "scripts", "jobs", "tasks", "tags" and "roles",
// with a *Script, *Job, *Task, *Tag or *Role. The portal calls a store only
// while it holds its lock, except for software, avatar, alive and reopen.
//
// A store may write what it is told at once or only note it; either way
// commit is what makes a change complete, and the portal calls it before it
// gives up its lock and before it answers whoever asked for the change.
// Everything that writes returns an error, and the portal refuses a request
// any of whose writes failed, whether it failed at once or at commit.
type store interface {
	// load reads everything back. After a commit that failed, and after
	// reopen, it is also what makes the store ready to be written to again.
	load() (*stored, error)
	// commit writes every change noted since the last commit, all of them
	// or none.
	commit() error
	// alive says whether the store can still be written to, and reopen
	// readies one that could not be.
	alive() bool
	reopen() error
	// settled says, after reopen, whether the store found that what it
	// holds is exactly what it last knew it to hold: then nothing has to
	// be read back with load before it writes again.
	settled() bool
	close()
	saveCore(c core) error
	saveDevice(d *Device) error
	// saveSoftware replaces the list of software a device last reported,
	// and software reads it.
	saveSoftware(id string, list []model.Package) error
	software(id string) []model.Package
	// The vulnerabilities with no published fix (open.go): the publishers'
	// data by release, the counts across the fleet, those of some devices,
	// and the devices that have them.
	openFetched() (map[string]time.Time, error)
	openTouch(release string, at time.Time) error
	openReplace(release string, found []updates.OpenVuln, at time.Time) error
	openForget(keep []string) error
	openRecount() error
	openLines() ([]openLine, error)
	openAmong(ids []string) ([]openLine, error)
	openDevices(cves []string) (map[string][]string, error)
	// softwareNames, softwareLines and softwareMatches read the software
	// of every device whose access was not ended, as a page about the
	// fleet needs it: by name with how many devices have each version,
	// line by line in the order of name, kind and device, and counted.
	softwareNames(a softwareAsk) (softwareFound, error)
	softwareLines(a softwareAsk, after string) ([]softwareLine, error)
	softwareMatches(a softwareAsk) (int, error)
	// softwareHaving reads, for a rule about software, every package of
	// one kind, or of any when kind is empty, whose name fits a pattern
	// in which * is any run of characters and ? any one, without regard
	// to case, with the device that has it: at most limit of them, in the
	// order of name, kind and device, and whether there are more.
	softwareHaving(kind, pattern string, limit int) ([]softwareLine, bool, error)
	// pendingLines reads every update that can be installed on a device
	// whose access was not ended, with how many devices wait for it, and
	// pendingWaiting the devices that wait for each of some of them, in
	// the order of their IDs: at most that many each, or all when most is
	// nought.
	// pendingOf reads one device's pending updates in the order it
	// reported them, and when each was first seen there, by seenKey.
	pendingOf(id string) ([]model.Update, map[string]time.Time, error)
	// pendingOfMany is pendingOf for several devices in one reading, by
	// the device's ID. A device with nothing pending is not in the answer.
	pendingOfMany(ids []string) (map[string][]model.Update, map[string]map[string]time.Time, error)
	// chosenCount is on how many of some devices a selection would
	// install something, and how many updates in all, for a policy that
	// leaves an update alone until it has been pending minAgeDays days. It
	// answers errNotInSQL for a choice it cannot be sure to count as
	// Selection.pick would choose.
	chosenCount(sel model.Selection, minAgeDays int, now time.Time, ids []string) (devices, updates int, err error)
	// fixTable counts the security fixes of some devices by importance and
	// urgency: those installed since a moment, and those that wait.
	fixTable(care []careFor, known []string, since, now time.Time) ([]fixCell, error)
	// gapLines is every pending update that nothing installs, measured
	// against these policies, and gapDevices the devices one of its
	// lines stands for, by ID. errNotInSQL as chosenCount answers it.
	gapLines(covers []cover, now time.Time) (*gapSet, error)
	gapDevices(covers []cover, now time.Time, k gapKey) ([]string, error)
	// looseFiles is the names of every device's software of the kind
	// file, by the device's ID: what no package manager knows of.
	looseFiles() (map[string][]model.Package, error)
	// vulnCounts is how many published vulnerabilities have a fix waiting
	// on a device that has not had its access ended, how they are rated,
	// and on how many devices and in how many updates: what vulnsIn's
	// totals are, counted where the lists are. errNotInSQL from a store
	// with no database to ask.
	vulnCounts() (vulnTotals, error)
	// vulnLines is every vulnerability with a fix waiting, as a line: how
	// it is rated, the updates that fix it and how many devices wait, the
	// worst rated first, then the most widespread, then the newest.
	// vulnsOn is the vulnerabilities that wait on one device, and its
	// name. vulnWaiting is the devices that wait for each of some
	// vulnerabilities, at most that many for each (all when most is
	// nought), in the order of their IDs.
	vulnLines() ([]vulnLine, error)
	vulnsOn(id string) (map[string]bool, string, error)
	vulnWaiting(ids []string, most int) (map[string][]patchOn, error)
	// vulnFixes is, for each of some vulnerabilities, the pending updates
	// that fix it and the devices they wait on, the devices by name; with
	// a device, only what waits on that one.
	vulnFixes(ids []string, device string) (map[string][]vulnFix, error)
	// softwareBehind counts, for each of the named packages an update
	// waits for, the devices that can install one, by softwareKey.
	softwareBehind(names []softwareName) (map[string]*softwareBehind, error)
	// softwareOn is the devices, not ended, that have a package of that
	// kind and name installed, by ID.
	softwareOn(kind, name string) ([]string, error)
	pendingLines() ([]pendingLine, error)
	// noteNumbers keeps some numbers of a day with the change in progress:
	// written over what is there, added to it, or kept as the greater.
	// numbers reads the days from one to another, for the fleet and, when
	// asked, for every tag that is counted.
	noteNumbers(op numberOp) error
	numbers(from, to string, tags bool) ([]dayNumber, error)
	pendingWaiting(keys []pendingKey, most int) (map[pendingKey][]patchOn, error)
	put(kind, id string, v any) error
	drop(kind, id string) error
	// saveAccounts and saveSessions are given every account and every
	// session there is: what is not among them no longer exists.
	saveAccounts(all map[string]*Account) error
	saveSessions(all map[string]*session) error
	// saveAvatar keeps an account's picture, or removes it when png is nil.
	saveAvatar(name string, png []byte) error
	avatar(name string) ([]byte, error)
	// note adds a line to the activity record, and prune drops every line
	// from before a moment.
	note(e Event) error
	prune(before time.Time) error
	// saveReportResult keeps what a scheduled report made, and of that
	// report only the newest keep; dropReportResults removes everything a
	// report made. reportResults says what is kept for each of some
	// reports, newest first, without the spreadsheets themselves, and
	// reportResult reads one spreadsheet, packed.
	saveReportResult(r reportResult, keep int) error
	dropReportResults(report string) error
	reportResults(reports []string) (map[string][]reportResult, error)
	reportResult(report string, made time.Time) ([]byte, error)
	// activity reads lines of the activity record, newest first, as one
	// reader asks for them, and counts every line that reader's search and
	// days keep. It is read for each request: the record is never held
	// whole.
	activity(a activityAsk) ([]activityLine, int, error)
}
