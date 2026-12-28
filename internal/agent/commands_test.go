// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package agent

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

type ran struct {
	fail  string
	lines []string
}

func (r *ran) Run(_ context.Context, name string, _ ...string) (string, error) {
	r.lines = append(r.lines, name)
	if name == r.fail {
		return "", errors.New("exit status 1")
	}
	return "", nil
}

func TestTheMachinesOwnCommands(t *testing.T) {
	c := ownCommands{before: "/b", after: "/a"}
	for _, k := range []struct {
		fail, state string
		want        []string
	}{
		{"", "done", []string{"/b", "job", "/a"}},
		{"/b", "failed", []string{"/b", "/a"}},
		{"/a", "failed", []string{"/b", "job", "/a"}},
	} {
		x := &ran{fail: k.fail}
		state, _ := c.around(context.Background(), x, model.Task{}, func() (string, []model.StepResult) {
			x.lines = append(x.lines, "job")
			return "done", nil
		})
		if state != k.state || !slices.Equal(x.lines, k.want) {
			t.Errorf("%q: %s %v", k.fail, state, x.lines)
		}
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if (ownCommands{before: self}).fits(true) != nil || (ownCommands{before: self}).fits(false) == nil || (ownCommands{after: "tidy"}).fits(true) == nil {
		t.Error("what may be given is not told apart")
	}
}
