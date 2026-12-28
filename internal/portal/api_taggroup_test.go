// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// The API names each tag's group, answers for the tags of one group and
// for those in none, and still names the devices each tag is on.
func TestTheAPINamesATagsGroup(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	ids := map[string]string{}
	for _, name := range []string{"aa-01", "bb-02", "cc-03"} {
		tok, _ := s.p.NewEnrollToken()
		id, _, err := s.p.Enroll(tok, name)
		if err != nil {
			t.Fatal(err)
		}
		ids[name] = id
	}
	for _, name := range []string{"site:berlin", "site:paris", "ring:canary", "plain"} {
		if err := s.p.SaveTag("test", Tag{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	for name, tags := range map[string][]string{"aa-01": {"site:berlin", "plain"}, "bb-02": {"site:berlin", "ring:canary"}} {
		if err := s.p.SetDeviceTags("test", ids[name], tags); err != nil {
			t.Fatal(err)
		}
	}
	s.account("alex", "viewer")
	key, err := s.p.NewAPIKey("alex", "reader", "", KeyScope{Grants: map[string]string{areaTags: levelRead}, Devices: devicesAll})
	if err != nil {
		t.Fatal(err)
	}
	type tag struct {
		Name, Group string
		Devices     []string
	}
	ask := func(path string) map[string]tag {
		t.Helper()
		req, _ := http.NewRequest("GET", s.srv.URL+path, nil)
		req.Header.Set("Authorization", "Bearer "+key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		var list []tag
		if resp.StatusCode != 200 || json.Unmarshal(raw, &list) != nil {
			t.Fatalf("%s: %d %s", path, resp.StatusCode, text.Clip(string(raw), 300))
		}
		out := map[string]tag{}
		for _, one := range list {
			out[one.Name] = one
		}
		return out
	}
	all := ask("/api/v2/tags?limit=5000")
	if got := all["site:berlin"]; got.Group != "site" || strings.Join(got.Devices, " ") != "aa-01 bb-02" {
		t.Errorf("a tag in a group, with the devices it is on: %+v", got)
	}
	if got := all["site:paris"]; got.Group != "site" || got.Devices == nil || len(got.Devices) != 0 {
		t.Errorf("a tag in a group that no device carries: %+v", got)
	}
	if got := all["plain"]; got.Group != "" || strings.Join(got.Devices, " ") != "aa-01" {
		t.Errorf("a tag in no group: %+v", got)
	}
	if got := ask("/api/v2/tags?group=site"); len(got) != 2 || got["site:berlin"].Name == "" || got["site:paris"].Name == "" {
		t.Errorf("the tags of one group: %v", got)
	}
	none := ask("/api/v2/tags?group=-&limit=5000")
	if _, has := none["site:berlin"]; has || none["plain"].Name == "" || len(none) != len(all)-3 {
		t.Errorf("the tags in no group are %d of %d, and should be all but three", len(none), len(all))
	}
	if got := ask("/api/v2/tags?group=no-such-group"); len(got) != 0 {
		t.Errorf("a group that is not one has %d tags", len(got))
	}
}
