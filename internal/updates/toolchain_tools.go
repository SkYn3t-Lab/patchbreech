// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

const (
	toolQuick = 2 * time.Minute
	toolSlow  = 10 * time.Minute
	toolLong  = time.Hour
)

// pinned versions are written as "name==1.2" by Python's tools and
// "name@1.2" by npm.
func atVersion(name, sep, version string) string {
	if version == "" {
		return name
	}
	return name + sep + version
}

// pythonName is how Python compares package names: case, "_", "." and "-"
// make no difference.
func pythonName(s string) string {
	return strings.NewReplacer("_", "-", ".", "-").Replace(strings.ToLower(s))
}

type pipPackage struct {
	Name      string `json:"name"`
	Version   string `json:"version"`
	Installer string `json:"installer"` // with --verbose
	Latest    string `json:"latest_version"`
}

// readPipList reads "pip list --format=json", with or without --outdated.
func readPipList(out string) (list []pipPackage, err error) {
	if i := strings.IndexByte(out, '['); i > 0 {
		out = out[i:]
	}
	if strings.TrimSpace(out) == "" {
		return nil, nil
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		return nil, errors.New("what pip printed is not the JSON it documents: " + err.Error())
	}
	return list, nil
}

// pipx: "pipx list --json" (spec version 0.1, pipx's list_packages.py) and
// pip in each environment through "pipx runpip" for what is newer.

var pipxSpec = &toolSpec{
	kind: "pipx",
	places: func(t *toolProvider) []toolPlace {
		return t.eachHome("pipx", []string{".local/bin"}, ".local/share/pipx/venvs", ".local/pipx/venvs")
	},
	list: func(ctx context.Context, t *toolProvider, at toolPlace) ([]toolItem, error) {
		out, err := t.run(ctx, at, toolQuick, nil, at.bin, "list", "--json")
		if err != nil && !strings.Contains(out, "venvs") {
			return nil, err
		}
		items, venvs, err := readPipxList(out)
		if err != nil {
			return nil, err
		}
		var failures []error
		for i := range items {
			out, err := t.run(ctx, at, toolQuick, nil, at.bin, "runpip", venvs[i], "list", "--outdated", "--format=json")
			newer, perr := readPipList(out)
			if err = errors.Join(err, perr); err != nil {
				failures = append(failures, fmt.Errorf("%s: %w", items[i].name, err))
				continue
			}
			for _, p := range newer {
				if pythonName(p.Name) == pythonName(items[i].name) {
					items[i].latest = p.Latest
				}
			}
		}
		return items, errors.Join(failures...)
	},
	upgrade: func(ctx context.Context, t *toolProvider, at toolPlace, name string) error {
		_, err := t.run(ctx, at, toolLong, nil, at.bin, "upgrade", name)
		return err
	},
	remove: func(ctx context.Context, t *toolProvider, at toolPlace, name string) (string, error) {
		return t.run(ctx, at, toolSlow, nil, at.bin, "uninstall", name)
	},
	install: func(ctx context.Context, t *toolProvider, at toolPlace, name, version string) (string, error) {
		return t.run(ctx, at, toolLong, nil, at.bin, "install", atVersion(name, "==", version))
	},
}

// readPipxList gives each environment's main program and the environment's
// name, which is what runpip and upgrade take and may carry a suffix.
func readPipxList(out string) (items []toolItem, venvs []string, err error) {
	if i := strings.IndexByte(out, '{'); i > 0 {
		out = out[i:]
	}
	var list struct {
		Venvs map[string]struct {
			Metadata struct {
				Main struct {
					Version string `json:"package_version"`
					Pinned  bool   `json:"pinned"`
				} `json:"main_package"`
			} `json:"metadata"`
		} `json:"venvs"`
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		return nil, nil, errors.New("what pipx printed is not the JSON it documents: " + err.Error())
	}
	for name := range list.Venvs {
		if toolItemName.MatchString(name) {
			venvs = append(venvs, name)
		}
	}
	sort.Strings(venvs)
	if len(venvs) > toolMost {
		venvs = venvs[:toolMost]
	}
	for _, name := range venvs {
		main := list.Venvs[name].Metadata.Main
		i := toolItem{name: name, current: main.Version}
		if main.Pinned {
			i.blocked = fmt.Sprintf("pinned in pipx; \"pipx unpin %s\" releases it", name)
		}
		items = append(items, i)
	}
	return items, venvs, nil
}

// uv: "uv tool list --outdated" prints "name v1.0.0 [latest: 1.1.0]" for
// each tool that is behind, followed by its programs ("- name").

var uvSpec = &toolSpec{
	kind: "uv",
	places: func(t *toolProvider) []toolPlace {
		return t.eachHome("uv", []string{".local/bin", ".cargo/bin"}, ".local/share/uv/tools")
	},
	list: func(ctx context.Context, t *toolProvider, at toolPlace) ([]toolItem, error) {
		// With the constraints each tool was installed with; a uv older than
		// that option is asked without it.
		all, err := t.run(ctx, at, toolQuick, nil, at.bin, "tool", "list", "--show-version-specifiers")
		if err != nil {
			if all, err = t.run(ctx, at, toolQuick, nil, at.bin, "tool", "list"); err != nil {
				return nil, err
			}
		}
		newer, err := t.run(ctx, at, toolSlow, nil, at.bin, "tool", "list", "--outdated")
		return readUvList(all, newer), err
	},
	upgrade: func(ctx context.Context, t *toolProvider, at toolPlace, name string) error {
		_, err := t.run(ctx, at, toolLong, nil, at.bin, "tool", "upgrade", name)
		return err
	},
	remove: func(ctx context.Context, t *toolProvider, at toolPlace, name string) (string, error) {
		return t.run(ctx, at, toolSlow, nil, at.bin, "tool", "uninstall", name)
	},
	install: func(ctx context.Context, t *toolProvider, at toolPlace, name, version string) (string, error) {
		return t.run(ctx, at, toolLong, nil, at.bin, "tool", "install", atVersion(name, "==", version))
	},
}

var (
	uvLine     = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9._-]*) v([A-Za-z0-9.+!_-]+)`)
	uvLatest   = regexp.MustCompile(`\[latest: ([A-Za-z0-9.+!_-]+)\]`)
	uvRequired = regexp.MustCompile(`\[required: ([^\]]+)\]`)
)

// uvHeld is said of a tool installed with a version constraint, such as
// "black<24.3.0": "uv tool upgrade" keeps to it, and "uv tool install" again
// replaces it (uv's documentation, "Upgrading tools"). "uv tool list
// --show-version-specifiers" prints it as " [required: <24.3.0]".
func uvHeld(name, required string) string {
	return fmt.Sprintf("installed as %s%s, which uv keeps to; \"uv tool install %s@latest\" as that person moves it", name, required, name)
}

func readUvList(all, newer string) []toolItem {
	latest := map[string]string{}
	for _, line := range strings.Split(newer, "\n") {
		if m, l := uvLine.FindStringSubmatch(line), uvLatest.FindStringSubmatch(line); m != nil && l != nil {
			latest[m[1]] = l[1]
		}
	}
	var items []toolItem
	for _, line := range strings.Split(all, "\n") {
		if m := uvLine.FindStringSubmatch(line); m != nil {
			i := toolItem{name: m[1], current: m[2], latest: latest[m[1]]}
			if r := uvRequired.FindStringSubmatch(line); r != nil && i.latest != "" {
				i.blocked = uvHeld(i.name, strings.TrimSpace(r[1]))
			}
			items = append(items, i)
		}
	}
	return items
}

// npm: global packages, with "npm ls" and "npm outdated" (npm's pages
// npm-ls and npm-outdated). at.dir is the prefix. The machine's prefix is
// /usr/local; what is under /usr/lib belongs to the system's own packages.

var npmSpec = &toolSpec{
	kind: "npm",
	places: func(t *toolProvider) []toolPlace {
		var out []toolPlace
		if all, _ := filepath.Glob(t.root + "/usr/local/lib/node_modules/*"); slices.ContainsFunc(all, func(p string) bool {
			return filepath.Base(p) != "corepack" && filepath.Base(p) != "npm"
		}) {
			out = append(out, toolPlace{bin: firstProgram(t.system("npm")...), dir: t.root + "/usr/local"})
		}
		for _, home := range t.homes() {
			for _, prefix := range []string{".npm-global", ".local"} {
				if all, _ := filepath.Glob(filepath.Join(home, prefix, "lib/node_modules/*")); len(all) > 0 {
					out = append(out, toolPlace{who: filepath.Base(home), home: home, dir: filepath.Join(home, prefix),
						bin: firstProgram(append([]string{filepath.Join(home, prefix, "bin/npm")}, t.system("npm")...)...)})
					break
				}
			}
		}
		return out
	},
	list: func(ctx context.Context, t *toolProvider, at toolPlace) ([]toolItem, error) {
		have, herr := t.run(ctx, at, toolQuick, nil, at.bin, "ls", "-g", "--prefix", at.dir, "--depth=0", "--json")
		// npm ends with 1 when something is outdated, so the JSON decides.
		newer, nerr := t.run(ctx, at, toolSlow, nil, at.bin, "outdated", "-g", "--prefix", at.dir, "--json")
		return readNpm(have, herr, newer, nerr)
	},
	upgrade: func(ctx context.Context, t *toolProvider, at toolPlace, name string) error {
		_, err := t.run(ctx, at, toolLong, nil, at.bin, "install", "-g", "--prefix", at.dir, name+"@latest")
		return err
	},
	remove: func(ctx context.Context, t *toolProvider, at toolPlace, name string) (string, error) {
		return t.run(ctx, at, toolSlow, nil, at.bin, "uninstall", "-g", "--prefix", at.dir, name)
	},
	install: func(ctx context.Context, t *toolProvider, at toolPlace, name, version string) (string, error) {
		return t.run(ctx, at, toolLong, nil, at.bin, "install", "-g", "--prefix", at.dir, atVersion(name, "@", version))
	},
}

func readNpm(have string, herr error, newer string, nerr error) ([]toolItem, error) {
	var list struct {
		Dependencies map[string]struct {
			Version string `json:"version"`
		} `json:"dependencies"`
	}
	if err := json.Unmarshal([]byte(have), &list); err != nil {
		return nil, errors.Join(herr, errors.New("what npm ls printed is not the JSON it documents"))
	}
	latest := map[string]struct {
		Latest string `json:"latest"`
	}{}
	var err error
	if strings.TrimSpace(newer) == "" {
		err = nerr
	} else if jerr := json.Unmarshal([]byte(newer), &latest); jerr != nil {
		err = errors.Join(nerr, errors.New("what npm outdated printed is not the JSON it documents"))
	}
	var items []toolItem
	for name, p := range list.Dependencies {
		if toolItemName.MatchString(name) {
			items = append(items, toolItem{name: name, current: p.Version, latest: latest[name].Latest})
		}
	}
	sort.Slice(items, func(a, b int) bool { return items[a].name < items[b].name })
	return items, err
}

// cargo: "cargo install --list" for what is there and "cargo search" for the
// newest version on the registry (Cargo's pages cargo-install, cargo-search).

var cargoSpec = &toolSpec{
	kind: "cargo",
	places: func(t *toolProvider) []toolPlace {
		return t.eachHome("cargo", []string{".cargo/bin"}, ".cargo/.crates.toml")
	},
	list: func(ctx context.Context, t *toolProvider, at toolPlace) ([]toolItem, error) {
		out, err := t.run(ctx, at, toolQuick, nil, at.bin, "install", "--list")
		if err != nil {
			return nil, err
		}
		items := readCargoList(out)
		var failures []error
		for i := range items {
			if i == 100 {
				failures = append(failures, fmt.Errorf("only the first 100 of %d crates were looked up", len(items)))
				break
			}
			out, err := t.run(ctx, at, toolQuick, nil, at.bin, "search", "--limit", "1", items[i].name)
			if err != nil {
				failures = append(failures, fmt.Errorf("%s: %w", items[i].name, err))
				break // the registry cannot be reached: one sentence is enough
			}
			items[i].latest = readCargoSearch(out, items[i].name)
		}
		return items, errors.Join(failures...)
	},
	upgrade: func(ctx context.Context, t *toolProvider, at toolPlace, name string) error {
		_, err := t.run(ctx, at, toolLong, nil, at.bin, "install", name)
		return err
	},
	remove: func(ctx context.Context, t *toolProvider, at toolPlace, name string) (string, error) {
		return t.run(ctx, at, toolSlow, nil, at.bin, "uninstall", name)
	},
	install: func(ctx context.Context, t *toolProvider, at toolPlace, name, version string) (string, error) {
		args := []string{"install", name}
		if version != "" {
			args = append(args, "--version", version)
		}
		return t.run(ctx, at, toolLong, nil, at.bin, args...)
	},
}

// "cargo install --list" prints "name vVERSION:", with the source in brackets
// before the colon when the crate is not from crates.io (Cargo's source,
// install_list in cargo_install.rs and Display for PackageId). Such a crate is
// left out: no registry has its newest version.
var cargoLine = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9_-]*) v([A-Za-z0-9.+-]+):\s*$`)

func readCargoList(out string) (items []toolItem) {
	for _, line := range strings.Split(out, "\n") {
		if m := cargoLine.FindStringSubmatch(line); m != nil {
			items = append(items, toolItem{name: m[1], current: m[2]})
		}
	}
	return items
}

// readCargoSearch takes the version of the crate of exactly that name from
// a line such as `ripgrep = "14.1.1"    # description`. A version with a
// hyphen is a test version and is not offered.
func readCargoSearch(out, name string) string {
	for _, line := range strings.Split(out, "\n") {
		rest, ok := strings.CutPrefix(line, name+` = "`)
		if !ok {
			continue
		}
		version, _, _ := strings.Cut(rest, `"`)
		if toolVersion.MatchString(version) && !strings.Contains(version, "-") {
			return version
		}
	}
	return ""
}

// go: the programs in $HOME/go/bin carry the module they were built from, which
// "go version -m" prints, and "go list -m" names a module's newest version
// (the pages of the go command). Go has no uninstall.

var goSpec = &toolSpec{
	kind: "go",
	places: func(t *toolProvider) []toolPlace {
		var out []toolPlace
		for _, home := range t.homes() {
			dir := filepath.Join(home, "go/bin")
			if all, _ := filepath.Glob(dir + "/*"); len(all) > 0 {
				out = append(out, toolPlace{who: filepath.Base(home), home: home, dir: dir,
					bin: firstProgram(append([]string{t.root + "/usr/local/go/bin/go"}, t.system("go")...)...)})
			}
		}
		return out
	},
	list: func(ctx context.Context, t *toolProvider, at toolPlace) ([]toolItem, error) {
		built, err := goBuilt(ctx, t, at)
		if err != nil && len(built) == 0 {
			return nil, err
		}
		var items []toolItem
		var failures []error
		for _, b := range built {
			i := toolItem{name: b.file, current: b.version}
			out, err := t.run(ctx, at, toolQuick, nil, at.bin, "list", "-m", "-f", "{{.Version}}", b.module+"@latest")
			if v := strings.TrimSpace(out); err != nil {
				failures = append(failures, fmt.Errorf("%s: %w", b.file, err))
			} else if toolVersion.MatchString(v) {
				i.latest = v
			}
			items = append(items, i)
		}
		return items, errors.Join(failures...)
	},
	upgrade: func(ctx context.Context, t *toolProvider, at toolPlace, name string) error {
		return goInstall(ctx, t, at, name, "latest")
	},
	install: func(ctx context.Context, t *toolProvider, at toolPlace, name, version string) (string, error) {
		if version == "" {
			version = "latest"
		}
		return "", goInstall(ctx, t, at, name, version)
	},
}

type goProgram struct{ file, path, module, version string }

func goBuilt(ctx context.Context, t *toolProvider, at toolPlace) ([]goProgram, error) {
	all, _ := filepath.Glob(at.dir + "/*")
	if len(all) > 200 {
		all = all[:200]
	}
	out, err := t.run(ctx, at, toolQuick, nil, at.bin, append([]string{"version", "-m"}, all...)...)
	return readGoVersion(out), err
}

var goModule = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._~-]*(/[A-Za-z0-9._~-]+)+$`)

// readGoVersion reads "go version -m": a line "file: go1.x", then lines
// "\tpath\tmodule/cmd" and "\tmod\tmodule\tversion\tsum" (the go command's
// source, version.go, and BuildInfo.String in runtime/debug). A program built
// from a folder has the version "(devel)" and is left out.
func readGoVersion(out string) (found []goProgram) {
	var p goProgram
	keep := func() {
		if goModule.MatchString(p.path) && goModule.MatchString(p.module) && toolVersion.MatchString(p.version) && toolItemName.MatchString(p.file) {
			found = append(found, p)
		}
		p = goProgram{}
	}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "\t")
		switch {
		case !strings.HasPrefix(line, "\t"):
			if file, _, ok := strings.Cut(line, ": "); ok {
				keep()
				p.file = filepath.Base(file)
			}
		case len(f) > 2 && f[1] == "path":
			p.path = f[2]
		case len(f) > 3 && f[1] == "mod":
			p.module, p.version = f[2], f[3]
		}
	}
	keep()
	return found
}

func goInstall(ctx context.Context, t *toolProvider, at toolPlace, name, version string) error {
	built, err := goBuilt(ctx, t, at)
	i := slices.IndexFunc(built, func(p goProgram) bool { return p.file == name })
	if i < 0 {
		return errors.Join(err, fmt.Errorf("%s in %s does not say which Go module it was built from", name, at.dir))
	}
	_, err = t.run(ctx, at, toolLong, []string{"GOBIN=" + at.dir}, at.bin, "install", built[i].path+"@"+version)
	return err
}

// gem: the gems a person installed for themselves. GEM_HOME and GEM_PATH are
// set to their folder, so that the system's gems are neither listed nor
// touched (the RubyGems command reference: list, outdated, update,
// uninstall). at.dir is that folder.

var gemSpec = &toolSpec{
	kind: "gem",
	places: func(t *toolProvider) []toolPlace {
		var out []toolPlace
		for _, home := range t.homes() {
			for _, under := range []string{".local/share/gem/ruby/*", ".gem/ruby/*"} {
				dirs, _ := filepath.Glob(filepath.Join(home, under))
				for _, dir := range dirs {
					if specs, _ := filepath.Glob(dir + "/specifications/*.gemspec"); len(specs) == 0 {
						continue
					}
					// Two Ruby versions of one person share a name: the
					// newest folder is the one that is looked after.
					place := toolPlace{who: filepath.Base(home), home: home, dir: dir, bin: firstProgram(t.system("gem")...)}
					if n := len(out); n > 0 && out[n-1].home == home {
						out[n-1] = place
					} else {
						out = append(out, place)
					}
				}
			}
		}
		return out
	},
	list: func(ctx context.Context, t *toolProvider, at toolPlace) ([]toolItem, error) {
		have, err := gemRun(ctx, t, at, toolQuick, "list", "--local")
		if err != nil {
			return nil, err
		}
		newer, err := gemRun(ctx, t, at, toolSlow, "outdated")
		return readGem(have, newer), err
	},
	upgrade: func(ctx context.Context, t *toolProvider, at toolPlace, name string) error {
		_, err := gemRun(ctx, t, at, toolLong, "update", name)
		return err
	},
	remove: func(ctx context.Context, t *toolProvider, at toolPlace, name string) (string, error) {
		return gemRun(ctx, t, at, toolSlow, "uninstall", "--all", "--executables", name)
	},
	install: func(ctx context.Context, t *toolProvider, at toolPlace, name, version string) (string, error) {
		args := []string{"install", name}
		if version != "" {
			args = append(args, "--version", version)
		}
		return gemRun(ctx, t, at, toolLong, args...)
	},
}

func gemRun(ctx context.Context, t *toolProvider, at toolPlace, limit time.Duration, args ...string) (string, error) {
	return t.run(ctx, at, limit, []string{"GEM_HOME=" + at.dir, "GEM_PATH=" + at.dir}, at.bin, args...)
}

var (
	gemListed   = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9._-]*) \((?:default: )?([A-Za-z0-9._-]+)`)
	gemOutdated = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9._-]*) \(([A-Za-z0-9._-]+) < ([A-Za-z0-9._-]+)\)`)
)

// readGem reads "gem list" ("name (2.0, 1.0)", newest first, with "default: "
// before a version that came with Ruby) and "gem outdated" ("name (1.0 < 2.0)")
// (RubyGems' source, query_utils.rb and outdated_command.rb).
func readGem(have, newer string) (items []toolItem) {
	latest := map[string]string{}
	for _, line := range strings.Split(newer, "\n") {
		if m := gemOutdated.FindStringSubmatch(line); m != nil {
			latest[m[1]] = m[3]
		}
	}
	for _, line := range strings.Split(have, "\n") {
		if m := gemListed.FindStringSubmatch(line); m != nil {
			items = append(items, toolItem{name: m[1], current: m[2], latest: latest[m[1]]})
		}
	}
	return items
}

// rustup: "rustup check" says for each toolchain, and for rustup itself,
// "NAME - update available: OLD -> NEW" or "NAME - up to date: VERSION",
// and ends with status 100 when something is behind (rustup's source,
// src/cli/rustup_mode.rs).

var rustupSpec = &toolSpec{
	kind: "rustup",
	places: func(t *toolProvider) []toolPlace {
		return t.eachHome("rustup", []string{".cargo/bin"}, ".rustup/toolchains")
	},
	list: func(ctx context.Context, t *toolProvider, at toolPlace) ([]toolItem, error) {
		out, err := t.run(ctx, at, toolSlow, nil, at.bin, "check")
		items := readRustupCheck(out)
		if len(items) > 0 && exitCode(err) == 100 {
			err = nil
		}
		return items, err
	},
	upgrade: func(ctx context.Context, t *toolProvider, at toolPlace, name string) error {
		args := []string{"update", "--no-self-update", name}
		if name == "rustup" {
			args = []string{"self", "update"}
		}
		_, err := t.run(ctx, at, toolLong, nil, at.bin, args...)
		return err
	},
	remove: func(ctx context.Context, t *toolProvider, at toolPlace, name string) (string, error) {
		if name == "rustup" {
			return "", errors.New("rustup itself is not uninstalled from here: run \"rustup self uninstall\" as that person")
		}
		return t.run(ctx, at, toolSlow, nil, at.bin, "toolchain", "uninstall", name)
	},
	install: func(ctx context.Context, t *toolProvider, at toolPlace, name, _ string) (string, error) {
		return t.run(ctx, at, toolLong, nil, at.bin, "toolchain", "install", name)
	},
}

var rustupLine = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9._-]*) - (?i:(update available|up to date))\s*:\s*([0-9][A-Za-z0-9.+-]*)(?:.*?-> ([0-9][A-Za-z0-9.+-]*))?`)

func readRustupCheck(out string) (items []toolItem) {
	for _, line := range strings.Split(out, "\n") {
		if m := rustupLine.FindStringSubmatch(line); m != nil {
			items = append(items, toolItem{name: m[1], current: m[3], latest: m[4]})
		}
	}
	return items
}

// pip: only packages outside what the system manages. A Python that says it
// is managed, with a file EXTERNALLY-MANAGED in its library folder (PEP 668,
// "Externally Managed Environments"), is left alone and the reason is said.
// For a person at.dir is their site-packages folder and at.bin the Python of
// its version; the machine's is a Python under /usr/local.

const pipManaged = "this Python is managed by the system (it has the file EXTERNALLY-MANAGED, PEP 668), so pip is not let change its packages; install the program with pipx instead, or with the system's package manager"

const pythonIsManaged = `import os,sysconfig
print(os.path.exists(os.path.join(sysconfig.get_path("stdlib"),"EXTERNALLY-MANAGED")))`

var pipSpec = &toolSpec{
	kind: "pip",
	places: func(t *toolProvider) []toolPlace {
		var out []toolPlace
		local, _ := filepath.Glob(t.root + "/usr/local/lib/python3*/site-packages/*.dist-info")
		for _, p := range local {
			if version := filepath.Base(filepath.Dir(filepath.Dir(p))); !strings.HasPrefix(filepath.Base(p), "pip-") && byPip(p) {
				out = append(out, toolPlace{bin: firstProgram(t.root + "/usr/local/bin/" + version), dir: filepath.Dir(p)})
				break
			}
		}
		for _, home := range t.homes() {
			dirs, _ := filepath.Glob(filepath.Join(home, ".local/lib/python3*/site-packages"))
			// The newest Python of a person is the one looked after.
			slices.SortFunc(dirs, func(a, b string) int { return pythonMinor(b) - pythonMinor(a) })
			for _, dir := range dirs {
				if any, _ := filepath.Glob(dir + "/*.dist-info"); len(any) == 0 {
					continue
				}
				version := filepath.Base(filepath.Dir(dir))
				out = append(out, toolPlace{who: filepath.Base(home), home: home, dir: dir,
					bin: firstProgram(t.root+"/usr/local/bin/"+version, t.root+"/usr/bin/"+version)})
				break
			}
		}
		return out
	},
	list: func(ctx context.Context, t *toolProvider, at toolPlace) ([]toolItem, error) {
		managed, err := t.run(ctx, at, toolQuick, nil, at.bin, "-c", pythonIsManaged)
		if err != nil {
			return nil, err
		}
		blocked := ""
		if strings.TrimSpace(managed) == "True" {
			if at.who == "" {
				return nil, nil // the system's own: its packages say what is new
			}
			blocked = pipManaged
		}
		words := []string{"list"}
		if at.who == "" {
			words = append(words, "--verbose") // says who installed each
		}
		have, err := pipRun(ctx, t, at, toolQuick, words...)
		if err != nil {
			return nil, err
		}
		installed, err := readPipList(have)
		if err != nil {
			return nil, err
		}
		newer, err := pipRun(ctx, t, at, toolSlow, "list", "--outdated")
		if err != nil {
			return nil, err
		}
		outdated, err := readPipList(newer)
		latest := map[string]string{}
		for _, p := range outdated {
			latest[p.Name] = p.Latest
		}
		var items []toolItem
		for _, p := range installed {
			if toolItemName.MatchString(p.Name) && (at.who != "" || p.Installer == "pip") {
				items = append(items, toolItem{p.Name, p.Version, latest[p.Name], blocked})
			}
		}
		return items, err
	},
	upgrade: func(ctx context.Context, t *toolProvider, at toolPlace, name string) error {
		_, err := pipRun(ctx, t, at, toolLong, "install", "--upgrade", name)
		return err
	},
	remove: func(ctx context.Context, t *toolProvider, at toolPlace, name string) (string, error) {
		return pipRun(ctx, t, at, toolSlow, "uninstall", "--yes", name)
	},
	install: func(ctx context.Context, t *toolProvider, at toolPlace, name, version string) (string, error) {
		return pipRun(ctx, t, at, toolLong, "install", atVersion(name, "==", version))
	},
}

// byPip says whether pip put a package there, from the folder that describes
// it (PEP 376, INSTALLER). FreeBSD's own packages lie in the same place under
// /usr/local, and are its package manager's.
func byPip(distInfo string) bool {
	b, _ := os.ReadFile(filepath.Join(distInfo, "INSTALLER"))
	return strings.TrimSpace(string(b)) == "pip"
}

func pythonMinor(siteDir string) (n int) {
	fmt.Sscanf(filepath.Base(filepath.Dir(siteDir)), "python3.%d", &n)
	return n
}

// pipRun runs pip of the place's Python. A person's packages are asked for
// and installed with --user; "uninstall" takes no such option.
func pipRun(ctx context.Context, t *toolProvider, at toolPlace, limit time.Duration, args ...string) (string, error) {
	words := []string{"-m", "pip", args[0]}
	if at.who != "" && args[0] != "uninstall" {
		words = append(words, "--user")
	}
	words = append(words, args[1:]...)
	if args[0] == "list" {
		words = append(words, "--format=json")
	}
	words = append(words, "--disable-pip-version-check")
	return t.run(ctx, at, limit, nil, at.bin, words...)
}
