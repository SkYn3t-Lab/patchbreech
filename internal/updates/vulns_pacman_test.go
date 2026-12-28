// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// The examples Arch gives in vercmp(8), alpm-pkgver(7), alpm-epoch(7) and
// alpm-pkgrel(7).
func TestPacmanCompareArchsExamples(t *testing.T) {
	for _, x := range [][3]string{
		{"1.0a", "1.0b", "<"}, {"1.0b", "1.0beta", "<"}, {"1.0beta", "1.0p", "<"}, {"1.0p", "1.0pre", "<"},
		{"1.0pre", "1.0rc", "<"}, {"1.0rc", "1.0", "<"}, {"1.0", "1.0.a", "<"}, {"1.0.a", "1.0.1", "<"},
		{"1", "1.0", "<"}, {"1.0", "1.1", "<"}, {"1.1", "1.1.1", "<"}, {"1.1.1", "1.2", "<"}, {"1.2", "2.0", "<"}, {"2.0", "3.0.0", "<"},
		{"2:1.0-1", "1:3.6-1", ">"}, {"1.5-1", "1.5", "="}, {"1.5-1", "1.5-2", "<"},
		{"1", "2", "<"}, {"2.0-1", "1.7-6", ">"}, {"2.0", "2.0-13", "="}, {"4.34", "1:001", "<"},
		{"1.0.0", "1.1.0", "<"}, {"1.2.0", "1.foo.0", ">"}, {"foo.0", "boo.0", ">"}, {"1.0", "1.0", "="},
		{"alpha0", "beta0", "<"}, {"alpha1", "alpha02", "<"}, {"1alpha0", "2alpha0", "<"}, {"alpha1", "alpha.0", "<"},
		{"1...0", "1.2", ">"}, {"1", "1.foo", "<"}, {"1.0", "1.0foo.2", ">"}, {"1.foo", "1.foo2", "<"}, {"0001", "1", "="},
		{"1.0.0", "1:0.9.0", "<"}, {"1:1.0.0", "2:1.0.0", "<"},
		{"1.0.0-1", "1.0.0-2", "<"}, {"1.0.0-1", "1.0.0-1.0", "<"}, {"1.0.0-1.0", "1.0.0-2.0", "<"}, {"1:1.0.0-1", "1.0.0-2", ">"},
	} {
		ab, ok1 := pacmanCompare(x[0], x[1])
		ba, ok2 := pacmanCompare(x[1], x[0])
		if !ok1 || !ok2 || orderSign(ab) != x[2] || orderSign(-ba) != x[2] {
			t.Errorf("%s against %s: want %s, got %s (%v), turned round %s (%v)", x[0], x[1], x[2], orderSign(ab), ok1, orderSign(ba), ok2)
		}
	}
	// What Arch calls unintended, or does not allow, is declined.
	for _, v := range []string{"", "1.", ".1", "1.0-", "-1", "x:1.0-1", ":1.0-1", "1.0-r1", "1 0", "1.0é-1", "1/0-1", "1.0-1-1"} {
		if _, ok := pacmanCompare(v, "1.0-1"); ok {
			t.Errorf("%q was compared", v)
		}
		if _, ok := pacmanCompare("1.0-1", v); ok {
			t.Errorf("%q was compared (second)", v)
		}
	}
}

// The order must say what the real vercmp said on an Arch machine, for
// every pair, and must not decline one of them.
func TestPacmanCompareAgainstVercmp(t *testing.T) {
	for _, p := range orderOracle(t, "order-pacman.txt") {
		got, ok := pacmanCompare(p[0], p[1])
		back, ok2 := pacmanCompare(p[1], p[0])
		if !ok || !ok2 || orderSign(got) != p[2] || orderSign(-back) != p[2] {
			t.Errorf("%s against %s: vercmp says %s, this says %s (answered: %v), turned round %s", p[0], p[1], p[2], orderSign(got), ok, orderSign(back))
		}
	}
}

// archTrackerSample is entries of Arch's security tracker as it published
// them on 2026-10-07, the last with all but the first of its CVE numbers
// left out.
const archTrackerSample = `[
{"name": "AVG-2908", "packages": ["linux"], "status": "Fixed", "severity": "High", "type": "privilege escalation", "affected": "4.14.1-1", "fixed": "6.19.12-1", "ticket": null, "issues": ["CVE-2026-31431"], "advisories": []},
{"name": "AVG-2907", "packages": ["djvulibre"], "status": "Vulnerable", "severity": "High", "type": "arbitrary code execution", "affected": "3.5.28-6", "fixed": null, "ticket": null, "issues": ["CVE-2025-53367"], "advisories": []},
{"name": "AVG-2906", "packages": ["python-pillow"], "status": "Fixed", "severity": "High", "type": "arbitrary code execution", "affected": "11.2.0-1", "fixed": "11.3.0-1", "ticket": null, "issues": ["CVE-2025-48379"], "advisories": []},
{"name": "AVG-2900", "packages": ["erlang"], "status": "Fixed", "severity": "Medium", "type": "arbitrary file overwrite", "affected": "28.0-2", "fixed": "28.0.1-1", "ticket": null, "issues": ["CVE-2025-4748"], "advisories": []},
{"name": "AVG-2895", "packages": ["curl"], "status": "Fixed", "severity": "Low", "type": "denial of service", "affected": "8.14.0-2", "fixed": "8.14.1-1", "ticket": null, "issues": ["CVE-2025-5399"], "advisories": ["ASA-202506-2"]},
{"name": "AVG-2892", "packages": ["samba"], "status": "Fixed", "severity": "Low", "type": "access restriction bypass", "affected": "4.22.1-1", "fixed": "4.22.2-1", "ticket": null, "issues": ["CVE-2025-0620"], "advisories": ["ASA-202506-3"]},
{"name": "AVG-2845", "packages": ["libcurl-gnutls", "libcurl-compat", "curl"], "status": "Fixed", "severity": "High", "type": "multiple issues", "affected": "8.3.0-1", "fixed": "8.4.0-1", "ticket": null, "issues": ["CVE-2023-38546", "CVE-2023-38545"], "advisories": []},
{"name": "AVG-2843", "packages": ["vim"], "status": "Unknown", "severity": "Unknown", "type": "unknown", "affected": "9.0.1224-1", "fixed": "9.0.1225-1", "ticket": null, "issues": ["CVE-2023-0433"], "advisories": []}
]`

func TestPacmanFixes(t *testing.T) {
	found := parsePacman(`curl 8.14.0-2 -> 8.22.0-1
erlang 27.3.4-1 -> 28.1-1
libcurl-gnutls 8.3.0-1 -> 8.3.0-2
linux 6.14.9.arch1-1 -> 7.2.9.arch1-1
python-pillow 11.2.1-1 -> 12.3.0-1
samba 2:4.22.1-1 -> 2:4.25.0-1
djvulibre 3.5.28-6 -> 3.5.29-1
vim 9.0.1224-1 -> 9.1.0-1
`)
	pacmanFixes(found, archGroups(archTrackerSample))
	want := map[string]string{
		"curl":           "CVE-2025-5399 low",        // installed is the affected version; the 2023 entry was fixed before it
		"erlang":         "",                         // installed is older than the version the tracker found affected
		"libcurl-gnutls": "",                         // the update stops short of the fixed version
		"linux":          "CVE-2026-31431 important", // installed lies between affected and fixed
		"python-pillow":  "CVE-2025-48379 important", // the same
		"samba":          "",                         // the tracker's versions lack the epoch the package has
		"djvulibre":      "",                         // no fix published
		"vim":            "",                         // the tracker does not call it fixed
	}
	for _, u := range found {
		got := strings.TrimSpace(strings.Join(u.CVEs, " ") + " " + u.Severity)
		if got != want[u.Name] || u.Security != (want[u.Name] != "") {
			t.Errorf("%s: got %q (security fix: %v), want %q", u.Name, got, u.Security, want[u.Name])
		}
	}
	if archGroups("<html>busy</html>") != nil || archGroups("") != nil {
		t.Error("something that is not the tracker's list was read as one")
	}
}

// archMachine is a machine that answers what an Arch machine would, with a
// tracker that may be out of reach.
type archMachine struct {
	id      string
	tracker string
	fetched int
}

func (m *archMachine) Run(_ context.Context, name string, args ...string) (string, error) {
	switch name {
	case "sh":
		return m.id, nil
	case "curl":
		m.fetched++
		if m.tracker == "" {
			return "", errors.New("curl: (6) Could not resolve host")
		}
		return m.tracker, nil
	}
	return "", errors.New("unexpected command " + name)
}

func TestArchTrackerFetching(t *testing.T) {
	reset := func() {
		archTracker = kept{}
		archTrackerQuiet.until = time.Time{}
	}
	reset()
	defer reset()
	pending := func() []model.Update { return parsePacman("curl 8.14.0-2 -> 8.22.0-1\n") }

	// Out of reach: asked for once, then left alone, and nothing is claimed.
	down := &archMachine{id: "arch"}
	for i := 0; i < 3; i++ {
		found := pending()
		pacmanProvider{x: down}.fixed(context.Background(), found)
		if found[0].CVEs != nil || found[0].Security {
			t.Fatalf("something was claimed with no tracker: %+v", found[0])
		}
	}
	if down.fetched != 1 {
		t.Errorf("an unreachable tracker was asked for %d times in three checks, want 1", down.fetched)
	}

	// An answer that is not the list counts as no answer.
	reset()
	odd := &archMachine{id: "arch", tracker: "<html>maintenance</html>"}
	found := pending()
	pacmanProvider{x: odd}.fixed(context.Background(), found)
	pacmanProvider{x: odd}.fixed(context.Background(), found)
	if odd.fetched != 1 || found[0].CVEs != nil {
		t.Errorf("a page that is not the list: fetched %d times, claimed %v", odd.fetched, found[0].CVEs)
	}

	// In reach: fetched once and kept.
	reset()
	up := &archMachine{id: "arch\n", tracker: archTrackerSample}
	for i := 0; i < 3; i++ {
		found = pending()
		pacmanProvider{x: up}.fixed(context.Background(), found)
		if strings.Join(found[0].CVEs, " ") != "CVE-2025-5399" || found[0].Severity != "low" || !found[0].Security {
			t.Fatalf("curl: %+v", found[0])
		}
	}
	if up.fetched != 1 {
		t.Errorf("the tracker was fetched %d times in three checks, want 1", up.fetched)
	}

	// A relative of Arch is told nothing, and the tracker is not asked.
	reset()
	other := &archMachine{id: "manjaro", tracker: archTrackerSample}
	found = pending()
	pacmanProvider{x: other}.fixed(context.Background(), found)
	if other.fetched != 0 || found[0].CVEs != nil {
		t.Errorf("a relative of Arch: fetched %d times, claimed %v", other.fetched, found[0].CVEs)
	}
}

func orderSign(n int) string {
	switch {
	case n < 0:
		return "<"
	case n > 0:
		return ">"
	}
	return "="
}

// orderOracle reads a file of pairs with what the publisher's own tool
// said of each, taken on a real machine. The files' first lines say which
// tool, which machine and when.
func orderOracle(t *testing.T, name string) [][3]string {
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
