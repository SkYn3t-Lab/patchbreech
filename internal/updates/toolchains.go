// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// Programs that a language's own tool installed (pipx, uv, npm, cargo, go,
// gem, rustup and pip). Most belong to one person and live under that
// person's home folder. They are listed per person, under a name such as
// "black (alice)", and the person's own tool is always run as that person,
// never as root in somebody's home folder.
//
// This covers Linux, macOS and FreeBSD. Windows has its own way of acting as
// a person, which these do not use yet.

// toolSpec is what differs from one tool to the next.
type toolSpec struct {
	kind string
	// places lists where this tool has something installed. It looks at
	// files only, so that a machine without the tool costs next to nothing.
	places func(t *toolProvider) []toolPlace
	// list asks the tool what is installed there and what is newer.
	list func(ctx context.Context, t *toolProvider, at toolPlace) ([]toolItem, error)
	// upgrade installs the newest version of one item.
	upgrade func(ctx context.Context, t *toolProvider, at toolPlace, name string) error
	// remove takes one item off; nil when the tool cannot.
	remove func(ctx context.Context, t *toolProvider, at toolPlace, name string) (string, error)
	// install puts one item on, at a version or, with none, the newest.
	install func(ctx context.Context, t *toolProvider, at toolPlace, name, version string) (string, error)
	// back undoes the last change to a place; nil when the tool cannot.
	back func(ctx context.Context, t *toolProvider, at toolPlace) (string, error)
}

// toolPlace is one installation of a tool: a person's, or the machine's when
// who is empty.
type toolPlace struct {
	who, home string
	// bin is the tool's program; empty when no program was found.
	bin string
	// dir is what the tool keeps there, where it matters (a prefix, a
	// gem folder, a site-packages folder).
	dir string
}

type toolItem struct {
	name, current, latest, blocked string
}

// toolProvider is one of these tools as a kind of update.
type toolProvider struct {
	spec  *toolSpec
	x     hostos.Executor
	proxy string
	// root is put before the system's folders; homes and asOwner are what
	// homeFolders and runAsOwner are. Tests set all three.
	root    string
	homes   func() []string
	asOwner func(ctx context.Context, home string, env []string, name string, args ...string) (string, error)
	// found is what the last Scan listed, for Software.
	found []model.Package
}

func toolProviders(x hostos.Executor, proxy string) []Provider {
	var out []Provider
	for _, spec := range []*toolSpec{pipxSpec, uvSpec, npmSpec, cargoSpec, goSpec, gemSpec, rustupSpec, pipSpec,
		nixSpec, guixSpec, editorSpec} {
		out = append(out, &toolProvider{spec: spec, x: x, proxy: proxy, homes: homeFolders, asOwner: runAsOwner})
	}
	return out
}

func (t *toolProvider) Name() string { return t.spec.kind }

func (t *toolProvider) Present(context.Context) bool {
	return runtime.GOOS != "windows" && len(t.spec.places(t)) > 0
}

// most is the longest list of items that is read from one place.
const toolMost = 2000

// run runs a tool's program in a place, with a time limit: as the person the
// place belongs to, and otherwise as the agent. env are "NAME=value" words.
// What a tool prints past 4 MiB is not read.
func (t *toolProvider) run(ctx context.Context, at toolPlace, limit time.Duration, env []string, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	// The tool's own folder goes first, so that npm finds node and cargo
	// finds rustc.
	env = append([]string{"PATH=" + filepath.Dir(name) + string(os.PathListSeparator) + os.Getenv("PATH")}, env...)
	if t.proxy != "" {
		env = append(env, "HTTPS_PROXY="+t.proxy, "HTTP_PROXY="+t.proxy)
	}
	var out string
	var err error
	if at.who == "" {
		out, err = t.x.Run(ctx, "env", append(append(env, name), args...)...)
	} else {
		out, err = t.asOwner(ctx, at.home, env, name, args...)
	}
	if len(out) > 4<<20 {
		out = out[:4<<20]
	}
	return out, err
}

// named is how an item of a place is listed: with whose it is.
func (at toolPlace) named(name string) string {
	if at.who == "" {
		return name
	}
	return name + " (" + at.who + ")"
}

// Scan asks each installation. One that cannot be asked gets its own
// sentence and does not stop the others.
func (t *toolProvider) Scan(ctx context.Context) ([]model.Update, error) {
	var found []model.Update
	var software []model.Package
	var failures []string
	for _, at := range t.spec.places(t) {
		who := at.who
		if who == "" {
			who = "the whole machine"
		}
		if at.bin == "" {
			failures = append(failures, fmt.Sprintf("%s: there are %s programs, but the %s program itself was not found, so nothing can be checked", who, t.spec.kind, t.spec.kind))
			continue
		}
		items, err := t.spec.list(ctx, t, at)
		if err != nil {
			failures = append(failures, who+": "+err.Error())
		}
		if len(items) > toolMost {
			items = items[:toolMost]
		}
		for _, i := range items {
			current := text.Clip(i.current, 100)
			software = append(software, model.Package{Kind: t.spec.kind, Name: text.Clip(at.named(i.name), 255), Version: current})
			if i.latest == "" || i.latest == i.current || len(i.latest) > 100 {
				continue
			}
			found = append(found, model.Update{Provider: t.spec.kind, Name: text.Clip(at.named(i.name), 255), Current: current, Target: i.latest, Blocked: i.blocked})
		}
	}
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	sort.Slice(software, func(a, b int) bool { return software[a].Name < software[b].Name })
	t.found = software
	if len(failures) > 0 {
		return found, errors.New(t.spec.kind + " could not be checked everywhere. " + strings.Join(failures, "; "))
	}
	return found, nil
}

// Software lists what the last Scan saw installed.
func (t *toolProvider) Software(context.Context) []model.Package { return t.found }

// toolItemName is what a package of any of these tools can be called, with
// the scope npm puts in front. None of it reads as an option.
var toolItemName = regexp.MustCompile(`^(@[A-Za-z0-9][A-Za-z0-9._-]*/)?[A-Za-z0-9][A-Za-z0-9._+-]*$`)

var toolVersion = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)

// placeOf finds the installation and the item a listed name stands for.
func (t *toolProvider) placeOf(listed string) (toolPlace, string, error) {
	name, who := listed, ""
	if i := strings.LastIndex(listed, " ("); i > 0 && strings.HasSuffix(listed, ")") {
		name, who = listed[:i], listed[i+2:len(listed)-1]
	}
	if !toolItemName.MatchString(name) {
		return toolPlace{}, "", fmt.Errorf("%q does not name a program of %s", name, t.spec.kind)
	}
	for _, at := range t.spec.places(t) {
		if at.who == who && at.bin != "" {
			return at, name, nil
		}
	}
	if who == "" {
		who = "the whole machine"
	}
	return toolPlace{}, "", fmt.Errorf("%s is no longer there for %s", t.spec.kind, who)
}

// Apply upgrades each named item where it is.
func (t *toolProvider) Apply(ctx context.Context, updates []model.Update) error {
	var first error
	for _, u := range updates {
		at, name, err := t.placeOf(u.Name)
		if err == nil {
			err = t.spec.upgrade(Joined(ctx), t, at, name)
		}
		if err != nil && first == nil {
			first = fmt.Errorf("%s: %w", u.Name, err)
		}
	}
	return first
}

// Removes reports that what this tool installed is this one's to take off.
func (t *toolProvider) Removes(kind string) bool { return t.spec.remove != nil && kind == t.spec.kind }

func (t *toolProvider) Remove(ctx context.Context, r Removal) (string, error) {
	at, name, err := t.placeOf(r.Name)
	if err != nil {
		return "", err
	}
	return t.spec.remove(Joined(ctx), t, at, name)
}

// PutBack installs it again, at the version asked for when one is.
func (t *toolProvider) PutBack(ctx context.Context, r Removal) (string, error) {
	at, name, err := t.placeOf(r.Name)
	if err != nil {
		return "", err
	}
	if r.Version != "" && !toolVersion.MatchString(r.Version) {
		return "", fmt.Errorf("%q is no version", r.Version)
	}
	return t.spec.install(Joined(ctx), t, at, name, r.Version)
}

// Downgrade undoes the last change of the place the item is in, for the
// tools that can.
func (t *toolProvider) Downgrade(ctx context.Context, r Removal) (string, error) {
	at, _, err := t.placeOf(r.Name)
	if err != nil {
		return "", err
	}
	if t.spec.back == nil {
		return "", errors.New("programs of this kind cannot be taken back to an earlier version from here")
	}
	return t.spec.back(Joined(ctx), t, at)
}

// exists says whether there is something at a path.
func exists(path string) bool {
	_, err := os.Lstat(path)
	return !errors.Is(err, fs.ErrNotExist) && err == nil
}

// firstProgram is the first of the paths that is a program, or nothing.
func firstProgram(paths ...string) string {
	for _, p := range paths {
		if at, err := os.Stat(p); err == nil && at.Mode().IsRegular() && at.Mode()&0o111 != 0 {
			return p
		}
	}
	return ""
}

// system are the usual folders for a program installed for the whole
// machine, under the test's root when there is one.
func (t *toolProvider) system(name string) []string {
	var out []string
	for _, dir := range []string{"/usr/local/bin", "/usr/bin", "/opt/homebrew/bin", "/home/linuxbrew/.linuxbrew/bin"} {
		out = append(out, t.root+dir+"/"+name)
	}
	return out
}

// eachHome is the places of people who have any of the marked folders, with
// the program found first among their own paths and then the machine's.
func (t *toolProvider) eachHome(name string, own []string, marks ...string) []toolPlace {
	var out []toolPlace
	for _, home := range t.homes() {
		if !slices.ContainsFunc(marks, func(m string) bool { return exists(filepath.Join(home, m)) }) {
			continue
		}
		var paths []string
		for _, dir := range own {
			paths = append(paths, filepath.Join(home, dir, name))
		}
		out = append(out, toolPlace{who: filepath.Base(home), home: home, bin: firstProgram(append(paths, t.system(name)...)...)})
	}
	return out
}
