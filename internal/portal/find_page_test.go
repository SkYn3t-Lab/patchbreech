// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package portal

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// With more devices than a list can hold, the Containers and Security
// settings pages no longer offer every device to choose from: they take
// part of a name, narrow to the one device that has it, and list the
// matches when several do.
func TestPagesFindOneDeviceAmongMany(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	ids := map[string]string{}
	for i := 0; i < 40; i++ {
		name := fmt.Sprintf("node-%02d", i)
		tok, _ := s.p.NewEnrollToken()
		id, secret, err := s.p.Enroll(tok, name)
		if err != nil {
			t.Fatal(err)
		}
		ids[name] = id
		body := `{"hostname":"` + name + `","os":"linux","arch":"amd64","agent":"0.39.0","interval":3600,"providers":["container"],"updates":[],` +
			`"compliance":{"catalog":"linux","results":[{"id":"ssh-root","group":"SSH","title":"Root may not sign in","status":"failed","found":"yes"}]},` +
			`"inside":{"containers":[{"name":"app-of-` + name + `","id":"` + fmt.Sprintf("%04x", i) + `","image":"example.com/app:1","state":"no-shell","note":"There is no shell in this container."}]}}`
		req, _ := http.NewRequest("POST", s.srv.URL+"/api/v1/report", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+id+"."+secret)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("the report of %s: %v %v", name, resp, err)
		}
		resp.Body.Close()
	}
	v := s.account("the-viewer", "viewer")
	list := regexp.MustCompile(`(?s)<select name="device".*?</select>`)
	options := func(page string) int {
		return strings.Count(list.FindString(page), "<option") - 1
	}
	for _, at := range []string{"/containers", "/security-settings"} {
		_, page := v.get(at)
		if options(page) != pickAll || !strings.Contains(page, `name="host"`) || !strings.Contains(page, "more match") {
			t.Errorf("%s with 40 devices offers %d of them, has a box for a name (%v) and says more match", at, options(page), strings.Contains(page, `name="host"`))
		}
		// Several devices have this in their name: they are listed, and
		// the page is narrowed to none of them.
		_, page = v.get(at + "?host=NODE-1")
		if options(page) != 10 || strings.Contains(list.FindString(page), " selected") || !strings.Contains(page, `name="host" value="NODE-1"`) {
			t.Errorf("%s?host=NODE-1 lists %d devices to choose from", at, options(page))
		}
		// One device has this: the page is that device's.
		_, page = v.get(at + "?host=node-27")
		if options(page) != 1 || !strings.Contains(list.FindString(page), `value="`+ids["node-27"]+`" selected`) || !strings.Contains(page, `<a href="/devices/`+ids["node-27"]+`">node-27</a>`) {
			t.Errorf("%s?host=node-27 is not narrowed to that device: %d listed", at, options(page))
		}
		if !strings.Contains(page, "device="+ids["node-27"]) {
			t.Errorf("the spreadsheet of %s?host=node-27 is not that device's", at)
		}
		// A device chosen stays chosen while another name is typed.
		_, page = v.get(at + "?device=" + ids["node-03"] + "&host=node-2")
		if options(page) != 11 || !strings.Contains(list.FindString(page), `value="`+ids["node-03"]+`" selected`) {
			t.Errorf("%s with a device chosen and a name typed lists %d", at, options(page))
		}
		// Nothing has this: nothing is listed, and the page is not narrowed.
		_, page = v.get(at + "?host=no-such-thing")
		if options(page) != 0 || strings.Contains(page, `<p class="crumbs">`) {
			t.Errorf("%s with a name no device has lists %d", at, options(page))
		}
	}
	if _, page := v.get("/containers?host=node-27"); strings.Count(page, `<td class="wrap name">`) != 1 || !strings.Contains(page, "app-of-node-27") {
		t.Error("the Containers page narrowed by a name does not show that device's one container")
	}
}
