// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"sort"
	"strconv"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// Software rules: what an administrator says about the software on their
// devices, checked against what each device reports as installed.
//
// A rule names software by the kind of package and a pattern for its name,
// and says one of three things: it must not be installed, it must be
// installed, or where it is installed it must be at least a version. It
// holds for every device, or for the devices with one tag.
//
// Versions are compared in the order of the package's own kind. Where
// that cannot be done the finding says so and why; it never guesses.

// What a rule can ask.
const (
	LifeAbsent  = "absent"  // must not be installed
	LifePresent = "present" // must be installed
	LifeAtLeast = "atleast" // where installed, must be at least Version
)

// LifeRule is one rule.
type LifeRule struct {
	// ID is what the portal knows the rule by.
	ID string `json:"id,omitempty"`
	// Name is what the administrator calls the rule. It may be empty.
	Name string `json:"name,omitempty"`
	// Kind is the kind of package, as the inventory names it ("apt",
	// "rpm", "apk", ...). Empty means every kind.
	Kind string `json:"kind,omitempty"`
	// Pattern is the package's name, where * stands for any run of
	// characters and ? for any one.
	Pattern string `json:"pattern"`
	Must    string `json:"must"`
	Version string `json:"version,omitempty"`
	// Tag limits the rule to devices with that tag. Empty means all.
	Tag string `json:"tag,omitempty"`
}

// The states of a finding.
const (
	LifeBroken    = "broken"    // the device does not meet the rule
	LifeUncertain = "uncertain" // whether it meets the rule could not be worked out
)

// LifeFinding is one thing a rule found on one device.
type LifeFinding struct {
	Rule      string `json:"rule"`
	State     string `json:"state"`
	Kind      string `json:"kind,omitempty"`
	Package   string `json:"package,omitempty"`
	Installed string `json:"installed,omitempty"`
	// Text says what was found and what to do, in a sentence or two.
	Text string `json:"text"`
}

// lifeKinds are the kinds of package the inventory reports.
var lifeKinds = []string{"apt", "rpm", "apk", "pacman", "opkg", "pkg", "snap", "flatpak", "windows"}

// lifeKindKnown says k is one of them.
func lifeKindKnown(k string) bool {
	for _, x := range lifeKinds {
		if x == k {
			return true
		}
	}
	return false
}

// lifeOrderedKinds lists the kinds whose versions can be put in order, for
// sentences.
func lifeOrderedKinds() string {
	var out []string
	for k := range lifeOrders {
		out = append(out, k)
	}
	sort.Strings(out)
	return strings.Join(out[:len(out)-1], ", ") + " and " + out[len(out)-1]
}

// lifeRuleTidy puts a rule as typed into the form it is kept in: spaces
// trimmed, and the kind, what it asks and the tag in lower case.
func lifeRuleTidy(r LifeRule) LifeRule {
	r.Name = strings.TrimSpace(r.Name)
	r.Kind = strings.ToLower(strings.TrimSpace(r.Kind))
	if r.Kind == "any" || r.Kind == "all" {
		r.Kind = ""
	}
	r.Pattern = strings.TrimSpace(r.Pattern)
	r.Must = strings.ToLower(strings.TrimSpace(r.Must))
	r.Version = strings.TrimSpace(r.Version)
	r.Tag = strings.ToLower(strings.TrimSpace(r.Tag))
	return r
}

// lifeRuleCheck says what is wrong with a rule, a sentence for each
// fault. It returns nothing for a rule that can be kept. Tidy the rule
// first.
func lifeRuleCheck(r LifeRule) []string {
	var wrong []string
	if len(r.Name) > 80 {
		wrong = append(wrong, "The name is longer than 80 characters.")
	}
	if r.Kind != "" && !lifeKindKnown(r.Kind) {
		wrong = append(wrong, "There is no kind of package called "+strconv.Quote(r.Kind)+". The kinds are "+strings.Join(lifeKinds, ", ")+", or leave it empty for every kind.")
	}
	switch {
	case r.Pattern == "":
		wrong = append(wrong, "Say which software the rule is about: a package name, where * stands for any run of characters.")
	case len(r.Pattern) > 255:
		wrong = append(wrong, "The package name is longer than 255 characters.")
	case strings.Trim(r.Pattern, "*?") == "":
		wrong = append(wrong, "A package name of only * and ? matches every package. Name the software the rule is about.")
	default:
		for _, c := range r.Pattern {
			if c < ' ' || c == 0x7f {
				wrong = append(wrong, "The package name has a character in it that cannot be typed, such as a tab or a line break.")
				break
			}
		}
		if r.Kind != "windows" && r.Kind != "" && strings.Contains(r.Pattern, " ") {
			wrong = append(wrong, "The name of "+lifeArticle(r.Kind)+" package has no spaces in it. Use * where the name varies.")
		}
	}
	switch r.Must {
	case LifeAbsent, LifePresent:
		if r.Version != "" {
			wrong = append(wrong, "A version is only used when the rule asks for at least a version. Take it out, or change what the rule asks.")
		}
	case LifeAtLeast:
		order := lifeOrders[r.Kind]
		switch {
		case r.Kind == "":
			wrong = append(wrong, "A rule that asks for at least a version needs a kind of package, because each kind puts its versions in order differently.")
		case order == nil && lifeKindKnown(r.Kind):
			wrong = append(wrong, "patchbreech cannot put the versions of "+r.Kind+" packages in order yet, so it could not check this rule. It can for "+lifeOrderedKinds()+".")
		case r.Version == "":
			wrong = append(wrong, "Say which version the software must be at least.")
		case order != nil:
			if _, ok := order(r.Version, r.Version); !ok {
				wrong = append(wrong, strconv.Quote(r.Version)+" is not a version of "+lifeArticle(r.Kind)+" package. "+lifeVersionHelp[r.Kind])
			} else if p, _ := lifeApkParse(r.Version); r.Kind == "apk" && !p.plain() {
				wrong = append(wrong, strconv.Quote(r.Version)+" has a number written with a leading zero, or a commit hash, and Alpine does not say how those are put in order. Write the version without it.")
			}
		}
	case "":
		wrong = append(wrong, "Say what the rule asks: that the software must not be installed, must be installed, or must be at least a version.")
	default:
		wrong = append(wrong, "A rule asks one of three things: "+LifeAbsent+" (must not be installed), "+LifePresent+" (must be installed) or "+LifeAtLeast+" (must be at least a version). "+strconv.Quote(r.Must)+" is none of them.")
	}
	if r.Tag != "" && !model.ValidTag(r.Tag) {
		wrong = append(wrong, "A"+model.TagNameWords[1:]+".")
	}
	return wrong
}

// lifeVersionHelp says what a version of each kind looks like.
var lifeVersionHelp = map[string]string{
	"apt": "One looks like 3.0.13-0ubuntu3 or 1:9.6p1-3: digits, letters, dots, plus signs and tildes, with a number and a colon in front when it has an epoch.",
	"rpm": "One looks like 3.2.2-6.el9 or 1:3.2.2: no spaces, with a number and a colon in front when it has an epoch.",
	"apk": "One looks like 3.3.2-r1 or 1.2.5_rc1: numbers joined by dots, then an optional letter, suffixes such as _rc1 or _p2, and a release such as -r1.",
}

// lifeArticle puts "an" or "a" before a kind, by how the kind is said:
// "an apt package", "an rpm package", "a pacman package".
func lifeArticle(kind string) string {
	switch kind {
	case "apt", "apk", "opkg", "rpm":
		return "an " + kind
	}
	return "a " + kind
}

// lifeMatch says whether a name fits a pattern, where * stands for any run
// of characters and ? for any one. The names of Windows programs are
// matched without regard to case; package names are not.
func lifeMatch(pattern, name string, foldCase bool) bool {
	if foldCase {
		pattern, name = strings.ToLower(pattern), strings.ToLower(name)
	}
	p, n := []rune(pattern), []rune(name)
	// star is where the last * was, and mark where in the name it began
	// to stand for nothing; on a mismatch it takes one more character.
	i, j, star, mark := 0, 0, -1, 0
	for j < len(n) {
		switch {
		case i < len(p) && (p[i] == '?' || p[i] == n[j]) && p[i] != '*':
			i++
			j++
		case i < len(p) && p[i] == '*':
			star, mark = i, j
			i++
		case star >= 0:
			mark++
			i, j = star+1, mark
		default:
			return false
		}
	}
	for i < len(p) && p[i] == '*' {
		i++
	}
	return i == len(p)
}

// lifeRuleSays puts a rule in words, for a rule without a name and for
// the page that lists them.
func lifeRuleSays(r LifeRule) string {
	what := "packages"
	if r.Kind != "" {
		what = r.Kind + " packages"
	}
	what += " named " + r.Pattern
	var s string
	switch r.Must {
	case LifeAbsent:
		s = what + " must not be installed"
	case LifePresent:
		s = what + " must be installed"
	case LifeAtLeast:
		s = what + " must be at least version " + r.Version
	default:
		s = what
	}
	if r.Tag != "" {
		s += ", on devices tagged " + r.Tag
	}
	return s
}

// lifeRuleLabel is the name a finding gives its rule.
func lifeRuleLabel(r LifeRule) string {
	if r.Name != "" {
		return r.Name
	}
	return lifeRuleSays(r)
}

// lifeRuleApplies says whether a rule holds for a device with these tags.
func lifeRuleApplies(r LifeRule, tags []string) bool {
	if r.Tag == "" {
		return true
	}
	for _, t := range tags {
		if t == r.Tag {
			return true
		}
	}
	return false
}

// lifeAtLeast says whether an installed version is at least the one a
// rule asks for. When it cannot tell, the last result says why.
func lifeAtLeast(kind, installed, wanted string) (enough bool, why string) {
	order := lifeOrders[kind]
	if order == nil {
		if installed == wanted {
			return true, ""
		}
		return false, "patchbreech cannot put the versions of " + kind + " packages in order yet"
	}
	if installed == "" {
		return false, "the device reported no version for it"
	}
	// An epoch outranks everything after it, so a version written without
	// one is not comparable with one that has it: the person who wrote
	// 2.0 meant the 2.0 they see, not "older than any 1:".
	ei, _ := lifeEpoch(installed)
	ew, _ := lifeEpoch(wanted)
	if (ei == "") != (ew == "") && lifeNumCompare(ei, ew) != 0 {
		if ei != "" {
			return false, "the installed version carries an epoch (" + ei + ":) and the rule's version does not; write the rule's version with its epoch, as in " + ei + ":" + wanted
		}
		return false, "the rule's version carries an epoch (" + ew + ":) and the installed version was reported without one"
	}
	if kind == "apk" && !strings.Contains(wanted, "-r") {
		// Without a release the rule means any build of that version.
		wanted += "-r0"
	}
	d, ok := order(installed, wanted)
	if !ok {
		return false, "these two versions differ in a way the order for " + kind + " packages does not settle"
	}
	return d >= 0, ""
}

// lifeEvaluate checks one device against the rules: its tags, what it
// reported as installed, and whether it has reported that at all (a
// device that has not is not the same as one with nothing installed). It
// returns what was found, in the order of the rules and then of the
// packages; nothing when the device meets every rule that holds for it.
func lifeEvaluate(rules []LifeRule, tags []string, software []model.Package, reported bool) []LifeFinding {
	var out []LifeFinding
	for _, r := range rules {
		if !lifeRuleApplies(r, tags) {
			continue
		}
		label := lifeRuleLabel(r)
		if wrong := lifeRuleCheck(r); len(wrong) > 0 {
			out = append(out, LifeFinding{Rule: label, State: LifeUncertain,
				Text: "The rule " + strconv.Quote(label) + " could not be checked because it is not a rule that can be kept: " + wrong[0]})
			continue
		}
		if !reported {
			out = append(out, LifeFinding{Rule: label, State: LifeUncertain,
				Text: "The rule " + strconv.Quote(label) + " could not be checked: this device has not reported what is installed on it."})
			continue
		}
		matched := false
		for _, pkg := range software {
			if (r.Kind != "" && pkg.Kind != r.Kind) || !lifeMatch(r.Pattern, pkg.Name, pkg.Kind == "windows") {
				continue
			}
			matched = true
			f := LifeFinding{Rule: label, Kind: pkg.Kind, Package: pkg.Name, Installed: pkg.Version}
			is := pkg.Name + " (" + pkg.Kind + ") is installed"
			if pkg.Version != "" {
				is += ", version " + pkg.Version
			}
			switch r.Must {
			case LifeAbsent:
				f.State = LifeBroken
				f.Text = is + ", and the rule " + strconv.Quote(label) + " says it must not be. Remove it."
			case LifeAtLeast:
				enough, why := lifeAtLeast(pkg.Kind, pkg.Version, r.Version)
				switch {
				case why != "":
					f.State = LifeUncertain
					f.Text = is + ". Whether that is at least " + r.Version + ", as the rule " + strconv.Quote(label) + " asks, could not be worked out: " + why + ". Compare the two by hand."
				case !enough:
					f.State = LifeBroken
					f.Text = is + ", and the rule " + strconv.Quote(label) + " asks for at least " + r.Version + ". Update it."
				}
			}
			if f.State != "" {
				out = append(out, f)
			}
		}
		if r.Must == LifePresent && !matched {
			what := r.Pattern
			if r.Kind != "" {
				what += " (" + r.Kind + ")"
			}
			out = append(out, LifeFinding{Rule: label, State: LifeBroken, Kind: r.Kind, Package: r.Pattern,
				Text: "Nothing named " + what + " is installed, and the rule " + strconv.Quote(label) + " says it must be. Install it."})
		}
	}
	return out
}
