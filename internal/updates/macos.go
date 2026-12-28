// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// macOS has two kinds of update: the system's own, which the softwareupdate
// tool lists and installs, and Homebrew's formulae and casks.
//
// Homebrew's updates were installed on real Macs by patchbreech Personal
// (tests/mac.sh). softwareupdate has listed there and installed nothing yet: it
// is written from its documentation, and UnprovedKinds names it, so that
// nothing counts it among the kinds that are proved.

// UnprovedKinds are the kinds of update that have not yet installed a real
// update on a real machine, through a portal or patchbreech Personal.
var UnprovedKinds = map[string]bool{"softwareupdate": true, model.FwupdKind: true, model.HPKind: true, model.LenovoKind: true,
	chocoKind: true, scoopKind: true, model.WindowsDriverKind: true, model.WindowsOptionalKind: true,
	"pipx": true, "uv": true, "npm": true, "cargo": true, "go": true, "gem": true, "rustup": true, "pip": true,
	officeKind: true, appImageKind: true, "nix": true, "guix": true, editorKind: true,
	"clamav-signatures": true, "suricata-rules": true,
	"pihole-blocklists": true,
	openbsdPkgKind:      true, syspatchKind: true, pkginKind: true, xbpsKind: true, portageKind: true, slackpkgKind: true,
	opnsenseKind: true, pfsenseKind: true, truenasKind: true, nixosKind: true, guixSystemKind: true, ipsKind: true}

// softwareUpdateProvider covers the updates of macOS itself and of what
// Apple ships with it.
type softwareUpdateProvider struct{ x hostos.Executor }

func (softwareUpdateProvider) Name() string { return "softwareupdate" }

// Present asks for the system's name, which only macOS answers.
func (p softwareUpdateProvider) Present(ctx context.Context) bool {
	out, err := p.x.Run(ctx, "sw_vers", "-productName")
	return err == nil && strings.TrimSpace(out) != ""
}

// parseSoftwareUpdate reads what "softwareupdate --list" prints: for each
// update a line "* Label: <label>", and under it a line of fields,
// "Title: ..., Version: ..., Size: ..., Recommended: YES, Action: restart,".
// The label is what the tool installs by.
func parseSoftwareUpdate(out string) []model.Update {
	var found []model.Update
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if label, ok := strings.CutPrefix(line, "* Label:"); ok {
			if label = strings.TrimSpace(label); label != "" {
				found = append(found, model.Update{Provider: "softwareupdate", Name: label})
			}
			continue
		}
		if len(found) == 0 || !strings.HasPrefix(line, "Title:") {
			continue
		}
		u := &found[len(found)-1]
		for _, field := range strings.Split(line, ",") {
			key, value, ok := strings.Cut(strings.TrimSpace(field), ":")
			if !ok {
				continue
			}
			switch value = strings.TrimSpace(value); key {
			case "Version":
				u.Target = value
			case "Action":
				if value == "restart" {
					u.Restart = "always"
				}
			}
		}
	}
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	return found
}

// Scan asks Apple's servers what there is, each time: the tool keeps no
// list of its own to refresh first.
func (p softwareUpdateProvider) Scan(ctx context.Context) ([]model.Update, error) {
	out, err := p.x.Run(ctx, "softwareupdate", "--list")
	if err != nil {
		return nil, err
	}
	return parseSoftwareUpdate(out), nil
}

// Apply installs the named updates and restarts nothing: whether the
// machine may be restarted is the job's to say, and the agent's.
func (p softwareUpdateProvider) Apply(ctx context.Context, updates []model.Update) error {
	args := []string{"--install"}
	for _, u := range updates {
		args = append(args, u.Name)
	}
	out, err := p.x.Run(Joined(ctx), "softwareupdate", args...)
	if err == nil && strings.Contains(out, "No such update") {
		return errors.New("softwareupdate says there is no such update: " + text.FirstLine(strings.TrimSpace(out)))
	}
	return err
}

// brewProvider covers what Homebrew installed: formulae and casks.
type brewProvider struct{ x hostos.Executor }

func (brewProvider) Name() string { return "brew" }

// brewRun finds Homebrew where it installs itself and runs it. Homebrew
// refuses to run as root, and an agent runs as root: it is then run as the
// account that owns it, which is the account that installed it.
const brewRun = `b=
for p in /opt/homebrew/bin/brew /usr/local/bin/brew /home/linuxbrew/.linuxbrew/bin/brew; do [ -x "$p" ] && b=$p && break; done
[ -n "$b" ] || { echo "Homebrew is not installed" >&2; exit 127; }
if [ "$(id -u)" = 0 ]; then
	owner=$(stat -f %Su "$b" 2>/dev/null || stat -c %U "$b")
	[ -n "$owner" ] && [ "$owner" != root ] || { echo "Homebrew is owned by root, and it refuses to run as root" >&2; exit 126; }
	cd /tmp && exec sudo -H -u "$owner" env HOMEBREW_NO_AUTO_UPDATE=1 HOMEBREW_NO_ENV_HINTS=1 "$b" "$@"
fi
exec env HOMEBREW_NO_AUTO_UPDATE=1 HOMEBREW_NO_ENV_HINTS=1 "$b" "$@"`

func (p brewProvider) brew(ctx context.Context, args ...string) (string, error) {
	return p.x.Run(ctx, "sh", append([]string{"-c", brewRun, "brew"}, args...)...)
}

func (p brewProvider) Present(ctx context.Context) bool {
	_, err := p.brew(ctx, "--version")
	return err == nil
}

// caskPrefix marks a cask among the names, which a formula may share.
const caskPrefix = "cask/"

// parseBrewOutdated reads "brew outdated --json=v2": formulae and casks,
// each with the versions installed and the current one. A pinned formula
// is reported and not installed, as Homebrew itself leaves it.
func parseBrewOutdated(out string) ([]model.Update, error) {
	// What comes before the JSON, if anything, is a warning of Homebrew's.
	if at := strings.Index(out, "{"); at > 0 {
		out = out[at:]
	}
	type entry struct {
		Name      string          `json:"name"`
		Installed json.RawMessage `json:"installed_versions"`
		Current   string          `json:"current_version"`
		Pinned    bool            `json:"pinned"`
	}
	var list struct {
		Formulae []entry `json:"formulae"`
		Casks    []entry `json:"casks"`
	}
	if strings.TrimSpace(out) == "" {
		return nil, nil
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		return nil, errors.New("what brew outdated printed is not the JSON it documents: " + err.Error())
	}
	// The installed versions are a list, and were once one string.
	installed := func(raw json.RawMessage) string {
		var many []string
		if json.Unmarshal(raw, &many) == nil && len(many) > 0 {
			return many[len(many)-1]
		}
		var one string
		json.Unmarshal(raw, &one)
		return one
	}
	var found []model.Update
	for _, e := range list.Formulae {
		u := model.Update{Provider: "brew", Name: e.Name, Current: installed(e.Installed), Target: e.Current}
		if e.Pinned {
			u.Blocked = brewPinned(e.Name)
		}
		found = append(found, u)
	}
	for _, e := range list.Casks {
		found = append(found, model.Update{Provider: "brew", Name: caskPrefix + e.Name, Current: installed(e.Installed), Target: e.Current})
	}
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	return found, nil
}

func (p brewProvider) Scan(ctx context.Context) ([]model.Update, error) {
	out, err := p.brew(ctx, "outdated", "--json=v2")
	if err != nil {
		return nil, err
	}
	return parseBrewOutdated(out)
}

// Refresh fetches the newest list of formulae and casks.
func (p brewProvider) Refresh(ctx context.Context) error {
	_, err := p.brew(ctx, "update", "--quiet")
	return err
}

// Apply upgrades the named formulae, then the named casks.
func (p brewProvider) Apply(ctx context.Context, updates []model.Update) error {
	var formulae, casks []string
	for _, u := range updates {
		if name, ok := strings.CutPrefix(u.Name, caskPrefix); ok {
			casks = append(casks, name)
		} else {
			formulae = append(formulae, u.Name)
		}
	}
	if len(formulae) > 0 {
		if _, err := p.brew(Joined(ctx), append([]string{"upgrade", "--formula"}, formulae...)...); err != nil {
			return err
		}
	}
	if len(casks) > 0 {
		if _, err := p.brew(Joined(ctx), append([]string{"upgrade", "--cask"}, casks...)...); err != nil {
			return err
		}
	}
	return nil
}
