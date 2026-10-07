// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Target is a device that cannot run an agent, which this agent looks
// after instead by signing in to it the way an administrator would. The
// login lives in this agent's targets file and nowhere else: the portal is
// never told how a target is reached.
type Target struct {
	Name string `json:"name"`
	// SSH is where to sign in, as user@host.
	SSH  string `json:"ssh"`
	Port int    `json:"port,omitempty"`
	// Key is the private key file to use. Empty means the account's default.
	Key string `json:"key,omitempty"`
	// Sudo runs commands through "sudo -n", for a login that is not root.
	Sudo bool `json:"sudo,omitempty"`
	// AllowReboot lets the portal restart this device. It also needs the
	// agent itself to have been started with restarts allowed.
	AllowReboot bool `json:"allow_reboot,omitempty"`
}

// TargetReport is what one target looked like, sent inside the agent's own
// report.
type TargetReport struct {
	Name   string `json:"name"`
	Caps   Caps   `json:"caps"`
	Report Report `json:"report"`
}

// loadTargets reads the targets file. No file means no targets.
func loadTargets(path string) ([]Target, error) {
	if path == "" {
		return nil, nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var list []Target
	if err := json.Unmarshal(b, &list); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	seen := map[string]bool{}
	for _, t := range list {
		if t.Name == "" || !strings.Contains(t.SSH, "@") {
			return nil, fmt.Errorf("%s: every target needs a name and an ssh login such as admin@192.0.2.1", path)
		}
		if seen[t.Name] {
			return nil, fmt.Errorf("%s: two targets are called %s", path, t.Name)
		}
		seen[t.Name] = true
	}
	return list, nil
}

// SSH runs commands on a target through the system's ssh client.
type SSH struct{ t Target }

func (s SSH) base() []string {
	args := []string{"-o", "BatchMode=yes", "-o", "ConnectTimeout=10", "-o", "StrictHostKeyChecking=accept-new"}
	if s.t.Key != "" {
		args = append(args, "-i", s.t.Key)
	}
	if s.t.Port != 0 {
		args = append(args, "-p", strconv.Itoa(s.t.Port))
	}
	return append(args, s.t.SSH, "--")
}

// quote makes one word safe to hand to the shell on the far side.
func quote(word string) string {
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}

func (s SSH) command(name string, args ...string) string {
	words := []string{"LC_ALL=C", "DEBIAN_FRONTEND=noninteractive"}
	if s.t.Sudo {
		words = []string{"sudo", "-n", "env", "LC_ALL=C", "DEBIAN_FRONTEND=noninteractive"}
	}
	words = append(words, quote(name))
	for _, a := range args {
		words = append(words, quote(a))
	}
	return strings.Join(words, " ")
}

func (s SSH) Run(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "ssh", append(s.base(), s.command(name, args...))...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return stdout.String(), fmt.Errorf("%s on %s: %w: %s", name, s.t.Name, err, firstLine(msg))
		}
		return stdout.String(), fmt.Errorf("%s on %s: %w", name, s.t.Name, err)
	}
	return stdout.String(), nil
}

// script runs a script on the target by feeding it to the far shell.
func (s SSH) script(ctx context.Context, _, body string) (int, string) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	shell := "sh -s"
	if s.t.Sudo {
		shell = "sudo -n sh -s"
	}
	cmd := exec.CommandContext(ctx, "ssh", append(s.base(), shell)...)
	cmd.Stdin = strings.NewReader(body)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	text := out.String()
	if len(text) > 16000 {
		text = "[earlier output cut]\n" + text[len(text)-15900:]
	}
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0, text
	case ctx.Err() != nil:
		return 1, text + "\nThe script was stopped after fifteen minutes."
	case errors.As(err, &exit):
		return exit.ExitCode(), text
	}
	return 1, text + "\n" + err.Error()
}

// facts asks the target what it is: its system, its processor, and whether
// it is waiting for a restart.
func (s SSH) facts(ctx context.Context) (osName, arch string, reboot bool, err error) {
	cmd := exec.CommandContext(ctx, "ssh", append(s.base(), "uname -s; uname -m; test -e /var/run/reboot-required && echo restart")...)
	out, err := cmd.Output()
	lines := strings.Fields(string(out))
	if len(lines) < 2 {
		if err == nil {
			err = errors.New("the device did not say what it is")
		}
		return "", "", false, fmt.Errorf("cannot reach %s: %w", s.t.Name, err)
	}
	arch = lines[1]
	switch arch {
	case "x86_64":
		arch = "amd64"
	case "aarch64":
		arch = "arm64"
	}
	return strings.ToLower(lines[0]), arch, len(lines) > 2, nil
}

// targetHost is everything needed to work on a target.
func targetHost(t Target, caps Caps) host {
	x := SSH{t}
	h := host{
		list:   []Provider{aptProvider{x: x}, dnfProvider{x}, zypperProvider{x}, pacmanProvider{x}, apkProvider{x}, opkgProvider{x}},
		admin:  true,
		script: x.script,
		needsReboot: func(ctx context.Context) bool {
			_, _, need, _ := x.facts(ctx)
			return need
		},
	}
	if t.AllowReboot && caps.Reboot {
		h.reboot = func(ctx context.Context) (string, error) {
			// Run in the background on the far side, so that the connection
			// closes cleanly before the device goes down.
			if _, err := x.Run(ctx, "sh", "-c", "(sleep 5; reboot) >/dev/null 2>&1 &"); err != nil {
				return "", err
			}
			return "The device restarts in a few seconds.", nil
		}
	}
	return h
}

// ScanTarget reports on one target.
func ScanTarget(ctx context.Context, t Target, caps Caps) TargetReport {
	x := SSH{t}
	r := Report{Hostname: t.Name, Agent: version, Updates: []Update{}, Errors: map[string]string{}}
	var err error
	if r.OS, r.Arch, r.RebootRequired, err = x.facts(ctx); err != nil {
		r.Errors["connection"] = err.Error()
	} else {
		for _, p := range targetHost(t, caps).list {
			if !p.Present(ctx) {
				continue
			}
			r.Providers = append(r.Providers, p.Name())
			found, err := p.Scan(ctx)
			r.Updates = append(r.Updates, found...)
			if err != nil {
				r.Errors[p.Name()] = err.Error()
			}
		}
	}
	return TargetReport{Name: t.Name, Caps: Caps{Root: true, Scripts: caps.Scripts, Reboot: caps.Reboot && t.AllowReboot}, Report: r}
}

// opkgProvider covers OpenWrt and other systems that use opkg.
type opkgProvider struct{ x Executor }

func (opkgProvider) Name() string { return "opkg" }

func (p opkgProvider) Present(ctx context.Context) bool {
	_, err := p.x.Run(ctx, "opkg", "--version")
	return err == nil
}

// Scan reads opkg's own list, one "name - installed - available" per line.
func (p opkgProvider) Scan(ctx context.Context) ([]Update, error) {
	out, err := p.x.Run(ctx, "opkg", "list-upgradable")
	if err != nil {
		return nil, err
	}
	return parseOpkg(out), nil
}

func parseOpkg(out string) []Update {
	var found []Update
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimSpace(line), " - ")
		if len(f) == 3 && f[0] != "" {
			found = append(found, Update{Provider: "opkg", Name: f[0], Current: f[1], Target: f[2]})
		}
	}
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	return found
}

func (p opkgProvider) Refresh(ctx context.Context) error {
	_, err := p.x.Run(ctx, "opkg", "update")
	return err
}

func (p opkgProvider) Apply(ctx context.Context, updates []Update) error {
	args := []string{"upgrade"}
	for _, u := range updates {
		args = append(args, u.Name)
	}
	_, err := p.x.Run(ctx, "opkg", args...)
	return err
}
