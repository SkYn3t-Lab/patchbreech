// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestAGoalIsCountedAndSaidInWords(t *testing.T) {
	s := newSite(t)
	if _, err := s.p.SaveGoal("ann", Goal{Name: "security", What: "security", Due: "2027-03-01"}); err != nil {
		t.Fatal(err)
	}
	web, err := s.p.SaveGoal("ann", Goal{Name: "web, critical", What: "critical", Tag: "web", Due: "2027-03-01"})
	if err != nil {
		t.Fatal(err)
	}
	// Both devices of the site have a security update rated high, and none
	// has the tag.
	got := s.p.Progress()
	if got[0].Devices != 2 || got[0].Clear != 0 || got[1].Devices != 0 {
		t.Errorf("counted %+v", got)
	}
	now := time.Date(2027, 2, 27, 23, 0, 0, 0, time.Local)
	for _, c := range []struct {
		p    GoalProgress
		want string
	}{
		{GoalProgress{Goal: web, Devices: 400, Clear: 312}, "312 of 400 devices are clear (78%), 88 to go; 2 days left."},
		{GoalProgress{Goal: web, Devices: 2, Clear: 2, Unheard: 1}, "Reached: all 2 devices that have reported are clear; 2 days left. 1 device has never reported."},
		{GoalProgress{Goal: web}, "No device it is for has reported yet; 2 days left."},
	} {
		if got := c.p.words(now); got != c.want {
			t.Errorf("%q, want %q", got, c.want)
		}
	}
	ids, words, ok := s.p.devicesOf("goal:" + s.p.GoalList()[0].ID)
	if !ok || len(ids) != 2 || !strings.Contains(words, "security") {
		t.Errorf("the devices to go are %v %q", ids, words)
	}
}

func TestWhatAGoalMayBe(t *testing.T) {
	s := newSite(t)
	for _, g := range []Goal{
		{What: "critical", Due: "2027-03-01"},
		{Name: "a", What: "all", Due: "2027-03-01"},
		{Name: "a", What: "critical", Due: "March 1"},
		{Name: "a", What: "critical", Due: "2027-03-01", Tag: "nothing"},
	} {
		if _, err := s.p.SaveGoal("ann", g); err == nil {
			t.Errorf("%+v was taken", g)
		}
	}
}

func TestTheReportsPageSetsAndRemovesAGoal(t *testing.T) {
	s := newSite(t)
	ann := s.account("ann", "admin")
	if status, body := ann.post("/reports/goals", url.Values{"name": {"Security before March"}, "what": {"security"}, "due": {"2027-03-01"}}); status != http.StatusSeeOther {
		t.Fatalf("%d %s", status, body)
	}
	_, page := ann.get("/reports")
	if !strings.Contains(page, "0 of 2 devices are clear") {
		t.Error("the page does not say how far along the goal is")
	}
	if status, body := ann.post("/reports/goals/"+s.p.GoalList()[0].ID+"/delete", nil); status != http.StatusSeeOther || len(s.p.GoalList()) != 0 {
		t.Errorf("%d %s", status, body)
	}
}

func TestASpreadsheetGoesWithTheMailWhenAskedFor(t *testing.T) {
	m := mailSetup{From: "portal@example.com"}
	plain := string(mailMessage(m, letter{To: "a@example.com", Subject: "s", Text: "t"}, time.Now(), "id1"))
	if strings.Contains(plain, "multipart") {
		t.Error("a letter with no attachment is in parts")
	}
	with := string(mailMessage(m, letter{To: "a@example.com", Subject: "s", Text: "t", Attachment: []byte(strings.Repeat("name,version\n", 20)), AttachmentName: "r.csv"}, time.Now(), "id1"))
	for _, want := range []string{`multipart/mixed; boundary="pb-id1"`, `filename="r.csv"`, "Content-Transfer-Encoding: base64", "\r\n--pb-id1--\r\n"} {
		if !strings.Contains(with, want) {
			t.Errorf("the message has no %s:\n%s", want, with)
		}
	}
	for _, line := range strings.Split(with, "\r\n") {
		if len(line) > 78 {
			t.Errorf("a line of %d characters", len(line))
		}
	}
	s := newSite(t)
	s.account("ann", "viewer")
	if _, err := s.p.SaveReport("ann", Scheduled{Name: "x", Page: "/", Every: "day", Hour: 1, Keep: 2, Attach: true}); err == nil {
		t.Error("a spreadsheet was attached to mail that is not sent")
	}
}
