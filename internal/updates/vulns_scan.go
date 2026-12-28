// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// --- apt ---

// A Debian changelog is a run of entries, newest first, each opened by:
//
//	netplan.io (1.1.2-8ubuntu1~24.04.3) noble; urgency=medium
var changelogHead = regexp.MustCompile(`^\S+ \(([^)\s]+)\) [^;]*; urgency=`)

// changelogFixes lists the CVE numbers named in the entries newer than the
// installed version. The second result is false when the changelog is not
// that of the version the update brings: a package whose versions are not
// its source's cannot be placed in its source's changelog, and then
// nothing is claimed.
func changelogFixes(text, current, target string) ([]string, bool) {
	var newer strings.Builder
	first, inside := true, false
	for _, line := range strings.Split(text, "\n") {
		if m := changelogHead.FindStringSubmatch(line); m != nil {
			if first && m[1] != target {
				return nil, false
			}
			first = false
			inside = debCompare(m[1], current) > 0
			if !inside {
				break
			}
			continue
		}
		if inside {
			newer.WriteString(line + "\n")
		}
	}
	if first {
		return nil, false
	}
	return cvesIn(newer.String()), true
}

// changelogs keeps what each package version's changelog said, so that a
// changelog is fetched once and not at every check. changelogsFailed keeps
// the ones that could not be fetched, which are not asked for again for an
// hour, and changelogsQuiet the places that asked for several and got none,
// which ask for nothing for half an hour: a machine with no way to where
// changelogs come from must not wait for it at every check. Both are kept
// for each place by itself (see place), because a container that lacks the
// certificates to fetch any says nothing about the machine it runs on.
var (
	Changelogs       kept
	changelogsFailed kept
	changelogsQuiet  kept
)

// place names where an executor's commands run, in words that stay the same
// from one check to the next. An executor that does not say so is told apart
// by its kind.
func place(x hostos.Executor) string {
	if p, ok := x.(interface{ Place() string }); ok {
		return p.Place() + " "
	}
	return fmt.Sprintf("%T ", x)
}

// ChangelogsKept is for how long what a changelog said is kept, in the
// program and in the file an agent writes it to.
const ChangelogsKept = 30 * 24 * time.Hour

// InHurry marks a scan somebody is waiting for that is soon followed by a
// full one: the first of a machine that has just enrolled. What takes
// long and only adds to the list is left to the second.
func InHurry(ctx context.Context) context.Context {
	return context.WithValue(ctx, hurryKey{}, true)
}

// ServiceFollows is the variable by which the installer tells the run that
// enrolls a machine that the service it is about to start scans in full
// within a minute or so.
const ServiceFollows = "PATCHBREECH_SERVICE_FOLLOWS"

type hurryKey struct{}

func hurried(ctx context.Context) bool { return ctx.Value(hurryKey{}) != nil }

// fixed reads, from each pending package's own changelog, the CVE numbers
// its update fixes. Changelogs come over the network, a few at a time and
// for a limited time in all: what is not read now is read at the next check.
// An agent keeps what was read in a file beside its identity (fixesFile),
// so that a restart, of the agent or of the machine, does not make its next
// report name fewer fixes than the one before.
func (p aptProvider) fixed(ctx context.Context, found []model.Update, brought map[string]string) {
	const (
		workers = 4
		each    = 15 * time.Second
		all     = 60 * time.Second
		keep    = ChangelogsKept
		again   = time.Hour
		quiet   = 30 * time.Minute
		giveUp  = 6 // failures with not one success
		nothing = "-"
	)
	here := place(p.x)
	_, silent := changelogsQuiet.get(here, quiet)
	stop := time.Now().Add(all)
	if hurried(ctx) {
		stop = time.Time{} // what is known is used, and nothing is fetched
	}
	var mu sync.Mutex
	read, left, failed, why := 0, 0, 0, ""
	todo := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range todo {
				u := found[i]
				c, cancel := context.WithTimeout(ctx, each)
				out, err := p.changelog(c, u.Name)
				cancel()
				if errors.Is(err, errNoChangelog) {
					Changelogs.put(u.Name+"="+u.Current+">"+u.Target, nothing)
					continue
				}
				if err != nil {
					changelogsFailed.put(here+u.Name+"="+u.Current+">"+u.Target, "x")
					mu.Lock()
					left++
					failed++
					why = err.Error()
					mu.Unlock()
					continue
				}
				value := nothing
				if ids, ok := changelogFixes(out, u.Current, u.Target); ok && len(ids) > 0 {
					value = strings.Join(ids, " ")
				}
				Changelogs.put(u.Name+"="+u.Current+">"+u.Target, value)
				mu.Lock()
				read++
				mu.Unlock()
			}
		}()
	}
	for i, u := range found {
		key := u.Name + "=" + u.Current + ">" + u.Target
		if _, ok := Changelogs.get(key, keep); ok {
			continue
		}
		mu.Lock()
		hopeless := failed >= giveUp && read == 0
		mu.Unlock()
		if _, tried := changelogsFailed.get(here+key, again); tried || silent || hopeless || time.Now().After(stop) || ctx.Err() != nil {
			mu.Lock()
			left++
			mu.Unlock()
			continue
		}
		todo <- i
	}
	close(todo)
	wg.Wait()
	if failed >= giveUp && read == 0 {
		silent = true
		changelogsQuiet.put(here, "x")
		logs.Logf("warn", "The changelogs of pending apt packages could not be fetched, so what those updates fix is not shown; they are asked for again in 30 minutes", "error", why)
	}
	for i, u := range found {
		if value, ok := Changelogs.get(u.Name+"="+u.Current+">"+u.Target, keep); ok && value != nothing {
			found[i].CVEs = strings.Fields(value)
			found[i].Security = true
		}
	}
	// A kernel comes as new packages beside the old ones, brought in by a
	// small package whose own changelog says nothing. What such an update
	// fixes is in the changelog of what it brings at its own new version.
	versions := map[string]bool{}
	for _, version := range brought {
		versions[version] = true
	}
	for i, u := range found {
		if len(u.CVEs) > 0 || !versions[u.Target] {
			continue
		}
		key := "brings " + u.Name + "=" + u.Current + ">" + u.Target
		value, ok := Changelogs.get(key, keep)
		if !ok {
			if _, tried := changelogsFailed.get(here+key, again); tried || silent || time.Now().After(stop) || ctx.Err() != nil {
				left++
				continue
			}
			sim, err := p.apt(ctx, "-s", "-o", "Debug::NoLocking=true", "install", "--only-upgrade", u.Name)
			if err != nil {
				left++
				continue
			}
			var names []string
			for name, version := range parseAptNew(sim) {
				if version == u.Target {
					names = append(names, name)
				}
			}
			sort.Strings(names)
			value = nothing
			failed := false // shadows the count above: whether any of these fetches failed
			for _, name := range names {
				c, cancel := context.WithTimeout(ctx, 2*each)
				text, err := p.changelog(c, name)
				cancel()
				if err != nil {
					failed = failed || !errors.Is(err, errNoChangelog)
					continue
				}
				if ids, ok := changelogFixes(text, u.Current, u.Target); ok && len(ids) > 0 {
					value = strings.Join(ids, " ")
					break
				}
			}
			if value == nothing && failed {
				changelogsFailed.put(here+key, "x")
				left++
				continue
			}
			Changelogs.put(key, value)
			read++
		}
		if value != nothing {
			found[i].CVEs = strings.Fields(value)
			found[i].Security = true
		}
	}
	if read > 0 || left > 0 {
		logs.Logf("info", "Read what pending apt updates fix from their changelogs", "read", read, "left for the next check", left)
	}
}

// --- apk ---

// apkOrigin finds, in a line of "apk list -u", the package and the source
// package it is built from, which is what Alpine's security database names:
//
//	libssl3-3.3.7-r0 x86_64 {openssl} (Apache-2.0) [upgradable from: libssl3-3.3.0-r2]
var apkOrigin = regexp.MustCompile(`^(\S+)-\d[^-\s]*(?:-r\d+)? \S+ \{([^}]+)\}`)

func apkOrigins(out string) map[string]string {
	origins := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if m := apkOrigin.FindStringSubmatch(line); m != nil {
			origins[m[1]] = m[2]
		}
	}
	return origins
}

// alpineBranch turns the contents of /etc/alpine-release into the name
// Alpine's security database files a release under: "3.20.10" is "v3.20",
// and a release on the way to the next one is "edge".
func alpineBranch(release string) string {
	release = strings.TrimSpace(release)
	if strings.Contains(release, "_alpha") || strings.Contains(release, "_git") {
		return "edge"
	}
	parts := strings.Split(release, ".")
	if len(parts) < 2 || parts[0] == "" || strings.Trim(parts[0]+parts[1], "0123456789") != "" {
		return ""
	}
	return "v" + parts[0] + "." + parts[1]
}

// apkFixes marks the updates with what Alpine's security database says was
// fixed after the installed version and no later than the new one.
func apkFixes(found []model.Update, origins map[string]string, db map[string]map[string][]string) {
	for i, u := range found {
		origin := origins[u.Name]
		if origin == "" {
			origin = u.Name
		}
		var ids []string
		for version, fixed := range db[origin] {
			after, ok1 := apkCompare(version, u.Current)
			upTo, ok2 := apkCompare(version, u.Target)
			if ok1 && ok2 && after > 0 && upTo <= 0 {
				// An entry can carry the publisher's own advisory name
				// after the number: "CVE-2026-1584 GNUTLS-SA-2026-02-09-1".
				ids = append(ids, cvesIn(strings.Join(fixed, " "))...)
			}
		}
		if ids = TidyCVEs(ids); len(ids) > 0 {
			found[i].CVEs = ids
			found[i].Security = true
		}
	}
}

// secdbs keeps Alpine's security database, one entry for each file of it,
// and secdbsFailed the files that could not be fetched, which are not asked
// for again for an hour: a machine with no way to them must not wait for
// them, or say so, at every check.
var secdbs, secdbsFailed kept

// fixed fetches Alpine's security database for the machine's release, on
// the machine itself so that it goes the way the machine's packages do,
// and marks the updates with it.
func (p apkProvider) fixed(ctx context.Context, found []model.Update, listing string) {
	release, err := p.x.Run(ctx, "cat", "/etc/alpine-release")
	branch := alpineBranch(release)
	if err != nil || branch == "" {
		return
	}
	db := map[string]map[string][]string{}
	for _, repo := range []string{"main", "community"} {
		url := "https://secdb.alpinelinux.org/" + branch + "/" + repo + ".json"
		doc, ok := secdbs.get(url, 6*time.Hour)
		if !ok {
			if _, tried := secdbsFailed.get(url, time.Hour); tried {
				return
			}
			c, cancel := context.WithTimeout(ctx, 40*time.Second)
			doc, err = p.x.Run(c, "wget", "-q", "-T", "30", "-O", "-", url)
			cancel()
			if err != nil || doc == "" {
				secdbsFailed.put(url, "x")
				logs.Logf("warn", "Alpine's security database could not be fetched, so what the pending updates fix is not shown; it is asked for again in an hour", "address", url, "error", err)
				return
			}
			secdbs.put(url, doc)
		}
		for name, fixes := range alpineFixes(doc) {
			db[name] = fixes
		}
	}
	apkFixes(found, apkOrigins(listing), db)
}

// --- pacman ---

// archGroup is one entry of Arch's security tracker: some packages, the
// version found affected, the version that fixed it (none while there is
// no fix) and the CVE numbers it is about.
type archGroup struct {
	Packages []string `json:"packages"`
	Status   string   `json:"status"`
	Severity string   `json:"severity"`
	Affected string   `json:"affected"`
	Fixed    string   `json:"fixed"`
	Issues   []string `json:"issues"`
}

// archGroups reads the tracker's list of every entry.
func archGroups(doc string) []archGroup {
	var groups []archGroup
	if json.Unmarshal([]byte(doc), &groups) != nil {
		return nil
	}
	return groups
}

// pacmanFixes marks the updates with what the tracker says they fix: the
// entries it calls fixed, whose affected version is no newer than the
// installed one and whose fixed version is newer than the installed one
// and no newer than the one the update brings. About a version older than
// the one the tracker found affected it says nothing, and so nothing is
// claimed.
func pacmanFixes(found []model.Update, groups []archGroup) {
	list := fixList{}
	for _, u := range found {
		for _, g := range groups {
			if g.Status != "Fixed" || g.Fixed == "" || !model.Has(g.Packages, u.Name) {
				continue
			}
			since, ok1 := pacmanCompare(u.Current, g.Affected)
			before, ok2 := pacmanCompare(u.Current, g.Fixed)
			reached, ok3 := pacmanCompare(u.Target, g.Fixed)
			if ok1 && ok2 && ok3 && since >= 0 && before < 0 && reached >= 0 {
				list.add(u.Name, g.Issues, g.Severity)
			}
		}
	}
	list.mark(found, byName)
}

// archTracker keeps the tracker's list, and archTrackerQuiet the time
// until which it is not asked for again because it could not be fetched.
var (
	archTracker      kept
	archTrackerQuiet struct {
		mu    sync.Mutex
		until time.Time
	}
)

// fixed fetches Arch's security tracker, on the machine itself so that it
// goes the way the machine's packages do, and marks the updates with it.
// The tracker is about Arch's own packages, so a relative of Arch, whose
// packages and versions are its own, is told nothing.
func (p pacmanProvider) fixed(ctx context.Context, found []model.Update) {
	const url = "https://security.archlinux.org/issues/all.json"
	if id, _ := p.x.Run(ctx, "sh", "-c", `. /etc/os-release && printf %s "$ID"`); strings.TrimSpace(id) != "arch" {
		return
	}
	doc, ok := archTracker.get(url, 6*time.Hour)
	if !ok {
		archTrackerQuiet.mu.Lock()
		quiet := time.Now().Before(archTrackerQuiet.until)
		archTrackerQuiet.mu.Unlock()
		if quiet {
			return
		}
		c, cancel := context.WithTimeout(ctx, 40*time.Second)
		var err error
		doc, err = p.x.Run(c, "curl", "-fsSL", "--max-time", "30", url)
		cancel()
		if err == nil && len(archGroups(doc)) == 0 {
			err = errors.New("the answer was not the tracker's list")
		}
		if err != nil {
			archTrackerQuiet.mu.Lock()
			archTrackerQuiet.until = time.Now().Add(time.Hour)
			archTrackerQuiet.mu.Unlock()
			logs.Logf("warn", "Arch's security tracker could not be fetched, so what the pending updates fix is not shown; it is asked for again in an hour", "address", url, "error", err)
			return
		}
		archTracker.put(url, doc)
	}
	pacmanFixes(found, archGroups(doc))
}
