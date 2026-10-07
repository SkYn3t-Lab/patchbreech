// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"sort"
	"strings"
)

// column reads a table whose first line is a heading: it returns, for every
// later line, the first word and the word under the wanted heading.
func column(out, heading string) map[string]string {
	found := map[string]string{}
	at := -1
	for i, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if i == 0 {
			for n, h := range f {
				if h == heading {
					at = n
				}
			}
			continue
		}
		if at > 0 && len(f) > at {
			found[f[0]] = f[at]
		}
	}
	return found
}

// snapProvider covers applications installed as snaps.
type snapProvider struct{ x Executor }

func (snapProvider) Name() string { return "snap" }

func (p snapProvider) Present(ctx context.Context) bool {
	_, err := p.x.Run(ctx, "snap", "version")
	return err == nil
}

// Scan asks the store what has a newer revision. The store is asked each
// time, so there is no separate list to refresh.
func (p snapProvider) Scan(ctx context.Context) ([]Update, error) {
	out, err := p.x.Run(ctx, "snap", "refresh", "--list")
	if err != nil {
		return nil, err
	}
	pending := column(out, "Version")
	if len(pending) == 0 {
		return nil, nil
	}
	list, _ := p.x.Run(ctx, "snap", "list")
	current := column(list, "Version")
	var found []Update
	for name, target := range pending {
		found = append(found, Update{Provider: "snap", Name: name, Current: current[name], Target: target})
	}
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	return found, nil
}

func (p snapProvider) Apply(ctx context.Context, updates []Update) error {
	args := []string{"refresh"}
	for _, u := range updates {
		args = append(args, u.Name)
	}
	_, err := p.x.Run(ctx, "snap", args...)
	return err
}

// flatpakProvider covers applications and runtimes installed as flatpaks.
type flatpakProvider struct{ x Executor }

func (flatpakProvider) Name() string { return "flatpak" }

func (p flatpakProvider) Present(ctx context.Context) bool {
	_, err := p.x.Run(ctx, "flatpak", "--version")
	return err == nil
}

// tabbed reads lines of two tab-separated columns.
func tabbed(out string) map[string]string {
	found := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimSpace(line), "\t")
		if len(f) >= 1 && strings.Contains(f[0], ".") {
			version := ""
			if len(f) > 1 {
				version = strings.TrimSpace(f[1])
			}
			found[strings.TrimSpace(f[0])] = version
		}
	}
	return found
}

// Scan asks the configured remotes what has a newer build. Many flatpaks
// publish no version, so the versions may be empty: the name is what counts.
func (p flatpakProvider) Scan(ctx context.Context) ([]Update, error) {
	out, err := p.x.Run(ctx, "flatpak", "remote-ls", "--updates", "--columns=application,version")
	if err != nil {
		return nil, err
	}
	pending := tabbed(out)
	if len(pending) == 0 {
		return nil, nil
	}
	list, _ := p.x.Run(ctx, "flatpak", "list", "--columns=application,version")
	current := tabbed(list)
	var found []Update
	for name, target := range pending {
		found = append(found, Update{Provider: "flatpak", Name: name, Current: current[name], Target: target})
	}
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	return found, nil
}

func (p flatpakProvider) Apply(ctx context.Context, updates []Update) error {
	args := []string{"update", "-y", "--noninteractive"}
	for _, u := range updates {
		args = append(args, u.Name)
	}
	_, err := p.x.Run(ctx, "flatpak", args...)
	return err
}
