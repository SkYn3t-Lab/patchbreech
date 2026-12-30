// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// NixOS is updated as a whole by nixos-rebuild. Built from channels, its
// configuration stays as it is and the channel moves on, which is what
// "nixos-rebuild switch --upgrade" does (NixOS manual, "Upgrading NixOS").
// Built from a flake that somebody keeps in /etc/nixos, an update would
// rewrite that flake's lock file, so it is only reported.
const (
	nixosKind      = "nixos"
	nixosFlakeKind = "nixos-flake"
)

const nixosFlakeByHand = "This NixOS is built from a flake that you keep, so patchbreech does not change it. To update: run \"nix flake update\" in the flake's folder and then \"nixos-rebuild switch\"."

func init() { ReportOnlyKinds[nixosFlakeKind] = true }

type nixosProvider struct{ x hostos.Executor }

type nixosFlakeProvider struct{ x hostos.Executor }

func (nixosProvider) Name() string      { return nixosKind }
func (nixosFlakeProvider) Name() string { return nixosFlakeKind }

// nixosFlake reports whether nixos-rebuild would build from a flake:
// it does when /etc/nixos/flake.nix is there (nixos-rebuild(8)).
func nixosFlake(ctx context.Context, x hostos.Executor) bool {
	_, err := x.Run(ctx, "test", "-e", "/etc/nixos/flake.nix")
	return err == nil
}

func (p nixosProvider) Present(ctx context.Context) bool {
	return systemOf(ctx, p.x) == onNixOS && !nixosFlake(ctx, p.x)
}

func (p nixosFlakeProvider) Present(ctx context.Context) bool {
	return systemOf(ctx, p.x) == onNixOS && nixosFlake(ctx, p.x)
}

// The channel named "nixos" of root is the one NixOS is built from; its
// files say the release and what follows it (lib/trivial.nix).
const nixosChannelVersion = `c=/nix/var/nix/profiles/per-user/root/channels/nixos; printf '%s%s\n' "$(cat "$c/lib/.version")" "$(cat "$c/.version-suffix")"`

// Scan holds the running system's version against the channel's as root
// last fetched it.
func (p nixosProvider) Scan(ctx context.Context) ([]model.Update, error) {
	// "25.11.1234.abcdef (Xantusia)"
	out, err := p.x.Run(ctx, "nixos-version")
	if err != nil {
		return nil, fmt.Errorf("nixos-version did not answer: %w", err)
	}
	have, _, _ := strings.Cut(strings.TrimSpace(out), " ")
	out, err = p.x.Run(ctx, "sh", "-c", nixosChannelVersion)
	next := strings.TrimSpace(out)
	if err != nil || next == "" || have == "" {
		return nil, errors.New("the version of root's \"nixos\" channel could not be read, so whether NixOS has an update is not known. Look at \"nix-channel --list\" as root")
	}
	if next == have {
		return nil, nil
	}
	return []model.Update{{Provider: nixosKind, Name: "system", Current: have, Target: next}}, nil
}

// Refresh fetches the channel; nothing is built or changed.
func (p nixosProvider) Refresh(ctx context.Context) error {
	_, err := p.x.Run(ctx, "nix-channel", "--update", "nixos")
	return err
}

// nixosSwitch reads the machine's own environment first. nixos-rebuild finds
// the channel and /etc/nixos/configuration.nix through NIX_PATH, which a login
// shell has and a service does not; NixOS's own nixos-upgrade service is given
// it too.
const nixosSwitch = `export HOME="${HOME:-/root}" USER="${USER:-root}"
[ ! -r /etc/set-environment ] || . /etc/set-environment
exec nixos-rebuild switch --upgrade`

func (p nixosProvider) Apply(ctx context.Context, _ []model.Update) error {
	_, err := p.x.Run(Joined(ctx), "sh", "-c", nixosSwitch)
	return err
}

// nixosLocks prints the flake's lock file, a line of dashes, and the lock
// file as it would be after "nix flake update", which is written to a
// folder of its own and removed: the flake is not touched.
const nixosLocks = `f=$(dirname "$(readlink -f /etc/nixos/flake.nix)") && d=$(mktemp -d) || exit 1
nix --extra-experimental-features 'nix-command flakes' flake update --flake "$f" --output-lock-file "$d/lock" >/dev/null 2>&1 && cat "$f/flake.lock" && echo ---- && cat "$d/lock"
s=$?; rm -rf "$d"; exit $s`

type flakeLock struct {
	Root  string `json:"root"`
	Nodes map[string]struct {
		Inputs map[string]any `json:"inputs"`
		Locked struct {
			Rev string `json:"rev"`
		} `json:"locked"`
	} `json:"nodes"`
}

// revs are the revisions of the inputs the flake itself names.
func (l flakeLock) revs() map[string]string {
	out := map[string]string{}
	for name, node := range l.Nodes[l.Root].Inputs {
		// An input that follows another's is a list, and has no revision of
		// its own.
		if key, ok := node.(string); ok {
			out[name] = l.Nodes[key].Locked.Rev
		}
	}
	return out
}

func parseFlakeLocks(out string) ([]model.Update, error) {
	before, after, ok := strings.Cut(out, "\n----\n")
	var a, b flakeLock
	if !ok || len(out) > 4<<20 || json.Unmarshal([]byte(before), &a) != nil || json.Unmarshal([]byte(after), &b) != nil {
		return nil, errors.New("the flake's lock file could not be read")
	}
	have := a.revs()
	var found []model.Update
	for name, rev := range b.revs() {
		if old := have[name]; rev != "" && old != "" && rev != old {
			found = append(found, model.Update{Provider: nixosFlakeKind, Name: name, Current: shortRev(old), Target: shortRev(rev), Blocked: nixosFlakeByHand})
		}
	}
	sort.Slice(found, func(i, j int) bool { return found[i].Name < found[j].Name })
	return found, nil
}

// shortRev is the first twelve characters of a commit.
func shortRev(rev string) string { return rev[:min(len(rev), 12)] }

func (p nixosFlakeProvider) Scan(ctx context.Context) ([]model.Update, error) {
	out, err := p.x.Run(ctx, "sh", "-c", nixosLocks)
	if err != nil {
		return nil, fmt.Errorf("what is newer than the flake's lock file could not be asked (it needs Nix 2.19 or newer and a flake.lock beside the flake): %w", err)
	}
	return parseFlakeLocks(out)
}
