// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

// Programs of the Microsoft Store.
//
// What is installed Windows says, and what is newer the Store's public
// catalog, which names every version of a package with the Windows it needs.
// They are installed by the Store itself: the management interface of
// Windows has one method for that, UpdateScanMethod of the class below, which
// has the Store look for updates and install them. It works for the system
// account and needs nobody signed in.
//
// The method takes no names. So the Store installs everything it has, or
// nothing when a job leaves a program out.
//
// The catalog also names versions the Store does not give to every machine,
// because of its hardware or in the order they are handed out. The Store has
// the last word: a version it did not install when it was asked is not
// listed for this machine again, and the next one is.

// storeKind is what this kind of update is called, as winget calls the Store.
const storeKind = "msstore"

const (
	storeCatalog = "https://displaycatalog.mp.microsoft.com"
	storeAnswers = 20 * time.Hour // how long an answer of the catalog stands
)

type storeProvider struct {
	x       Executor
	proxy   string
	catalog string
	kept    *storeKept
}

func (storeProvider) Name() string { return storeKind }

func (p storeProvider) Present(context.Context) bool {
	if runtime.GOOS != "windows" {
		return false
	}
	at, _ := filepath.Glob(filepath.Join(os.Getenv("ProgramFiles"), "WindowsApps", "Microsoft.WindowsStore_*"))
	return len(at) > 0
}

// storeScript lists what of the Store is installed, one line for each. Given
// programs and the versions they shall have, it has the Store update first,
// and waits until all are there or for three minutes nothing has changed.
const storeScript = `param([string]$Want)
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$t = [char]9
function Installed {
  foreach ($kind in 'Bundle', 'Main') {
    Get-AppxPackage -AllUsers -PackageTypeFilter $kind | Where-Object SignatureKind -eq 'Store' |
      ForEach-Object { "package$t$($_.PackageFamilyName)$t$($_.Version)$t$kind$t$($_.Architecture)" }
  }
}
if ($Want) {
  $wanted = $Want -split ',' | ForEach-Object { , ($_ -split '=') }
  $class = @{ Namespace = 'root/cimv2/mdm/dmmap'; ClassName = 'MDM_EnterpriseModernAppManagement_AppManagement01' }
  $said = Get-CimInstance @class | Invoke-CimMethod -MethodName UpdateScanMethod
  if ($said.ReturnValue -ne 0) { throw "UpdateScanMethod returned $($said.ReturnValue)" }
  $was = ''
  $quiet = $end = Get-Date
  while (((Get-Date) - $quiet).TotalMinutes -lt 3 -and ((Get-Date) - $end).TotalMinutes -lt 30) {
    Start-Sleep -Seconds 5
    $now = @(Installed)
    if (($now -join '|') -ne $was) { $was = $now -join '|'; $quiet = Get-Date }
    $missing = @($wanted | Where-Object { $w = $_; -not ($now | Where-Object { $f = $_ -split $t; $f[1] -eq $w[0] -and [version]$f[2] -ge [version]$w[1] }) })
    if (-not $missing.Count) { break }
  }
  $last = (Get-CimInstance @class).LastScanError
  if ($last) { "error$t$('0x{0:x8}' -f $last)" }
}
"windows$t$([Environment]::OSVersion.Version)"
Installed
`

// storePackage is one program of the Store on this machine.
type storePackage struct {
	family, version string
	arch            string // nothing for a bundle, which is for all of them
}

// parseStore reads what storeScript prints. A program that came in a bundle
// is known by the version of that, which is not always its own.
func parseStore(out string) (windows string, all []storePackage, scanError string) {
	at := map[string]int{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimRight(line, "\r"), "\t")
		switch {
		case f[0] == "windows" && len(f) == 2:
			windows = f[1]
		case f[0] == "error" && len(f) == 2:
			scanError = f[1]
		case f[0] == "package" && len(f) == 5 && familyShape.MatchString(f[1]):
			p := storePackage{f[1], f[2], strings.ToLower(f[4])}
			if f[3] == "Bundle" {
				p.arch = ""
			}
			i, there := at[p.family]
			switch {
			case !there:
				at[p.family] = len(all)
				all = append(all, p)
			case all[i].arch == p.arch && debCompare(all[i].version, p.version) < 0:
				all[i] = p
			}
		}
	}
	return windows, all, scanError
}

// storeAnswer is what the catalog has of one program.
type storeAnswer struct {
	At       time.Time      `json:"at"`
	Packages []storeOffered `json:"packages"`
}

type storeOffered struct {
	Version string `json:"version"`
	Arch    string `json:"arch,omitempty"` // nothing for a bundle
	Windows string `json:"windows"`        // the oldest it runs on
}

// storeKept is the file beside the agent's identity with the answers of the
// catalog and the versions the Store would not install here.
type storeKept struct {
	mu   sync.Mutex
	file string
}

type storeNotes struct {
	Answers map[string]storeAnswer `json:"answers"`
	Refused map[string]string      `json:"refused"` // by family, the version
}

var storeSeen = &storeKept{}

func (k *storeKept) read() storeNotes {
	n := storeNotes{map[string]storeAnswer{}, map[string]string{}}
	if b, err := os.ReadFile(k.file); err == nil {
		json.Unmarshal(b, &n)
	}
	return n
}

func (k *storeKept) write(n storeNotes) {
	if k.file == "" {
		return
	}
	if err := writeJSON(k.file, n); err != nil {
		logf("warn", "What the Store's catalog answered could not be written down", "why", err)
	}
}

// offered asks the catalog for the versions of one program.
func (p storeProvider) offered(ctx context.Context, family string) ([]storeOffered, error) {
	q := url.Values{"alternateId": {"PackageFamilyName"}, "value": {family}, "market": {"US"}, "languages": {"en-US"}, "fieldsTemplate": {"InstallAgent"}}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	resp, err := releaseProvider{proxy: p.proxy}.get(ctx, p.catalog+"/v7.0/products/lookup?"+q.Encode())
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var said struct {
		Products []struct {
			DisplaySkuAvailabilities []struct {
				Sku struct {
					Properties struct {
						Packages []struct {
							PackageFullName      string
							PlatformDependencies []struct {
								PlatformName string
								MinVersion   uint64
							}
						}
					}
				}
			}
		}
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(&said); err != nil {
		return nil, err
	}
	var all []storeOffered
	for _, product := range said.Products {
		for _, sku := range product.DisplaySkuAvailabilities {
			for _, k := range sku.Sku.Properties.Packages {
				// Name_Version_Architecture_Resource_Publisher, with ~ for the
				// resource of a bundle.
				f := strings.Split(k.PackageFullName, "_")
				if len(f) != 5 || f[0]+"_"+f[4] != family {
					continue
				}
				for _, on := range k.PlatformDependencies {
					if on.PlatformName != "Windows.Desktop" && on.PlatformName != "Windows.Universal" {
						continue
					}
					v := on.MinVersion
					o := storeOffered{f[1], strings.ToLower(f[2]), fmt.Sprintf("%d.%d.%d.%d", v>>48, v>>32&0xffff, v>>16&0xffff, v&0xffff)}
					if f[3] == "~" {
						o.Arch = ""
					}
					if !slices.Contains(all, o) {
						all = append(all, o)
					}
				}
			}
		}
	}
	return all, nil
}

// newestOffered is the newest version of these that runs on this Windows
// and comes in the same way as the one that is here.
func newestOffered(have storePackage, windows string, all []storeOffered) string {
	best := ""
	for _, o := range all {
		if o.Arch == have.arch && debCompare(o.Windows, windows) <= 0 && (best == "" || debCompare(best, o.Version) < 0) {
			best = o.Version
		}
	}
	return best
}

// pending lists what the catalog has newer, by family.
func (p storeProvider) pending(ctx context.Context) (map[string]Update, error) {
	out, err := powershell(ctx, p.x, storeScript)
	if err != nil {
		return nil, err
	}
	windows, all, _ := parseStore(out)
	if windows == "" {
		return nil, errors.New("Windows did not say what is installed from the Store")
	}
	p.kept.mu.Lock()
	defer p.kept.mu.Unlock()
	notes := p.kept.read()
	var missing []string
	for _, one := range all {
		if a, is := notes.Answers[one.family]; !is || time.Since(a.At) >= storeAnswers {
			missing = append(missing, one.family)
		}
	}
	var mu sync.Mutex
	err = atOnce(missing, func(family string) error {
		has, err := p.offered(ctx, family)
		if err != nil {
			return fmt.Errorf("the Store's catalog could not be asked: %w", err)
		}
		mu.Lock()
		defer mu.Unlock()
		notes.Answers[family] = storeAnswer{time.Now().UTC(), has}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for family := range notes.Answers {
		if !slices.ContainsFunc(all, func(one storePackage) bool { return one.family == family }) {
			delete(notes.Answers, family)
			delete(notes.Refused, family)
		}
	}
	p.kept.write(notes)
	found := map[string]Update{}
	for _, one := range all {
		newest := newestOffered(one, windows, notes.Answers[one.family].Packages)
		if newest == "" || debCompare(one.version, newest) >= 0 || notes.Refused[one.family] == newest {
			continue
		}
		name, _, _ := strings.Cut(one.family, "_")
		found[one.family] = Update{Provider: storeKind, Name: name, Current: one.version, Target: newest}
	}
	return found, nil
}

func (p storeProvider) Scan(ctx context.Context) ([]Update, error) {
	found, err := p.pending(ctx)
	var out []Update
	for _, u := range found {
		out = append(out, u)
	}
	slices.SortFunc(out, func(a, b Update) int { return strings.Compare(a.Name, b.Name) })
	return out, err
}

// storeRefuses is said of a version the catalog has and the Store does not
// give this machine.
const storeRefuses = "The Store has this version and does not give it to this machine. It is no longer listed."

// Apply has the Store install what it has, and holds what is there
// afterward against what was wanted. What was not installed is named: it is
// no longer listed either, and must not be taken for installed.
func (p storeProvider) Apply(ctx context.Context, updates []Update) error {
	found, err := p.pending(ctx)
	if err != nil {
		return err
	}
	not := notInstalled{}
	var want, left []string
	for family, u := range found {
		if slices.ContainsFunc(updates, func(o Update) bool { return o.Name == u.Name }) {
			want = append(want, family+"="+u.Target)
		} else {
			left = append(left, u.Name)
		}
	}
	p.kept.mu.Lock()
	refused := p.kept.read().Refused
	p.kept.mu.Unlock()
	for _, o := range updates { // by an attempt before this one
		for family, version := range refused {
			if name, _, _ := strings.Cut(family, "_"); name == o.Name && version == o.Target {
				not[o.Name] = storeRefuses
			}
		}
	}
	slices.Sort(want)
	slices.Sort(left)
	if len(want) > 0 && len(left) > 0 {
		return fmt.Errorf("nothing was installed: the Store installs all it has or nothing, and this job leaves out %s", clipWords(strings.Join(left, ", "), 300))
	}
	if len(want) > 0 {
		out, err := powershell(joined(ctx), p.x, storeScript, "-Want", strings.Join(want, ","))
		if err != nil {
			return err
		}
		_, now, scanError := parseStore(out)
		p.kept.mu.Lock()
		defer p.kept.mu.Unlock()
		notes := p.kept.read()
		for _, one := range now {
			u, is := found[one.family]
			if !is || debCompare(one.version, u.Target) >= 0 {
				continue
			}
			// An error says nothing of whether this machine is given it.
			if scanError != "" {
				not[u.Name] = "The Store ended with error " + scanError + "."
				continue
			}
			not[u.Name] = storeRefuses
			notes.Refused[one.family] = u.Target
		}
		p.kept.write(notes)
	}
	if len(not) > 0 {
		return not
	}
	return nil
}
