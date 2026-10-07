// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// isAdmin reports whether this process may change the system: root on
// Unix, an elevated or SYSTEM process on Windows.
func isAdmin() bool {
	if runtime.GOOS != "windows" {
		return os.Geteuid() == 0
	}
	// "net session" succeeds only with administrative rights.
	return exec.Command("net", "session").Run() == nil
}

// rebootRequired reports whether the system says it needs a restart to
// finish earlier updates.
func rebootRequired() bool {
	if runtime.GOOS != "windows" {
		out, _ := exec.Command("sh", "-c", restartCheck).Output()
		return strings.Contains(string(out), "restart")
	}
	for _, key := range []string{
		`HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\WindowsUpdate\Auto Update\RebootRequired`,
		`HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Component Based Servicing\RebootPending`,
	} {
		if exec.Command("reg", "query", key).Run() == nil {
			return true
		}
	}
	return false
}

// powershell runs a script with Windows PowerShell and returns its output.
func powershell(ctx context.Context, x Executor, script string) (string, error) {
	f, err := os.CreateTemp("", "patchbreech-*.ps1")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	f.WriteString(script)
	f.Close()
	return x.Run(ctx, "powershell", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", f.Name())
}

// winUpdateProvider is Windows Update, driven through the Windows Update
// Agent that every Windows machine carries.
type winUpdateProvider struct{ x Executor }

func (winUpdateProvider) Name() string { return "windows-update" }

func (winUpdateProvider) Present(context.Context) bool { return runtime.GOOS == "windows" }

// Each pending update is printed as: identity, security or not, article
// number, Microsoft's severity rating, the CVE numbers it fixes joined by
// commas, how installing it behaves about a restart, whether it is waiting
// for one now, title, separated by tabs. Windows Update states the severity
// and the CVE numbers for some updates and not for others.
//
// The restart behaviour is the update's own record in the Windows Update
// Agent, InstallationBehavior.RebootBehavior: 0 never requires a restart,
// 1 always requires one, 2 can request one. The record can be missing, and
// then nothing is printed for it. RebootRequired is true for an update that
// is installed and needs a restart to finish.
//
// Criteria is what to search for. The agent never gives one; a capture of
// the installed updates, for the tests, does.
const winUpdateScan = `
param([string]$Criteria = 'IsInstalled=0 and IsHidden=0')
$ErrorActionPreference = 'Stop'
$tab = [char]9
$session = New-Object -ComObject Microsoft.Update.Session
$found = $session.CreateUpdateSearcher().Search($Criteria)
foreach ($u in $found.Updates) {
    $security = $false
    foreach ($c in $u.Categories) { if ($c.Name -match 'Security|Definition') { $security = $true } }
    if ($u.MsrcSeverity) { $security = $true }
    $kb = ''
    foreach ($k in $u.KBArticleIDs) { if (-not $kb) { $kb = 'KB' + $k } }
    $cves = @()
    foreach ($c in $u.CveIDs) { $cves += $c }
    $restart = ''
    $behaviour = $u.InstallationBehavior
    if ($behaviour) { $restart = [int]$behaviour.RebootBehavior }
    $waiting = $false
    try { $waiting = [bool]$u.RebootRequired } catch { }
    ($u.Identity.UpdateID, $security, $kb, $u.MsrcSeverity, ($cves -join ','), $restart, $waiting, ($u.Title -replace '\s+', ' ')) -join $tab
}
`

func (p winUpdateProvider) Scan(ctx context.Context) ([]Update, error) {
	out, err := powershell(ctx, p.x, winUpdateScan)
	if err != nil {
		return nil, err
	}
	return parseWinUpdates(out), nil
}

// parseWinUpdates reads what the scan script printed.
func parseWinUpdates(out string) []Update {
	var found []Update
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimRight(line, "\r"), "\t")
		if len(f) != 8 || len(f[0]) < 8 {
			continue
		}
		target := f[2]
		if target == "" {
			target = "update " + f[0][:8]
		}
		ids := tidyCVEs(strings.Split(f[4], ","))
		found = append(found, Update{Provider: "windows-update", Name: f[7], Target: target, Security: f[1] == "True" || len(ids) > 0, CVEs: ids, Severity: severityOf(f[3]), Restart: winRestart(f[5], f[6])})
	}
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	return found
}

// winRestart turns Windows Update's record of an update into what it says
// about restarting. Anything the record does not say stays unsaid.
func winRestart(behaviour, waiting string) string {
	if waiting == "True" {
		return "pending"
	}
	switch behaviour {
	case "0":
		return "never"
	case "1":
		return "always"
	case "2":
		return "may"
	}
	return ""
}

// The install script is given the titles to install, one per line, in a
// file. It downloads them, installs them and prints each result.
const winUpdateApply = `
param([string]$List)
$ErrorActionPreference = 'Stop'
$wanted = Get-Content -LiteralPath $List -Encoding UTF8
$session = New-Object -ComObject Microsoft.Update.Session
$found = $session.CreateUpdateSearcher().Search('IsInstalled=0 and IsHidden=0')
$chosen = New-Object -ComObject Microsoft.Update.UpdateColl
foreach ($u in $found.Updates) {
    if ($wanted -contains ($u.Title -replace '\s+', ' ')) {
        if (-not $u.EulaAccepted) { $u.AcceptEula() }
        [void]$chosen.Add($u)
    }
}
if ($chosen.Count -eq 0) { 'nothing to install'; exit 0 }
$down = $session.CreateUpdateDownloader()
$down.Updates = $chosen
[void]$down.Download()
$inst = $session.CreateUpdateInstaller()
$inst.Updates = $chosen
$result = $inst.Install()
for ($i = 0; $i -lt $chosen.Count; $i++) {
    'result {0} for {1}' -f $result.GetUpdateResult($i).ResultCode, $chosen.Item($i).Title
}
if ($result.ResultCode -gt 3) { exit 1 }
`

func (p winUpdateProvider) Apply(ctx context.Context, updates []Update) error {
	list, err := os.CreateTemp("", "patchbreech-*.txt")
	if err != nil {
		return err
	}
	defer os.Remove(list.Name())
	for _, u := range updates {
		fmt.Fprintln(list, u.Name)
	}
	list.Close()
	script, err := os.CreateTemp("", "patchbreech-*.ps1")
	if err != nil {
		return err
	}
	defer os.Remove(script.Name())
	script.WriteString(winUpdateApply)
	script.Close()
	_, err = p.x.Run(ctx, "powershell", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", script.Name(), "-List", list.Name())
	return err
}

// wingetProvider is the Windows Package Manager: applications installed
// from its sources or recognised by it.
type wingetProvider struct{ x Executor }

func (wingetProvider) Name() string { return "winget" }

// wingetPath finds winget. A service account has no shortcut to it on its
// path, so the installed package's own folder is searched as well.
func wingetPath() string {
	if runtime.GOOS != "windows" {
		return ""
	}
	if p, err := exec.LookPath("winget"); err == nil {
		return p
	}
	root := os.Getenv("ProgramFiles")
	if root == "" {
		root = `C:\Program Files`
	}
	found, _ := filepath.Glob(filepath.Join(root, "WindowsApps", "Microsoft.DesktopAppInstaller_*_x64__8wekyb3d8bbwe", "winget.exe"))
	if len(found) == 0 {
		return ""
	}
	sort.Strings(found)
	return found[len(found)-1]
}

func (wingetProvider) Present(context.Context) bool { return wingetPath() != "" }

func (p wingetProvider) Scan(ctx context.Context) ([]Update, error) {
	out, err := p.x.Run(ctx, wingetPath(), "upgrade", "--include-unknown", "--accept-source-agreements", "--disable-interactivity")
	found := parseWinget(out)
	if err != nil && len(found) == 0 && !strings.Contains(out, "No installed package") {
		return nil, err
	}
	return found, nil
}

// parseWinget reads winget's table. The columns are found from where their
// headings start, because names contain spaces.
func parseWinget(out string) []Update {
	var found []Update
	var id, ver, avail, src int
	inTable := false
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		// A progress spinner can leave fragments before the heading.
		if i := strings.LastIndex(line, "Name "); !inTable && i >= 0 && strings.Contains(line, " Id ") && strings.Contains(line, " Available") {
			line = line[i:]
			id, ver, avail, src = strings.Index(line, " Id ")+1, strings.Index(line, " Version")+1, strings.Index(line, " Available")+1, strings.Index(line, " Source")+1
			inTable = true
			continue
		}
		if !inTable || strings.HasPrefix(line, "---") {
			continue
		}
		if len(line) <= avail || strings.TrimSpace(line) == "" {
			inTable = strings.TrimSpace(line) != "" && inTable && len(line) > avail
			continue
		}
		end := len(line)
		if src > avail && src < len(line) {
			end = src
		}
		u := Update{
			Provider: "winget",
			Name:     strings.TrimSpace(line[id:ver]),
			Current:  strings.TrimSpace(line[ver:avail]),
			Target:   strings.TrimSpace(line[avail:end]),
		}
		if u.Name != "" && u.Target != "" && !strings.Contains(u.Name, " ") {
			found = append(found, u)
		}
	}
	return found
}

func (p wingetProvider) Apply(ctx context.Context, updates []Update) error {
	var first error
	for _, u := range updates {
		_, err := p.x.Run(ctx, wingetPath(), "upgrade", "--id", u.Name, "--exact", "--silent",
			"--accept-package-agreements", "--accept-source-agreements", "--disable-interactivity")
		if err != nil && first == nil {
			first = fmt.Errorf("%s: %w", u.Name, err)
		}
	}
	return first
}
