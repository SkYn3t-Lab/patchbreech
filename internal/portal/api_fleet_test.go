// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// asker asks a site's API with a key and hands back the status and the
// answer, read as JSON into out when out is given.
func (s *site) asker(key string) func(method, path, body string, out any) (int, string) {
	return func(method, path, body string, out any) (int, string) {
		s.t.Helper()
		req, _ := http.NewRequest(method, s.srv.URL+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			s.t.Fatal(err)
		}
		defer resp.Body.Close()
		said, _ := io.ReadAll(resp.Body)
		if out != nil && resp.StatusCode < 300 {
			// What an answer leaves out must not keep the value an earlier
			// answer had.
			reflect.ValueOf(out).Elem().SetZero()
			if err := json.Unmarshal(said, out); err != nil {
				s.t.Fatalf("%s %s answered what is no JSON: %s", method, path, said)
			}
		}
		return resp.StatusCode, string(said)
	}
}

func (s *site) key(owner string, scope KeyScope) string {
	s.t.Helper()
	key, err := s.p.NewAPIKey(owner, "a program", "", scope)
	if err != nil {
		s.t.Fatal(err)
	}
	return key
}

// A program makes a tag, puts it on devices, sets a device's tags and deletes
// the tag, and each is written down as the person's whose key it is.
func TestTheAPIChangesTags(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	s.account("alex", "admin")
	ask := s.asker(s.key("alex", KeyScope{Grants: map[string]string{areaTags: levelWrite, areaDevices: levelRead}, Devices: devicesAll}))

	var made apiTag
	if code, said := ask("POST", "/api/v2/tags", `{"name": " Site:Berlin "}`, &made); code != http.StatusCreated || made.Name != "site:berlin" || made.Group != "site" || made.Dynamic || made.Devices == nil {
		t.Fatalf("a tag put on by hand: %d %s", code, said)
	}
	if code, said := ask("POST", "/api/v2/tags", `{"name": "linux-boxes", "by_rule": true, "os": "linux", "security": true}`, &made); code != http.StatusCreated || !made.Dynamic ||
		made.Rule != "runs linux, and has a security fix pending" && !strings.Contains(made.Rule, "runs linux") {
		t.Fatalf("a tag by a rule: %d %s", code, said)
	}
	for body, why := range map[string]string{
		`{"name": "site:berlin"}`:                              "there is already a tag",
		`{"name": "Not A Name!"}`:                              "a tag name is",
		`{"name": "x", "os": "linux"}`:                         "without \\\"by_rule\\\"",
		`{"name": "x", "by_rule": true}`:                       "needs what the rule asks",
		`{"name": "x", "by_rule": true, "impact": "enormous"}`: "\\\"impact\\\" is one of",
		`name=x`: "send a JSON object",
	} {
		if code, said := ask("POST", "/api/v2/tags", body, nil); code != http.StatusBadRequest || !strings.Contains(said, why) {
			t.Errorf("%s: %d %s, want 400 with %q", body, code, said, why)
		}
	}

	// On two devices at once, counted; again changes none; a device that is
	// not there or a tag by a rule is refused and nothing is changed.
	both := `["` + s.device + `", "` + s.other + `"]`
	var tagged apiTagged
	if code, said := ask("POST", "/api/v2/tags/site:berlin/devices", `{"devices": `+both+`, "on": true}`, &tagged); code != 200 || tagged.Changed != 2 || !tagged.On {
		t.Fatalf("a tag on two devices: %d %s", code, said)
	}
	if ask("POST", "/api/v2/tags/site:berlin/devices", `{"devices": `+both+`, "on": true}`, &tagged); tagged.Changed != 0 {
		t.Errorf("the same again changed %d", tagged.Changed)
	}
	if code, said := ask("POST", "/api/v2/tags/site:berlin/devices", `{"devices": ["`+s.device+`", "nothing"], "on": false}`, nil); code != 400 || !strings.Contains(said, "no device with the ID") {
		t.Errorf("a device that is not there: %d %s", code, said)
	}
	if code, said := ask("POST", "/api/v2/tags/linux-boxes/devices", `{"devices": `+both+`, "on": true}`, nil); code != 400 || !strings.Contains(said, "no manual tag") {
		t.Errorf("a tag by a rule put on by hand: %d %s", code, said)
	}
	if code, _ := ask("POST", "/api/v2/tags/nothing/devices", `{"devices": `+both+`, "on": true}`, nil); code != 404 {
		t.Errorf("a tag that is not there: %d", code)
	}
	if code, said := ask("POST", "/api/v2/tags/site:berlin/devices", `{"devices": `+both+`}`, nil); code != 400 || !strings.Contains(said, "whether the tag goes on") {
		t.Errorf("without saying on or off: %d %s", code, said)
	}

	// One device's tags, replaced whole.
	var carries apiDeviceTags
	if code, said := ask("PUT", "/api/v2/devices/"+s.device+"/tags", `{"tags": ["web"]}`, &carries); code != 200 || !slices.Equal(carries.Manual, []string{"web"}) || !slices.Contains(carries.Tags, "web") || slices.Contains(carries.Tags, "site:berlin") {
		t.Fatalf("a device's tags set: %d %s", code, said)
	}
	if code, said := ask("PUT", "/api/v2/devices/"+s.device+"/tags", `{"tags": []}`, &carries); code != 200 || len(carries.Manual) != 0 {
		t.Errorf("an empty list takes all off: %d %s", code, said)
	}
	for body, why := range map[string]string{`{"tags": ["nothing"]}`: "no tag called", `{"tags": ["linux-boxes"]}`: "by its rule", `{}`: "send the tags"} {
		if code, said := ask("PUT", "/api/v2/devices/"+s.device+"/tags", body, nil); code != 400 || !strings.Contains(said, why) {
			t.Errorf("%s: %d %s, want 400 with %q", body, code, said, why)
		}
	}
	if code, _ := ask("PUT", "/api/v2/devices/nothing/tags", `{"tags": []}`, nil); code != 404 {
		t.Errorf("a device that is not there: %d", code)
	}

	var gone apiGone
	if code, said := ask("DELETE", "/api/v2/tags/site:berlin", "", &gone); code != 200 || gone.Tag != "site:berlin" || gone.Did != "deleted" {
		t.Fatalf("a tag deleted: %d %s", code, said)
	}
	if code, _ := ask("DELETE", "/api/v2/tags/site:berlin", "", nil); code != 404 {
		t.Errorf("a tag deleted twice: %d", code)
	}
	for _, d := range s.p.Devices() {
		if slices.Contains(d.Tags, "site:berlin") {
			t.Errorf("%s still carries the deleted tag", d.Name)
		}
	}

	_, _, _, _, events := s.p.snapshot()
	var record []string
	for _, e := range events {
		if e.Who == "alex" {
			record = append(record, e.What)
		}
	}
	for _, want := range []string{"Made tag site:berlin", "Put the tag site:berlin on 2 devices", "Deleted tag site:berlin"} {
		if !slices.Contains(record, want) {
			t.Errorf("the activity record has no %q by alex: %q", want, record)
		}
	}
}

// A key that may only read tags changes none, and a key that is for some
// devices only changes no tag and makes no token, whatever its permissions.
func TestWhoMayChangeTheFleetThroughTheAPI(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	s.account("alex", "admin")
	all := map[string]string{areaTags: levelWrite, areaEnrollment: levelWrite, areaJobs: levelWrite, areaDevices: levelRead}
	requests := []struct{ method, path, body string }{
		{"POST", "/api/v2/tags", `{"name": "x"}`},
		{"DELETE", "/api/v2/tags/web", ""},
		{"PUT", "/api/v2/devices/" + s.device + "/tags", `{"tags": []}`},
		{"POST", "/api/v2/tags/web/devices", `{"devices": ["` + s.device + `"], "on": true}`},
		{"GET", "/api/v2/enrollment-tokens", ""},
		{"POST", "/api/v2/enrollment-tokens", `{}`},
		{"DELETE", "/api/v2/enrollment-tokens/000000000000", ""},
	}
	reads := s.asker(s.key("alex", KeyScope{Grants: map[string]string{areaTags: levelRead, areaDevices: levelWrite, areaJobs: levelRead}, Devices: devicesAll}))
	for _, r := range append(requests, []struct{ method, path, body string }{
		{"POST", "/api/v2/devices/" + s.device + "/end", ""}, {"POST", "/api/v2/runs/nothing/cancel", ""}}...) {
		if code, said := reads(r.method, r.path, r.body, nil); code != http.StatusForbidden || !strings.Contains(said, "this key needs the permission") {
			t.Errorf("a key that reads: %s %s: %d %s", r.method, r.path, code, said)
		}
	}
	for name, scope := range map[string]KeyScope{
		"tagged devices": {Grants: all, Devices: devicesTagged, Tags: []string{"web"}},
		"chosen devices": {Grants: all, Devices: devicesChosen, IDs: []string{s.device}},
	} {
		some := s.asker(s.key("alex", scope))
		for _, r := range requests {
			if code, said := some(r.method, r.path, r.body, nil); code != http.StatusForbidden || !strings.Contains(said, "this key is for "+name+" only") && !strings.Contains(said, "this key is for devices tagged web only") {
				t.Errorf("a key for %s: %s %s: %d %s", name, r.method, r.path, code, said)
			}
		}
	}
	if len(s.p.EnrollTokens()) != 0 {
		t.Errorf("a refused request made a token: %+v", s.p.EnrollTokens())
	}
	// A key for chosen devices ends its own device and no other, which is
	// not there for it.
	some := s.asker(s.key("alex", KeyScope{Grants: all, Devices: devicesChosen, IDs: []string{s.device}}))
	if code, _ := some("POST", "/api/v2/devices/"+s.other+"/end", "", nil); code != 404 {
		t.Errorf("another's device ended: %d", code)
	}
	var gone apiGone
	if code, said := some("POST", "/api/v2/devices/"+s.device+"/end", "", &gone); code != 200 || gone.Device != s.device || gone.Did != "ended" {
		t.Errorf("its own device: %d %s", code, said)
	}
	for _, d := range s.p.Devices() {
		if d.Revoked != (d.ID == s.device) {
			t.Errorf("%s: access ended is %v", d.Name, d.Revoked)
		}
	}
}

// A token for adding devices is made, listed without the token itself,
// enrolls a machine with its tags, and is withdrawn.
func TestTheAPIsTokensForAddingDevices(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	s.account("alex", "admin")
	ask := s.asker(s.key("alex", KeyScope{Grants: map[string]string{areaEnrollment: levelWrite}, Devices: devicesAll}))

	var one, many apiToken
	if code, said := ask("POST", "/api/v2/enrollment-tokens", `{}`, &one); code != http.StatusCreated || one.Token == "" || one.Uses != 1 || one.Used != 0 || one.Tags == nil || len(one.ID) != 12 {
		t.Fatalf("a token for one device: %d %s", code, said)
	}
	if code, said := ask("POST", "/api/v2/enrollment-tokens", `{"label": "the Berlin site", "uses": 40, "hours": 72, "tags": ["web"]}`, &many); code != http.StatusCreated ||
		many.Uses != 40 || many.Label != "the Berlin site" || many.By != "alex" || !slices.Equal(many.Tags, []string{"web"}) || many.Token == one.Token {
		t.Fatalf("a token for forty: %d %s", code, said)
	}
	for body, why := range map[string]string{`{"uses": 0}`: "between 1 and", `{"hours": 100000}`: "lasts between", `{"tags": ["nothing"]}`: "there is no tag", `uses=1`: "send a JSON object"} {
		if code, said := ask("POST", "/api/v2/enrollment-tokens", body, nil); code != 400 || !strings.Contains(said, why) {
			t.Errorf("%s: %d %s, want 400 with %q", body, code, said, why)
		}
	}
	var listed []apiToken
	code, said := ask("GET", "/api/v2/enrollment-tokens", "", &listed)
	if code != 200 || len(listed) != 2 || strings.Contains(said, one.Token) || strings.Contains(said, many.Token) || strings.Contains(said, `"token"`) {
		t.Fatalf("the tokens in force: %d %s", code, said)
	}
	if _, _, err := s.p.Enroll(one.Token, "berlin-00"); err != nil {
		t.Fatal(err)
	}
	id, _, err := s.p.Enroll(many.Token, "berlin-01")
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range s.p.Devices() {
		if d.ID == id && !slices.Contains(d.ManualTags, "web") {
			t.Errorf("the machine the token added carries %v", d.ManualTags)
		}
	}
	if ask("GET", "/api/v2/enrollment-tokens", "", &listed); len(listed) != 1 || listed[0].ID != many.ID || listed[0].Used != 1 {
		t.Errorf("after one machine each, which spends the token for one: %+v", listed)
	}
	var gone apiGone
	if code, said := ask("DELETE", "/api/v2/enrollment-tokens/"+many.ID, "", &gone); code != 200 || gone.Token != many.ID || gone.Did != "withdrawn" {
		t.Fatalf("a token withdrawn: %d %s", code, said)
	}
	if code, _ := ask("DELETE", "/api/v2/enrollment-tokens/"+many.ID, "", nil); code != 404 {
		t.Errorf("a token withdrawn twice: %d", code)
	}
	if _, _, err := s.p.Enroll(many.Token, "berlin-02"); err == nil {
		t.Error("a withdrawn token added a machine")
	}
}

// A run that waits is called off through the API; one that is not there, or
// is not waiting any more, is not.
func TestTheAPICancelsARun(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	s.account("alex", "admin")
	ask := s.asker(s.key("alex", KeyScope{Grants: map[string]string{areaJobs: levelWrite, areaDevices: levelWrite}, Devices: devicesAll}))
	var started struct {
		Job string `json:"job"`
	}
	if code, said := ask("POST", "/api/v2/devices/"+s.device+"/check", "", &started); code != http.StatusCreated {
		t.Fatalf("a check started: %d %s", code, said)
	}
	var job apiJob
	if code, said := ask("GET", "/api/v2/jobs/"+started.Job, "", &job); code != 200 || len(job.Runs) != 1 {
		t.Fatalf("the job's run: %d %s", code, said)
	}
	run := job.Runs[0].ID
	if code, _ := ask("POST", "/api/v2/runs/nothing/cancel", "", nil); code != 404 {
		t.Errorf("a run that is not there: %d", code)
	}
	var canceled apiCanceled
	if code, said := ask("POST", "/api/v2/runs/"+run+"/cancel", "", &canceled); code != 200 || canceled.Job != started.Job || canceled.Run != run || canceled.Did != "canceled" {
		t.Fatalf("a waiting run called off: %d %s", code, said)
	}
	if code, said := ask("POST", "/api/v2/runs/"+run+"/cancel", "", nil); code != http.StatusConflict || !strings.Contains(said, "still waiting") {
		t.Errorf("a run called off twice: %d %s", code, said)
	}
	if ask("GET", "/api/v2/jobs/"+started.Job, "", &job); job.Runs[0].State != "canceled" {
		t.Errorf("the run is %s", job.Runs[0].State)
	}
}
