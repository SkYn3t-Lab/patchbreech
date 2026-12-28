// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

// asked is a machine that writes down what it was asked to run.
type asked struct {
	ran  [][]string
	says func(args []string) (string, error)
}

func (a *asked) Run(_ context.Context, name string, args ...string) (string, error) {
	a.ran = append(a.ran, args)
	return a.says(args)
}

func TestWingetIsAskedToUninstallByItsOwnNameForAProgram(t *testing.T) {
	a := &asked{says: func([]string) (string, error) { return "Successfully uninstalled", nil }}
	p := WingetProvider{x: a}
	if !p.Removes("windows") || p.Removes("apt") {
		t.Error("winget takes off the programs of Windows and no others")
	}
	if _, err := p.Remove(context.Background(), Removal{Kind: "windows", Name: "Notepad++ (64-bit x64)", ID: "Notepad++.Notepad++"}); err != nil {
		t.Fatal(err)
	}
	want := "uninstall --id Notepad++.Notepad++ --exact --silent --accept-source-agreements --disable-interactivity"
	if got := strings.Join(a.ran[0], " "); got != want {
		t.Errorf("winget was asked %q", got)
	}
	// A program winget knows no source of goes by the name Windows lists.
	a.ran = nil
	p.Remove(context.Background(), Removal{Kind: "windows", Name: "Old Tool 3"})
	if got := a.ran[0]; !slices.Equal(got[:4], []string{"uninstall", "--name", "Old Tool 3", "--exact"}) {
		t.Errorf("winget was asked %q", got)
	}
	// What cannot be one argument, or reads as an option, is never passed on.
	for _, bad := range []Removal{{}, {Name: "--all"}, {ID: "-x"}, {Name: "a\nb"}, {ID: "a\tb"}} {
		a.ran = nil
		if _, err := p.Remove(context.Background(), bad); err == nil || len(a.ran) != 0 {
			t.Errorf("%+v was passed to winget", bad)
		}
	}
	// Installing anew needs what winget calls the program.
	a.ran = nil
	if _, err := p.PutBack(context.Background(), Removal{Name: "Old Tool 3"}); err == nil || len(a.ran) != 0 {
		t.Error("a program without a source was installed anew")
	}
	if _, err := p.PutBack(context.Background(), Removal{ID: "Git.Git"}); err != nil || !slices.Equal(a.ran[0][:5], []string{"install", "--id", "Git.Git", "--exact", "--silent"}) {
		t.Errorf("winget was asked %q, %v", a.ran, err)
	}
}

func TestAFailedUninstallKeepsWhatWingetSaid(t *testing.T) {
	a := &asked{says: func([]string) (string, error) {
		return "Uninstall failed with exit code: 1603", errors.New("exit status 1")
	}}
	out, err := WingetProvider{x: a}.Remove(context.Background(), Removal{Kind: "windows", ID: "Some.Program"})
	if err == nil || !strings.Contains(out, "1603") {
		t.Errorf("got %q, %v", out, err)
	}
}

func TestTheModulesAnswerIsRead(t *testing.T) {
	if err := wingetModuleEnded("result\tOk\t0\r\n" + wingetModuleDone); err != nil {
		t.Error(err)
	}
	if err := wingetModuleEnded("result\tUninstallError\t1603\n"); err == nil || !strings.Contains(err.Error(), "1603") {
		t.Errorf("got %v", err)
	}
	if err := wingetModuleEnded("nothing of use"); err == nil {
		t.Error("an answer without a result was taken as done")
	}
}
