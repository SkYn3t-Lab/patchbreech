// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// TestExecLive runs commands in a real container through a real engine. It
// runs only when told where they are, and is skipped everywhere else:
//
//	PATCHBREECH_LIVE_ENGINE     path of the engine's socket
//	PATCHBREECH_LIVE_CONTAINER  a running throwaway container that has a shell
//	PATCHBREECH_LIVE_BARE       a running throwaway container that has none
//	PATCHBREECH_LIVE_REMOVED    one with a shell, which this test removes
//	PATCHBREECH_LIVE_STOPPED    one with a shell, which this test stops
func TestExecLive(t *testing.T) {
	sock, name, bare := os.Getenv("PATCHBREECH_LIVE_ENGINE"), os.Getenv("PATCHBREECH_LIVE_CONTAINER"), os.Getenv("PATCHBREECH_LIVE_BARE")
	if sock == "" || name == "" {
		t.Skip("no engine and container were named")
	}
	ctx := context.Background()
	d, err := NewDocker(ctx, sock)
	if err != nil {
		t.Fatal(err)
	}
	const both = "echo out; echo err >&2; exit 3"

	res, err := d.Exec(ctx, name, ExecOptions{Limit: 20 * time.Second}, "sh", "-c", both)
	if err != nil || res.Stdout != "out\n" || res.Stderr != "err\n" || res.Exit != 3 {
		t.Errorf("without a terminal: %+v, %v", res, err)
	}
	res, err = d.Exec(ctx, name, ExecOptions{Limit: 20 * time.Second, TTY: true}, "sh", "-c", both)
	if err != nil || res.Stdout != "out\r\nerr\r\n" || res.Stderr != "" || res.Exit != 3 {
		t.Errorf("with a terminal: %+v, %v", res, err)
	}
	// Much output, to cross many frames.
	res, err = d.Exec(ctx, name, ExecOptions{Limit: 20 * time.Second}, "sh", "-c", "i=0; while [ $i -lt 20000 ]; do echo line-$i; i=$((i+1)); done; echo end >&2")
	if lines := strings.Count(res.Stdout, "\n"); err != nil || lines != 20000 || !strings.HasSuffix(res.Stdout, "line-19999\n") || res.Stderr != "end\n" {
		t.Errorf("20000 lines came back as %d, ending %q, with %q and %v", lines, text.Clip(res.Stdout[max(0, len(res.Stdout)-12):], 12), res.Stderr, err)
	}

	// A command that outlives its limit is stopped, children and all.
	procs := func() string {
		r, err := d.Exec(ctx, name, ExecOptions{Limit: 20 * time.Second}, "sh", "-c", `for p in /proc/[0-9]*; do tr '\000' ' ' < $p/cmdline 2>/dev/null; echo; done`)
		if err != nil {
			t.Fatal(err)
		}
		return r.Stdout
	}
	start := time.Now()
	_, err = d.Exec(ctx, name, ExecOptions{Limit: 2 * time.Second}, "sh", "-c", "sleep 301 & (sleep 302; true) & sleep 303; true")
	var late *errExecTimeout
	if !errors.As(err, &late) || late.Left {
		t.Errorf("a command that outlives its limit gave %v", err)
	}
	if took := time.Since(start); took > 12*time.Second {
		t.Errorf("a limit of 2s took %s", took)
	}
	if left := procs(); strings.Contains(left, "sleep 30") {
		t.Errorf("after the limit these are still running in the container:\n%s", left)
	} else {
		t.Logf("nothing of the stopped command is left; the container runs:\n%s", strings.TrimSpace(left))
	}

	// A program that is not there, in a container with a shell and in one without.
	_, err = d.Exec(ctx, name, ExecOptions{Limit: 20 * time.Second}, "no-such-program-here")
	if !noSuchCommand(err) {
		t.Errorf("a missing program gave %v", err)
	}
	t.Logf("a missing program: %v", err)
	if bare != "" {
		_, err = d.Exec(ctx, bare, ExecOptions{Limit: 20 * time.Second}, "sh", "-c", "true")
		if !noSuchCommand(err) {
			t.Errorf("a container with no shell gave %v", err)
		}
		t.Logf("no shell: %v", err)
	}

	// A container that goes away while a command runs in it.
	for _, gone := range []struct{ name, want string }{
		{os.Getenv("PATCHBREECH_LIVE_REMOVED"), "removed while it was being read"},
		{os.Getenv("PATCHBREECH_LIVE_STOPPED"), "stopped while it was being read"},
	} {
		if gone.name == "" {
			continue
		}
		c, err := d.Inspect(ctx, gone.name)
		if err != nil {
			t.Fatal(err)
		}
		went := make(chan error, 1)
		time.AfterFunc(time.Second, func() {
			if strings.HasPrefix(gone.want, "removed") {
				went <- d.Remove(ctx, c.ID, true)
			} else {
				went <- d.Stop(ctx, c.ID, 0)
			}
		})
		start := time.Now()
		x := containerExec{d, c.ID, ExecOptions{Limit: 20 * time.Second, User: insideUser}, ""}
		out, err := x.Run(ctx, "sh", "-c", "echo pkg; sleep 15; echo late")
		if werr := <-went; werr != nil {
			t.Errorf("%s could not be made to go away: %v", gone.name, werr)
		}
		if err == nil {
			t.Errorf("%s went away and the command in it gave no error; it printed %q", gone.name, out)
			continue
		}
		state, note := whyNotRead(ctx, d, c.ID, err)
		if state != model.InsideNotRead || !strings.Contains(note, gone.want) {
			t.Errorf("%s: %s, %q", gone.name, state, note)
		}
		t.Logf("%s after %s: %v -> %s: %s", gone.name, time.Since(start).Round(100*time.Millisecond), err, state, note)
	}
}
