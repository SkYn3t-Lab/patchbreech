// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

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

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// WingetPeopleProvider is what winget finds installed for one person, and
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
// has its files installed for the machine at once, and the account is moved
// to them there and then, or while its person signs in
// (winget_packaged.go).
type WingetPeopleProvider struct {
	// proxy, when set, is the gateway winget is asked to go through.
	proxy string
}

// personWinget runs one person's own winget, whichever is asked for, so
// that what is known of winget for the machine serves for a person too:
// whether it takes the gateway, and how it is told.
type personWinget struct {
	as   AsPerson
	path string
}

func (w personWinget) Run(ctx context.Context, _ string, args ...string) (string, error) {
	start := time.Now()
	out, err := w.as.Run(ctx, w.path, args...)
	hostos.LogCommand("", w.path+" (as "+w.as.Who.Name+")", args, start, err, "")
	return out, err
}

const wingetPeopleKind = "winget-user"

func (WingetPeopleProvider) Name() string { return wingetPeopleKind }

// Present: only the system account can act as somebody else, so an agent
// that runs as anybody else does not have this kind.
func (WingetPeopleProvider) Present(context.Context) bool {
	return runtime.GOOS == "windows" && RunsAsSystem()
}

// errAway is what stands in the way of running something as somebody whose
// account is not the machine's own, when they are not signed in and their
// domain did not log them on either.
var errAway = errors.New("not signed in, and could not be logged on without a password")

// errDisabled is Windows saying that an account may not be used at all.
const errDisabled = syscall.Errno(1331) // ERROR_ACCOUNT_DISABLED

// wingetOf finds a person's own winget: Windows puts it in their folders
// when it registers winget for them. Empty when it has not.
func wingetOf(a AsPerson) (string, error) {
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

// personSoftware prints what the account it runs as has installed for itself,
// in the lines parseInventory reads. An account that never installed anything
// has no such list.
const personSoftware = `[Console]::OutputEncoding = [Text.Encoding]::UTF8
$list = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall'
if (Test-Path $list) {
  Get-ItemProperty "$list\*" | Where-Object { $_.DisplayName -and -not $_.SystemComponent } |
    ForEach-Object { 'pkg' + [char]9 + 'windows' + [char]9 + ($_.DisplayName -replace '\s+', ' ') + [char]9 + $_.DisplayVersion }
}`

// withoutWinget is what is known of a person Windows has set no winget up
// for, which it does as they sign in: the programs of their own part of the
// registry, which no source can speak for, and the updates found while
// they had one.
func withoutWinget(who person, before personRead, out string) personRead {
	before.Name = who.Name
	_, before.Programs = parseInventory(out)
	for i := range before.Programs {
		before.Programs[i].NoSource = true
	}
	return before
}

// awayWinget is held while winget runs as somebody who is signed out. All
// of them are in the one session services have, and winget is a packaged
// application: while one person's ran there, Windows 11 refused to start
// another person's, "Access is denied", and started it once the first had
// ended. Somebody who is signed in has a session of their own.
var awayWinget sync.Mutex

// readAs asks winget as one person what is pending for them alone.
func (p WingetPeopleProvider) readAs(ctx context.Context, who person) (personRead, error) {
	a := AsPerson{Who: who}
	winget, err := wingetOf(a)
	if err != nil {
		return personRead{Name: who.Name}, err
	}
	if winget == "" {
		out, err := a.Run(ctx, system32Path("WindowsPowerShell", "v1.0", "powershell.exe"), "-NoProfile", "-NonInteractive", "-Command", personSoftware)
		return withoutWinget(who, peopleKnown()[who.SID].personRead, out), err
	}
	if !who.SignedIn {
		awayWinget.Lock()
		defer awayWinget.Unlock()
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	w := WingetProvider{personWinget{a, winget}, p.proxy}
	out, err := w.winget(ctx, "upgrade", "--scope", "user", "--include-unknown", "--accept-source-agreements", "--disable-interactivity")
	r := personRead{Name: who.Name, Ordinary: map[string]bool{}}
	r.Updates, err = wingetAnswer(out, err)
	for i := range r.Updates {
		r.Updates[i].Provider = wingetPeopleKind
	}
	out, _ = w.winget(ctx, "list", "--scope", "user", "--details", "--accept-source-agreements", "--disable-interactivity")
	r.Programs, r.Ordinary, r.Family = wingetSorts(out)
	return r, err
}

// wingetHeading is the line "winget list --details" begins a program with:
// its name and, in brackets, its identifier. One it matched to no source
// has an identifier of winget's making, which can hold blanks.
var wingetHeading = regexp.MustCompile(`^(\(\d+/\d+\) )?(\S.*) \[((?:ARP|MSIX)\\.+|[^\[\]\s]+)\]$`)

// wingetSorts reads from "winget list --details" which programs were put
// there by an installer of their own: the ones every copy of which has a
// local identifier that begins ARP, for Add or Remove Programs. A packaged
// application's begins MSIX, and the family of packages it is of is said.
// The ordinary ones are listed too, each marked when winget matched it to
// no source: its identifier is then the local one.
func wingetSorts(out string) (programs []model.Package, ordinary map[string]bool, family map[string]string) {
	ordinary, family = map[string]bool{}, map[string]string{}
	packaged := map[string]bool{}
	id, name, version := "", "", ""
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r ")
		// The first line stands behind what is left of the spinner winget
		// draws, which goes back to the line's start for each picture.
		line = strings.TrimLeft(line[strings.LastIndexAny(line, "\r\b")+1:], " ")
		// A name can hold a colon; without a number before it such a line
		// can as well be one of a program's properties.
		if m := wingetHeading.FindStringSubmatch(line); m != nil && (m[1] != "" || !strings.Contains(line, ": ")) {
			name, id, version = m[2], m[3], ""
			if strings.HasPrefix(id, `ARP\`) {
				programs = append(programs, model.Package{Kind: "windows", Name: name, NoSource: true})
			}
			continue
		}
		if id == "" {
			continue
		}
		if v, ok := strings.CutPrefix(line, "Version: "); ok && version == "" && v != "Unknown" {
			version = v
			if n := len(programs); n > 0 && programs[n-1].Name == name && programs[n-1].NoSource {
				programs[n-1].Version = version
			}
		}
		if _, f, ok := strings.Cut(line, "Package Family Name: "); ok {
			family[id] = strings.TrimSpace(f)
		}
		if strings.Contains(line, `: ARP\`) {
			ordinary[id] = true
			programs = append(programs, model.Package{Kind: "windows", Name: name, Version: version, ID: id})
		} else if strings.Contains(line, `: MSIX\`) {
			packaged[id] = true
		}
	}
	for id := range packaged {
		delete(ordinary, id)
	}
	return programs, ordinary, family
}

func (p WingetPeopleProvider) Scan(ctx context.Context) ([]model.Update, error) {
	people, err := Everybody()
	if err != nil {
		return nil, err
	}
	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		turn     = make(chan struct{}, 4) // a server can have many people
		here     = map[string]bool{}      // who has an account that can be used
		failures []string
	)
	for _, who := range people {
		wg.Add(1)
		go func() {
			defer wg.Done()
			turn <- struct{}{}
			defer func() { <-turn }()
			read, err := p.readAs(ctx, who)
			mu.Lock()
			defer mu.Unlock()
			if errors.Is(err, errDisabled) {
				return
			}
			here[who.SID] = true
			if errors.Is(err, errAway) {
				return // what is kept of them says what waits
			}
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
	found := peopleUpdates(known, heldNow())
	if len(failures) > 0 {
		return found, errors.New("what is installed for one person could not be asked about for everybody. " + strings.Join(failures, "; "))
	}
	return found, nil
}

// Apply installs each update for everybody who has it.
func (p WingetPeopleProvider) Apply(ctx context.Context, updates []model.Update) error {
	people, err := Everybody()
	if err != nil {
		return err
	}
	known, held := peopleKnown(), heldNow()
	var first error
	for _, u := range updates {
		done := 0
		staged := map[string]error{} // the files of each family, installed once
		for _, who := range people {
			has := known[who.SID]
			if held[heldKey(who.SID, u.Name)].Target == u.Target || !hasUpdate(has.Updates, u.Name) {
				continue
			}
			ordinary, family := has.Ordinary[u.Name], has.Family[u.Name]
			var err error
			if ordinary {
				err = p.installAs(ctx, who, u.Name)
			} else {
				if _, tried := staged[family]; !tried {
					staged[family] = p.stageForMachine(ctx, u.Name, family)
				}
				if err = staged[family]; err == nil {
					err = errAway
					if who.SignedIn {
						err = registerAs(ctx, who, family)
					}
				}
			}
			if errors.Is(err, errDisabled) {
				continue
			}
			done++
			if errors.Is(err, errAway) {
				holdUpdate(heldUpdate{SID: who.SID, Who: who.Name, Name: u.Name, Target: u.Target, Ordinary: ordinary, Family: family})
				if ordinary {
					logs.Logf("info", "An update is held until the person it is for signs in, and is installed then", "update", u.Name, "version", u.Target, "who", who.Name)
				} else {
					logs.Logf("info", "Installed the files of a packaged application; the account moves to them as its person signs in", "update", u.Name, "version", u.Target, "who", who.Name)
				}
				continue
			}
			if err != nil && first == nil {
				first = fmt.Errorf("%s for %s: %w", u.Name, who.Name, err)
			}
		}
		if done == 0 && first == nil {
			first = fmt.Errorf("%s: nobody it is installed for has an account that can be used", u.Name)
		}
	}
	return first
}

func hasUpdate(list []model.Update, name string) bool {
	for _, u := range list {
		if u.Name == name {
			return true
		}
	}
	return false
}

// installAs installs an update of an ordinary program as one person,
// without administrative rights, and holds winget to an installer that
// needs none, one that says it installs for a person. Left to choose, winget took an installer for
// the whole machine, which waited without end for an administrator to
// agree to it, and in front of a person would have asked them.
func (p WingetPeopleProvider) installAs(ctx context.Context, who person, id string) error {
	a := AsPerson{Who: who}
	winget, err := wingetOf(a)
	if err != nil {
		return err
	}
	if winget == "" {
		return errors.New("winget is not there for this person")
	}
	args := []string{"upgrade", "--id", id, "--exact", "--silent", "--scope", "user",
		"--accept-package-agreements", "--accept-source-agreements", "--disable-interactivity"}
	if !who.SignedIn {
		awayWinget.Lock()
		defer awayWinget.Unlock()
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	out, err := WingetProvider{personWinget{a, winget}, p.proxy}.winget(ctx, args...)
	if err != nil {
		var end hostos.PrintedEnd
		end.Write([]byte(out))
		return &hostos.RanError{Err: err, How: err.Error(), Printed: end.String()}
	}
	return nil
}
