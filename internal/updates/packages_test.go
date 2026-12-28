// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// A report that names one update twice is taken in with it once: the
// higher version where the kind's versions can be ordered, the one listed
// last where they cannot, in the place of the first. One line of the log
// names the device and the update.
func TestAReportHoldsAnUpdateOnce(t *testing.T) {
	defer logs.Reset()
	dir := filepath.Join(t.TempDir(), "logs")
	if err := logs.Setup("portal", "warn", dir, 90); err != nil {
		t.Fatal(err)
	}
	got := OnceEach("web-01", []model.Update{
		{Provider: "apt", Name: "kernel", Target: "6.8.0-45.45"},
		{Provider: "apt", Name: "curl", Target: "8.5.0-2"},
		{Provider: "apt", Name: "kernel", Target: "6.8.0-110.110"}, // higher, though it sorts lower as text
		{Provider: "apt", Name: "kernel", Target: "6.8.0-60.63"},
		{Provider: "dnf", Name: "kernel", Target: "5.14.0-503.el9"}, // another kind: another update
		{Provider: "snap", Name: "core22", Target: "b"},
		{Provider: "snap", Name: "core22", Target: "a"}, // no ordering: the last listed
	})
	want := []model.Update{
		{Provider: "apt", Name: "kernel", Target: "6.8.0-110.110"},
		{Provider: "apt", Name: "curl", Target: "8.5.0-2"},
		{Provider: "dnf", Name: "kernel", Target: "5.14.0-503.el9"},
		{Provider: "snap", Name: "core22", Target: "a"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("a report with updates named twice is kept as\n%+v, want\n%+v", got, want)
	}
	said := ""
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		b, _ := os.ReadFile(filepath.Join(dir, f.Name()))
		said += string(b)
	}
	if strings.Count(said, "named an update more than once") != 1 || !strings.Contains(said, "web-01") || !strings.Contains(said, "apt kernel") || !strings.Contains(said, "snap core22") {
		t.Errorf("the log of a report with updates named twice: %q", said)
	}
	if same := OnceEach("web-01", want); !reflect.DeepEqual(same, want) {
		t.Errorf("a report with each update once is changed: %+v", same)
	}
}
