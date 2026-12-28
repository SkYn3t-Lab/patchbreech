# patchbreech - keeps a host's software up to date.
# Copyright (C) 2026 SkYn3t Lab
# SPDX-License-Identifier: LicenseRef-patchbreech
#
# Tries a real update of one small package through Chocolatey and of one
# small app through Scoop, on a throwaway Windows machine. It changes what is
# installed there. Run it in an administrator's PowerShell once Chocolatey is
# installed in its default folder and the person who is signed in has Scoop:
#
#   powershell -ExecutionPolicy Bypass -File choco-scoop.ps1 -Exe C:\try\patchbreech.exe -Portal https://portal.example.com
#
# It installs an older version of each, then stops and says what to do in the
# portal, and afterward reads the versions back.
param(
    [Parameter(Mandatory)] [string]$Exe,
    [Parameter(Mandatory)] [string]$Portal,
    [string]$ChocoPackage = 'jq', [string]$ChocoOld = '1.6',
    [string]$ScoopApp = 'jq', [string]$ScoopOld = '1.6'
)
$ErrorActionPreference = 'Stop'
$choco = Join-Path $env:ProgramData 'chocolatey\bin\choco.exe'
if (-not (Test-Path $choco)) { throw 'Chocolatey is not installed in its default folder.' }
if (-not (Get-Command scoop -ErrorAction SilentlyContinue)) { throw 'This account has no Scoop.' }

& $choco install $ChocoPackage --version=$ChocoOld --allow-downgrade --yes --no-progress
if ($LASTEXITCODE -ne 0) { throw "choco install ended with $LASTEXITCODE" }
scoop uninstall $ScoopApp
scoop install "$ScoopApp@$ScoopOld"

Write-Host "`nNow, at $Portal (program: $Exe): check this machine, see that $ChocoPackage is pending under"
Write-Host "Chocolatey and $ScoopApp under Scoop, and run a job that installs both kinds."
Read-Host 'Press Enter when the job has finished'

Write-Host '--- Chocolatey'
& $choco list --limit-output | Select-String "^$ChocoPackage\|"
Write-Host '--- Scoop'
scoop list $ScoopApp
