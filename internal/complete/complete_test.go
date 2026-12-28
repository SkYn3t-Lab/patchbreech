// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package complete

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

var some = Command{Name: "patchbreech", Then: []Command{
	{Name: "home", Options: []Option{{Name: "help"}}, Then: []Command{
		{Name: "schedule", Options: []Option{{Name: "mode", Takes: true, Of: []string{"plan", "now", "off"}}, {Name: "set", Takes: true}, {Name: "json"}}},
		{Name: "policy", Words: []string{"automatic", "manual"}, Options: []Option{{Name: "json"}}},
		{Name: "stop"},
	}},
	{Name: "help"},
}}

func TestWhatMayComeNext(t *testing.T) {
	for _, c := range []struct{ before, typed, want string }{
		{"", "", "home help"},
		{"", "ho", "home"},
		{"", "x", ""},
		{"home", "", "schedule policy stop"},
		{"home", "s", "schedule stop"},
		{"home", "--", "--help"},
		{"home schedule", "", "--mode --set --json"},
		{"home schedule", "--m", "--mode"},
		{"home schedule --mode", "", "plan now off"},
		{"home schedule --mode", "o", "off"},
		{"home schedule --mode off", "", "--set --json"},
		{"home schedule --mode=off", "", "--set --json"},
		{"home schedule --set", "", ""}, // a file, which the shell offers
		{"home schedule --set plan.json --json", "", "--mode"},
		{"home schedule --unknown", "", "--mode --set --json"},
		{"home policy winget|7zip.7zip", "", "automatic manual --json"},
		{"home nothing", "", ""},
		{"nothing", "", ""},
		{"help", "", ""},
	} {
		if got := strings.Join(Next(some, strings.Fields(c.before), c.typed), " "); got != c.want {
			t.Errorf("after %q, typing %q: %q, want %q", c.before, c.typed, got, c.want)
		}
	}
}

func TestEachShellIsGivenItsScript(t *testing.T) {
	run := func(args ...string) (int, string, string) {
		var out, errs bytes.Buffer
		code := Run(some, args, &out, &errs)
		return code, out.String(), errs.String()
	}
	for _, shell := range Shells {
		code, out, errs := run(shell)
		if code != 0 || errs != "" || !strings.Contains(out, "completion words") || !strings.Contains(out, "completion "+shell) {
			t.Errorf("%s: %d %q %q", shell, code, out, errs)
		}
		if !strings.Contains(usage, "patchbreech completion "+shell) {
			t.Errorf("the help does not say how %s is told", shell)
		}
	}
	if len(scripts) != len(Shells) {
		t.Errorf("%d scripts for %d shells", len(scripts), len(Shells))
	}
	if code, out, _ := run("words", "=", "home"); code != 0 || !slices.Equal(strings.Fields(out), []string{"schedule", "policy", "stop"}) {
		t.Errorf("what a script asks: %d %q", code, out)
	}
	for _, wrong := range [][]string{nil, {"tcsh"}, {"words"}, {"words", "home"}, {"bash", "zsh"}} {
		if code, out, errs := run(wrong...); code != 2 || out != "" || errs == "" {
			t.Errorf("%v: %d %q %q", wrong, code, out, errs)
		}
	}
	if code, out, _ := run("--help"); code != 0 || out != usage {
		t.Errorf("the help: %d %q", code, out)
	}
}
