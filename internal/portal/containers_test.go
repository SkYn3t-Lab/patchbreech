// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// containerDevices are six devices as a portal would hold them: two with
// containers, one with an engine and nothing running, one that says nothing
// about containers, one whose list was cut and one whose access was ended.
func containerDevices() []Device {
	read := time.Date(2026, 10, 7, 9, 30, 0, 0, time.UTC)
	debian := []model.Package{{Kind: "apt", Name: "openssl", Version: "3.0.11-1"}, {Kind: "apt", Name: "libssl3", Version: "3.0.11-1"}, {Kind: "apt", Name: "zlib1g", Version: "1:1.2.13"}}
	alpine := []model.Package{{Kind: "apk", Name: "musl", Version: "1.2.5-r0"}, {Kind: "apk", Name: "busybox", Version: "1.36.1-r29"}}
	with := func(id, name string, in *model.Inside) Device {
		return Device{ID: id, Name: name, Report: &model.Report{Hostname: name, Inside: in}}
	}
	gone := with("0000000000ff", "retired-01", &model.Inside{Containers: []model.InsideContainer{{Name: "old", ID: "ffff", State: model.InsideRead, Packages: alpine}}})
	gone.Revoked = true
	return []Device{
		with("0000000000b2", "web-02", &model.Inside{Containers: []model.InsideContainer{
			{Name: "proxy", ID: "b2c1", Image: "nginx:1.27", ImageID: "sha256:aaaa", System: "Debian GNU/Linux 12 (bookworm)", SystemID: "debian", Version: "12", State: model.InsideRead, ReadAt: read, Packages: debian},
			{Name: "Cache", ID: "b2c2", Image: "example.com/cache:7", System: "Alpine Linux v3.20", SystemID: "alpine", Version: "3.20.3", State: model.InsideRead, ReadAt: read, Packages: alpine, LeftOut: 40, Note: "Only 2 of its 42 packages are in this report."},
		}}),
		with("0000000000a1", "App-01", &model.Inside{Containers: []model.InsideContainer{
			{Name: "worker", ID: "a1c3", Image: "example.com/worker:2", State: model.InsideNoShell, Note: "There is no shell in this container.", ReadAt: read},
			{Name: "api", ID: "a1c1", Image: "example.com/api:5", System: "Alpine Linux v3.20", SystemID: "alpine", Version: "3.20.3", State: model.InsideRead, ReadAt: read, Packages: alpine},
			{Name: "batch", ID: "a1c2", Image: "example.com/batch:1", State: model.InsideNotRead, Note: "The container is paused, and nothing can be run in a paused container.", ReadAt: read, Packages: debian, LeftOut: 9},
			{Name: "static", ID: "a1c4", Image: "example.com/static:1", System: "Wolfi", State: model.InsideNoPackages, Note: "A shell answered in this container, but no package manager gave a list.", ReadAt: read},
		}}),
		with("0000000000c3", "idle-03", &model.Inside{Containers: []model.InsideContainer{}}),
		with("0000000000d4", "plain-04", nil),
		with("0000000000e5", "busy-05", &model.Inside{Containers: []model.InsideContainer{}, Note: "The running containers could not be listed: the engine did not answer."}),
		gone,
		{ID: "0000000000f6", Name: "new-06"},
	}
}

func TestContainersOf(t *testing.T) {
	rows, hosts, totals := containersOf(containerDevices())
	var got []string
	for _, r := range rows {
		got = append(got, fmt.Sprintf("%s/%s=%s:%d", r.Device, r.Name, r.StateLabel(), r.Count))
	}
	want := "App-01/api=read:2 App-01/batch=not read:0 App-01/static=no package list:0 App-01/worker=no shell:0 web-02/Cache=read:42 web-02/proxy=read:3"
	if strings.Join(got, " ") != want {
		t.Errorf("the containers, by device and then by name:\n got %s\nwant %s", strings.Join(got, " "), want)
	}
	if totals.Containers != 6 || totals.Unread != 3 || totals.Packages != 47 || totals.Hosts != 2 {
		t.Errorf("totals: %+v, want 6 containers, 3 not read, 47 packages, on 2 devices", totals)
	}
	if fmt.Sprint(totals.BySystem) != "map[Alpine Linux v3.20:2 Debian GNU/Linux 12 (bookworm):1 Wolfi:1 not known:2]" {
		t.Errorf("containers by system: %v", totals.BySystem)
	}
	// The devices that report containers at all: one with nothing running
	// and one whose list could not be had are among them, and neither the
	// one that says nothing, the one that never reported nor the one whose
	// access was ended.
	var names []string
	for _, h := range hosts {
		names = append(names, fmt.Sprintf("%s:%d", h.Name, h.Containers))
	}
	if strings.Join(names, " ") != "App-01:4 busy-05:0 idle-03:0 web-02:2" {
		t.Errorf("the devices that report containers: %v", names)
	}
	if hosts[1].Note == "" || hosts[0].Note != "" {
		t.Errorf("what a device said about its whole list is not kept with it: %+v", hosts)
	}
	// A container that was not read lists nothing, whatever its report carried.
	for _, r := range rows {
		if r.Unread() && (len(r.Packages) != 0 || r.Count != 0 || r.LeftOut != 0) {
			t.Errorf("%s was not read and still counts packages: %d listed, %d counted, %d left out", r.Name, len(r.Packages), r.Count, r.LeftOut)
		}
		if r.Unread() && r.Note == "" {
			t.Errorf("%s was not read and nothing says why", r.Name)
		}
	}
	// Nothing a machine sends is shown at a length of its choosing.
	long := containerDevices()[:1]
	c := &long[0].Report.Inside.Containers[0]
	c.Name, c.Image, c.Note, c.System, c.LeftOut = strings.Repeat("n", 5000), strings.Repeat("i", 5000), strings.Repeat("o", 50000), strings.Repeat("s", 5000), -7
	rows, _, _ = containersOf(long)
	for _, r := range rows {
		if len(r.Name) > 255 || len(r.Image) > 255 || len(r.Note) > 1000 || len(r.System) > 120 || r.LeftOut < 0 || r.Count < 0 {
			t.Errorf("a report's own lengths reach the page: name %d, image %d, note %d, system %d, left out %d", len(r.Name), len(r.Image), len(r.Note), len(r.System), r.LeftOut)
		}
	}
	// Nothing at all is an empty list, not a missing one.
	if rows, hosts, totals := containersOf(nil); len(rows) != 0 || len(hosts) != 0 || totals.Containers != 0 {
		t.Errorf("no devices give %v %v %+v", rows, hosts, totals)
	}
}

func TestContainerFilter(t *testing.T) {
	all, _, _ := containersOf(containerDevices())
	names := func(f containerFilter) string {
		var out []string
		for _, r := range f.keep(all) {
			out = append(out, r.Name)
		}
		return strings.Join(out, " ")
	}
	for _, c := range []struct {
		why  string
		f    containerFilter
		want string
	}{
		{"no filter", containerFilter{}, "api batch static worker Cache proxy"},
		{"one device", containerFilter{Device: "0000000000b2"}, "Cache proxy"},
		{"a device with nothing running", containerFilter{Device: "0000000000c3"}, ""},
		{"a device nobody has", containerFilter{Device: "nobody"}, ""},
		{"one system", containerFilter{System: "Alpine Linux v3.20"}, "api Cache"},
		{"those built on nothing known", containerFilter{System: "not known"}, "batch worker"},
		{"those not read", containerFilter{Show: "unread"}, "batch static worker"},
		{"a container's name, whatever its case", containerFilter{Query: "cache"}, "Cache"},
		{"an image", containerFilter{Query: "nginx"}, "proxy"},
		{"a device's name", containerFilter{Query: "app-01"}, "api batch static worker"},
		{"a package inside", containerFilter{Query: "ssl"}, "proxy"},
		{"a package inside two", containerFilter{Query: "musl"}, "api Cache"},
		{"a package of a container that was not read is not found", containerFilter{Query: "zlib"}, "proxy"},
		{"device, system and text together", containerFilter{Device: "0000000000a1", System: "Alpine Linux v3.20", Query: "busybox"}, "api"},
		{"not read, on one device", containerFilter{Device: "0000000000b2", Show: "unread"}, ""},
		{"nothing", containerFilter{Query: "no such thing"}, ""},
	} {
		if got := names(c.f); got != c.want {
			t.Errorf("%s: %q, want %q", c.why, got, c.want)
		}
	}
	// A search that finds packages names the first three and counts the rest.
	found := containerFilter{Query: "s"}.keep(all)
	for _, r := range found {
		if r.Name == "proxy" && (len(r.Has) != 2 || r.Has[0].Name != "openssl" || r.More != 0) {
			t.Errorf("searching for s in proxy names %v and %d more", r.Has, r.More)
		}
	}
	many := containerDevices()[:1]
	for i := 0; i < 10; i++ {
		c := &many[0].Report.Inside.Containers[0]
		c.Packages = append(c.Packages, model.Package{Kind: "apt", Name: fmt.Sprintf("libssl-extra%d", i), Version: "1"})
	}
	rows, _, _ := containersOf(many)
	for _, r := range (containerFilter{Query: "ssl"}).keep(rows) {
		if len(r.Has) != 3 || r.More != 9 {
			t.Errorf("twelve packages match in %s: %d named and %d more", r.Name, len(r.Has), r.More)
		}
	}
	// Filtering leaves the rows it was given as they were.
	for _, r := range all {
		if len(r.Has) != 0 || r.More != 0 {
			t.Errorf("a search wrote into the list it searched: %s", r.Name)
		}
	}
	// The filter comes back out of the address it was put in.
	f := containerFilter{Device: "0000000000b2", System: "Alpine Linux v3.20", Show: "unread", Query: "a b"}
	if got := f.query().Encode(); got != "device=0000000000b2&q=a+b&show=unread&system=Alpine+Linux+v3.20" {
		t.Errorf("the filter as an address: %s", got)
	}
}

// A key limited to some devices reads the portal through its own view of
// the devices, and the roll-up of that view holds those devices'
// containers and no others.
func TestContainersOfALimitedReader(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	inside := `{"containers":[{"name":"proxy","id":"c1","image":"nginx:1.27","state":"read","read_at":"2026-10-07T09:30:00Z","packages":[{"kind":"apt","name":"openssl","version":"3.0.11-1"}]}]}`
	first := s.reportInside("docker-01", inside)
	second := s.reportInside("docker-02", strings.ReplaceAll(inside, "proxy", "queue"))
	if err := s.p.SaveTag(builtIn, Tag{Name: "edge"}); err != nil {
		t.Fatal(err)
	}
	if err := s.p.SetDeviceTags(builtIn, second, []string{"edge"}); err != nil {
		t.Fatal(err)
	}
	seen := func(scope KeyScope) string {
		v := apiView{p: s.p, g: apiGrant{Owner: "alex", Role: rol("admin"), Key: APIKey{Scope: scope}}, now: time.Now()}
		rows, hosts, totals := containersOf(v.devices())
		var out []string
		for _, r := range rows {
			out = append(out, r.Device+"/"+r.Name)
		}
		if len(hosts) != len(rows) || totals.Containers != len(rows) {
			t.Errorf("a limited reader's totals count what it may not see: %d rows, %d devices, %+v", len(rows), len(hosts), totals)
		}
		return strings.Join(out, " ")
	}
	grants := map[string]string{areaInventory: levelRead}
	for _, c := range []struct {
		why   string
		scope KeyScope
		want  string
	}{
		{"every device", KeyScope{Grants: grants, Devices: devicesAll}, "docker-01/proxy docker-02/queue"},
		{"one chosen device", KeyScope{Grants: grants, Devices: devicesChosen, IDs: []string{first}}, "docker-01/proxy"},
		{"tagged devices", KeyScope{Grants: grants, Devices: devicesTagged, Tags: []string{"edge"}}, "docker-02/queue"},
		{"a tag no device carries", KeyScope{Grants: grants, Devices: devicesTagged, Tags: []string{"nothing"}}, ""},
		{"no device", KeyScope{Grants: grants}, ""},
	} {
		if got := seen(c.scope); got != c.want {
			t.Errorf("a key for %s sees %q, want %q", c.why, got, c.want)
		}
	}
	// The page itself is for people who are signed in: a key is not taken
	// there at all, whatever it is limited to.
	for _, path := range []string{"/containers", "/containers.csv", "/containers/" + first + "/c1"} {
		req, _ := http.NewRequest("GET", s.srv.URL+path, nil)
		req.Header.Set("Authorization", "Bearer pb_0123456789abcdef0123456789abcdef")
		resp, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/login" {
			t.Errorf("%s asked with a key and no session: %d to %q, want to be sent to sign in", path, resp.StatusCode, resp.Header.Get("Location"))
		}
	}
}

// reportInside enrolls a device and has it report what is inside its
// containers, as an agent would.
func (s *site) reportInside(name, inside string) string {
	s.t.Helper()
	tok, _ := s.p.NewEnrollToken()
	id, secret, err := s.p.Enroll(tok, name)
	if err != nil {
		s.t.Fatal(err)
	}
	body := `{"hostname":` + string(mustJSON(name)) + `,"os":"linux","arch":"amd64","agent":"0.37.0","interval":3600,"providers":["container"],"updates":[],"inside":` + inside + `}`
	req, _ := http.NewRequest("POST", s.srv.URL+"/api/v1/report", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+id+"."+secret)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		s.t.Fatalf("the report of %s: %v %v", name, resp, err)
	}
	resp.Body.Close()
	return id
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

func TestTheContainersPage(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	in := model.Inside{Containers: []model.InsideContainer{
		{Name: "proxy", ID: "aa11", Image: "nginx:1.27", ImageID: "sha256:0123456789abcdef", System: "Debian GNU/Linux 12 (bookworm)", SystemID: "debian", Version: "12", State: model.InsideRead, ReadAt: time.Now().UTC(),
			Packages: []model.Package{{Kind: "apt", Name: "openssl", Version: "3.0.11-1"}, {Kind: "apt", Name: "=formula", Version: "+1"}},
			LateAt:   time.Now().UTC(), Late: []model.Update{{Provider: "apt", Name: "openssl", Current: "3.0.11-1", Target: "3.0.17-1", Security: true, CVEs: []string{"CVE-2024-0727"}}}},
		{Name: "<b>worker</b>", ID: "bb22", Image: "example.com/worker:2", State: model.InsideNoShell, Note: "There is no shell in this container.", ReadAt: time.Now().UTC()},
	}}
	docker := s.reportInside("docker-01", string(mustJSON(in)))
	empty := s.reportInside("docker-02", `{"containers":[]}`)
	failed := s.reportInside("docker-03", `{"containers":[],"note":"The running containers could not be listed: no answer."}`)

	v := s.account("the-viewer", "viewer")
	status, page := v.get("/containers")
	if status != http.StatusOK {
		t.Fatalf("the Containers page, as a viewer: %d %s", status, text.Clip(page, 200))
	}
	for _, want := range []string{
		`<a href="/containers" aria-current="page">Containers</a>`,
		`<a href="/containers/` + docker + `/aa11">proxy</a>`,
		`<a href="/devices/` + docker + `">docker-01</a>`,
		"nginx:1.27", "Debian GNU/Linux 12 (bookworm)", `<span class="meta">version 12</span>`,
		`<span class="count">2</span>`,
		`<span class="label">no shell</span> <span class="meta">There is no shell in this container.</span>`,
		"&lt;b&gt;worker&lt;/b&gt;",
		"2 containers on 1 device, 2 packages inside them, and 1 that could not be read",
		`docker-03</a>: The running containers could not be listed: no answer.`,
		`<option value="` + empty + `">docker-02 (0)</option>`,
		`could not be read <span class="count">1</span>`,
		`href="/containers?system=Debian%20GNU%2FLinux%2012%20%28bookworm%29"`,
		`href="/containers?system=not%20known"`,
		`href="/containers.csv"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the Containers page lacks %s", want)
		}
	}
	if strings.Contains(page, "<b>worker") || strings.Contains(page, "<script") {
		t.Error("the Containers page shows a container's name as markup, or carries a script")
	}
	// Each filter, alone and with another, and what the page then says.
	for _, c := range []struct{ path, has, lacks string }{
		{"/containers?device=" + docker, "The containers running on", "docker-03</a>: The running"},
		{"/containers?device=" + empty, "Nothing matches.", "/aa11"},
		{"/containers?device=" + failed, "docker-03</a>: The running containers could not be listed", "/aa11"},
		{"/containers?system=not+known", "/bb22", "/aa11"},
		{"/containers?show=unread", "/bb22", "/aa11"},
		{"/containers?q=OpenSSL", `<span class="meta">has openssl 3.0.11-1</span>`, "/bb22"},
		{"/containers?q=nginx&show=unread", "Nothing matches.", "/aa11"},
		{"/containers?device=" + docker + "&system=not+known&q=worker", "/bb22", "/aa11"},
		{"/containers?show=everything", "/aa11", "show=everything"},
	} {
		status, body := v.get(c.path)
		if status != http.StatusOK || !strings.Contains(body, c.has) || strings.Contains(body, c.lacks) {
			t.Errorf("%s: %d, has %q %v, lacks %q %v", c.path, status, c.has, strings.Contains(body, c.has), c.lacks, !strings.Contains(body, c.lacks))
		}
	}
	// A filter is kept by the links and the form that change another.
	_, narrowed := v.get("/containers?device=" + docker + "&q=nginx")
	for _, want := range []string{`href="/containers?device=` + docker + `&amp;q=nginx&amp;show=unread"`, `<option value="` + docker + `" selected>`, `name="q" value="nginx"`} {
		if !strings.Contains(narrowed, want) {
			t.Errorf("a narrowed page lacks %s", want)
		}
	}

	// One container: what it is, and the packages inside.
	status, one := v.get("/containers/" + docker + "/aa11")
	for _, want := range []string{"<h1>proxy</h1>", "<strong>openssl</strong>", "3.0.11-1", "0123456789ab", "Debian GNU/Linux 12 (bookworm)", `<a href="/devices/` + docker + `">docker-01</a>`, "/containers.csv?container=aa11&amp;device=" + docker} {
		if status != http.StatusOK || !strings.Contains(one, want) {
			t.Errorf("the page of one container (%d) lacks %s", status, want)
		}
	}
	if _, filtered := v.get("/containers/" + docker + "/aa11?q=SSL"); !strings.Contains(filtered, "openssl") || strings.Contains(filtered, "=formula") || !strings.Contains(filtered, "Show all 2") {
		t.Error("the packages of one container are not filtered by name")
	}
	if _, unread := v.get("/containers/" + docker + "/bb22"); !strings.Contains(unread, "Its packages are not listed: no shell.") || !strings.Contains(unread, "There is no shell in this container.") || !strings.Contains(unread, "No package is listed for this container.") {
		t.Error("the page of a container that could not be read does not say so, or why")
	}
	for _, path := range []string{"/containers/" + docker + "/nothing", "/containers/" + s.device + "/aa11", "/containers/ffffffffffff/aa11"} {
		if status, _ := v.get(path); status != http.StatusNotFound {
			t.Errorf("%s: %d, want not found", path, status)
		}
	}

	// The spreadsheet: a line for each package, a line for a container
	// with none, and no cell a spreadsheet would read as a formula.
	status, sheet := v.get("/containers.csv")
	lines, err := csv.NewReader(strings.NewReader(sheet)).ReadAll()
	if status != http.StatusOK || err != nil || len(lines) != 4 {
		t.Fatalf("the spreadsheet: %d, %v, %d lines:\n%s", status, err, len(lines), sheet)
	}
	if got := strings.Join(lines[0], ","); got != "device,container,container id,image,image id,system,system version,reading,note,read at,packages,kind,package,package version,newer version,security,fixes" {
		t.Errorf("the spreadsheet's first line: %s", got)
	}
	if got := strings.Join(lines[1][:9], "|") + "|" + strings.Join(lines[1][10:], "|"); got != "docker-01|<b>worker</b>|bb22|example.com/worker:2||||no shell|There is no shell in this container.|0||||||" {
		t.Errorf("the line of a container that was not read: %s", got)
	}
	if got := strings.Join(lines[2][11:], "|"); got != "apt|openssl|3.0.11-1|3.0.17-1|yes|CVE-2024-0727" {
		t.Errorf("a package that is out of date: %s", got)
	}
	if _, late := v.get("/containers?show=late"); strings.Count(late, `<td class="wrap name">`) != 1 || !strings.Contains(late, `<span class="label warn">1 security</span>`) {
		t.Error("the containers with something out of date inside are not those listed")
	}
	if _, one := v.get("/containers/" + docker + "/aa11"); !strings.Contains(one, "Out of date inside") || !strings.Contains(one, "3.0.17-1") || !strings.Contains(one, "CVE-2024-0727") || !strings.Contains(one, "whoever makes the image") {
		t.Error("the container's own page does not say what is out of date in it, and what helps")
	}
	if got := strings.Join(lines[3][10:], "|"); got != "2|apt|'=formula|'+1|||" {
		t.Errorf("a package whose name begins like a formula: %s", got)
	}
	if _, oneSheet := v.get("/containers.csv?device=" + docker + "&container=bb22"); strings.Count(oneSheet, "\n") != 2 || !strings.Contains(oneSheet, "bb22") {
		t.Errorf("the spreadsheet of one container:\n%s", oneSheet)
	}

	// A device's own page leads here, and says when nothing was running.
	if _, device := v.get("/devices/" + docker); !strings.Contains(device, `<a href="/containers?device=`+docker+`">2 running at the last report</a>, 1 of them not read`) {
		t.Error("a device's page does not lead to its containers")
	}
	if _, device := v.get("/devices/" + empty); !strings.Contains(device, "None was running at the last report.") {
		t.Error("the page of a device with an engine and no container does not say so")
	}
	if _, device := v.get("/devices/" + s.device); strings.Contains(device, "<h2>Containers</h2>") {
		t.Error("the page of a device that reports no containers has a heading for them")
	}

	// A device whose access is ended is gone from the page and the spreadsheet.
	if err := s.p.Revoke(builtIn, docker); err != nil {
		t.Fatal(err)
	}
	if _, after := v.get("/containers"); strings.Contains(after, "proxy") || !strings.Contains(after, "No container was running on any device that reports them.") {
		t.Error("a device whose access was ended still has its containers on the page")
	}
	if _, after := v.get("/containers.csv"); strings.Count(after, "\n") != 1 {
		t.Errorf("a device whose access was ended is still in the spreadsheet:\n%s", after)
	}
	if status, _ := v.get("/containers/" + docker + "/aa11"); status != http.StatusNotFound {
		t.Errorf("a container of a device whose access was ended: %d", status)
	}
}

// A long list is cut, and the page says so and how to see the rest.
func TestTheContainersPageCutsALongList(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	// Two devices, because the portal keeps no more containers of one
	// report than an agent sends, which is fewer than this.
	var in, more model.Inside
	for i := 0; i < 301; i++ {
		to := &in
		if i >= 200 {
			to = &more
		}
		to.Containers = append(to.Containers, model.InsideContainer{Name: fmt.Sprintf("job-%03d", i), ID: fmt.Sprintf("%04x", i), Image: "example.com/job:1", State: model.InsideNoShell, Note: "There is no shell in this container."})
	}
	more.Containers[100].Name = "last-one"
	s.reportInside("docker-01", string(mustJSON(in)))
	s.reportInside("docker-02", string(mustJSON(more)))
	v := s.account("the-viewer", "viewer")
	_, page := v.get("/containers")
	if n := strings.Count(page, `<td class="wrap name">`); n != 300 || !strings.Contains(page, "The first 300 of 301 are shown") || !strings.Contains(page, `<h1>Containers</h1><span class="count">301</span>`) {
		t.Errorf("a page of 301 containers shows %d, and says it is cut: %v", n, strings.Contains(page, "The first 300 of 301 are shown"))
	}
	if _, found := v.get("/containers?q=last-one"); strings.Count(found, `<td class="wrap name">`) != 1 || strings.Contains(found, "are shown") {
		t.Error("a search does not reach a container beyond the cut")
	}
	if _, sheet := v.get("/containers.csv"); strings.Count(sheet, "\n") != 302 {
		t.Errorf("the spreadsheet of 301 containers has %d lines", strings.Count(sheet, "\n"))
	}
}

// The page, its spreadsheet, its entry in the menu and the link on a
// device's page are all for a role that reads the inventory, and for no other.
func TestContainersAreForThoseWhoReadTheInventory(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	docker := s.reportInside("docker-01", `{"containers":[{"name":"proxy","id":"aa11","image":"nginx:1.27","state":"read","read_at":"2026-10-07T09:30:00Z"}]}`)
	for role, grants := range map[string]map[string]string{
		"keeper":  {areaInventory: levelRead},
		"looker":  {areaDevices: levelRead, areaInventory: levelRead},
		"patcher": {areaDevices: levelWrite, areaVulns: levelRead, areaJobs: levelWrite},
	} {
		if err := s.p.SaveRole(builtIn, true, role, "", grants); err != nil {
			t.Fatal(err)
		}
	}
	for role, may := range map[string]bool{"viewer": true, "operator": true, "admin": true, "keeper": true, "looker": true, "patcher": false} {
		v := s.account("the-"+role, role)
		for _, path := range []string{"/containers", "/containers.csv", "/containers/" + docker + "/aa11"} {
			status, body := v.get(path)
			if may && status != http.StatusOK || !may && !refused(status, body) {
				t.Errorf("%s as %s: %d %s", path, role, status, text.Clip(body, 80))
			}
		}
		_, account := v.get("/account")
		// Containers is a page of Inventory: the menu has that entry for
		// whoever may read it, and the page of assets has the tab.
		if got := strings.Contains(account, `<a href="/inventory">Inventory</a>`); got != may {
			t.Errorf("the menu, as %s, has Inventory: %v", role, got)
		}
		if _, assets := v.get("/inventory"); may && !strings.Contains(assets, `<nav class="tabs"`) || strings.Contains(assets, `<a href="/containers">Containers</a>`) != may {
			t.Errorf("the tabs of Inventory, as %s, have Containers: %v", role, strings.Contains(assets, `<a href="/containers">Containers</a>`))
		}
		if status, device := v.get("/devices/" + docker); status == http.StatusOK {
			if got := strings.Contains(device, "/containers?device="); got != may {
				t.Errorf("a device's page, as %s, leads to its containers: %v", role, got)
			}
		} else if role != "keeper" {
			t.Errorf("a device's page, as %s: %d", role, status)
		}
	}
	// Nobody who is not signed in is shown anything.
	anon := &visitor{t: t, base: s.srv.URL, client: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	if status, body := anon.get("/containers"); status != http.StatusSeeOther || strings.Contains(body, "proxy") {
		t.Errorf("the Containers page with nobody signed in: %d", status)
	}
}
