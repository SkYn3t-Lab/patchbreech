// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

const scoopKind = "scoop"

// scoopRead begins the key under which what was read of a person's Scoop is
// kept, beside what winget said of them.
const scoopRead = "scoop/"

// scoopProvider is Scoop, which installs into a person's own folder
// (%USERPROFILE%\scoop, or what SCOOP says). Its program is therefore only
// ever run as that person, never with the system account's rights, the way
// winget is for what is installed for one person (winget_people.go).
//
// Apps installed for everybody (%ProgramData%\scoop) are listed and not
// updated: Scoop has no program of its own for the machine, so updating them
// would mean running a person's files with administrative rights.
type scoopProvider struct{}

// SoftwareLister is a kind of update that knows of installed software that
// the machine's own lists do not have.
type SoftwareLister interface {
	Software(ctx context.Context) []model.Package
}

func (scoopProvider) Name() string { return scoopKind }

// scoopRoot is a person's Scoop folder, and nothing when they have none. A
// folder that is not on a drive of the machine is not looked at: asking a
// share whether a file is there would sign the system account in to it.
func scoopRoot(a AsPerson) (string, error) {
	root, err := a.folderOf("SCOOP")
	if err != nil {
		home, herr := a.folderOf("USERPROFILE")
		if herr != nil {
			return "", herr
		}
		root = filepath.Join(home, "scoop")
	}
	if len(root) < 3 || root[1:3] != `:\` {
		return "", nil
	}
	if _, err := os.Lstat(filepath.Join(root, "shims", "scoop.ps1")); err != nil {
		return "", nil
	}
	return root, nil
}

// Present: only the system account can act as somebody else, and there is
// nothing to do unless somebody has Scoop, or had when last read.
func (scoopProvider) Present(context.Context) bool {
	if runtime.GOOS != "windows" || !RunsAsSystem() {
		return false
	}
	if len(scoopKnown()) > 0 {
		return true
	}
	people, err := Everybody()
	if err != nil {
		return false
	}
	return slices.ContainsFunc(people, func(who person) bool {
		root, _ := scoopRoot(AsPerson{Who: who})
		return root != ""
	})
}

// scoop runs a person's own Scoop as that person.
func scoop(ctx context.Context, a AsPerson, root string, limit time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	words := []string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", filepath.Join(root, "shims", "scoop.ps1")}
	out, err := a.Run(ctx, system32Path("WindowsPowerShell", "v1.0", "powershell.exe"), append(words, args...)...)
	if err != nil && ctx.Err() == nil {
		err = scoopFailed(out, err)
	}
	return out, err
}

// scoopFailed is why Scoop failed, in its own words when it left any: what it
// prints last names the remedy, such as the Git it needs to refresh its lists.
func scoopFailed(out string, err error) error {
	if said := lastLine(out); said != "" {
		return errors.New(text.Clip(said, 300))
	}
	return err
}

// scoopList prints a line for each app of "scoop export", which Scoop
// documents as JSON: its name, its version, the version in the manifest of
// the bucket it came from (the field "version" of Scoop's page on app
// manifests), and the Info words "Global install" and "Held package" of
// Scoop's list command. It takes no value from outside and runs as the
// person whose Scoop it reads.
const scoopList = `$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [Text.Encoding]::UTF8
$root = if ($env:SCOOP) { $env:SCOOP } else { Join-Path $env:USERPROFILE 'scoop' }
$apps = (((& (Join-Path $root 'shims\scoop.ps1') export) | Out-String) | ConvertFrom-Json).apps
foreach ($a in $apps) {
  $latest = ''
  if ($a.Source -match '^[A-Za-z0-9._-]+$' -and $a.Name -match '^[A-Za-z0-9._+-]+$') {
    foreach ($f in "buckets\$($a.Source)\bucket\$($a.Name).json", "buckets\$($a.Source)\$($a.Name).json") {
      $path = Join-Path $root $f
      if (-not $latest -and (Test-Path -LiteralPath $path)) { $latest = (Get-Content -LiteralPath $path -Raw -Encoding UTF8 | ConvertFrom-Json).version }
    }
  }
  'app', $a.Name, $a.Version, $latest, $a.Info -join [char]9
}`

var scoopName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,100}$`)

const (
	scoopHeld   = "held in Scoop; \"scoop unhold\" releases it"
	scoopGlobal = "installed for everybody with Scoop, which patchbreech does not update because it would have to run one person's Scoop with administrative rights; in an administrator's PowerShell: scoop update NAME -g"
)

// parseScoop reads what scoopList printed into the updates and the apps of
// one person. An app for everybody is named so that it is never taken for
// the person's own of the same name.
func parseScoop(who, out string) (r personRead) {
	r.Name = who
	if len(out) > 1<<20 {
		out = out[:1<<20]
	}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimRight(line, "\r "), "\t")
		if len(f) < 4 || f[0] != "app" || !scoopName.MatchString(f[1]) {
			continue
		}
		name, current, latest, info := f[1], f[2], f[3], ""
		if len(f) > 4 {
			info = f[4]
		}
		global := strings.Contains(info, "Global install")
		app := model.Package{Kind: scoopKind, Name: name, Version: text.Clip(current, 100)}
		if global {
			app.ID = "global"
		}
		r.Programs = append(r.Programs, app)
		if latest == "" || latest == "nightly" || latest == current || len(latest) > 100 {
			continue
		}
		if was, ok := model.NumbersOf(current); ok {
			if is, ok := model.NumbersOf(latest); ok && model.CompareNumbers(was, is) > 0 {
				continue
			}
		}
		u := model.Update{Provider: scoopKind, Name: name, Current: current, Target: latest}
		switch {
		case global:
			u.Name, u.Blocked = name+" (for everybody)", text.ClipWords(strings.Replace(scoopGlobal, "NAME", name, 1), BlockedMost)
		case strings.Contains(info, "Held package"):
			u.Blocked = scoopHeld
		}
		r.Updates = append(r.Updates, u)
	}
	return r
}

// scoopKnown is what was last read of each person's Scoop, by account.
func scoopKnown() map[string]personAt {
	PeopleRead.mu.Lock()
	defer PeopleRead.mu.Unlock()
	out := map[string]personAt{}
	for key, item := range PeopleRead.what {
		var r personRead
		sid, ok := strings.CutPrefix(key, scoopRead)
		if ok && time.Since(item.at) <= PeopleKept && json.Unmarshal([]byte(item.value), &r) == nil {
			out[sid] = personAt{r, item.at}
		}
	}
	return out
}

// eachScoop does something as each person who has Scoop. Somebody who cannot
// be acted as now is left as they were last read.
func eachScoop(do func(who person, a AsPerson, root string) error) error {
	people, err := Everybody()
	if err != nil {
		return err
	}
	var failures []string
	here := map[string]bool{}
	for _, who := range people {
		a := AsPerson{Who: who}
		root, err := scoopRoot(a)
		if errors.Is(err, errAway) {
			here[who.SID] = true
			continue
		}
		if err == nil && root != "" {
			here[who.SID] = true
			err = do(who, a, root)
		}
		if err != nil && !errors.Is(err, errDisabled) && !errors.Is(err, errAway) {
			failures = append(failures, who.Name+": "+err.Error())
		}
	}
	for sid := range scoopKnown() {
		if !here[sid] {
			PeopleRead.drop(scoopRead + sid) // the account, or their Scoop, is gone
		}
	}
	if len(failures) > 0 {
		return errors.New("Scoop could not be asked for everybody who has it. " + strings.Join(failures, "; "))
	}
	return nil
}

// Refresh has each person's Scoop bring itself and its buckets up to date
// ("scoop update"), which changes no app.
func (scoopProvider) Refresh(ctx context.Context) error {
	return eachScoop(func(_ person, a AsPerson, root string) error {
		_, err := scoop(ctx, a, root, 10*time.Minute, "update")
		return err
	})
}

func (scoopProvider) Scan(ctx context.Context) ([]model.Update, error) {
	err := eachScoop(func(who person, a AsPerson, _ string) error {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		out, err := a.Run(ctx, system32Path("WindowsPowerShell", "v1.0", "powershell.exe"), "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", scoopList)
		if err != nil {
			return err
		}
		keepPerson(scoopRead+who.SID, parseScoop(who.Name, out))
		return nil
	})
	return peopleUpdates(scoopKnown(), scoopHeldFor(heldNow())), err
}

// scoopHeldFor is what of the held updates is Scoop's, keyed as
// peopleUpdates looks them up.
func scoopHeldFor(held map[string]heldUpdate) map[string]heldUpdate {
	out := map[string]heldUpdate{}
	for _, h := range held {
		if h.Scoop {
			out[heldKey(h.SID, h.Name)] = h
		}
	}
	return out
}

// Software lists each person's apps with whose they are, and the apps for
// everybody once.
func (scoopProvider) Software(context.Context) []model.Package {
	var out []model.Package
	seen := map[string]bool{}
	for _, p := range scoopKnown() {
		for _, one := range p.Programs {
			if one.ID == "global" {
				one.ID = ""
			} else {
				one.Name = text.Clip(one.Name+" (installed for "+p.Name+")", 255)
			}
			if !seen[one.Name] {
				seen[one.Name] = true
				out = append(out, one)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// installAs updates one app of one person, as that person.
func (scoopProvider) installAs(ctx context.Context, who person, name string) error {
	if !scoopName.MatchString(name) || name == "scoop" {
		return fmt.Errorf("%q does not name an app of Scoop", name)
	}
	a := AsPerson{Who: who}
	root, err := scoopRoot(a)
	if err != nil {
		return err
	}
	if root == "" {
		return errors.New("Scoop is no longer there for this person")
	}
	_, err = scoop(Joined(ctx), a, root, time.Hour, "update", name)
	return err
}

// Apply updates each app for everybody who has it. Scoop can end well
// without having updated, when the app is running for one, so the scan
// that follows is what says whether it did.
func (p scoopProvider) Apply(ctx context.Context, updates []model.Update) error {
	people, err := Everybody()
	if err != nil {
		return err
	}
	known := scoopKnown()
	var first error
	for _, u := range updates {
		done := 0
		for _, who := range people {
			i := slices.IndexFunc(known[who.SID].Updates, func(has model.Update) bool { return has.Name == u.Name && has.Blocked == "" })
			if i < 0 {
				continue
			}
			err := p.installAs(ctx, who, u.Name)
			if errors.Is(err, errDisabled) {
				continue
			}
			done++
			if errors.Is(err, errAway) {
				holdUpdate(heldUpdate{SID: who.SID, Who: who.Name, Name: u.Name, Target: u.Target, Ordinary: true, Scoop: true})
				logs.Logf("info", "An update is held until the person it is for signs in, and is installed then", "update", u.Name, "version", u.Target, "who", who.Name)
				continue
			}
			if err != nil && first == nil {
				first = fmt.Errorf("%s for %s: %w", u.Name, who.Name, err)
			}
		}
		if done == 0 && first == nil {
			first = fmt.Errorf("%s: nobody it can be updated for has an account that can be used", u.Name)
		}
	}
	return first
}
