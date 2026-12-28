// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/version"
)

// readMetrics reads the text format as a monitoring system does, and fails
// for a line that is not of it or a number nothing describes.
func readMetrics(t *testing.T, said string) map[string]float64 {
	t.Helper()
	line := regexp.MustCompile(`^([a-z_]+)((?:\{[a-z_]+="(?:[^"\\\n]|\\["\\n])*"\})?) ([0-9.e+]+)$`)
	out, described := map[string]float64{}, ""
	if !strings.HasSuffix(said, "\n") {
		t.Error("the last line does not end")
	}
	lines := strings.Split(strings.TrimSuffix(said, "\n"), "\n")
	for i, s := range lines {
		if rest, ok := strings.CutPrefix(s, "# HELP "); ok {
			name, _, _ := strings.Cut(rest, " ")
			if i+1 >= len(lines) || !strings.HasPrefix(lines[i+1], "# TYPE "+name+" ") {
				t.Errorf("%s has no type", name)
			}
			described = name
			continue
		}
		if strings.HasPrefix(s, "# TYPE ") {
			continue
		}
		m := line.FindStringSubmatch(s)
		if m == nil || m[1] != described || !strings.HasPrefix(m[1], "patchbreech_") {
			t.Errorf("no line of a number: %q", s)
			continue
		}
		v, err := strconv.ParseFloat(m[3], 64)
		if _, twice := out[m[1]+m[2]]; err != nil || twice {
			t.Errorf("%q: %v, twice %v", s, err, twice)
		}
		out[m[1]+m[2]] = v
	}
	return out
}

func TestAMonitoringSystemReadsTheNumbers(t *testing.T) {
	defer logs.Reset()
	s := newSite(t) // with two devices, each with one security fix of apt pending
	var first string
	for _, name := range []string{"web-01", "web-02", "db-01"} {
		tok, _ := s.p.NewEnrollToken()
		id, secret, err := s.p.Enroll(tok, name)
		if err != nil {
			t.Fatal(err)
		}
		if name == "db-01" {
			continue // waits for its first report
		}
		if name == "web-01" {
			first = id
		}
		if err := s.p.Accept(id, secret, &model.Report{Hostname: name, OS: "linux", Arch: "amd64", Agent: "a", Providers: []string{"apt", "snap"}, RebootRequired: name == "web-02", Updates: []model.Update{
			{Provider: "apt", Name: "openssl", Current: "1", Target: "2", Security: true, Severity: "critical", CVEs: []string{"CVE-2034-0001", "CVE-2034-0002"}},
			{Provider: "snap", Name: "core22", Current: "1", Target: "2"},
		}}); err != nil {
			t.Fatal(err)
		}
	}
	s.p.learnExploited(map[string]bool{"CVE-2034-0002": true})
	s.account("alex", "admin")
	both := map[string]string{areaOverview: levelRead, areaVulns: levelRead}
	read := func(scope KeyScope) map[string]float64 {
		t.Helper()
		code, said := s.asker(s.key("alex", scope))("GET", "/api/v2/metrics", "", nil)
		if code != 200 {
			t.Fatalf("%d %s", code, said)
		}
		return readMetrics(t, said)
	}
	got := read(KeyScope{Grants: both, Devices: devicesAll})
	for name, want := range map[string]float64{
		`patchbreech_devices{state="reporting"}`:                     4,
		`patchbreech_devices{state="not_reporting"}`:                 0,
		`patchbreech_devices{state="waiting_for_a_first_report"}`:    1,
		`patchbreech_devices_with_security_fixes_pending`:            4,
		`patchbreech_devices_needing_a_restart`:                      1,
		`patchbreech_updates_pending{kind="apt"}`:                    4,
		`patchbreech_updates_pending{kind="snap"}`:                   2,
		`patchbreech_vulnerabilities_pending{rated="critical"}`:      2,
		`patchbreech_vulnerabilities_pending{rated="low"}`:           0,
		`patchbreech_vulnerabilities_exploited_pending`:              1,
		`patchbreech_portal_can_save`:                                1,
		`patchbreech_portal_failed_attempts_total`:                   0,
		`patchbreech_portal_info{version="` + version.Version + `"}`: 1,
	} {
		if v, ok := got[name]; !ok || v != want {
			t.Errorf("%s is %v (%v), want %v", name, v, ok, want)
		}
	}
	if got["patchbreech_portal_memory_bytes"] < 1<<20 || got["patchbreech_portal_start_time_seconds"] < 1.7e9 {
		t.Errorf("the portal's memory %v and start %v", got["patchbreech_portal_memory_bytes"], got["patchbreech_portal_start_time_seconds"])
	}

	// A key is told of its own devices, and of nothing it may not read.
	one := read(KeyScope{Grants: map[string]string{areaOverview: levelRead}, Devices: devicesChosen, IDs: []string{first}})
	if one[`patchbreech_devices{state="reporting"}`] != 1 || one[`patchbreech_updates_pending{kind="apt"}`] != 1 {
		t.Errorf("a key for one device reads %v", one)
	}
	for name := range one {
		if strings.Contains(name, "vulnerabilities") || strings.Contains(name, "_portal_") {
			t.Errorf("a key for one device, with no vulnerabilities, reads %s", name)
		}
	}
	if code, _ := s.asker(s.key("alex", KeyScope{Grants: map[string]string{areaDevices: levelRead}, Devices: devicesAll}))("GET", "/api/v2/metrics", "", nil); code != 403 {
		t.Errorf("a key without the overview: %d", code)
	}

	// A refused key is counted.
	if code, _ := s.asker("pb_nobody_"+strings.Repeat("0", 48))("GET", "/api/v2/metrics", "", nil); code != 401 {
		t.Errorf("a key nobody made: %d", code)
	}
	if again := read(KeyScope{Grants: both, Devices: devicesAll}); again["patchbreech_portal_failed_attempts_total"] != 1 {
		t.Errorf("refused attempts: %v, want 1", again["patchbreech_portal_failed_attempts_total"])
	}
}

func TestAMetricsLabelIsEscaped(t *testing.T) {
	var b strings.Builder
	writeMetric(&b, "patchbreech_x", "gauge", "A number.", []metric{{[]string{"kind", "a\"b\\c\nd"}, 1.5}, {nil, 2}})
	want := "# HELP patchbreech_x A number.\n# TYPE patchbreech_x gauge\npatchbreech_x{kind=\"a\\\"b\\\\c\\nd\"} 1.5\npatchbreech_x 2\n"
	if b.String() != want {
		t.Errorf("%q, want %q", b.String(), want)
	}
}

// Whether the portal is well is told to anybody, and nothing else is.
func TestThePortalSaysWhetherItIsWell(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	ask := func() (int, string) {
		resp, err := http.Get(s.srv.URL + "/health")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		said, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, strings.TrimSpace(string(said))
	}
	if code, said := ask(); code != 200 || said != `{"status":"ok"}` {
		t.Errorf("a portal that is well: %d %s", code, said)
	}
	s.p.mu.Lock()
	s.p.down = "the connection to 192.0.2.7 was lost"
	s.p.mu.Unlock()
	code, said := ask()
	if code != 503 || !strings.Contains(said, `"status":"down"`) || slices.ContainsFunc([]string{"192.0.2.7", version.Version}, func(no string) bool { return strings.Contains(said, no) }) {
		t.Errorf("a portal without its database: %d %s", code, said)
	}
}
