// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

// Package updates is the kinds of update: what finds each, installs it and
// says what it fixes, and what carries out the steps of a job with them.
package updates

import (
	"context"
	"fmt"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/support"
)

// signInPending marks an update that is installed by itself when the person
// it is for signs in (people_held.go).
const signInPending = "sign-in"

// Provider is one kind of update: container images, apt packages, and so on.
type Provider interface {
	Name() string
	// Present reports whether the target has this kind of thing at all.
	Present(ctx context.Context) bool
	// Scan lists what is pending. It changes nothing.
	Scan(ctx context.Context) ([]model.Update, error)
}

// Simulator is a kind of update that can say, without changing anything,
// every package that installing some updates would install. A job that
// leaves some updates out uses it to keep them from coming in anyway as the
// dependencies of the ones it chose.
type Simulator interface {
	WouldInstall(ctx context.Context, updates []model.Update) ([]string, error)
}

// containerProvider is the Docker container updater seen as a provider.
type containerProvider struct {
	sock string
	o    Options
}

func (containerProvider) Name() string { return "container" }

func (p containerProvider) Present(ctx context.Context) bool {
	_, err := NewDocker(ctx, p.sock)
	return err == nil
}

func (p containerProvider) Scan(ctx context.Context) ([]model.Update, error) {
	d, err := NewDocker(ctx, p.sock)
	if err != nil {
		return nil, err
	}
	var out []model.Update
	o := p.o
	o.MonitorOnly, o.Scan = true, true
	o.Report = func(u model.Update) { out = append(out, u) }
	if r := Session(ctx, d, o); r.Failed > 0 {
		return out, fmt.Errorf("%d container(s) could not be checked", r.Failed)
	}
	return out, nil
}

// Apply updates the named containers, each with the usual safeguards: the
// old container is kept until the new one proves healthy.
func (p containerProvider) Apply(ctx context.Context, updates []model.Update) error {
	d, err := NewDocker(ctx, p.sock)
	if err != nil {
		return err
	}
	o := p.o
	o.MonitorOnly, o.Report, o.Names = false, nil, nil
	for _, u := range updates {
		o.Names = append(o.Names, u.Name)
	}
	if r := Session(ctx, d, o); r.Failed > 0 {
		return fmt.Errorf("%d container(s) could not be updated; the old ones were put back", r.Failed)
	} else if len(r.PutOff) > 0 {
		return fmt.Errorf("the command before the update put it off for now: %s", strings.Join(r.PutOff, ", "))
	}
	return nil
}

// Providers lists every update type this build knows, for the local machine.
func Providers(sock string, o Options, proxy string) []Provider {
	windows, windowsDrivers, windowsOptional := windowsUpdateKinds(hostos.Local{}, proxy)
	return append([]Provider{
		containerProvider{sock, o},
		insideProvider{sock, proxy},
		aptProvider{hostos.Local{}, proxy},
		dnfProvider{hostos.Local{}},
		yumProvider{hostos.Local{}},
		zypperProvider{hostos.Local{}},
		pacmanProvider{hostos.Local{}},
		apkProvider{hostos.Local{}},
		opkgProvider{hostos.Local{}},
		openwrtProvider{hostos.Local{}},
		releaseProvider{x: hostos.Local{}, proxy: proxy, script: hostos.RunScript},
		selfProvider{hostos.Local{}},
		gitProvider{hostos.Local{}, hostos.RunScript},
		fwupdProvider{hostos.Local{}},
		dellProvider{hostos.Local{}, dellTool},
		hpProvider{hostos.Local{}, hpTool},
		lenovoProvider{hostos.Local{}, lenovoModule},
		pkgProvider{hostos.Local{}},
		freebsdUpdateProvider{hostos.Local{}},
		openbsdPkgProvider{hostos.Local{}},
		syspatchProvider{hostos.Local{}},
		openbsdReleaseProvider{hostos.Local{}},
		pkginProvider{hostos.Local{}},
		xbpsProvider{hostos.Local{}},
		portageProvider{hostos.Local{}},
		slackpkgProvider{hostos.Local{}},
		opnsenseProvider{hostos.Local{}},
		opnsenseReleaseProvider{hostos.Local{}},
		pfsenseProvider{hostos.Local{}},
		truenasProvider{hostos.Local{}},
		nixosProvider{hostos.Local{}},
		nixosFlakeProvider{hostos.Local{}},
		guixSystemProvider{hostos.Local{}},
		ipsProvider{hostos.Local{}},
		snapProvider{hostos.Local{}},
		flatpakProvider{hostos.Local{}},
		windows, windowsDrivers, windowsOptional,
		WingetProvider{hostos.Local{}, proxy},
		WingetPeopleProvider{proxy},
		storeProvider{hostos.Local{}, proxy, storeCatalog, StoreSeen},
		softwareUpdateProvider{hostos.Local{}},
		brewProvider{hostos.Local{}},
		chocoProvider{x: hostos.Local{}, proxy: proxy},
		scoopProvider{},
		newAppImages(hostos.Local{}, proxy),
		&officeProvider{x: hostos.Local{}, proxy: proxy},
		&lockfileProvider{proxy: proxy},
		applianceProvider{hostos.Local{}},
	}, append(toolProviders(hostos.Local{}, proxy), signatureProviders(hostos.Local{})...)...)
}

// Names lists the names of some updates.
func Names(updates []model.Update) []string {
	var out []string
	for _, u := range updates {
		out = append(out, u.Name)
	}
	return out
}

// Applier is a provider that can install updates as well as find them.
type Applier interface {
	Apply(ctx context.Context, updates []model.Update) error
}

// Refresher is a provider with a local index of what is available that can
// be brought up to date before a scan.
type Refresher interface {
	Refresh(ctx context.Context) error
}

// ProvidersOver is the kinds of update that are looked after on another
// device, whose commands run through x.
func ProvidersOver(x hostos.Executor) []Provider {
	return []Provider{aptProvider{x: x}, dnfProvider{x}, yumProvider{x}, zypperProvider{x}, pacmanProvider{x}, apkProvider{x}, opkgProvider{x}, openwrtProvider{x}, pkgProvider{x}, freebsdUpdateProvider{x},
		openbsdPkgProvider{x}, syspatchProvider{x}, openbsdReleaseProvider{x}, pkginProvider{x}, xbpsProvider{x}, portageProvider{x}, slackpkgProvider{x},
		opnsenseProvider{x}, opnsenseReleaseProvider{x}, pfsenseProvider{x}, truenasProvider{x}, nixosProvider{x}, nixosFlakeProvider{x}, guixSystemProvider{x}, ipsProvider{x}}
}

// InstalledAs is the kind and the name under which the package an update
// is for stands in the list of what is installed, and whether updates of
// that sort are for an installed package at all. A container's image, a
// Windows update and an update of a base system are not.
func InstalledAs(u model.Update) (kind, name string, ok bool) {
	switch u.Provider {
	case "apt":
		// A package of another architecture is "name:arch"; the list of
		// what is installed has the name alone.
		name, _, _ = strings.Cut(u.Name, ":")
		return "apt", name, true
	case "dnf", "dnf5", "yum":
		name = u.Name
		if dot := strings.LastIndexByte(name, '.'); dot > 0 && model.Has(RpmArches, name[dot+1:]) {
			name = name[:dot]
		}
		return "rpm", name, true
	case "zypper":
		return "rpm", u.Name, true
	case "flatpak":
		// An ID installed in more than one branch is "ID//branch" or
		// "ID/arch/branch"; the list of what is installed has the ID alone.
		name, _, _ = strings.Cut(u.Name, "/")
		return "flatpak", name, true
	case "apk", "pacman", "opkg", "pkg", "snap", chocoKind, scoopKind, "pipx", "uv", "npm", "cargo", "go", "gem", "rustup", "pip",
		officeKind, appImageKind, "nix", "guix", editorKind,
		openbsdPkgKind, pkginKind, xbpsKind, portageKind, slackpkgKind:
		return u.Provider, u.Name, true
	}
	return "", "", false
}

// OnceEach is a report's pending updates with each update, by its kind and
// name, kept once. Every count of the devices an update waits on, here and
// on the Patches page, takes a device to hold an update once: the database
// keeps a count for each version of an update, and the devices of a name
// are the sum of them. A report that names one twice would make one device
// two.
//
// The one kept is the one a package manager would install: the higher
// version by the ordering of that kind of package, where the program has
// it and it can tell, and otherwise the one listed last. It stands where
// the first stood. What was left out is said in one line of the log.
//
// Two Windows updates of one title are not one update named twice when
// their article numbers or identities differ, which is what the target of
// a Windows update holds: those are both kept, each under a name that says
// which it is. An agent that knows this names them so itself; this is for
// the report of one that does not.
func OnceEach(device string, updates []model.Update) []model.Update {
	marks := make([]string, len(updates))
	for i, u := range updates {
		marks[i] = u.Target
	}
	winApart(updates, marks)
	at := make(map[model.Item]int, len(updates))
	out := updates[:0:0]
	var twice []string
	for _, u := range updates {
		item := model.Item{Provider: u.Provider, Name: u.Name}
		i, seen := at[item]
		if !seen {
			at[item] = len(out)
			out = append(out, u)
			continue
		}
		if len(twice) < 5 && !model.Has(twice, u.Provider+" "+u.Name) {
			twice = append(twice, u.Provider+" "+u.Name)
		}
		if order := versionOrder[u.Provider]; order != nil {
			if cmp, ok := order(u.Target, out[i].Target); ok && cmp < 0 {
				continue
			}
		}
		out[i] = u
	}
	if len(out) == len(updates) {
		// Nothing was named twice: the list itself, as it came, and not a
		// copy that could differ from it in being empty or nothing.
		return updates
	}
	logs.Logf("warn", "A report named an update more than once; each is kept once, at its highest version or as listed last", "device", device, "left out", len(updates)-len(out), "updates", strings.Join(twice, ", "))
	return out
}

// RpmArches are the architectures dnf puts after a package's name, with a
// full stop between: "openssl-libs.x86_64". The package database names the
// package without it.
var RpmArches = []string{"x86_64", "noarch", "aarch64", "i686", "i386", "ppc64le", "s390x", "armv7hl", "riscv64", "znver1", "src"}

// versionOrder is how the versions of each kind of update compare, for the
// kinds the program can order.
var versionOrder = map[string]func(a, b string) (int, bool){
	"apt": support.DebCompare, "dnf": support.RpmCompare, "dnf5": support.RpmCompare, "yum": support.RpmCompare, "zypper": support.RpmCompare,
	"apk": support.ApkCompare, "pacman": pacmanCompare,
}
