// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// recorder stands in for a Windows machine: it notes every command, hands
// back winget's settings when asked for them, and reads any script it is
// given before the script is removed.
type recorder struct {
	settings string
	calls    [][]string
	scripts  []string
}

func (r *recorder) Run(_ context.Context, name string, args ...string) (string, error) {
	r.calls = append(r.calls, append([]string{name}, args...))
	for i, a := range args {
		if a == "-File" && i+1 < len(args) {
			b, _ := os.ReadFile(args[i+1])
			r.scripts = append(r.scripts, string(b))
		}
	}
	if len(args) == 2 && args[0] == "settings" && args[1] == "export" {
		return r.settings, nil
	}
	return "", nil
}

// said counts the log lines written since a point that contain some words.
func said(since uint64, words string) int {
	lines, _ := logs.Since(since)
	n := 0
	for _, l := range lines {
		if strings.Contains(l, words) {
			n++
		}
	}
	return n
}

// testdata/winget-settings-export.txt is what "winget settings export"
// printed for the system account on a Windows 11 machine where nobody had
// allowed the proxy argument.
func TestWingetIsGivenTheGatewayOnlyWhenItTakesOne(t *testing.T) {
	raw, err := os.ReadFile("testdata/winget-settings-export.txt")
	if err != nil {
		t.Fatal(err)
	}
	refuses := string(raw)
	if wingetTakesProxy(refuses) {
		t.Fatal("the capture is of a machine that refuses a proxy, and was read as one that takes it")
	}
	// The same account's settings after "winget settings --enable
	// ProxyCommandLineOptions" was run as it, in winget-settings-export-allowed.txt.
	raw, err = os.ReadFile("testdata/winget-settings-export-allowed.txt")
	if err != nil {
		t.Fatal(err)
	}
	takes := string(raw)
	if !wingetTakesProxy(takes) {
		t.Fatal("settings that allow a proxy were not read as allowing it")
	}
	for _, unreadable := range []string{"", "Access is denied.", `{"adminSettings":{}}`, `{"adminSettings":{"ProxyCommandLineOptions":"yes"}}`} {
		if wingetTakesProxy(unreadable) {
			t.Errorf("%q was read as allowing a proxy", unreadable)
		}
	}

	ctx := context.Background()
	const gw = "http://gateway.example:8481"
	const refusal = "winget is not going through the gateway"
	last := func(r *recorder) string { return strings.Join(r.calls[len(r.calls)-1][1:], " ") }
	_, start := logs.Since(0)

	// No gateway: winget is run as it always was, and its settings are not asked.
	r := &recorder{settings: takes}
	WingetProvider{r, ""}.Scan(ctx)
	WingetProvider{r, ""}.Apply(ctx, []model.Update{{Name: "Git.Git"}})
	for _, c := range r.calls {
		if line := strings.Join(c[1:], " "); strings.Contains(line, "proxy") || strings.Contains(line, "settings") {
			t.Errorf("without a gateway winget was run with: %s", line)
		}
	}
	if len(r.calls) != 2 {
		t.Errorf("without a gateway a scan and an install ran %d commands, want 2", len(r.calls))
	}

	// A gateway, and winget takes it: every run carries it.
	r = &recorder{settings: takes}
	wingetGatewayTold = sync.Once{}
	WingetProvider{r, gw}.Scan(ctx)
	if !strings.HasPrefix(last(r), "upgrade ") || !strings.HasSuffix(last(r), " --proxy "+gw) {
		t.Errorf("the scan ran: %s", last(r))
	}
	WingetProvider{r, gw}.Apply(ctx, []model.Update{{Name: "Git.Git"}})
	if !strings.Contains(last(r), "--id Git.Git") || !strings.HasSuffix(last(r), " --proxy "+gw) {
		t.Errorf("the install ran: %s", last(r))
	}
	if n := said(start, refusal); n != 0 {
		t.Errorf("the log said %d time(s) that winget refuses the gateway, and it took it", n)
	}

	// A gateway, and winget refuses it: it is run without, and the log says so once.
	r = &recorder{settings: refuses}
	WingetProvider{r, gw}.Scan(ctx)
	WingetProvider{r, gw}.Scan(ctx)
	WingetProvider{r, gw}.Apply(ctx, []model.Update{{Name: "Git.Git"}})
	for _, c := range r.calls {
		if strings.Contains(strings.Join(c, " "), "--proxy") {
			t.Errorf("winget refuses a proxy and was given one: %s", strings.Join(c[1:], " "))
		}
	}
	if n := said(start, refusal); n != 1 {
		t.Errorf("the log said %d time(s) that winget refuses the gateway, want once", n)
	}
	if lines, _ := logs.Since(start); !strings.Contains(strings.Join(lines, "\n"), "winget settings --enable ProxyCommandLineOptions") {
		t.Error("the log does not say what an administrator has to run")
	}
}

// On a machine with neither Windows Update nor winget, a gateway is no
// reason to run or say anything about them.
func TestGatewayNotesOnlyWhereTheyApply(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("this machine has Windows Update")
	}
	winUpdateGatewayTold, wingetGatewayTold = sync.Once{}, sync.Once{}
	_, start := logs.Since(0)
	r := &recorder{}
	TellGateway(context.Background(), []Provider{winUpdateProvider{x: r, proxy: "http://gateway.example:8481"}, WingetProvider{r, "http://gateway.example:8481"}})
	if lines, _ := logs.Since(start); len(r.calls) != 0 || len(lines) != 0 {
		t.Errorf("ran %d command(s) and logged %d line(s)", len(r.calls), len(lines))
	}
}

func TestWindowsUpdateSessionIsGivenTheGateway(t *testing.T) {
	ctx := context.Background()
	const gw = "http://gateway.example:8481"
	const ignored = "Windows Update is given the gateway"
	_, start := logs.Since(0)

	// No gateway: the scripts get no proxy, and the log says nothing.
	r := &recorder{}
	winUpdateProvider{x: r, proxy: ""}.Scan(ctx)
	winUpdateProvider{x: r, proxy: ""}.Apply(ctx, []model.Update{{Name: "Some update"}})
	for _, c := range r.calls {
		if strings.Contains(strings.Join(c, " "), "-Proxy") {
			t.Errorf("without a gateway a script was run with: %s", strings.Join(c[1:], " "))
		}
	}
	if n := said(start, ignored); n != 0 {
		t.Errorf("without a gateway the log spoke of one %d time(s)", n)
	}

	// A gateway: the search and the installation both get it, on a session
	// that is told not to look for a proxy by itself, and the log says once
	// what Windows makes of it.
	r = &recorder{}
	winUpdateGatewayTold = sync.Once{}
	winUpdateProvider{x: r, proxy: gw}.Scan(ctx)
	winUpdateProvider{x: r, proxy: gw}.Scan(ctx)
	winUpdateProvider{x: r, proxy: gw}.Apply(ctx, []model.Update{{Name: "Some update"}})
	if len(r.calls) != 3 || len(r.scripts) != 3 {
		t.Fatalf("two scans and an install ran %d commands with %d scripts", len(r.calls), len(r.scripts))
	}
	for i, c := range r.calls {
		if line := strings.Join(c[1:], " "); !strings.HasSuffix(line, " -Proxy "+gw) {
			t.Errorf("command %d ran: %s", i+1, line)
		}
		for _, must := range []string{"[string]$Proxy = ''", "$web.AutoDetect = $false", "$web.Address = $Proxy", "$session.WebProxy = $web"} {
			if !strings.Contains(r.scripts[i], must) {
				t.Errorf("script %d lacks: %s", i+1, must)
			}
		}
		if n := strings.Count(r.scripts[i], "New-Object -ComObject Microsoft.Update.Session"); n != 1 {
			t.Errorf("script %d makes %d sessions, want one, which carries the proxy", i+1, n)
		}
	}
	if n := said(start, ignored); n != 1 {
		t.Errorf("the log said %d time(s) what Windows Update makes of the gateway, want once", n)
	}
}
