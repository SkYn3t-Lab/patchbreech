// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

// Package hostos runs commands on the machine this program is on, takes
// secrets from files and keeps the heartbeat a health check reads.
package hostos

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

func DockerSocket() string {
	if sock := strings.TrimPrefix(os.Getenv("DOCKER_HOST"), "unix://"); sock != "" {
		return sock
	}
	return "/var/run/docker.sock"
}

// UntilStopped is the context a part that runs until it is stopped works
// under: ended by an interrupt, by a request to end, and by the service
// manager's order to stop.
func UntilStopped() (context.Context, context.CancelFunc) {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	go func() {
		select {
		case <-ServiceStop:
			stop()
		case <-ctx.Done():
		}
	}()
	return ctx, stop
}

// Executor runs a command on the target a provider is working on. Because
// providers reach their target only through it, the same provider works on
// the local machine and on a device reached some other way.
type Executor interface {
	Run(ctx context.Context, name string, args ...string) (string, error)
}

// Local runs commands on this machine, in the C locale so that output can
// be parsed whatever language the machine is set to.
type Local struct{}

func (l Local) Run(ctx context.Context, name string, args ...string) (string, error) {
	out, _, err := l.RunPrinted(ctx, name, args...)
	return out, err
}

// RunPrinted is Run that also hands back the end of what the command
// printed on both streams when it worked.
func (Local) RunPrinted(ctx context.Context, name string, args ...string) (string, string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C", "DEBIAN_FRONTEND=noninteractive", "NEEDRESTART_MODE=a")
	if IsJoined(ctx) {
		return RunJoined(cmd, "", name, name, args)
	}
	var stdout, stderr bytes.Buffer
	// Both streams are also kept together, as they arrive, for the case that
	// the command fails: see internal/updates/install_words.go. Each comes through a pipe of
	// its own, so what the two wrote at nearly the same moment can arrive
	// in the other order; a command whose order matters, an install, is
	// run joined, above.
	var end PrintedEnd
	cmd.Stdout, cmd.Stderr = io.MultiWriter(&stdout, &end), io.MultiWriter(&stderr, &end)
	start := time.Now()
	err := cmd.Run()
	LogCommand("", name, args, start, err, stderr.String())
	if err != nil {
		how := fmt.Sprintf("%s: %v", name, err)
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return stdout.String(), end.String(), &RanError{fmt.Errorf("%s: %w: %s", name, err, text.FirstLine(msg)), how, end.String()}
		}
		return stdout.String(), end.String(), &RanError{fmt.Errorf("%s: %w", name, err), how, end.String()}
	}
	return stdout.String(), end.String(), nil
}

// Powershell runs a script with Windows PowerShell, giving it any arguments,
// and returns its output.
func Powershell(ctx context.Context, x Executor, script string, args ...string) (string, error) {
	f, err := os.CreateTemp("", "patchbreech-*.ps1")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	f.WriteString(script)
	f.Close()
	return x.Run(ctx, "powershell", append([]string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", f.Name()}, args...)...)
}

// PrintedEnd keeps the end of what a command prints. Both of its streams
// write into it, so the lines stand in the order they arrived.
type PrintedEnd struct {
	mu sync.Mutex
	b  []byte
}

func (p *PrintedEnd) Write(q []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.b = append(p.b, q...)
	if len(p.b) > 2*PrintedMost {
		p.b = append(p.b[:0], p.b[len(p.b)-PrintedMost:]...)
	}
	return len(q), nil
}

func (p *PrintedEnd) String() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.b) > PrintedMost {
		return string(p.b[len(p.b)-PrintedMost:])
	}
	return string(p.b)
}

func IsJoined(ctx context.Context) bool {
	is, _ := ctx.Value(JoinedKey{}).(bool)
	return is
}

// RanError is a command that failed. It reads as such an error always did,
// the command, how it ended and the first line of its standard error, so
// that nothing that looks at those words or at the exit status changes;
// and it carries the end of what the command printed.
type RanError struct {
	Err error
	// how is the command and how it ended, without what it printed.
	How string
	// printed is the end of both streams, as they were written.
	Printed string
}

func (e *RanError) Error() string { return e.Err.Error() }

func (e *RanError) Unwrap() error { return e.Err }

// ServiceStop is closed when the machine's service manager tells the
// program to stop, where that is an order and not a signal (Windows).
var ServiceStop = make(chan struct{})

// RunJoined runs a prepared command with both of its outputs on one pipe:
// given one writer for both, the command is started with one pipe for
// both, and what it prints arrives in the order it was written. called is
// how the command is named in its error, which has no first line of
// standard error, there being no standard error apart. What it hands back
// as the command's output is everything it printed.
func RunJoined(cmd *exec.Cmd, device, called, name string, args []string) (string, string, error) {
	var both together
	cmd.Stdout, cmd.Stderr = &both, &both
	start := time.Now()
	err := cmd.Run()
	LogCommand(device, name, args, start, err, both.end.String())
	if err != nil {
		return both.all.String(), both.end.String(), &RanError{fmt.Errorf("%s: %w", called, err), fmt.Sprintf("%s: %v", called, err), both.end.String()}
	}
	return both.all.String(), both.end.String(), nil
}

// LogCommand records one command a kind of update ran, on this machine or
// on a device reached over SSH. Every command is kept at the debug level,
// with how long it took; one that failed also says what it printed.
func LogCommand(device, name string, args []string, start time.Time, err error, stderr string) {
	line := name + " " + strings.Join(args, " ")
	if len(line) > 300 {
		line = line[:300] + "..."
	}
	kv := []any{"command", line, "took", logs.Took(start)}
	if device != "" {
		kv = append(kv, "device", device)
	}
	if err == nil {
		logs.Logf("debug", "Ran a command", kv...)
		return
	}
	tail := strings.TrimSpace(stderr)
	if len(tail) > 500 {
		tail = tail[len(tail)-500:]
	}
	logs.Logf("debug", "A command failed", append(kv, "error", err.Error(), "printed", tail)...)
}

// PrintedMost is how much of the end of a command's output is kept.
const PrintedMost = 8 << 10

type JoinedKey struct{}

// together takes both outputs of a command, whole and by their end.
type together struct {
	all bytes.Buffer
	end PrintedEnd
}

func (t *together) Write(p []byte) (int, error) {
	t.all.Write(p)
	return t.end.Write(p)
}
