// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// Taking a program off a Windows that has no winget: by what the program
// wrote down for Windows' own list when it was installed. That is a part of
// the registry only an administrator can write to, so what is run is as
// trusted as the program is.
//
// Nothing may ask a question where nobody can answer it. What is run is, in
// this order: Windows Installer for a program it installed; the command the
// program names for an uninstall without questions; and the program's own
// uninstaller with the words that keep it quiet, when it was made with Inno
// Setup or NSIS, whose words are published. Any other is left alone.

const windowsRemoveScript = `param([string]$Name, [switch]$Look)
$ErrorActionPreference = 'Stop'
$roots = 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall', 'HKLM:\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall'
function Listed { @($roots | Where-Object { Test-Path $_ } | Get-ChildItem | Get-ItemProperty | Where-Object { "$($_.DisplayName)" -ceq $Name -and -not $_.SystemComponent }) }
function Split-Line([string]$line) {
  if ($line -match '^\s*"([^"]+)"\s*(.*)$' -or $line -match '^\s*(.+?\.exe)\s*(.*)$') { $Matches[1], $Matches[2] }
}
$one = Listed | Select-Object -First 1
if (-not $one) { 'result' + [char]9 + 'absent'; exit 0 }
if ($one.NoRemove -eq 1) { 'result' + [char]9 + 'fixed'; exit 0 }
$askFile, $askWords = Split-Line "$($one.UninstallString)"
$how = 'quiet'
if ($one.WindowsInstaller -eq 1 -and $one.PSChildName -match '^\{[0-9A-Fa-f-]{36}\}$') {
  $file, $words = "$env:SystemRoot\System32\msiexec.exe", "/x $($one.PSChildName) /qn /norestart"
} elseif ($one.QuietUninstallString) {
  $file, $words = Split-Line $one.QuietUninstallString
} else {
  $file, $words = Split-Line "$($one.UninstallString)"
  $how = 'own'
  if (-not $file -or -not (Test-Path -LiteralPath $file)) { 'result' + [char]9 + 'missing'; exit 0 }
  if ((Split-Path -Leaf $file) -match '^unins\d{3}\.exe$') {
    $words = "$words /VERYSILENT /SUPPRESSMSGBOXES /NORESTART"
  } elseif ([Text.Encoding]::ASCII.GetString([IO.File]::ReadAllBytes($file)).Contains('NullsoftInst')) {
    $words = "$words /S"
  } else { $how = 'asks' }
}
if ($Look -or $how -eq 'asks') {
  'result', $how, $askFile, $askWords, ($one.PSPath -replace '^.*?HKEY_LOCAL_MACHINE\\') -join [char]9
  exit 0
}
if (-not $file) { 'result' + [char]9 + 'missing'; exit 0 }
$a = @{ FilePath = $file; PassThru = $true; WindowStyle = 'Hidden' }
if ("$words".Trim()) { $a.ArgumentList = "$words".Trim() }
$p = Start-Process @a
$null = $p.Handle
if (-not $p.WaitForExit(1200000)) { 'result' + [char]9 + 'hangs'; exit 0 }
# Some uninstallers go on in a copy of themselves after they have ended.
for ($n = 0; $n -lt 60 -and @(Listed).Count; $n++) { if ($p.ExitCode -notin 0, 3010, 1641) { break }; Start-Sleep -Seconds 2 }
'result' + [char]9 + $(if (@(Listed).Count) { 'there' } else { 'gone' }) + [char]9 + $p.ExitCode
`

type windowsRemover struct{ x hostos.Executor }

func (windowsRemover) Name() string                                 { return "windows" }
func (windowsRemover) Present(context.Context) bool                 { return true }
func (windowsRemover) Scan(context.Context) ([]model.Update, error) { return nil, nil }
func (windowsRemover) Removes(kind string) bool                     { return kind == "windows" }

func (p windowsRemover) Remove(ctx context.Context, r Removal) (string, error) {
	if !oneArgument(r.Name) {
		return "", fmt.Errorf("%q does not name a program", r.Name)
	}
	out, err := hostos.Powershell(Joined(ctx), p.x, windowsRemoveScript, "-Name", r.Name)
	if err != nil {
		return out, err
	}
	return out, windowsRemoved(out)
}

// windowsLooked is what a program wrote down of its uninstaller: how it can
// be run, the uninstaller as a person would start it, and the key of the
// machine's registry that is there as long as the program is.
type windowsLooked struct{ how, file, words, key string }

// windowsLook reads the line the script prints when it only looks.
func windowsLook(out string) windowsLooked {
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
		if f := strings.Split(line, "\t"); f[0] == "result" && len(f) > 1 {
			f = append(f, "", "", "")
			return windowsLooked{f[1], f[2], f[3], f[4]}
		}
	}
	return windowsLooked{}
}

// windowsRemoved reads the one line the script printed of how it went.
func windowsRemoved(out string) error {
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
		f := strings.Split(line, "\t")
		if len(f) < 2 || f[0] != "result" {
			continue
		}
		switch f[1] {
		case "gone":
			return nil
		case "absent":
			return errors.New("Windows does not list this program any more, or lists it for one person alone.")
		case "fixed":
			return errors.New("This program is marked as one that cannot be uninstalled.")
		case "missing":
			return errors.New("The program's uninstaller is not on the computer any more.")
		case "asks":
			return errors.New("This program's uninstaller asks questions, and the account patchbreech was set up for is not signed in to answer them.")
		case "hangs":
			return errors.New("The uninstaller did not end in 20 minutes. It may be waiting for an answer.")
		case "there":
			if len(f) > 2 {
				return errors.New("The uninstaller ended with exit code " + f[2] + ", and the program is still there.")
			}
		}
	}
	return errors.New("Windows did not say how the uninstall ended.")
}

func (windowsRemover) PutBack(context.Context, Removal) (string, error) {
	return "", errors.New("There is no winget on this computer, which would install it again.")
}
