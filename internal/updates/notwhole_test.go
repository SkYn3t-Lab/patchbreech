// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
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

// WhyUnfinished is the reason the scan gives for a half-configured package.
const WhyUnfinished = "dpkg has this package as half-configured: its installation did not finish. On the machine: dpkg --configure -a, and read what it prints"

// The scan reports each package dpkg has not finished installing beside
// the updates, marked as that, with dpkg's word for its state and what to
// do, and says nothing of a package that is whole.
func TestAScanReportsPackagesThatAreNotWhole(t *testing.T) {
	Changelogs, changelogsFailed = kept{}, kept{}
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
	if by["web-server"] != WhyUnfinished {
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
