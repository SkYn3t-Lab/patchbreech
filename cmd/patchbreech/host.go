// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

func dockerSocket() string {
	if sock := strings.TrimPrefix(os.Getenv("DOCKER_HOST"), "unix://"); sock != "" {
		return sock
	}
	return "/var/run/docker.sock"
}

// untilStopped is the context a part that runs until it is stopped works
// under: ended by an interrupt, by a request to end, and by the service
// manager's order to stop.
func untilStopped() (context.Context, context.CancelFunc) {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	go func() {
		select {
		case <-serviceStop:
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
	if isJoined(ctx) {
		return runJoined(cmd, "", name, name, args)
	}
	var stdout, stderr bytes.Buffer
	// Both streams are also kept together, as they arrive, for the case that
	// the command fails: see install_words.go. Each comes through a pipe of
	// its own, so what the two wrote at nearly the same moment can arrive
	// in the other order; a command whose order matters, an install, is
	// run joined, above.
	var end printedEnd
	cmd.Stdout, cmd.Stderr = io.MultiWriter(&stdout, &end), io.MultiWriter(&stderr, &end)
	start := time.Now()
	err := cmd.Run()
	logCommand("", name, args, start, err, stderr.String())
	if err != nil {
		how := fmt.Sprintf("%s: %v", name, err)
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return stdout.String(), end.String(), &ranError{fmt.Errorf("%s: %w: %s", name, err, text.FirstLine(msg)), how, end.String()}
		}
		return stdout.String(), end.String(), &ranError{fmt.Errorf("%s: %w", name, err), how, end.String()}
	}
	return stdout.String(), end.String(), nil
}

// powershell runs a script with Windows PowerShell, giving it any arguments,
// and returns its output.
func powershell(ctx context.Context, x Executor, script string, args ...string) (string, error) {
	f, err := os.CreateTemp("", "patchbreech-*.ps1")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	f.WriteString(script)
	f.Close()
	return x.Run(ctx, "powershell", append([]string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", f.Name()}, args...)...)
}
