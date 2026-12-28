// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package home

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func TestAnInstallationAtATimeOfOnesChoosing(t *testing.T) {
	p := computer()
	h, now := open(t, p, "2026-12-25 10:00")
	ctx := context.Background()
	h.Look(ctx)
	// Nothing installs by itself in this test but what is asked for here.
	plan := h.State().Schedule
	plan.Mode = "off"
	if err := h.SetSchedule(plan); err != nil {
		t.Fatal(err)
	}
	then := now.Add(3 * time.Hour)
	for name, wrong := range map[string]error{
		"a time that has passed":        h.SetOnce(now.Add(-time.Minute), []string{"winget|Notepad++"}),
		"a time more than a month away": h.SetOnce(now.Add(40*24*time.Hour), []string{"winget|Notepad++"}),
		"an update there is not":        h.SetOnce(then, []string{"winget|Nothing"}),
		"an update that is held back":   h.SetOnce(then, []string{"winget|Held"}),
		"no update at all":              h.SetOnce(then, nil),
	} {
		if wrong == nil {
			t.Errorf("%s was taken", name)
		}
	}
	if h.State().Once != nil {
		t.Fatal("a refused time was kept")
	}
	if err := h.SetOnce(then, []string{"winget|Notepad++", "winget|Nothing"}); err != nil {
		t.Fatal(err)
	}
	if o := h.State().Once; o == nil || !o.At.Equal(then) || len(o.Keys) != 1 || o.Keys[0] != "winget|Notepad++" {
		t.Fatalf("kept %+v", o)
	}
	h.Tick(ctx)
	if got := said(p); got != "" {
		t.Fatalf("installed before its time: %s", got)
	}
	*now = then.Add(time.Minute)
	h.Tick(ctx)
	if got := said(p); got != "Notepad++" {
		t.Errorf("at its time it installed %q, want Notepad++ alone", got)
	}
	if h.State().Once != nil {
		t.Error("the time was kept after it was taken")
	}
	if lines, _ := h.History(0, 1); len(lines) != 1 || lines[0].Why != "once" || lines[0].Status != "installed" {
		t.Errorf("the history says %+v", lines)
	}

	// A time taken back installs nothing, and a later one replaces an earlier.
	if err := h.SetOnce(now.Add(time.Hour), []string{"winget|7-Zip"}); err != nil {
		t.Fatal(err)
	}
	if err := h.SetOnce(now.Add(2*time.Hour), []string{"windows-update|Defender"}); err != nil {
		t.Fatal(err)
	}
	if o := h.State().Once; o == nil || o.Keys[0] != "windows-update|Defender" {
		t.Errorf("the second time did not replace the first: %+v", o)
	}
	if err := h.ClearOnce(); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(3 * time.Hour)
	h.Tick(ctx)
	if got := said(p); got != "Notepad++" {
		t.Errorf("a time taken back installed all the same: %s", got)
	}
}

func TestThePageSetsAndTakesBackATime(t *testing.T) {
	p, h, _, now := opened(t)
	in := letIn(t, p)
	when := now.Add(2 * time.Hour).UTC().Format(time.RFC3339)
	body := `{"at":"` + when + `","keys":["winget|Notepad++"]}`
	if w := ask(p, "POST", at+"/api/once", body, "Origin", at); w.Code != http.StatusForbidden {
		t.Errorf("without being let in: %d", w.Code)
	}
	if w := ask(p, "POST", at+"/api/once", body, "Origin", at, "Cookie", in); w.Code != http.StatusOK {
		t.Fatalf("setting a time: %d %s", w.Code, w.Body)
	}
	var s State
	json.Unmarshal(ask(p, "GET", at+"/api/state", "", "Cookie", in).Body.Bytes(), &s)
	if s.Once == nil || len(s.Once.Keys) != 1 {
		t.Fatalf("the page is told %+v", s.Once)
	}
	if w := ask(p, "POST", at+"/api/once", `{"at":"2020-01-01T00:00:00Z","keys":["winget|Notepad++"]}`, "Origin", at, "Cookie", in); w.Code != http.StatusConflict {
		t.Errorf("a time that has passed: %d", w.Code)
	}
	if w := ask(p, "POST", at+"/api/once", `{}`, "Origin", at, "Cookie", in); w.Code != http.StatusOK || h.State().Once != nil {
		t.Errorf("taking it back: %d, kept %+v", w.Code, h.State().Once)
	}
}
