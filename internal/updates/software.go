// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// A job can install, uninstall and roll back software by name. What became
// of it is read from a list of what is installed, made after the tool ran:
// the tool's own word is not taken.

// removedState is the state of a program a job uninstalled.
const removedState = "removed"

// kindOfSource is the kind a list of installed software gives what comes from
// a source.
func kindOfSource(source string) string {
	switch source {
	case "dnf", "yum", "zypper":
		return "rpm"
	case "winget":
		return "windows"
	}
	return source
}

var (
	// aloneKernel matches the packages that are a kernel or its modules.
	aloneKernel = regexp.MustCompile(`(?i)^(linux|linux-(lts|zen|hardened|virt|rt|edge)|linux-(image|modules)(-.*)?|linux\d+\.\d+|[a-z-]+-kernel(-bin)?|[a-z-]+-sources|kernel(-(generic|huge|core|default|modules|modules-core|modules-extra|lts|longterm|uek|rt).*)?|FreeBSD-kernel.*)$`)
	// aloneNames are the package managers and the base of a system.
	aloneNames = map[string]bool{}
)

func init() {
	for _, name := range strings.Fields(`
		apt apt-get dpkg dnf dnf5 yum rpm rpm-libs libdnf libdnf5 zypper libzypp pacman libalpm apk-tools opkg pkg pkg_add pkgin pkg_install xbps portage slackpkg pkgtools snapd snap flatpak microsoft.appinstaller
		libapt-pkg6.0 libapt-pkg6.0t64 libapt-pkg7.0
		libc6 libc-bin glibc musl systemd systemd-sysv init sysvinit sysvinit-core openrc bash dash coreutils util-linux base-files base-passwd passwd login
		busybox filesystem setup alpine-base alpine-baselayout base freebsd-runtime core core18 core20 core22 core24 bare`) {
		aloneNames[name] = true
	}
}

// leftAlone says why a job leaves a name alone, or nothing.
func leftAlone(name string) string {
	bare := strings.ToLower(name)
	bare, _, _ = strings.Cut(bare, ":") // apt's architecture
	// Gentoo names a package with its category in front.
	if cat, rest, ok := strings.Cut(bare, "/"); ok && strings.Contains(cat, "-") {
		bare = rest
	}
	for _, arch := range []string{".x86_64", ".noarch", ".i686", ".aarch64", ".znver1"} {
		bare = strings.TrimSuffix(bare, arch)
	}
	switch {
	case strings.Contains(bare, "patchbreech"):
		return "A job does not change patchbreech itself, which updates itself."
	case aloneKernel.MatchString(bare):
		return "A job never installs, uninstalls or rolls back a kernel, which the machine may be running."
	case aloneNames[bare] || bare == "app installer":
		return name + " is part of the package manager or of the system's base, which a job does not change this way."
	}
	return ""
}

// softwareStep carries out one step on named software.
func softwareStep(ctx context.Context, s model.Step, h Host) (status string, items []model.ItemResult, output string) {
	refused := func(why string) (string, []model.ItemResult, string) { return "refused", nil, why }
	if err := (model.Action{Kind: s.Kind, Source: s.Source, Name: s.Package, Version: s.Version}).Fits(); err != nil {
		return refused(err.Error())
	}
	if why := leftAlone(s.Package); why != "" {
		return refused(why)
	}
	kind := kindOfSource(s.Source)
	var by Remover
	for _, r := range Removers(ctx, h.List) {
		if r.Name() == s.Source || (s.Source == kind || kind == "windows") && r.Removes(kind) {
			by = r
			break
		}
	}
	if by == nil {
		return "failed", nil, "This device has no " + s.Source + " that this agent can do that with."
	}
	find := func(list []model.Package) (model.Package, bool) {
		for _, p := range list {
			if p.Kind == kind && (p.Name == s.Package || kind == "windows" && (strings.EqualFold(p.ID, s.Package) || strings.EqualFold(p.Name, s.Package))) {
				return p, true
			}
		}
		return model.Package{}, false
	}
	list := h.Software(ctx)
	if len(list) == 0 {
		return "failed", nil, "What is installed could not be listed, so nothing was changed."
	}
	was, there := find(list)
	switch {
	case there && s.Kind == "install":
		if s.Version != "" && !sameVersion(s.Version, was.Version) {
			return "failed", nil, s.Package + " is installed already, at " + was.Version + ". To go back to an earlier version, use a rollback."
		}
		return "ok", nil, s.Package + " is installed already, at " + was.Version + ". Nothing was changed."
	case !there && s.Kind != "install":
		return "failed", nil, s.Package + " is not installed, so there is nothing to " + map[string]string{"uninstall": "uninstall", "rollback": "roll back"}[s.Kind] + "."
	}
	r := Removal{Kind: kind, Name: s.Package, ID: was.ID, Version: s.Version}
	if kind == "windows" && was.Name != "" {
		r.Name = was.Name
	}
	var said string
	var err error
	switch s.Kind {
	case "install":
		if kind == "windows" {
			r.ID = s.Package
		}
		said, err = by.PutBack(ctx, r)
	case "uninstall":
		said, err = Remove(ctx, []Remover{by}, r)
	case "rollback":
		if kind == "windows" && s.Version == "" {
			return "failed", nil, "Name the version to roll " + s.Package + " back to: nothing on the device says which was there before."
		}
		said, err = Rollback(ctx, []Remover{by}, r)
	}
	item := model.ItemResult{Provider: s.Source, Name: s.Package, From: was.Version, Status: "failed"}
	after := h.Software(ctx)
	now, is := find(after)
	why := ""
	if err != nil {
		why = err.Error()
	}
	switch {
	case len(after) == 0:
		item.Status, why = Unconfirmed, joinSentences(why, "What is installed could not be listed afterward.")
	case s.Kind == "uninstall" && !is:
		item.Status, why = removedState, ""
	case s.Kind == "uninstall":
		item.To = now.Version
		why = joinSentences(why, "It is still installed.")
	case !is:
		why = joinSentences(why, "It is not installed.")
	case s.Version != "" && !sameVersion(s.Version, now.Version):
		item.To = now.Version
		why = joinSentences(why, "The version installed is "+now.Version+", not "+s.Version+".")
	case s.Kind == "rollback" && now.Version == was.Version && s.Version == "":
		item.To = now.Version
		why = joinSentences(why, "The version installed is the same as before.")
	default:
		item.Status, item.To = "installed", now.Version
		if err != nil {
			why = "It is there, though the command reported an error: " + why
		}
	}
	item.Detail = text.Clip(why, detailMost)
	status = "ok"
	if item.Status != "installed" && item.Status != removedState {
		status = "failed"
		output = endOfOutput(joinSentences(why, said))
	}
	return status, []model.ItemResult{item}, output
}

// sameVersion reports whether the version a list shows is the one asked for,
// which may leave out the epoch in front or the release behind.
func sameVersion(asked, shown string) bool {
	bare := func(v string) string {
		if _, rest, ok := strings.Cut(v, ":"); ok {
			return rest
		}
		return v
	}
	a, s := bare(asked), bare(shown)
	return a == s || strings.HasPrefix(s, a+"-") || sameNumbers(a, s)
}

// downgrader is a package manager that puts an earlier version in the place
// of the installed one, without uninstalling first.
type downgrader interface {
	Downgrade(ctx context.Context, r Removal) (string, error)
}

// versionForm is what a version of a package of Linux or FreeBSD looks like,
// so that one cannot be read as an option.
var versionForm = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9+.:~_,-]*$`)

// withVersion is the name of a package, with the version joined to it the way
// the tool takes one.
func withVersion(r Removal, joint string) (string, error) {
	name, err := named(r, packageName)
	if err != nil || r.Version == "" {
		return name, err
	}
	if !versionForm.MatchString(r.Version) {
		return "", fmt.Errorf("%q is no version", r.Version)
	}
	return name + joint + r.Version, nil
}

var errNameTheVersion = errors.New("name the version to go back to: this agent cannot tell from this source which was there before")

// noVersion refuses a version where the source cannot be told one.
func noVersion(r Removal, why string) error {
	if r.Version != "" {
		return errors.New(why)
	}
	return nil
}

// versions lists what apt's sources have of a package, as "apt-cache madison"
// prints it: "name | version | where" (apt-cache(8)).
func (p aptProvider) versions(ctx context.Context, name string) ([]string, error) {
	out, err := p.x.Run(ctx, "apt-cache", "madison", name)
	if err != nil {
		return nil, err
	}
	var list []string
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Split(line, "|"); len(f) == 3 && versionForm.MatchString(strings.TrimSpace(f[1])) {
			list = append(list, strings.TrimSpace(f[1]))
		}
	}
	if len(list) == 0 {
		return nil, fmt.Errorf("apt's sources have no package named %s", name)
	}
	return list, nil
}

// versionsBefore is the newest of the versions that is older than now, asking older
// about each two, or nothing.
func versionsBefore(list []string, now string, older func(a, b string) bool) string {
	best := ""
	for _, v := range slices.Compact(list) {
		if v != now && older(v, now) && (best == "" || older(best, v)) {
			best = v
		}
	}
	return best
}

// Downgrade installs an earlier version with "name=version" (apt-get(8)),
// which apt does only when it is told that it may go back.
func (p aptProvider) Downgrade(ctx context.Context, r Removal) (string, error) {
	name, err := named(r, packageName)
	if err != nil {
		return "", err
	}
	if r.Version == "" {
		have, err := p.x.Run(ctx, "dpkg-query", "-W", "-f=${Version}", name)
		if err != nil {
			return have, err
		}
		list, err := p.versions(ctx, name)
		if err != nil {
			return "", err
		}
		// dpkg(1): --compare-versions ends with success when the relation holds.
		r.Version = versionsBefore(list, strings.TrimSpace(have), func(a, b string) bool {
			_, err := p.x.Run(ctx, "dpkg", "--compare-versions", a, "lt", b)
			return err == nil
		})
		if r.Version == "" {
			return "", fmt.Errorf("apt's sources keep no version of %s older than the installed one", name)
		}
	}
	whole, err := withVersion(r, "=")
	if err != nil {
		return "", err
	}
	return p.apt(Joined(ctx), "-y", "--no-remove", "--allow-downgrades", "-o", "Dpkg::Options::=--force-confdef", "-o", "Dpkg::Options::=--force-confold", "install", whole)
}

// Downgrade goes back with dnf's own command, which takes the highest earlier
// version when none is named.
func (p dnfProvider) Downgrade(ctx context.Context, r Removal) (string, error) {
	whole, err := withVersion(r, "-")
	if err != nil {
		return "", err
	}
	return p.dnf(Joined(ctx), "-y", "downgrade", whole)
}

// Downgrade goes back with yum's own command.
func (p yumProvider) Downgrade(ctx context.Context, r Removal) (string, error) {
	whole, err := withVersion(r, "-")
	if err != nil {
		return "", err
	}
	return p.x.Run(Joined(ctx), "yum", "-y", "-q", "downgrade", whole)
}

// Downgrade installs a named earlier version with "--oldpackage" (zypper(8)).
func (p zypperProvider) Downgrade(ctx context.Context, r Removal) (string, error) {
	if r.Version == "" {
		return "", errNameTheVersion
	}
	whole, err := withVersion(r, "=")
	if err != nil {
		return "", err
	}
	return p.x.Run(Joined(ctx), "zypper", "--non-interactive", "install", "--oldpackage", whole)
}

// Downgrade asks apk first what it would do, and leaves it when that would
// take another package off.
func (p apkProvider) Downgrade(ctx context.Context, r Removal) (string, error) {
	if r.Version == "" {
		return "", errNameTheVersion
	}
	whole, err := withVersion(r, "=")
	if err != nil {
		return "", err
	}
	out, err := p.x.Run(ctx, "apk", "add", "--simulate", whole)
	if err != nil {
		return out, fmt.Errorf("apk cannot install %s, whose repositories may hold only the newest version: %w", whole, err)
	}
	for _, step := range apkPlanned.FindAllStringSubmatch(out, -1) {
		if step[1] == "Purging" {
			return out, fmt.Errorf("that would take %s off as well, so nothing was done", step[2])
		}
	}
	return p.x.Run(Joined(ctx), "apk", "add", whole)
}

// pacmanCache is where pacman keeps what it downloaded (pacman(8), --cachedir).
const pacmanCache = "/var/cache/pacman/pkg"

// Downgrade installs an earlier version from the files pacman kept: its
// repositories offer only the newest. A file is named
// name-version-release-architecture.pkg.tar.something.
func (p pacmanProvider) Downgrade(ctx context.Context, r Removal) (string, error) {
	name, err := named(r, packageName)
	if err != nil {
		return "", err
	}
	out, err := p.x.Run(ctx, "ls", "-1", pacmanCache)
	if err != nil {
		return out, err
	}
	files := map[string]string{}
	var list []string
	for _, file := range strings.Split(out, "\n") {
		stem, rest, ok := strings.Cut(strings.TrimSpace(file), ".pkg.tar")
		part := strings.Split(stem, "-")
		if !ok || strings.HasSuffix(rest, ".sig") || len(part) < 4 || strings.Join(part[:len(part)-3], "-") != name {
			continue
		}
		v := part[len(part)-3] + "-" + part[len(part)-2]
		if versionForm.MatchString(v) {
			files[v] = pacmanCache + "/" + strings.TrimSpace(file)
			list = append(list, v)
		}
	}
	if r.Version == "" {
		have, err := p.x.Run(ctx, "pacman", "-Q", name)
		if err != nil {
			return have, err
		}
		f := strings.Fields(have)
		if len(f) != 2 {
			return have, fmt.Errorf("pacman did not say which version of %s is installed", name)
		}
		// vercmp(8) prints a number below zero when the first is older.
		r.Version = versionsBefore(list, f[1], func(a, b string) bool {
			said, err := p.x.Run(ctx, "vercmp", a, b)
			return err == nil && strings.HasPrefix(strings.TrimSpace(said), "-")
		})
	}
	file := files[r.Version]
	if file == "" {
		return "", fmt.Errorf("pacman's cache holds no earlier file of %s for that version, and its repositories have only the newest", name)
	}
	return p.x.Run(Joined(ctx), "pacman", "-U", "--noconfirm", file)
}

// Downgrade refuses: pkg is not asked for an earlier version.
func (pkgProvider) Downgrade(context.Context, Removal) (string, error) {
	return "", errors.New("this agent cannot take a package of FreeBSD back: its repositories are asked for what they hold now")
}

// Downgrade refuses for the same reason.
func (opkgProvider) Downgrade(context.Context, Removal) (string, error) {
	return "", errors.New("this agent cannot take a package of opkg back to an earlier version")
}

// Downgrade goes back to the revision before the last refresh ("snap
// revert"). A snap cannot be told a version.
func (p snapProvider) Downgrade(ctx context.Context, r Removal) (string, error) {
	if err := noVersion(r, "a snap goes back to the revision before and cannot be told a version: leave the version empty"); err != nil {
		return "", err
	}
	return one(Joined(ctx), r, runs(p.x, "snap"), "revert")
}

var flatpakCommit = regexp.MustCompile(`^[0-9a-f]{12,64}$`)

// Downgrade moves a flatpak to the build before the installed one, or to a
// named commit ("flatpak update --commit"): flatpak goes by commits and not
// by versions.
func (p flatpakProvider) Downgrade(ctx context.Context, r Removal) (string, error) {
	name, err := named(r, slashedName)
	if err != nil {
		return "", err
	}
	if r.Version != "" && !flatpakCommit.MatchString(r.Version) {
		return "", errors.New("a flatpak goes by commits: name a commit, or leave the version empty for the build before")
	}
	ask := func(args ...string) (string, error) {
		out, err := p.x.Run(ctx, "flatpak", args...)
		return strings.TrimSpace(out), err
	}
	commit := r.Version
	if commit == "" {
		origin, err := ask("info", "--system", "--show-origin", name)
		if err != nil {
			return origin, err
		}
		have, err := ask("info", "--system", "--show-commit", name)
		if err != nil {
			return have, err
		}
		if !oneArgument(origin) || !flatpakCommit.MatchString(have) {
			return "", fmt.Errorf("flatpak did not say where %s comes from and which build it is", name)
		}
		parent, err := ask("remote-info", "--system", "--show-parent", "--commit="+have, origin, name)
		if err != nil {
			return parent, err
		}
		if !flatpakCommit.MatchString(parent) {
			return parent, fmt.Errorf("%s keeps no build of %s before the installed one", origin, name)
		}
		commit = parent
	}
	return p.x.Run(Joined(ctx), "flatpak", "update", "--system", "--noninteractive", "-y", "--commit="+commit, name)
}
