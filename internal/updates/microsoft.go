// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"archive/zip"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// IsAdmin reports whether this process may change the system: root on
// Unix, an elevated or SYSTEM process on Windows.
func IsAdmin() bool {
	if runtime.GOOS != "windows" {
		return os.Geteuid() == 0
	}
	// "net session" succeeds only with administrative rights.
	return exec.Command("net", "session").Run() == nil
}

// RebootRequired reports whether the system says it needs a restart to
// finish earlier updates.
func RebootRequired() bool {
	if firmwareWaits() {
		return true
	}
	if runtime.GOOS != "windows" {
		out, _ := exec.Command("sh", "-c", RestartCheck).Output()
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

// winUpdateProvider is Windows Update, driven through the Windows Update
// Agent that every Windows machine carries.
type winUpdateProvider struct {
	x hostos.Executor
	// proxy, when set, is the gateway handed to the Windows Update session.
	proxy string
	// kind is which of the three kinds this is: nothing for updates that are
	// neither drivers nor optional.
	kind string
	// found, when set, lets the three kinds share one search.
	found *winSearch
}

// windowsUpdateKinds are the three kinds Windows Update's updates are
// sorted into, which share one search: it takes minutes on some machines.
func windowsUpdateKinds(x hostos.Executor, proxy string) (winUpdateProvider, winUpdateProvider, winUpdateProvider) {
	s := &winSearch{}
	return winUpdateProvider{x, proxy, "", s}, winUpdateProvider{x, proxy, model.WindowsDriverKind, s}, winUpdateProvider{x, proxy, model.WindowsOptionalKind, s}
}

// winSearch is what the last search printed. Each kind takes it once, so
// that a kind that asks again gets a new search, as does anything asked
// after an install or some minutes later.
type winSearch struct {
	mu    sync.Mutex
	out   string
	at    time.Time
	taken map[string]bool
}

func (p winUpdateProvider) search(ctx context.Context) (string, error) {
	run := func() (string, error) { return hostos.Powershell(ctx, p.x, winUpdateScan, p.through()...) }
	s := p.found
	if s == nil {
		return run()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.taken == nil || s.taken[p.Name()] || time.Since(s.at) > 5*time.Minute {
		out, err := run()
		if err != nil {
			s.taken = nil
			return "", err
		}
		s.out, s.at, s.taken = out, time.Now(), map[string]bool{}
	}
	s.taken[p.Name()] = true
	return s.out, nil
}

// The Windows Update Agent lets a caller give one session a proxy: the
// searches, downloads and installations made through that session are
// meant to use it, and nothing on the machine is changed. Microsoft's
// reference says the interface is not supported from Windows 10 and
// Windows Server 2016 on, where the agent uses the machine's own proxy
// setting, and a Windows 11 machine bears that out: with the proxy set, a
// search still connected straight to Microsoft. So the proxy is set for the
// versions that honor it, and the log says once what the others do.
// Setting it needs administrative rights; without them the session is used
// as it is.
const winUpdateSession = `
$session = New-Object -ComObject Microsoft.Update.Session
if ($Proxy) {
    try {
        $web = New-Object -ComObject Microsoft.Update.WebProxy
        $web.AutoDetect = $false
        $web.Address = $Proxy
        $session.WebProxy = $web
    } catch { }
}
`

var winUpdateGatewayTold sync.Once

// through returns the arguments that hand a script the gateway, and says
// once in the log what Windows Update makes of it.
func (p winUpdateProvider) through() []string {
	if p.proxy == "" {
		return nil
	}
	winUpdateGatewayTold.Do(func() {
		logs.Logf("warn", "Windows Update is given the gateway for its session, but from Windows 10 and Windows Server 2016 on it ignores a proxy given that way and uses the machine's own proxy setting. Unless that setting points at the gateway, Windows Update's searches and downloads go out directly", "gateway", p.proxy)
	})
	return []string{"-Proxy", p.proxy}
}

func (p winUpdateProvider) Name() string {
	if p.kind != "" {
		return p.kind
	}
	return "windows-update"
}

// Present is true on Windows, and through a connection to a Windows machine.
func (p winUpdateProvider) Present(context.Context) bool {
	_, far := p.x.(FarWindows)
	return far || runtime.GOOS == "windows"
}

// Each pending update is printed as: identity, security or not, article
// number, Microsoft's severity rating, the CVE numbers it fixes joined by
// commas, how installing it behaves about a restart, whether it is waiting
// for one now, title, and whether it is a driver or an optional update,
// separated by tabs. A driver is what IUpdate.Type calls utDriver (2), and
// an optional update is what IUpdate3.BrowseOnly marks ("BrowseOnly=1 finds
// updates that are considered optional", the page of
// IUpdateSearcher::Search). Windows Update states the severity
// and the CVE numbers for some updates and not for others.
//
// The restart behavior is the update's own record in the Windows Update
// Agent, InstallationBehavior.RebootBehavior: 0 never requires a restart,
// 1 always requires one, 2 can request one. The record can be missing, and
// then nothing is printed for it. RebootRequired is true for an update that
// is installed and needs a restart to finish.
//
// Criteria is what to search for. The agent never gives one; a capture of
// the installed updates, for the tests, does.
const winUpdateScan = `
param([string]$Criteria = 'IsInstalled=0 and IsHidden=0', [string]$Proxy = '')
$ErrorActionPreference = 'Stop'
$tab = [char]9
` + winUpdateSession + `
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
    $behavior = $u.InstallationBehavior
    if ($behavior) { $restart = [int]$behavior.RebootBehavior }
    $waiting = $false
    try { $waiting = [bool]$u.RebootRequired } catch { }
    $sort = ''
    if ([int]$u.Type -eq 2) { $sort = 'driver' } elseif ($u.BrowseOnly) { $sort = 'optional' }
    ($u.Identity.UpdateID, $security, $kb, $u.MsrcSeverity, ($cves -join ','), $restart, $waiting, ($u.Title -replace '\s+', ' '), $sort) -join $tab
}
`

func (p winUpdateProvider) Scan(ctx context.Context) ([]model.Update, error) {
	out, err := p.search(ctx)
	if err != nil {
		return nil, err
	}
	var mine []model.Update
	for _, u := range parseWinUpdates(out) {
		if u.Provider == p.Name() {
			mine = append(mine, u)
		}
	}
	return mine, nil
}

// parseWinUpdates reads what the scan script printed.
//
// An update is known by its identity, not its title: Windows Update's own
// pages call the title "the localized title of the update" and the
// identity "the unique identifier of the update". Two updates in one list
// that share a title are given names that tell them apart.
func parseWinUpdates(out string) []model.Update {
	var found []model.Update
	var marks []string
	shared := map[string]int{}
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Split(strings.TrimRight(line, "\r"), "\t"); (len(f) == 8 || len(f) == 9) && len(f[0]) >= 8 && f[2] != "" {
			shared[f[7]+"\t"+f[2]]++
		}
	}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimRight(line, "\r"), "\t")
		if len(f) != 8 && len(f) != 9 || len(f[0]) < 8 {
			continue
		}
		target := f[2]
		if target == "" {
			target = "update " + f[0][:8]
		}
		ids := TidyCVEs(strings.Split(f[4], ","))
		kind := "windows-update"
		if len(f) == 9 && f[8] == "driver" {
			kind = model.WindowsDriverKind
		} else if len(f) == 9 && f[8] == "optional" {
			kind = model.WindowsOptionalKind
		}
		found = append(found, model.Update{Provider: kind, Name: f[7], Target: target, Security: f[1] == "True" || len(ids) > 0, CVEs: ids, Severity: SeverityOf(f[3]), Restart: winRestart(f[5], f[6])})
		// The article number tells two of one title apart, unless they
		// share that as well; the identity always does.
		mark := "update " + f[0][:8]
		if f[2] != "" && shared[f[7]+"\t"+f[2]] == 1 {
			mark = f[2]
		}
		marks = append(marks, mark)
	}
	winApart(found, marks)
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	return found
}

// winApart gives each Windows update that shares its title with another in
// the list a name of its own: the title with its mark after it in brackets,
// where the mark is the article number or a short form of the identity.
// Two that share the mark as well are one update named twice and are left
// alike. A title nothing else shares stays as it is, so the name a person
// reads is the title wherever that is enough. The install script knows the
// same forms.
func winApart(updates []model.Update, marks []string) {
	titled := map[string][]int{}
	for i, u := range updates {
		if model.IsWindowsUpdate(u.Provider) {
			titled[u.Name] = append(titled[u.Name], i)
		}
	}
	for _, group := range titled {
		differ := false
		for _, i := range group[1:] {
			differ = differ || marks[i] != marks[group[0]]
		}
		if !differ {
			continue
		}
		for _, i := range group {
			if marks[i] != "" {
				updates[i].Name += " (" + marks[i] + ")"
			}
		}
	}
}

// winRestart turns Windows Update's record of an update into what it says
// about restarting. Anything the record does not say stays unsaid.
func winRestart(behavior, waiting string) string {
	if waiting == "True" {
		return "pending"
	}
	switch behavior {
	case "0":
		return "never"
	case "1":
		return "always"
	case "2":
		return "may"
	}
	return ""
}

// The install script is given the names to install, one per line, in a
// file. It downloads them, installs them and prints each result. A name is
// a title, or a title with the article number or the short identity after
// it in brackets, which is how two updates of one title are told apart:
// such a name installs the one it names and not the other.
const winUpdateApply = `
param([string]$List, [string]$Proxy = '')
$ErrorActionPreference = 'Stop'
$wanted = Get-Content -LiteralPath $List -Encoding UTF8
` + winUpdateSession + `
$found = $session.CreateUpdateSearcher().Search('IsInstalled=0 and IsHidden=0')
$chosen = New-Object -ComObject Microsoft.Update.UpdateColl
foreach ($u in $found.Updates) {
    $title = ($u.Title -replace '\s+', ' ')
    $names = @($title, ($title + ' (update ' + $u.Identity.UpdateID.Substring(0, 8) + ')'))
    foreach ($k in $u.KBArticleIDs) { $names += ($title + ' (KB' + $k + ')'); break }
    $is = $false
    foreach ($n in $names) { if ($wanted -contains $n) { $is = $true } }
    if ($is) {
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

func (p winUpdateProvider) Apply(ctx context.Context, updates []model.Update) error {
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
	if s := p.found; s != nil {
		defer func() {
			s.mu.Lock()
			s.taken = nil
			s.mu.Unlock()
		}()
	}
	_, err = p.x.Run(Joined(ctx), "powershell", append([]string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", script.Name(), "-List", list.Name()}, p.through()...)...)
	return err
}

// WingetProvider is the Windows Package Manager: applications installed
// from its sources or recognized by it.
type WingetProvider struct {
	x hostos.Executor
	// proxy, when set, is the gateway winget is asked to go through.
	proxy string
}

var wingetGatewayTold sync.Once

// winget runs winget, through the gateway when there is one and winget
// will take it. winget has an argument that sets a proxy for one run and
// changes nothing on the machine, but refuses it until an administrator
// has allowed it, so its settings are asked first. The permission is kept
// for each account: allowed for the system account, a signed-in
// administrator's winget still read it as refused, so it has to be given
// as the account the agent runs as.
//
// Not everything winget does follows the argument. On a Windows 11 machine
// a listing that refreshed its sources fetched the package index through
// the gateway and, in the same run, also connected straight to one other
// address on port 443, which was not identified.
func (p WingetProvider) winget(ctx context.Context, args ...string) (string, error) {
	if p.proxy != "" && p.takesProxy(ctx) {
		args = append(args, "--proxy", p.proxy)
	}
	return p.x.Run(ctx, wingetPath(), args...)
}

// wingetCannotStart reports the one failure that means winget itself never
// ran: it ended at once with status 0xc0000135, which is Windows saying a
// file the program needs was not found. On a server as installed that file
// is the Microsoft Visual C++ runtime: winget gets it from its own package
// when a signed-in person starts it, and not when the system account does,
// which is how an agent runs.
func wingetCannotStart(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "0xc0000135")
}

// takesProxy asks winget whether it will take the gateway, and says once in
// the log when it will not.
func (p WingetProvider) takesProxy(ctx context.Context) bool {
	settings, _ := p.x.Run(unjoined(ctx), wingetPath(), "settings", "export")
	if wingetTakesProxy(settings) {
		return true
	}
	wingetGatewayTold.Do(func() {
		logs.Logf("warn", "winget is not going through the gateway: it refuses a proxy for one run on this machine. An agent run by the system account allows it, unless a policy of yours, "+wingetPolicyValue+", forbids it; for one account alone an administrator allows it by running, as that account: winget settings --enable ProxyCommandLineOptions. Until then winget goes out directly", "gateway", p.proxy)
	})
	return false
}

// TellGateway says at start, before a scan keeps the log quiet, what
// Windows Update and winget on this machine make of the gateway. Without a
// gateway, and on a machine with neither, it says and does nothing.
func TellGateway(ctx context.Context, list []Provider) {
	for _, p := range list {
		switch p := p.(type) {
		case winUpdateProvider:
			if p.Present(ctx) {
				p.through()
			}
		case WingetProvider:
			if p.proxy != "" && p.Present(ctx) {
				p.takesProxy(ctx)
			}
		}
	}
}

// wingetTakesProxy reads what "winget settings export" printed and reports
// whether an administrator has allowed a proxy to be given on the command
// line. Anything that cannot be read means no.
func wingetTakesProxy(settings string) bool {
	var s struct {
		Admin struct {
			Proxy bool `json:"ProxyCommandLineOptions"`
		} `json:"adminSettings"`
	}
	start := strings.Index(settings, "{")
	return start >= 0 && json.Unmarshal([]byte(settings[start:]), &s) == nil && s.Admin.Proxy
}

func (WingetProvider) Name() string { return "winget" }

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

func (WingetProvider) Present(context.Context) bool { return wingetPath() != "" }

func (p WingetProvider) Scan(ctx context.Context) ([]model.Update, error) {
	out, err := p.winget(ctx, "upgrade", "--include-unknown", "--accept-source-agreements", "--disable-interactivity")
	if wingetCannotStart(err) {
		logs.Logf("info", "winget was asked through its PowerShell module for what has an update", "why", wingetModuleWhy)
		return p.moduleScan(ctx)
	}
	return wingetAnswer(out, err)
}

// wingetAnswer reads what "winget upgrade" printed and how it ended.
func wingetAnswer(out string, err error) ([]model.Update, error) {
	found := parseWinget(out)
	if said := wingetSourceFailed(out); said != "" {
		return found, errors.New(wingetPartial + said)
	}
	if len(found) == 0 && !wingetSaysNone(out) {
		if err != nil {
			return nil, err
		}
		return nil, errors.New(wingetUnread + strconv.Quote(text.Clip(strings.Join(strings.Fields(out), " "), 200)))
	}
	return found, nil
}

// wingetPartial and wingetUnread begin what a person is told when winget's
// answer is not the whole answer, or is none that is known here.
const (
	wingetPartial = "what is listed for winget may not be everything, because winget could not use one of its sources. The next scan asks again; if it stays, run this as an administrator on the machine: winget source reset --force. winget said: "
	wingetUnread  = "winget answered with neither a list of updates nor word that there are none, so whether any are pending is not known. winget said: "
)

// wingetSourceFailed is the line in which winget says that it could not ask
// one of its sources, or could not bring its copy of one up to date, or
// nothing. winget goes on without that source and ends without an error:
// seen on a Windows 11 machine, where winget 1.29.380 said "Failed when
// searching source; results will not be included: winget", then "No
// installed package found matching input criteria.", and ended with status
// 0, while a machine beside it had seven updates. The words are the ones in
// winget's own list of messages (SearchFailureWarning, SearchFailureError,
// SourceOpenWithFailedUpdate, SourceOpenFailedSuggestion and two more).
func wingetSourceFailed(out string) string {
	for _, line := range strings.Split(out, "\n") {
		for _, words := range []string{"Failed when searching source", "Failed in attempting to update the source",
			"Failed when opening source", "Failed to open the predefined source", "Failed to open the source", "Failed to open one or more sources"} {
			// A progress spinner can leave fragments before the words.
			if i := strings.Index(line, words); i >= 0 {
				return strings.TrimSpace(line[i:])
			}
		}
	}
	return ""
}

// wingetSaysNone reports whether winget said in words that nothing has an
// update, as its list of messages has them. Any other answer without a list
// is one that was not understood, such as a list in another language, and
// is never taken to mean that nothing is pending.
func wingetSaysNone(out string) bool {
	for _, words := range []string{"No installed package found", "No applicable upgrade found", "No available upgrade found",
		"No newer package versions are available", "have pins that prevent upgrade", "have a pin that needs to be removed"} {
		if strings.Contains(out, words) {
			return true
		}
	}
	return false
}

// Refresh asks winget to fetch its index. What winget answers proves
// nothing: kept off the network, winget 1.30.320 gave up on it and ended
// with status 0, and on other machines it said "Done" and left an index
// months old. ListMade is what tells.
func (p WingetProvider) Refresh(ctx context.Context) error {
	_, err := p.winget(ctx, "source", "update", "--name", "winget", "--disable-interactivity")
	if wingetCannotStart(err) {
		// The module fetches the index by itself when it is asked for a list.
		return nil
	}
	return err
}

// ListMade reads when winget's index was made out of the index's version,
// which is its date: 2026.1223.2305.49. For the system account winget keeps
// the index as one package file, which is a zip file with a manifest. For
// an account a person signs in with, it is an installed package, whose
// folder is named for its version.
func (WingetProvider) ListMade(context.Context) (time.Time, bool) {
	const name = "Microsoft.Winget.Source"
	var newest time.Time
	see := func(version string) {
		if t, ok := wingetIndexDay(version); ok && t.After(newest) {
			newest = t
		}
	}
	system := strings.EqualFold(filepath.Base(filepath.Dir(filepath.Dir(os.Getenv("LOCALAPPDATA")))), "systemprofile")
	if system {
		see(wingetIndexVersion(filepath.Join(os.Getenv("LOCALAPPDATA"), "Microsoft", "WinGet", "State", "defaultState", "Microsoft.PreIndexed.Package", name+"_8wekyb3d8bbwe", "source.msix")))
	} else {
		found, _ := filepath.Glob(filepath.Join(os.Getenv("ProgramFiles"), "WindowsApps", name+"_*"))
		for _, f := range found {
			see(strings.SplitN(strings.TrimPrefix(filepath.Base(f), name+"_"), "_", 2)[0])
		}
	}
	return newest, !newest.IsZero()
}

// wingetIndexVersion is the version in the manifest of a package file.
func wingetIndexVersion(file string) string {
	z, err := zip.OpenReader(file)
	if err != nil {
		return ""
	}
	defer z.Close()
	f, err := z.Open("AppxManifest.xml")
	if err != nil {
		return ""
	}
	defer f.Close()
	var m struct {
		Identity struct {
			Version string `xml:"Version,attr"`
		} `xml:"Identity"`
	}
	if xml.NewDecoder(io.LimitReader(f, 1<<20)).Decode(&m) != nil {
		return ""
	}
	return m.Identity.Version
}

// wingetIndexDay reads the day out of the index's version: the year, then
// the month and the day in one number, so that 7 February is 207.
func wingetIndexDay(version string) (time.Time, bool) {
	part := strings.Split(version, ".")
	if len(part) != 4 {
		return time.Time{}, false
	}
	year, err := strconv.Atoi(part[0])
	day, err2 := strconv.Atoi(part[1])
	if err != nil || err2 != nil || year < 2020 || day < 101 || day > 1231 {
		return time.Time{}, false
	}
	t := time.Date(year, time.Month(day/100), day%100, 0, 0, 0, 0, time.UTC)
	return t, t.Day() == day%100
}

// parseWinget reads winget's table. The columns are found from where their
// headings start, because names contain spaces.
func parseWinget(out string) []model.Update {
	var found []model.Update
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
		wide := wingetWidth(line)
		if wide <= avail || strings.TrimSpace(line) == "" {
			inTable = strings.TrimSpace(line) != "" && inTable && wide > avail
			continue
		}
		end := wide
		if src > avail && src < wide {
			end = src
		}
		u := model.Update{
			Provider: "winget",
			Name:     strings.TrimSpace(wingetColumns(line, id, ver)),
			Current:  strings.TrimSpace(wingetColumns(line, ver, avail)),
			Target:   strings.TrimSpace(wingetColumns(line, avail, end)),
		}
		if u.Name == "" || u.Target == "" || strings.Contains(u.Name, " ") {
			continue
		}
		// winget shortens the widest column to fit its table and ends what
		// it cut with an ellipsis. A cut identifier names no package.
		if strings.HasSuffix(u.Name, "…") {
			u.Blocked = wingetCutShort
		}
		found = append(found, u)
	}
	return found
}

// wingetCutShort is what a person is told of an update whose identifier
// winget did not print whole.
const wingetCutShort = "winget shortened this application's identifier to fit its listing, so it cannot be named for an install from here. To update it, on the machine: winget upgrade, and name the application"

// A row of winget's table is laid out in columns of the screen, not in
// bytes or in characters: the ellipsis that ends a shortened name is three
// bytes and one column, and a character of Chinese, Japanese or Korean
// writing is one character and two columns. Read by bytes, every column
// after a shortened name starts two bytes late, and winget 1.28 shortens
// names whenever its table is wider than 120 columns, a pipe or not: on a
// Windows 11 machine two of five updates were lost that way.

// wingetWidth is how many columns of the screen a line takes.
func wingetWidth(line string) int {
	n := 0
	for _, r := range line {
		n += wingetRuneWidth(r)
	}
	return n
}

// wingetColumns returns what a line holds from one column of the screen up
// to another.
func wingetColumns(line string, from, to int) string {
	var b strings.Builder
	at := 0
	for _, r := range line {
		if at >= to {
			break
		}
		if at >= from {
			b.WriteRune(r)
		}
		at += wingetRuneWidth(r)
	}
	return b.String()
}

// wingetRuneWidth is the columns one character takes: two for the blocks
// of wide East Asian characters, one for everything else.
func wingetRuneWidth(r rune) int {
	switch {
	case r >= 0x1100 && r <= 0x115F, r >= 0x2E80 && r <= 0xA4CF, r >= 0xAC00 && r <= 0xD7A3,
		r >= 0xF900 && r <= 0xFAFF, r >= 0xFE30 && r <= 0xFE4F, r >= 0xFF00 && r <= 0xFF60, r >= 0xFFE0 && r <= 0xFFE6:
		return 2
	}
	return 1
}

func (p WingetProvider) Apply(ctx context.Context, updates []model.Update) error {
	var first error
	for i, u := range updates {
		_, err := p.winget(Joined(ctx), "upgrade", "--id", u.Name, "--exact", "--silent",
			"--accept-package-agreements", "--accept-source-agreements", "--disable-interactivity")
		if wingetCannotStart(err) {
			// winget never ran, so nothing was installed by it: this update
			// and the rest go the other way.
			logs.Logf("info", "winget was asked through its PowerShell module to install", "updates", len(updates)-i, "why", wingetModuleWhy)
			if err := p.moduleApply(ctx, updates[i:]); err != nil && first == nil {
				first = err
			}
			break
		}
		if err != nil && first == nil {
			first = fmt.Errorf("%s: %w", u.Name, err)
		}
	}
	return first
}

// Where winget cannot start, its publisher has another way in. winget is a
// packaged application, which Windows registers for a person's account and
// never for the system account, so Microsoft's troubleshooting page says
// the winget command is not supported from the system account and that its
// PowerShell module, Microsoft.WinGet.Client, can be used there. The module
// refuses to work from the system account under the Windows PowerShell that
// comes with Windows, so it is asked through PowerShell 7. Neither comes
// with Windows Server, and the agent installs neither: it says what is
// missing. Seen on a Windows Server 2025 as installed, where winget ended
// with status 0xc0000135 and the module, once there, listed the update.
//
// The module has no way to be given a proxy for one run, so with a gateway
// set its connections go out as the machine itself would make them, which
// the log says once.
var wingetModuleGatewayTold sync.Once

// pwshPath finds PowerShell 7: where its installer puts it, and then on the
// path. Empty means it is not installed. A test puts its own in.
var pwshPath = func() string {
	root := os.Getenv("ProgramFiles")
	if root == "" {
		root = `C:\Program Files`
	}
	at := filepath.Join(root, "PowerShell", "7", "pwsh.exe")
	if _, err := os.Stat(at); err == nil {
		return at
	}
	if p, err := exec.LookPath("pwsh"); err == nil {
		return p
	}
	return ""
}

// The words for each thing that can be missing say what to install, in the
// order to install it. The command is the one Microsoft's page for winget
// gives for installing the module for every account.
const (
	wingetModuleInstall = "Install-Module -Name Microsoft.WinGet.Client -Scope AllUsers -Repository PSGallery"
	wingetNeedsPwsh     = "winget could not start on this machine as this agent runs it, which its publisher does not support for the system account. What it supports there needs two things from Microsoft that are not installed: PowerShell 7 (its installer for Windows), and then the module Microsoft.WinGet.Client, which an administrator installs in PowerShell 7 with: " + wingetModuleInstall + ". Other kinds of update were still checked"
	wingetNeedsModule   = "winget could not start on this machine as this agent runs it, which its publisher does not support for the system account. What it supports there is its PowerShell module, which is not installed: an administrator installs it in PowerShell 7 with: " + wingetModuleInstall + ". Other kinds of update were still checked"
)

// wingetModuleWhy is what the log gives as the reason each time winget is
// asked the other way, so that a reader of the log knows which way a scan
// or an install went without turning on the record of every command.
const wingetModuleWhy = "winget itself could not start as this agent runs it (status 0xc0000135), which its publisher does not support for the system account"

// Both scripts end every answer with a line of their own, so that an answer
// cut short is never read as "nothing to do", and say in a line of their
// own when the module is not there.
const (
	wingetModuleAbsent = "patchbreech-winget: no module"
	wingetModuleDone   = "patchbreech-winget: done"
)

// Each package with an update is printed as: the word update, its
// identifier, the installed version, the newest available version, its
// source and its name, separated by tabs. The module lists the available
// versions newest first.
//
// The module says a package has an update only when it would install one:
// in winget's own source that is a newer version that no pin holds back,
// a pin of the person's or the package's own wish to be upgraded only when
// named, and that has an installer fitting how the package is installed.
// "winget upgrade" lists by version alone, so it shows packages the module
// passes over, and a machine with such a package would be called up to
// date here and behind there. So a package the module does not offer,
// whose newest listed version is above the installed one by winget's own
// comparison, is printed too, with the word held in place of update. Seen
// on a Windows Server 2025: Microsoft Edge at 143 with 155 listed and no
// update offered, until Edge updated itself.
const wingetModuleScan = `
$ErrorActionPreference = 'Stop'
$tab = [char]9
if (-not (Get-Module -ListAvailable -Name Microsoft.WinGet.Client)) { '` + wingetModuleAbsent + `'; exit 0 }
Import-Module Microsoft.WinGet.Client
foreach ($p in Get-WinGetPackage) {
    $new = @($p.AvailableVersions)[0]
    $word = ''
    if ($p.IsUpdateAvailable) { $word = 'update' }
    elseif ($new) {
        # A version winget cannot compare is no reason to end the listing.
        try { if ("$($p.CompareToVersion($new))" -eq 'Lesser') { $word = 'held' } } catch { }
    }
    if (-not $word) { continue }
    $line = foreach ($v in $word, $p.Id, $p.InstalledVersion, $new, $p.Source, $p.Name) { "$v" -replace '\s+', ' ' }
    $line -join $tab
}
'` + wingetModuleDone + `'
`

// wingetHeld is what a person is told of an update winget lists and does
// not offer. It cannot say which of the reasons applies: the module does
// not say. A pin is said to be the agent's account's, because winget keeps
// a pin for the account that made it, and a person who reads only "pinned"
// looks under their own account, where a pin holds nothing back here. The
// words are held to the 255 characters a portal keeps of why an update is
// not offered: longer, their end, which is what to do, was cut off.
const wingetHeld = "winget lists a newer version and does not offer it: the package is pinned for the account the agent runs as, asks to be updated only when named, or has no installer matching how it was installed. It may update itself. By hand: winget upgrade, naming it"

// The install script is given the updates to install in a file, one per
// line as the identifier, a tab, and the version it is to reach, so that
// neither is ever part of the script or of a command line. Each is matched
// exactly and installed without questions. There is no rehearsal, and none
// is to be added: the module's reference says that with WhatIf "the cmdlet
// isn't run", and Update-WinGetPackage 1.29.380, given WhatIf, installed
// the update all the same.
//
// What the module answers is not taken as what happened. After each
// install the script asks the module for the package again and prints what
// is there now: the word result, the identifier, the module's status (Ok
// when it says it worked), whether a restart is needed, the installer's
// own error number, the version installed now, and how that version stands
// to the one asked for by winget's own comparison (Lesser, Equal, Greater
// or Unknown, or gone when the package is no longer listed), separated by
// tabs. An install counts only when the status is Ok and the package is
// there at the version asked for or above it.
//
// That check is here because a job once said done for an update that never
// happened. Windows Terminal, a packaged application, was offered at
// 1.24.12741.0 with 1.25.2733.0 listed, on a Windows Server 2025 where
// only the system account had a copy of it. The install put the new
// version on the disk and Windows then refused to register it "because the
// Local System account is not allowed to perform this operation" (its app
// deployment log, event 708, then error 0x80073CF9), winget took it off
// again, and the copy the update was for went with it. The module answers
// InvalidOptions with error 2147942487 for that, which is 0x80070057. The
// package being gone, the next scan no longer listed the update, which is
// how an installed update looks. testdata/winget-msix-system-events.txt is
// what Windows logged.
//
// From the system account every update is asked for first for the whole
// machine (Scope System), and only when the package has no installer for
// that, which the module answers as NoApplicableInstallers or
// NoApplicableUpgrade before anything is fetched, as it was asked before,
// with no scope. A packaged application can be installed from the system
// account in no other way: asked for the machine, winget puts it on the
// disk and provisions it for every account, and Windows registers it for
// each person at their next sign-in; asked for with no scope, winget tries
// to register it for the system account, which Windows refuses. Seen on
// the same server with Windows Terminal 1.25.2733.0, the same file. An
// installer that is not a packaged application and installs for the
// machine is what an agent running as the system account wants in any
// case. The last field of the result says which way the answer came from:
// machine or any.
const wingetModuleApply = `
param([string]$List)
$ErrorActionPreference = 'Stop'
$tab = [char]9
if (-not (Get-Module -ListAvailable -Name Microsoft.WinGet.Client)) { '` + wingetModuleAbsent + `'; exit 0 }
Import-Module Microsoft.WinGet.Client
$system = [System.Security.Principal.WindowsIdentity]::GetCurrent().IsSystem
foreach ($line in (Get-Content -LiteralPath $List -Encoding UTF8)) {
    $id, $target = $line -split $tab, 2
    if (-not $id) { continue }
    $ways = @('any')
    if ($system) { $ways = 'machine', 'any' }
    foreach ($way in $ways) {
        try {
            if ($way -eq 'machine') { $r = Update-WinGetPackage -Id $id -MatchOption Equals -Mode Silent -Scope System }
            else { $r = Update-WinGetPackage -Id $id -MatchOption Equals -Mode Silent }
            if ($r) { $said = "$($r.Status)", "$($r.RebootRequired)", "$($r.InstallerErrorCode)" }
            else { $said = 'NoAnswer', 'False', '0' }
        } catch {
            $said = ('Failed: ' + ("$($_.Exception.Message)" -replace '\s+', ' ')), 'False', '0'
        }
        if ($said[0] -notin 'NoApplicableInstallers', 'NoApplicableUpgrade') { break }
    }
    $have, $stands = '', 'gone'
    try {
        $now = @(Get-WinGetPackage -Id $id -MatchOption Equals)[0]
        if ($now) {
            $have = "$($now.InstalledVersion)" -replace '\s+', ' '
            $stands = 'Unknown'
            if ($target) { $stands = "$($now.CompareToVersion($target))" }
        }
    } catch { $stands = 'Unknown' }
    (@('result', $id) + $said + @($have, $stands, $way)) -join $tab
}
'` + wingetModuleDone + `'
`

// module runs one of the two scripts with PowerShell 7 and returns what it
// printed, or the words for what is missing.
func (p WingetProvider) module(ctx context.Context, script string, args ...string) (string, error) {
	pwsh := pwshPath()
	if pwsh == "" {
		return "", fmt.Errorf("%s", wingetNeedsPwsh)
	}
	if p.proxy != "" {
		wingetModuleGatewayTold.Do(func() {
			logs.Logf("warn", "winget is asked through its PowerShell module on this machine, and the module cannot be given a proxy for one run: its connections go out as the machine's own proxy setting sends them, not through the gateway", "gateway", p.proxy)
		})
	}
	f, err := os.CreateTemp("", "patchbreech-*.ps1")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	f.WriteString(script)
	f.Close()
	out, err := p.x.Run(ctx, pwsh, append([]string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", f.Name()}, args...)...)
	if hasLine(out, wingetModuleAbsent) {
		return "", fmt.Errorf("%s", wingetNeedsModule)
	}
	if err != nil {
		return out, fmt.Errorf("winget's PowerShell module: %w", err)
	}
	if !hasLine(out, wingetModuleDone) {
		return out, fmt.Errorf("winget's PowerShell module gave an answer that was cut short")
	}
	return out, nil
}

// hasLine reports whether one whole line of out is exactly line.
func hasLine(out, line string) bool {
	for _, l := range strings.Split(out, "\n") {
		if strings.TrimRight(l, "\r") == line {
			return true
		}
	}
	return false
}

func (p WingetProvider) moduleScan(ctx context.Context) ([]model.Update, error) {
	out, err := p.module(ctx, wingetModuleScan)
	if err != nil {
		return nil, err
	}
	return parseWingetModule(out), nil
}

// parseWingetModule reads what the scan script printed.
func parseWingetModule(out string) []model.Update {
	var found []model.Update
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimRight(line, "\r"), "\t")
		if len(f) != 6 || f[1] == "" || f[3] == "" {
			continue
		}
		switch f[0] {
		case "update":
			found = append(found, model.Update{Provider: "winget", Name: f[1], Current: f[2], Target: f[3]})
		case "held":
			found = append(found, model.Update{Provider: "winget", Name: f[1], Current: f[2], Target: f[3], Blocked: wingetHeld})
		}
	}
	return found
}

func (p WingetProvider) moduleApply(ctx context.Context, updates []model.Update) error {
	list, err := os.CreateTemp("", "patchbreech-*.txt")
	if err != nil {
		return err
	}
	defer os.Remove(list.Name())
	for _, u := range updates {
		// One identifier is one line. No package has an identifier with a
		// line break in it, and one that did would be read as two.
		if strings.ContainsAny(u.Name, "\r\n\t") {
			list.Close()
			return fmt.Errorf("%q is not a package identifier", u.Name)
		}
		// The version is the scan's own word, made one line of.
		fmt.Fprintln(list, u.Name+"\t"+strings.Join(strings.Fields(u.Target), " "))
	}
	list.Close()
	out, err := p.module(ctx, wingetModuleApply, "-List", list.Name())
	if err != nil {
		return err
	}
	return wingetModuleResults(out, updates)
}

// wingetModuleResults reads what the install script printed and returns
// every update that was not installed, each with why, or nothing when all
// were. An update is installed when the module said Ok of it and the
// package is there afterward at the version asked for or above it. Where
// winget cannot compare the two versions, the module's Ok is taken.
func wingetModuleResults(out string, updates []model.Update) error {
	failed := notInstalled{}
	said := map[string][]string{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimRight(line, "\r"), "\t")
		if len(f) == 8 && f[0] == "result" {
			said[f[1]] = f[2:]
		}
	}
	for _, u := range updates {
		f, ok := said[u.Name]
		if !ok {
			failed[u.Name] = "winget's PowerShell module said nothing of it"
			continue
		}
		status, code, have, stands := f[0], f[2], f[3], f[4]
		switch {
		case status != "Ok":
			failed[u.Name] = wingetRefused(status, code)
		case stands == "gone":
			failed[u.Name] = "winget's PowerShell module answered Ok, and the package is no longer on this machine as this agent sees it, so the update was not installed"
		case stands == "Lesser":
			failed[u.Name] = "winget's PowerShell module answered Ok, and the package is still at " + have + ", so the update to " + u.Target + " was not installed"
		}
	}
	if len(failed) == 0 {
		return nil
	}
	return failed
}

// wingetRefused puts what the module answered for a failed install into
// words. One answer is known for what it means: InvalidOptions with error
// 2147942487 (0x80070057) is what the module gives when Windows will not
// register a packaged application for the account that asked, which for
// the system account it never will.
func wingetRefused(status, code string) string {
	if code == "2147942487" {
		return "winget's PowerShell module answered " + status + " (error 0x80070057). For a packaged application this is Windows refusing to register it for the system account, which is how this agent runs; nothing was installed. Update it on the machine, signed in as a person: winget upgrade, naming the package"
	}
	if code != "" && code != "0" {
		return "winget's PowerShell module answered " + status + " (installer error " + code + ")"
	}
	return "winget's PowerShell module answered " + status
}

// notInstalled is what an install answers when it knows itself which
// updates were not installed, each with why. A job takes its word for
// those over a scan that no longer lists them: an update whose package a
// failed install removed is no longer listed, and is not installed.
type notInstalled map[string]string

func (n notInstalled) Error() string {
	names := make([]string, 0, len(n))
	for name := range n {
		names = append(names, name)
	}
	sort.Strings(names)
	parts := make([]string, 0, len(names))
	for _, name := range names {
		parts = append(parts, name+": "+n[name])
	}
	return strings.Join(parts, "; ")
}
