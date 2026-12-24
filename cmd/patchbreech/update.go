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
	"strings"
	"time"
)

// Update is one thing a scan found: something with a newer version, or
// something that cannot be kept current as it stands. It carries names and
// versions only, never settings.
type Update struct {
	Provider string `json:"provider"`
	Name     string `json:"name"`
	Current  string `json:"current,omitempty"`
	Target   string `json:"target,omitempty"`
	Security bool   `json:"security,omitempty"`
	// CVEs are the published vulnerabilities this update fixes, as its
	// publisher states them. Empty means not stated, never "none".
	CVEs []string `json:"cves,omitempty"`
	// Severity is the publisher's own rating of the worst of them: low,
	// moderate, important or critical, or nothing when it gives none.
	Severity string `json:"severity,omitempty"`
	// Restart is what the publisher's own record of this update says about
	// restarting: "never", "may" or "always", or "pending" when the update is
	// installed and waits for a restart, or signInPending when it was
	// accepted and is installed at a sign-in. Empty means the record says nothing,
	// never "no restart". Windows Update is the one publisher that states it.
	Restart string `json:"restart,omitempty"`
	// Blocked says why this will not be applied automatically, if it will not.
	Blocked string `json:"blocked,omitempty"`
	// Unfinished marks an entry that is no update at all: a package that is
	// on the machine and whose installation did not finish. It names no
	// version to move to, and Blocked says what state it is in and what to
	// do. A portal that does not know the mark shows it as an item held
	// back, which is the nearest thing it has.
	Unfinished bool `json:"unfinished,omitempty"`
}

// signInPending marks an update that is installed by itself when the person
// it is for signs in (people_held.go).
const signInPending = "sign-in"

// Provider is one kind of update: container images, apt packages, and so on.
type Provider interface {
	Name() string
	// Present reports whether the target has this kind of thing at all.
	Present(ctx context.Context) bool
	// Scan lists what is pending. It changes nothing.
	Scan(ctx context.Context) ([]Update, error)
}

// Simulator is a kind of update that can say, without changing anything,
// every package that installing some updates would install. A job that
// leaves some updates out uses it to keep them from coming in anyway as the
// dependencies of the ones it chose.
type Simulator interface {
	WouldInstall(ctx context.Context, updates []Update) ([]string, error)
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
			return stdout.String(), end.String(), &ranError{fmt.Errorf("%s: %w: %s", name, err, firstLine(msg)), how, end.String()}
		}
		return stdout.String(), end.String(), &ranError{fmt.Errorf("%s: %w", name, err), how, end.String()}
	}
	return stdout.String(), end.String(), nil
}

// together takes both outputs of a command, whole and by their end.
type together struct {
	all bytes.Buffer
	end printedEnd
}

func (t *together) Write(p []byte) (int, error) {
	t.all.Write(p)
	return t.end.Write(p)
}

// runJoined runs a prepared command with both of its outputs on one pipe:
// given one writer for both, the command is started with one pipe for
// both, and what it prints arrives in the order it was written. called is
// how the command is named in its error, which has no first line of
// standard error, there being no standard error apart. What it hands back
// as the command's output is everything it printed.
func runJoined(cmd *exec.Cmd, device, called, name string, args []string) (string, string, error) {
	var both together
	cmd.Stdout, cmd.Stderr = &both, &both
	start := time.Now()
	err := cmd.Run()
	logCommand(device, name, args, start, err, both.end.String())
	if err != nil {
		return both.all.String(), both.end.String(), &ranError{fmt.Errorf("%s: %w", called, err), fmt.Sprintf("%s: %v", called, err), both.end.String()}
	}
	return both.all.String(), both.end.String(), nil
}

// logCommand records one command a kind of update ran, on this machine or
// on a device reached over SSH. Every command is kept at the debug level,
// with how long it took; one that failed also says what it printed.
func logCommand(device, name string, args []string, start time.Time, err error, stderr string) {
	line := name + " " + strings.Join(args, " ")
	if len(line) > 300 {
		line = line[:300] + "..."
	}
	kv := []any{"command", line, "took", took(start)}
	if device != "" {
		kv = append(kv, "device", device)
	}
	if err == nil {
		logf("debug", "Ran a command", kv...)
		return
	}
	tail := strings.TrimSpace(stderr)
	if len(tail) > 500 {
		tail = tail[len(tail)-500:]
	}
	logf("debug", "A command failed", append(kv, "error", err.Error(), "printed", tail)...)
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

// containerProvider is the Docker container updater seen as a provider.
type containerProvider struct {
	sock string
	o    Options
}

func (containerProvider) Name() string { return "container" }

func (p containerProvider) Present(ctx context.Context) bool {
	_, err := NewDocker(ctx, p.sock)
	return err == nil
}

func (p containerProvider) Scan(ctx context.Context) ([]Update, error) {
	d, err := NewDocker(ctx, p.sock)
	if err != nil {
		return nil, err
	}
	var out []Update
	o := p.o
	o.MonitorOnly = true
	o.Report = func(u Update) { out = append(out, u) }
	if r := Session(ctx, d, o); r.Failed > 0 {
		return out, fmt.Errorf("%d container(s) could not be checked", r.Failed)
	}
	return out, nil
}

// Apply updates the named containers, each with the usual safeguards: the
// old container is kept until the new one proves healthy.
func (p containerProvider) Apply(ctx context.Context, updates []Update) error {
	d, err := NewDocker(ctx, p.sock)
	if err != nil {
		return err
	}
	o := p.o
	o.MonitorOnly, o.Report, o.Names = false, nil, nil
	for _, u := range updates {
		o.Names = append(o.Names, u.Name)
	}
	if r := Session(ctx, d, o); r.Failed > 0 {
		return fmt.Errorf("%d container(s) could not be updated; the old ones were put back", r.Failed)
	}
	return nil
}

// providers lists every update type this build knows, for the local machine.
func providers(sock string, o Options, proxy string) []Provider {
	return []Provider{
		containerProvider{sock, o},
		insideProvider{sock, proxy},
		aptProvider{Local{}, proxy},
		dnfProvider{Local{}},
		yumProvider{Local{}},
		zypperProvider{Local{}},
		pacmanProvider{Local{}},
		apkProvider{Local{}},
		opkgProvider{Local{}},
		openwrtProvider{Local{}},
		releaseProvider{Local{}, proxy, runScript},
		selfProvider{Local{}},
		gitProvider{Local{}, runScript},
		fwupdProvider{Local{}},
		dellProvider{Local{}, dellTool},
		pkgProvider{Local{}},
		freebsdUpdateProvider{Local{}},
		snapProvider{Local{}},
		flatpakProvider{Local{}},
		winUpdateProvider{Local{}, proxy},
		wingetProvider{Local{}, proxy},
		wingetPeopleProvider{proxy},
		storeProvider{Local{}, proxy, storeCatalog, storeSeen},
		softwareUpdateProvider{Local{}},
		brewProvider{Local{}},
	}
}

// names lists the names of some updates.
func names(updates []Update) []string {
	var out []string
	for _, u := range updates {
		out = append(out, u.Name)
	}
	return out
}
