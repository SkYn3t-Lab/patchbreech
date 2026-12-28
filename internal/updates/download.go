// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// downloader is a kind of update whose package manager has a documented way
// to fetch the packages and install nothing. Each command below is the one
// its manual names: apt-get(8) --download-only, the DNF command reference
// --downloadonly, yum(8) --downloadonly, zypper(8) --download-only,
// pacman(8) -S --downloadonly, pkg-upgrade(8) --fetch-only and opkg's
// --download-only.
type downloader interface {
	Download(ctx context.Context, updates []model.Update) error
}

func (p aptProvider) Download(ctx context.Context, updates []model.Update) error {
	_, err := p.apt(ctx, append([]string{"-y", "install", "--only-upgrade", "--download-only"}, Names(updates)...)...)
	return err
}

func (p dnfProvider) Download(ctx context.Context, updates []model.Update) error {
	_, err := p.dnf(ctx, append([]string{"-y", "upgrade", "--downloadonly"}, Names(updates)...)...)
	return err
}

func (p yumProvider) Download(ctx context.Context, updates []model.Update) error {
	_, err := p.x.Run(ctx, "yum", append([]string{"-y", "-q", "--downloadonly", "update"}, Names(updates)...)...)
	return err
}

func (p zypperProvider) Download(ctx context.Context, updates []model.Update) error {
	_, err := p.x.Run(ctx, "zypper", append([]string{"--non-interactive", "update", "--download-only"}, Names(updates)...)...)
	return err
}

// Download reads pacman's lists from the private copy the scan keeps, which
// knows the new versions. The machine's own lists are left as they are:
// bringing them up to date without upgrading would leave it half upgraded.
func (p pacmanProvider) Download(ctx context.Context, updates []model.Update) error {
	_, err := p.x.Run(ctx, "pacman", append([]string{"-Sw", "--noconfirm", "--dbpath", pacmanLists, "--logfile", "/dev/null"}, Names(updates)...)...)
	return err
}

func (p pkgProvider) Download(ctx context.Context, updates []model.Update) error {
	_, err := p.x.Run(ctx, "pkg", append([]string{"upgrade", "-y", "-U", "-F"}, Names(updates)...)...)
	return err
}

func (p opkgProvider) Download(ctx context.Context, updates []model.Update) error {
	_, err := p.x.Run(ctx, "opkg", append([]string{"upgrade", "--download-only"}, Names(updates)...)...)
	return err
}

// Download fetches ahead of their time the packages a piece of work would
// install, and installs nothing. A kind with no way to only download is
// passed by.
func Download(ctx context.Context, t model.Task, h Host) error {
	var failed []error
	for _, s := range t.Steps {
		if s.Kind != "apply" || s.Select == nil || !h.Admin {
			continue
		}
		for _, p := range h.List {
			d, can := p.(downloader)
			if !can || !p.Present(ctx) {
				continue
			}
			if _, ok := p.(Refresher); ok {
				if err := Lists.refresh(ctx, h.Name, p, time.Now()); err != nil {
					failed = append(failed, fmt.Errorf("%s: %w", p.Name(), err))
				}
			}
			pending, err := ScanOf(ctx, p)
			if err != nil {
				failed = append(failed, fmt.Errorf("%s: %w", p.Name(), err))
				continue
			}
			if chosen, _, _ := s.Select.Pick(pending); len(chosen) > 0 {
				if err := d.Download(ctx, chosen); err != nil {
					failed = append(failed, fmt.Errorf("%s: %w", p.Name(), err))
				}
			}
		}
	}
	return errors.Join(failed...)
}
