// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"errors"
	"sort"
	"strings"
)

// pacmanProvider covers Arch Linux and its relatives.
//
// Arch supports only whole-system upgrades: refreshing the package lists
// and then installing some packages but not others can leave a system that
// does not start. So the lists are refreshed into a private copy that the
// system's own pacman never reads, and updates are applied all together or
// not at all.
type pacmanProvider struct{ x Executor }

// The private copy has a folder of its own, open to be read, and is not
// kept beside the agent's own files: pacman downloads as an account with
// no rights, which cannot pass through a folder closed to everyone but
// root.
const pacmanLists = "/var/lib/patchbreech-pacman"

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
	found := parsePacman(out)
	if len(found) > 0 {
		p.fixed(ctx, found)
	}
	return found, nil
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
	_, err := p.x.Run(ctx, "sh", "-c", "mkdir -p "+pacmanLists+" && chmod 755 "+pacmanLists+" && ln -sfn /var/lib/pacman/local "+pacmanLists+"/local && pacman -Sy --dbpath "+pacmanLists+" --logfile /dev/null")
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
