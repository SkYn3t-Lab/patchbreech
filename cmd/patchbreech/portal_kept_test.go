// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

// Tests of what the portal keeps between requests instead of working it
// out again. A kept answer that has gone out of date is a wrong page, so
// each test changes what the answer was made from, in every way the portal
// allows, and then checks the answer against one worked out afresh.

import (
	"strings"
	"testing"
)

// keptPortal is a portal with a few devices that have reported.
func keptPortal(t *testing.T) (p *Portal, ids, secrets []string) {
	t.Helper()
	p, err := OpenPortal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"web-1", "web-2", "db-1"} {
		token, err := p.NewEnrolToken()
		if err != nil {
			t.Fatal(err)
		}
		id, secret, err := p.Enrol(token, name)
		if err != nil {
			t.Fatal(err)
		}
		ids, secrets = append(ids, id), append(secrets, secret)
		if err := p.Accept(id, secret, &Report{Hostname: name, OS: "linux", Arch: "amd64", Providers: []string{"apt"}}); err != nil {
			t.Fatal(err)
		}
	}
	return p, ids, secrets
}

// tagsAreFresh fails when any device's kept tag list is not what working
// it out now gives.
func tagsAreFresh(t *testing.T, p *Portal, after string) map[string]string {
	t.Helper()
	shown := map[string]string{}
	for _, d := range p.Devices() {
		shown[d.ID] = strings.Join(d.Tags, " ")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for id, d := range p.devices {
		if fresh := strings.Join(p.effective(d), " "); shown[id] != fresh {
			t.Fatalf("after %s, %s is shown with the tags [%s] and has the tags [%s]", after, d.Name, shown[id], fresh)
		}
	}
	return shown
}

func TestKeptTagsFollowEveryChange(t *testing.T) {
	p, ids, secrets := keptPortal(t)
	has := func(tags, tag string) bool { return strings.Contains(" "+tags+" ", " "+tag+" ") }
	report := func(n int, r *Report) {
		t.Helper()
		if err := p.Accept(ids[n], secrets[n], r); err != nil {
			t.Fatal(err)
		}
	}
	shown := tagsAreFresh(t, p, "the first reports")
	if !has(shown[ids[0]], "up-to-date") || has(shown[ids[0]], "security-pending") {
		t.Fatalf("a device with nothing pending has the tags [%s]", shown[ids[0]])
	}

	// A report changes what is pending, and with it the tags that follow.
	report(0, &Report{Hostname: "web-1", OS: "linux", Arch: "amd64", Providers: []string{"apt"}, Updates: []Update{
		{Provider: "apt", Name: "openssl", Current: "3.0.1", Target: "3.0.2", Security: true},
		{Provider: "apt", Name: "linux-image-generic", Current: "6.8.0-1", Target: "6.8.0-2"}}})
	shown = tagsAreFresh(t, p, "a report with updates")
	for _, want := range []string{"security-pending", "updates-pending", "updates-routine", "updates-need-restart"} {
		if !has(shown[ids[0]], want) {
			t.Fatalf("after a report with a security fix and a kernel, the tags are [%s], without %s", shown[ids[0]], want)
		}
	}
	if has(shown[ids[0]], "up-to-date") {
		t.Fatalf("a device with updates pending is still shown as up-to-date: [%s]", shown[ids[0]])
	}
	report(0, &Report{Hostname: "web-1", OS: "linux", Arch: "amd64", Providers: []string{"apt"}, RebootRequired: true})
	shown = tagsAreFresh(t, p, "a report with nothing pending")
	if has(shown[ids[0]], "security-pending") || !has(shown[ids[0]], "restart-needed") {
		t.Fatalf("after the updates went in, the tags are [%s]", shown[ids[0]])
	}

	// A tag that is made, changed or deleted changes every device's list.
	if err := p.SaveTag("test", Tag{Name: "web", Dynamic: true, Rule: Rule{Name: "web-*"}}); err != nil {
		t.Fatal(err)
	}
	shown = tagsAreFresh(t, p, "a new tag with a rule")
	if !has(shown[ids[0]], "web") || !has(shown[ids[1]], "web") || has(shown[ids[2]], "web") {
		t.Fatalf("a new tag for web-* is on [%s] [%s] [%s]", shown[ids[0]], shown[ids[1]], shown[ids[2]])
	}
	// A device that is renamed by its own report falls under other rules.
	report(2, &Report{Hostname: "web-3", OS: "linux", Arch: "amd64", Providers: []string{"apt"}})
	if shown = tagsAreFresh(t, p, "a device's new name"); !has(shown[ids[2]], "web") {
		t.Fatalf("a device renamed to web-3 has the tags [%s]", shown[ids[2]])
	}
	p.DeleteTag("test", "web")
	if shown = tagsAreFresh(t, p, "a tag's deletion"); has(shown[ids[0]], "web") {
		t.Fatalf("a deleted tag is still on a device: [%s]", shown[ids[0]])
	}

	// A tag put on by hand, and taken off.
	if err := p.SaveTag("test", Tag{Name: "ring-a"}); err != nil {
		t.Fatal(err)
	}
	if err := p.SetDeviceTags("test", ids[1], []string{"ring-a"}); err != nil {
		t.Fatal(err)
	}
	if shown = tagsAreFresh(t, p, "a tag put on by hand"); !has(shown[ids[1]], "ring-a") || has(shown[ids[0]], "ring-a") {
		t.Fatalf("a tag put on one device is on [%s] and [%s]", shown[ids[1]], shown[ids[0]])
	}
	if err := p.SetDeviceTags("test", ids[1], nil); err != nil {
		t.Fatal(err)
	}
	if shown = tagsAreFresh(t, p, "a tag taken off by hand"); has(shown[ids[1]], "ring-a") {
		t.Fatalf("a tag taken off is still shown: [%s]", shown[ids[1]])
	}

	// A device another one looks after arrives, and changes, inside that
	// one's report.
	looked := func(updates []Update) *Report {
		return &Report{Hostname: "web-1", OS: "linux", Arch: "amd64", Providers: []string{"apt"},
			Targets: []TargetReport{{Name: "switch-1", Report: Report{OS: "linux", Arch: "arm64", Providers: []string{"opkg"}, Updates: updates}}}}
	}
	report(0, looked(nil))
	shown = tagsAreFresh(t, p, "a looked-after device's first report")
	child := ""
	for _, d := range p.Devices() {
		if d.Name == "switch-1" {
			child = d.ID
		}
	}
	if child == "" || !has(shown[child], "arm64") || !has(shown[child], "up-to-date") {
		t.Fatalf("a looked-after device has the tags [%s]", shown[child])
	}
	report(0, looked([]Update{{Provider: "opkg", Name: "dropbear", Current: "2024.85", Target: "2024.86", Security: true}}))
	if shown = tagsAreFresh(t, p, "a looked-after device's next report"); !has(shown[child], "security-pending") || !has(shown[child], "updates-need-hands") {
		t.Fatalf("a looked-after device with a fix for its SSH server pending has the tags [%s]", shown[child])
	}

	// A device that asks for work is saved too, and keeps its tags.
	if _, err := p.Poll(ids[0], secrets[0], Caps{Root: true}); err != nil {
		t.Fatal(err)
	}
	tagsAreFresh(t, p, "a device asking for work")
	if err := p.Revoke("test", ids[1]); err != nil {
		t.Fatal(err)
	}
	tagsAreFresh(t, p, "a device's access ending")

	// Everything read back from the store, as after the database was away.
	p.mu.Lock()
	k, err := p.store.load()
	if err != nil {
		p.mu.Unlock()
		t.Fatal(err)
	}
	p.take(k)
	p.mu.Unlock()
	if shown = tagsAreFresh(t, p, "everything being read back"); !has(shown[child], "security-pending") {
		t.Fatalf("after everything was read back a device has the tags [%s]", shown[child])
	}
}

// The list a device is given out with is the kept one, shared by every
// page that is being made, so adding to it must never reach the others.
func TestKeptTagsCannotBeGrownByAReader(t *testing.T) {
	p, ids, _ := keptPortal(t)
	first := p.Devices()
	for i := range first {
		first[i].Tags = append(first[i].Tags, "added-by-a-page")
	}
	for _, d := range p.Devices() {
		if d.ID == ids[0] && strings.Contains(strings.Join(d.Tags, " "), "added-by-a-page") {
			t.Fatal("what one reader added to a device's tags reached the next reader")
		}
	}
	tagsAreFresh(t, p, "a reader adding to its copy")
}
