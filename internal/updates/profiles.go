// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

// Nix and Guix profiles on a system that is not NixOS or Guix System. On
// those two the profiles are part of the system's own configuration and are
// left alone.

// Nix: a profile made with "nix profile" has a manifest.json, one made with
// "nix-env" a manifest.nix, and one tool cannot work on the other's (Nix's
// manual, "Profiles" and "nix profile"). at.dir is the profile.

var nixSpec = &toolSpec{
	kind: "nix",
	places: func(t *toolProvider) []toolPlace {
		if exists(t.root + "/etc/NIXOS") {
			return nil
		}
		var out []toolPlace
		machine := t.root + "/nix/var/nix/profiles/default"
		if nixManifest(machine) {
			out = append(out, toolPlace{dir: machine, bin: firstProgram(machine + "/bin/nix")})
		}
		for _, home := range t.homes() {
			for _, under := range []string{".local/state/nix/profiles/profile", ".nix-profile"} {
				if dir := filepath.Join(home, under); nixManifest(dir) {
					out = append(out, toolPlace{who: filepath.Base(home), home: home, dir: dir,
						bin: firstProgram(filepath.Join(dir, "bin/nix"), t.root+"/nix/var/nix/profiles/default/bin/nix")})
					break
				}
			}
		}
		return out
	},
	list: func(ctx context.Context, t *toolProvider, at toolPlace) ([]toolItem, error) {
		if nixEnv(at) {
			// "--compare-versions" adds a column "< 2.0" when the channels,
			// as last updated, have a newer version (manual, "nix-env
			// --query").
			out, err := nixEnvRun(ctx, t, at, toolSlow, "--query", "--installed", "--compare-versions")
			return readNixEnv(out), err
		}
		out, err := nixRun(ctx, t, at, toolQuick, "profile", "list", "--profile", at.dir, "--json")
		if err != nil {
			return nil, err
		}
		elements, err := readNixProfile(out)
		if err != nil {
			return nil, err
		}
		var items []toolItem
		var failures []error
		for i, e := range elements {
			item := toolItem{name: e.name, current: nixVersion(e.paths)}
			if e.ref != "" && i < 100 {
				// What the flake gives now, without building it: when none of
				// its paths is installed, there is something newer.
				out, err := nixRun(ctx, t, at, toolSlow, "eval", "--json", "--refresh", e.ref, "--apply",
					`p: { v = p.version or ""; o = map (n: p.${n}.outPath) (p.outputs or [ "out" ]); }`)
				if err != nil {
					failures = append(failures, fmt.Errorf("%s: %w", e.name, err))
				} else {
					item.latest = nixNewer(out, e.paths, item.current)
				}
			}
			items = append(items, item)
		}
		return items, errors.Join(failures...)
	},
	upgrade: func(ctx context.Context, t *toolProvider, at toolPlace, name string) error {
		var err error
		if nixEnv(at) {
			_, err = nixEnvRun(ctx, t, at, toolLong, "--upgrade", name)
		} else {
			_, err = nixRun(ctx, t, at, toolLong, "profile", "upgrade", "--profile", at.dir, name)
		}
		return err
	},
	remove: func(ctx context.Context, t *toolProvider, at toolPlace, name string) (string, error) {
		if nixEnv(at) {
			return nixEnvRun(ctx, t, at, toolSlow, "--uninstall", name)
		}
		return nixRun(ctx, t, at, toolSlow, "profile", "remove", "--profile", at.dir, name)
	},
	install: func(ctx context.Context, t *toolProvider, at toolPlace, name, version string) (string, error) {
		if version != "" {
			return "", errors.New("Nix installs what its channels or flakes have now, not a version by number; use a rollback instead")
		}
		if nixEnv(at) {
			return nixEnvRun(ctx, t, at, toolLong, "--install", name)
		}
		return nixRun(ctx, t, at, toolLong, "profile", "install", "--profile", at.dir, "nixpkgs#"+name)
	},
	back: func(ctx context.Context, t *toolProvider, at toolPlace) (string, error) {
		if nixEnv(at) {
			return nixEnvRun(ctx, t, at, toolSlow, "--rollback")
		}
		return nixRun(ctx, t, at, toolSlow, "profile", "rollback", "--profile", at.dir)
	},
}

func nixManifest(dir string) bool {
	return exists(filepath.Join(dir, "manifest.json")) || exists(filepath.Join(dir, "manifest.nix"))
}

func nixEnv(at toolPlace) bool { return !exists(filepath.Join(at.dir, "manifest.json")) }

func nixRun(ctx context.Context, t *toolProvider, at toolPlace, limit time.Duration, args ...string) (string, error) {
	return t.run(ctx, at, limit, nil, at.bin, append([]string{"--extra-experimental-features", "nix-command flakes"}, args...)...)
}

// nix-env stands beside nix, and takes the profile with "--profile".
func nixEnvRun(ctx context.Context, t *toolProvider, at toolPlace, limit time.Duration, args ...string) (string, error) {
	return t.run(ctx, at, limit, nil, at.bin+"-env", append([]string{"--profile", at.dir}, args...)...)
}

type nixElement struct {
	name, ref string
	paths     []string
}

// readNixProfile reads "nix profile list --json": version 3 has "elements" by
// name, each with "originalUrl", "url", "attrPath" and "storePaths" (Nix's
// source, src/nix/profile.cc). ref is what to ask for a newer build, empty
// for an element that was put in by its path or pinned to one revision.
func readNixProfile(out string) (elements []nixElement, err error) {
	var list struct {
		Version  int `json:"version"`
		Elements map[string]struct {
			Original string   `json:"originalUrl"`
			Locked   string   `json:"url"`
			Attr     string   `json:"attrPath"`
			Paths    []string `json:"storePaths"`
		} `json:"elements"`
	}
	if i := strings.IndexByte(out, '{'); i > 0 {
		out = out[i:]
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil || list.Version < 3 {
		return nil, errors.New("what \"nix profile list --json\" printed is not version 3 of its format; a newer Nix prints that")
	}
	for name, e := range list.Elements {
		if !toolItemName.MatchString(name) {
			continue
		}
		element := nixElement{name: name, paths: e.Paths}
		if e.Original != "" && e.Attr != "" && e.Original != e.Locked && !strings.HasPrefix(e.Original, "-") {
			element.ref = e.Original + "#" + e.Attr
		}
		elements = append(elements, element)
	}
	sort.Slice(elements, func(a, b int) bool { return elements[a].name < elements[b].name })
	return elements, nil
}

// A store path is "/nix/store/HASH-name-version".
var nixPathVersion = regexp.MustCompile(`^/nix/store/[a-z0-9]{32}-.*?-([0-9][A-Za-z0-9.+_-]*)$`)

func nixVersion(paths []string) string {
	for _, p := range paths {
		if m := nixPathVersion.FindStringSubmatch(p); m != nil {
			return m[1]
		}
	}
	return ""
}

func nixNewer(out string, have []string, current string) string {
	var now struct {
		Version string   `json:"v"`
		Outputs []string `json:"o"`
	}
	if i := strings.IndexByte(out, '{'); i > 0 {
		out = out[i:]
	}
	if json.Unmarshal([]byte(out), &now) != nil || len(now.Outputs) == 0 {
		return ""
	}
	if slices.ContainsFunc(now.Outputs, func(p string) bool { return slices.Contains(have, p) }) {
		return ""
	}
	if now.Version == "" || now.Version == current || !toolVersion.MatchString(now.Version) {
		return "newer build"
	}
	return now.Version
}

var nixEnvLine = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9._+-]*?)-([0-9]\S*)\s+([<=>-])\s+(\S+)\s*$`)

// readNixEnv reads "nix-env --query --compare-versions":
// "firefox-1.0.4  < 1.0.7".
func readNixEnv(out string) (items []toolItem) {
	for _, line := range strings.Split(out, "\n") {
		m := nixEnvLine.FindStringSubmatch(line)
		if m == nil {
			// A package with no version in its name is printed as "name - ?".
			continue
		}
		i := toolItem{name: m[1], current: m[2]}
		if m[3] == "<" {
			i.latest = m[4]
		}
		items = append(items, i)
	}
	return items
}

// Guix: "guix package --list-installed" prints name, version, output and
// path, separated by tabs, and "--list-available" name, version, outputs and
// location (Guix's manual, "Invoking guix package"). What is newer is what the
// person's last "guix pull" knows; it is not run from here, since it takes
// long and uses much memory.

var guixSpec = &toolSpec{
	kind: "guix",
	places: func(t *toolProvider) []toolPlace {
		if exists(t.root + "/run/current-system/profile") {
			return nil
		}
		var out []toolPlace
		for _, home := range t.homes() {
			if exists(filepath.Join(home, ".guix-profile/manifest")) {
				out = append(out, toolPlace{who: filepath.Base(home), home: home,
					bin: firstProgram(append([]string{filepath.Join(home, ".config/guix/current/bin/guix")}, t.system("guix")...)...)})
			}
		}
		return out
	},
	list: func(ctx context.Context, t *toolProvider, at toolPlace) ([]toolItem, error) {
		out, err := t.run(ctx, at, toolQuick, nil, at.bin, "package", "--list-installed")
		if err != nil {
			return nil, err
		}
		items := readGuixInstalled(out)
		if len(items) == 0 {
			return nil, nil
		}
		var names []string
		for _, i := range items {
			names = append(names, regexp.QuoteMeta(i.name))
		}
		out, err = t.run(ctx, at, toolSlow, nil, at.bin, "package", "--list-available=^("+strings.Join(names, "|")+")$")
		if err != nil {
			return items, err
		}
		newest := map[string]string{}
		for _, i := range readGuixInstalled(out) {
			if have := newest[i.name]; have == "" || releaseNewer(i.current, have) {
				newest[i.name] = i.current
			}
		}
		for n := range items {
			if v := newest[items[n].name]; v != "" && releaseNewer(v, items[n].current) {
				items[n].latest = v
			}
		}
		return items, nil
	},
	upgrade: func(ctx context.Context, t *toolProvider, at toolPlace, name string) error {
		_, err := t.run(ctx, at, toolLong, nil, at.bin, "package", "--upgrade", "^"+regexp.QuoteMeta(name)+"$")
		return err
	},
	remove: func(ctx context.Context, t *toolProvider, at toolPlace, name string) (string, error) {
		return t.run(ctx, at, toolSlow, nil, at.bin, "package", "--remove", name)
	},
	install: func(ctx context.Context, t *toolProvider, at toolPlace, name, version string) (string, error) {
		return t.run(ctx, at, toolLong, nil, at.bin, "package", "--install", atVersion(name, "@", version))
	},
	back: func(ctx context.Context, t *toolProvider, at toolPlace) (string, error) {
		return t.run(ctx, at, toolSlow, nil, at.bin, "package", "--roll-back")
	},
}

// readGuixInstalled reads the tab-separated lists; the version is in
// "current".
func readGuixInstalled(out string) (items []toolItem) {
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "\t")
		if len(f) >= 3 && toolItemName.MatchString(f[0]) && toolVersion.MatchString(f[1]) {
			items = append(items, toolItem{name: f[0], current: f[1]})
		}
	}
	return items
}
