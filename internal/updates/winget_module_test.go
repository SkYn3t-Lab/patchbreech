// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// noWinget stands in for a machine whose winget cannot start: every run of
// anything but PowerShell 7 ends as Windows ends a program that lacks a
// file, and PowerShell 7 answers with what the test gives it. It keeps each
// command, the script it was handed and the list it was handed, read
// before either is removed.
type noWinget struct {
	answer  string
	fails   error
	calls   [][]string
	scripts []string
	lists   []string
}

const pretendPwsh = `C:\Program Files\PowerShell\7\pwsh.exe`

func (m *noWinget) Run(_ context.Context, name string, args ...string) (string, error) {
	m.calls = append(m.calls, append([]string{name}, args...))
	if name != pretendPwsh {
		return "", errors.New("winget.exe: exit status 0xc0000135")
	}
	for i, a := range args {
		if i+1 < len(args) && (a == "-File" || a == "-List") {
			b, _ := os.ReadFile(args[i+1])
			if a == "-File" {
				m.scripts = append(m.scripts, string(b))
			} else {
				m.lists = append(m.lists, string(b))
			}
		}
	}
	return m.answer, m.fails
}

// A packaged application is fetched through the module where winget cannot
// start, and one that has no package is told apart from a failure.
func TestPackagedApplicationThroughTheModule(t *testing.T) {
	old := pwshPath
	pwshPath = func() string { return pretendPwsh }
	defer func() { pwshPath = old }()
	for _, c := range []struct {
		said     string
		packaged bool
		fails    string
	}{
		{"result\tOk\t", true, ""},
		{"result\tNoApplicableInstallers\t", false, ""},
		{"result\tDownloadError\t0x80072ee7", false, "DownloadError 0x80072ee7"},
		{"nothing of use", false, "did not say how it ended"},
	} {
		m := &noWinget{answer: c.said + "\r\n" + wingetModuleDone + "\r\n"}
		packaged, err := WingetProvider{m, ""}.fetchPackaged(context.Background(), "Example.App", `C:\there`)
		if packaged != c.packaged || (err == nil) != (c.fails == "") || err != nil && !strings.Contains(err.Error(), c.fails) {
			t.Errorf("%q: packaged %v, error %v", c.said, packaged, err)
		}
		calls := m.pwshCalls()
		if len(calls) != 1 || !strings.HasSuffix(strings.Join(calls[0], " "), `-Id Example.App -Dir C:\there`) {
			t.Errorf("%q: asked %q", c.said, calls)
		}
	}
	m := &noWinget{answer: "result\tOk\t\n" + wingetModuleDone + "\n"}
	if err := (WingetProvider{m, ""}).installAnew(context.Background(), "Example.App"); err != nil {
		t.Error(err)
	}
	if calls := m.pwshCalls(); len(calls) != 1 || !strings.HasSuffix(strings.Join(calls[0], " "), "-Id Example.App") {
		t.Errorf("asked %q", calls)
	}
}

// pwshCalls returns only the runs of PowerShell 7.
func (m *noWinget) pwshCalls() [][]string {
	var got [][]string
	for _, c := range m.calls {
		if c[0] == pretendPwsh {
			got = append(got, c)
		}
	}
	return got
}

// withPwsh makes the agent find PowerShell 7 at a path, or not at all, for
// one test.
func withPwsh(t *testing.T, at string) {
	was := pwshPath
	pwshPath = func() string { return at }
	t.Cleanup(func() { pwshPath = was })
}

// testdata/winget-module-scan.txt is what the scan script printed, run by
// hand as the system account under PowerShell 7 on a Windows Server 2025
// with the module installed and one update waiting. The second update here
// is made up, with a name that has spaces, to have two.
func TestWingetAsksThroughTheModuleWhenItCannotStart(t *testing.T) {
	raw, err := os.ReadFile("testdata/winget-module-scan.txt")
	if err != nil {
		t.Fatal(err)
	}
	withPwsh(t, pretendPwsh)
	m := &noWinget{answer: string(raw) + "update\tExample.Editor\t1.2\t1.3\twinget\tExample Editor (64 bit)\r\n"}
	// The made-up line comes after the script's last line, which is fine:
	// the last line says the answer is whole, not where it ends.
	got, err := WingetProvider{m, ""}.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []model.Update{
		{Provider: "winget", Name: "Microsoft.EdgeWebView2Runtime", Current: "143.0.3650.139", Target: "155.0.4283.45"},
		{Provider: "winget", Name: "Example.Editor", Current: "1.2", Target: "1.3"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("updates = %+v, want %+v", got, want)
	}
	asked := m.pwshCalls()
	if len(asked) != 1 || len(m.scripts) != 1 || m.scripts[0] != wingetModuleScan {
		t.Fatalf("PowerShell 7 was run %d time(s), with the scan script %v", len(asked), len(m.scripts) == 1 && m.scripts[0] == wingetModuleScan)
	}
	if got := asked[0][1:6]; !reflect.DeepEqual(got, []string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File"}) || len(asked[0]) != 7 {
		t.Errorf("PowerShell 7 was run as %q", asked[0])
	}
}

// A package winget lists a newer version of and the module does not offer
// is reported as an update that is held back, with words a person can act
// on, so that the machine is not called up to date. A job does not choose
// it. The first line here is made up after what a Windows Server 2025
// showed of Microsoft Edge, before Edge updated itself; the second is from
// testdata/winget-module-scan.txt.
func TestWingetModuleReportsWhatIsListedAndNotOffered(t *testing.T) {
	out := "held\tMicrosoft.Edge\t143.0.3650.139\t155.0.4283.45\twinget\tMicrosoft Edge\r\n" +
		"update\tMicrosoft.EdgeWebView2Runtime\t143.0.3650.139\t155.0.4283.45\twinget\tMicrosoft Edge WebView2 Runtime\r\n" +
		"kept\tExample.Other\t1\t2\twinget\tA word this program does not know\r\n" +
		wingetModuleDone + "\r\n"
	withPwsh(t, pretendPwsh)
	got, err := WingetProvider{&noWinget{answer: out}, ""}.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []model.Update{
		{Provider: "winget", Name: "Microsoft.Edge", Current: "143.0.3650.139", Target: "155.0.4283.45", Blocked: wingetHeld},
		{Provider: "winget", Name: "Microsoft.EdgeWebView2Runtime", Current: "143.0.3650.139", Target: "155.0.4283.45"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("updates = %+v, want %+v", got, want)
	}
	// A pin is one account's: the words say whose would hold a package back.
	for _, word := range []string{"winget lists a newer version", "does not offer it", "pinned for the account the agent runs as", "only when named", "no installer matching how it was installed", "update itself", "winget upgrade, naming it"} {
		if !strings.Contains(wingetHeld, word) {
			t.Errorf("the words for a held-back update lack %q", word)
		}
	}
	// A portal keeps 255 characters of why an update is not offered, and
	// the end of these words is what to do: they must arrive whole.
	if kept := text.ClipWords(wingetHeld, BlockedMost); kept != wingetHeld {
		t.Errorf("a portal would keep %d of the %d characters and end at %q", len(kept), len(wingetHeld), kept[len(kept)-30:])
	}
	chosen, blocked, _ := model.Selection{Mode: "all"}.Pick(got)
	if len(chosen) != 1 || chosen[0].Name != "Microsoft.EdgeWebView2Runtime" || len(blocked) != 1 || blocked[0].Name != "Microsoft.Edge" {
		t.Errorf("a job that installs everything chose %+v and left as held back %+v", chosen, blocked)
	}
	for _, want := range []string{"elseif ($new)", "CompareToVersion($new)", "'Lesser'", "'held'"} {
		if !strings.Contains(wingetModuleScan, want) {
			t.Errorf("the scan script lacks %q", want)
		}
	}
}

// A winget that starts is asked as before, and PowerShell 7 is left alone.
func TestWingetThatStartsIsNotAskedThroughTheModule(t *testing.T) {
	withPwsh(t, pretendPwsh)
	r := &recorder{}
	WingetProvider{r, ""}.Scan(context.Background())
	WingetProvider{r, ""}.Apply(context.Background(), []model.Update{{Name: "Git.Git"}})
	for _, c := range r.calls {
		if c[0] == pretendPwsh {
			t.Errorf("PowerShell 7 was run though winget started: %q", c)
		}
	}
}

func TestWingetSaysWhatToInstallWhenTheModuleIsNotThere(t *testing.T) {
	ctx := context.Background()

	withPwsh(t, pretendPwsh)
	m := &noWinget{answer: wingetModuleAbsent + "\r\n"}
	_, err := WingetProvider{m, ""}.Scan(ctx)
	for _, want := range []string{"winget could not start", "Microsoft.WinGet.Client", "Install-Module -Name Microsoft.WinGet.Client -Scope AllUsers -Repository PSGallery", "Other kinds of update were still checked"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("with the module missing, the words lack %q: %v", want, err)
		}
	}
	if err != nil && (strings.Contains(err.Error(), "0xc0000135") || strings.Contains(err.Error(), "its installer for Windows")) {
		t.Errorf("with only the module missing, the words carry the bare status or ask for PowerShell 7 again: %v", err)
	}
	if err := (WingetProvider{m, ""}).Apply(ctx, []model.Update{{Name: "Git.Git"}}); err == nil || !strings.Contains(err.Error(), "Install-Module") {
		t.Errorf("an install with the module missing said: %v", err)
	}

	withPwsh(t, "")
	m = &noWinget{}
	_, err = WingetProvider{m, ""}.Scan(ctx)
	for _, want := range []string{"winget could not start", "PowerShell 7", "Microsoft.WinGet.Client", "Install-Module", "Other kinds of update were still checked"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("with PowerShell 7 missing, the words lack %q: %v", want, err)
		}
	}
	if len(m.pwshCalls()) != 0 || len(m.calls) != 1 {
		t.Errorf("with PowerShell 7 missing, %d command(s) were run, want only winget itself: %q", len(m.calls), m.calls)
	}
	if err := (WingetProvider{m, ""}).Apply(ctx, []model.Update{{Name: "Git.Git"}}); err == nil || !strings.Contains(err.Error(), "PowerShell 7") {
		t.Errorf("an install with PowerShell 7 missing said: %v", err)
	}
}

// An answer that stops before the script's last line, and a PowerShell that
// fails, are failures, never "nothing to update".
func TestWingetModuleAnswerCutShortIsAFailure(t *testing.T) {
	withPwsh(t, pretendPwsh)
	ctx := context.Background()
	m := &noWinget{answer: "update\tGit.Git\t2.45\t2.46\twinget\tGit\r\n"}
	if got, err := (WingetProvider{m, ""}).Scan(ctx); err == nil || got != nil {
		t.Errorf("a cut answer gave %+v, %v", got, err)
	}
	m = &noWinget{fails: errors.New("pwsh.exe: exit status 1: Get-WinGetPackage: the source could not be opened")}
	if _, err := (WingetProvider{m, ""}).Scan(ctx); err == nil || !strings.Contains(err.Error(), "the source could not be opened") {
		t.Errorf("a failed PowerShell said: %v", err)
	}
	m = &noWinget{answer: wingetModuleDone + "\r\n"}
	if got, err := (WingetProvider{m, ""}).Scan(ctx); err != nil || len(got) != 0 {
		t.Errorf("a whole answer with no update gave %+v, %v", got, err)
	}
}

// An install runs PowerShell 7 once, with the script as it is written and
// the identifiers in a file of their own. Whatever an identifier holds, it
// is one line of that file and no part of the script or the command.
func TestWingetModuleInstallsExactlyWhatWasAsked(t *testing.T) {
	withPwsh(t, pretendPwsh)
	ctx := context.Background()
	m := &noWinget{answer: "result\tMicrosoft.EdgeWebView2Runtime\tOk\tFalse\t0\t2.0\tEqual\tany\r\n" + wingetModuleDone + "\r\n"}
	if err := (WingetProvider{m, ""}).Apply(ctx, []model.Update{{Name: "Microsoft.EdgeWebView2Runtime", Target: "155.0.4283.45"}}); err != nil {
		t.Fatal(err)
	}
	asked := m.pwshCalls()
	if len(asked) != 1 {
		t.Fatalf("PowerShell 7 was run %d time(s), want once", len(asked))
	}
	c := asked[0]
	if len(c) != 9 || !reflect.DeepEqual(c[1:6], []string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File"}) || c[7] != "-List" {
		t.Fatalf("PowerShell 7 was run as %q", c)
	}
	if len(m.scripts) != 1 || m.scripts[0] != wingetModuleApply {
		t.Error("the script that ran is not the install script as written")
	}
	if len(m.lists) != 1 || m.lists[0] != "Microsoft.EdgeWebView2Runtime\t155.0.4283.45\n" {
		t.Errorf("the list held %q", m.lists)
	}
	for _, want := range []string{"Update-WinGetPackage -Id $id -MatchOption Equals -Mode Silent", "Get-Content -LiteralPath $List"} {
		if !strings.Contains(wingetModuleApply, want) {
			t.Errorf("the install script lacks %q", want)
		}
	}

	odd := []string{`Some App'; Remove-Item C:\ -Recurse; '`, "$(Stop-Computer)", "`whoami`", `"; exit 9; "`, "-WhatIf", "a b|c & d > e"}
	var updates []model.Update
	answer := ""
	for _, id := range odd {
		updates = append(updates, model.Update{Name: id})
		answer += "result\t" + id + "\tOk\tFalse\t0\t2.0\tEqual\tany\r\n"
	}
	m = &noWinget{answer: answer + wingetModuleDone + "\r\n"}
	if err := (WingetProvider{m, ""}).Apply(ctx, updates); err != nil {
		t.Fatal(err)
	}
	c = m.pwshCalls()[0]
	if len(m.scripts) != 1 || m.scripts[0] != wingetModuleApply {
		t.Error("an odd identifier changed the script")
	}
	if m.lists[0] != strings.Join(odd, "\t\n")+"\t\n" {
		t.Errorf("the list held %q", m.lists[0])
	}
	for _, id := range odd {
		for _, a := range c {
			if strings.Contains(a, id) {
				t.Errorf("the identifier %q is on the command line: %q", id, c)
			}
		}
	}
	// An identifier with a line break would be read as two, so it is refused
	// before anything runs.
	m = &noWinget{}
	if err := (WingetProvider{m, ""}).Apply(ctx, []model.Update{{Name: "Git.Git\nMozilla.Firefox"}}); err == nil || len(m.pwshCalls()) != 0 {
		t.Errorf("an identifier with a line break: %v, and PowerShell 7 was run %d time(s)", err, len(m.pwshCalls()))
	}
}

// The module's Ok is not taken as what happened: the package has to be
// there afterward at the version asked for. The refusal here carries what
// the module really answered on a Windows Server 2025 when Windows would
// not register a packaged application for the system account
// (testdata/winget-msix-system-events.txt).
func TestWingetModuleInstallCountsOnlyWhatIsThereAfterward(t *testing.T) {
	asked := []model.Update{{Name: "Microsoft.WindowsTerminal", Current: "1.24.12741.0", Target: "1.25.2733.0"}}
	for _, c := range []struct {
		line string
		want []string
	}{
		{"result\tMicrosoft.WindowsTerminal\tOk\tFalse\t0\t1.25.2733.0\tEqual\tmachine", nil},
		{"result\tMicrosoft.WindowsTerminal\tOk\tFalse\t0\t1.26.0.0\tGreater\tany", nil},
		{"result\tMicrosoft.WindowsTerminal\tOk\tFalse\t0\todd\tUnknown\tany", nil},
		{"result\tMicrosoft.WindowsTerminal\tInvalidOptions\tFalse\t2147942487\t\tgone\tany", []string{"InvalidOptions", "0x80070057", "refusing to register it for the system account", "nothing was installed", "winget upgrade"}},
		{"result\tMicrosoft.WindowsTerminal\tOk\tFalse\t0\t\tgone\tany", []string{"answered Ok", "no longer on this machine", "was not installed"}},
		{"result\tMicrosoft.WindowsTerminal\tOk\tFalse\t0\t1.24.12741.0\tLesser\tmachine", []string{"answered Ok", "still at 1.24.12741.0", "update to 1.25.2733.0 was not installed"}},
		{"result\tMicrosoft.WindowsTerminal\tOk\tFalse\t0", []string{"said nothing of it"}},
	} {
		err := wingetModuleResults(c.line+"\r\n"+wingetModuleDone+"\r\n", asked)
		if len(c.want) == 0 {
			if err != nil {
				t.Errorf("%q counted as not installed: %v", c.line, err)
			}
			continue
		}
		var not notInstalled
		if !errors.As(err, &not) || len(not) != 1 {
			t.Errorf("%q gave %v, want one update that was not installed", c.line, err)
			continue
		}
		for _, w := range c.want {
			if !strings.Contains(not["Microsoft.WindowsTerminal"], w) || !strings.HasPrefix(err.Error(), "Microsoft.WindowsTerminal: ") {
				t.Errorf("%q: the reason lacks %q: %v", c.line, w, err)
			}
		}
	}
	for _, want := range []string{"Get-WinGetPackage -Id $id -MatchOption Equals", "CompareToVersion($target)", "'gone'", "-split $tab, 2"} {
		if !strings.Contains(wingetModuleApply, want) {
			t.Errorf("the install script lacks %q", want)
		}
	}
}

// testdata/winget-module-check.txt is what the check after an install
// printed on a Windows Server 2025, run by hand as the system account under
// PowerShell 7 against the real module, in a copy of the install script
// whose installing line was replaced by a pretend Ok so that nothing was
// installed. The versions asked for were 1.25.2733.0, 26.05, 7.6.6.0,
// 8.2310.30001.0 and 1.0: one there as asked, one behind, one equal, one
// above, and one package that does not exist.
func TestWingetModuleCheckOnARealMachine(t *testing.T) {
	raw, err := os.ReadFile("testdata/winget-module-check.txt")
	if err != nil {
		t.Fatal(err)
	}
	asked := []model.Update{
		{Name: "Microsoft.WindowsTerminal", Target: "1.25.2733.0"}, {Name: "7zip.7zip", Target: "26.05"}, {Name: "Microsoft.PowerShell", Target: "7.6.6.0"},
		{Name: "Microsoft.UI.Xaml.2.8", Target: "8.2310.30001.0"}, {Name: "No.Such.Package", Target: "1.0"},
	}
	var not notInstalled
	if !errors.As(wingetModuleResults(string(raw), asked), &not) || len(not) != 2 {
		t.Fatalf("not installed: %v, want the two", not)
	}
	if !strings.Contains(not["7zip.7zip"], "still at 26.04.00.0") || !strings.Contains(not["No.Such.Package"], "no longer on this machine") {
		t.Errorf("the reasons are %v", not)
	}
}

// From the system account an update is asked for first for the whole
// machine, and with no scope only when the package has no installer for
// that; from any other account it is asked for as before. A packaged
// application can be installed from the system account in no other way
// (testdata/winget-msix-system-events.txt). The script is fixed text, so
// this holds its lines; what they do on a machine is proved there.
func TestWingetModuleAsksForTheMachineFromTheSystemAccount(t *testing.T) {
	for _, want := range []string{
		"$system = [System.Security.Principal.WindowsIdentity]::GetCurrent().IsSystem",
		"if ($system) { $ways = 'machine', 'any' }",
		"$r = Update-WinGetPackage -Id $id -MatchOption Equals -Mode Silent -Scope System",
		"else { $r = Update-WinGetPackage -Id $id -MatchOption Equals -Mode Silent }",
		"if ($said[0] -notin 'NoApplicableInstallers', 'NoApplicableUpgrade') { break }",
		"@($have, $stands, $way)",
	} {
		if !strings.Contains(wingetModuleApply, want) {
			t.Errorf("the install script lacks %q", want)
		}
	}
	if strings.Index(wingetModuleApply, "-Scope System") > strings.Index(wingetModuleApply, "else { $r = Update-WinGetPackage") {
		t.Error("the machine is not asked for first")
	}
	// A line without the way it was asked is not a result of this script.
	old := "result\tGit.Git\tOk\tFalse\t0\t2.0\tEqual\r\n" + wingetModuleDone + "\r\n"
	if err := wingetModuleResults(old, []model.Update{{Name: "Git.Git", Target: "2.0"}}); err == nil {
		t.Error("a result line of seven fields was read as a result")
	}
}

// vanishing is a kind of update whose install fails and takes the package
// away with it, so that a scan afterward no longer lists the update: what
// a packaged application installed from the system account did.
type vanishing struct {
	pending  *[]model.Update
	installs *int
}

func (vanishing) Name() string                 { return "winget" }
func (vanishing) Present(context.Context) bool { return true }
func (v vanishing) Scan(context.Context) ([]model.Update, error) {
	return append([]model.Update(nil), *v.pending...), nil
}
func (v vanishing) Apply(_ context.Context, updates []model.Update) error {
	*v.installs++
	failed := notInstalled{}
	for _, u := range updates {
		if u.Name == "Microsoft.WindowsTerminal" {
			failed[u.Name] = wingetRefused("InvalidOptions", "2147942487")
		}
	}
	// Both are gone from every later scan: one installed, one taken away.
	*v.pending = nil
	if len(failed) == 0 {
		return nil
	}
	return failed
}

// A job records an update as installed when a scan afterward no longer
// lists it. Not so when the install itself said the update was not
// installed: then it is a failure, with the install's own reason, and the
// update beside it that did install is recorded as installed.
func TestAJobDoesNotCallInstalledWhatItsInstallSaidWasNot(t *testing.T) {
	pending := []model.Update{
		{Provider: "winget", Name: "Microsoft.WindowsTerminal", Current: "1.24.12741.0", Target: "1.25.2733.0"},
		{Provider: "winget", Name: "Example.Editor", Current: "1.2", Target: "1.3"},
	}
	installs := 0
	items, _, _ := applyStep(context.Background(), model.Selection{Mode: "all"}, 0, 0, Host{List: []Provider{vanishing{&pending, &installs}}})
	got := map[string]model.ItemResult{}
	for _, i := range items {
		got[i.Name] = i
	}
	if len(items) != 2 || got["Example.Editor"].Status != "installed" {
		t.Errorf("items = %+v, want the editor installed and the terminal failed", items)
	}
	terminal := got["Microsoft.WindowsTerminal"]
	if terminal.Status != "failed" || !strings.Contains(terminal.Detail, "refusing to register it for the system account") || strings.Contains(terminal.Detail, "Example.Editor") {
		t.Errorf("the terminal was recorded as %q: %q", terminal.Status, terminal.Detail)
	}
	if installs != 1 {
		t.Errorf("the install ran %d time(s), want once: nothing was left to try again", installs)
	}
}

// What the module says of each update decides the outcome: anything but Ok,
// and an update it says nothing of, is a failure that names the update.
func TestWingetModuleInstallReportsWhatFailed(t *testing.T) {
	two := []model.Update{{Name: "Git.Git"}, {Name: "Mozilla.Firefox"}}
	for _, c := range []struct {
		out, want string
	}{
		{"result\tGit.Git\tOk\tFalse\t0\t2.0\tEqual\tany\r\nresult\tMozilla.Firefox\tOk\tTrue\t0\t2.0\tEqual\tany\r\n", ""},
		{"result\tGit.Git\tOk\tFalse\t0\t2.0\tEqual\tany\r\nresult\tMozilla.Firefox\tInstallError\tFalse\t1603\t1.0\tLesser\tany\r\n", "Mozilla.Firefox: winget's PowerShell module answered InstallError (installer error 1603)"},
		{"result\tGit.Git\tFailed: No applicable upgrade found\tFalse\t0\t1.0\tLesser\tany\r\nresult\tMozilla.Firefox\tOk\tFalse\t0\t2.0\tEqual\tany\r\n", "Git.Git: winget's PowerShell module answered Failed: No applicable upgrade found"},
		{"result\tGit.Git\tOk\tFalse\t0\t2.0\tEqual\tany\r\n", "Mozilla.Firefox: winget's PowerShell module said nothing of it"},
		{"result\tGit.Git\tNoAnswer\tFalse\t0\t1.0\tLesser\tany\r\nresult\tMozilla.Firefox\tOk\tFalse\t0\t2.0\tEqual\tany\r\n", "Git.Git: winget's PowerShell module answered NoAnswer"},
	} {
		got := ""
		if err := wingetModuleResults(c.out, two); err != nil {
			got = err.Error()
		}
		if got != c.want {
			t.Errorf("%q gave %q, want %q", c.out, got, c.want)
		}
	}
}

// Each scan and each install that goes through the module says so in the
// log, with why, and one that goes through winget itself does not.
func TestWingetLogSaysWhenTheModuleWasAsked(t *testing.T) {
	withPwsh(t, pretendPwsh)
	ctx := context.Background()
	const scanned, installed = "winget was asked through its PowerShell module for what has an update", "winget was asked through its PowerShell module to install"

	_, since := logs.Since(0)
	r := &recorder{}
	WingetProvider{r, ""}.Scan(ctx)
	WingetProvider{r, ""}.Apply(ctx, []model.Update{{Name: "Git.Git"}})
	if n := said(since, "PowerShell module"); n != 0 {
		t.Errorf("with a winget that starts, the log named the module %d time(s)", n)
	}

	_, since = logs.Since(0)
	m := &noWinget{answer: wingetModuleDone + "\r\n"}
	WingetProvider{m, ""}.Scan(ctx)
	WingetProvider{m, ""}.Scan(ctx)
	if a, b := said(since, scanned), said(since, installed); a != 2 || b != 0 {
		t.Errorf("after two scans the log said scanned %d time(s) and installed %d, want 2 and 0", a, b)
	}

	_, since = logs.Since(0)
	m = &noWinget{answer: "result\tGit.Git\tOk\tFalse\t0\t2.0\tEqual\tany\r\nresult\tMozilla.Firefox\tOk\tFalse\t0\t2.0\tEqual\tany\r\n" + wingetModuleDone + "\r\n"}
	if err := (WingetProvider{m, ""}).Apply(ctx, []model.Update{{Name: "Git.Git"}, {Name: "Mozilla.Firefox"}}); err != nil {
		t.Fatal(err)
	}
	if a, b := said(since, scanned), said(since, installed); a != 0 || b != 1 {
		t.Errorf("after one install of two updates the log said scanned %d time(s) and installed %d, want 0 and 1", a, b)
	}
	lines, _ := logs.Since(since)
	all := strings.Join(lines, "\n")
	for _, want := range []string{"level=info", "updates=2", "could not start", "0xc0000135", "system account"} {
		if !strings.Contains(all, want) {
			t.Errorf("the install's line lacks %q: %s", want, all)
		}
	}
}

// An agent keeps the log quiet while it scans and while it runs a job,
// which drops routine lines. The lines that say winget went through the
// module are written all the same, once the quiet is over and before the
// next line. A command that stays quiet to its end, because what it prints
// is a report, prints none of them.
func TestWingetModuleLinesAreWrittenAfterTheQuiet(t *testing.T) {
	withPwsh(t, pretendPwsh)
	ctx := context.Background()
	logs.Reset()
	t.Cleanup(logs.Reset)
	const scanned, installed = "winget was asked through its PowerShell module for what has an update", "winget was asked through its PowerShell module to install"

	// As the agent does it: quiet, scan, quiet over, then its own line.
	logs.Quiet = true
	m := &noWinget{answer: wingetModuleDone + "\r\n"}
	during := printed(t, func() { WingetProvider{m, ""}.Scan(ctx) })
	if during != "" {
		t.Errorf("a quiet scan printed: %s", during)
	}
	logs.Quiet = false
	after := printed(t, func() { logs.Logf("info", "Reported 0 pending update(s) from [winget]") })
	lines := strings.Split(strings.TrimSpace(after), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], scanned) || !strings.Contains(lines[0], "level=info") || !strings.Contains(lines[1], "Reported 0 pending") {
		t.Errorf("after a quiet scan the log printed %d line(s), want the module's line and then the report's: %s", len(lines), after)
	}
	if again := printed(t, func() { logs.Logf("info", "another line") }); strings.Contains(again, "PowerShell module") {
		t.Errorf("the module's line was printed twice: %s", again)
	}

	// The same for a job that installs.
	logs.Quiet = true
	m = &noWinget{answer: "result\tGit.Git\tOk\tFalse\t0\t2.0\tEqual\tany\r\n" + wingetModuleDone + "\r\n"}
	during = printed(t, func() {
		if err := (WingetProvider{m, ""}).Apply(ctx, []model.Update{{Name: "Git.Git"}}); err != nil {
			t.Error(err)
		}
	})
	// As internal/agent/agent.go lifts the quiet: the line is written there and then, and
	// does not wait for a later line that a stopping agent might not write.
	lifted := printed(t, logs.Unquiet)
	after = printed(t, func() { logs.Logf("info", "Step finished") })
	if during != "" || strings.Count(lifted, installed) != 1 || strings.Contains(after, installed) || !strings.Contains(after, "Step finished") {
		t.Errorf("a quiet install printed %q during, %q when the quiet was lifted, and then: %s", during, lifted, after)
	}

	// A command that never leaves the quiet prints nothing of it.
	logs.Quiet = true
	m = &noWinget{answer: wingetModuleDone + "\r\n"}
	if out := printed(t, func() {
		WingetProvider{m, ""}.Scan(ctx)
		logs.Logf("info", "a routine line")
	}); out != "" {
		t.Errorf("a command that stays quiet printed: %s", out)
	}
	if logs.HeldNow() != 2 {
		t.Errorf("%d line(s) are kept, want the two", logs.HeldNow())
	}
}

// With a gateway set, the log says once that the module does not go
// through it.
func TestWingetModuleSaysItDoesNotTakeTheGateway(t *testing.T) {
	withPwsh(t, pretendPwsh)
	wingetGatewayTold, wingetModuleGatewayTold = sync.Once{}, sync.Once{}
	_, since := logs.Since(0)
	m := &noWinget{answer: wingetModuleDone + "\r\n"}
	p := WingetProvider{m, "http://gateway.example:8481"}
	p.Scan(context.Background())
	p.Scan(context.Background())
	if n := said(since, "the module cannot be given a proxy"); n != 1 {
		t.Errorf("the log said it %d time(s), want once", n)
	}
}
