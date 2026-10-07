// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"encoding/xml"
	"errors"
	"regexp"
	"sort"
	"strings"
)

func names(updates []Update) []string {
	var out []string
	for _, u := range updates {
		out = append(out, u.Name)
	}
	return out
}

// zypperProvider covers openSUSE and SUSE Linux Enterprise.
type zypperProvider struct{ x Executor }

func (zypperProvider) Name() string { return "zypper" }

func (p zypperProvider) Present(ctx context.Context) bool {
	_, err := p.x.Run(ctx, "zypper", "--version")
	return err == nil
}

// Scan reads zypper's own machine-readable list. It works from the package
// lists as they stand and does not refresh them.
func (p zypperProvider) Scan(ctx context.Context) ([]Update, error) {
	out, err := p.x.Run(ctx, "zypper", "--non-interactive", "--quiet", "--no-refresh", "--xmlout", "list-updates")
	if err != nil {
		return nil, err
	}
	return parseZypper(out)
}

func parseZypper(out string) ([]Update, error) {
	var doc struct {
		Updates []struct {
			Kind string `xml:"kind,attr"`
			Name string `xml:"name,attr"`
			New  string `xml:"edition,attr"`
			Old  string `xml:"edition-old,attr"`
		} `xml:"update-status>update-list>update"`
	}
	if err := xml.Unmarshal([]byte(out), &doc); err != nil {
		return nil, errors.New("zypper's list could not be read: " + err.Error())
	}
	var found []Update
	for _, u := range doc.Updates {
		if u.Kind == "package" && u.Name != "" {
			found = append(found, Update{Provider: "zypper", Name: u.Name, Current: u.Old, Target: u.New})
		}
	}
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	return found, nil
}

func (p zypperProvider) Refresh(ctx context.Context) error {
	_, err := p.x.Run(ctx, "zypper", "--non-interactive", "--quiet", "refresh")
	return err
}

func (p zypperProvider) Apply(ctx context.Context, updates []Update) error {
	args := append([]string{"--non-interactive", "--quiet", "update"}, names(updates)...)
	_, err := p.x.Run(ctx, "zypper", args...)
	return err
}

// apkProvider covers Alpine Linux.
type apkProvider struct{ x Executor }

func (apkProvider) Name() string { return "apk" }

func (p apkProvider) Present(ctx context.Context) bool {
	_, err := p.x.Run(ctx, "apk", "--version")
	return err == nil
}

// One line per package that has a newer version:
//
//	libssl3-3.3.7-r0 x86_64 {openssl} (Apache-2.0) [upgradable from: libssl3-3.3.0-r2]
//
// A version starts at the last hyphen that is followed by a digit and ends
// with a release such as "-r0".
var apkLine = regexp.MustCompile(`^(\S+)-(\d[^-\s]*-r\d+) .*\[upgradable from: \S+-(\d[^-\s]*-r\d+)\]`)

func (p apkProvider) Scan(ctx context.Context) ([]Update, error) {
	out, err := p.x.Run(ctx, "apk", "list", "-u")
	if err != nil {
		return nil, err
	}
	return parseApk(out), nil
}

func parseApk(out string) []Update {
	var found []Update
	for _, line := range strings.Split(out, "\n") {
		if m := apkLine.FindStringSubmatch(line); m != nil {
			found = append(found, Update{Provider: "apk", Name: m[1], Current: m[3], Target: m[2]})
		}
	}
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	return found
}

func (p apkProvider) Refresh(ctx context.Context) error {
	_, err := p.x.Run(ctx, "apk", "update", "-q")
	return err
}

func (p apkProvider) Apply(ctx context.Context, updates []Update) error {
	_, err := p.x.Run(ctx, "apk", append([]string{"add", "-u", "-q"}, names(updates)...)...)
	return err
}

// pacmanProvider covers Arch Linux and its relatives.
//
// Arch supports only whole-system upgrades: refreshing the package lists
// and then installing some packages but not others can leave a system that
// does not start. So the lists are refreshed into a private copy that the
// system's own pacman never reads, and updates are applied all together or
// not at all.
type pacmanProvider struct{ x Executor }

const pacmanLists = "/var/lib/patchbreech/pacman"

func (pacmanProvider) Name() string { return "pacman" }

func (p pacmanProvider) Present(ctx context.Context) bool {
	_, err := p.x.Run(ctx, "pacman", "--version")
	return err == nil
}

// Scan compares what is installed with the private copy of the lists, or
// with the system's own if there is no private copy yet. pacman ends with
// status 1 when nothing is pending.
func (p pacmanProvider) Scan(ctx context.Context) ([]Update, error) {
	out, err := p.x.Run(ctx, "sh", "-c", "if [ -d "+pacmanLists+"/sync ]; then pacman -Qu --dbpath "+pacmanLists+"; else pacman -Qu; fi")
	if err != nil && (exitCode(err) != 1 || strings.Contains(err.Error(), "does not exist")) {
		return nil, err
	}
	return parsePacman(out), nil
}

// parsePacman reads lines of "name old -> new", with "[ignored]" after the
// ones the machine is set never to upgrade.
func parsePacman(out string) []Update {
	var found []Update
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || f[2] != "->" {
			continue
		}
		u := Update{Provider: "pacman", Name: f[0], Current: f[1], Target: f[3]}
		if len(f) > 4 && f[4] == "[ignored]" {
			u.Blocked = "ignored: this machine is set never to upgrade it"
		}
		found = append(found, u)
	}
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	return found
}

// Refresh downloads the current lists into the private copy.
func (p pacmanProvider) Refresh(ctx context.Context) error {
	_, err := p.x.Run(ctx, "sh", "-c", "mkdir -p "+pacmanLists+" && ln -sfn /var/lib/pacman/local "+pacmanLists+"/local && pacman -Sy --dbpath "+pacmanLists+" --logfile /dev/null")
	return err
}

// Apply upgrades the whole system, and only when everything pending was
// chosen.
func (p pacmanProvider) Apply(ctx context.Context, updates []Update) error {
	pending, err := p.Scan(ctx)
	if err != nil {
		return err
	}
	chosen := map[string]bool{}
	for _, u := range updates {
		chosen[u.Name] = true
	}
	for _, u := range pending {
		if u.Blocked == "" && !chosen[u.Name] {
			return errors.New("Arch Linux supports only whole-system upgrades: choose every pending pacman update, or none (left out: " + u.Name + ")")
		}
	}
	// The signing keys come first: a machine that has gone a long time
	// without an upgrade cannot check new packages against its old keys.
	// Arch documents this order as a whole-system upgrade, not a partial one.
	_, err = p.x.Run(ctx, "sh", "-c", "pacman -Sy --noconfirm --needed archlinux-keyring && pacman -Su --noconfirm || pacman -Syu --noconfirm")
	return err
}
