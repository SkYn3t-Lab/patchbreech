// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package agent

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// commandMost is how long one of the machine's own commands may run.
const commandMost = time.Hour

// ownCommands are a program to run before everything else a job does on
// this machine and one to run after it, each a file, run with no shell and
// no arguments.
type ownCommands struct{ before, after string }

// fits says what is wrong with them.
func (c ownCommands) fits(allowed bool) error {
	for _, p := range []string{c.before, c.after} {
		switch {
		case p == "":
		case !allowed:
			return errors.New("--run-before and --run-after need --allow-scripts")
		case !filepath.IsAbs(p):
			return fmt.Errorf("%s is not a full path: --run-before and --run-after each take the full path of a program", p)
		default:
			if _, err := exec.LookPath(p); err != nil {
				return fmt.Errorf("%s cannot be run: %w", p, err)
			}
		}
	}
	return nil
}

func ownStep(ctx context.Context, x hostos.Executor, name, path string) model.StepResult {
	r := model.StepResult{Kind: "script", Name: name, Status: "ok"}
	limited, stop := context.WithTimeout(ctx, commandMost)
	defer stop()
	out, err := x.Run(limited, path)
	r.Output = text.Clip(out, 3000)
	if err != nil {
		r.Status, r.Output = "failed", text.Clip(path+" failed: "+err.Error()+"\n"+out, 3000)
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			r.Exit = exit.ExitCode()
		}
	}
	return r
}

// around runs a piece of work between the machine's own two commands. A
// command before that fails stops the work; the command after runs either
// way, so that what the first one stopped is started again.
func (c ownCommands) around(ctx context.Context, x hostos.Executor, t model.Task, run func() (string, []model.StepResult)) (string, []model.StepResult) {
	// Work that is too late to start runs nothing at all.
	if !t.NotAfter.IsZero() && time.Now().After(t.NotAfter) {
		return run()
	}
	var results []model.StepResult
	state := "done"
	if c.before != "" {
		r := ownStep(ctx, x, "Command before the job", c.before)
		results = append(results, r)
		if r.Status != "ok" {
			state = "failed"
		}
	}
	if state == "done" {
		s, did := run()
		state, results = s, append(results, did...)
	}
	if c.after != "" {
		r := ownStep(ctx, x, "Command after the job", c.after)
		results = append(results, r)
		if r.Status != "ok" && state == "done" {
			state = "failed"
		}
	}
	return state, results
}
