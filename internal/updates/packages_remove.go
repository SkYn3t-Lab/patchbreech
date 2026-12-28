// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
)

// The package managers take off the one package named and nothing with it:
// no dependency of it, nothing that depends on it and none of its
// configuration. Where a manager's own command would take more, a command
// that refuses is used, or what it would do is asked first.

// What a package can be called. None of it reads as an option or as a
// pattern. A slash is in the names of flatpaks and of Homebrew alone, so
// that no other manager is handed a file.
var (
	packageName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9+._:@-]*$`)
	slashedName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9+._:@/-]*$`)
)

// named is the name of a package, if it is one. A minus at its end would
// tell apt to remove what it was asked to install.
func named(r Removal, form *regexp.Regexp) (string, error) {
	if !form.MatchString(r.Name) || strings.HasSuffix(r.Name, "-") {
		return "", fmt.Errorf("%q does not name a package", r.Name)
	}
	return r.Name, nil
}

// one runs a command with the name of the package as its last argument.
func one(ctx context.Context, r Removal, run func(context.Context, ...string) (string, error), args ...string) (string, error) {
	name, err := named(r, packageName)
	if err != nil {
		return "", err
	}
	return run(Joined(ctx), append(args, name)...)
}

// Removes reports that the packages of apt are this one's.
func (aptProvider) Removes(kind string) bool { return kind == "apt" }

// Remove is dpkg's work: apt would take what depends on the package with
// it, and dpkg refuses. dpkg marks a package for removal before it finds
// that another needs it, and leaves the mark, so it is asked first without
// changing anything.
func (p aptProvider) Remove(ctx context.Context, r Removal) (string, error) {
	if out, err := one(ctx, r, runs(p.x, "dpkg"), "--dry-run", "--remove"); err != nil {
		return out, err
	}
	return one(ctx, r, runs(p.x, "dpkg"), "--remove")
}

// PutBack installs the package, and ends rather than take another off.
// apt-get reads a name with a dot in it that no package has as a pattern,
// and installs whatever matches (apt-get(8)), so such a name is looked up
// first.
func (p aptProvider) PutBack(ctx context.Context, r Removal) (string, error) {
	whole, err := withVersion(r, "=")
	if err != nil {
		return "", err
	}
	if strings.Contains(r.Name, ".") {
		if _, err := p.versions(ctx, r.Name); err != nil {
			return "", err
		}
	}
	return p.apt(Joined(ctx), "-y", "--no-remove", "-o", "Dpkg::Options::=--force-confdef", "-o", "Dpkg::Options::=--force-confold", "install", whole)
}

// runs is one program of the machine, as one takes it.
func runs(x hostos.Executor, name string) func(context.Context, ...string) (string, error) {
	return func(ctx context.Context, args ...string) (string, error) { return x.Run(ctx, name, args...) }
}

// dnf, yum and zypper all take what depends on a package with it, so rpm,
// which refuses, takes it off for all three.

// Removes reports that the packages of rpm are this one's.
func (dnfProvider) Removes(kind string) bool { return kind == "rpm" }

// Remove takes the package off with rpm.
func (p dnfProvider) Remove(ctx context.Context, r Removal) (string, error) {
	return one(ctx, r, runs(p.x, "rpm"), "-e")
}

// PutBack installs the package.
func (p dnfProvider) PutBack(ctx context.Context, r Removal) (string, error) {
	whole, err := withVersion(r, "-")
	if err != nil {
		return "", err
	}
	return p.dnf(Joined(ctx), "-y", "install", whole)
}

// Removes reports that the packages of rpm are this one's.
func (yumProvider) Removes(kind string) bool { return kind == "rpm" }

// Remove takes the package off with rpm.
func (p yumProvider) Remove(ctx context.Context, r Removal) (string, error) {
	return one(ctx, r, runs(p.x, "rpm"), "-e")
}

// PutBack installs the package.
func (p yumProvider) PutBack(ctx context.Context, r Removal) (string, error) {
	whole, err := withVersion(r, "-")
	if err != nil {
		return "", err
	}
	return p.x.Run(Joined(ctx), "yum", "-y", "-q", "install", whole)
}

// Removes reports that the packages of rpm are this one's.
func (zypperProvider) Removes(kind string) bool { return kind == "rpm" }

// Remove takes the package off with rpm.
func (p zypperProvider) Remove(ctx context.Context, r Removal) (string, error) {
	return one(ctx, r, runs(p.x, "rpm"), "-e")
}

// PutBack installs the package.
func (p zypperProvider) PutBack(ctx context.Context, r Removal) (string, error) {
	whole, err := withVersion(r, "=")
	if err != nil {
		return "", err
	}
	return p.x.Run(Joined(ctx), "zypper", "--non-interactive", "install", whole)
}

// Removes reports that the packages of pacman are this one's.
func (pacmanProvider) Removes(kind string) bool { return kind == "pacman" }

// Remove takes the package off; pacman refuses if another needs it.
func (p pacmanProvider) Remove(ctx context.Context, r Removal) (string, error) {
	return one(ctx, r, runs(p.x, "pacman"), "-R", "--noconfirm")
}

// PutBack installs the package again.
func (p pacmanProvider) PutBack(ctx context.Context, r Removal) (string, error) {
	if err := noVersion(r, "pacman's repositories offer only the newest version: leave the version empty"); err != nil {
		return "", err
	}
	return one(ctx, r, runs(p.x, "pacman"), "-S", "--noconfirm")
}

// Removes reports that the packages of apk are this one's.
func (apkProvider) Removes(kind string) bool { return kind == "apk" }

// A line of what apk does, or would do: "(1/2) Purging curl (8.1.0-r0)".
var apkPlanned = regexp.MustCompile(`(?m)^\(\s*\d+/\d+\) (\S+) (\S+)`)

// Remove takes the package off. apk takes what was installed only for that
// package with it, which installing it again brings back, and leaves a
// package that another needs while ending as if it had done the job. So it
// is asked first what it would do, and told to do it only when that is to
// purge the package and nothing but purging.
func (p apkProvider) Remove(ctx context.Context, r Removal) (string, error) {
	name, err := named(r, packageName)
	if err != nil {
		return "", err
	}
	out, err := p.x.Run(ctx, "apk", "del", "--simulate", name)
	if err != nil {
		return out, err
	}
	goes, steps := false, apkPlanned.FindAllStringSubmatch(out, -1)
	if len(steps) == 0 && !strings.Contains(out, "not removed") {
		return out, fmt.Errorf("apk finds nothing to take off under the name %s: %s", name, strings.TrimSpace(out))
	}
	for _, step := range steps {
		if step[1] != "Purging" {
			goes = false
			break
		}
		goes = goes || step[2] == name
	}
	if !goes {
		return out, fmt.Errorf("apk would not take off %s, so nothing was done: %s", name, strings.TrimSpace(out))
	}
	return p.x.Run(Joined(ctx), "apk", "del", name)
}

// PutBack installs the package.
func (p apkProvider) PutBack(ctx context.Context, r Removal) (string, error) {
	whole, err := withVersion(r, "=")
	if err != nil {
		return "", err
	}
	return p.x.Run(Joined(ctx), "apk", "add", whole)
}

// Removes reports that the packages of opkg are this one's.
func (opkgProvider) Removes(kind string) bool { return kind == "opkg" }

// Remove takes the package off. opkg ends without an error when it removed
// nothing, and says so.
func (p opkgProvider) Remove(ctx context.Context, r Removal) (string, error) {
	out, err := one(ctx, r, runs(p.x, "opkg"), "remove")
	if err == nil && strings.Contains(out, "No packages removed.") {
		err = fmt.Errorf("opkg removed nothing: %s", strings.TrimSpace(out))
	}
	return out, err
}

// PutBack installs the package again.
func (p opkgProvider) PutBack(ctx context.Context, r Removal) (string, error) {
	if err := noVersion(r, "opkg is not told a version: leave the version empty"); err != nil {
		return "", err
	}
	return one(ctx, r, runs(p.x, "opkg"), "install")
}

// Removes reports that the packages of FreeBSD's pkg are this one's.
func (pkgProvider) Removes(kind string) bool { return kind == "pkg" }

// Remove takes the package off. pkg takes what depends on it too, so it is
// asked first what does.
func (p pkgProvider) Remove(ctx context.Context, r Removal) (string, error) {
	name, err := named(r, packageName)
	if err != nil {
		return "", err
	}
	needed, err := p.x.Run(ctx, "pkg", "query", "%rn", name)
	if err != nil {
		return needed, err
	}
	if by := strings.Fields(needed); len(by) > 0 {
		return needed, fmt.Errorf("%s is needed by %s, so it was not taken off", name, strings.Join(by, ", "))
	}
	return p.x.Run(Joined(ctx), "pkg", "-o", "AUTOREMOVE=false", "delete", "-y", name)
}

// PutBack installs the package. pkg install takes "name-version" (pkg-install(8)).
func (p pkgProvider) PutBack(ctx context.Context, r Removal) (string, error) {
	whole, err := withVersion(r, "-")
	if err != nil {
		return "", err
	}
	return p.x.Run(Joined(ctx), "pkg", "install", "-y", whole)
}

// Removes reports that snaps are this one's.
func (snapProvider) Removes(kind string) bool { return kind == "snap" }

// Remove takes the snap off. Without "--purge" snapd keeps a copy of its
// data.
func (p snapProvider) Remove(ctx context.Context, r Removal) (string, error) {
	return one(ctx, r, runs(p.x, "snap"), "remove")
}

// PutBack installs the snap again.
func (p snapProvider) PutBack(ctx context.Context, r Removal) (string, error) {
	if err := noVersion(r, "a snap cannot be told a version: leave the version empty"); err != nil {
		return "", err
	}
	return one(ctx, r, runs(p.x, "snap"), "install")
}

// Removes reports that flatpaks are this one's.
func (flatpakProvider) Removes(kind string) bool { return kind == "flatpak" }

func (p flatpakProvider) do(ctx context.Context, what string, r Removal) (string, error) {
	name, err := named(r, slashedName)
	if err != nil {
		return "", err
	}
	return p.x.Run(Joined(ctx), "flatpak", what, "--system", "--noninteractive", "-y", name)
}

// flatpakIs reports whether a name as the scan gives it, an ID alone, an
// ID with a branch ("id//branch") or all three parts, means the flatpak
// with this ID, architecture and branch.
func flatpakIs(name, ref string) bool {
	want, has := strings.Split(name, "/"), strings.Split(ref, "/")
	if len(has) != 3 || len(want) > 3 {
		return false
	}
	for i, part := range want {
		if part != "" && part != has[i] {
			return false
		}
	}
	return true
}

// Remove takes the flatpak off the system-wide installation. Its data
// stays. flatpak takes what was installed only for it as well, its
// translations and a runtime nothing else runs on (seen with 1.12.9), which
// installing it again brings back. A runtime that an installed
// application runs on is left: flatpak asks before it takes such a one, or
// in older releases takes it unasked, and it is told here to ask nothing
// (flatpak-builtins-uninstall.c).
func (p flatpakProvider) Remove(ctx context.Context, r Removal) (string, error) {
	name, err := named(r, slashedName)
	if err != nil {
		return "", err
	}
	// The name is turned into the one flatpak it means: given a name that
	// fits several, flatpak would ask which, or choose.
	refs, label, err := p.installed(ctx)
	if err != nil {
		return "", err
	}
	var fits []flatpakRef
	for _, ref := range refs {
		if flatpakIs(name, ref.exact()) {
			fits = append(fits, ref)
		}
	}
	if len(fits) > 1 && r.Version != "" {
		fits = slices.DeleteFunc(fits, func(ref flatpakRef) bool { return label[ref] != r.Version })
	}
	if len(fits) != 1 {
		var which []string
		for _, ref := range fits {
			which = append(which, ref.exact())
		}
		if len(which) == 0 {
			return "", fmt.Errorf("%s is not in the system-wide installation, so nothing was done", name)
		}
		return "", fmt.Errorf("%s fits %s, so nothing was done", name, strings.Join(which, " and "))
	}
	exact := fits[0].exact()
	apps, err := p.x.Run(ctx, "flatpak", "list", "--system", "--app", "--columns=application,runtime")
	if err != nil {
		return apps, err
	}
	for _, line := range strings.Split(apps, "\n") {
		if f := strings.Split(line, "\t"); len(f) == 2 && strings.TrimSpace(f[1]) == exact {
			return "", fmt.Errorf("%s runs on %s, so nothing was done", strings.TrimSpace(f[0]), exact)
		}
	}
	return p.x.Run(Joined(ctx), "flatpak", "uninstall", "--system", "--noninteractive", "-y", exact)
}

// PutBack installs the flatpak again from whichever remote has it.
func (p flatpakProvider) PutBack(ctx context.Context, r Removal) (string, error) {
	if err := noVersion(r, "a flatpak goes by commits and is installed at its newest: leave the version empty"); err != nil {
		return "", err
	}
	return p.do(ctx, "install", r)
}

// Removes reports that what Homebrew installed is this one's.
func (brewProvider) Removes(kind string) bool { return kind == "brew" }

// brewKeeping is brewRun with Homebrew told to leave dependencies in place,
// which uninstalling would otherwise take off once nothing needed them.
var brewKeeping = strings.ReplaceAll(brewRun, "HOMEBREW_NO_AUTO_UPDATE=1", "HOMEBREW_NO_AUTOREMOVE=1 HOMEBREW_NO_AUTO_UPDATE=1")

func (p brewProvider) do(ctx context.Context, what string, r Removal) (string, error) {
	kind := "--formula"
	if name, ok := strings.CutPrefix(r.Name, caskPrefix); ok {
		kind, r.Name = "--cask", name
	}
	name, err := named(r, slashedName)
	if err != nil {
		return "", err
	}
	return p.x.Run(Joined(ctx), "sh", "-c", brewKeeping, "brew", what, kind, name)
}

// Remove uninstalls a formula or a cask; Homebrew refuses a formula that
// another needs.
func (p brewProvider) Remove(ctx context.Context, r Removal) (string, error) {
	return p.do(ctx, "uninstall", r)
}

// PutBack installs the formula or the cask again.
func (p brewProvider) PutBack(ctx context.Context, r Removal) (string, error) {
	return p.do(ctx, "install", r)
}
