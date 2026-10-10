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

// The scan reports each package dpkg has not finished installing beside
// the updates, with dpkg's word for its state and what to do, and says
// nothing of a package that is whole.
func TestAScanReportsPackagesThatAreNotWhole(t *testing.T) {
	changelogs, changelogsFailed = kept{}, kept{}
	found, err := aptProvider{x: dpkgMachine{dpkg: dpkgOfEveryState}}.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, u := range found {
		got = append(got, fmt.Sprintf("%s|%s|%s|%v", u.Name, u.Current, u.Target, u.notWhole()))
	}
	want := "curl|8.5.0-2ubuntu10.6|8.5.0-2ubuntu10.9|false cut-short|1:2.0-1||true libssl3t64:amd64|3.0.13-0ubuntu3.5||true man-db|2.12.0-4build2||true waits|1.0||true web-server|2.4.58-1ubuntu8.5||true"
	if strings.Join(got, " ") != want {
		t.Errorf("the scan found\n  %s\nwant\n  %s", strings.Join(got, " "), want)
	}
	by := map[string]string{}
	for _, u := range found {
		by[u.Name] = u.Blocked
	}
	for name, words := range map[string][]string{
		"web-server": {"as half-configured", "did not finish", "dpkg --configure -a"},
		"cut-short":  {"as half-installed", "apt-get install --reinstall"},
		"man-db":     {"as triggers-pending", "dpkg --configure -a"},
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
	// A package that is not whole and has an update too is listed as both.
	both, _ := aptProvider{x: dpkgMachine{dpkg: "curl\t8.5.0-2ubuntu10.6\thalf-configured\n"}}.Scan(context.Background())
	if len(both) != 2 || both[0].Target == "" || both[0].Blocked != "" || !both[1].notWhole() {
		t.Errorf("a package with an update that is also not whole: %+v", both)
	}
	// A dpkg that cannot be asked leaves the updates as they are.
	only, err := aptProvider{x: dpkgMachine{err: errors.New("no dpkg-query here")}}.Scan(context.Background())
	if err != nil || len(only) != 1 || only[0].Name != "curl" {
		t.Errorf("with no dpkg to ask, the scan found %+v, %v", only, err)
	}
}

// Only apt's entry with a reason and no version to move to is a package
// that is not whole: an update kept back names its version, and another
// kind's item with no version is that kind's own affair.
func TestWhatCountsAsNotWhole(t *testing.T) {
	for _, c := range []struct {
		u    Update
		want bool
	}{
		{Update{Provider: "apt", Name: "a", Current: "1", Blocked: "dpkg has this package as unpacked"}, true},
		{Update{Provider: "apt", Name: "b", Current: "1", Target: "2", Blocked: "kept back"}, false},
		{Update{Provider: "apt", Name: "c", Current: "1", Target: "2"}, false},
		{Update{Provider: "apt", Name: "d"}, false},
		{Update{Provider: "container", Name: "e", Current: "x", Blocked: "pinned by digest"}, false},
	} {
		if got := c.u.notWhole(); got != c.want {
			t.Errorf("%+v: not whole %v, want %v", c.u, got, c.want)
		}
	}
}

// A device with a package that is not whole and nothing else has work that
// waits, so no count calls it up to date; the package is not an update
// that can be installed, and not an item merely held back.
func TestADeviceWithAPackageThatIsNotWholeIsNotUpToDate(t *testing.T) {
	s := pendingSumOf([]Update{{Provider: "apt", Name: "web-server", Current: "2.4", Blocked: "dpkg has this package as half-configured"}})
	if got := fmt.Sprintf("unblocked %d blocked %d installable %d security %d kinds %v", s.Unblocked, s.Blocked, s.Installable, s.Security, s.Kinds); got != "unblocked 1 blocked 0 installable 0 security 0 kinds map[apt:1]" {
		t.Errorf("the counts of a device with one package that is not whole: %s", got)
	}
	if n := (Selection{Mode: "all"}).count(s); n != 0 {
		t.Errorf("a job for every update would install %d things on it, want none", n)
	}
}

// The device's page says so at its top, with the package, its version,
// its state and the command, and only when there is such a package; the
// list of updates names it with no tick; and the list of devices and the
// tag of the devices that are up to date no longer take it for one.
func TestTheDevicesPageNamesAPackageThatIsNotWhole(t *testing.T) {
	s := newSite(t)
	report := func(name string, updates []Update) string {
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
	why := "dpkg has this package as half-configured: its installation did not finish. On the machine: dpkg --configure -a, and read what it prints"
	broken := report("half-done-01", []Update{{Provider: "apt", Name: "web-server", Current: "2.4.58-1ubuntu8.5", Blocked: why}})
	whole := report("whole-01", nil)
	admin := s.account("ada-admin", "admin")

	_, page := admin.get("/devices/" + broken)
	for what, want := range map[string]int{
		`<p class="flash">A package on this machine is not whole: <code>web-server</code> 2.4.58-1ubuntu8.5. ` + why + `.</p>`: 1,
		`<strong>web-server</strong>`:               1,
		`name="item" value="apt|web-server"`:        0,
		`Nothing is pending.`:                       0,
		`packages on this machine are not whole in`: 0,
	} {
		if got := strings.Count(page, what); got != want {
			t.Errorf("the page of the device with the package has %q %d times, want %d", what, got, want)
		}
	}
	if _, page := admin.get("/devices/" + whole); strings.Contains(page, "not whole") || !strings.Contains(page, "Nothing is pending.") {
		t.Errorf("the page of a device with nothing wrong: says not whole %v, says nothing is pending %v", strings.Contains(page, "not whole"), strings.Contains(page, "Nothing is pending."))
	}

	// Twelve of them: the first ten are named at the top, and the rest
	// are counted there and named in the list.
	var many []Update
	for i := 0; i < 12; i++ {
		many = append(many, Update{Provider: "apt", Name: fmt.Sprintf("part-%02d", i), Current: "1.0", Blocked: why})
	}
	_, page = admin.get("/devices/" + report("half-done-02", many))
	if top, all, rows := strings.Count(page, "A package on this machine is not whole:"), strings.Count(page, "12 packages on this machine are not whole in all"), strings.Count(page, "<strong>part-"); top != 10 || all != 1 || rows != 12 {
		t.Errorf("with twelve such packages the page names %d at the top, counts them %d times and lists %d, want 10, 1 and 12", top, all, rows)
	}

	// Up to date is the whole one alone.
	rows, _ := deviceRows(s.p.Devices(), time.Now())
	var current []string
	for _, row := range rows {
		if row.Reported && row.Pending == 0 && !row.Reboot {
			current = append(current, row.Name)
		}
	}
	if strings.Join(current, " ") != "whole-01" {
		t.Errorf("the devices with nothing pending are %v, want whole-01 alone", current)
	}
}
