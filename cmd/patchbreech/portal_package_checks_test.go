// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// checkSite is a site with a device that has a package, and two scripts.
func checkSite(t *testing.T) (s *site, d *holdDevice, script, repair string) {
	t.Helper()
	s = newSite(t)
	d = newHoldDevice(t, s, "web-a")
	siemReport(t, d, "web-a", "", softwareAt("1.7.1"))
	var err error
	if script, err = s.p.SaveScript("ann", "", "limits hold", "sh", "grep -q max /tmp/limit"); err != nil {
		t.Fatal(err)
	}
	if repair, err = s.p.SaveScript("ann", "", "put it back", "sh", "echo max > /tmp/limit"); err != nil {
		t.Fatal(err)
	}
	return s, d, script, repair
}

func softwareAt(version string) string {
	return `,"software":[{"kind":"apt","name":"containerd.io","version":"` + version + `"},{"kind":"apt","name":"curl","version":"8"}]`
}

func (d *holdDevice) check(t *testing.T) (CheckState, bool) {
	t.Helper()
	for _, one := range d.s.p.Devices() {
		if one.ID == d.id {
			for _, c := range one.PackageChecks {
				return c, true
			}
		}
	}
	return CheckState{}, false
}

// takes hands the device its next work, which has to be a check, and says
// how that ended.
func (d *holdDevice) takes(t *testing.T, state string, result model.StepResult) {
	t.Helper()
	work, err := d.s.p.Poll(d.id, d.secret, model.Caps{Root: true, Scripts: true})
	if err != nil || len(work) != 1 || work[0].Steps[0].Kind != "check" {
		t.Fatalf("the device's work: %+v, %v", work, err)
	}
	if err := d.s.p.Finish(d.id, d.secret, work[0].ID, state, []model.StepResult{result}); err != nil {
		t.Fatal(err)
	}
}

func (d *holdDevice) idle(t *testing.T, when string) {
	t.Helper()
	if work, err := d.s.p.Poll(d.id, d.secret, model.Caps{Root: true, Scripts: true}); err != nil || len(work) != 0 {
		t.Fatalf("%s: the device has work: %+v, %v", when, work, err)
	}
}

func TestACheckRunsWhenItsPackageChanges(t *testing.T) {
	defer logs.Reset()
	s, d, script, repair := checkSite(t)
	other := newHoldDevice(t, s, "db-a")
	siemReport(t, other, "db-a", "", `,"software":[{"kind":"apt","name":"curl","version":"8"}]`)
	is := func(when, state, of string) {
		t.Helper()
		if c, ok := d.check(t); !ok || c.State != state || c.Of != of {
			t.Errorf("%s: %+v, want %s for %s", when, c, state, of)
		}
	}
	if err := s.p.SavePackageCheck("ann", PackageCheck{Name: "Swap limits", Package: "containerd*", Script: script, Repair: repair}); err != nil {
		t.Fatal(err)
	}
	is("made", checkWaits, "containerd.io 1.7.1")
	other.idle(t, "a device without the package")
	d.takes(t, "done", model.StepResult{Kind: "check", Status: "ok"})
	is("the first run", checkHolds, "containerd.io 1.7.1")

	siemReport(t, d, "web-a", "", softwareAt("1.7.1"))
	siemReport(t, d, "web-a", "", "") // a report without the list says nothing of it
	d.idle(t, "nothing changed")

	siemReport(t, d, "web-a", "", softwareAt("1.7.2"))
	is("the package changed", checkWaits, "containerd.io 1.7.2")
	siemReport(t, d, "web-a", "", softwareAt("1.7.3")) // and again before it was checked
	d.takes(t, "failed", model.StepResult{Kind: "check", Status: "failed", Exit: 1, Output: "no limit"})
	is("it does not hold", checkBroken, "containerd.io 1.7.3")
	d.idle(t, "the check for a version that is gone was withdrawn")

	admin := s.account("the-admin", "admin")
	for path, want := range map[string]string{"/devices/" + d.id: "does not hold", "/package-checks": "does not hold on 1", "/": "1 check does not hold"} {
		if _, page := admin.get(path); !strings.Contains(page, want) {
			t.Errorf("%s does not say %q", path, want)
		}
	}
	a := attentionOf(s.p.Devices(), nil, s.p.Cfg(), time.Now(), time.Now().Add(-time.Hour))
	if a.Checks != 1 || a.NewChecks != 1 || a.fresh() != 1 {
		t.Errorf("what needs attention: %+v", a)
	}
	if subject, text := attentionLetter(a, s.p.Cfg(), ""); !strings.Contains(subject, "1 device where a check does not hold") || !strings.Contains(text, "web-a: Swap limits") {
		t.Errorf("the mail: %s\n%s", subject, text)
	}

	c := s.p.PackageChecks[0]
	if err := s.p.runPackageCheck(c.ID); err != nil {
		t.Fatal(err)
	}
	d.takes(t, "done", model.StepResult{Kind: "check", Status: "ok", Output: model.CheckRepairedWords + "\nThe check said:"})
	is("asked for again", checkRepaired, "containerd.io 1.7.3")
	siemReport(t, d, "web-a", "", softwareAt("1.7.4"))
	d.takes(t, "failed", model.StepResult{Kind: "check", Status: "refused", Output: "not started with --allow-scripts"})
	is("scripts are not allowed", checkUnknown, "containerd.io 1.7.4")

	if name := s.p.checkUsing(repair); name != "Swap limits" {
		t.Errorf("the repair is used by %q", name)
	}
	if code, _ := admin.post("/scripts/"+script+"/delete", nil); code != 400 || s.p.scripts[script] == nil {
		t.Errorf("a script that a check runs was deleted: %d", code)
	}
	siemReport(t, d, "web-a", "", softwareAt("1.7.5"))
	if err := s.p.DeletePackageCheck("ann", c.ID); err != nil {
		t.Fatal(err)
	}
	if c, ok := d.check(t); ok {
		t.Errorf("after the check was deleted: %+v", c)
	}
	d.idle(t, "after the check was deleted")
}

func TestACheckIsForItsTagOrDevice(t *testing.T) {
	defer logs.Reset()
	s, d, script, _ := checkSite(t)
	other := newHoldDevice(t, s, "web-b")
	siemReport(t, other, "web-b", "", softwareAt("1.7.1"))
	if err := s.p.SaveTag("ann", Tag{Name: "site:web"}); err != nil {
		t.Fatal(err)
	}
	if err := s.p.SetDeviceTags("ann", d.id, []string{"site:web"}); err != nil {
		t.Fatal(err)
	}
	for want, c := range map[string]PackageCheck{
		"a name":            {Package: "x", Script: script},
		"Choose the script": {Name: "x", Package: "x"},
		"name of the pack":  {Name: "x", Script: script},
		"no tag called":     {Name: "x", Package: "x", Script: script, Tag: "nowhere"},
		"not both":          {Name: "x", Package: "x", Script: script, Tag: "site:web", Device: d.id},
		"no such device":    {Name: "x", Package: "x", Script: script, Device: "0011223344556677"},
		"for the repair":    {Name: "x", Package: "x", Script: script, Repair: "gone"},
	} {
		if err := s.p.SavePackageCheck("ann", c); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: %v, want %q", c, err, want)
		}
	}
	if err := s.p.SavePackageCheck("ann", PackageCheck{Name: "tagged", Package: "containerd.io", Script: script, Tag: "site:web"}); err != nil {
		t.Fatal(err)
	}
	other.idle(t, "a device without the tag")
	d.takes(t, "done", model.StepResult{Kind: "check", Status: "ok"})
	if err := s.p.SavePackageCheck("ann", PackageCheck{Name: "one device", Package: "containerd.io", Script: script, Device: other.id}); err != nil {
		t.Fatal(err)
	}
	d.idle(t, "a check for another device")
	other.takes(t, "done", model.StepResult{Kind: "check", Status: "ok"})
}

func TestACheckAndItsRepair(t *testing.T) {
	for _, c := range []struct {
		name, repair string
		ends         []int // of each script, in the order they run
		status       string
		says         string
	}{
		{"it holds", "fix", []int{0}, "ok", "said 0"},
		{"no repair", "", []int{3}, "failed", "said 0"},
		{"repaired", "fix", []int{3, 0, 0}, "ok", model.CheckRepairedWords},
		{"the repair fails and it holds", "fix", []int{3, 1, 0}, "ok", model.CheckRepairedWords},
		{"the repair does not help", "fix", []int{3, 0, 4}, "failed", "did not change that"},
	} {
		var ran []string
		status, _, out := runPackageCheckStep(context.Background(), model.Step{Kind: "check", Body: "look", Repair: c.repair}, func(_ context.Context, _, body string) (int, string) {
			n := len(ran)
			ran = append(ran, body)
			return c.ends[n], "said " + string(rune('0'+n))
		})
		if status != c.status || !strings.HasPrefix(out, c.says) && !strings.Contains(out, c.says) || len(ran) != len(c.ends) {
			t.Errorf("%s: %s, %q after %v", c.name, status, out, ran)
		}
	}
}

func TestThePackageChecksPage(t *testing.T) {
	defer logs.Reset()
	s, d, script, repair := checkSite(t)
	admin, viewer := s.account("the-admin", "admin"), s.account("the-viewer", "viewer")
	if code, page := admin.post("/package-checks", url.Values{"name": {"Swap <b>"}, "package": {"containerd.io"}}); code != 400 || !strings.Contains(page, "Choose the script") || !strings.Contains(page, "Swap &lt;b&gt;") {
		t.Errorf("without a script: %d, or what was typed is gone", code)
	}
	admin.post("/package-checks", url.Values{"name": {"Swap <b>"}, "package": {"containerd.io"}, "script": {script}, "repair": {repair}})
	_, page := viewer.get("/package-checks")
	for _, want := range []string{"Swap &lt;b&gt;", "limits hold, repaired by put it back", "waiting for 1"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page does not say %q", want)
		}
	}
	if strings.Contains(page, `method="post" action="/package-checks`) {
		t.Error("a viewer is offered what they may not do")
	}
	id := s.p.PackageChecks[0].ID
	for _, path := range []string{"/package-checks", "/package-checks/" + id + "/run", "/package-checks/" + id + "/delete"} {
		if code, _ := viewer.post(path, url.Values{"name": {"x"}}); code != 403 {
			t.Errorf("a viewer posts to %s: %d", path, code)
		}
	}
	d.takes(t, "done", model.StepResult{Kind: "check", Status: "ok"})
	admin.post("/package-checks/"+id+"/run", nil)
	d.takes(t, "done", model.StepResult{Kind: "check", Status: "ok"})
	admin.post("/package-checks/"+id+"/delete", nil)
	if len(s.p.PackageChecks) != 0 {
		t.Error("the check is still there")
	}
}
