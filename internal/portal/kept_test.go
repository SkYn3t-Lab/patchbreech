// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

// Tests of what the portal keeps between requests instead of working it
// out again. A kept answer that has gone out of date is a wrong page, so
// each test changes what the answer was made from, in every way the portal
// allows, and then checks the answer against one worked out afresh.

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// keptPortal is a portal with a few devices that have reported.
func keptPortal(t *testing.T) (p *Portal, ids, secrets []string) {
	t.Helper()
	p, err := OpenPortal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"web-1", "web-2", "db-1"} {
		token, err := p.NewEnrollToken()
		if err != nil {
			t.Fatal(err)
		}
		id, secret, err := p.Enroll(token, name)
		if err != nil {
			t.Fatal(err)
		}
		ids, secrets = append(ids, id), append(secrets, secret)
		if err := p.Accept(id, secret, &model.Report{Hostname: name, OS: "linux", Arch: "amd64", Providers: []string{"apt"}}); err != nil {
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
	report := func(n int, r *model.Report) {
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
	report(0, &model.Report{Hostname: "web-1", OS: "linux", Arch: "amd64", Providers: []string{"apt"}, Updates: []model.Update{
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
	report(0, &model.Report{Hostname: "web-1", OS: "linux", Arch: "amd64", Providers: []string{"apt"}, RebootRequired: true})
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
	report(2, &model.Report{Hostname: "web-3", OS: "linux", Arch: "amd64", Providers: []string{"apt"}})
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
	looked := func(updates []model.Update) *model.Report {
		return &model.Report{Hostname: "web-1", OS: "linux", Arch: "amd64", Providers: []string{"apt"},
			Targets: []model.TargetReport{{Name: "switch-1", Report: model.Report{OS: "linux", Arch: "arm64", Providers: []string{"opkg"}, Updates: updates}}}}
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
	report(0, looked([]model.Update{{Provider: "opkg", Name: "dropbear", Current: "2024.85", Target: "2024.86", Security: true}}))
	if shown = tagsAreFresh(t, p, "a looked-after device's next report"); !has(shown[child], "security-pending") || !has(shown[child], "updates-need-hands") {
		t.Fatalf("a looked-after device with a fix for its SSH server pending has the tags [%s]", shown[child])
	}

	// A device that asks for work is saved too, and keeps its tags.
	if _, err := p.Poll(ids[0], secrets[0], model.Caps{Root: true}); err != nil {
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

// rollupsAreFresh fails when what is kept from the devices' reports is not
// what working it out now gives.
func rollupsAreFresh(t *testing.T, p *Portal, after string) {
	t.Helper()
	patches := func(set *patchSet) string {
		var b strings.Builder
		for _, l := range set.Lines {
			fmt.Fprintf(&b, "%s %s %s %v %s %v %s:", l.Provider, l.Name, l.Target, l.Security, l.Class, l.Fixes, l.Rated)
			// The devices come by name from the portal's memory and by ID
			// from the store: the same devices, so they are put in one order.
			var on []string
			for _, d := range p.waiting(set, []*patchLine{l}, 0)[l] {
				on = append(on, d.ID+"="+d.Name)
			}
			sort.Strings(on)
			fmt.Fprintf(&b, " %d: %s", l.Needed, strings.Join(on, " "))
			b.WriteString("\n")
		}
		return b.String() + fmt.Sprint(set.Classes)
	}
	if kept, fresh := patches(p.patches()), patches(patchesIn(p.Devices(), p.each)); kept != fresh {
		t.Fatalf("after %s the pending updates that are kept are\n%s\nand they are\n%s", after, kept, fresh)
	}
	keptRows, keptTotals := p.vulns()
	freshRows, freshTotals := vulnsIn(p.Devices(), p.each)
	if kept, fresh := fmt.Sprintf("%+v %+v", keptRows, keptTotals), fmt.Sprintf("%+v %+v", freshRows, freshTotals); kept != fresh {
		t.Fatalf("after %s the vulnerabilities that are kept are\n%s\nand they are\n%s", after, kept, fresh)
	}
}

func TestKeptRollupsFollowEveryChange(t *testing.T) {
	p, ids, secrets := keptPortal(t)
	report := func(n int, r *model.Report) {
		t.Helper()
		if err := p.Accept(ids[n], secrets[n], r); err != nil {
			t.Fatal(err)
		}
	}
	with := func(name string, updates ...model.Update) *model.Report {
		return &model.Report{Hostname: name, OS: "linux", Arch: "amd64", Providers: []string{"apt"}, Updates: updates}
	}
	ssl := model.Update{Provider: "apt", Name: "openssl", Current: "3.0.1", Target: "3.0.2", Security: true, CVEs: []string{"CVE-2026-0001", "CVE-2026-0002"}, Severity: "important"}
	kernel := model.Update{Provider: "apt", Name: "linux-image-generic", Current: "6.8.0-1", Target: "6.8.0-2"}
	rollupsAreFresh(t, p, "the first reports")
	if n := len(p.patches().Lines); n != 0 {
		t.Fatalf("with nothing pending, %d updates are kept", n)
	}

	report(0, with("web-1", ssl, kernel))
	rollupsAreFresh(t, p, "a report with updates")
	if set := p.patches(); len(set.Lines) != 2 || set.Lines[0].Name != "openssl" || set.Lines[0].Needed != 1 {
		t.Fatalf("after one device reported two updates, %d are kept", len(set.Lines))
	}
	if rows, totals := p.vulns(); len(rows) != 2 || totals.Devices != 1 {
		t.Fatalf("after a report naming two vulnerabilities, %d are kept on %d devices", len(rows), totals.Devices)
	}
	report(1, with("web-2", ssl))
	rollupsAreFresh(t, p, "a second device's report")
	if set := p.patches(); set.Lines[0].Needed != 2 {
		t.Fatalf("an update two devices need is kept as needed by %d", set.Lines[0].Needed)
	}

	// While nothing changes, what is kept is given out again and not made
	// again; a device asking for work changes nothing that is in it.
	before := p.patches()
	if _, err := p.Poll(ids[0], secrets[0], model.Caps{Root: true, Scripts: true}); err != nil {
		t.Fatal(err)
	}
	if p.patches() != before {
		t.Fatal("a device asking for work made the pending updates be worked out again")
	}
	rollupsAreFresh(t, p, "a device asking for work")

	// The same report again is still a report: nothing may be assumed.
	report(1, with("web-2", ssl))
	rollupsAreFresh(t, p, "the same report again")
	// An update goes in, a device is renamed, a device's access ends.
	report(0, with("web-1", kernel))
	rollupsAreFresh(t, p, "an update having been installed")
	if rows, _ := p.vulns(); len(rows) != 2 || len(rows[0].Devices) != 1 {
		t.Fatalf("after one of two devices installed the fix, the vulnerability is kept as waiting on %d", len(rows[0].Devices))
	}
	report(1, with("web-9", ssl))
	rollupsAreFresh(t, p, "a device's new name")
	if set := p.patches(); p.waiting(set, set.Lines[:1], 0)[set.Lines[0]][0].Name != "web-9" {
		t.Fatalf("a renamed device is kept under the name %s", p.waiting(set, set.Lines[:1], 0)[set.Lines[0]][0].Name)
	}
	if err := p.Revoke("test", ids[1]); err != nil {
		t.Fatal(err)
	}
	rollupsAreFresh(t, p, "a device's access ending")
	if rows, _ := p.vulns(); len(rows) != 0 {
		t.Fatalf("after the only device waiting for a fix had its access ended, %d vulnerabilities are kept", len(rows))
	}

	// A device another one looks after.
	report(0, &model.Report{Hostname: "web-1", OS: "linux", Arch: "amd64", Providers: []string{"apt"}, Updates: []model.Update{kernel},
		Targets: []model.TargetReport{{Name: "switch-1", Report: model.Report{OS: "linux", Arch: "arm64", Providers: []string{"opkg"},
			Updates: []model.Update{{Provider: "opkg", Name: "dropbear", Current: "2024.85", Target: "2024.86", Security: true, CVEs: []string{"CVE-2026-0003"}}}}}}})
	rollupsAreFresh(t, p, "a looked-after device's report")
	if rows, _ := p.vulns(); len(rows) != 1 || rows[0].Devices[0].Name != "switch-1" {
		t.Fatalf("a looked-after device's vulnerability is not kept: %+v", rows)
	}
	// A tag put on by hand is a change to a device as well.
	if err := p.SaveTag("test", Tag{Name: "ring-a"}); err != nil {
		t.Fatal(err)
	}
	if err := p.SetDeviceTags("test", ids[0], []string{"ring-a"}); err != nil {
		t.Fatal(err)
	}
	rollupsAreFresh(t, p, "a tag put on by hand")

	// Everything read back from the store.
	p.mu.Lock()
	k, err := p.store.load()
	if err != nil {
		p.mu.Unlock()
		t.Fatal(err)
	}
	p.take(k)
	p.mu.Unlock()
	rollupsAreFresh(t, p, "everything being read back")
}

// A change the store refuses is taken out of memory again. What was kept
// from the devices and tags must follow it back, and not go on showing the
// change that was never saved.
func TestKeptFollowsAChangeThatCouldNotBeSaved(t *testing.T) {
	p, st := brittlePortal(t)
	token, err := p.NewEnrollToken()
	if err != nil {
		t.Fatal(err)
	}
	id, secret, err := p.Enroll(token, "web-1")
	if err != nil {
		t.Fatal(err)
	}
	quiet := &model.Report{Hostname: "web-1", OS: "linux", Arch: "amd64", Providers: []string{"apt"}}
	if err := p.Accept(id, secret, quiet); err != nil {
		t.Fatal(err)
	}
	if err := p.SaveTag("test", Tag{Name: "ring-a"}); err != nil {
		t.Fatal(err)
	}
	before := tagsAreFresh(t, p, "the first report")[id]
	rollupsAreFresh(t, p, "the first report")

	for name, change := range map[string]func(){
		"a report with updates": func() {
			p.Accept(id, secret, &model.Report{Hostname: "web-9", OS: "linux", Arch: "amd64", Providers: []string{"apt"}, Updates: []model.Update{
				{Provider: "apt", Name: "openssl", Current: "3.0.1", Target: "3.0.2", Security: true, CVEs: []string{"CVE-2026-0001"}}}})
		},
		"a new tag with a rule": func() { p.SaveTag("test", Tag{Name: "web", Dynamic: true, Rule: Rule{Name: "web-*"}}) },
		"a tag's deletion":      func() { p.DeleteTag("test", "linux") },
		"a tag put on by hand":  func() { p.SetDeviceTags("test", id, []string{"ring-a"}) },
		"access ending":         func() { p.Revoke("test", id) },
	} {
		st.set(true)
		if p.saved(change) {
			t.Fatalf("%s was saved by a store that is away", name)
		}
		st.set(false)
		p.mu.Lock()
		p.down = "" // as the watcher of the store does once it answers again
		p.mu.Unlock()
		if after := tagsAreFresh(t, p, name+", not saved")[id]; after != before {
			t.Fatalf("after %s could not be saved, the device is shown with the tags [%s], and had [%s]", name, after, before)
		}
		rollupsAreFresh(t, p, name+", not saved")
		if n := len(p.patches().Lines); n != 0 {
			t.Fatalf("after %s could not be saved, %d pending updates are kept", name, n)
		}
	}
}

// A change that alters a tag and reads a device's tags before it is saved
// leaves that device with a list made from the changed tag. When the store
// then refuses the change the tag is put back, and the list must go with
// it, although the device itself was never touched.
func TestKeptTagsDoNotOutliveATagChangeThatCouldNotBeSaved(t *testing.T) {
	p, st := brittlePortal(t)
	token, err := p.NewEnrollToken()
	if err != nil {
		t.Fatal(err)
	}
	id, secret, err := p.Enroll(token, "web-1")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Accept(id, secret, &model.Report{Hostname: "web-1", OS: "linux", Arch: "amd64", Providers: []string{"apt"}}); err != nil {
		t.Fatal(err)
	}
	before := tagsAreFresh(t, p, "the first report")[id]
	st.set(true)
	during := ""
	if p.saved(func() {
		p.mu.Lock()
		defer p.done()
		tag := &Tag{Name: "web", Dynamic: true, Rule: Rule{Name: "web-*"}}
		p.tags[tag.Name] = tag
		p.put("tags", tag.Name, tag)
		during = strings.Join(p.tagged(p.devices[id]).Tags, " ")
	}) {
		t.Fatal("a tag was saved by a store that is away")
	}
	if !strings.Contains(" "+during+" ", " web ") {
		t.Fatalf("inside the change the device has the tags [%s], without the new one", during)
	}
	st.set(false)
	p.mu.Lock()
	p.down = "" // as the watcher of the store does once it answers again
	p.mu.Unlock()
	if after := tagsAreFresh(t, p, "a tag that could not be saved")[id]; after != before {
		t.Fatalf("after a tag could not be saved, the device is shown with the tags [%s], and had [%s]", after, before)
	}
}
