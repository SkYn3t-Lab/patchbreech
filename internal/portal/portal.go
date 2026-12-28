// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

// Package portal is the part of patchbreech that people sign in to: it takes
// what the agents report, keeps it, shows it, and gives the agents work.
package portal

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/environ"
	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/postgres"
	"github.com/SkYn3t-Lab/patchbreech/internal/support"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
	"github.com/SkYn3t-Lab/patchbreech/internal/version"
)

// Device is one thing the portal knows about: a machine with an agent on it.
type Device struct {
	ID         string    `json:"id"`
	SecretHash string    `json:"secret_hash"`
	Name       string    `json:"name"`
	Enrolled   time.Time `json:"enrolled"`
	LastSeen   time.Time `json:"last_seen"`
	Revoked    bool      `json:"revoked,omitempty"`
	// Ended is when its access was ended, which a rule on the Settings
	// page counts from before it removes the device.
	Ended  time.Time     `json:"ended,omitempty"`
	Report *model.Report `json:"report,omitempty"`
	// ManualTags are the tags put on the device by hand. Tags is the full
	// list, with the dynamic tags that currently match, worked out on read.
	ManualTags []string   `json:"tags,omitempty"`
	Tags       []string   `json:"-"`
	Caps       model.Caps `json:"caps"`
	LastPoll   time.Time  `json:"last_poll,omitempty"`
	// Parent is the device whose agent looks after this one, for a device
	// that runs no agent of its own. Such a device has no secret: it cannot
	// speak to the portal, only be spoken for.
	Parent string `json:"parent,omitempty"`
	// Seen is when each pending update was first reported, which is what a
	// policy that waits before installing counts from.
	Seen map[string]time.Time `json:"seen,omitempty"`
	// UncheckedSince is since when its scans have not been able to check
	// some kind of update; the zero time while they check every kind.
	UncheckedSince time.Time `json:"unchecked_since,omitempty"`
	// Oldest is when the update that has waited here longest was first
	// seen, and the zero time when none waits. It is worked out with Seen.
	Oldest time.Time `json:"-"`
	// Packages is how many pieces of software the device last reported.
	// The list itself is kept apart from the device's record.
	Packages int `json:"packages,omitempty"`
	// PackageChecks is how each check tied to a package stands here, by
	// the check's ID. It is replaced and never changed.
	PackageChecks map[string]CheckState `json:"package_checks,omitempty"`

	// tagsKept is the full list of tags as last worked out, and tagsAt the
	// state of the portal's tags it was worked out for: see tagsOf.
	tagsKept []string
	tagsAt   uint64
}

// sinceUnchecked keeps since when the device's reports have said that some
// kind of update could not be checked: from the first such report on end,
// and no longer once a report says everything was checked.
func (d *Device) sinceUnchecked() {
	switch {
	case d.Report == nil || len(d.Report.Errors) == 0:
		d.UncheckedSince = time.Time{}
	case d.UncheckedSince.IsZero():
		d.UncheckedSince = d.LastSeen
	}
}

// pending is the updates the device's last report says are waiting.
// Everything that reads them reads them here, which is the one place that
// has to change when they are no longer held for every device.
func (d *Device) pending() []model.Update {
	if d.Report == nil {
		return nil
	}
	return apart(d.Report.Updates, false)
}

// unfinished is the packages on the device whose installation did not
// finish. They come in the same list as its pending updates, each marked,
// and are no updates: nothing that lists, counts or offers updates has them.
func (d *Device) unfinished() []model.Update {
	if d.Report == nil {
		return nil
	}
	return apart(d.Report.Updates, true)
}

// apart gives the entries of a reported list that are packages whose
// installation did not finish, or the ones that are not. A list with none
// of the other sort, which is nearly every list, is given as it is.
func apart(list []model.Update, unfinished bool) []model.Update {
	other := -1
	for i := range list {
		if list[i].Unfinished != unfinished {
			other = i
			break
		}
	}
	if other < 0 {
		return list
	}
	out := append([]model.Update{}, list[:other]...)
	for _, u := range list[other+1:] {
		if u.Unfinished == unfinished {
			out = append(out, u)
		}
	}
	return out
}

// enrollToken is a token that adds devices, kept as its hash. It is good
// until it expires or has enrolled as many machines as it may.
type enrollToken struct {
	Hash    string    `json:"hash"`
	Expires time.Time `json:"expires"`
	// Uses is how many machines the token may enroll and Used how many it
	// has. A token kept before these were is good for one.
	Uses int `json:"uses,omitempty"`
	Used int `json:"used,omitempty"`
	// Tags are the manual tags every machine the token enrolls is given.
	Tags []string `json:"tags,omitempty"`
	// Label is what whoever made the token called it, and By who that was.
	Label string `json:"label,omitempty"`
	By    string `json:"made_by,omitempty"`
}

// Left is how many machines the token may still enroll.
func (t enrollToken) Left() int { return max(t.Uses, 1) - t.Used }

// ID is what a page calls the token by: the start of its hash, which says
// nothing of the token itself.
func (t enrollToken) ID() string { return t.Hash[:min(12, len(t.Hash))] }

// Portal holds every device and what is pending on it. It works from what
// it holds in memory; everything that has to outlive it is written through
// its store. Secrets are stored only as hashes.
type Portal struct {
	mu    sync.Mutex
	dir   string
	store store
	// pages is everything the portal serves, kept so that it can ask its
	// own pages for a spreadsheet when it makes a report.
	pages   http.Handler
	secure  bool // cookies are marked Secure
	proxied bool // a reverse proxy in front names the real client

	Admin  string
	Tokens []enrollToken
	Seeded bool // the default tags have been made
	// SeededTags names every default tag this portal has been given, so
	// that a default added by a later version arrives once and one the
	// operator deleted stays deleted.
	SeededTags []string
	// Settings is what the owner has changed on the Settings page.
	Settings Settings
	// Rules are the rules about software, in the order they were made.
	Rules []support.Rule
	// Providers are the identity providers people may sign in through, in
	// the order they were added.
	Providers []SSOProvider
	// Holds are the names of updates never to install, in the order they
	// were made.
	Holds []model.Hold
	// PackageChecks are the checks tied to a package (package_checks.go).
	PackageChecks []PackageCheck
	// Programs are updated from their makers' release pages (releases.go).
	Programs []ReleaseProgram
	// Webhooks are the addresses called when something happens, with what
	// still waits to be sent to each (webhooks.go).
	Webhooks []Webhook
	// Provisioners are the sign-in providers that are let make accounts,
	// with the hash of the token of each (scim.go).
	Provisioners []Provisioner
	// Goals are what is to be reached by a date (goals.go), and counted the
	// last count of how far along they are.
	Goals   []Goal
	counted goalsKept
	hooks   hooking

	startLevel string // the log level the portal was started with
	pruned     string // the day the activity record was last pruned

	// down says why nothing can be saved at the moment, and is empty when
	// all is well. While it is set the portal changes nothing it holds.
	down      string
	downSince time.Time
	// mended is when everything was last read back from a store that had
	// failed; relapses counts the failures that each came soon after such
	// a mending, and retryAt is when the next mending may be tried. A
	// store that answers and takes no change, as one whose disk is full
	// does, would otherwise be read back whole and fail again many times
	// a second.
	mended   time.Time
	relapses int
	retryAt  time.Time
	// wake tells the watcher of the store that there is something to mend.
	wake chan struct{}
	// reread is whether what the portal holds may differ from what its
	// store holds, so that everything has to be read back before the
	// portal changes anything again (done, watchStore).
	reread bool
	// gauged is when how things stand was last written over the day's
	// numbers (recordGauges).
	gauged time.Time
	// reports hands out turns to take a report in.
	reports *intake
	// mailPassword is what the portal signs in to its mail server with. It
	// was read from a file at the start and is kept nowhere else.
	mailPassword string
	// sso is what single sign-on keeps while the portal runs, the client
	// secret it was started with among it.
	sso ssoState
	// programs are the programs the portal hands out, or nil when it was
	// started without a folder of them.
	programs *handout
	// failed is the first write of the change in progress that the store
	// refused. done treats it as it treats a commit that failed.
	failed error
	// images holds everything the portal keeps as it was when it was last
	// written, each thing as JSON under its name, and touched names what
	// the change in progress has written since. They are what lets a change
	// that could not be written be taken out of memory again: see undo.
	images      map[string][]byte
	touched     map[string]bool
	eventsSaved []Event

	scripts map[string]*model.Script
	jobs    map[string]*Job
	tasks   map[string]*model.Task
	tags    map[string]*Tag
	roles   map[string]*Role // the roles people have made; the built-in ones are in the program
	events  []Event
	// tagsNow counts the changes to tags: see tagsOf.
	tagsNow uint64
	// fetched is, by job and device, the due time a download ahead was
	// last asked for. It is not kept: after a restart a device is asked
	// once more, and has the files already.
	fetched map[string]time.Time
	// reportsNow counts the changes to devices, and the rest is what is
	// kept until it moves: see kept.go.
	reportsNow uint64
	// exploited is every vulnerability attackers are known to use: see
	// exploited.go.
	exploited atomic.Pointer[map[string]bool]
	// likely is how likely each vulnerability is to be attacked: see
	// likelihood.go.
	likely atomic.Pointer[updates.Likelihoods]
	// openKept is the lines of vulnerabilities with no published fix, as
	// last counted (open.go).
	openKept    atomic.Pointer[[]openLine]
	keptPatches rollup[*patchSet]
	keptVulns   rollup[*vulnSet]
	keptGaps    gapsKept
	// keptVulnTotals is the count of them alone, which the database makes.
	keptVulnTotals rollup[*vulnTotals]
	// lastVulns is that count as it was last read, with when, for a
	// page that shows it when it cannot be read now.
	lastVulns vulnsLast
	// keptVulnLines is a line for each of them, which the database makes
	// and the Vulnerabilities page shows.
	keptVulnLines rollup[[]vulnLine]

	devices  map[string]*Device
	accounts map[string]*Account
	sessions map[string]*session
	// hints are the ID tokens of sessions that are to be signed out at
	// their provider too, by the session's key. In memory alone.
	hints    map[string]string
	failures []failure // recent failed sign-ins, keys and enrollments
	refused  uint64    // and how many there were since the portal was started
	// keyCalls counts the requests of each API key in the minute that runs.
	keyCalls map[string]keyCount
}

// session is one signed-in browser. It is stored under the hash of its
// cookie, so what keeps sessions across a restart cannot be used to sign
// in.
type session struct {
	CSRF    string    `json:"csrf"`
	Expires time.Time `json:"expires"`
	// User is the account that signed in. It is empty for a session opened
	// with the administrator token.
	User string `json:"user,omitempty"`
	// Opened is when, From where from, Browser with what and Through at
	// which sign-in provider it signed in. Through is empty for a password.
	Opened  time.Time `json:"opened,omitzero"`
	From    string    `json:"from,omitempty"`
	Through string    `json:"through,omitempty"`
	Browser string    `json:"browser,omitempty"`
	// seen is when somebody last used it. It is kept in memory alone: after
	// a restart of the portal the time without use begins anew.
	seen time.Time
}

// goneLocked says whether a session is over: its time is up, or nobody has
// used it for longer than the settings allow. Callers hold the lock.
func (p *Portal) goneLocked(s *session, now time.Time) bool {
	idle := time.Duration(p.cfg().IdleMinutes) * time.Minute
	return now.After(s.Expires) || idle > 0 && !s.seen.IsZero() && now.Sub(s.seen) > idle
}

// saveSessions keeps the unexpired sessions, so that restarting the portal
// does not sign everybody out. Callers hold the lock.
func (p *Portal) saveSessions() {
	now := time.Now()
	for k, s := range p.sessions {
		if p.goneLocked(s, now) {
			delete(p.sessions, k)
		}
	}
	p.touch("sessions")
	p.wrote(p.store.saveSessions(p.sessions))
}

// portalServer is the server agents and browsers connect to. Its TLS is
// Go's own default, which a test holds to the post-quantum key exchange.
func portalServer(listen string, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              listen,
		Handler:           h,
		ErrorLog:          logs.ServerLog("portal"),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
}

// newSecret returns n random bytes as hex. Secrets this long need no slow
// password hash: a plain SHA-256 of 256 random bits cannot be guessed.
func newSecret(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func sameHash(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// take makes what a store read back the portal's state. Callers hold the
// lock, or are the only user of the portal.
func (p *Portal) take(k *stored) {
	p.Admin, p.Tokens, p.Seeded, p.SeededTags, p.Settings, p.Rules, p.Providers, p.Holds, p.PackageChecks, p.Programs, p.Webhooks, p.Provisioners, p.Goals = k.Core.Admin, k.Core.Tokens, k.Core.Seeded, k.Core.SeededTags, k.Core.Settings, k.Core.Rules, k.Core.Providers, k.Core.Holds, k.Core.PackageChecks, k.Core.Programs, k.Core.Webhooks, k.Core.Provisioners, k.Core.Goals
	p.devices, p.scripts, p.jobs, p.tasks, p.tags = k.Devices, k.Scripts, k.Jobs, k.Tasks, k.Tags
	p.accounts, p.sessions, p.events, p.roles = k.Accounts, k.Sessions, k.Events, k.Roles
	p.tagsNow++
	p.reportsNow++
	// What was read is what is stored: every image is made anew from it.
	p.images, p.touched = map[string][]byte{}, map[string]bool{"core": true, "accounts": true, "sessions": true}
	for id := range p.devices {
		p.touched["devices/"+id] = true
	}
	for id := range p.scripts {
		p.touched["scripts/"+id] = true
	}
	for id := range p.jobs {
		p.touched["jobs/"+id] = true
	}
	for id := range p.tasks {
		p.touched["tasks/"+id] = true
	}
	for name := range p.tags {
		p.touched["tags/"+name] = true
	}
	for name := range p.roles {
		p.touched["roles/"+name] = true
	}
	p.remember()
}

// The portal changes what it holds in memory first and writes it to the
// store afterward, in done. When the store refuses, what was changed must
// not stay in memory, where every page would show it until the database
// answers again: it was not saved, and its maker was told so. So the portal
// keeps an image of each thing as it was last written, and undo puts those
// images back for everything the failed change touched.

// touch notes that the change in progress writes the thing of that name.
// Callers hold the lock.
func (p *Portal) touch(name string) {
	if p.touched == nil {
		p.touched = map[string]bool{}
	}
	p.touched[name] = true
}

// held is the thing of a name as memory holds it now, or nil when there is
// no such thing.
func (p *Portal) held(name string) any {
	kind, id, _ := strings.Cut(name, "/")
	switch kind {
	case "core":
		return core{p.Admin, p.Tokens, p.Seeded, p.SeededTags, p.Settings, p.Rules, p.Providers, p.Holds, p.PackageChecks, p.Programs, p.Webhooks, p.Provisioners, p.Goals}
	case "accounts":
		return p.accounts
	case "sessions":
		return p.sessions
	case "devices":
		if v := p.devices[id]; v != nil {
			return v
		}
	case "scripts":
		if v := p.scripts[id]; v != nil {
			return v
		}
	case "jobs":
		if v := p.jobs[id]; v != nil {
			return v
		}
	case "tasks":
		if v := p.tasks[id]; v != nil {
			return v
		}
	case "tags":
		if v := p.tags[id]; v != nil {
			return v
		}
	case "roles":
		if v := p.roles[id]; v != nil {
			return v
		}
	}
	return nil
}

// remember takes the image of everything the change just written touched.
func (p *Portal) remember() {
	for name := range p.touched {
		v := p.held(name)
		if v == nil {
			delete(p.images, name)
			continue
		}
		// What was touched has been written: a device's list of pending
		// updates is in the store now, and is let go here.
		if d, ok := v.(*Device); ok {
			unlist(d)
		}
		if b, err := json.Marshal(v); err == nil {
			p.images[name] = b
		}
	}
	p.touched = nil
	p.eventsSaved = append(p.eventsSaved[:0], p.events...)
}

// undo puts back, for everything the change in progress touched, what was
// last written: a thing that was changed is as it was, one that was made is
// gone, one that was removed is there again.
func (p *Portal) undo() {
	for name := range p.touched {
		kind, id, _ := strings.Cut(name, "/")
		image, was := p.images[name]
		switch kind {
		case "core":
			var c core
			if was && json.Unmarshal(image, &c) == nil {
				p.Admin, p.Tokens, p.Seeded, p.SeededTags, p.Settings, p.Rules, p.Providers, p.Holds, p.PackageChecks, p.Programs, p.Webhooks, p.Provisioners, p.Goals = c.Admin, c.Tokens, c.Seeded, c.SeededTags, c.Settings, c.Rules, c.Providers, c.Holds, c.PackageChecks, c.Programs, c.Webhooks, c.Provisioners, c.Goals
				p.applyLogSettings()
			}
		case "accounts":
			all := map[string]*Account{}
			if was {
				json.Unmarshal(image, &all)
			}
			p.accounts = all
		case "sessions":
			all := map[string]*session{}
			if was {
				json.Unmarshal(image, &all)
			}
			for _, s := range all {
				s.seen = time.Now()
			}
			p.sessions = all
		case "devices":
			putBack(p.devices, id, image, was)
		case "scripts":
			putBack(p.scripts, id, image, was)
		case "jobs":
			putBack(p.jobs, id, image, was)
		case "tasks":
			putBack(p.tasks, id, image, was)
		case "tags":
			putBack(p.tags, id, image, was)
		case "roles":
			putBack(p.roles, id, image, was)
		}
	}
	// A change that altered a tag and then read a device's tags left that
	// device with a list made from the tag as it was changed, at the count
	// the change moved tagsNow to. The tag is put back; the device was not
	// touched and keeps its list. So the count moves on once more. What is
	// kept from the devices' reports needs nothing here: it is only ever
	// made by somebody who takes the lock to copy the devices, so it cannot
	// have been made in the middle of a change.
	p.tagsNow++
	p.touched = nil
	p.events = append([]Event(nil), p.eventsSaved...)
}

func putBack[T any](all map[string]*T, id string, image []byte, was bool) {
	v := new(T)
	if was && json.Unmarshal(image, v) == nil {
		all[id] = v
	} else {
		delete(all, id)
	}
}

// openPortal reads everything back from a store. On the store's first use
// it makes the administrator token and writes it to a file in the data
// directory, for the operator to read once and remove.
func openPortal(dir string, st store) (*Portal, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	k, err := st.load()
	if err != nil {
		return nil, err
	}
	p := &Portal{dir: dir, store: st, wake: make(chan struct{}, 1), reports: newIntake()}
	p.take(k)
	if k.Fresh {
		token := newSecret(32)
		p.Admin = hostos.HashOf(token)
		tokenFile := filepath.Join(dir, "admin-token")
		if err := os.WriteFile(tokenFile, []byte(token+"\n"), 0o600); err != nil {
			return nil, err
		}
		if err := p.save(); err != nil {
			return nil, err
		}
		logs.Logf("info", "First start: the administrator token is in "+tokenFile+"; read it, keep it somewhere safe and delete the file")
	}
	given := map[string]bool{}
	for _, name := range p.SeededTags {
		given[name] = true
	}
	added := false
	for _, t := range defaultTags() {
		if given[t.Name] {
			continue
		}
		if p.tags[t.Name] == nil {
			tag := t
			p.tags[t.Name] = &tag
			p.put("tags", t.Name, &tag)
		}
		p.SeededTags = append(p.SeededTags, t.Name)
		added = true
	}
	if added || !p.Seeded {
		p.Seeded = true
		if err := p.save(); err != nil {
			return nil, err
		}
	}
	if p.failed != nil {
		return nil, p.failed
	}
	if err := st.commit(); err != nil {
		return nil, err
	}
	p.remember()
	return p, nil
}

// portalExit ends the program. A test puts something else here.
var portalExit = os.Exit

// notSaved is what done panics with when a change could not be written.
// The request that made the change must not be answered as if it had been:
// guard, around every request, turns this into the answer that says so.
type notSaved struct {
	// inDoubt says the change may have been saved all the same: the
	// database went away while it was being committed, and the answer
	// that would have said was lost.
	inDoubt bool
}

// notSavedWords is that answer.
const notSavedWords = "The portal cannot save to its database, so nothing can be changed at the moment and this was not saved. Nothing that was done before is lost. The portal carries on by itself as soon as the database answers again: try again then, and look first whether this was done after all."

// inDoubtWords is the answer for the one change whose commit lost its
// answer. It does not say the change was not saved, because nobody knows.
const inDoubtWords = "The portal lost its database at the very moment this was being saved, so it cannot tell whether it was. Nothing that was done before is lost. The portal carries on by itself as soon as the database answers again, and shows what the database holds: look whether this is there before doing it again."

// relapseWindow is how soon after a mending a failure counts as the same
// trouble come back. It is longer than the longest wait, so that the waits
// go on growing for as long as the trouble lasts.
const relapseWindow = 2 * time.Minute

// relapseWait is how long the store is left alone after its nth failure
// in a row that came soon after a mending: nothing after the first
// failure, then six seconds, twelve, and so on to a minute.
func relapseWait(n int) time.Duration {
	if n <= 0 {
		return 0
	}
	if n >= 5 {
		return time.Minute
	}
	return 3 * time.Second << n
}

// done ends a change to what the portal holds: everything the change
// touched is written to the store in one transaction, and only then is the
// lock given up. Everything that takes the lock gives it up here.
//
// When the change cannot be written the portal stops changing anything
// (down), the watcher of the store is woken to mend that, and done panics
// with notSaved, so that no caller can go on to answer as if the change had
// been made. What the change did to memory is undone at once, so that no
// page shows what was not saved; when the store answers again the watcher
// reads everything back, which also settles the one case nobody can know:
// a commit whose answer was lost on the way.
func (p *Portal) done() {
	err, cerr := p.failed, p.store.commit()
	p.failed = nil
	// Only a store that refused the change whole is known to have written
	// nothing of it. A change one of whose own steps failed may have had
	// its other steps written, and a commit whose answer never came may
	// have been kept: after either, what the portal holds has to be read
	// back before it can be trusted again.
	if (err != nil || cerr != nil) && (cerr == nil || errors.As(cerr, new(*postgres.InDoubt))) {
		p.reread = true
	}
	if err == nil {
		err = cerr
	}
	if err == nil {
		p.remember()
	} else {
		p.undo()
	}
	if err != nil && p.down == "" {
		now := time.Now()
		if now.Sub(p.mended) < relapseWindow {
			p.relapses++
		} else {
			p.relapses = 0
		}
		p.retryAt = now.Add(relapseWait(p.relapses))
		p.down, p.downSince = err.Error(), now
		logs.Logf("error", "A change could not be saved. Nothing will be changed until the database answers again", "why", err.Error())
		if p.relapses > 0 {
			logs.Logf("warn", "The database answered again a moment ago and has not taken a change again: it answers, and cannot be written to. It is tried again later each time this happens", "in", relapseWait(p.relapses).String())
		}
		select {
		case p.wake <- struct{}{}:
		default:
		}
	}
	p.mu.Unlock()
	if err != nil {
		panic(notSaved{inDoubt: errors.As(err, new(*postgres.InDoubt))})
	}
}

// saved runs something that changes the portal outside a request, and says
// whether what it changed was saved.
func (p *Portal) saved(change func()) (ok bool) {
	defer func() {
		if v := recover(); v != nil {
			if _, mine := v.(notSaved); !mine {
				panic(v)
			}
			ok = false
		}
	}()
	change()
	return true
}

// guard stands around every request. While nothing can be saved it refuses
// every request that would change something, before anything is touched,
// and it answers for a request whose change could not be written.
func (p *Portal) guard(next http.Handler) http.Handler {
	answer := func(w http.ResponseWriter, r *http.Request, words string) {
		w.Header().Set("Retry-After", "5")
		if strings.HasPrefix(r.URL.Path, "/api/v2/") {
			apiFail(w, http.StatusServiceUnavailable, words)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/scim/v2/") {
			scimFail(w, scimError{http.StatusServiceUnavailable, "", strings.TrimSuffix(words, ".")})
			return
		}
		http.Error(w, words, http.StatusServiceUnavailable)
	}
	refuse := func(w http.ResponseWriter, r *http.Request) { answer(w, r, notSavedWords) }
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			p.mu.Lock()
			down := p.down != ""
			p.mu.Unlock()
			if down {
				refuse(w, r)
				return
			}
		}
		defer func() {
			if v := recover(); v != nil {
				failed, mine := v.(notSaved)
				if !mine {
					panic(v)
				}
				if failed.inDoubt {
					answer(w, r, inDoubtWords)
					return
				}
				refuse(w, r)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// watchStore mends what done could not: it notices a store that no longer
// answers, readies it again, and reads everything back, after which the
// portal changes things again. It looks every few seconds and whenever it
// is woken.
func (p *Portal) watchStore(ctx context.Context) {
	var said time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-p.wake:
		case <-time.After(3 * time.Second):
		}
		p.mu.Lock()
		down := p.down != ""
		p.mu.Unlock()
		if !down {
			if p.store.alive() {
				continue
			}
			p.mu.Lock()
			if p.down == "" {
				p.down, p.downSince = "the connection to the database was lost", time.Now()
				logs.Logf("error", "The database does not answer. Nothing will be changed until it does")
			}
			p.mu.Unlock()
		}
		p.mu.Lock()
		wait := time.Until(p.retryAt)
		p.mu.Unlock()
		if wait > 0 {
			continue
		}
		if err := p.store.reopen(); err != nil {
			if errors.Is(err, errPgStoreBusy) {
				// Another portal writes to the database now. What this one
				// holds may no longer be what the database holds, and
				// showing it to anybody would be showing them the past.
				logs.Logf("fatal", "Another portal has taken this one's place as the writer of its database, so this one stops. Nothing it had not saved was written. One portal writes to one database: if this one is the one that should run, stop the other and start this one again")
				portalExit(1)
				return
			}
			if time.Since(said) > time.Minute {
				said = time.Now()
				logs.Logf("error", "The database still cannot be used; trying again every few seconds", "why", err.Error())
			}
			continue
		}
		// A change that was refused whole was undone in memory at once,
		// and a store that finds its database exactly as it last knew it
		// has nothing to say that the portal does not hold: it carries on
		// without reading anything back, which on a large fleet is the
		// difference between a moment and minutes of answering nothing.
		p.mu.Lock()
		if !p.reread && p.store.settled() {
			away := time.Since(p.downSince).Round(time.Second)
			p.down, p.mended = "", time.Now()
			logs.Logf("info", "The database answers again, and holds exactly what it held: nothing was written that was not answered for, so nothing had to be read back. Changes are possible again", "after", away.String())
			p.mu.Unlock()
			continue
		}
		// Read back under the lock, so that nothing is changed between
		// what the store holds being read and it becoming the portal's.
		k, err := p.store.load()
		if err == nil {
			away := time.Since(p.downSince).Round(time.Second)
			p.take(k)
			p.reread = false
			p.down, p.mended = "", time.Now()
			p.applySettings()
			logs.Logf("info", "The database answers again and everything has been read back from it. Changes are possible again", "after", away.String())
		} else if time.Since(said) > time.Minute {
			said = time.Now()
			logs.Logf("error", "The portal's state could not be read back from the database; trying again every few seconds", "why", err.Error())
		}
		p.mu.Unlock()
	}
}

// save keeps what the portal holds about itself. Callers hold the lock.
func (p *Portal) save() error {
	p.touch("core")
	return p.wrote(p.store.saveCore(core{p.Admin, p.Tokens, p.Seeded, p.SeededTags, p.Settings, p.Rules, p.Providers, p.Holds, p.PackageChecks, p.Programs, p.Webhooks, p.Provisioners, p.Goals}))
}

// saveDevice keeps a device after a change to it. Whatever was worked out
// from the device as it was is forgotten here, so that no change to a
// device can be saved and still leave the old answer standing.
func (p *Portal) saveDevice(d *Device) error {
	p.touch("devices/" + d.ID)
	d.tagsAt = 0
	p.reportsNow++
	return p.wrote(p.store.saveDevice(d))
}

// savePolled keeps a device after it asked for work, which changed what it
// can do and when it last asked and nothing else. Neither is in a tag's
// rule or in anything kept from the devices' reports, and every device asks
// all day, so this one change forgets nothing. A change of anything else
// must go through saveDevice.
func (p *Portal) savePolled(d *Device) error {
	p.touch("devices/" + d.ID)
	return p.wrote(p.store.saveDevice(d))
}

// wrote takes the answer of every write to the store. Many callers have no
// use for it, because they have more to write; what must not happen is that
// a request is answered as done when one of its writes failed, so the first
// failure is kept here for done. Callers hold the lock.
func (p *Portal) wrote(err error) error {
	if err != nil && p.failed == nil {
		p.failed = err
	}
	return err
}

// failure is one failed sign-in, key or enrollment: when it was, the
// address it came from, and the account it named, when it named one.
type failure struct {
	at        time.Time
	from, who string
}

// failuresWide is how many times what one address may fail everybody
// together may fail in a minute before sign-in pauses for all: the fence
// against guessing from many addresses at once.
const failuresWide = 10

// sawFailure counts a failure against the address it came from and the
// account it named. Callers hold the lock.
func (p *Portal) sawFailure(from, who string) {
	p.failures = append(p.failures, failure{time.Now(), from, who})
	p.refused++
	if p.told(onPaused) && p.throttled(from, who) {
		p.tellPaused(from, who)
	}
}

// throttled reports whether sign-in is paused for a request from this
// address, or for this account when one is named, which slows guessing
// to a crawl: as many failures in the last minute as the setting says
// from the address, or against the account from anywhere, or ten times
// as many from everywhere together. So whoever fails pauses themselves
// and the account they guess at, and nobody else. A paused attempt is
// not counted, which also bounds what is kept. Callers hold the lock.
func (p *Portal) throttled(from, who string) bool {
	cut := time.Now().Add(-time.Minute)
	kept := p.failures[:0]
	same, named := 0, 0
	for _, f := range p.failures {
		if !f.at.After(cut) {
			continue
		}
		kept = append(kept, f)
		if f.from == from {
			same++
		}
		if who != "" && f.who == who {
			named++
		}
	}
	p.failures = kept
	most := p.cfg().SignInFailures
	return same >= most || named >= most || len(kept) >= most*failuresWide
}

// NewEnrollToken makes a one-time token that lets one agent join, for as
// long as the settings say, a day unless changed.
func (p *Portal) NewEnrollToken() (string, error) {
	p.mu.Lock()
	defer p.done()
	token := newSecret(16)
	now := time.Now()
	p.Tokens = append(p.liveTokens(now), enrollToken{Hash: hostos.HashOf(token), Expires: now.Add(time.Duration(p.cfg().EnrollHours) * time.Hour), Uses: 1})
	return token, p.save()
}

// Enroll trades a token for a device identity and its secret. The token
// is counted, and is gone once it has enrolled as many machines as it may;
// the device is given the tags the token carries that are still there.
func (p *Portal) Enroll(token, name string) (id, secret string, err error) {
	return p.EnrollFrom("", token, name)
}

// EnrollFrom is Enroll for a request that came from an address, which a
// token that is none is counted against.
func (p *Portal) EnrollFrom(from, token, name string) (id, secret string, err error) {
	p.mu.Lock()
	defer p.done()
	if p.throttled(from, "") {
		return "", "", errThrottled
	}
	want, found := hostos.HashOf(token), -1
	for i, t := range p.Tokens {
		if sameHash(t.Hash, want) && time.Now().Before(t.Expires) && t.Left() > 0 {
			found = i
		}
	}
	if found < 0 {
		p.sawFailure(from, "")
		return "", "", errDenied
	}
	used := p.Tokens[found]
	p.Tokens[found].Used++
	if p.Tokens[found].Left() <= 0 {
		p.Tokens = append(p.Tokens[:found:found], p.Tokens[found+1:]...)
	}
	id, secret = newSecret(6), newSecret(32)
	d := &Device{ID: id, SecretHash: hostos.HashOf(secret), Name: text.Clip(name, 255), Enrolled: time.Now()}
	for _, name := range used.Tags {
		if tag := p.tags[name]; tag != nil && !tag.Dynamic {
			d.ManualTags = append(d.ManualTags, name)
		}
	}
	// The tags a list of devices said this one is to carry.
	for _, name := range p.expectedOn(d.Name) {
		if !model.Has(d.ManualTags, name) {
			d.ManualTags = append(d.ManualTags, name)
		}
	}
	slices.Sort(d.ManualTags)
	p.devices[id] = d
	if err := p.saveDevice(d); err != nil {
		return "", "", err
	}
	p.tell(onDevice, "The device "+strconv.Quote(d.Name)+" was added.", "/devices/"+id, map[string]any{"device": id, "name": d.Name, "tags": append([]string{}, d.ManualTags...)})
	return id, secret, p.save()
}

var (
	errDenied    = errors.New("not recognized")
	errThrottled = errors.New("too many failed attempts; wait a minute")
)

// Accept stores a device's report after checking the device's secret.
func (p *Portal) Accept(id, secret string, r *model.Report) error {
	p.mu.Lock()
	defer p.done()
	d := p.devices[id]
	if d == nil || d.Revoked || !sameHash(d.SecretHash, hostos.HashOf(secret)) {
		return errDenied
	}
	// A part carries only devices the agent looks after: nothing of the
	// agent's own machine is touched.
	if r.Part {
		if !p.keepTargets(d, r.Targets) {
			return nil
		}
		if err := p.save(); err != nil {
			return err
		}
		return p.rehold(p.everyDevice())
	}
	// The agent's own log lines go to that device's daily files, not into
	// its record, which is rewritten with every report.
	lines := r.Log
	r.Log = nil
	if len(lines) > 2000 {
		lines = lines[len(lines)-2000:]
	}
	for i := range lines {
		lines[i] = logs.Redact(text.Clip(logs.OneLine(lines[i]), 2000))
	}
	logs.Append("device-"+id, lines)
	// A report is data from another machine: bound everything it can grow.
	r.Hostname, r.OS, r.Arch, r.Agent = text.Clip(r.Hostname, 255), text.Clip(r.OS, 32), text.Clip(r.Arch, 32), text.Clip(r.Agent, 32)
	if len(r.Updates) > 20000 {
		r.Updates = r.Updates[:20000]
	}
	for i := range r.Updates {
		u := &r.Updates[i]
		u.Provider, u.Name, u.Current, u.Target, u.Blocked = text.Clip(u.Provider, 32), text.Clip(u.Name, 255), text.Clip(u.Current, 255), text.Clip(u.Target, 255), text.ClipWords(u.Blocked, updates.BlockedMost)
	}
	if r.Hostname != "" {
		d.Name = r.Hostname
	}
	// Each update once, from here on. A list kept before this was done
	// may hold one twice, and does until its device next reports.
	r.Updates = updates.OnceEach(d.Name, r.Updates)
	// moved: a version that limits on other devices go by is another now.
	moved := p.limitsFrom(id, r)
	markHeld(r.Updates, p.holdsOn(d, r))
	targets := r.Targets
	r.Targets = nil
	moved = p.keepTargets(d, targets) || moved
	p.keepInventory(d, r)
	p.newList(d, r)
	d.Report, d.LastSeen = r, time.Now()
	d.sinceUnchecked()
	if !r.Listless {
		d.remember(d.LastSeen)
	}
	if err := p.saveDevice(d); err != nil || !moved {
		return err
	}
	if err := p.save(); err != nil {
		return err
	}
	return p.rehold(p.everyDevice())
}

// keepTargets stores what an agent reported of the devices it looks after,
// and says whether a version that limits go by is another now.
func (p *Portal) keepTargets(d *Device, targets []model.TargetReport) (moved bool) {
	// The devices this agent looks after arrive inside its report.
	if len(targets) > 200 {
		logs.Logf("warn", "A report named more devices than are taken from one report; the others were left out. An agent of this portal's version sends them in further reports", "device", d.ID, "name", d.Name, "left_out", len(targets)-200)
		targets = targets[:200]
	}
	for i := range targets {
		t := &targets[i]
		name := text.Clip(t.Name, 255)
		if name == "" {
			continue
		}
		// A listed device is known by its service's ID, so that renaming it
		// does not make a second one. The character with code zero is in no
		// name that arrives, so an ID can never meet a target's name.
		serviceID := text.Clip(t.ID, 255)
		key := d.ID + "/" + name
		if serviceID != "" {
			key = d.ID + "\x00managed/" + serviceID
		}
		cid := hostos.HashOf(key)[:12]
		c := p.devices[cid]
		if c == nil {
			c = &Device{ID: cid, Name: name, Parent: d.ID, Enrolled: time.Now()}
			p.devices[cid] = c
			p.note(d.Name, "Began looking after "+name)
		}
		if c.Parent != d.ID || c.Revoked {
			continue
		}
		if serviceID != "" {
			c.Name = name
		}
		tr := t.Report
		tr.Targets = nil
		tr.Hostname, tr.OS, tr.Arch, tr.Agent = name, text.Clip(tr.OS, 32), text.Clip(tr.Arch, 32), text.Clip(tr.Agent, 32)
		if len(tr.Updates) > 20000 {
			tr.Updates = tr.Updates[:20000]
		}
		for k := range tr.Updates {
			u := &tr.Updates[k]
			u.Provider, u.Name, u.Current, u.Target, u.Blocked = text.Clip(u.Provider, 32), text.Clip(u.Name, 255), text.Clip(u.Current, 255), text.Clip(u.Target, 255), text.ClipWords(u.Blocked, updates.BlockedMost)
		}
		tr.Updates = updates.OnceEach(name, tr.Updates)
		moved = p.limitsFrom(cid, &tr) || moved
		markHeld(tr.Updates, p.holdsOn(c, &tr))
		p.keepInventory(c, &tr)
		p.newList(c, &tr)
		c.Report, c.LastSeen, c.Caps, c.LastPoll = &tr, time.Now(), t.Caps, d.LastPoll
		c.sinceUnchecked()
		if !tr.Listless {
			c.remember(c.LastSeen)
		}
		p.saveDevice(c)
	}
	return moved
}

// Devices returns a copy of every device, by name.
func (p *Portal) Devices() []Device {
	out, _ := p.devicesAt()
	return out
}

// devicesAt is Devices, with the count of changes to devices that the copy
// was made at.
func (p *Portal) devicesAt() ([]Device, uint64) {
	p.mu.Lock()
	defer p.done()
	out := make([]Device, 0, len(p.devices))
	for _, d := range p.devices {
		out = append(out, p.tagged(d))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].ID < out[j].ID // two machines may have one name
	})
	return out, p.reportsNow
}

// Revoke ends a device's access. Its record stays, for the history.
func (p *Portal) Revoke(who, id string) error {
	p.mu.Lock()
	defer p.done()
	d := p.devices[id]
	if d == nil {
		return errDenied
	}
	if !d.Revoked {
		d.Ended = time.Now()
	}
	d.Revoked = true
	p.note(who, "Ended access for device "+d.Name)
	return p.saveDevice(d)
}

// readBody decodes a JSON request of bounded size. The character with code
// zero is taken out of it first: no text a database keeps can hold one, so
// what the portal holds in memory would otherwise differ from what it
// reads back after a restart.
func readBody(w http.ResponseWriter, r *http.Request, limit int64, v any) bool {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err == nil {
		err = json.NewDecoder(bytes.NewReader(pgCleanJSON(raw))).Decode(v)
	}
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return false
	}
	return true
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func deny(w http.ResponseWriter, err error) {
	if errors.Is(err, errThrottled) {
		http.Error(w, err.Error(), http.StatusTooManyRequests)
		return
	}
	http.Error(w, "not authorized", http.StatusUnauthorized)
}

// api serves the two calls an agent makes.
func (p *Portal) api(mux *http.ServeMux) {
	enroll := func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Token, Hostname string }
		if !readBody(w, r, 64<<10, &in) {
			return
		}
		id, secret, err := p.EnrollFrom(p.remote(r), in.Token, in.Hostname)
		if err != nil {
			deny(w, err)
			return
		}
		logs.Logf("info", "Enrolled device", "device", id, "name", in.Hostname, "from", p.remote(r))
		reply(w, map[string]string{"id": id, "secret": secret})
	}
	// An agent from before 0.55.0 enrolls at the address as it was spelled
	// then, so both are served.
	mux.HandleFunc("POST /api/v1/enroll", enroll)
	mux.HandleFunc("POST /api/v1/enrol", enroll)
	mux.HandleFunc("POST /api/v1/report", func(w http.ResponseWriter, r *http.Request) {
		id, secret, _ := strings.Cut(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), ".")
		// Its turn first: a report is read only once there is room for it.
		leave, comeBack := p.reports.enter(r.Context())
		if leave == nil {
			w.Header().Set("Retry-After", strconv.Itoa(max(1, int(comeBack/time.Second))))
			http.Error(w, "The portal is taking in as many reports as it can at once. Send this one again later; nothing is lost.", http.StatusServiceUnavailable)
			return
		}
		defer leave()
		var in model.Report
		if !readBody(w, r, 8<<20, &in) {
			return
		}
		if err := p.Accept(id, secret, &in); err != nil {
			deny(w, err)
			return
		}
		reply(w, map[string]any{"ok": true})
	})
	bearer := func(r *http.Request) (string, string) {
		id, secret, _ := strings.Cut(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), ".")
		return id, secret
	}
	mux.HandleFunc("POST /api/v1/poll", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Caps model.Caps }
		if !readBody(w, r, 64<<10, &in) {
			return
		}
		id, secret := bearer(r)
		tasks, err := p.Poll(id, secret, in.Caps)
		if err != nil {
			deny(w, err)
			return
		}
		p.mu.Lock()
		programs := p.programsFor(id)
		p.done()
		// The agent takes its log settings and its scan interval from here.
		c := p.Cfg()
		reply(w, map[string]any{"tasks": tasks, "programs": programs, "log_days": c.LogDays, "log_level": c.AgentLogLevel, "scan_seconds": c.AgentScanMinutes * 60})
	})
	mux.HandleFunc("POST /api/v1/result", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID, State string
			Results   []model.StepResult
		}
		if !readBody(w, r, 8<<20, &in) {
			return
		}
		id, secret := bearer(r)
		if err := p.Finish(id, secret, in.ID, in.State, in.Results); err != nil {
			deny(w, err)
			return
		}
		reply(w, map[string]any{"ok": true})
	})
}

// errNoDatabase answers a portal that was not told where its database is.
var errNoDatabase = errors.New("the portal keeps everything in a PostgreSQL database and was not told where it is. Give its address, postgres://user:password@host:5432/name, in a file named with --database-file or with the variable PATCHBREECH_DATABASE_FILE")

// databaseAddress is the address of the portal's database: what is in the
// file --database-file names, or what --database says, or the same from
// the variables PATCHBREECH_DATABASE_FILE and PATCHBREECH_DATABASE. The
// address holds a password, so the file is the way to give it (internal/hostos/secrets.go
// says why), and given says it was given as it is. It is never logged and
// never repeated in a message.
func databaseAddress(direct, file string) (address string, given bool, err error) {
	if direct == "" && file == "" {
		direct, file = os.Getenv("PATCHBREECH_DATABASE"), os.Getenv("PATCHBREECH_DATABASE_FILE")
	}
	address, given, err = hostos.SecretFrom("the database's address", "--database-file", direct, file, os.Stdin)
	if err == nil && address == "" {
		err = errNoDatabase
	}
	return address, given, err
}

// databaseRule refuses the one way of reaching the database that looks safe
// and is not. sslmode=require encrypts the connection and proves nothing
// about who is at its other end, so a machine in between can read
// everything. The address has to say, in so many words, what it does about
// that: channel_binding=require ties the sign-in to the encrypted
// connection, which a machine in between cannot pass on; channel_binding
// with any other value is the operator saying they accept the gap.
// sslmode=verify-full, the default, needs none of this.
func databaseRule(address string) error {
	u, err := url.Parse(address)
	if err != nil {
		return nil // the client says what is wrong with it
	}
	q := u.Query()
	if q.Get("sslmode") == "require" && !q.Has("channel_binding") {
		return errors.New("the database address asks for sslmode=require, which encrypts the connection without proving which server answers, so a machine in between could read everything. Use sslmode=verify-full with the certificate authority in sslrootcert; or add channel_binding=require, which ties the sign-in to the encrypted connection; or, to accept the gap knowingly, add channel_binding=prefer")
	}
	return nil
}

// Command runs the portal, or one of the things done to a portal's
// database from outside it: "portal backup <file>", "portal restore
// <file>" and "portal new-admin-token <file>".
func Command() {
	tool := ""
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "backup", "restore", "test-database", "new-admin-token":
			tool = os.Args[1]
			os.Args = append(os.Args[:1], os.Args[2:]...)
		}
	}
	listen := flag.String("listen", environ.Get("LISTEN", "127.0.0.1:8480"), "address to listen on")
	dir := flag.String("data", environ.Get("DATA", "./patchbreech-data"), "directory for the portal's log files and, on its first start, the administrator token")
	// The variables are not made the defaults here, because a default is
	// printed with the help, and this one may hold a password.
	databaseFile := flag.String("database-file", "", "a file that holds the address of the portal's PostgreSQL database, as postgres://user:password@host:5432/name (or set PATCHBREECH_DATABASE_FILE)")
	database := flag.String("database", "", "that address itself, which is refused when it has a password in it: other users of this machine can read a command line. Use --database-file")
	mailPasswordFile := flag.String("mail-password-file", environ.Get("MAIL_PASSWORD_FILE", ""), "a file that holds the password the portal signs in to its mail server with; the rest of mail is on the Settings page")
	ssoSecrets := flag.String("sso-secrets", environ.Get("SSO_SECRETS", ""), "a folder that holds, each in a file of its own, the client secrets your identity providers gave this portal, for single sign-on; the providers are on the Sign-in providers page, where each names its file")
	webhookSecrets := flag.String("webhook-secrets", environ.Get("WEBHOOK_SECRETS", ""), "a folder that holds, each in a file of its own, the addresses of your webhooks, which the portal calls when something happens; the webhooks are on the Webhooks page, where each names its file")
	cert := flag.String("tls-cert", environ.Get("TLS_CERT", ""), "TLS certificate file; with --tls-key, serve HTTPS directly")
	key := flag.String("tls-key", environ.Get("TLS_KEY", ""), "TLS private key file")
	programs := flag.String("programs", environ.Get("PROGRAMS", ""), "a folder of the program built for each system, named patchbreech-<system>-<processor>, which the portal hands out at /download/ with the scripts /install.sh and /install.ps1 that install an agent from it")
	scores := flag.String("epss-scores", environ.Get("EPSS_SCORES", updates.LikelihoodList), "where the scores are fetched, once a day, that say how likely each vulnerability is to be attacked (EPSS): the published ones, or a copy that you serve; none fetches nothing and shows none")
	debianData := flag.String("debian-security-data", environ.Get("DEBIAN_SECURITY_DATA", updates.DebianData), "where Debian's security tracker data is fetched, once a day, that says which vulnerabilities have no published fix: Debian's, or a copy that you serve; none fetches nothing and shows none for Debian")
	ubuntuData := flag.String("ubuntu-security-data", environ.Get("UBUNTU_SECURITY_DATA", updates.UbuntuData), "the folder where Ubuntu's OVAL files are fetched, once a day, that say which vulnerabilities have no published fix: Canonical's, or a copy that you serve; none fetches nothing and shows none for Ubuntu")
	exploited := flag.String("exploited-list", environ.Get("EXPLOITED_LIST", updates.ExploitedList), "where the list of vulnerabilities known to be exploited is fetched, once a day: CISA's, or a copy of it that you serve; none fetches nothing and marks nothing")
	proxied := flag.Bool("behind-proxy", environ.Bool("BEHIND_PROXY"), "a reverse proxy in front terminates TLS; mark cookies Secure")
	logReady, serverReady := logs.Flags("portal"), logs.ServerFlags()
	flag.Parse()
	var (
		address      string
		addressGiven bool
		err          error
	)
	if hostos.HoldsPassword(*database) && *database != "" {
		err = hostos.TypedSecret("the database's address, which has its password in it,", "--database", "--database-file")
	} else {
		address, addressGiven, err = databaseAddress(*database, *databaseFile)
	}
	if err == nil && tool != "test-database" {
		err = databaseRule(address)
	}
	if tool != "" {
		os.Exit(portalTool(tool, flag.Args(), address, err))
	}
	logReady(filepath.Join(*dir, "logs"))
	serverReady()
	defer logs.SentOn(5 * time.Second)
	if err != nil {
		logs.Logf("fatal", "The portal did not start: "+err.Error())
		os.Exit(1)
	}
	// Before anything is read into memory.
	heedMemoryLimit(os.ReadFile)
	if addressGiven && hostos.HoldsPassword(address) {
		hostos.WarnSecretGiven("the database's address, which holds its password", "--database-file")
	}
	mailPassword, _, err := hostos.SecretFrom("the mail server's password", "--mail-password-file", "", *mailPasswordFile, os.Stdin)
	if err != nil {
		logs.Logf("fatal", "The portal did not start: "+err.Error())
		os.Exit(1)
	}
	for option, folder := range map[string]string{"--sso-secrets": *ssoSecrets, "--webhook-secrets": *webhookSecrets} {
		if folder == "" {
			continue
		}
		if info, err := os.Stat(folder); err != nil || !info.IsDir() {
			logs.Logf("fatal", "The portal did not start: "+option+" names "+folder+", which is not a folder this program can read")
			os.Exit(1)
		}
	}

	opening, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	st, err := openPgStore(opening, address, pgWriterQuiet+15*time.Second)
	cancel()
	if err != nil {
		logs.Logf("fatal", "The portal did not start, because its database cannot be used: "+err.Error())
		os.Exit(1)
	}
	logs.Logf("info", "The portal keeps its state in PostgreSQL", "host", st.cfg.Host+":"+st.cfg.Port, "database", st.cfg.Database, "encrypted", st.cfg.SSLMode)
	// A portal that kept its state as files moves it into the database the
	// first time it is started with one.
	moving, cancel := context.WithTimeout(context.Background(), time.Hour)
	holds, err := st.holdsPortal(moving)
	switch {
	case err != nil:
	case !holds:
		_, err = importDataDir(moving, st, *dir)
	case hasDataFiles(*dir):
		logs.Logf("warn", "This data directory still holds a portal's state as files, and the database holds a portal already. The files are not used and were not touched", "directory", *dir)
	}
	cancel()
	if err != nil {
		st.close()
		logs.Logf("fatal", "The portal did not start: "+err.Error())
		os.Exit(1)
	}
	p, err := openPortal(*dir, st)
	if err != nil {
		st.close()
		logs.Logf("fatal", "The portal did not start, because its state could not be read from the database: "+err.Error())
		os.Exit(1)
	}
	p.mailPassword = mailPassword
	p.sso.folder = *ssoSecrets
	p.hooks.folder, p.hooks.looked = *webhookSecrets, time.Now()
	p.secure = *cert != "" || *proxied
	if *programs != "" {
		if p.programs, err = loadHandout(*programs); err != nil {
			st.close()
			logs.Logf("fatal", "The portal did not start, because the programs it is to hand out could not be read: "+err.Error())
			os.Exit(1)
		}
		logs.Logf("info", "Handing out "+strings.Join(p.programs.names, ", "))
	}
	// From here on the Settings page decides how long logs are kept and,
	// unless it says "what it was started with", how much is written out.
	if !p.saved(func() {
		p.mu.Lock()
		defer p.done()
		p.startLevel = flag.Lookup("log-level").Value.String()
		p.applySettings()
	}) {
		st.close()
		logs.Logf("fatal", "The portal did not start, because it could not write to its database")
		os.Exit(1)
	}
	p.proxied = *proxied

	mux := http.NewServeMux()
	p.routes(mux)
	served := secureHeaders(p.guard(mux))
	if p.secure {
		served = overTLS(served)
	}
	srv := portalServer(*listen, logs.AccessLog(served, p.remote, portalRoutine))
	ctx, stop := hostos.UntilStopped()
	defer stop()
	go p.runScheduler(ctx)
	go p.runWatch(ctx)
	go p.runReporter(ctx)
	go p.watchStore(ctx)
	go p.watchExploited(ctx, *exploited)
	go p.watchLikelihoods(ctx, *scores)
	go p.watchOpen(ctx, *debianData, *ubuntuData)
	go p.runWebhooks(ctx)
	go p.runJobMail(ctx)
	measuring(environ.Get("PROFILE", ""))
	stopped := make(chan struct{})
	go func() {
		<-ctx.Done()
		shut, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		srv.Shutdown(shut)
		close(stopped)
	}()
	logs.Logf("info", "patchbreech "+version.Version+" portal listening on "+*listen)
	if *cert != "" {
		err = srv.ListenAndServeTLS(*cert, *key)
	} else {
		err = srv.ListenAndServe()
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		st.close()
		logs.Logf("fatal", err.Error())
		os.Exit(1)
	}
	// Requests that were being answered are let finish, and then the
	// database is told that this portal no longer writes to it, so that
	// the next one need not wait to be sure.
	<-stopped
	p.mu.Lock()
	st.close()
	p.mu.Unlock()
	logs.Logf("info", "The portal has stopped")
}

// remote is the address a request came from. Behind a reverse proxy that is
// what the proxy says, because the connection itself comes from the proxy:
// the last address of X-Forwarded-For, which the proxy wrote. Whatever
// stands before it came with the request and can be anything the client
// chose to send.
func (p *Portal) remote(r *http.Request) string {
	if p.proxied {
		said := r.Header.Values("X-Forwarded-For")
		if len(said) > 0 {
			all := strings.Split(said[len(said)-1], ",")
			if last := strings.TrimSpace(all[len(all)-1]); last != "" {
				return last
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// portalRoutine says how loudly to log a request that went well. Pages
// being read and agents checking in are routine; a person changing
// something is worth a line.
func portalRoutine(r *http.Request) string {
	// Agents check in all day; a program that changes something through the
	// API is logged as a person would be. What an assistant asks is logged
	// as the request of the API that its tool makes.
	if r.Method == http.MethodGet || r.Method == http.MethodHead || strings.HasPrefix(r.URL.Path, "/api/v1/") || r.URL.Path == "/mcp" {
		return "debug"
	}
	return "info"
}

// secureHeaders tells the browser to load nothing from anywhere else, run no
// inline script, and never show the portal inside another page. Nothing it
// answers is kept by a browser or by anything between, unless the answer
// itself says it may be: the pages' own files and people's pictures do.
func secureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// overTLS has a browser reach this host, and the names below it, over TLS
// alone for a year (HSTS). It is for a portal that people reach over TLS:
// its own, or that of a proxy in front of it.
func overTLS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		next.ServeHTTP(w, r)
	})
}

// routes registers everything the portal serves: the agents' calls, the
// pages and the API.
func (p *Portal) routes(mux *http.ServeMux) {
	p.api(mux)
	p.web(mux)
	p.web2(mux)
	p.webHealth(mux)
	p.webAssistants(mux)
	p.webAccounts(mux)
	p.webRoles(mux)
	p.webDashboard(mux)
	p.webSecondFactor(mux)
	p.webSSO(mux)
	p.webSCIM(mux)
	p.webReport(mux)
	p.webPick(mux)
	p.webViews(mux)
	p.webActivity(mux)
	p.webLogs(mux)
	p.webSettings(mux)
	p.webInventory(mux)
	p.webVulns(mux)
	p.webOpen(mux)
	p.webContainers(mux)
	p.webReports(mux)
	p.webSupport(mux)
	p.webGaps(mux)
	p.webFixes(mux)
	p.webRules(mux)
	p.webHolds(mux)
	p.webWebhooks(mux)
	p.webPackageChecks(mux)
	p.webReleases(mux)
	p.webAPI(mux)
	p.webHandout(mux)
	p.pages = mux
}
