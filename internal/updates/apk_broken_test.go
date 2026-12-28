// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// apkMachine is an Alpine machine that answers each apk command with what
// it is given, and ends the simulated fix as it is told to.
type apkMachine struct {
	upgradable, fix string
	fixErr          error
	asked           []string
}

func (m *apkMachine) Run(_ context.Context, name string, args ...string) (string, error) {
	m.asked = append(m.asked, name+" "+strings.Join(args, " "))
	switch strings.Join(args, " ") {
	case "list -u":
		return m.upgradable, nil
	case "fix --simulate":
		return m.fix, m.fixErr
	}
	return "", errors.New("not a command of this machine")
}

// What a simulated "apk fix" printed on Alpine 3.20 after an upgrade whose
// post-upgrade script ended with an error, and after one whose pre-upgrade
// script did: the two captures taken on a real machine, as they are.
const (
	apkFixAfterPost = "(1/1) Reinstalling patchbreech-test-broken-post (2.0-r0)\n1 error; 160 MiB in 164 packages\n"
	apkFixAfterPre  = "(1/1) Reinstalling patchbreech-test-broken-pre (2.0-r0)\n1 error; 160 MiB in 166 packages\n"
)

// The scan reports a package apk has marked as broken as one whose
// installation did not finish, with apk's word and the command, though
// the simulation that names it ends with an error; it asks in a way that
// changes nothing; and a machine with no such package reports none.
func TestAScanReportsPackagesApkMarkedBroken(t *testing.T) {
	Changelogs, changelogsFailed = kept{}, kept{}
	for capture, name := range map[string]string{apkFixAfterPost: "patchbreech-test-broken-post", apkFixAfterPre: "patchbreech-test-broken-pre"} {
		m := &apkMachine{fix: capture, fixErr: errors.New("apk: exit status 1")}
		found, err := apkProvider{x: m}.Scan(context.Background())
		if err != nil || len(found) != 1 {
			t.Fatalf("after %q the scan found %+v, %v", capture, found, err)
		}
		u := found[0]
		want := "apk has this package as broken: its installation did not finish. On the machine: apk fix " + name + ", and read what it prints"
		if u.Provider != "apk" || u.Name != name || u.Current != "2.0-r0" || u.Target != "" || !u.Unfinished || u.Blocked != want {
			t.Errorf("the package is reported as %+v", u)
		}
		if who, state, command, ok := UnfinishedParts(u.Blocked); !ok || who != "apk" || state != "broken" || command != "apk fix "+name {
			t.Errorf("the page would take its reason apart as %q, %q, %q, %v", who, state, command, ok)
		}
		if got := strings.Join(m.asked, "; "); got != "apk list -u; apk fix --simulate" {
			t.Errorf("the scan ran %q: anything but a list and a simulation could change the machine", got)
		}
	}

	// Beside an update, with a package whose file no repository has, and
	// among lines of the simulation that are about something else.
	m := &apkMachine{
		upgradable: "libssl3-3.3.7-r0 x86_64 {openssl} (Apache-2.0) [upgradable from: libssl3-3.3.0-r2]\n",
		fix: "(1/3) Reinstalling libssl3 (3.3.0-r2)\n(2/3) [APK unavailable, skipped] Reinstalling local-tool (1.4-r1)\n" +
			"(3/3) Installing something-else (1.0-r0)\nOK: 160 MiB in 164 packages\n",
	}
	found, _ := apkProvider{x: m}.Scan(context.Background())
	var got []string
	for _, u := range found {
		got = append(got, fmt.Sprintf("%s|%s|%s|%v", u.Name, u.Current, u.Target, u.Unfinished))
	}
	if want := "libssl3|3.3.0-r2|3.3.7-r0|false libssl3|3.3.0-r2||true local-tool|1.4-r1||true"; strings.Join(got, " ") != want {
		t.Errorf("the scan found\n  %s\nwant\n  %s", strings.Join(got, " "), want)
	}

	// Nothing broken, and an apk that cannot be asked.
	for _, m := range []*apkMachine{{fix: "OK: 160 MiB in 164 packages\n"}, {fixErr: errors.New("apk: exit status 99")}} {
		if found, err := (apkProvider{x: m}).Scan(context.Background()); err != nil || len(found) != 0 {
			t.Errorf("with a simulation that says %q, %v the scan found %+v, %v", m.fix, m.fixErr, found, err)
		}
	}

	// Such a package is counted by itself and no job picks it, as dpkg's.
	list := parseApkBroken(apkFixAfterPost)
	if s := model.PendingSumOf(list); s.Unfinished != 1 || s.Unblocked != 0 || s.Blocked != 0 {
		t.Errorf("the counts of a device with one: %d unfinished, %d pending, %d held back", s.Unfinished, s.Unblocked, s.Blocked)
	}
	if chosen, blocked, skipped := (model.Selection{Mode: "all"}).Pick(list); len(chosen)+len(blocked)+len(skipped) != 0 {
		t.Errorf("a job for everything: chose %v, held back %v, left %v", chosen, blocked, skipped)
	}
}
