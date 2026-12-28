// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build windows

package guests

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// Which virtual machines run, on a real Windows machine, by the system
// account. It only looks, and runs when PATCHBREECH_TEST_GUESTS is set.
func TestLiveGuestsThatRun(t *testing.T) {
	if os.Getenv("PATCHBREECH_TEST_GUESTS") == "" {
		t.Skip("PATCHBREECH_TEST_GUESTS is not set")
	}
	if !updates.RunsAsSystem() {
		t.Fatal("this test has to run as the system account")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	start := time.Now()
	all, err := Local().running(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range all {
		t.Logf("%s %q %s of %s", g.Kind, g.Name, g.ID, g.Owner)
	}
	t.Logf("%d run, read in %.1f s", len(all), time.Since(start).Seconds())
}
