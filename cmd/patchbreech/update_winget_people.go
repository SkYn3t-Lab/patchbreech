// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
)

// wingetPeopleProvider is what winget finds installed for one person, and
// not for the machine: programs in that person's own folders, such as
// OneDrive, and applications registered for their account. winget run as
// the system account does not list these. Measured on a Windows 11 machine
// with one person: seven updates, none of which the system account saw.
//
// winget is run as each person who has a profile on the machine, signed in
// or not (tokenOf), without administrative rights, and asked with "--scope
// user" for theirs alone. An update several people have is one update, and
// installing it installs it for each of them.
//
// What winget lists for a person is of two sorts. An ordinary program was
// put there by an installer of its own, and is updated whether the person
// is signed in or not: proved with OneDrive. A packaged application (MSIX)
// is registered by Windows, which refuses that for somebody who is not
// signed in with error 0x80073D19, "an error occurred because a user was
// logged off". Those wait until the person is.
type wingetPeopleProvider struct{}

const wingetPeopleKind = "winget-user"

func (wingetPeopleProvider) Name() string { return wingetPeopleKind }

// Present: only the system account can act as somebody else, so an agent
// that runs as anybody else does not have this kind.
func (wingetPeopleProvider) Present(context.Context) bool {
	return runtime.GOOS == "windows" && runsAsSystem()
}

// errAway is what stands in the way of running something as somebody whose
// account is not the machine's own while they are not signed in.
var errAway = errors.New("not signed in, and the account is not one of this machine itself")

// errDisabled is Windows saying that an account may not be used at all.
const errDisabled = syscall.Errno(1331) // ERROR_ACCOUNT_DISABLED

// wingetOf finds a person's own winget: Windows puts it in their folders
// when it registers winget for them. Empty when it has not.
func wingetOf(a asPerson) (string, error) {
	local, err := a.folderOf("LOCALAPPDATA")
	if err != nil {
		return "", err
	}
	path := filepath.Join(local, "Microsoft", "WindowsApps", "winget.exe")
	if _, err := os.Lstat(path); err != nil {
		return "", nil
	}
	return path, nil
}

// readAs asks winget as one person what is pending for them alone.
func readAs(ctx context.Context, who person) (personRead, error) {
	a := asPerson{who}
	winget, err := wingetOf(a)
	if err != nil || winget == "" {
		return personRead{Name: who.Name}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	start := time.Now()
	args := []string{"upgrade", "--scope", "user", "--include-unknown", "--accept-source-agreements", "--disable-interactivity"}
	out, err := a.Run(ctx, winget, args...)
	logCommand("", winget+" (as "+who.Name+")", args, start, err, "")
	r := personRead{Name: who.Name, Ordinary: map[string]bool{}}
	r.Updates, err = wingetAnswer(out, err)
	for i := range r.Updates {
		r.Updates[i].Provider = wingetPeopleKind
	}
	if len(r.Updates) == 0 {
		return r, err
	}
	// When this cannot be read no program is known to be an ordinary one,
	// and each waits for its person.
	args = []string{"list", "--upgrade-available", "--scope", "user", "--include-unknown", "--details", "--accept-source-agreements", "--disable-interactivity"}
	start = time.Now()
	out, why := a.Run(ctx, winget, args...)
	logCommand("", winget+" (as "+who.Name+")", args, start, why, "")
	r.Ordinary = wingetOrdinary(out)
	return r, err
}

// wingetHeading is the line "winget list --details" begins a program with:
// its name and, in brackets, its identifier.
var wingetHeading = regexp.MustCompile(`^(?:\(\d+/\d+\) )?\S.* \[([^\[\]\s]+)\]$`)

// wingetOrdinary reads from "winget list --details" which programs were
// put there by an installer of their own: the ones every copy of which has
// a local identifier that begins ARP, for Add or Remove Programs. A
// packaged application's begins MSIX.
func wingetOrdinary(out string) map[string]bool {
	ordinary, packaged := map[string]bool{}, map[string]bool{}
	id := ""
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r ")
		if m := wingetHeading.FindStringSubmatch(line); m != nil && !strings.Contains(line, ": ") {
			id = m[1]
			continue
		}
		if id == "" {
			continue
		}
		if strings.Contains(line, `: ARP\`) {
			ordinary[id] = true
		} else if strings.Contains(line, `: MSIX\`) {
			packaged[id] = true
		}
	}
	for id := range packaged {
		delete(ordinary, id)
	}
	return ordinary
}

func (p wingetPeopleProvider) Scan(ctx context.Context) ([]Update, error) {
	people, err := everybody()
	if err != nil {
		return nil, err
	}
	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		turn     = make(chan struct{}, 4) // a server can have many people
		present  = map[string]person{}    // who could be reached
		here     = map[string]bool{}      // who has an account that can be used
		failures []string
	)
	for _, who := range people {
		wg.Add(1)
		go func() {
			defer wg.Done()
			turn <- struct{}{}
			defer func() { <-turn }()
			read, err := readAs(ctx, who)
			mu.Lock()
			defer mu.Unlock()
			if errors.Is(err, errDisabled) {
				return
			}
			here[who.SID] = true
			if errors.Is(err, errAway) {
				return // what is kept of them says what waits
			}
			present[who.SID] = who
			if err != nil {
				failures = append(failures, who.Name+": "+err.Error())
			}
			if err == nil || len(read.Updates) > 0 {
				keepPerson(who.SID, read)
			}
		}()
	}
	wg.Wait()
	known := peopleKnown()
	for sid := range known {
		if !here[sid] {
			delete(known, sid) // the account is gone or disabled
		}
	}
	found := peopleUpdates(present, known)
	if len(failures) > 0 {
		return found, errors.New("what is installed for one person could not be asked about for everybody. " + strings.Join(failures, "; "))
	}
	return found, nil
}

// Apply installs each update for everybody who has it and can be reached.
func (p wingetPeopleProvider) Apply(ctx context.Context, updates []Update) error {
	people, err := everybody()
	if err != nil {
		return err
	}
	known := peopleKnown()
	var first error
	for _, u := range updates {
		done := 0
		for _, who := range people {
			has := known[who.SID]
			if !hasUpdate(has.Updates, u.Name) || !has.reached(who, u.Name) {
				continue
			}
			err := installAs(ctx, who, u.Name, has.Ordinary[u.Name])
			if errors.Is(err, errAway) || errors.Is(err, errDisabled) {
				continue
			}
			done++
			if err != nil && first == nil {
				first = fmt.Errorf("%s for %s: %w", u.Name, who.Name, err)
			}
		}
		if done == 0 && first == nil {
			first = fmt.Errorf("%s: nobody it is installed for could be reached", u.Name)
		}
	}
	return first
}

func hasUpdate(list []Update, name string) bool {
	for _, u := range list {
		if u.Name == name {
			return true
		}
	}
	return false
}

// installAs installs one update as one person, without administrative
// rights, and holds winget to an installer that needs none: for an ordinary
// program one that says it installs for a person, and for a packaged
// application a packaged one. Left to choose, winget took an installer for
// the whole machine, which waited without end for an administrator to
// agree to it, and in front of a person would have asked them.
func installAs(ctx context.Context, who person, id string, ordinary bool) error {
	a := asPerson{who}
	winget, err := wingetOf(a)
	if err != nil {
		return err
	}
	if winget == "" {
		return errors.New("winget is not there for this person")
	}
	args := []string{"upgrade", "--id", id, "--exact", "--silent",
		"--accept-package-agreements", "--accept-source-agreements", "--disable-interactivity"}
	if ordinary {
		args = append(args, "--scope", "user")
	} else {
		args = append(args, "--installer-type", "msix")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	start := time.Now()
	out, err := a.Run(ctx, winget, args...)
	logCommand("", winget+" (as "+who.Name+")", args, start, err, "")
	if err != nil {
		var end printedEnd
		end.Write([]byte(out))
		return &ranError{err, err.Error(), end.String()}
	}
	return nil
}
