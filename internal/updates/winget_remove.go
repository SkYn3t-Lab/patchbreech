// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// winget takes programs off as well. Its uninstall command works for every
// program Windows lists as installed, whether or not winget installed it:
// for one it knows no source of, it runs the uninstaller the program named
// when it was installed.

const wingetNotInstalled = "No installed package found"

// Removes reports that the programs of Windows are winget's to take off.
func (WingetProvider) Removes(kind string) bool { return kind == "windows" }

// wingetNamed is how a program is named to winget: by what winget calls it,
// or else by the name Windows lists it under. Either is one argument that
// cannot be read as an option.
func wingetNamed(r Removal) (which, value string, err error) {
	which, value = "id", r.ID
	if value == "" {
		which, value = "name", r.Name
	}
	if !oneArgument(value) {
		return "", "", fmt.Errorf("%q does not name a program", value)
	}
	return which, value, nil
}

// oneArgument reports whether a program is handed this as one argument that
// it cannot read as an option.
func oneArgument(value string) bool {
	return value != "" && !strings.HasPrefix(value, "-") && !strings.ContainsAny(value, "\r\n\t\x00")
}

// Remove uninstalls a program without asking anybody anything. What the
// machine's winget does not find may be installed for one person, so each
// person's winget is asked next.
func (p WingetProvider) Remove(ctx context.Context, r Removal) (string, error) {
	which, value, err := wingetNamed(r)
	if err != nil {
		return "", err
	}
	args := []string{"uninstall", "--" + which, value, "--exact", "--silent", "--accept-source-agreements", "--disable-interactivity"}
	if r.For != "" {
		return p.asOne(ctx, r.For, append(args, "--scope", "user")...)
	}
	out, err := p.winget(Joined(ctx), args...)
	if wingetCannotStart(err) {
		out, err := p.moduleDo(ctx, "remove", which, value, "")
		if err != nil && (err.Error() == wingetNeedsPwsh || err.Error() == wingetNeedsModule) {
			return windowsRemover{p.x}.Remove(ctx, r)
		}
		return out, err
	}
	if err == nil || !strings.Contains(out, wingetNotInstalled) {
		return out, err
	}
	people, perr := Everybody()
	if perr != nil {
		return out, err
	}
	for _, who := range people {
		a := AsPerson{Who: who}
		path, werr := wingetOf(a)
		if werr != nil || path == "" {
			continue
		}
		theirs, terr := WingetProvider{personWinget{a, path}, p.proxy}.winget(Joined(ctx), append(args, "--scope", "user")...)
		if terr == nil || !strings.Contains(theirs, wingetNotInstalled) {
			return theirs, terr
		}
	}
	return out, err
}

// PutBack installs a program winget knows a source of: the version r names,
// or the newest.
func (p WingetProvider) PutBack(ctx context.Context, r Removal) (string, error) {
	if r.ID == "" {
		return "", errors.New("winget knows no source of this program")
	}
	which, value, err := wingetNamed(Removal{ID: r.ID})
	if err != nil {
		return "", err
	}
	args := append([]string{"install", "--" + which, value, "--exact", "--silent"}, wingetAgree...)
	if r.Version != "" {
		if !oneArgument(r.Version) {
			return "", fmt.Errorf("%q is no version", r.Version)
		}
		args = append(args, "--version", r.Version)
	}
	if r.For != "" {
		return p.asOne(ctx, r.For, append(args, "--scope", "user")...)
	}
	out, err := p.winget(Joined(ctx), args...)
	if wingetCannotStart(err) {
		return p.moduleDo(ctx, "install", which, value, r.Version)
	}
	return out, err
}

// asOne runs winget as the one person whose program it is, without
// administrative rights.
func (p WingetProvider) asOne(ctx context.Context, account string, args ...string) (string, error) {
	people, err := Everybody()
	if err != nil {
		return "", err
	}
	for _, who := range people {
		if !strings.EqualFold(who.Name, account) {
			continue
		}
		a := AsPerson{Who: who}
		path, err := wingetOf(a)
		if err != nil {
			return "", err
		}
		if path == "" {
			return "", errors.New("Windows has set up no winget for " + account + ".")
		}
		if !who.SignedIn {
			awayWinget.Lock()
			defer awayWinget.Unlock()
		}
		return WingetProvider{personWinget{a, path}, p.proxy}.winget(Joined(ctx), args...)
	}
	return "", errors.New("This program is installed for " + account + ", who has no account on this computer any more.")
}

// The same two through winget's PowerShell module, for a machine whose
// winget cannot start for the account this runs as.
const wingetModuleRemove = `
param([string]$Do, [string]$Which, [string]$Value, [string]$Version)
$ErrorActionPreference = 'Stop'
$tab = [char]9
if (-not (Get-Module -ListAvailable -Name Microsoft.WinGet.Client)) { '` + wingetModuleAbsent + `'; exit 0 }
Import-Module Microsoft.WinGet.Client
$named = @{ MatchOption = 'Equals'; Mode = 'Silent' }
if ($Which -eq 'id') { $named.Id = $Value } else { $named.Name = $Value }
try {
    if ($Do -eq 'install') {
        if ($Version) { $named.Version = $Version }
        $r = Install-WinGetPackage @named
        if ($r) { $said = "$($r.Status)", "$($r.InstallerErrorCode)" } else { $said = 'NoAnswer', '0' }
    } else {
        $r = Uninstall-WinGetPackage @named
        if ($r) { $said = "$($r.Status)", "$($r.UninstallerErrorCode)" } else { $said = 'NoAnswer', '0' }
    }
} catch {
    $said = ('Failed: ' + ("$($_.Exception.Message)" -replace '\s+', ' ')), '0'
}
(@('result') + $said) -join $tab
'` + wingetModuleDone + `'
`

func (p WingetProvider) moduleDo(ctx context.Context, do, which, value, version string) (string, error) {
	args := []string{"-Do", do, "-Which", which, "-Value", value}
	if version != "" {
		args = append(args, "-Version", version)
	}
	out, err := p.module(ctx, wingetModuleRemove, args...)
	if err != nil {
		return out, err
	}
	return out, wingetModuleEnded(out)
}

// wingetModuleEnded reads the one line the script printed of how it went.
func wingetModuleEnded(out string) error {
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimRight(line, "\r"), "\t")
		if len(f) != 3 || f[0] != "result" {
			continue
		}
		if f[1] == "Ok" {
			return nil
		}
		return errors.New(wingetRefused(f[1], f[2]))
	}
	return errors.New("winget's PowerShell module said nothing of it")
}
