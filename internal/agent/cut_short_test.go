// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// Work an agent had been handed and had not finished when it stopped
// becomes results at its next start: the job under way was interrupted,
// one after it was not begun, and one there is already a result for is
// left as it is.
func TestWorkCutShortBecomesResults(t *testing.T) {
	defer logs.Reset()
	state := filepath.Join(t.TempDir(), "agent.json")
	now := time.Now().Round(time.Second)
	if got := cutShort(state, nil, now); got != nil {
		t.Fatalf("with no note of work there are %d results", len(got))
	}
	said := func(k keptResult) string {
		steps := k.Body["results"].([]model.StepResult)
		return k.Body["state"].(string) + ": " + steps[0].Name + ": " + steps[0].Output
	}

	keepTaken(state, []takenTask{{"t1", "First"}, {"t2", "Second"}})
	if info, err := os.Stat(takenFile(state)); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("the note of the work: %v, %v", info, err)
	}
	got := cutShort(state, nil, now)
	if len(got) != 2 || got[0].Body["id"] != "t1" || got[1].Body["id"] != "t2" || got[0].Title != "First" || !got[0].Since.Equal(now) {
		t.Fatalf("two jobs cut short gave %+v", got)
	}
	if s := said(got[0]); !strings.HasPrefix(s, "failed: Interrupted: The agent stopped while it was doing this job") {
		t.Errorf("of the job under way: %s", s)
	}
	if s := said(got[1]); !strings.HasPrefix(s, "failed: Not begun: The agent stopped before it began this job") {
		t.Errorf("of the job after it: %s", s)
	}
	if _, err := os.Stat(takenFile(state)); !os.IsNotExist(err) {
		t.Errorf("the note of the work is still there: %v", err)
	}
	if back := keptResults(state); len(back) != 2 {
		t.Errorf("%d results were kept for the next start, want 2", len(back))
	}

	// The agent stopped after it wrote the first job's result down and
	// before it struck the job out.
	keepTaken(state, []takenTask{{"t1", "First"}, {"t2", "Second"}})
	done := keptResult{Title: "First", Body: map[string]any{"id": "t1", "state": "done"}, Since: now}
	got = cutShort(state, []keptResult{done}, now)
	if len(got) != 2 || got[0].Body["state"] != "done" || got[1].Body["id"] != "t2" {
		t.Fatalf("with a result already there: %+v", got)
	}
	if s := said(got[1]); !strings.HasPrefix(s, "failed: Not begun") {
		t.Errorf("of the job that had not begun: %s", s)
	}
}
