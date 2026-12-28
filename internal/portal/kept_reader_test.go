// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// What is kept from the devices' reports is made from every device. A key
// that is for some devices only must never be answered from it: it gets the
// same thing worked out from its own devices, however recently the kept
// answer was made for somebody who sees them all.
func TestKeptIsNeverGivenToAKeyForSomeDevices(t *testing.T) {
	p, ids, secrets := keptPortal(t)
	names := []string{"web-1", "web-2", "db-1"}
	updates := [][]model.Update{
		{{Provider: "apt", Name: "openssl", Current: "3.0.1", Target: "3.0.2", Security: true, CVEs: []string{"CVE-2026-0001"}, Severity: "important"},
			{Provider: "apt", Name: "shared", Current: "1.0", Target: "1.1"}},
		{{Provider: "apt", Name: "linux-image-generic", Current: "6.8.0-1", Target: "6.8.0-2", CVEs: []string{"CVE-2026-0002"}},
			{Provider: "apt", Name: "shared", Current: "1.0", Target: "1.1"}},
		{{Provider: "apt", Name: "postgresql-16", Current: "16.1", Target: "16.2", Security: true, CVEs: []string{"CVE-2026-0003"}}},
	}
	for i := range ids {
		if err := p.Accept(ids[i], secrets[i], &model.Report{Hostname: names[i], OS: "linux", Arch: "amd64", Providers: []string{"apt"}, Updates: updates[i]}); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.SaveTag("test", Tag{Name: "ring-a"}); err != nil {
		t.Fatal(err)
	}
	if err := p.SetDeviceTags("test", ids[0], []string{"ring-a"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	reads := map[string]string{}
	for _, a := range []string{areaDevices, areaVulns, areaOverview, areaJobs, areaTags} {
		reads[a] = levelRead
	}
	view := func(scope KeyScope) apiView {
		scope.Grants = reads
		return apiView{p: p, g: apiGrant{Owner: "alex", Role: rol("admin"), Key: APIKey{Scope: scope}}, now: now}
	}
	// What a view answers with, as text: the pending updates with the
	// devices that need them, the vulnerabilities with the devices waiting,
	// the count by what installing takes, and the overview's numbers.
	answer := func(v apiView) string {
		var out []string
		set := v.patches()
		for _, l := range set.Lines {
			var on []string
			for _, d := range v.p.waiting(set, []*patchLine{l}, 0)[l] {
				on = append(on, d.Name)
			}
			sort.Strings(on)
			out = append(out, "patch "+l.Name+" on "+strings.Join(on, ","))
		}
		out = append(out, fmt.Sprint("by class ", set.Classes))
		for _, row := range v.vulns() {
			var on []string
			for _, d := range row.Devices {
				on = append(on, d.Name)
			}
			out = append(out, "vuln "+row.ID+" on "+strings.Join(on, ","))
		}
		_, tasks := v.jobs()
		o := buildOverview(v.devices(), tasks, 0, now)
		out = append(out, fmt.Sprintf("overview devices %d pending %d security %d updates %d", o.Devices, o.Pending, o.Security, o.Updates))
		out = append(out, fmt.Sprint("takes ", o.Takes))
		sort.Strings(out)
		return strings.Join(out, "\n")
	}
	all := view(KeyScope{Devices: devicesAll})
	// Asked first by somebody who sees everything, so that everything is
	// kept, made from all three devices, before a narrower key asks.
	whole := answer(all)
	if all.patches() != p.patches() {
		t.Fatal("a key for every device is not answered from what is kept")
	}
	for _, want := range []string{"patch openssl on web-1", "patch shared on web-1,web-2", "patch postgresql-16 on db-1", "vuln CVE-2026-0002 on web-2", "overview devices 3 pending 3 security 2 updates 5"} {
		if !strings.Contains(whole, want) {
			t.Fatalf("a key for every device is answered\n%s\nwithout %q", whole, want)
		}
	}
	for name, c := range map[string]struct {
		scope KeyScope
		want  string
	}{
		"a key for devices tagged ring-a": {KeyScope{Devices: devicesTagged, Tags: []string{"ring-a"}},
			"by class map[routine:2]\noverview devices 1 pending 1 security 1 updates 2\npatch openssl on web-1\npatch shared on web-1\ntakes map[routine:2]\nvuln CVE-2026-0001 on web-1"},
		"a key for one chosen device": {KeyScope{Devices: devicesChosen, IDs: []string{ids[1]}},
			"by class map[restart:1 routine:1]\noverview devices 1 pending 1 security 0 updates 2\npatch linux-image-generic on web-2\npatch shared on web-2\ntakes map[restart:1 routine:1]\nvuln CVE-2026-0002 on web-2"},
		"a key for a tag no device carries": {KeyScope{Devices: devicesTagged, Tags: []string{"nobody"}},
			"by class map[]\noverview devices 0 pending 0 security 0 updates 0\ntakes map[]"},
		"a key that does not say which devices it is for": {KeyScope{},
			"by class map[]\noverview devices 0 pending 0 security 0 updates 0\ntakes map[]"},
	} {
		v := view(c.scope)
		if got := answer(v); got != c.want {
			t.Errorf("%s is answered\n%s\nand should be answered\n%s", name, got, c.want)
		}
		if v.patches() == p.patches() {
			t.Errorf("%s was handed what is kept for every device", name)
		}
	}
	// And what the narrower keys were given changed nothing that is kept.
	if again := answer(all); again != whole {
		t.Fatalf("after narrower keys asked, a key for every device is answered\n%s\nand was answered\n%s", again, whole)
	}
	rollupsAreFresh(t, p, "keys for some devices asking")
}
