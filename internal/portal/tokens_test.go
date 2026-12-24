// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package portal

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// A token made for many machines enrolls that many and no more, gives each
// the tags it carries, is listed while it is in force, and can be
// withdrawn. A token for one machine works as it always did.
func TestATokenForManyMachines(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	for _, name := range []string{"site:berlin", "ring:first"} {
		if err := s.p.SaveTag("test", Tag{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		what         string
		label        string
		uses, hours  int
		tags         []string
		refusedAbout string
	}{
		{"no machine", "x", 0, 24, nil, "between 1 and"},
		{"too many machines", "x", enrollMostUses + 1, 24, nil, "between 1 and"},
		{"no time", "x", 5, 0, nil, "between 1 hour and 90 days"},
		{"too long", "x", 5, enrollMostHours + 1, nil, "between 1 hour and 90 days"},
		{"a tag there is not", "x", 5, 24, []string{"site:nowhere"}, `there is no tag "site:nowhere"`},
		{"a tag a rule puts on", "x", 5, 24, []string{"linux"}, "put on by its rule"},
		{"a name with markup", "<b>x</b>", 5, 24, nil, "plain text"},
	} {
		if _, err := s.p.NewEnrollTokenFor("pat", c.label, c.uses, c.hours, c.tags); err == nil || !strings.Contains(err.Error(), c.refusedAbout) {
			t.Errorf("a token for %s: %v, want a refusal about %q", c.what, err, c.refusedAbout)
		}
	}
	if n := len(s.p.EnrollTokens()); n != 0 {
		t.Fatalf("a refused token left %d in force", n)
	}

	token, err := s.p.NewEnrollTokenFor("pat", "  Berlin   office ", 3, 48, []string{"site:berlin", "ring:first", "site:berlin"})
	if err != nil {
		t.Fatal(err)
	}
	rows := s.p.EnrollTokens()
	if len(rows) != 1 || rows[0].Label != "Berlin office" || rows[0].By != "pat" || rows[0].Uses != 3 || rows[0].Used != 0 || rows[0].Left() != 3 ||
		strings.Join(rows[0].Tags, " ") != "ring:first site:berlin" || time.Until(rows[0].Expires) < 47*time.Hour {
		t.Fatalf("the token in force: %+v", rows)
	}
	var ids []string
	for n := 0; n < 3; n++ {
		id, _, err := s.p.Enroll(token, fmt.Sprintf("desk-%d", n))
		if err != nil {
			t.Fatalf("machine %d of three: %v", n+1, err)
		}
		ids = append(ids, id)
		if left := len(s.p.EnrollTokens()); (n < 2) != (left == 1) {
			t.Errorf("after machine %d of three, %d tokens are in force", n+1, left)
		}
	}
	if _, _, err := s.p.Enroll(token, "desk-3"); err != errDenied {
		t.Errorf("a fourth machine with a token for three: %v", err)
	}
	for _, d := range s.p.Devices() {
		if strings.HasPrefix(d.Name, "desk-") && strings.Join(d.ManualTags, " ") != "ring:first site:berlin" {
			t.Errorf("%s was enrolled with the tags %v", d.Name, d.ManualTags)
		}
	}

	// A tag that was removed since is not given, and the token still works.
	token, err = s.p.NewEnrollTokenFor("pat", "two", 2, 1, []string{"ring:first"})
	if err != nil {
		t.Fatal(err)
	}
	s.p.DeleteTag("test", "ring:first")
	id, _, err := s.p.Enroll(token, "late-0")
	if err != nil {
		t.Fatalf("a token whose tag is gone: %v", err)
	}
	for _, d := range s.p.Devices() {
		if d.ID == id && len(d.ManualTags) != 0 {
			t.Errorf("a machine was given a tag that is gone: %v", d.ManualTags)
		}
	}
	// Withdrawn, it enrolls nobody, and the machine it enrolled stays.
	rows = s.p.EnrollTokens()
	if len(rows) != 1 || rows[0].Used != 1 || rows[0].Left() != 1 {
		t.Fatalf("the token after one machine of two: %+v", rows)
	}
	if err := s.p.WithdrawEnrollToken("pat", rows[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.p.Enroll(token, "late-1"); err != errDenied {
		t.Errorf("a withdrawn token enrolled a machine: %v", err)
	}
	if err := s.p.WithdrawEnrollToken("pat", rows[0].ID); err == nil {
		t.Error("a token was withdrawn twice")
	}
	if err := s.p.WithdrawEnrollToken("pat", ""); err == nil {
		t.Error("no token at all was withdrawn")
	}

	// A token for one machine is spent by one, and one that has ended
	// enrolls nobody and is no longer listed.
	one, _ := s.p.NewEnrollToken()
	if _, _, err := s.p.Enroll(one, "single"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.p.Enroll(one, "single-again"); err != errDenied {
		t.Errorf("a token for one machine enrolled two: %v", err)
	}
	ended, _ := s.p.NewEnrollTokenFor("pat", "ended", 5, 1, nil)
	s.p.mu.Lock()
	for i := range s.p.Tokens {
		s.p.Tokens[i].Expires = time.Now().Add(-time.Minute)
	}
	s.p.done()
	if _, _, err := s.p.Enroll(ended, "too-late"); err != errDenied {
		t.Errorf("a token that has ended enrolled a machine: %v", err)
	}
	if n := len(s.p.EnrollTokens()); n != 0 {
		t.Errorf("%d tokens that have ended are listed", n)
	}
}

// The Add a device page makes a token for many machines, says what it is
// good for, lists the tokens in force without showing any, and withdraws.
func TestTheAddPageMakesAndWithdrawsTokens(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	if err := s.p.SaveTag("test", Tag{Name: "site:berlin"}); err != nil {
		t.Fatal(err)
	}
	admin := s.account("the-admin", "admin")
	status, page := admin.get("/add")
	if status != 200 || !strings.Contains(page, "A token for many machines") || strings.Contains(page, "Tokens in force") {
		t.Fatalf("the page before any token: %d", status)
	}
	status, page = admin.post("/add", url.Values{"many": {"1"}, "label": {"Berlin office"}, "uses": {"250"}, "days": {"30"}, "tag": {"site:berlin"}})
	if status != 200 {
		t.Fatalf("making a token for many: %d %s", status, text.Clip(page, 200))
	}
	_, after, found := strings.Cut(page, `data-token="`)
	token, _, _ := strings.Cut(after, `"`)
	if !found || len(token) != 32 {
		t.Fatalf("the page shows no token: %q", token)
	}
	for _, want := range []string{
		"This token enrolls up to 250 machines, for 30 days, and gives each the tags site:berlin.",
		"patchbreech install agent --portal", "--enroll-file -", "msiexec /i patchbreech-agent.msi /qn PORTAL=",
		`<td class="name">Berlin office</td>`, "0 of 250 enrolled, 250 left", `<span class="label pending">site:berlin</span>`, "the-admin",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page after making a token lacks %q", want)
		}
	}
	if strings.Count(page, token) != 2 {
		t.Errorf("the token is on the page %d times, and should be in the command and its attribute alone", strings.Count(page, token))
	}
	if _, _, err := s.p.Enroll(token, "desk-1"); err != nil {
		t.Fatal(err)
	}
	// Seen again, the page lists the token and shows none.
	_, page = admin.get("/add")
	if strings.Contains(page, token) || !strings.Contains(page, "1 of 250 enrolled, 249 left") {
		t.Error("the page shows a token again, or does not count the machine it enrolled")
	}
	_, after, _ = strings.Cut(page, `data-token-id="`)
	id, _, _ := strings.Cut(after, `"`)
	if status, _ := admin.post("/add/tokens/"+id+"/withdraw", url.Values{}); status != 303 {
		t.Errorf("withdrawing the token: %d", status)
	}
	if _, _, err := s.p.Enroll(token, "desk-2"); err != errDenied {
		t.Errorf("the withdrawn token enrolled a machine: %v", err)
	}
	if status, _ := admin.post("/add/tokens/"+id+"/withdraw", url.Values{}); status != 404 {
		t.Errorf("withdrawing it again: %d", status)
	}
	// A wrong number is refused on the page, and nothing is made.
	status, page = admin.post("/add", url.Values{"many": {"1"}, "label": {"none"}, "uses": {"0"}, "days": {"7"}})
	if status != 400 || !strings.Contains(page, "No token was made: a token enrolls between 1 and 100000 machines.") || strings.Contains(page, `data-token="`) {
		t.Errorf("a token for no machine: %d", status)
	}
	// The plain button still makes a token for one machine.
	status, page = admin.post("/add", url.Values{})
	if status != 200 || !strings.Contains(page, "This token works once, for 24 hours, and is not shown again.") {
		t.Errorf("a token for one machine: %d", status)
	}
	// Somebody who may not add devices may do none of it.
	viewer := s.account("vera", "viewer")
	if status, body := viewer.post("/add/tokens/"+id+"/withdraw", url.Values{}); !refused(status, body) {
		t.Errorf("a viewer withdrawing a token: %d", status)
	}
}

// What a backup or a folder of files from before schema step 12 calls the
// tokens and the setting of how long one lasts is read as what they are
// called now.
func TestThePortalsOwnStateAsNow(t *testing.T) {
	old := `{"admin_hash":"aa","enrol_tokens":[{"hash":"bb","expires":"2030-01-01T00:00:00Z"}],"seeded":true,"settings":{"enrol_hours":48,"log_days":7}}`
	var c core
	if err := json.Unmarshal(coreAsNow([]byte(old)), &c); err != nil {
		t.Fatal(err)
	}
	if len(c.Tokens) != 1 || c.Tokens[0].Hash != "bb" || c.Tokens[0].Left() != 1 || c.Settings.EnrollHours != 48 || c.Admin != "aa" || !c.Seeded {
		t.Errorf("the earlier names are read as %+v", c)
	}
	now := `{"admin_hash":"aa","enroll_tokens":[{"hash":"cc","expires":"2030-01-01T00:00:00Z","uses":5,"used":2}],"seeded":true,"settings":{"enroll_hours":12}}`
	c = core{}
	if err := json.Unmarshal(coreAsNow([]byte(now)), &c); err != nil || len(c.Tokens) != 1 || c.Tokens[0].Left() != 3 || c.Settings.EnrollHours != 12 {
		t.Errorf("the names of today are read as %+v (%v)", c, err)
	}
	if got := string(coreAsNow([]byte(now))); got != now {
		t.Errorf("what needs no change was changed: %s", got)
	}
	if got := string(coreAsNow([]byte("not json"))); got != "not json" {
		t.Errorf("what cannot be read was changed: %s", got)
	}
}
