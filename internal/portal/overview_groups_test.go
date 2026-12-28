// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// The Dashboard page counts the devices that report by the tags of one
// group, and each count leads to the devices it counts.
func TestTheDashboardCountsByAGroupOfTags(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	for _, name := range []string{"site:berlin", "site:paris", "site:empty", "ring:canary", "production"} {
		if err := s.p.SaveTag("test", Tag{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	// Six devices report: four in Berlin with one update each, one of them
	// a security fix; two in Paris with three updates each. One more is
	// tagged Berlin and has never reported.
	device := func(name string, updates int, security bool, tags ...string) {
		t.Helper()
		tok, _ := s.p.NewEnrollToken()
		id, secret, err := s.p.Enroll(tok, name)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.p.SetDeviceTags("test", id, tags); err != nil {
			t.Fatal(err)
		}
		if updates < 0 {
			return
		}
		var list []string
		for i := 0; i < updates; i++ {
			list = append(list, fmt.Sprintf(`{"provider":"apt","name":"pkg-%d","current":"1","target":"2","security":%v}`, i, security && i == 0))
		}
		body := `{"hostname":"` + name + `","os":"linux","arch":"amd64","agent":"0.39.0","interval":3600,"providers":["apt"],"updates":[` + strings.Join(list, ",") + `]}`
		req, _ := http.NewRequest("POST", s.srv.URL+"/api/v1/report", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+id+"."+secret)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("the report of %s: %v %v", name, resp, err)
		}
		resp.Body.Close()
	}
	for i := 0; i < 4; i++ {
		device(fmt.Sprintf("ber-%d", i), 1, i == 0, "site:berlin", "production")
	}
	device("par-0", 3, false, "site:paris", "ring:canary")
	device("par-1", 3, false, "site:paris")
	device("ber-silent", -1, false, "site:berlin")

	admin := s.account("the-admin", "admin")
	_, page := admin.get("/dashboard")
	// The first group by name is ring.
	if !strings.Contains(page, `The tags of the group ring <span class="count">1</span>`) || !strings.Contains(page, `<a class="chip on" href="/dashboard?by=ring&amp;days=30#by-tag" aria-current="true">ring</a>`) || !strings.Contains(page, `<a class="chip" href="/dashboard?by=site&amp;days=30#by-tag">site</a>`) {
		t.Error("the Dashboard page does not count by the first group there is, or does not offer the other")
	}
	_, page = admin.get("/dashboard?by=site")
	paris := `<a href="/?tag=site%3aparis">site:paris</a></td><td data-label="Devices"><a href="/?tag=site%3aparis&amp;of=state:reporting">2</a></td><td data-label="With a security fix pending">0</td><td data-label="Updates pending">6</td>`
	berlin := `<a href="/?tag=site%3aberlin">site:berlin</a></td><td data-label="Devices"><a href="/?tag=site%3aberlin&amp;of=state:reporting">4</a></td><td data-label="With a security fix pending"><a href="/?tag=site%3aberlin&amp;of=state:security"><span class="label danger">1</span></a></td><td data-label="Updates pending">4</td>`
	if !strings.Contains(page, paris) || !strings.Contains(page, berlin) {
		at := strings.Index(page, "The tags of the group")
		t.Errorf("the counts by site are not 2 devices with 6 updates in Paris and 4 with 4, one of them a security fix, in Berlin: %s", text.Clip(page[max(at, 0):], 1600))
	}
	if strings.Index(page, "site:paris") > strings.Index(page, "site:berlin") {
		t.Error("the tag with the most pending is not first")
	}
	if strings.Contains(page, "site:empty") || !strings.Contains(page, `The tags of the group site <span class="count">2</span>`) {
		t.Error("a tag no reporting device carries is counted")
	}
	if _, page := admin.get("/dashboard?by=no-such-group"); !strings.Contains(page, "No device that reports carries a tag in the group no-such-group, and none did in these 30 days.") {
		t.Error("a group that is not one is not said to be empty")
	}
	if _, devices := admin.get("/?tag=site:paris&of=state:reporting"); strings.Count(devices, `<td class="name"><a href="/devices/`) != 2 {
		t.Error("the count of a tag does not lead to the devices it counts")
	}
	if !strings.Contains(page, `<td class="name">linux</td><td data-label="Devices"><a href="/?of=system:linux">8</a></td>`) {
		t.Error("the count of a system does not lead to its devices")
	}

	// Every count of devices on the page leads to exactly the devices it
	// counts: the counts at its head, each kind of update and each system.
	devices, now := s.p.Devices(), time.Now()
	o := buildOverview(devices, nil, 0, now)
	if o.Reporting != 8 || o.Pending == 0 || o.Security == 0 || o.Waiting != 1 {
		t.Fatalf("the fleet of this test: %+v", o)
	}
	counts := map[string]int{"state:joined": o.Devices, "state:reporting": o.Reporting, "state:current": o.Current, "state:pending": o.Pending,
		"state:security": o.Security, "state:restart": o.Restart, "state:silent": o.Silent, "state:waiting": o.Waiting}
	for _, k := range o.Kinds {
		counts["kind:"+k.Name] = k.Devices
	}
	for _, sy := range o.Systems {
		counts["system:"+sy.Name] = sy.Devices
	}
	for of, want := range counts {
		ids, words, ok := s.p.devicesOf(of)
		if !ok || len(ids) != want || words == "" {
			t.Errorf("the devices of %s: %d, known %v, said as %q; the page counts %d", of, len(ids), ok, words, want)
		}
		if !strings.HasPrefix(of, "state:reporting") && !strings.Contains(page, `href="/?of=`+of+`"`) {
			t.Errorf("no count on the page leads to the devices of %s", of)
		}
		if _, list := admin.get("/?of=" + of); strings.Count(list, `<td class="name"><a href="/devices/`) != want {
			t.Errorf("the Devices page of %s lists %d devices, and the count is %d", of, strings.Count(list, `<td class="name"><a href="/devices/`), want)
		}
	}
	// The number is the link, in each table; the name of a kind or a
	// system is plain, and a tag's name leads to the tag, which is every
	// device that carries it, the one that has not reported too.
	if !strings.Contains(page, `<td class="name">apt</td><td data-label="Updates">`) || strings.Contains(page, `">apt</a>`) || strings.Contains(page, `">linux</a>`) {
		t.Error("the name of a kind or of a system is a link, or the kind is not there")
	}
	if _, list := admin.get("/?tag=site:berlin"); strings.Count(list, `<td class="name"><a href="/devices/`) != 5 {
		t.Error("the name of a tag does not lead to every device that carries it")
	}
	// A device that reported and stopped, and one that has yet to report,
	// are said in the words the Devices page uses for each.
	if !strings.Contains(page, `<span>stopped reporting</span>`) || !strings.Contains(page, `<a href="/?of=state:waiting">1 waiting for its first report</a>, counted among the 9 devices and in nothing else.`) {
		t.Error("the page does not tell a device that stopped reporting from one that waits for its first report")
	}
	if _, list := admin.get("/?of=state:waiting"); !strings.Contains(list, "waiting for its first report") {
		t.Error("the Devices page does not say of that device what the Dashboard says")
	}
	for _, of := range []string{"state:", "state:happy", "kind:", "system:"} {
		if _, _, ok := s.p.devicesOf(of); ok {
			t.Errorf("the filter %q is taken for one that names devices", of)
		}
	}
	if _, list := admin.get("/?tag=site:berlin&of=state:reporting"); strings.Count(list, `<td class="name"><a href="/devices/`) != 4 {
		t.Error("the tag of Berlin leads to a device that does not report, which its count leaves out")
	}
	// So does a tag's count of devices with a security fix pending: of
	// Berlin's four that report, and of the three in the fleet with such
	// a fix, the one that is both.
	if _, list := admin.get("/?tag=site:berlin&of=state:security"); strings.Count(list, `<td class="name"><a href="/devices/`) != 1 || !strings.Contains(list, ">ber-0</a>") || o.Security < 2 {
		t.Errorf("Berlin's count of devices with a security fix pending does not lead to ber-0 alone, of the %d in the fleet", o.Security)
	}
	// The one up to date says of how many, with a bar, and nothing on the
	// page says it a second time.
	if !strings.Contains(page, `<strong>0</strong><span>up to date, of 8 reporting</span><meter min="0" max="8" value="0"`) || strings.Contains(page, "reporting devices are up to date") {
		t.Error("the count of devices up to date does not say of how many, or the page says it twice")
	}

	// How a tag has gone is in the same line as how it stands. Paris was
	// all up to date yesterday and is not at all now.
	yesterday := numberDay(now.AddDate(0, 0, -1))
	if err := s.p.store.noteNumbers(numberOp{numberSet, []dayNumber{{yesterday, "tag:site:paris", "devices", 2}, {yesterday, "tag:site:paris", "current", 2}, {yesterday, "tag:site:paris", "secure", 2},
		{yesterday, "", "devices", 9}, {yesterday, "", "reporting", 8}, {yesterday, "tag:site:gone", "devices", 3}, {yesterday, "tag:site:gone", "current", 3}}}); err != nil {
		t.Fatal(err)
	}
	_, page = admin.get("/dashboard?by=site")
	if !strings.Contains(page, paris+"\n          "+`<td data-label="Up to date then">100%</td>`) || !strings.Contains(page, `<td data-label="Up to date now">0%</td>`) ||
		!strings.Contains(page, `<span class="label danger">-100 points</span>`) {
		at := strings.Index(page, "The tags of the group")
		t.Errorf("Paris does not go from all up to date to none in its line: %s", text.Clip(page[max(at, 0):], 2400))
	}
	// A tag no reporting device carries now has no figure of now: it says
	// so, and when it was last counted, and it comes last.
	gone := `<a href="/?tag=site%3agone">site:gone</a></td><td data-label="Devices">0</td><td colspan="2"><span class="meta">no device that reports carries it now</span></td>`
	if !strings.Contains(page, gone) || !strings.Contains(page, `<td colspan="3"><span class="meta">last counted on `) || strings.Index(page, "site:gone") < strings.Index(page, "site:berlin") {
		t.Error("a tag no device reports with any more shows a figure of now, or does not come last")
	}
	if n := strings.Count(page, `data-label="Up to date now"`); n != 2 {
		t.Errorf("%d tags show a figure of now, want Paris and Berlin", n)
	}

	// A portal with no tag in any group shows no such table.
	plain := newSite(t)
	if _, page := plain.account("the-admin", "admin").get("/dashboard"); strings.Contains(page, "The tags of the group") || !strings.Contains(page, "No tag belongs to a group yet.") {
		t.Error("a portal without a tag in any group counts by one")
	}
}
