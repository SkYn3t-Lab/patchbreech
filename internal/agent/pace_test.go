// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package agent

import (
	"errors"
	"fmt"
	"github.com/SkYn3t-Lab/patchbreech/internal/cron"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
	"net/http"
	"testing"
	"time"
)

// Every wait an agent makes has a random part with known ends.
func TestAnAgentsWaitsHaveARandomPartWithKnownEnds(t *testing.T) {
	was := cron.Rand
	defer func() { cron.Rand = was }()
	for _, c := range []struct {
		rand                    float64
		hour, retry, first, ask time.Duration
	}{
		{0, 54 * time.Minute, 2 * time.Minute, 0, 30 * time.Second},
		{0.5, time.Hour, 3 * time.Minute, 30 * time.Second, 37500 * time.Millisecond},
		{1, 66 * time.Minute, 4 * time.Minute, time.Minute, 45 * time.Second},
	} {
		cron.Rand = func() float64 { return c.rand }
		if got := cron.Around(time.Hour, 0.1); got != c.hour {
			t.Errorf("an hour, give or take a tenth, with %v: %v, want %v", c.rand, got, c.hour)
		}
		if got := cron.HalfTo(4 * time.Minute); got != c.retry {
			t.Errorf("between half of four minutes and all of them, with %v: %v, want %v", c.rand, got, c.retry)
		}
		if got := firstScanAfter(time.Hour, false, false); got != c.first {
			t.Errorf("the first scan of an agent that was restarted, with %v: after %v, want %v", c.rand, got, c.first)
		}
		if got := askedToWait(fmt.Errorf("wrapped: %w", &updates.PortalNo{Status: 503, Msg: "later", Wait: 30 * time.Second})); got != c.ask {
			t.Errorf("told to come back in thirty seconds, with %v: %v, want %v", c.rand, got, c.ask)
		}
	}
	cron.Rand = func() float64 { return 0.999 }
	// A person is watching these two, and a short interval is not held up.
	if firstScanAfter(time.Hour, true, false) != 0 || firstScanAfter(time.Hour, false, true) != 0 {
		t.Error("a new enrollment or a single scan waits before its first scan")
	}
	if got := firstScanAfter(time.Minute, false, false); got >= time.Second {
		t.Errorf("an agent that scans every minute waits %v before its first", got)
	}
	if got := firstScanAfter(24*time.Hour, false, false); got > time.Minute {
		t.Errorf("an agent that scans daily waits %v before its first, more than a minute", got)
	}
	if cron.Around(0, 0.2) != 0 {
		t.Error("no wait at all became a wait")
	}
	// What the portal did not ask for is not waited for.
	if askedToWait(errors.New("no route to host")) != 0 || askedToWait(&updates.PortalNo{Status: 503, Msg: "busy", Wait: 0}) != 0 {
		t.Error("an error that names no wait was given one")
	}
	for header, want := range map[string]time.Duration{"": 0, "soon": 0, "0": 0, "-5": 0, "5": 5 * time.Second, "90": 90 * time.Second, "999999": time.Hour} {
		h := http.Header{}
		if header != "" {
			h.Set("Retry-After", header)
		}
		if got := retryAfter(h); got != want {
			t.Errorf("Retry-After %q is read as %v, want %v", header, got, want)
		}
	}
}
