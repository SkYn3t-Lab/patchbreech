// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package support

import (
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

func TestLifeMatch(t *testing.T) {
	for _, c := range []struct {
		pattern, name string
		fold, want    bool
	}{
		{"telnet", "telnet", false, true},
		{"telnet", "telnetd", false, false},
		{"telnet*", "telnetd", false, true},
		{"*ssl*", "libssl3t64", false, true},
		{"*ssl", "libssl3t64", false, false},
		{"python3.1?", "python3.12", false, true},
		{"python3.1?", "python3.1", false, false},
		{"lib*-dev", "libssl-dev", false, true},
		{"lib*-dev", "libssl-dev-extra", false, false},
		{"a*b*c", "aXbXbYc", false, true},
		{"a*b*c", "aXbXbY", false, false},
		{"*", "anything", false, true},
		{"OpenSSL", "openssl", false, false},
		{"google chrome", "Google Chrome", true, true},
		{"*chrome*", "Google Chrome", true, true},
		{"*chrome*", "Google Chrome", false, false},
		{"", "", false, true},
		{"", "x", false, false},
	} {
		if got := Match(c.pattern, c.name, c.fold); got != c.want {
			t.Errorf("%q against %q (any case: %v): %v", c.pattern, c.name, c.fold, got)
		}
	}
}

func TestLifeRuleCheck(t *testing.T) {
	for _, c := range []struct {
		rule Rule
		says string // part of the one sentence expected; empty for a rule that can be kept
	}{
		{Rule{Kind: "apt", Pattern: "telnet*", Must: Absent}, ""},
		{Rule{Pattern: "auditd", Must: Present, Tag: "servers"}, ""},
		{Rule{Kind: "apt", Pattern: "openssl", Must: AtLeast, Version: "3.0.13-0ubuntu3"}, ""},
		{Rule{Kind: "rpm", Pattern: "openssl", Must: AtLeast, Version: "1:3.2.2"}, ""},
		{Rule{Kind: "apk", Pattern: "openssl", Must: AtLeast, Version: "3.3.2"}, ""},
		{Rule{Kind: "windows", Pattern: "Google Chrome", Must: Absent}, ""},

		{Rule{Kind: "apt", Must: Absent}, "Say which software the rule is about"},
		{Rule{Kind: "apt", Pattern: "*", Must: Absent}, "matches every package"},
		{Rule{Kind: "apt", Pattern: "tel net", Must: Absent}, "The name of an apt package has no spaces"},
		{Rule{Kind: "apt", Pattern: "tel\tnet", Must: Absent}, "cannot be typed"},
		{Rule{Kind: "deb", Pattern: "telnet", Must: Absent}, `There is no kind of package called "deb"`},
		{Rule{Kind: "apt", Pattern: "telnet"}, "Say what the rule asks"},
		{Rule{Kind: "apt", Pattern: "telnet", Must: "forbidden"}, `"forbidden" is none of them`},
		{Rule{Kind: "apt", Pattern: "telnet", Must: Absent, Version: "1.0"}, "A version is only used when"},
		{Rule{Pattern: "openssl", Must: AtLeast, Version: "3.0"}, "needs a kind of package"},
		{Rule{Kind: "apt", Pattern: "openssl", Must: AtLeast}, "Say which version"},
		{Rule{Kind: "apt", Pattern: "openssl", Must: AtLeast, Version: "3.0 beta"}, `"3.0 beta" is not a version of an apt package`},
		{Rule{Kind: "apk", Pattern: "openssl", Must: AtLeast, Version: "3.3-1"}, `"3.3-1" is not a version of an apk package`},
		{Rule{Kind: "apk", Pattern: "lvm2", Must: AtLeast, Version: "2.03.23"}, "leading zero"},
		{Rule{Kind: "pacman", Pattern: "openssl", Must: AtLeast, Version: "3.0"}, "cannot put the versions of pacman packages in order yet"},
		{Rule{Kind: "apt", Pattern: "telnet", Must: Absent, Tag: "Web Servers"}, "A tag name is"},
		{Rule{Name: strings.Repeat("n", 81), Kind: "apt", Pattern: "telnet", Must: Absent}, "longer than 80"},
	} {
		wrong := RuleCheck(c.rule)
		switch {
		case c.says == "" && len(wrong) > 0:
			t.Errorf("%+v should be kept, but: %v", c.rule, wrong)
		case c.says != "" && (len(wrong) != 1 || !strings.Contains(wrong[0], c.says)):
			t.Errorf("%+v: want one sentence with %q, got %v", c.rule, c.says, wrong)
		}
	}
	// Every fault of a rule is said, not only the first.
	if wrong := RuleCheck(Rule{Kind: "deb", Must: "no"}); len(wrong) != 3 {
		t.Errorf("three faults, %d sentences: %v", len(wrong), wrong)
	}
	// As typed.
	got := RuleTidy(Rule{Name: " No telnet ", Kind: " APT ", Pattern: " telnet* ", Must: " Absent ", Tag: " Servers "})
	want := Rule{Name: "No telnet", Kind: "apt", Pattern: "telnet*", Must: Absent, Tag: "servers"}
	if got != want {
		t.Errorf("tidied to %+v", got)
	}
	if RuleTidy(Rule{Kind: "Any"}).Kind != "" {
		t.Error(`"Any" is every kind`)
	}
}

func TestLifeEvaluate(t *testing.T) {
	software := []model.Package{
		{Kind: "apt", Name: "openssl", Version: "3.0.13-0ubuntu3.5"},
		{Kind: "apt", Name: "openssh-server", Version: "1:9.6p1-3ubuntu13.14"},
		{Kind: "apt", Name: "telnet", Version: "0.17+2.5-3ubuntu4"},
		{Kind: "apt", Name: "telnetd", Version: "0.17+2.5-3ubuntu4"},
		{Kind: "snap", Name: "core22", Version: "20250408"},
		{Kind: "rpm", Name: "openssl", Version: "3.2.2-6.el9_5"},
		{Kind: "apk", Name: "openssl", Version: "3.3.2-r1"},
		{Kind: "apk", Name: "lvm2", Version: "2.03.23-r3"},
		{Kind: "pacman", Name: "openssl", Version: "3.5.0-1"},
		{Kind: "windows", Name: "Google Chrome", Version: "141.0.7390.55"},
	}
	one := func(r Rule, tags ...string) []Finding {
		t.Helper()
		if wrong := RuleCheck(r); len(wrong) > 0 && r.Kind != "pacman" {
			t.Fatalf("the rule %+v cannot be kept: %v", r, wrong)
		}
		return lifeEvaluate([]Rule{r}, tags, software, true)
	}
	expect := func(what string, got []Finding, state string, words ...string) {
		t.Helper()
		if state == "" {
			if len(got) != 0 {
				t.Errorf("%s: want nothing found, got %+v", what, got)
			}
			return
		}
		if len(got) != 1 || got[0].State != state {
			t.Errorf("%s: want one finding, %s; got %+v", what, state, got)
			return
		}
		for _, w := range words {
			if !strings.Contains(got[0].Text, w) {
				t.Errorf("%s: %q does not say %q", what, got[0].Text, w)
			}
		}
	}

	// Must not be installed.
	got := one(Rule{Name: "No telnet", Kind: "apt", Pattern: "telnet*", Must: Absent})
	if len(got) != 2 || got[0].Package != "telnet" || got[1].Package != "telnetd" || got[0].State != Broken ||
		got[0].Text != `telnet (apt) is installed, version 0.17+2.5-3ubuntu4, and the rule "No telnet" says it must not be. Remove it.` {
		t.Errorf("must not be installed: %+v", got)
	}
	expect("must not be installed, and is not", one(Rule{Kind: "apt", Pattern: "rsh-server", Must: Absent}), "")
	expect("must not be installed, every kind", one(Rule{Pattern: "core22", Must: Absent}), Broken, "core22 (snap) is installed")
	expect("a Windows program in any case", one(Rule{Kind: "windows", Pattern: "google chrome", Must: Absent}), Broken, "Google Chrome (windows) is installed")
	expect("a package name in another case", one(Rule{Kind: "apt", Pattern: "OpenSSL", Must: Absent}), "")

	// Must be installed.
	expect("must be installed, and is", one(Rule{Kind: "apt", Pattern: "openssh-server", Must: Present}), "")
	expect("must be installed, and is not", one(Rule{Kind: "apt", Pattern: "auditd", Must: Present}), Broken,
		`Nothing named auditd (apt) is installed, and the rule "apt packages named auditd must be installed" says it must be. Install it.`)
	expect("must be installed, as another kind only", one(Rule{Kind: "apt", Pattern: "core22", Must: Present}), Broken)

	// Must be at least a version, in each kind's own order.
	expect("apt, new enough", one(Rule{Kind: "apt", Pattern: "openssl", Must: AtLeast, Version: "3.0.13-0ubuntu3.5"}), "")
	expect("apt, newer than asked", one(Rule{Kind: "apt", Pattern: "openssl", Must: AtLeast, Version: "3.0.13"}), "")
	expect("apt, too old", one(Rule{Kind: "apt", Pattern: "openssl", Must: AtLeast, Version: "3.0.13-0ubuntu3.10"}), Broken,
		"openssl (apt) is installed, version 3.0.13-0ubuntu3.5", "asks for at least 3.0.13-0ubuntu3.10. Update it.")
	expect("apt, with epochs on both", one(Rule{Kind: "apt", Pattern: "openssh-server", Must: AtLeast, Version: "1:9.6p1"}), "")
	expect("apt, with epochs on both, too old", one(Rule{Kind: "apt", Pattern: "openssh-server", Must: AtLeast, Version: "1:9.8p1"}), Broken)
	expect("rpm, new enough", one(Rule{Kind: "rpm", Pattern: "openssl", Must: AtLeast, Version: "3.2.2"}), "")
	expect("rpm, too old", one(Rule{Kind: "rpm", Pattern: "openssl", Must: AtLeast, Version: "3.2.10"}), Broken)
	expect("rpm, too old by release", one(Rule{Kind: "rpm", Pattern: "openssl", Must: AtLeast, Version: "3.2.2-6.el9_5.1"}), Broken)
	expect("apk, new enough", one(Rule{Kind: "apk", Pattern: "openssl", Must: AtLeast, Version: "3.3.2"}), "")
	expect("apk, new enough by release", one(Rule{Kind: "apk", Pattern: "openssl", Must: AtLeast, Version: "3.3.2-r1"}), "")
	expect("apk, too old by release", one(Rule{Kind: "apk", Pattern: "openssl", Must: AtLeast, Version: "3.3.2-r2"}), Broken)
	expect("apk, too old", one(Rule{Kind: "apk", Pattern: "openssl", Must: AtLeast, Version: "3.3.3"}), Broken)
	expect("at least, and not installed at all", one(Rule{Kind: "apt", Pattern: "nginx", Must: AtLeast, Version: "1.24"}), "")

	// Could not be compared: said, never guessed.
	expect("an epoch on the installed side only", one(Rule{Kind: "apt", Pattern: "openssh-server", Must: AtLeast, Version: "9.8p1"}), Uncertain,
		"could not be worked out", "the installed version carries an epoch (1:)", "as in 1:9.8p1", "Compare the two by hand.")
	expect("an epoch on the rule's side only", one(Rule{Kind: "rpm", Pattern: "openssl", Must: AtLeast, Version: "1:3.2.2"}), Uncertain,
		"the rule's version carries an epoch (1:)")
	expect("an epoch of zero is no epoch", one(Rule{Kind: "rpm", Pattern: "openssl", Must: AtLeast, Version: "0:3.2.2"}), "")
	expect("apk, a leading zero", one(Rule{Kind: "apk", Pattern: "lvm2", Must: AtLeast, Version: "2.1.5"}), Uncertain,
		"differ in a way the order for apk packages does not settle")
	expect("a kind with no order", one(Rule{Kind: "pacman", Pattern: "openssl", Must: AtLeast, Version: "3.5.0-1"}), Uncertain,
		"is not a rule that can be kept")
	if enough, why := IsAtLeast("pacman", "3.5.0-1", "3.5.0-1"); !enough || why != "" {
		t.Errorf("the same version of a kind with no order: %v, %q", enough, why)
	}
	if enough, why := IsAtLeast("pacman", "3.5.0-1", "3.4"); enough || !strings.Contains(why, "cannot put the versions of pacman packages in order yet") {
		t.Errorf("two versions of a kind with no order: %v, %q", enough, why)
	}
	if enough, why := IsAtLeast("apt", "", "1.0"); enough || why == "" {
		t.Errorf("no version reported: %v, %q", enough, why)
	}

	// Tags.
	tagged := Rule{Kind: "apt", Pattern: "telnet", Must: Absent, Tag: "servers"}
	expect("a tagged rule on a device without the tag", one(tagged), "")
	expect("a tagged rule on a device without the tag", one(tagged, "laptops"), "")
	expect("a tagged rule on a device with the tag", one(tagged, "laptops", "servers"), Broken)

	// A device that has not reported what is installed is not one with
	// nothing installed.
	rules := []Rule{
		{Kind: "apt", Pattern: "auditd", Must: Present},
		{Kind: "apt", Pattern: "telnet", Must: Absent},
		{Kind: "apt", Pattern: "telnet", Must: Absent, Tag: "servers"},
	}
	got = lifeEvaluate(rules, nil, nil, false)
	if len(got) != 2 || got[0].State != Uncertain || got[1].State != Uncertain || !strings.Contains(got[0].Text, "has not reported what is installed") {
		t.Errorf("a device that has not reported: %+v", got)
	}
	// One that reported nothing installed breaks only "must be installed".
	got = lifeEvaluate(rules, nil, nil, true)
	if len(got) != 1 || got[0].State != Broken || got[0].Package != "auditd" {
		t.Errorf("a device with nothing installed: %+v", got)
	}
	// A rule that cannot be kept is reported as such, not skipped.
	got = lifeEvaluate([]Rule{{Kind: "apt", Pattern: "openssl", Must: AtLeast, Version: "not a version!"}}, nil, software, true)
	if len(got) != 1 || got[0].State != Uncertain || !strings.Contains(got[0].Text, "is not a version of an apt package") {
		t.Errorf("a rule that cannot be kept: %+v", got)
	}
	// Findings come in the order of the rules.
	got = lifeEvaluate([]Rule{rules[1], rules[0]}, nil, software, true)
	if len(got) != 2 || got[0].Package != "telnet" || got[1].Package != "auditd" {
		t.Errorf("order: %+v", got)
	}
}
