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

// Rollbacker is a remover whose source keeps earlier versions.
type Rollbacker interface {
	Remover
	// Offers is what the source calls that version of the program, and an
	// error that says so when it has it no more.
	Offers(ctx context.Context, r Removal) (string, error)
}

// Rollback puts the version named in r in the place of the one that is there.
// Most installers refuse to go back, so the program is uninstalled first; and
// so nothing is touched before its source has said that it has the version.
// When the version cannot be installed after all, the newest one is put back.
func Rollback(ctx context.Context, list []Remover, r Removal) (string, error) {
	for _, p := range list {
		if !p.Removes(r.Kind) {
			continue
		}
		// A package manager that goes back in place does so.
		if d, can := p.(downgrader); can {
			return d.Downgrade(ctx, r)
		}
		b, can := p.(Rollbacker)
		if !can {
			break
		}
		if r.Version == "" {
			return "", errors.New("nothing says which version was there before")
		}
		version, err := b.Offers(ctx, r)
		if err != nil {
			return "", err
		}
		r.Version = version
		out, err := b.Remove(ctx, Removal{Kind: r.Kind, Name: r.Name, ID: r.ID})
		if err != nil {
			return out, fmt.Errorf("The version that is there could not be uninstalled, so nothing was changed: %w", err)
		}
		more, err := b.PutBack(ctx, r)
		out += "\n" + more
		if err == nil {
			return out, nil
		}
		more, again := b.PutBack(ctx, Removal{Kind: r.Kind, Name: r.Name, ID: r.ID})
		out += "\n" + more
		if again != nil {
			return out, fmt.Errorf("Version %s could not be installed (%w), and neither could the newest one: %v. The program is not on this computer now", r.Version, err, again)
		}
		return out, fmt.Errorf("Version %s could not be installed, so the newest one was put back: %w", r.Version, err)
	}
	return "", errors.New("programs of this kind cannot be taken back to an earlier version from here")
}

// Offers asks winget for the versions its source has of a program. A program
// may tell Windows 25.01.00.0 where winget says 25.01, so the numbers count
// and not how they are written.
func (p WingetProvider) Offers(ctx context.Context, r Removal) (string, error) {
	if r.ID == "" {
		return "", errors.New("winget knows no source of this program")
	}
	which, value, err := wingetNamed(Removal{ID: r.ID})
	if err != nil {
		return "", err
	}
	out, err := p.winget(ctx, "show", "--"+which, value, "--exact", "--versions", "--accept-source-agreements", "--disable-interactivity")
	if wingetCannotStart(err) {
		if strings.EqualFold(value, "Microsoft.PowerShell") {
			return "", errors.New("on this machine winget is asked through PowerShell, which cannot replace itself")
		}
		out, err = p.module(ctx, wingetModuleVersions, "-Id", value)
	}
	if err != nil {
		return "", fmt.Errorf("winget could not say which versions there are: %w", err)
	}
	exact, near := "", ""
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "---") {
			exact, near = "", "" // what stands above the line is the heading
		} else if line != "" && line == r.Version {
			exact = line
		} else if near == "" && sameNumbers(line, r.Version) {
			near = line
		}
	}
	if exact != "" {
		return exact, nil
	}
	if near != "" {
		return near, nil
	}
	return "", fmt.Errorf("winget does not have version %s any more", r.Version)
}

// sameNumbers reports whether two versions are the same but for zeros that
// change nothing: at the front of a part, or as further parts at the end.
func sameNumbers(a, b string) bool {
	plain := func(s string) (string, bool) {
		parts := strings.Split(s, ".")
		for i, p := range parts {
			if p == "" || strings.Trim(p, "0123456789") != "" {
				return "", false
			}
			parts[i] = strings.TrimLeft(p, "0")
		}
		return strings.TrimRight(strings.Join(parts, "."), "."), true
	}
	x, one := plain(a)
	y, two := plain(b)
	return one && two && x == y
}

// The same through winget's PowerShell module.
const wingetModuleVersions = `
param([string]$Id)
$ErrorActionPreference = 'Stop'
if (-not (Get-Module -ListAvailable -Name Microsoft.WinGet.Client)) { '` + wingetModuleAbsent + `'; exit 0 }
Import-Module Microsoft.WinGet.Client
(Find-WinGetPackage -Id $Id -MatchOption Equals).AvailableVersions
'` + wingetModuleDone + `'
`
