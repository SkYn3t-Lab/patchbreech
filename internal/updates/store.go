// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// Programs of the Microsoft Store.
//
// What is installed Windows says, and what is newer the Store's public
// catalog, which names every version of a package with the Windows it needs
// and its rank among them. The rank is the order, and not the version: some
// programs went from versions such as 2019.22031 to 11.2610.
//
// They are installed by the Store itself, through the interface Windows has
// for it (AppInstallManager), each by the number the Store knows it by. It
// works for the system account and needs nobody signed in. A program the
// machine is provisioned with, which is most of them, is installed for
// everybody. One that only somebody has must not be given to everybody: the
// Store is asked for it as for one account. The system account cannot have
// one, so that ends in error 0x80073cf9, after the files of the new version
// were put on the machine, and the files are what this goes by. The account of
// each person who has the program then moves to them (people_held.go).
//
// An attempt that failed stays in the Store's queue, and the Store answers
// every later one for the same program with it: "Work already enqueued.
// Refusing to queue duplicate". So it is taken out before the next one, and at
// once when it brought nothing, because the Store tries it again by itself at
// a time of its own. One that put files here stays until then: the Store takes
// them away with it.
//
// Microsoft keeps this interface for its own programs and says so. winget
// installs what is in the Store through it as well.
//
// The catalog also names versions the Store does not give to every machine,
// because of its hardware or in the order they are handed out. The Store has
// the last word: a version it ended well without installing is not listed for
// this machine again, and the next one is.

// StoreKind is what this kind of update is called, as winget calls the Store.
const StoreKind = "msstore"

const (
	storeCatalog = "https://displaycatalog.mp.microsoft.com"
	storeAnswers = 20 * time.Hour // how long an answer of the catalog stands
)

type storeProvider struct {
	x       hostos.Executor
	proxy   string
	catalog string
	kept    *storeKept
}

func (storeProvider) Name() string { return StoreKind }

func (p storeProvider) Present(context.Context) bool {
	if runtime.GOOS != "windows" {
		return false
	}
	at, _ := filepath.Glob(filepath.Join(os.Getenv("ProgramFiles"), "WindowsApps", "Microsoft.WindowsStore_*"))
	return len(at) > 0
}

// storeScript lists what of the Store is installed, one line for each. Given
// programs with the numbers the Store knows them by, it has the Store install
// them first, says how each ended, and which accounts have which version.
const storeScript = `param([string]$Want)
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$t = [char]9
if ($Want) {
  Add-Type -AssemblyName System.Runtime.WindowsRuntime
  $null = [Windows.ApplicationModel.Store.Preview.InstallControl.AppInstallManager, Windows.ApplicationModel.Store.Preview, ContentType = WindowsRuntime]
  $null = [Windows.ApplicationModel.Store.Preview.InstallControl.AppInstallOptions, Windows.ApplicationModel.Store.Preview, ContentType = WindowsRuntime]
  $null = [Windows.ApplicationModel.Store.Preview.InstallControl.AppInstallItem, Windows.ApplicationModel.Store.Preview, ContentType = WindowsRuntime]
  $list = [System.Collections.Generic.IReadOnlyList[Windows.ApplicationModel.Store.Preview.InstallControl.AppInstallItem]]
  $wait = [System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object { $_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1 -and $_.GetParameters()[0].ParameterType.Name -match '^IAsyncOperation.1$' }
  $everybody = @(Get-AppxProvisionedPackage -Online | ForEach-Object DisplayName)
  $store = [Windows.ApplicationModel.Store.Preview.InstallControl.AppInstallManager]::new()
  function Forget([string]$id) {
    $left = @($store.AppInstallItems | Where-Object ProductId -eq $id)
    foreach ($item in $left) { try { $item.Cancel() } catch { } }
    for ($n = 0; $left.Count -and $n -lt 20 -and @($store.AppInstallItems | Where-Object ProductId -eq $id).Count; $n++) { Start-Sleep -Milliseconds 500 }
  }
  function Newest([string]$name) {
    Get-AppxPackage -AllUsers -Name $name | ForEach-Object { [version]$_.Version } | Sort-Object | Select-Object -Last 1
  }
  foreach ($one in $Want -split ',') {
    $family, $id, $all = $one -split '='
    $name = $family -replace '_[^_]*$', ''
    $how = [Windows.ApplicationModel.Store.Preview.InstallControl.AppInstallOptions]::new()
    $how.InstallForAllUsers = $all -or $everybody -contains $name
    $state = 'Error'; $code = 0; $why = ''
    Forget $id
    $was = Newest $name
    try {
      $task = $wait.MakeGenericMethod($list).Invoke($null, @($store.StartProductInstallAsync($id, '', 'patchbreech', '', $how)))
      if (-not $task.Wait(300000)) { throw 'The Store did not answer in five minutes.' }
      $state = 'Completed'
      $end = (Get-Date).AddMinutes(30)
      foreach ($item in $task.Result) {
        do {
          Start-Sleep -Seconds 1
          $now = $item.GetCurrentStatus()
        } while ("$($now.InstallState)" -notmatch '^(Completed|Error|Canceled|Paused.*)$' -and (Get-Date) -lt $end)
        if ("$($now.InstallState)" -ne 'Completed') {
          $state = "$($now.InstallState)"
          $why = "It was left at: $state."
          if ($now.ErrorCode) { $code = $now.ErrorCode.HResult; $why = $now.ErrorCode.Message }
        }
      }
    } catch {
      $e = $_.Exception
      while ($e.InnerException) { $e = $e.InnerException }
      $code = $e.HResult; $why = $e.Message
    }
    if ($state -ne 'Completed') {
      if (-not $how.InstallForAllUsers -and (Newest $name) -gt $was) { $state = 'Files' } else { Forget $id }
    }
    "ended$t$family$t$state$t$('0x{0:x8}' -f $code)$t$($why -replace '\s+', ' ')"
    Get-AppxPackage -AllUsers -Name $name | ForEach-Object {
      $v = $_.Version
      $_.PackageUserInformation | Where-Object InstallState -eq 'Installed' | ForEach-Object { "account$t$family$t$v$t$($_.UserSecurityId.Sid)$t$($_.UserSecurityId.Username)" }
      "files$t$family$t$v"
    }
  }
}
"windows$t$([Environment]::OSVersion.Version)"
foreach ($kind in 'Bundle', 'Main') {
  Get-AppxPackage -AllUsers -PackageTypeFilter $kind | Where-Object SignatureKind -eq 'Store' |
    ForEach-Object { "package$t$($_.PackageFamilyName)$t$($_.Version)$t$kind$t$($_.Architecture)" }
}
`

// storePackage is one program of the Store on this machine.
type storePackage struct {
	family, version string
	arch            string // nothing for a bundle, which is for all of them
}

// storeEnded is how the Store ended with one program: "Completed", "Files" when
// it put the files of one here that only somebody has, or something else.
type storeEnded struct {
	state, code, why string
	files            string // the newest version whose files are here
	accounts         []storeAccount
}

// storeAccount is somebody who has the program, and in which version.
type storeAccount struct{ version, sid, name string }

// parseStore reads what storeScript prints. A program that came in a bundle
// is known by the version of that, which is not always its own.
func parseStore(out string) (windows string, all []storePackage, ended map[string]*storeEnded) {
	at := map[string]int{}
	ended = map[string]*storeEnded{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimRight(line, "\r"), "\t")
		switch {
		case f[0] == "windows" && len(f) == 2:
			windows = f[1]
		case f[0] == "ended" && len(f) == 5:
			ended[f[1]] = &storeEnded{state: f[2], code: f[3], why: strings.TrimSpace(f[4])}
		case f[0] == "files" && len(f) == 3 && ended[f[1]] != nil:
			if e := ended[f[1]]; e.files == "" || debCompare(e.files, f[2]) < 0 {
				e.files = f[2]
			}
		case f[0] == "account" && len(f) == 5 && ended[f[1]] != nil && strings.HasPrefix(f[3], "S-1-"):
			ended[f[1]].accounts = append(ended[f[1]].accounts, storeAccount{f[2], f[3], f[4]})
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
	return windows, all, ended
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
	Rank    int    `json:"rank"`           // its place among the versions
	Product string `json:"product"`        // what the Store calls the program
}

// storeKept is the file beside the agent's identity with the answers of the
// catalog and the versions the Store would not install here.
type storeKept struct {
	mu   sync.Mutex
	File string
}

type storeNotes struct {
	Answers map[string]storeAnswer `json:"answers"`
	Refused map[string]string      `json:"refused"` // by family, the version
	// Removed are the applications that were taken off here (store_apps.go).
	Removed map[string]storeRemoved `json:"removed,omitempty"`
}

var StoreSeen = &storeKept{}

func (k *storeKept) Read() storeNotes {
	n := storeNotes{Answers: map[string]storeAnswer{}, Refused: map[string]string{}}
	if b, err := os.ReadFile(k.File); err == nil {
		json.Unmarshal(b, &n)
	}
	return n
}

func (k *storeKept) Write(n storeNotes) {
	if k.File == "" {
		return
	}
	if err := hostos.WriteJSON(k.File, n); err != nil {
		logs.Logf("warn", "What the Store's catalog answered could not be written down", "why", err)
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
			ProductId                string
			DisplaySkuAvailabilities []struct {
				Sku struct {
					Properties struct {
						Packages []struct {
							PackageFullName      string
							PackageRank          int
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
					o := storeOffered{f[1], strings.ToLower(f[2]), fmt.Sprintf("%d.%d.%d.%d", v>>48, v>>32&0xffff, v>>16&0xffff, v&0xffff), k.PackageRank, product.ProductId}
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

// newestOffered is the version of these the Store gives this Windows, when it
// is newer than the one that is here: the first by rank that comes in the same
// way. A version that is here and has no rank, such as one handed out before
// the catalog names it, is held against it by its number.
func newestOffered(have storePackage, windows string, all []storeOffered) (best storeOffered) {
	rank := -1
	for _, o := range all {
		if o.Arch != have.arch {
			continue
		}
		if o.Version == have.version {
			rank = max(rank, o.Rank)
		}
		if storeProduct.MatchString(o.Product) && debCompare(o.Windows, windows) <= 0 && (best.Version == "" || best.Rank < o.Rank) {
			best = o
		}
	}
	if best.Version == "" || rank >= best.Rank || rank < 0 && debCompare(have.version, best.Version) >= 0 {
		return storeOffered{}
	}
	return best
}

// storeProduct is what a number of the Store can be, since it goes into a
// command line.
var storeProduct = regexp.MustCompile(`^[A-Z0-9]{12}$`)

// storeNewer is an update of the Store with what is needed to install it.
type storeNewer struct {
	model.Update
	product string
}

// pending lists what the catalog has newer, by family.
func (p storeProvider) pending(ctx context.Context) (map[string]storeNewer, error) {
	out, err := hostos.Powershell(ctx, p.x, storeScript)
	if err != nil {
		return nil, err
	}
	windows, all, _ := parseStore(out)
	if windows == "" {
		return nil, errors.New("Windows did not say what is installed from the Store")
	}
	p.kept.mu.Lock()
	defer p.kept.mu.Unlock()
	notes := p.kept.Read()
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
	p.kept.Write(notes)
	found := map[string]storeNewer{}
	for _, one := range all {
		newest := newestOffered(one, windows, notes.Answers[one.family].Packages)
		if newest.Version == "" || notes.Refused[one.family] == newest.Version {
			continue
		}
		name, _, _ := strings.Cut(one.family, "_")
		found[one.family] = storeNewer{model.Update{Provider: StoreKind, Name: name, Current: one.version, Target: newest.Version}, newest.Product}
	}
	return found, nil
}

func (p storeProvider) Scan(ctx context.Context) ([]model.Update, error) {
	found, err := p.pending(ctx)
	var out []model.Update
	for _, u := range found {
		out = append(out, u.Update)
	}
	slices.SortFunc(out, func(a, b model.Update) int { return strings.Compare(a.Name, b.Name) })
	return out, err
}

// storeRefuses is said of a version the catalog has and the Store does not
// give this machine.
const storeRefuses = "The Store has this version and does not give it to this machine. It is no longer listed."

// Apply has the Store install each program, and holds what is there afterward
// against what was wanted. What was not installed is named: it may be no
// longer listed either, and must not be taken for installed.
func (p storeProvider) Apply(ctx context.Context, updates []model.Update) error {
	found, err := p.pending(ctx)
	if err != nil {
		return err
	}
	not := notInstalled{}
	p.kept.mu.Lock()
	refused := p.kept.Read().Refused
	p.kept.mu.Unlock()
	var want []string
	for _, o := range updates {
		for family, version := range refused { // by an attempt before this one
			if name, _, _ := strings.Cut(family, "_"); name == o.Name && version == o.Target {
				not[o.Name] = storeRefuses
			}
		}
		for family, u := range found {
			if u.Name == o.Name {
				want = append(want, family+"="+u.product)
			}
		}
	}
	if len(want) > 0 {
		slices.Sort(want)
		out, err := hostos.Powershell(Joined(ctx), p.x, storeScript, "-Want", strings.Join(want, ","))
		if err != nil {
			return err
		}
		_, now, ended := parseStore(out)
		p.kept.mu.Lock()
		defer p.kept.mu.Unlock()
		notes := p.kept.Read()
		for family, end := range ended {
			u := found[family]
			i := slices.IndexFunc(now, func(one storePackage) bool { return one.family == family })
			switch {
			case i < 0:
				not[u.Name] = strings.TrimSpace("It is not on the machine any more after the Store installed it. " + end.why)
			case end.state == "Files", end.state == "Completed" && now[i].version != u.Current:
				p.move(u.Update, family, end)
			case end.state == "Completed":
				not[u.Name] = storeRefuses
				notes.Refused[family] = u.Target
			default: // says nothing of whether this machine is given it
				not[u.Name] = strings.TrimSpace("The Store ended with error " + end.code + ". " + end.why)
			}
		}
		p.kept.Write(notes)
	}
	if len(not) > 0 {
		return not
	}
	return nil
}

// move has the accounts that still have an older version of a program go to
// the one whose files are here now: at once when their person is signed in,
// and else as they sign in. Windows does the same for a program it is
// provisioned with, and finds it done.
func (p storeProvider) move(u model.Update, family string, end *storeEnded) {
	for _, who := range end.accounts {
		if debCompare(who.version, end.files) < 0 && !slices.ContainsFunc(end.accounts, func(a storeAccount) bool { return a.sid == who.sid && a.version == end.files }) {
			holdUpdate(heldUpdate{SID: who.sid, Who: who.name, Name: u.Name, Target: u.Target, Family: family})
		}
	}
}
