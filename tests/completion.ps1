# Test of the Tab key in PowerShell, Windows' own or a newer one.
#
#   powershell -NoProfile -ExecutionPolicy Bypass -File tests\completion.ps1 C:\path\to\patchbreech.exe
#
# Tells this shell of patchbreech as "patchbreech completion --help" says, and
# asks the shell itself what the Tab key would offer after some beginnings of a
# command. Changes nothing outside this one process.
param([Parameter(Mandatory = $true)][string]$Program)
$ErrorActionPreference = 'Stop'
$folder = Split-Path -Parent (Resolve-Path $Program)
if ((Split-Path -Leaf $Program) -ne 'patchbreech.exe') { Write-Output 'the program has to be called patchbreech.exe'; exit 2 }
$env:PATH = "$folder;$env:PATH"
Write-Output "PowerShell $($PSVersionTable.PSVersion)"
patchbreech completion powershell | Out-String | Invoke-Expression

$fails = 0
function Check([string]$what, [string]$typed, [string[]]$want) {
    $found = @((TabExpansion2 -inputScript $typed -cursorColumn $typed.Length).CompletionMatches | ForEach-Object { $_.CompletionText })
    if (($found -join ' ') -eq ($want -join ' ')) { Write-Output "  ok    $what" }
    else { $script:fails++; Write-Output "  FAIL  ${what}: after '$typed' Tab offers '$($found -join ' ')', want '$($want -join ' ')'" }
}
Check 'a command' 'patchbreech home rollb' @('rollback')
Check 'by its file name' 'patchbreech.exe home rollb' @('rollback')
Check 'a part of the program' 'patchbreech gatew' @('gateway')
Check 'what follows a finished word' 'patchbreech completion ' @('bash', 'zsh', 'fish', 'powershell')
Check 'an option' 'patchbreech home schedule --mod' @('--mode')
Check 'an option''s values' 'patchbreech home schedule --mode ' @('plan', 'now', 'safe', 'off')
Check 'a request of the portal' 'patchbreech api list-enr' @('list-enrollment-tokens')
Write-Output ''
if ($fails) { Write-Output "$fails failed"; exit 1 }
Write-Output 'all passed'
