// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// The applications of the Store that are installed, under the names people
// know them by, and taking one off.
//
// Windows' list of programs has none of them. The name of one is in its
// manifest, and most give there the name of a text in the application's own
// file of texts. Windows reads such a text for an account the application is
// registered for, which the system account is not, or for anybody who names
// the file. So the file is named.

// storeAppsScript prints a line for each packaged application that is not a
// part of Windows and that Windows lets anybody remove: its name as a package,
// its version, whether the Start menu lists it, where it is, and the name in
// its manifest.
const storeAppsScript = `
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [Text.Encoding]::UTF8
$t = [char]9
Get-AppxPackage -AllUsers -PackageTypeFilter Main |
  Where-Object { "$($_.SignatureKind)" -ne 'System' -and -not $_.NonRemovable -and -not $_.IsFramework } |
  ForEach-Object {
    $p = $_
    try {
      [xml]$m = Get-Content -Raw -Encoding UTF8 -LiteralPath (Join-Path $p.InstallLocation 'AppxManifest.xml')
      $listed = @($m.Package.Applications.Application | Where-Object { $_ -and "$($_.VisualElements.AppListEntry)" -ne 'none' }).Count -gt 0
      "app$t$($p.Name)$t$($p.Version)$t$listed$t$($p.InstallLocation)$t$($m.Package.Properties.DisplayName)"
    } catch { }
  }
`

// storeApp is one line of it.
type storeApp struct {
	name, version, folder, shown string
	listed                       bool
}

func parseStoreApps(out string) []storeApp {
	var all []storeApp
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 6 || f[0] != "app" || !storeAppName.MatchString(f[1]) {
			continue
		}
		one := storeApp{name: f[1], version: f[2], listed: f[3] == "True", folder: f[4], shown: strings.TrimSpace(f[5])}
		// An application can be here in two versions, while the account of
		// somebody who is signed out still has the older one.
		if i := slices.IndexFunc(all, func(a storeApp) bool { return a.name == one.name }); i >= 0 {
			if debCompare(all[i].version, one.version) < 0 {
				all[i] = one
			}
			continue
		}
		all = append(all, one)
	}
	return all
}

// storeAppName is what Windows allows as a package's name.
var storeAppName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]{2,49}$`)

// textAddress is where Windows finds a text a manifest names, as the page on
// SHLoadIndirectString has it: the file of texts, and in it the text's own
// address, which is among the package's "Resources" unless it says otherwise.
func textAddress(name, folder, resource string) string {
	rest := strings.TrimPrefix(resource, "ms-resource:")
	switch {
	case strings.HasPrefix(rest, "//"):
		rest = "ms-resource:" + rest
	case strings.HasPrefix(rest, "/"):
		rest = "ms-resource://" + name + rest
	case strings.Contains(rest, "/"):
		rest = "ms-resource://" + name + "/" + rest
	default:
		rest = "ms-resource://" + name + "/Resources/" + rest
	}
	return "@{" + filepath.Join(folder, "resources.pri") + "?" + rest + "}"
}

// appName is what a person calls the application: the name it gives itself,
// or the last part of its package's when that cannot be read.
func (a storeApp) appName(read func(string) (string, error)) string {
	shown := a.shown
	if strings.HasPrefix(shown, "ms-resource:") {
		shown, _ = read(textAddress(a.name, a.folder, shown))
	}
	if shown = strings.Join(strings.Fields(shown), " "); shown == "" {
		shown = a.name[strings.LastIndex(a.name, ".")+1:]
	}
	return text.Clip(shown, 255)
}

// StoreApps are the packaged applications of this computer that can be taken
// off, by the names people know. App is empty for one the Start menu does not
// list, such as a codec.
func StoreApps(ctx context.Context, x hostos.Executor) ([]model.Package, error) {
	out, err := hostos.Powershell(ctx, x, storeAppsScript)
	if err != nil {
		return nil, err
	}
	var all []model.Package
	for _, a := range parseStoreApps(out) {
		p := model.Package{Kind: StoreKind, Name: a.name, Version: a.version}
		if a.listed {
			p.App = a.appName(readText)
		}
		all = append(all, p)
	}
	return all, nil
}

// storeRemoveScript takes one application off for everybody, and from what
// Windows gives each new account. Before that it says who has it. A bundle is
// taken off as the bundle.
const storeRemoveScript = `param([string]$Name)
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$t = [char]9
function Here { @(Get-AppxPackage -AllUsers -PackageTypeFilter Bundle -Name $Name) + @(Get-AppxPackage -AllUsers -PackageTypeFilter Main -Name $Name) }
$here = @(Here)
if (-not $here.Count) { throw "$Name is not on this computer." }
if (@($here | Where-Object { $_.NonRemovable -or "$($_.SignatureKind)" -eq 'System' }).Count) { throw "$Name is a part of Windows." }
"family$t$($here[0].PackageFamilyName)"
$here | ForEach-Object PackageUserInformation | Where-Object InstallState -eq 'Installed' | ForEach-Object { "had$t$($_.UserSecurityId.Sid)" } | Sort-Object -Unique
$new = @(Get-AppxProvisionedPackage -Online | Where-Object DisplayName -eq $Name)
if ($new.Count) { 'everybody'; $new | ForEach-Object { Remove-AppxProvisionedPackage -Online -PackageName $_.PackageName | Out-Null } }
foreach ($one in $here) {
  if (@(Here | Where-Object PackageFullName -eq $one.PackageFullName).Count) { Remove-AppxPackage -AllUsers -Package $one.PackageFullName }
}
if (@(Here | ForEach-Object PackageUserInformation | Where-Object InstallState -eq 'Installed').Count) { throw "Windows still has $Name for somebody." }
'gone'
`

// storeRemoved is what is known of an application that was taken off, for
// putting it back to whoever had it.
type storeRemoved struct {
	Family    string    `json:"family"`
	Everybody bool      `json:"everybody"`
	Had       []string  `json:"had"` // account IDs
	At        time.Time `json:"at"`
}

func parseStoreRemoved(out string) (storeRemoved, bool) {
	var r storeRemoved
	gone := false
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
		switch key, value, _ := strings.Cut(line, "\t"); key {
		case "family":
			r.Family = value
		case "had":
			r.Had = append(r.Had, value)
		case "everybody":
			r.Everybody = true
		case "gone":
			gone = true
		}
	}
	return r, gone
}

func (storeProvider) Removes(kind string) bool { return kind == StoreKind }

func (p storeProvider) Remove(ctx context.Context, r Removal) (string, error) {
	if !storeAppName.MatchString(r.Name) {
		return "", fmt.Errorf("%q does not name an application", r.Name)
	}
	out, err := hostos.Powershell(Joined(ctx), p.x, storeRemoveScript, "-Name", r.Name)
	if err != nil {
		return out, err
	}
	was, gone := parseStoreRemoved(out)
	if !gone {
		return out, errors.New("Windows did not say that it is gone")
	}
	was.At = time.Now().UTC()
	p.kept.mu.Lock()
	defer p.kept.mu.Unlock()
	notes := p.kept.Read()
	if notes.Removed == nil {
		notes.Removed = map[string]storeRemoved{}
	}
	notes.Removed[r.Name] = was
	p.kept.Write(notes)
	return "", nil
}

// PutBack has the Store install an application that was taken off here: for
// everybody when everybody had it, and else for each person who did.
func (p storeProvider) PutBack(ctx context.Context, r Removal) (string, error) {
	if runtime.GOOS == "windows" && !p.Present(ctx) {
		return "", errors.New("There is no Microsoft Store on this computer, which would install it again.")
	}
	p.kept.mu.Lock()
	was, is := p.kept.Read().Removed[r.Name]
	p.kept.mu.Unlock()
	if !is {
		return "", errors.New("Nothing is known of how this application was installed.")
	}
	has, err := p.offered(ctx, was.Family)
	if err != nil {
		return "", fmt.Errorf("the Store's catalog could not be asked: %w", err)
	}
	product := ""
	for _, one := range has {
		if storeProduct.MatchString(one.Product) {
			product = one.Product
		}
	}
	if product == "" {
		return "", errors.New("The Store does not offer this application.")
	}
	if was.Everybody {
		out, err := hostos.Powershell(Joined(ctx), p.x, storeScript, "-Want", was.Family+"="+product+"=all")
		if err != nil {
			return out, err
		}
		_, now, ended := parseStore(out)
		if end := ended[was.Family]; end == nil || end.state != "Completed" || !slices.ContainsFunc(now, func(one storePackage) bool { return one.family == was.Family }) {
			why := ""
			if end != nil {
				why = end.why
			}
			return out, errors.New(strings.TrimSpace("The Store did not install it. " + why))
		}
		return "", nil
	}
	people, err := Everybody()
	if err != nil {
		return "", err
	}
	var said, printed []string
	for _, who := range people {
		if !slices.Contains(was.Had, who.SID) {
			continue
		}
		a := AsPerson{Who: who}
		path, err := wingetOf(a)
		if err == nil && path == "" {
			err = errors.New("Windows has set up no winget for this account")
		}
		if err == nil {
			var out string
			out, err = a.Run(Joined(ctx), path, append([]string{"install", "--id", product, "--exact", "--source", "msstore", "--silent"}, wingetAgree...)...)
			printed = append(printed, out)
		}
		if err != nil {
			logs.Logf("warn", "An application was not installed again for somebody who had it", "app", r.Name, "error", err)
			said = append(said, "It was not installed again for "+who.Name+", who has to be signed in for it: "+err.Error())
		}
	}
	if len(said) > 0 {
		return strings.Join(printed, "\n"), errors.New(strings.Join(said, " "))
	}
	if len(printed) == 0 {
		return "", errors.New("Nobody who had this application has an account here any more.")
	}
	return "", nil
}
