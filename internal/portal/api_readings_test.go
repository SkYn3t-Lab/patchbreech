// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package portal

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// The API answers with what the Security settings and Containers pages
// show, to a key that reads the inventory and about that key's devices only.
func TestTheAPIAnswersWithSettingsAndContainers(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	report := func(name, more string) string {
		t.Helper()
		tok, _ := s.p.NewEnrollToken()
		id, secret, err := s.p.Enroll(tok, name)
		if err != nil {
			t.Fatal(err)
		}
		body := `{"hostname":"` + name + `","os":"linux","arch":"amd64","agent":"0.37.0","interval":3600,"providers":["apt"],"updates":[]` + more + `}`
		req, _ := http.NewRequest("POST", s.srv.URL+"/api/v1/report", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+id+"."+secret)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("the report of %s: %v %v", name, resp, err)
		}
		resp.Body.Close()
		return id
	}
	web := report("web-01", `,"compliance":{"catalog":"linux-1","results":[
		{"id":"ssh-root-login","group":"SSH","title":"Root cannot sign in over SSH","why":"w","status":"failed","found":"PermitRootLogin yes","fix":"Set it to no."},
		{"id":"fw-on","group":"Firewall","title":"A firewall is on","why":"w","status":"passed","found":"active"},
		{"id":"ssh-root-login","group":"SSH","title":"twice","why":"w","status":"passed"},
		{"id":"mount-tmp","group":"Mounts","title":"/tmp is its own mount","why":"w","status":"made-up"}]},
		"inside":{"note":"the list was cut","containers":[
		{"name":"proxy","id":"aa11","image":"nginx:1.27","image_id":"sha256:01","system":"Debian GNU/Linux 12","system_id":"debian","version":"12","state":"read","read_at":"2026-10-07T10:00:00Z","left_out":3,
		 "packages":[{"kind":"apt","name":"openssl","version":"3.0.11-1"},{"kind":"apt","name":"zlib1g","version":"1.2.13"}]},
		{"name":"job","id":"bb22","image":"example.com/job:1","image_id":"sha256:02","state":"no-shell","note":"There is no shell in this container.","read_at":"2026-10-07T10:00:00Z"}]}`)
	db := report("db-01", "")
	s.account("alex", "viewer")
	key := func(label string, scope KeyScope) string {
		t.Helper()
		k, err := s.p.NewAPIKey("alex", label, "", scope)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	ask := func(key, path string, into any) int {
		t.Helper()
		req, _ := http.NewRequest("GET", s.srv.URL+path, nil)
		req.Header.Set("Authorization", "Bearer "+key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		if into != nil && resp.StatusCode == 200 {
			if err := json.Unmarshal(raw, into); err != nil {
				t.Fatalf("%s answered what is not JSON: %v\n%s", path, err, raw)
			}
		}
		return resp.StatusCode
	}
	reader := key("reader", KeyScope{Grants: map[string]string{areaInventory: levelRead}, Devices: devicesAll})

	var settings struct {
		Devices      []apiSettings `json:"devices"`
		NotReporting []apiNamed    `json:"not_reporting"`
	}
	if code := ask(reader, "/api/v2/security-settings", &settings); code != 200 || len(settings.Devices) != 1 {
		t.Fatalf("the security settings: %d, %+v", code, settings)
	}
	d := settings.Devices[0]
	if d.Device != "web-01" || d.DeviceID != web || d.Catalog != "linux-1" || d.Failed != 1 || d.Passed != 1 || d.NotChecked != 1 || d.NotApplicable != 0 || len(d.Results) != 3 {
		t.Errorf("web-01's security settings: %+v", d)
	}
	for _, r := range d.Results {
		if r.ID == "ssh-root-login" && (r.Status != model.ComplianceFailed || r.Found != "PermitRootLogin yes" || r.Fix != "Set it to no.") {
			t.Errorf("a failed check as the API answers it: %+v", r)
		}
		if r.ID == "mount-tmp" && r.Status != model.ComplianceNotChecked {
			t.Errorf("a status nobody knows is answered as %q", r.Status)
		}
	}
	if len(settings.NotReporting) < 1 || !strings.Contains(string(mustJSON(settings.NotReporting)), db) {
		t.Errorf("the devices that report no security settings: %+v", settings.NotReporting)
	}

	var all struct {
		Devices    []apiContainerHost `json:"devices"`
		Containers []apiContainer     `json:"containers"`
	}
	if code := ask(reader, "/api/v2/containers", &all); code != 200 || len(all.Devices) != 1 || len(all.Containers) != 2 {
		t.Fatalf("the containers: %d, %+v", code, all)
	}
	if h := all.Devices[0]; h.Device != "web-01" || h.DeviceID != web || h.Containers != 2 || h.Note != "the list was cut" {
		t.Errorf("the device that reports containers: %+v", h)
	}
	for _, c := range all.Containers {
		switch c.Name {
		case "proxy":
			if c.DeviceID != web || c.Image != "nginx:1.27" || c.SystemID != "debian" || c.State != model.InsideRead || c.Packages != 5 || c.LeftOut != 3 || c.Installed != nil || c.ReadAt.IsZero() {
				t.Errorf("a container that was read: %+v", c)
			}
		case "job":
			if c.State != model.InsideNoShell || c.Packages != 0 || c.Note == "" {
				t.Errorf("a container with no shell: %+v", c)
			}
		default:
			t.Errorf("a container nobody reported: %+v", c)
		}
	}

	var one struct {
		Reported   bool           `json:"reported"`
		Note       string         `json:"note"`
		Containers []apiContainer `json:"containers"`
	}
	if code := ask(reader, "/api/v2/devices/"+web+"/containers", &one); code != 200 || !one.Reported || one.Note != "the list was cut" || len(one.Containers) != 2 {
		t.Fatalf("one device's containers: %d, %+v", code, one)
	}
	for _, c := range one.Containers {
		if c.Name == "proxy" && (len(c.Installed) != 2 || c.Installed[0].Name != "openssl" || c.Installed[0].Version != "3.0.11-1") {
			t.Errorf("what is installed in a container: %+v", c.Installed)
		}
	}
	one.Reported, one.Containers = true, nil
	if code := ask(reader, "/api/v2/devices/"+db+"/containers", &one); code != 200 || one.Reported || one.Containers == nil || len(one.Containers) != 0 {
		t.Errorf("a device that says nothing of containers: %d, %+v", code, one)
	}

	// A key that does not read the inventory is refused all three.
	other := key("other", KeyScope{Grants: map[string]string{areaDevices: levelRead}, Devices: devicesAll})
	for _, path := range []string{"/api/v2/security-settings", "/api/v2/containers", "/api/v2/devices/" + web + "/containers"} {
		if code := ask(other, path, nil); code != http.StatusForbidden {
			t.Errorf("a key without the inventory asked for %s: %d", path, code)
		}
	}

	// A key for one device hears nothing of another.
	own := key("own", KeyScope{Grants: map[string]string{areaInventory: levelRead}, Devices: devicesChosen, IDs: []string{db}})
	settings.Devices, settings.NotReporting = nil, nil
	if code := ask(own, "/api/v2/security-settings", &settings); code != 200 || len(settings.Devices) != 0 || len(settings.NotReporting) != 1 || settings.NotReporting[0].DeviceID != db {
		t.Errorf("a key for db-01 alone and the security settings: %d, %+v", code, settings)
	}
	all.Devices, all.Containers = nil, nil
	if code := ask(own, "/api/v2/containers", &all); code != 200 || len(all.Devices) != 0 || len(all.Containers) != 0 {
		t.Errorf("a key for db-01 alone and the containers: %d, %+v", code, all)
	}
	if code := ask(own, "/api/v2/devices/"+web+"/containers", nil); code != http.StatusNotFound {
		t.Errorf("a key for db-01 alone asked for web-01's containers: %d", code)
	}
}
