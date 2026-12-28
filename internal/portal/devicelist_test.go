// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestADeviceListSaysWhichLinesItCannotRead(t *testing.T) {
	rows, problems, err := readDeviceList([]byte("\ufeffname,tags\nweb-01,web site:Berlin;db\n,web\nweb-02\nweb-03,No/Good\nWEB-01,web\nbad\"line,web\n\nweb-04, edge ,web\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Name != "web-01" || !slices.Equal(rows[0].Tags, []string{"web", "site:berlin", "db"}) || rows[1].Line != 9 {
		t.Errorf("read %+v", rows)
	}
	for i, want := range []string{"line 3: it names no device", "line 4: it names no tag for web-02", `line 5: "no/good" cannot be`, "line 6: WEB-01 is on line 2 already", "line 7: this is not CSV"} {
		if i >= len(problems) || !strings.HasPrefix(problems[i], want) {
			t.Errorf("problem %d is not %q: %v", i, want, problems)
		}
	}
}

func TestADeviceListTagsDevicesThatAreThereAndThoseThatComeLater(t *testing.T) {
	s := newSite(t)
	if err := s.p.SaveTag("ann", Tag{Name: "auto", Dynamic: true, Rule: Rule{OS: "linux"}}); err != nil {
		t.Fatal(err)
	}
	list := []byte("web-01,web,edge\nnew-01,edge\ndb-01,auto\n")
	plan, err := s.p.DeviceList("ann", list, false)
	if err != nil || plan.Applied || len(plan.Changes) != 2 || !slices.Equal(plan.NewTags, []string{"edge"}) || len(plan.Problems) != 1 {
		t.Fatalf("%+v %v", plan, err)
	}
	if len(s.p.Expected()) != 0 {
		t.Fatal("looking changed something")
	}
	if plan, err = s.p.DeviceList("ann", list, true); err != nil || !plan.Applied {
		t.Fatalf("%+v %v", plan, err)
	}
	tags := func(id string) []string {
		s.p.mu.Lock()
		defer s.p.done()
		return slices.Clone(s.p.devices[id].ManualTags)
	}
	if got := tags(s.device); !slices.Equal(got, []string{"edge", "web"}) {
		t.Errorf("web-01 has %v", got)
	}
	if got := s.p.Expected(); len(got) != 1 || got[0].Name != "new-01" {
		t.Errorf("waiting %+v", got)
	}
	token, _ := s.p.NewEnrollToken()
	id, _, err := s.p.Enroll(token, "NEW-01")
	if err != nil {
		t.Fatal(err)
	}
	if got := tags(id); !slices.Equal(got, []string{"edge"}) {
		t.Errorf("the new device has %v", got)
	}
	again, err := s.p.DeviceList("ann", list, false)
	if err != nil || len(again.Changes) != 0 || again.Same != 3 {
		t.Errorf("the same list again: %+v %v", again, err)
	}
	if err := s.p.Forget("ann", "new-01"); err != nil {
		t.Error(err)
	}
}

func TestTheDeviceListPageShowsBeforeItDoes(t *testing.T) {
	s := newSite(t)
	ann := s.account("ann", "admin")
	var body bytes.Buffer
	m := multipart.NewWriter(&body)
	m.WriteField("csrf", ann.csrf)
	f, _ := m.CreateFormFile("file", "devices.csv")
	io.WriteString(f, "web-01,edge\nnew-01,edge\noops\n")
	m.Close()
	res, err := ann.client.Post(ann.base+"/tags/from-file", m.FormDataContentType(), &body)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	page, _ := io.ReadAll(res.Body)
	for _, want := range []string{"What would change", "when it enrolls", "line 3: it names no tag", "Apply these changes"} {
		if res.StatusCode != http.StatusOK || !strings.Contains(string(page), want) {
			t.Errorf("%d, the page has no %q", res.StatusCode, want)
		}
	}
}
