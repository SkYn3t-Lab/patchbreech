// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// pacmanProvider covers Arch Linux and its relatives.
//
// Arch supports only whole-system upgrades: refreshing the package lists
// and then installing some packages but not others can leave a system that
// does not start. So the lists are refreshed into a private copy that the
// system's own pacman never reads, and updates are applied all together or
// not at all.
type pacmanProvider struct{ x hostos.Executor }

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
func (p pacmanProvider) Scan(ctx context.Context) ([]model.Update, error) {
	out, err := p.x.Run(ctx, "sh", "-c", "if [ -d "+pacmanLists+"/sync ]; then pacman -Qu --dbpath "+pacmanLists+"; else pacman -Qu; fi")
	if err != nil && (exitCode(err) != 1 || strings.Contains(err.Error(), "does not exist")) {
		return nil, err
	}
	found, odd := readPacman(out)
	odd.Say("pacman", len(found))
	if len(found) > 0 {
		p.fixed(ctx, found)
	}
	return found, nil
}

// parsePacman reads lines of "name old -> new", with "[ignored]" after the
// ones the machine is set never to upgrade.
func parsePacman(out string) []model.Update {
	found, _ := readPacman(out)
	return found
}

// readPacman is parsePacman, with a count of the lines that are not rows.
// What pacman itself says around a list, its lines that begin "warning:",
// "error:" and "::", is known and not counted.
func readPacman(out string) (found []model.Update, odd unread) {
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || f[2] != "->" {
			if len(f) > 0 && f[0] != "warning:" && f[0] != "error:" && f[0] != "::" {
				odd.add(line)
			}
			continue
		}
		u := model.Update{Provider: "pacman", Name: f[0], Current: f[1], Target: f[3]}
		if len(f) > 4 && f[4] == "[ignored]" {
			u.Blocked = pacmanIgnored
		}
		found = append(found, u)
	}
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	return found, odd
}

// Refresh downloads the current lists into the private copy.
func (p pacmanProvider) Refresh(ctx context.Context) error {
	_, err := p.x.Run(ctx, "sh", "-c", "mkdir -p "+pacmanLists+" && chmod 755 "+pacmanLists+" && ln -sfn /var/lib/pacman/local "+pacmanLists+"/local && pacman -Sy --dbpath "+pacmanLists+" --logfile /dev/null")
	return err
}

// Apply upgrades the whole system, and only when everything pending was
// chosen.
func (p pacmanProvider) Apply(ctx context.Context, updates []model.Update) error {
	_, err := p.ApplyPrinted(ctx, updates)
	return err
}

// ApplyPrinted is Apply that also hands back what pacman printed, which is
// read when pacman ends without an error too: see Remarks.
func (p pacmanProvider) ApplyPrinted(ctx context.Context, updates []model.Update) (string, error) {
	pending, err := p.Scan(ctx)
	if err != nil {
		return "", err
	}
	chosen := map[string]bool{}
	for _, u := range updates {
		chosen[u.Name] = true
	}
	for _, u := range pending {
		if u.Blocked == "" && !chosen[u.Name] {
			return "", errors.New("Arch Linux supports only whole-system upgrades: choose every pending pacman update, or none (left out: " + u.Name + ")")
		}
	}
	// The signing keys come first: a machine that has gone a long time
	// without an upgrade cannot check new packages against its old keys.
	// Arch documents this order as a whole-system upgrade, not a partial one.
	kept := &keeper{x: p.x}
	_, err = kept.Run(Joined(ctx), "sh", "-c", pacmanUpgrade)
	return kept.printed, err
}

// pacmanUpgrade is the whole-system upgrade, keys first. Where the keys
// cannot be brought up to date by themselves, the upgrade is done in one
// step instead. An upgrade that fails is not done a second time: it would
// fail the same way and say everything twice.
const pacmanUpgrade = "if pacman -Sy --noconfirm --needed archlinux-keyring; then pacman -Su --noconfirm; else pacman -Syu --noconfirm; fi"

// What pacman does when a package cannot be upgraded, as seen on Arch
// Linux with pacman run as Apply runs it (testdata/pacman-failed-pre.txt,
// pacman-failed-post.txt and pacman-failed-conflict.txt). It names each
// package as it comes to it, "upgrading curl...", and what the package's
// install function prints follows. A function that fails, before the files
// are put on or after, gets one line, "error: command failed to execute
// correctly", and stops nothing: the package is at the new version and
// pacman ends with status 0. A file in the way stops everything before any
// package is touched: "error: failed to commit transaction (conflicting
// files)", then "<name>: <path> exists in filesystem" for each such file,
// and status 1.
const pacmanFunctionFailed = "error: command failed to execute correctly"

// pacmanSaid finds what an install printed about one package: the lines
// that name it for a file in the way, and what was printed while pacman
// was on it, if a function of it failed there.
func pacmanSaid(printed, name string) string {
	var said, on []string
	seen := map[string]bool{}
	at := false
	for _, l := range strings.Split(printed, "\n") {
		switch {
		case strings.HasPrefix(l, name+": ") && strings.HasSuffix(l, " exists in filesystem"):
			// A line that was printed more than once is given once.
			if !seen[l] {
				seen[l] = true
				said = append(said, l)
			}
		case strings.HasPrefix(l, "upgrading ") || strings.HasPrefix(l, "installing ") || strings.HasPrefix(l, ":: "):
			at, on = l == "upgrading "+name+"...", nil
		case at:
			on = append(on, strings.TrimSpace(l))
			if l == pacmanFunctionFailed {
				if len(on) > 5 {
					on = on[len(on)-5:]
				}
				said, at = append(said, on...), false
			}
		}
	}
	return strings.Join(said, "; ")
}

// WordsFor is what a failed install printed about one package.
func (pacmanProvider) WordsFor(printed, name string) string { return pacmanSaid(printed, name) }

// Remarks is what an install printed about each package's function. Only
// what is recorded as installed gets it.
func (pacmanProvider) Remarks(printed string, asked []model.Update) map[string]string {
	out := map[string]string{}
	for _, u := range asked {
		if words := pacmanSaid(printed, u.Name); words != "" {
			out[u.Name] = words
		}
	}
	return out
}
