// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// TestFinishTwice proves that a result an agent sends again, because it had
// no answer the first time, is accepted once and acknowledged twice.
func TestFinishTwice(t *testing.T) {
	p, err := OpenPortal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	token, _ := p.NewEnrollToken()
	id, secret, err := p.Enroll(token, "web-01")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.SaveJob("ann", &Job{Title: "Check", Devices: []string{id}, When: "now", Reboot: "never", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	tasks, err := p.Poll(id, secret, model.Caps{})
	if err != nil || len(tasks) != 1 {
		t.Fatalf("the run was not handed out: %v", err)
	}
	result := []model.StepResult{{Kind: "scan", Name: "Check for updates", Status: "ok"}}
	if err := p.Finish(id, secret, tasks[0].ID, "done", result); err != nil {
		t.Fatal(err)
	}
	events := len(p.events)
	if err := p.Finish(id, secret, tasks[0].ID, "done", result); err != nil {
		t.Errorf("the same result sent again: %v", err)
	}
	if len(p.events) != events {
		t.Error("the same result sent again was recorded again")
	}
	if err := p.Finish(id, secret, tasks[0].ID, "failed", result); err == nil {
		t.Error("another result for a run that is finished was accepted")
	}
	if err := p.Finish(id, "wrong", tasks[0].ID, "done", result); err == nil {
		t.Error("a result sent again with the wrong secret was accepted")
	}
}
