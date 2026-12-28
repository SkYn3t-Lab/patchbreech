// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf16"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// A packaged application (MSIX) is in two parts: its files, which are the
// machine's and are there once for everybody, and its registration, which
// each account has of its own. Windows does the second only in the
// person's session. Measured on a Windows 11 machine, in a session of a
// signed-out person held open throughout: both steps ended with error
// 0x80073D19, "an error occurred because a user was logged off", and
// winget said that it had succeeded.
//
// So for somebody who is signed out the files of the new version are
// installed now, by the system account, and the account is moved to it as
// its person signs in: that is how Windows itself updates an application
// that is provisioned, "registration occurs on a per-user basis, and
// begins when a user of the device logs on". The agent does the same for
// one that is not (people_held.go), which takes no download. Nobody can
// open the application between the two.

// stageScript installs the files. An application the machine is
// provisioned with is provisioned anew, so that Windows moves everybody's
// account to it. Any other is staged and nothing more: to provision it
// would give it to everybody who signs in. It prints a line for each
// version whose files are there afterward.
const stageScript = `param([string]$Dir, [string]$Family)
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$name = $Family -replace '_[^_]*$', ''
if ($Dir) {
  $kinds = '.msix', '.msixbundle', '.appx', '.appxbundle'
  # The PowerShell module may make a folder of its own for what it fetched.
  $at = @(Get-Item -LiteralPath $Dir) + @(Get-ChildItem -LiteralPath $Dir -Directory | Where-Object Name -ne 'Dependencies')
  $main = $at | ForEach-Object { Get-ChildItem -LiteralPath $_.FullName -File } | Where-Object { $kinds -contains $_.Extension } | Select-Object -First 1
  if (-not $main) { 'none'; exit 0 }
  $need = @(Get-ChildItem -LiteralPath $Dir -Recurse -File | Where-Object { $_.DirectoryName -ne $main.DirectoryName -and $kinds -contains $_.Extension } | ForEach-Object FullName)
  if (Get-AppxProvisionedPackage -Online | Where-Object DisplayName -eq $name) {
    $a = @{ Online = $true; PackagePath = $main.FullName; SkipLicense = $true }
    if ($need.Count) { $a.DependencyPackagePath = $need }
    Add-AppxProvisionedPackage @a | Out-Null
  } else {
    $a = @{ Path = $main.FullName; Stage = $true }
    if ($need.Count) { $a.DependencyPath = $need }
    Add-AppxPackage @a
  }
}
Get-AppxPackage -AllUsers -Name $name | ForEach-Object { "files$([char]9)$($_.PackageFullName)" }
`

// registerScript moves the account it runs as to the newest version whose
// files are on the machine, and prints the version the account then has.
const registerScript = `$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$name = $Family -replace '_[^_]*$', ''
Add-AppxPackage -RegisterByFamilyName -MainPackage $Family
Get-AppxPackage -Name $name | ForEach-Object { "has$([char]9)$($_.PackageFullName)" }
`

// system32Path names a program that comes with Windows by its whole path.
func system32Path(parts ...string) string {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	return filepath.Join(append([]string{root, "System32"}, parts...)...)
}

// familyShape is what a package family name can be, since it goes into a
// command line.
var familyShape = regexp.MustCompile(`^[A-Za-z0-9.-]{3,50}_[A-Za-z0-9]{13}$`)

// wingetNoPackage is winget saying that a package has no installer of the
// sort asked for (APPINSTALLER_CLI_ERROR_NO_APPLICABLE_INSTALLER).
const wingetNoPackage = "0x8a150010"

// wingetOtherKind is the status winget ends with when the newer version is
// installed in another way than the one that is here, as PowerShell is from
// 7.7 on: an app package, where the versions before had an installer too.
const wingetOtherKind = "0x8a15008e"

const wingetOtherKindWords = "The newer version is installed in a different way than the one on this computer, and winget does not put one over the other. To get it, uninstall the program and install it again."

// stageForMachine puts the files of a packaged application's update on the
// machine.
func (p WingetPeopleProvider) stageForMachine(ctx context.Context, id, family string) error {
	if !familyShape.MatchString(family) {
		return errors.New("winget did not say which package this is")
	}
	root := os.Getenv("ProgramData")
	if root == "" {
		root = `C:\ProgramData`
	}
	dir, err := os.MkdirTemp(filepath.Join(root), "patchbreech-package-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	w := WingetProvider{hostos.Local{}, p.proxy}
	packaged, err := w.fetchPackaged(ctx, id, dir)
	after := ""
	switch {
	case err != nil:
		return err
	case packaged:
		if after, err = hostos.Powershell(Joined(ctx), hostos.Local{}, stageScript, "-Dir", dir, "-Family", family); err != nil {
			return fmt.Errorf("its files could not be installed: %w", err)
		}
	default:
		// Some have no package to download but a publisher's installer that
		// puts the files there, as the Windows App Runtime does.
		if err = w.installAnew(Joined(ctx), id); err != nil {
			return err
		}
		if after, err = hostos.Powershell(ctx, hostos.Local{}, stageScript, "-Family", family); err != nil {
			return err
		}
	}
	newest := newestFiles(after)
	if newest == "" {
		return errors.New("the installer ended well, and no files of this package are on the machine")
	}
	return nil
}

var wingetAgree = []string{"--accept-package-agreements", "--accept-source-agreements", "--disable-interactivity"}

// fetchPackaged downloads a packaged application into dir and installs
// nothing. False is a package that has no such installer.
func (p WingetProvider) fetchPackaged(ctx context.Context, id, dir string) (bool, error) {
	_, err := p.winget(ctx, append([]string{"download", "--id", id, "--exact", "--installer-type", "msix", "--download-directory", dir}, wingetAgree...)...)
	if wingetCannotStart(err) {
		logs.Logf("info", "winget is asked through its PowerShell module", "why", wingetModuleWhy, "download", id)
		out, err := p.module(ctx, wingetModuleFetch, "-Id", id, "-Dir", dir)
		if err != nil {
			return false, err
		}
		status, err := wingetModuleSaid(out)
		if status == "NoApplicableInstallers" {
			return false, nil
		}
		return err == nil, err
	}
	if err != nil && strings.Contains(strings.ToLower(err.Error()), wingetNoPackage) {
		return false, nil
	}
	return err == nil, err
}

// installAnew runs the publisher's own installer, whatever is there already.
func (p WingetProvider) installAnew(ctx context.Context, id string) error {
	_, err := p.winget(ctx, append([]string{"install", "--id", id, "--exact", "--force", "--silent"}, wingetAgree...)...)
	if wingetCannotStart(err) {
		logs.Logf("info", "winget is asked through its PowerShell module", "why", wingetModuleWhy, "install", id)
		out, err := p.module(ctx, wingetModuleFetch, "-Id", id)
		if err != nil {
			return err
		}
		_, err = wingetModuleSaid(out)
		return err
	}
	return err
}

// wingetModuleFetch downloads the packaged application into Dir, or with no
// Dir runs the publisher's installer. It prints the word result, the
// module's status and its error, separated by tabs.
const wingetModuleFetch = `
param([string]$Id, [string]$Dir)
$ErrorActionPreference = 'Stop'
$tab = [char]9
if (-not (Get-Module -ListAvailable -Name Microsoft.WinGet.Client)) { '` + wingetModuleAbsent + `'; exit 0 }
Import-Module Microsoft.WinGet.Client
try {
    if ($Dir) { $r = Export-WinGetPackage -Id $Id -MatchOption Equals -InstallerType Msix -DownloadDirectory $Dir }
    else { $r = Install-WinGetPackage -Id $Id -MatchOption Equals -Mode Silent -Force }
    if ($r) { $said = "$($r.Status)", "$($r.ExtendedErrorCode)" } else { $said = 'NoAnswer', '' }
} catch { $said = 'Failed', "$($_.Exception.Message)" }
(@('result') + $said -replace '\s+', ' ') -join $tab
'` + wingetModuleDone + `'
`

// wingetModuleSaid reads that line. Anything but Ok is an error.
func wingetModuleSaid(out string) (string, error) {
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Split(strings.TrimRight(line, "\r"), "\t"); len(f) == 3 && f[0] == "result" {
			if f[1] == "Ok" {
				return f[1], nil
			}
			return f[1], fmt.Errorf("winget's PowerShell module: %s", strings.TrimSpace(f[1]+" "+f[2]))
		}
	}
	return "", errors.New("winget's PowerShell module did not say how it ended")
}

// newestFiles is the highest version among the lines the scripts print, of
// a package's full name: name_version_architecture_resource_publisher.
func newestFiles(out string) string {
	best := ""
	for _, line := range strings.Split(out, "\n") {
		_, full, ok := strings.Cut(strings.TrimSpace(line), "\t")
		f := strings.Split(full, "_")
		if !ok || len(f) < 3 {
			continue
		}
		if best == "" || olderPackage(best, f[1]) {
			best = f[1]
		}
	}
	return best
}

// olderPackage compares two versions of packages, four numbers each.
func olderPackage(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(x) && i < len(y); i++ {
		if len(x[i]) != len(y[i]) {
			return len(x[i]) < len(y[i])
		}
		if x[i] != y[i] {
			return x[i] < y[i]
		}
	}
	return len(x) < len(y)
}

// registerAs moves one person's account to the files that are there. It is
// not taken on its word: the account has to have the newest afterward.
func registerAs(ctx context.Context, who person, family string) error {
	if !familyShape.MatchString(family) {
		return errors.New("which package this is was not kept")
	}
	there, err := hostos.Powershell(ctx, hostos.Local{}, stageScript, "-Family", family)
	if err != nil {
		return err
	}
	// The script goes on the command line, because a file of the system
	// account's is not the person's to read.
	var wide []byte
	for _, c := range utf16.Encode([]rune("$Family = '" + family + "'\n" + registerScript)) {
		wide = append(wide, byte(c), byte(c>>8))
	}
	out, err := AsPerson{Who: who}.Run(ctx, system32Path("WindowsPowerShell", "v1.0", "powershell.exe"), "-NoProfile", "-NonInteractive", "-EncodedCommand", base64.StdEncoding.EncodeToString(wide))
	if err != nil {
		return err
	}
	if has, want := newestFiles(out), newestFiles(there); has == "" || olderPackage(has, want) {
		return fmt.Errorf("the account has version %q and the machine %q", has, want)
	}
	return nil
}
