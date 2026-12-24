// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// dpkgMachine is a machine whose apt offers one update and whose dpkg
// answers with what it is given.
type dpkgMachine struct {
	dpkg string
	err  error
}

func (m dpkgMachine) Run(_ context.Context, name string, args ...string) (string, error) {
	switch name {
	case "apt-get":
		return "Inst curl [8.5.0-2ubuntu10.6] (8.5.0-2ubuntu10.9 Ubuntu:24.04/noble-updates [amd64])\n", nil
	case "dpkg-query":
		return m.dpkg, m.err
	}
	return "", errors.New("not a command of this machine: " + name)
}

// What dpkg has of every package, as dpkg-query prints it for the scan:
// one of each state dpkg(1) lists, with a package installed for two
// architectures and a line that is not one of its own.
const dpkgOfEveryState = "bash\t5.2.21-2ubuntu4\tinstalled\n" +
	"old-settings\t1.0\tconfig-files\n" +
	"gone\t\tnot-installed\n" +
	"web-server\t2.4.58-1ubuntu8.5\thalf-configured\n" +
	"libssl3t64:amd64\t3.0.13-0ubuntu3.5\tunpacked\n" +
	"cut-short\t1:2.0-1\thalf-installed\n" +
	"man-db\t2.12.0-4build2\ttriggers-pending\n" +
	"waits\t1.0\ttriggers-awaited\n" +
	"dpkg-query: warning: something else\n"

// whyUnfinished is the reason the scan gives for a half-configured package.
const whyUnfinished = "dpkg has this package as half-configured: its installation did not finish. On the machine: dpkg --configure -a, and read what it prints"

// The scan reports each package dpkg has not finished installing beside
// the updates, marked as that, with dpkg's word for its state and what to
// do, and says nothing of a package that is whole.
func TestAScanReportsPackagesThatAreNotWhole(t *testing.T) {
	changelogs, changelogsFailed = kept{}, kept{}
	found, err := aptProvider{x: dpkgMachine{dpkg: dpkgOfEveryState}}.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, u := range found {
		got = append(got, fmt.Sprintf("%s|%s|%s|%v", u.Name, u.Current, u.Target, u.Unfinished))
	}
	want := "curl|8.5.0-2ubuntu10.6|8.5.0-2ubuntu10.9|false cut-short|1:2.0-1||true libssl3t64:amd64|3.0.13-0ubuntu3.5||true man-db|2.12.0-4build2||true waits|1.0||true web-server|2.4.58-1ubuntu8.5||true"
	if strings.Join(got, " ") != want {
		t.Errorf("the scan found\n  %s\nwant\n  %s", strings.Join(got, " "), want)
	}
	by := map[string]string{}
	for _, u := range found {
		by[u.Name] = u.Blocked
	}
	if by["web-server"] != whyUnfinished {
		t.Errorf("of a half-configured package the scan says %q", by["web-server"])
	}
	for name, words := range map[string][]string{
		"cut-short": {"as half-installed", "On the machine: apt-get install --reinstall cut-short, and"},
		"man-db":    {"as triggers-pending", "dpkg --configure -a"},
	} {
		for _, w := range words {
			if !strings.Contains(by[name], w) {
				t.Errorf("of %s the scan says %q, which lacks %q", name, by[name], w)
			}
		}
	}
	if by["curl"] != "" {
		t.Errorf("an update of a whole package is held back: %q", by["curl"])
	}
	// The mark is in the report by name, and absent from an update.
	if b, _ := json.Marshal(found[1]); !strings.Contains(string(b), `"unfinished":true`) {
		t.Errorf("the entry goes into a report as %s", b)
	}
	if b, _ := json.Marshal(found[0]); strings.Contains(string(b), "unfinished") {
		t.Errorf("an update goes into a report as %s", b)
	}
	// A package that is not whole and has an update too is listed as both.
	both, _ := aptProvider{x: dpkgMachine{dpkg: "curl\t8.5.0-2ubuntu10.6\thalf-configured\n"}}.Scan(context.Background())
	if len(both) != 2 || both[0].Target == "" || both[0].Blocked != "" || both[0].Unfinished || !both[1].Unfinished {
		t.Errorf("a package with an update that is also not whole: %+v", both)
	}
	// A dpkg that cannot be asked leaves the updates as they are.
	only, err := aptProvider{x: dpkgMachine{err: errors.New("no dpkg-query here")}}.Scan(context.Background())
	if err != nil || len(only) != 1 || only[0].Name != "curl" {
		t.Errorf("with no dpkg to ask, the scan found %+v, %v", only, err)
	}
}

// A package whose installation did not finish is told by its mark and by
// nothing else: an entry of the same shape without it is an item held
// back, as it always was.
func TestOnlyTheMarkMakesAPackageUnfinished(t *testing.T) {
	s := model.PendingSumOf([]model.Update{
		{Provider: "apt", Name: "web-server", Current: "2.4", Blocked: whyUnfinished, Unfinished: true},
		{Provider: "apt", Name: "same-shape", Current: "1", Blocked: "some other reason, and no version"},
		{Provider: "container", Name: "pinned", Current: "x", Blocked: "pinned by digest"},
		{Provider: "apt", Name: "curl", Current: "1", Target: "2"},
	})
	if got := fmt.Sprintf("unfinished %d unblocked %d blocked %d installable %d kinds %v", s.Unfinished, s.Unblocked, s.Blocked, s.Installable, s.Kinds); got != "unfinished 1 unblocked 1 blocked 2 installable 1 kinds map[apt:1]" {
		t.Errorf("the counts: %s", got)
	}
}

// No job picks such a package, whatever it chooses by: not as something to
// install, and not as something held back or left. A job that chooses
// everything, one that names it, and one it was ticked for all pass it by,
// and install the update that is beside it.
func TestNoJobPicksAPackageWhoseInstallationDidNotFinish(t *testing.T) {
	list := []model.Update{
		{Provider: "apt", Name: "web-server", Current: "2.4", Blocked: whyUnfinished, Unfinished: true},
		{Provider: "apt", Name: "web-server", Current: "2.4", Target: "2.5"},
		{Provider: "apt", Name: "curl", Current: "1", Target: "2", Security: true},
	}
	for _, sel := range []model.Selection{
		{Mode: "all"},
		{Mode: "security"},
		{Mode: "match", Match: "web-*"},
		{Mode: "match", Match: "*"},
		{Mode: "manual", Items: []model.Item{{Provider: "apt", Name: "web-server"}}},
		{Mode: "all", Providers: []string{"apt"}},
	} {
		chosen, blocked, skipped := sel.Pick(list)
		for _, group := range [][]model.Update{chosen, blocked, skipped} {
			for _, u := range group {
				if u.Unfinished {
					t.Errorf("a job that chooses by %+v has the package in what it chose, held back or left: %+v", sel, u)
				}
			}
		}
		beside := false
		for _, u := range chosen {
			beside = beside || u.Name == "web-server" && u.Target == "2.5"
		}
		if sel.Mode != "security" && !beside {
			t.Errorf("a job that chooses by %+v chose %+v, without the update beside the package", sel, chosen)
		}
	}
	// And a job for the package alone has nothing at all to do.
	only := []model.Update{list[0]}
	if chosen, blocked, skipped := (model.Selection{Mode: "match", Match: "web-server"}).Pick(only); len(chosen)+len(blocked)+len(skipped) != 0 {
		t.Errorf("a job for the package alone: chose %v, held back %v, left %v", chosen, blocked, skipped)
	}
	// A device's pending updates are its updates, and the packages are
	// asked for apart.
	d := &Device{Report: &model.Report{Updates: list}}
	if p, u := d.pending(), d.unfinished(); len(p) != 2 || p[0].Unfinished || p[1].Unfinished || len(u) != 1 || !u[0].Unfinished {
		t.Errorf("of the device: pending %+v, unfinished %+v", p, u)
	}
	if whole := (&Device{Report: &model.Report{Updates: list[1:]}}); len(whole.pending()) != 2 || len(whole.unfinished()) != 0 {
		t.Errorf("of a device with none: pending %d, unfinished %d", len(whole.pending()), len(whole.unfinished()))
	}
}

// The device's page says what it is at its top, with the package, its
// version, its state and the command, and only when there is such a
// package; the list of updates does not have it and nothing offers it to
// install; the page's sentence counts it apart from the updates; and
// nothing takes the device for one that is up to date.
func TestTheDevicesPageNamesAPackageThatIsNotWhole(t *testing.T) {
	s := newSite(t)
	report := func(name string, updates []model.Update) string {
		t.Helper()
		tok, _ := s.p.NewEnrollToken()
		id, secret, err := s.p.Enroll(tok, name)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := json.Marshal(map[string]any{"hostname": name, "os": "linux", "arch": "amd64", "agent": "0.71.0", "interval": 3600, "providers": []string{"apt"}, "updates": updates})
		req, _ := http.NewRequest("POST", s.srv.URL+"/api/v1/report", strings.NewReader(string(body)))
		req.Header.Set("Authorization", "Bearer "+id+"."+secret)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("the report of %s: %v %v", name, resp, err)
		}
		resp.Body.Close()
		return id
	}
	broken := report("half-done-01", []model.Update{{Provider: "apt", Name: "web-server", Current: "2.4.58-1ubuntu8.5", Blocked: whyUnfinished, Unfinished: true}})
	whole := report("whole-01", nil)
	admin := s.account("ada-admin", "admin")

	_, page := admin.get("/devices/" + broken)
	for what, want := range map[string]int{
		`<p class="flash">The installation of <code>web-server</code> 2.4.58-1ubuntu8.5 did not finish: dpkg has it as half-configured. On the machine, run <code class="keep">dpkg --configure -a</code> and read what it prints.</p>`: 1,
		`its installation did not finish`:                                     0,
		`No update is pending. The installation of 1 package did not finish.`: 1,
		`<strong>web-server</strong>`:                                         0,
		`name="item" value="apt|web-server"`:                                  0,
		`Nothing is pending.`:                                                 0,
		`update pending`:                                                      0,
		`cannot be updated automatically`:                                     0,
		`packages on this machine did not fin`:                                0,
	} {
		if got := strings.Count(page, what); got != want {
			t.Errorf("the page of the device with the package has %q %d times, want %d", what, got, want)
		}
	}
	if _, page := admin.get("/devices/" + whole); strings.Contains(page, "did not finish") || !strings.Contains(page, "Nothing is pending.") {
		t.Errorf("the page of a device with nothing wrong: says did not finish %v, says nothing is pending %v", strings.Contains(page, "did not finish"), strings.Contains(page, "Nothing is pending."))
	}

	// Twelve of them and one update: the first ten are named at the top
	// and all are counted, the sentence says both, and the list has the
	// update alone.
	many := []model.Update{{Provider: "apt", Name: "curl", Current: "1", Target: "2"}}
	for i := 0; i < 12; i++ {
		many = append(many, model.Update{Provider: "apt", Name: fmt.Sprintf("part-%02d", i), Current: "1.0", Blocked: whyUnfinished, Unfinished: true})
	}
	_, page = admin.get("/devices/" + report("half-done-02", many))
	for what, want := range map[string]int{
		`</code> 1.0 did not finish: dpkg has it as half-configured.`:           10,
		"The installation of 12 packages on this machine did not finish in all": 1,
		"1 update pending. The installation of 12 packages did not finish.":     1,
		"<strong>part-":                0,
		"<strong>curl</strong>":        1,
		`name="item" value="apt|part-`: 0,
		`name="item" value="apt|curl"`: 1,
	} {
		if got := strings.Count(page, what); got != want {
			t.Errorf("with twelve such packages and one update the page has %q %d times, want %d", what, got, want)
		}
	}

	// A reason in words this portal does not know is shown as it came, and
	// one it knows is taken apart into the state and the command.
	_, page = admin.get("/devices/" + report("half-done-03", []model.Update{{Provider: "apt", Name: "odd", Current: "3", Blocked: "something an agent of another version says", Unfinished: true}}))
	if want := `<p class="flash">The installation of <code>odd</code> 3 did not finish. something an agent of another version says.</p>`; strings.Count(page, want) != 1 {
		t.Errorf("a reason in other words: the page does not have %q", want)
	}
	for reason, want := range map[string]string{
		whyUnfinished: "half-configured|dpkg --configure -a|true",
		"dpkg has this package as half-installed: its installation did not finish. On the machine: apt-get install --reinstall cut-short, and read what it prints": "half-installed|apt-get install --reinstall cut-short|true",
		"dpkg has this package as unpacked": "||false",
		"apk has this package as broken: its installation did not finish. On the machine: apk fix busybox, and read what it prints": "broken|apk fix busybox|true",
		"kept back: it would add or remove others": "||false",
	} {
		who, state, command, ok := unfinishedParts(reason)
		if ok && who != "dpkg" && who != "apk" {
			t.Errorf("the parts of %q: said to be so by %q", reason, who)
		}
		if got := fmt.Sprintf("%s|%s|%v", state, command, ok); got != want && !(want == "||false" && !ok) {
			t.Errorf("the parts of %q: %s, want %s", reason, got, want)
		}
	}

	// Up to date is the whole one alone: by the counts every page reads,
	// by the tag of the devices that are up to date, and in the
	// spreadsheet of the devices, which has a column for it.
	rows, _ := deviceRows(s.p.Devices(), time.Now())
	var current, tagged []string
	for _, row := range rows {
		if row.Reported && row.Pending == 0 && row.Unfinished == 0 && !row.Reboot {
			current = append(current, row.Name)
		}
		if row.Name == "half-done-01" && (row.Pending != 0 || row.Blocked != 0 || row.Unfinished != 1) {
			t.Errorf("the counts of half-done-01: %d pending, %d held back, %d not finished", row.Pending, row.Blocked, row.Unfinished)
		}
	}
	for _, d := range s.p.Devices() {
		if (Rule{Clean: true}).matches(&d) {
			tagged = append(tagged, d.Name)
		}
	}
	if strings.Join(current, " ") != "whole-01" || strings.Join(tagged, " ") != "whole-01" {
		t.Errorf("up to date by the counts: %v; by the tag: %v; want whole-01 alone both ways", current, tagged)
	}
	// The Dashboard's count of the devices that are up to date, and the
	// list that count leads to, are without it too.
	devices := s.p.Devices()
	var whole01 string
	for _, d := range devices {
		if d.Name == "whole-01" {
			whole01 = d.ID
		}
	}
	if o := buildOverview(devices, nil, 0, time.Now()); o.Current != 1 {
		t.Errorf("the Dashboard counts %d devices as up to date, want whole-01 alone", o.Current)
	}
	if ids, _, ok := overviewOf(devices, time.Now(), "state", "current"); !ok || len(ids) != 1 || !ids[whole01] {
		t.Errorf("the devices the Dashboard's count of up to date leads to: %v, %v; want whole-01 alone", ids, ok)
	}
	_, csv := admin.get("/devices.csv")
	if !strings.Contains(csv, "packages not finished installing") {
		t.Errorf("the spreadsheet of the devices has no column for it: %s", text.Clip(csv, 300))
	}
}
