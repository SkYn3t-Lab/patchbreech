// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

func TestWindowsRemoved(t *testing.T) {
	for out, want := range map[string]string{
		"result\tgone\t0\r\n":         "",
		"noise\r\nresult\tgone\t3010": "",
		"result\tthere\t1603\r\n":     "exit code 1603",
		"result\tasks":                "not signed in",
		"result\tabsent":              "does not list",
		"result\tfixed":               "cannot be uninstalled",
		"result\tmissing":             "not on the computer",
		"result\thangs":               "20 minutes",
		"":                            "did not say",
		"result\tthere":               "did not say",
	} {
		err := windowsRemoved(out)
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%q gives %v, want %q", out, err, want)
		}
	}
	a := &asked{says: func([]string) (string, error) { return "result\tgone\t0", nil }}
	for _, bad := range []string{"", "-Force", "a\nb"} {
		if _, err := (windowsRemover{a}).Remove(context.Background(), Removal{Kind: "windows", Name: bad}); err == nil || len(a.ran) != 0 {
			t.Errorf("%q was handed on", bad)
		}
	}
	if _, err := (windowsRemover{a}).Remove(context.Background(), Removal{Kind: "windows", Name: "Old Tool 3"}); err != nil || a.ran[0][len(a.ran[0])-1] != "Old Tool 3" {
		t.Errorf("%v, %v", err, a.ran)
	}
}

func TestWhatAProgramSaysOfItsUninstaller(t *testing.T) {
	key := `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\Tool`
	for out, want := range map[string]windowsLooked{
		"noise\r\nresult\tasks\tC:\\Tool\\Tool.exe\t--uninstall\t" + key + "\r\n": {"asks", `C:\Tool\Tool.exe`, "--uninstall", key},
		"result\tabsent\n": {how: "absent"},
		"":                 {},
	} {
		if got := windowsLook(out); got != want {
			t.Errorf("%q gives %+v, want %+v", out, got, want)
		}
	}
}

// A machine whose winget cannot start and that has no module for it either is
// asked by Windows' own list.
func TestRemoveWithoutWinget(t *testing.T) {
	withPwsh(t, "")
	a := &asked{says: func(args []string) (string, error) {
		if slices.Contains(args, "Old Tool 3") {
			return "result\tgone\t0", nil
		}
		t.Errorf("it was asked %v", args)
		return "", nil
	}}
	p := WingetProvider{x: noWingetHere{a}}
	if out, err := p.Remove(context.Background(), Removal{Kind: "windows", Name: "Old Tool 3", ID: "Example.OldTool"}); err != nil {
		t.Errorf("%v: %s", err, out)
	}
}

// noWingetHere is a machine on which winget does not start.
type noWingetHere struct{ hostos.Executor }

func (n noWingetHere) Run(ctx context.Context, name string, args ...string) (string, error) {
	if name != "powershell" {
		return "", &cannotStart{}
	}
	return n.Executor.Run(ctx, name, args...)
}

type cannotStart struct{}

func (*cannotStart) Error() string { return "exit status 0xc0000135" }

// TestWindowsRemoveOnThisMachine uninstalls a program for real without winget,
// and runs only where it is asked to, on a machine kept for tests:
//
//	PATCHBREECH_REMOVE_WINDOWS=<the name Windows lists>
func TestWindowsRemoveOnThisMachine(t *testing.T) {
	name := os.Getenv("PATCHBREECH_REMOVE_WINDOWS")
	if name == "" {
		t.Skip("PATCHBREECH_REMOVE_WINDOWS names no program")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Minute)
	defer cancel()
	has := func() bool {
		_, software := Inventory(ctx, hostos.Local{}, true)
		return slices.ContainsFunc(software, func(p model.Package) bool { return p.Kind == "windows" && p.Name == name })
	}
	if !has() {
		t.Fatalf("%s is not installed", name)
	}
	out, err := windowsRemover{hostos.Local{}}.Remove(ctx, Removal{Kind: "windows", Name: name})
	t.Logf("it said %q", strings.TrimSpace(out))
	if err != nil {
		t.Fatal(err)
	}
	if has() {
		t.Error("the scan still lists it")
	}
}
