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

func TestRollbackAsksForTheVersionBeforeItTouchesAnything(t *testing.T) {
	const versions = "Found Git [Git.Git]\r\nVersion\r\n-------\r\n2.52.0\r\n2.51.0\r\n2.5\r\n"
	fails := map[string]bool{}
	a := &asked{}
	a.says = func(args []string) (string, error) {
		if fails[args[0]+" "+args[len(args)-1]] || fails[args[0]] {
			return "said no", errors.New("exit status 1")
		}
		if args[0] == "show" {
			return versions, nil
		}
		return "done", nil
	}
	did := func() string {
		var out []string
		for _, r := range a.ran {
			s := r[0]
			if i := slices.Index(r, "--version"); i > 0 {
				s += " " + r[i+1]
			}
			out = append(out, s)
		}
		a.ran = nil
		return strings.Join(out, ", ")
	}
	list := []Remover{WingetProvider{x: a}}
	git := func(v string) Removal { return Removal{Kind: "windows", Name: "Git", ID: "Git.Git", Version: v} }
	ctx := context.Background()

	if _, err := Rollback(ctx, list, git("2.51.0")); err != nil || did() != "show, uninstall, install 2.51.0" {
		t.Errorf("a version that is there: %v", err)
	}
	// Windows writes the version differently than winget does.
	if _, err := Rollback(ctx, list, git("02.51.00.0")); err != nil || did() != "show, uninstall, install 2.51.0" {
		t.Errorf("a version written another way: %v", err)
	}
	// Part of a version, or of another line, is no version.
	for _, v := range []string{"2.512", "2.50.1", "Version", "", "--force"} {
		_, err := Rollback(ctx, list, git(v))
		if ran := did(); strings.Contains(ran, "install") {
			t.Errorf("version %q led to: %s (%v)", v, ran, err)
		}
	}
	// It does not go away: nothing else is done.
	fails["uninstall"] = true
	if _, err := Rollback(ctx, list, git("2.51.0")); err == nil || did() != "show, uninstall" {
		t.Errorf("one that stays: %v", err)
	}
	// The version cannot be installed: the newest one is put back.
	fails = map[string]bool{"install 2.51.0": true}
	if _, err := Rollback(ctx, list, git("2.51.0")); err == nil || !strings.Contains(err.Error(), "the newest one was put back") || did() != "show, uninstall, install 2.51.0, install" {
		t.Errorf("a version that does not install: %v", err)
	}
	fails = map[string]bool{"install": true}
	if _, err := Rollback(ctx, list, git("2.51.0")); err == nil || !strings.Contains(err.Error(), "is not on this computer now") {
		t.Errorf("nothing installs: %v", err)
	}
	if _, err := Rollback(ctx, list, Removal{Kind: "apt", Name: "git", Version: "1"}); err == nil {
		t.Error("a kind that keeps no versions was accepted")
	}
}

func TestTheSameNumbers(t *testing.T) {
	for _, c := range []struct {
		a, b string
		same bool
	}{
		{"25.01", "25.01.00.0", true}, {"7.6.6.0", "7.6.6", true}, {"1.0", "1", true}, {"10", "1", false}, {"1.10", "1.1", false},
		{"25.01", "25.1", true}, {"1.0-beta", "1.0", false}, {"", "0", false}, {"0", "0.0", true}, {"1.0.1", "1.1", false},
	} {
		if got := sameNumbers(c.a, c.b); got != c.same {
			t.Errorf("%q and %q: %v", c.a, c.b, got)
		}
	}
}
