// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func lifeSign(n int) string {
	switch {
	case n < 0:
		return "<"
	case n > 0:
		return ">"
	}
	return "="
}

// lifeOracle reads a file of pairs with what the publisher's own tool
// said of each, taken on a real machine. The files' first lines say which
// tool, which machine and when.
func lifeOracle(t *testing.T, name string) [][3]string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	var out [][3]string
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) != 3 || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, [3]string{f[0], f[1], f[2]})
	}
	if len(out) < 300 {
		t.Fatalf("%s holds %d pairs, fewer than the few hundred it should", name, len(out))
	}
	return out
}

// Each order must say what the real tool said, for every pair, and must
// never decline one: Debian and RPM put every pair in order.
func TestLifeOrderAgainstDpkg(t *testing.T) {
	for _, p := range lifeOracle(t, "life-order-deb.txt") {
		got, ok := lifeDebCompare(p[0], p[1])
		if !ok || lifeSign(got) != p[2] {
			t.Errorf("%s against %s: dpkg says %s, this says %s (answered: %v)", p[0], p[1], p[2], lifeSign(got), ok)
		}
	}
}

func TestLifeOrderAgainstRpm(t *testing.T) {
	for _, file := range []string{"life-order-rpm.txt", "life-order-rpm-leap.txt"} {
		for _, p := range lifeOracle(t, file) {
			got, ok := lifeRpmCompare(p[0], p[1])
			if !ok || lifeSign(got) != p[2] {
				t.Errorf("%s: %s against %s: rpm says %s, this says %s (answered: %v)", file, p[0], p[1], p[2], lifeSign(got), ok)
			}
		}
	}
}

// Alpine's order may decline a pair, and must be right whenever it does
// not. What apk calls invalid it must decline.
func TestLifeOrderAgainstApk(t *testing.T) {
	answered, declined := 0, 0
	for _, p := range lifeOracle(t, "life-order-apk.txt") {
		got, ok := lifeApkCompare(p[0], p[1])
		switch {
		case p[2] == "!invalid":
			if ok {
				t.Errorf("%s against %s: apk calls one of them invalid, this answered %s", p[0], p[1], lifeSign(got))
			}
		case !ok:
			declined++
			t.Logf("declined: %s against %s (apk says %s)", p[0], p[1], p[2])
		case lifeSign(got) != p[2]:
			t.Errorf("%s against %s: apk says %s, this says %s", p[0], p[1], p[2], lifeSign(got))
		default:
			answered++
		}
	}
	t.Logf("answered %d pairs as apk does, declined %d", answered, declined)
	if answered < 300 {
		t.Errorf("only %d pairs answered", answered)
	}
}

// Turning a pair round must turn the answer round.
func TestLifeOrderTurnsRound(t *testing.T) {
	for name, order := range lifeOrders {
		file := map[string]string{"apt": "life-order-deb.txt", "rpm": "life-order-rpm.txt", "apk": "life-order-apk.txt"}[name]
		for _, p := range lifeOracle(t, file) {
			ab, ok1 := order(p[0], p[1])
			ba, ok2 := order(p[1], p[0])
			if ok1 != ok2 || lifeSign(ab) != lifeSign(-ba) {
				t.Errorf("%s: %s against %s gives %s (%v), turned round %s (%v)", name, p[0], p[1], lifeSign(ab), ok1, lifeSign(ba), ok2)
			}
		}
	}
}

// The examples the publishers give in their own descriptions.
func TestLifeOrderPublishersExamples(t *testing.T) {
	type c struct{ a, b, want string }
	deb := []c{
		// Debian Policy 5.6.12: "~~", "~~a", "~", the empty part, "a".
		{"1~~", "1~~a", "<"}, {"1~~a", "1~", "<"}, {"1~", "1", "<"}, {"1", "1a", "<"},
		{"1.0~beta1~svn1245", "1.0~beta1", "<"}, {"1.0~beta1", "1.0", "<"},
		{"1.0", "1.0-0", "="}, {"1:0.9", "2.0", ">"},
	}
	for _, x := range deb {
		if got, ok := lifeDebCompare(x.a, x.b); !ok || lifeSign(got) != x.want {
			t.Errorf("deb %s against %s: want %s, got %s (answered: %v)", x.a, x.b, x.want, lifeSign(got), ok)
		}
	}
	rpm := []c{
		// rpm-version(7), "Comparing" and "Examples".
		{"abc123", "abc0123", "="}, {"abc123", "abc.000123", "="}, {"0.0", "0", ">"},
		{"1.xyz", "1.0", "<"}, {"1.xyz", "1", ">"}, {"1.0", "1+0", "="}, {"1.0", "1+.+0", "="},
		{"2.0~beta1", "2.0", "<"}, {"2.0~beta1", "2.0~rc1", "<"}, {"2.0~beta1", "1.0", ">"},
		{"2.0^150825", "2.0", ">"}, {"2.0^150825", "2.0.1", "<"},
		{"123", "99", ">"}, {"123", "321", "<"}, {"1.0.1", "1.0", ">"}, {"1.0.1", "1.0.2", "<"},
		{"2.60.1-1", "2.0", ">"}, {"2.60.1-1", "2.60", ">"}, {"2.60.1-1", "3.0", "<"},
		{"1.0-5", "1.0", ">"}, {"1.0-5", "1.0-1", ">"}, {"1.0-5", "1.0.1", "<"},
		{"5:3.0-1", "6.0-1", ">"}, {"5:3.0-1", "4:6.0-1", ">"}, {"5:3.0-1", "5:3.1-1", "<"},
		{"1.0~beta2", "0.99", ">"}, {"1.0~beta2", "1.0~beta1", ">"}, {"1.0~beta2", "1.0", "<"},
		{"2.0^20250611", "2.0", ">"}, {"2.0^20250611", "2.0.1", "<"}, {"1.f", "1c.f", ">"},
	}
	for _, x := range rpm {
		if got, ok := lifeRpmCompare(x.a, x.b); !ok || lifeSign(got) != x.want {
			t.Errorf("rpm %s against %s: want %s, got %s (answered: %v)", x.a, x.b, x.want, lifeSign(got), ok)
		}
	}
	// apk-package(5): alpha, beta, pre, rc, no suffix, cvs, svn, git, hg, p.
	apk := []string{"1.0_alpha1", "1.0_beta1", "1.0_pre1", "1.0_rc1", "1.0", "1.0_cvs1", "1.0_svn1", "1.0_git1", "1.0_hg1", "1.0_p1"}
	for i := 0; i+1 < len(apk); i++ {
		if got, ok := lifeApkCompare(apk[i], apk[i+1]); !ok || got >= 0 {
			t.Errorf("apk %s against %s: want <, got %s (answered: %v)", apk[i], apk[i+1], lifeSign(got), ok)
		}
	}
}

// What is not a version, or cannot be put in order, is declined.
func TestLifeOrderDeclines(t *testing.T) {
	type c struct{ a, b string }
	for _, x := range []c{{"", "1.0"}, {"1.0", "1.0 beta"}, {"1.0_1", "1.0"}, {"-1", "1.0"}, {"é", "1"}} {
		if got, ok := lifeDebCompare(x.a, x.b); ok {
			t.Errorf("deb %q against %q answered %s", x.a, x.b, lifeSign(got))
		}
	}
	for _, x := range []c{{"", "1.0"}, {"1.0", "1.0 beta"}, {"1.0-", "1.0"}, {"-1", "1.0"}, {"1.α", "1.β"}} {
		if got, ok := lifeRpmCompare(x.a, x.b); ok {
			t.Errorf("rpm %q against %q answered %s", x.a, x.b, lifeSign(got))
		}
	}
	for _, x := range []c{
		{"", "1.0"}, {"1.0-1", "1.0"}, {"abc", "1.0"}, {"1.0_foo1", "1.0"}, {"1..0", "1.0"}, {"1.0-r", "1.0"},
		{"1.05", "1.5"},        // a leading zero
		{"1.0", "1.00"},        // a leading zero
		{"1.0~abc", "1.0~abd"}, // hashes
		{"1.0a", "1.0.1"},      // a letter against a further number
		{"1.0", "1.0-r0"},      // a release of zero against none
		{"1.0_rc", "1.0_rc0"},  // a suffix without its number against one with
	} {
		if got, ok := lifeApkCompare(x.a, x.b); ok {
			t.Errorf("apk %q against %q answered %s", x.a, x.b, lifeSign(got))
		}
	}
	// The same string is the same version, even where its order is open.
	if got, ok := lifeApkCompare("1.05-r1", "1.05-r1"); !ok || got != 0 {
		t.Errorf("apk 1.05-r1 against itself: %d, %v", got, ok)
	}
}
