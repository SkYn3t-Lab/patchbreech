// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"errors"
	"path"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// A pattern of names said as a regular expression matches what the
// pattern matches, for every pattern of plain characters, * and ? that
// can be made of a few characters chosen to be awkward, against every
// name made of the same; and a pattern it cannot be sure of is refused.
func TestAPatternAsARegularExpression(t *testing.T) {
	alphabet := []string{"a", "b", "*", "?", ".", "+", "-", "/", "(", "$", "|", "{", "]", " "}
	var words []string
	var build func(prefix string, left int)
	build = func(prefix string, left int) {
		words = append(words, prefix)
		if left == 0 {
			return
		}
		for _, c := range alphabet {
			build(prefix+c, left-1)
		}
	}
	build("", 3)
	names := []string{"", "a", "b", "ab", "ba", "aab", "a.b", "a+b", "a-b", "a/b", "/", "a(b", "a$", "a|b", "a{", "a]", "a b", "abab", ".", "+", "*", "?", "a*b", "a?b"}
	compared := 0
	for _, pattern := range words {
		re, err := globRegex(pattern)
		if err != nil {
			t.Fatalf("the pattern %q was refused: %v", pattern, err)
		}
		compiled, err := regexp.Compile(re)
		if err != nil {
			t.Fatalf("the pattern %q became %q, which is no regular expression: %v", pattern, re, err)
		}
		for _, name := range names {
			want, err := path.Match(pattern, name)
			if err != nil {
				t.Fatalf("path.Match(%q, %q): %v", pattern, name, err)
			}
			if got := compiled.MatchString(name); got != want {
				t.Fatalf("the pattern %q against the name %q: as %q it matches: %v, and path.Match says %v", pattern, name, re, got, want)
			}
			compared++
		}
	}
	if compared < 50000 {
		t.Errorf("only %d comparisons were made", compared)
	}
	for _, pattern := range []string{"lib[abc]*", "a\\*b", "größe*", "tab\there"} {
		if _, err := globRegex(pattern); !errors.Is(err, errNotInSQL) {
			t.Errorf("the pattern %q was not refused: %v", pattern, err)
		}
	}
}

// The query says what it can and refuses what it cannot be sure of.
func TestWhatAChoiceAsksOfTheDatabase(t *testing.T) {
	now := time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)
	where, args, err := chosenQuery(model.Selection{Mode: "match+routine", Match: "lib*", Providers: []string{"apt"}, Exclude: []string{"LibC*"}}, 3, now, 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"u.available <> ''", "u.blocked = ''", "u.provider = ANY($2::text[])", "u.name ~ $3", "u.takes = $4", "lower(u.name) !~ $5", "y.first_seen > $6"} {
		if !strings.Contains(where, want) {
			t.Errorf("%q is not in what is asked:\n%s", want, where)
		}
	}
	if len(args) != 5 || args[1] != "^lib[^/]*$" || args[2] != model.ImpactRoutine || args[3] != "^libc[^/]*$" || !args[4].(time.Time).Equal(now.Add(-72*time.Hour)) {
		t.Errorf("the values asked with: %v", args)
	}
	for what, s := range map[string]model.Selection{
		"a pattern with a class":    {Mode: "match", Match: "lib[ab]"},
		"a name left out by one":    {Mode: "all", Exclude: []string{"x\\y"}},
		"updates left for a device": {Mode: "all", Young: []string{"apt|curl"}},
	} {
		if _, _, err := chosenQuery(s, 0, now, 2); !errors.Is(err, errNotInSQL) {
			t.Errorf("%s was not refused: %v", what, err)
		}
	}
	if where, _, err := chosenQuery(model.Selection{Mode: "none"}, 0, now, 2); err != nil || !strings.Contains(where, "false") {
		t.Errorf("a choice of nothing asks %q (%v)", where, err)
	}
}

// What installing takes is written beside an update that can be
// installed, and nothing beside one that cannot.
func TestWhatIsWrittenBesideAnUpdate(t *testing.T) {
	can := model.Update{Provider: "apt", Name: "curl", Current: "1.0", Target: "1.1"}
	if got := takesWord(can); got != model.ImpactOf(can).Class() || got == "" {
		t.Errorf("beside an update that can be installed: %q", got)
	}
	held := can
	held.Blocked = "held"
	nameless := model.Update{Provider: "apt", Name: "curl"}
	if takesWord(held) != "" || takesWord(nameless) != "" {
		t.Errorf("beside an update that cannot be installed: %q and %q", takesWord(held), takesWord(nameless))
	}
}
