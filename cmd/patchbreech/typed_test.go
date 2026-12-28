// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package main

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/complete"
)

// The Tab key offers every part the help names, and what follows the parts
// that have commands of their own.
func TestTheTabKeyKnowsTheProgram(t *testing.T) {
	all := typed()
	next := func(before, word string) []string { return complete.Next(all, strings.Fields(before), word) }
	var parts []string
	for _, m := range regexp.MustCompile(`(?m)^  patchbreech ([a-z]+)`).FindAllStringSubmatch(helpWords, -1) {
		parts = append(parts, m[1])
	}
	offered := slices.DeleteFunc(next("", ""), func(w string) bool { return w == "help" })
	slices.Sort(parts)
	slices.Sort(offered)
	if len(parts) < 12 || !slices.Equal(parts, offered) {
		t.Errorf("the help names %v and the Tab key offers %v", parts, offered)
	}
	for before, want := range map[string][]string{
		"install":                                 {"home", "agent", "gateway", "portal"},
		"completion":                              {"bash", "zsh", "fish", "powershell"},
		"home schedule --mode":                    {"plan", "now", "safe", "off"},
		"home schedule --days mon --wake":         {"yes", "no"},
		"api install-updates --id 7c1d --restart": {"never", "if-required", "always"},
	} {
		if got := next(before, ""); !slices.Equal(got, want) {
			t.Errorf("after %q: %v, want %v", before, got, want)
		}
	}
	for before, some := range map[string]string{
		"home":                   "status install rollback mcp help",
		"home install":           "--all --security --at --json --help",
		"home policy a|b":        "automatic manual excluded",
		"home notifications":     "action all off",
		"home open":              "--small",
		"api":                    "list-devices install-updates help",
		"api list-devices":       "--limit --all --portal --api-key-file --ca",
		"api get-device --id 7c": "--portal",
	} {
		got := next(before, "")
		for _, word := range strings.Fields(some) {
			if !slices.Contains(got, word) {
				t.Errorf("after %q the Tab key does not offer %s: %v", before, word, got)
			}
		}
	}
	if got := next("api get-device --id 7c", ""); slices.Contains(got, "--id") {
		t.Errorf("an option that was given is offered again: %v", got)
	}
}
