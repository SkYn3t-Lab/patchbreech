// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"errors"
	"io"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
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
	got, err := wingetProvider{m, ""}.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []Update{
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

// A winget that starts is asked as before, and PowerShell 7 is left alone.
func TestWingetThatStartsIsNotAskedThroughTheModule(t *testing.T) {
	withPwsh(t, pretendPwsh)
	r := &recorder{}
	wingetProvider{r, ""}.Scan(context.Background())
	wingetProvider{r, ""}.Apply(context.Background(), []Update{{Name: "Git.Git"}})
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
	_, err := wingetProvider{m, ""}.Scan(ctx)
	for _, want := range []string{"winget could not start", "Microsoft.WinGet.Client", "Install-Module -Name Microsoft.WinGet.Client -Scope AllUsers -Repository PSGallery", "Other kinds of update were still checked"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("with the module missing, the words lack %q: %v", want, err)
		}
	}
	if err != nil && (strings.Contains(err.Error(), "0xc0000135") || strings.Contains(err.Error(), "its installer for Windows")) {
		t.Errorf("with only the module missing, the words carry the bare status or ask for PowerShell 7 again: %v", err)
	}
	if err := (wingetProvider{m, ""}).Apply(ctx, []Update{{Name: "Git.Git"}}); err == nil || !strings.Contains(err.Error(), "Install-Module") {
		t.Errorf("an install with the module missing said: %v", err)
	}

	withPwsh(t, "")
	m = &noWinget{}
	_, err = wingetProvider{m, ""}.Scan(ctx)
	for _, want := range []string{"winget could not start", "PowerShell 7", "Microsoft.WinGet.Client", "Install-Module", "Other kinds of update were still checked"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("with PowerShell 7 missing, the words lack %q: %v", want, err)
		}
	}
	if len(m.pwshCalls()) != 0 || len(m.calls) != 1 {
		t.Errorf("with PowerShell 7 missing, %d command(s) were run, want only winget itself: %q", len(m.calls), m.calls)
	}
	if err := (wingetProvider{m, ""}).Apply(ctx, []Update{{Name: "Git.Git"}}); err == nil || !strings.Contains(err.Error(), "PowerShell 7") {
		t.Errorf("an install with PowerShell 7 missing said: %v", err)
	}
}

// An answer that stops before the script's last line, and a PowerShell that
// fails, are failures, never "nothing to update".
func TestWingetModuleAnswerCutShortIsAFailure(t *testing.T) {
	withPwsh(t, pretendPwsh)
	ctx := context.Background()
	m := &noWinget{answer: "update\tGit.Git\t2.45\t2.46\twinget\tGit\r\n"}
	if got, err := (wingetProvider{m, ""}).Scan(ctx); err == nil || got != nil {
		t.Errorf("a cut answer gave %+v, %v", got, err)
	}
	m = &noWinget{fails: errors.New("pwsh.exe: exit status 1: Get-WinGetPackage: the source could not be opened")}
	if _, err := (wingetProvider{m, ""}).Scan(ctx); err == nil || !strings.Contains(err.Error(), "the source could not be opened") {
		t.Errorf("a failed PowerShell said: %v", err)
	}
	m = &noWinget{answer: wingetModuleDone + "\r\n"}
	if got, err := (wingetProvider{m, ""}).Scan(ctx); err != nil || len(got) != 0 {
		t.Errorf("a whole answer with no update gave %+v, %v", got, err)
	}
}

// An install runs PowerShell 7 once, with the script as it is written and
// the identifiers in a file of their own. Whatever an identifier holds, it
// is one line of that file and no part of the script or the command.
func TestWingetModuleInstallsExactlyWhatWasAsked(t *testing.T) {
	withPwsh(t, pretendPwsh)
	ctx := context.Background()
	m := &noWinget{answer: "result\tMicrosoft.EdgeWebView2Runtime\tOk\tFalse\t0\r\n" + wingetModuleDone + "\r\n"}
	if err := (wingetProvider{m, ""}).Apply(ctx, []Update{{Name: "Microsoft.EdgeWebView2Runtime"}}); err != nil {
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
	if len(m.lists) != 1 || m.lists[0] != "Microsoft.EdgeWebView2Runtime\n" {
		t.Errorf("the list held %q", m.lists)
	}
	for _, want := range []string{"Update-WinGetPackage -Id $id -MatchOption Equals -Mode Silent", "Get-Content -LiteralPath $List"} {
		if !strings.Contains(wingetModuleApply, want) {
			t.Errorf("the install script lacks %q", want)
		}
	}

	odd := []string{`Some App'; Remove-Item C:\ -Recurse; '`, "$(Stop-Computer)", "`whoami`", `"; exit 9; "`, "-WhatIf", "a b|c & d > e"}
	var updates []Update
	answer := ""
	for _, id := range odd {
		updates = append(updates, Update{Name: id})
		answer += "result\t" + id + "\tOk\tFalse\t0\r\n"
	}
	m = &noWinget{answer: answer + wingetModuleDone + "\r\n"}
	if err := (wingetProvider{m, ""}).Apply(ctx, updates); err != nil {
		t.Fatal(err)
	}
	c = m.pwshCalls()[0]
	if len(m.scripts) != 1 || m.scripts[0] != wingetModuleApply {
		t.Error("an odd identifier changed the script")
	}
	if m.lists[0] != strings.Join(odd, "\n")+"\n" {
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
	if err := (wingetProvider{m, ""}).Apply(ctx, []Update{{Name: "Git.Git\nMozilla.Firefox"}}); err == nil || len(m.pwshCalls()) != 0 {
		t.Errorf("an identifier with a line break: %v, and PowerShell 7 was run %d time(s)", err, len(m.pwshCalls()))
	}
}

// What the module says of each update decides the outcome: anything but Ok,
// and an update it says nothing of, is a failure that names the update.
func TestWingetModuleInstallReportsWhatFailed(t *testing.T) {
	two := []Update{{Name: "Git.Git"}, {Name: "Mozilla.Firefox"}}
	for _, c := range []struct {
		out, want string
	}{
		{"result\tGit.Git\tOk\tFalse\t0\r\nresult\tMozilla.Firefox\tOk\tTrue\t0\r\n", ""},
		{"result\tGit.Git\tOk\tFalse\t0\r\nresult\tMozilla.Firefox\tInstallError\tFalse\t1603\r\n", "Mozilla.Firefox: winget's PowerShell module answered InstallError (installer error 1603)"},
		{"result\tGit.Git\tFailed: No applicable upgrade found\tFalse\t0\r\nresult\tMozilla.Firefox\tOk\tFalse\t0\r\n", "Git.Git: winget's PowerShell module answered Failed: No applicable upgrade found"},
		{"result\tGit.Git\tOk\tFalse\t0\r\n", "Mozilla.Firefox: winget's PowerShell module said nothing of it"},
		{"result\tGit.Git\tNoAnswer\tFalse\t0\r\nresult\tMozilla.Firefox\tOk\tFalse\t0\r\n", "Git.Git: winget's PowerShell module answered NoAnswer"},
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

	_, since := logSince(0)
	r := &recorder{}
	wingetProvider{r, ""}.Scan(ctx)
	wingetProvider{r, ""}.Apply(ctx, []Update{{Name: "Git.Git"}})
	if n := said(since, "PowerShell module"); n != 0 {
		t.Errorf("with a winget that starts, the log named the module %d time(s)", n)
	}

	_, since = logSince(0)
	m := &noWinget{answer: wingetModuleDone + "\r\n"}
	wingetProvider{m, ""}.Scan(ctx)
	wingetProvider{m, ""}.Scan(ctx)
	if a, b := said(since, scanned), said(since, installed); a != 2 || b != 0 {
		t.Errorf("after two scans the log said scanned %d time(s) and installed %d, want 2 and 0", a, b)
	}

	_, since = logSince(0)
	m = &noWinget{answer: "result\tGit.Git\tOk\tFalse\t0\r\nresult\tMozilla.Firefox\tOk\tFalse\t0\r\n" + wingetModuleDone + "\r\n"}
	if err := (wingetProvider{m, ""}).Apply(ctx, []Update{{Name: "Git.Git"}, {Name: "Mozilla.Firefox"}}); err != nil {
		t.Fatal(err)
	}
	if a, b := said(since, scanned), said(since, installed); a != 0 || b != 1 {
		t.Errorf("after one install of two updates the log said scanned %d time(s) and installed %d, want 0 and 1", a, b)
	}
	lines, _ := logSince(since)
	all := strings.Join(lines, "\n")
	for _, want := range []string{"level=info", "updates=2", "could not start", "0xc0000135", "system account"} {
		if !strings.Contains(all, want) {
			t.Errorf("the install's line lacks %q: %s", want, all)
		}
	}
}

// printed returns what do wrote to standard output, which is where every
// line of the log goes that is not dropped.
func printed(t *testing.T, do func()) string {
	t.Helper()
	was := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	do()
	os.Stdout = was
	w.Close()
	b, _ := io.ReadAll(r)
	r.Close()
	return string(b)
}

// An agent keeps the log quiet while it scans and while it runs a job,
// which drops routine lines. The lines that say winget went through the
// module are written all the same, once the quiet is over and before the
// next line. A command that stays quiet to its end, because what it prints
// is a report, prints none of them.
func TestWingetModuleLinesAreWrittenAfterTheQuiet(t *testing.T) {
	withPwsh(t, pretendPwsh)
	ctx := context.Background()
	min := logMin
	logMin, logHeld = 1, nil
	t.Cleanup(func() { logQuiet, logMin, logHeld = false, min, nil })
	const scanned, installed = "winget was asked through its PowerShell module for what has an update", "winget was asked through its PowerShell module to install"

	// As the agent does it: quiet, scan, quiet over, then its own line.
	logQuiet = true
	m := &noWinget{answer: wingetModuleDone + "\r\n"}
	during := printed(t, func() { wingetProvider{m, ""}.Scan(ctx) })
	if during != "" {
		t.Errorf("a quiet scan printed: %s", during)
	}
	logQuiet = false
	after := printed(t, func() { logf("info", "Reported 0 pending update(s) from [winget]") })
	lines := strings.Split(strings.TrimSpace(after), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], scanned) || !strings.Contains(lines[0], "level=info") || !strings.Contains(lines[1], "Reported 0 pending") {
		t.Errorf("after a quiet scan the log printed %d line(s), want the module's line and then the report's: %s", len(lines), after)
	}
	if again := printed(t, func() { logf("info", "another line") }); strings.Contains(again, "PowerShell module") {
		t.Errorf("the module's line was printed twice: %s", again)
	}

	// The same for a job that installs.
	logQuiet = true
	m = &noWinget{answer: "result\tGit.Git\tOk\tFalse\t0\r\n" + wingetModuleDone + "\r\n"}
	during = printed(t, func() {
		if err := (wingetProvider{m, ""}).Apply(ctx, []Update{{Name: "Git.Git"}}); err != nil {
			t.Error(err)
		}
	})
	logQuiet = false
	after = printed(t, func() { logf("info", "Step finished") })
	if during != "" || strings.Count(after, installed) != 1 || strings.Index(after, installed) > strings.Index(after, "Step finished") {
		t.Errorf("a quiet install printed %q during and then: %s", during, after)
	}

	// A command that never leaves the quiet prints nothing of it.
	logQuiet = true
	m = &noWinget{answer: wingetModuleDone + "\r\n"}
	if out := printed(t, func() {
		wingetProvider{m, ""}.Scan(ctx)
		logf("info", "a routine line")
	}); out != "" {
		t.Errorf("a command that stays quiet printed: %s", out)
	}
	if len(logHeld) != 1 {
		t.Errorf("%d line(s) are kept, want the one", len(logHeld))
	}
}

// With a gateway set, the log says once that the module does not go
// through it.
func TestWingetModuleSaysItDoesNotTakeTheGateway(t *testing.T) {
	withPwsh(t, pretendPwsh)
	wingetGatewayTold, wingetModuleGatewayTold = sync.Once{}, sync.Once{}
	_, since := logSince(0)
	m := &noWinget{answer: wingetModuleDone + "\r\n"}
	p := wingetProvider{m, "http://gateway.example:8481"}
	p.Scan(context.Background())
	p.Scan(context.Background())
	if n := said(since, "the module cannot be given a proxy"); n != 1 {
		t.Errorf("the log said it %d time(s), want once", n)
	}
}
