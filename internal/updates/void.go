// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

const xbpsKind = "xbps"

// xbpsProvider covers Void Linux.
type xbpsProvider struct{ x hostos.Executor }

func (xbpsProvider) Name() string { return xbpsKind }

func (p xbpsProvider) Present(ctx context.Context) bool {
	_, err := p.x.Run(ctx, "xbps-install", "-V")
	return err == nil
}

// installed is what "xbps-query -l" lists as installed:
//
//	ii curl-8.9.0_1    Client that groks URLs
func (p xbpsProvider) installed(ctx context.Context) (map[string]string, error) {
	out, err := p.x.Run(ctx, "xbps-query", "-l")
	if err != nil {
		return nil, fmt.Errorf("the installed packages could not be listed: %w", err)
	}
	have := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Fields(line); len(f) > 1 && f[0] == "ii" {
			if name, version, ok := splitLastVersion(f[1]); ok {
				have[name] = version
			}
		}
	}
	return have, nil
}

// Scan is a dry run of a full update. It prints one line for each action,
// "<pkgver> <action> <arch> <repository> <installedsize> <downloadsize>"
// (xbps-install(1)).
func (p xbpsProvider) Scan(ctx context.Context) ([]model.Update, error) {
	have, err := p.installed(ctx)
	if err != nil {
		return nil, err
	}
	out, err := p.x.Run(ctx, "xbps-install", "-u", "-n")
	if err != nil {
		return nil, fmt.Errorf("xbps-install could not say what there is to update: %w", err)
	}
	found, odd := readXbps(out, have)
	odd.Say(xbpsKind, len(found))
	for _, u := range found {
		if u.Name == "xbps" {
			// While xbps itself has a newer version, a dry run lists that alone
			// (the EBUSY case of xbps-install's transaction.c), and the rest
			// shows only after it is installed. It is read from the repository.
			return p.withRest(ctx, found, have)
		}
	}
	return found, nil
}

// withRest adds to found every other installed package whose version in the
// repository is newer, which "xbps-query -Rs" lists one to a line:
//
//	[-] curl-8.10.1_1        Client that groks URLs
//
// Newer is what "xbps-uhelper cmpver" says, the comparison xbps uses; it ends
// with 255 when the first version is the older.
func (p xbpsProvider) withRest(ctx context.Context, found []model.Update, have map[string]string) ([]model.Update, error) {
	out, err := p.x.Run(ctx, "xbps-query", "-R", "-s", "")
	if err != nil {
		return found, fmt.Errorf("xbps has a newer version of itself, and what else is newer could not be read: %w", err)
	}
	listed := map[string]bool{}
	for _, u := range found {
		listed[u.Name] = true
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 || !strings.HasPrefix(f[0], "[") {
			continue
		}
		name, version, ok := splitLastVersion(f[1])
		if !ok || seen[name] || listed[name] || have[name] == "" || have[name] == version {
			continue
		}
		seen[name] = true
		_, err := p.x.Run(ctx, "xbps-uhelper", "cmpver", name+"-"+have[name], name+"-"+version)
		if exitCode(err) == 255 {
			found = append(found, model.Update{Provider: xbpsKind, Name: name, Current: have[name], Target: version})
		}
	}
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	return found, nil
}

func readXbps(out string, have map[string]string) (found []model.Update, odd unread) {
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if len(f) != 6 {
			odd.add(line)
			continue
		}
		if f[1] != "update" {
			continue
		}
		name, version, ok := splitLastVersion(f[0])
		if !ok || have[name] == "" {
			odd.add(line)
			continue
		}
		found = append(found, model.Update{Provider: xbpsKind, Name: name, Current: have[name], Target: version})
	}
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	return found, odd
}

// Refresh fetches the repositories' indexes.
func (p xbpsProvider) Refresh(ctx context.Context) error {
	_, err := p.x.Run(ctx, "xbps-install", "-S")
	return err
}

// Apply updates the named packages. When xbps itself has a newer version it
// refuses to do anything else first and says so, so xbps is updated and the
// rest asked for again.
func (p xbpsProvider) Apply(ctx context.Context, updates []model.Update) error {
	args := append([]string{"-y", "-u"}, Names(updates)...)
	out, err := p.x.Run(Joined(ctx), "xbps-install", args...)
	if err != nil && strings.Contains(out+err.Error(), "'xbps' package must be updated") {
		if _, err := p.x.Run(Joined(ctx), "xbps-install", "-y", "-u", "xbps"); err != nil {
			return err
		}
		_, err = p.x.Run(Joined(ctx), "xbps-install", args...)
		return err
	}
	return err
}

// Removes reports that the packages of xbps are this one's.
func (xbpsProvider) Removes(kind string) bool { return kind == xbpsKind }

// Remove takes the package off; xbps refuses while another needs it.
func (p xbpsProvider) Remove(ctx context.Context, r Removal) (string, error) {
	return one(ctx, r, runs(p.x, "xbps-remove"), "-y")
}

// PutBack installs the package. "name-version" is a package expression
// (xbps-install(1)).
func (p xbpsProvider) PutBack(ctx context.Context, r Removal) (string, error) {
	whole, err := withVersion(r, "-")
	if err != nil {
		return "", err
	}
	return p.x.Run(Joined(ctx), "xbps-install", "-y", whole)
}

// Downgrade installs an earlier version over the newer one, which "-f" does
// while a repository still holds it (xbps-install(1)).
func (p xbpsProvider) Downgrade(ctx context.Context, r Removal) (string, error) {
	whole, err := withVersion(r, "-")
	if err != nil {
		return "", err
	}
	if r.Version == "" {
		return "", fmt.Errorf("name the version of %s to go back to", r.Name)
	}
	return p.x.Run(Joined(ctx), "xbps-install", "-y", "-f", whole)
}
