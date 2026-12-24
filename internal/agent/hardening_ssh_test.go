// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package agent

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hardening"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// The checks on a real device reached over SSH, the way an agent reaches a
// device that cannot run one. It needs a machine to sign in to, so it runs
// only when told which:
//
//	PATCHBREECH_TEST_SSH=admin@192.0.2.10 PATCHBREECH_TEST_SSH_KEY=~/.ssh/key \
//	  go test ./cmd/patchbreech -run TestComplianceOverSSH -v
//
// The login must be root or allowed `sudo -n`. Nothing on the device is
// changed. With -v it prints each check's status, to compare with what a
// scan run on the device itself reports.
func TestComplianceOverSSH(t *testing.T) {
	login := os.Getenv("PATCHBREECH_TEST_SSH")
	if login == "" {
		t.Skip("set PATCHBREECH_TEST_SSH to a login such as admin@192.0.2.10 to run this")
	}
	defer logs.Reset()
	defer func(off, quiet bool) { hardening.Off, logs.Quiet = off, quiet }(hardening.Off, logs.Quiet)
	hardening.Off, logs.Quiet = false, true
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	x := SSH{Target{Name: "device", SSH: login, Key: os.Getenv("PATCHBREECH_TEST_SSH_KEY"), Sudo: os.Getenv("PATCHBREECH_TEST_SSH_SUDO") != "no"}}
	c := hardening.Check(ctx, x, false)
	if c == nil {
		t.Fatal("the device gave no results: it could not be reached, or it is neither Linux nor FreeBSD")
	}
	checks := hardening.Checks
	if c.Catalog == hardening.BSDCatalog {
		checks = hardening.BSDChecks
	}
	t.Logf("the device was given the set %s", c.Catalog)
	if len(c.Results) != len(checks) {
		t.Fatalf("%d results for %d checks", len(c.Results), len(checks))
	}
	n := c.Tally()
	if n[model.CompliancePassed] == 0 || n[model.ComplianceNotChecked] > len(checks)/2 {
		t.Errorf("too little could be checked over SSH: %v", n)
	}
	for _, r := range c.Results {
		t.Logf("%-14s %s", r.Status, r.ID)
		if r.Status == model.ComplianceNotChecked {
			t.Logf("               %s", r.Reason)
		}
	}
}
