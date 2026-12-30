// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

const pkginKind = "pkgin"

// Where NetBSD keeps them. They are called by their whole names, because a
// service's PATH holds the system's own folders and not pkgsrc's, and that of a
// command over SSH the other way round.
const (
	pkginTool      = "/usr/pkg/bin/pkgin"
	pkgInfoTool    = "/usr/sbin/pkg_info"
	pkgRemovalTool = "/usr/sbin/pkg_delete"
)

// pkginProvider covers the pkgsrc packages of NetBSD that pkgin looks after.
// NetBSD's base system has no tool that patches it unattended, so it is not
// updated here.
type pkginProvider struct{ x hostos.Executor }

func (pkginProvider) Name() string { return pkginKind }

func (p pkginProvider) Present(ctx context.Context) bool {
	_, err := p.x.Run(ctx, pkginTool, "-v")
	return err == nil
}

// splitLastVersion splits "name-version" at its last hyphen: a version of
// pkgsrc and of xbps holds none.
func splitLastVersion(full string) (name, version string, ok bool) {
	i := strings.LastIndexByte(full, '-')
	if i <= 0 || i+1 >= len(full) || full[i+1] < '0' || full[i+1] > '9' {
		return "", "", false
	}
	return full[:i], full[i+1:], true
}

// pkginHeading is the line over each list of a dry run (messages.h of pkgin):
//
//	2 packages to upgrade:
//	curl-8.9.1
//	openssl-3.3.2
//
// With "-n" each package stands on a line of its own under the heading.
var pkginHeading = regexp.MustCompile(`^\d+ packages? to (upgrade|refresh|install|remove|download)( \(superseded\))?:$`)

// installed is what pkg_info says is installed, as name and version.
func (p pkginProvider) installed(ctx context.Context) (map[string]string, error) {
	out, err := p.x.Run(ctx, pkgInfoTool)
	if err != nil {
		return nil, fmt.Errorf("the installed packages could not be listed: %w", err)
	}
	have := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Fields(line); len(f) > 0 {
			if name, version, ok := splitLastVersion(f[0]); ok {
				have[name] = version
			}
		}
	}
	return have, nil
}

// Scan asks pkgin what an upgrade would do, answering no to it.
func (p pkginProvider) Scan(ctx context.Context) ([]model.Update, error) {
	have, err := p.installed(ctx)
	if err != nil {
		return nil, err
	}
	out, err := p.x.Run(ctx, pkginTool, "-n", "upgrade")
	if err != nil {
		return nil, fmt.Errorf("pkgin could not say what there is to upgrade: %w", err)
	}
	found, odd := readPkgin(out, have)
	odd.Say(pkginKind, len(found))
	return found, nil
}

func readPkgin(out string, have map[string]string) (found []model.Update, odd unread) {
	upgrading := false
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if m := pkginHeading.FindStringSubmatch(line); m != nil {
			upgrading = m[1] == "upgrade"
			continue
		}
		if line == "" {
			upgrading = false
		}
		if !upgrading {
			continue
		}
		name, version, ok := splitLastVersion(line)
		if !ok || have[name] == "" {
			odd.add(line)
			continue
		}
		found = append(found, model.Update{Provider: pkginKind, Name: name, Current: have[name], Target: version})
	}
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	return found, odd
}

// Refresh fetches the repository's list of packages.
func (p pkginProvider) Refresh(ctx context.Context) error {
	_, err := p.x.Run(ctx, pkginTool, "-y", "update")
	return err
}

// Apply installs the new version of each named package.
func (p pkginProvider) Apply(ctx context.Context, updates []model.Update) error {
	args := []string{"-y", "install"}
	for _, u := range updates {
		args = append(args, u.Name+"-"+u.Target)
	}
	_, err := p.x.Run(Joined(ctx), pkginTool, args...)
	return err
}

// Removes reports that the packages pkgin looks after are this one's.
func (pkginProvider) Removes(kind string) bool { return kind == pkginKind }

// Remove takes the package off with pkg_delete, which refuses while another
// needs it. "pkgin remove" would take those along.
func (p pkginProvider) Remove(ctx context.Context, r Removal) (string, error) {
	return one(ctx, r, runs(p.x, pkgRemovalTool))
}

// PutBack installs the package.
func (p pkginProvider) PutBack(ctx context.Context, r Removal) (string, error) {
	whole, err := withVersion(r, "-")
	if err != nil {
		return "", err
	}
	return p.x.Run(Joined(ctx), pkginTool, "-y", "install", whole)
}

// Downgrade refuses: pkgin documents no way back to an earlier version.
func (pkginProvider) Downgrade(context.Context, Removal) (string, error) {
	return "", errors.New("this agent cannot take a package of pkgin back to an earlier version")
}
