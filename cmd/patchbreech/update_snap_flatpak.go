// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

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

// tabbed reads lines of tab-separated columns: a name, a version and a
// build. It gives each name its version, or its build when it has no
// version, which is common: many flatpaks publish none.
func tabbed(out string) map[string]string {
	found := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimRight(line, " \r"), "\t")
		name := strings.TrimSpace(f[0])
		if !strings.Contains(name, ".") {
			continue
		}
		label := ""
		for _, column := range f[1:] {
			if label = strings.TrimSpace(column); label != "" {
				break
			}
		}
		found[name] = label
	}
	return found
}

// Scan asks the configured remotes what has a newer build, of everything
// installed: flatpak leaves the extensions of a runtime out of its lists
// unless it is asked for all, and updates them all the same. An update
// always carries something to call the new build by, because an update
// with nothing to move to is one that cannot be applied.
func (p flatpakProvider) Scan(ctx context.Context) ([]Update, error) {
	out, err := p.x.Run(ctx, "flatpak", "remote-ls", "--updates", "--all", "--columns=application,version,commit")
	if err != nil {
		return nil, err
	}
	pending := tabbed(out)
	if len(pending) == 0 {
		return nil, nil
	}
	list, _ := p.x.Run(ctx, "flatpak", "list", "--all", "--columns=application,version,active")
	current := tabbed(list)
	var found []Update
	for name, target := range pending {
		if target == "" {
			target = "newer build"
		}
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
