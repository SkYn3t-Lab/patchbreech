// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package hostos

import (
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/environ"
)

// The heartbeat file is how "--health-check", run as a separate process by
// the container's health check, learns whether the scheduler is still alive:
// a process can sit there, up and silent, long after its timer has died.
var heartbeatPath = environ.Get("HEARTBEAT", filepath.Join(os.TempDir(), "patchbreech.heartbeat"))

// lastBeat is this process's own latest beat. The file can be another's: two
// updaters on one machine share its name.
var lastBeat atomic.Value

// Beat records the time, the state ("idle" or "running") and the next run.
func Beat(state string, next time.Time) {
	tmp := heartbeatPath + ".tmp"
	line := fmt.Sprintf("%d %s %d\n", time.Now().Unix(), state, next.Unix())
	lastBeat.Store(line)
	if os.WriteFile(tmp, []byte(line), 0o644) == nil {
		os.Rename(tmp, heartbeatPath)
	}
}

// HealthCheck reports whether a scheduler has shown signs of life lately:
// within 90 seconds while waiting, within 15 minutes while updating, and
// never with a run that should have started and did not.
func HealthCheck() error {
	b, err := os.ReadFile(heartbeatPath)
	if err != nil {
		return fmt.Errorf("no heartbeat: %w", err)
	}
	return judge(string(b))
}

// Alive is the same question asked by the process itself, such as when an HTTP
// request asks whether it is well. Before its first beat it is starting.
func Alive() error {
	line, ok := lastBeat.Load().(string)
	if !ok {
		return nil
	}
	return judge(line)
}

func judge(beat string) error {
	var at, next int64
	var state string
	if _, err := fmt.Sscanf(beat, "%d %s %d", &at, &state, &next); err != nil {
		return fmt.Errorf("unreadable heartbeat: %w", err)
	}
	now := time.Now().Unix()
	limit := int64(90)
	if state == "running" {
		limit = 900
	}
	if age := now - at; age > limit {
		return fmt.Errorf("the scheduler last showed life %ds ago while %s", age, state)
	}
	if state == "idle" && now-next > 90 {
		return fmt.Errorf("a run was due %ds ago and has not started", now-next)
	}
	return nil
}
