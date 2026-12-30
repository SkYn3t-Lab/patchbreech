# patchbreech - keeps a host's software up to date.
# Copyright (C) 2026 SkYn3t Lab
# SPDX-License-Identifier: LicenseRef-patchbreech
#
# Real updates through Chocolatey and Scoop, on a throwaway Windows machine
# that has patchbreech Personal, Chocolatey in its default folder, and Scoop
# for the person who is signed in. Neither may have jq yet. Two steps:
#
#   1. in that person's own PowerShell, not an administrator's (Scoop refuses one):
#        powershell -ExecutionPolicy Bypass -File choco-scoop.ps1 -Step scoop
#   2. in an administrator's PowerShell:
#        powershell -ExecutionPolicy Bypass -File choco-scoop.ps1 -Step try -Person NAME
#
# The first puts an older jq there with Scoop. The second puts one there with
# Chocolatey, and has patchbreech find both updates, install both and find
# neither again. Good: "all passed".
param(
    [Parameter(Mandatory)][ValidateSet('scoop', 'try')][string]$Step,
    [string]$Person = '', [string]$Old = '1.8.1',
    [string]$OldHash = '23cb60a1354eed6bcc8d9b9735e8c7b388cd1fdcb75726b93bc299ef22dd9334'
)
$ErrorActionPreference = 'Stop'

if ($Step -eq 'scoop') {
    $scoop = "$env:USERPROFILE\scoop\shims\scoop.ps1"
    $entry = "$env:USERPROFILE\scoop\buckets\main\bucket\jq.json"
    if (-not (Test-Path $scoop) -or -not (Test-Path $entry)) { 'CANNOT RUN: this account has no Scoop'; exit 3 }
    # The bucket's own entry names the older version while it is installed.
    # "scoop install jq@1.8.1" would leave an app that belongs to no bucket,
    # and Scoop never offers an update for one of those.
    $now = [IO.File]::ReadAllText($entry)
    $e = $now | ConvertFrom-Json
    $e.version = $Old
    $e.architecture.'64bit'.url = "https://github.com/jqlang/jq/releases/download/jq-$Old/jq-windows-amd64.exe#/jq.exe"
    $e.architecture.'64bit'.hash = $OldHash
    [IO.File]::WriteAllText($entry, ($e | ConvertTo-Json -Depth 9))
    try { & $scoop install jq } finally { [IO.File]::WriteAllText($entry, $now) }
    exit 0
}

$choco = "$env:ProgramData\chocolatey\bin\choco.exe"
$pb = "$env:ProgramFiles\patchbreech\patchbreech.exe"
$app = "C:\Users\$Person\scoop\apps\jq"
if (-not (Test-Path $choco)) { 'CANNOT RUN: Chocolatey is not in its default folder'; exit 3 }
if (-not (Test-Path $pb)) { 'CANNOT RUN: patchbreech Personal is not installed'; exit 3 }
if (-not $Person -or -not (Test-Path $app)) { 'CANNOT RUN: name the person who did the first step: -Person NAME'; exit 3 }
$ErrorActionPreference = 'Continue'
$fails = 0
function Check($what, $got, $want) {
    if ("$got" -eq "$want") { "  ok    $what" } else { "  FAIL  ${what}: got '$got', want '$want'"; $script:fails++ }
}
function Ask { & $pb home @args 2>&1 | ForEach-Object { "$_" } }
function Listed($of) { @($of | Where-Object { $_ -match '^(chocolatey|scoop)\|jq\s' } | ForEach-Object { "$_".Split("`t")[0] } | Sort-Object) -join ' ' }
function ChocoHas { "$(& $choco list --limit-output | Where-Object { $_ -like 'jq|*' })".Split('|')[-1] }
function ScoopHas { ([IO.File]::ReadAllText("$app\current\scoop-manifest.json") | ConvertFrom-Json).version }

& $choco install jq --version=$Old --yes --no-progress --limit-output | Out-Null
Check 'Chocolatey has the older jq' (ChocoHas) $Old
Check 'Scoop has the older jq' (ScoopHas) $Old
'1. both updates are found'
Ask check | Out-Null
Check 'both are listed' (Listed (Ask updates)) 'chocolatey|jq scoop|jq'
'2. both are installed'
foreach ($key in 'chocolatey|jq', 'scoop|jq') {
    Ask install $key | Out-Null
    Check "the update of $key ended well" $LASTEXITCODE 0
}
Check 'Chocolatey shows a newer jq' ([version](ChocoHas) -gt [version]$Old) True
Check 'Scoop shows a newer jq' ([version](ScoopHas) -gt [version]$Old) True
Check "Scoop's files still belong to the person" ((Get-Acl $app).Owner -like "*\$Person") True
Ask check | Out-Null
Check 'neither is offered again' (Listed (Ask updates)) ''
Check 'both are on the list of programs' (Listed (Ask programs)) 'chocolatey|jq scoop|jq'
if ($fails) { "$fails failed" } else { 'all passed' }
exit $fails
