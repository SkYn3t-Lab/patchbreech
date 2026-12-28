// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"os"
	"strings"
	"testing"
)

// saysRunner is a machine whose winget answers every question the same way.
type saysRunner struct {
	out string
	err error
}

func (s saysRunner) Run(_ context.Context, _ string, args ...string) (string, error) {
	return s.out, s.err
}

func recorded(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// What winget 1.29.380 printed on two Windows 11 machines on 2026-12-23,
// each time ending with status 0. On the first it could not use its own
// source and then said that nothing has an update: nobody knows whether
// anything has. The second is a whole answer.
func TestWingetSourceThatFailedIsNotAnEmptyList(t *testing.T) {
	failed, whole := recorded(t, "winget-source-failed.txt"), recorded(t, "winget-upgrade-1.29.txt")
	none := "No installed package found matching input criteria.\r\n"
	for _, c := range []struct {
		name, out string
		err       error
		found     int
		says      string
	}{
		{"its own source failed, status 0", failed, nil, 0, "results will not be included: winget"},
		{"its own source failed, with an error status", failed, errors.New("exit status 0x8a150014"), 0, "results will not be included: winget"},
		{"one source failed and the other answered", "Failed when searching source; results will not be included: msstore\r\n" + whole, nil, 7, "results will not be included: msstore"},
		{"its copy of a source is an old one", "Failed in attempting to update the source: winget\r\n" + whole, nil, 7, "Failed in attempting to update the source: winget"},
		{"a spinner before the words", "  - \r   \\ \rFailed when searching source; results will not be included: winget\r\n" + none, nil, 0, "results will not be included: winget"},
		{"a whole answer", whole, nil, 7, ""},
		{"nothing pending", none, nil, 0, ""},
		{"nothing pending, with an error status", none, errors.New("exit status 0x8a150014"), 0, ""},
		{"nothing pending, in the other words", "No available upgrade found.\r\n", nil, 0, ""},
		{"another language", "Es wurde kein installiertes Paket gefunden, das den Eingabekriterien entspricht.\r\n", nil, 0, "neither a list of updates nor word that there are none"},
		{"no answer at all", "", nil, 0, "neither a list of updates nor word that there are none"},
		{"winget itself failed", "", errors.New("exit status 5"), 0, "exit status 5"},
	} {
		got, err := WingetProvider{saysRunner{c.out, c.err}, ""}.Scan(context.Background())
		if len(got) != c.found {
			t.Errorf("%s: %d updates, want %d", c.name, len(got), c.found)
		}
		if c.says == "" && err != nil || c.says != "" && (err == nil || !strings.Contains(err.Error(), c.says)) {
			t.Errorf("%s: the scan says %v, want words with %q", c.name, err, c.says)
		}
	}
}

// halfChecked is a kind of update whose scan finds what it is given and
// cannot say that this is everything.
type halfChecked struct {
	found []model.Update
	err   error
}

func (halfChecked) Name() string { return "winget" }

func (halfChecked) Present(context.Context) bool { return true }

func (h halfChecked) Scan(context.Context) ([]model.Update, error) { return h.found, h.err }

// A job that could not check what it was to install has not done what it
// was made for, even when nothing it tried failed.
func TestAJobThatCouldNotCheckDoesNotEndAsDone(t *testing.T) {
	job := model.Task{Steps: []model.Step{{Kind: "apply", Name: "Install", Select: &model.Selection{Mode: "all"}}}}
	state, results := RunTask(context.Background(), job, model.Caps{Root: true}, Host{List: []Provider{halfChecked{err: errors.New("no source answered")}}})
	if state != "failed" || !strings.Contains(results[0].Output, "winget could not be checked before installing") || !strings.Contains(results[0].Output, "no source answered") {
		t.Errorf("the job ended as %s and says %q", state, results[0].Output)
	}
	if state, _ := RunTask(context.Background(), job, model.Caps{Root: true}, Host{List: []Provider{halfChecked{}}}); state != "done" {
		t.Errorf("with everything checked and nothing pending the job ended as %s", state)
	}
}
