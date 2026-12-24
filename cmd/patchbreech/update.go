// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"fmt"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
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
	o.MonitorOnly = true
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
	}
	return nil
}

// providers lists every update type this build knows, for the local machine.
func providers(sock string, o Options, proxy string) []Provider {
	return []Provider{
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
		releaseProvider{hostos.Local{}, proxy, hostos.RunScript},
		selfProvider{hostos.Local{}},
		gitProvider{hostos.Local{}, hostos.RunScript},
		fwupdProvider{hostos.Local{}},
		dellProvider{hostos.Local{}, dellTool},
		pkgProvider{hostos.Local{}},
		freebsdUpdateProvider{hostos.Local{}},
		snapProvider{hostos.Local{}},
		flatpakProvider{hostos.Local{}},
		winUpdateProvider{hostos.Local{}, proxy},
		wingetProvider{hostos.Local{}, proxy},
		wingetPeopleProvider{proxy},
		storeProvider{hostos.Local{}, proxy, storeCatalog, storeSeen},
		softwareUpdateProvider{hostos.Local{}},
		brewProvider{hostos.Local{}},
	}
}

// names lists the names of some updates.
func names(updates []model.Update) []string {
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
