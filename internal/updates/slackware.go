// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

const slackpkgKind = "slackpkg"

// slackpkgProvider covers Slackware. A package's version is shown as its
// version and build, "3.0.1-1_slack15.0": a fix is often only a new build.
type slackpkgProvider struct{ x hostos.Executor }

func (slackpkgProvider) Name() string { return slackpkgKind }

func (p slackpkgProvider) Present(ctx context.Context) bool {
	_, err := p.x.Run(ctx, "sh", "-c", "command -v slackpkg")
	return err == nil
}

// A package is named "name-version-arch-build", and its file adds ".txz".
var slackName = regexp.MustCompile(`^(.+)-([^-]+)-([^-]+)-([^-]+?)(?:\.t[blxg]z)?$`)

func slackSplit(full string) (name, version string, ok bool) {
	m := slackName.FindStringSubmatch(full)
	if m == nil {
		return "", "", false
	}
	return m[1], m[2] + "-" + m[4], true
}

// slackpkg runs slackpkg answering every question itself: "-batch=on" with
// "-default_answer" (the script's own options).
func (p slackpkgProvider) slackpkg(ctx context.Context, answer string, args ...string) (string, error) {
	return p.x.Run(ctx, "slackpkg", append([]string{"-batch=on", "-default_answer=" + answer}, args...)...)
}

// offered asks for the list of what "upgrade-all" would replace and answers
// no to it. It returns the files' names, without ".txz".
func (p slackpkgProvider) offered(ctx context.Context) ([]string, error) {
	out, err := p.slackpkg(ctx, "n", "upgrade-all")
	// slackpkg ends with 20 when there is nothing to upgrade.
	if err != nil && exitCode(err) != 20 {
		return nil, fmt.Errorf("slackpkg could not list what there is to upgrade: %w", err)
	}
	// Every other way it ends early, such as with no mirror chosen or no
	// package list yet, also ends without an error, so one of the two lines
	// that answer the question has to be there.
	if !strings.Contains(out, "Total package(s):") && !strings.Contains(out, "No packages match the pattern for upgrade") {
		return nil, errors.New("slackpkg did not get as far as listing updates. Choose a mirror in /etc/slackpkg/mirrors and run slackpkg update on the machine. It said: " + text.Clip(strings.TrimSpace(out), 300))
	}
	var files []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		for _, end := range []string{".txz", ".tgz", ".tbz", ".tlz"} {
			if strings.HasSuffix(line, end) && !strings.ContainsAny(line, " \t/") {
				files = append(files, strings.TrimSuffix(line, end))
			}
		}
	}
	return files, nil
}

// installed is the packages of the machine, by the names of the files of its
// package database.
func (p slackpkgProvider) installed(ctx context.Context) (map[string]string, error) {
	out, err := p.x.Run(ctx, "ls", "/var/log/packages/")
	if err != nil {
		return nil, fmt.Errorf("the installed packages could not be listed: %w", err)
	}
	have := map[string]string{}
	for _, full := range strings.Fields(out) {
		if name, version, ok := slackSplit(full); ok {
			have[name] = version
		}
	}
	return have, nil
}

func (p slackpkgProvider) Scan(ctx context.Context) ([]model.Update, error) {
	have, err := p.installed(ctx)
	if err != nil {
		return nil, err
	}
	files, err := p.offered(ctx)
	if err != nil {
		return nil, err
	}
	var found []model.Update
	var odd unread
	for _, file := range files {
		name, version, ok := slackSplit(file)
		if !ok || have[name] == "" {
			odd.add(file)
			continue
		}
		found = append(found, model.Update{Provider: slackpkgKind, Name: name, Current: have[name], Target: version})
	}
	odd.Say(slackpkgKind, len(found))
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	return found, nil
}

// Refresh downloads the mirror's lists.
func (p slackpkgProvider) Refresh(ctx context.Context) error {
	_, err := p.slackpkg(ctx, "y", "update")
	return err
}

// Apply upgrades the named packages. Each is asked for by the whole name of
// its new file, because a short name such as "openssl" also matches
// "openssl-solibs".
func (p slackpkgProvider) Apply(ctx context.Context, updates []model.Update) error {
	files, err := p.offered(ctx)
	if err != nil {
		return err
	}
	args := []string{"upgrade"}
	for _, u := range updates {
		for _, file := range files {
			if name, _, ok := slackSplit(file); ok && name == u.Name {
				args = append(args, file)
				break
			}
		}
	}
	if len(args) == 1 {
		return errors.New("slackpkg no longer offers an update of " + strings.Join(Names(updates), ", "))
	}
	_, err = p.slackpkg(Joined(ctx), "y", args...)
	return err
}

// Removes reports that the packages of Slackware are this one's.
func (slackpkgProvider) Removes(kind string) bool { return kind == slackpkgKind }

// Remove takes the package off with removepkg, which takes exactly the name
// given. Slackware records no dependencies, so nothing asks what needs it.
func (p slackpkgProvider) Remove(ctx context.Context, r Removal) (string, error) {
	return one(ctx, r, runs(p.x, "removepkg"))
}

// slackFile finds the mirror's current file of a package in the list
// "slackpkg update" keeps, whose second field is the name and sixth the
// file without its ending. The name is $0, never part of the script.
const slackFile = `awk -v n="$0" '$2 == n { print $6; exit }' /var/lib/slackpkg/pkglist`

// PutBack installs the package the mirror has now.
func (p slackpkgProvider) PutBack(ctx context.Context, r Removal) (string, error) {
	if err := noVersion(r, "a Slackware mirror offers only the current version: leave the version empty"); err != nil {
		return "", err
	}
	name, err := named(r, packageName)
	if err != nil {
		return "", err
	}
	out, err := p.x.Run(ctx, "sh", "-c", slackFile, name)
	file := strings.TrimSpace(out)
	if got, _, ok := slackSplit(file); err != nil || !ok || got != name {
		return out, fmt.Errorf("the mirror's list holds no package named %s; run slackpkg update on the machine if the list is old", name)
	}
	return p.slackpkg(Joined(ctx), "y", "install", file)
}

// Downgrade refuses: Slackware's mirrors hold the current version only.
func (slackpkgProvider) Downgrade(context.Context, Removal) (string, error) {
	return "", errors.New("this agent cannot take a Slackware package back to an earlier version")
}
