// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"regexp"
	"sort"
	"strings"
)

// apkProvider covers Alpine Linux.
type apkProvider struct{ x Executor }

func (apkProvider) Name() string { return "apk" }

func (p apkProvider) Present(ctx context.Context) bool {
	_, err := p.x.Run(ctx, "apk", "--version")
	return err == nil
}

// One line per package that has a newer version:
//
//	libssl3-3.3.7-r0 x86_64 {openssl} (Apache-2.0) [upgradable from: libssl3-3.3.0-r2]
//
// A version starts at the last hyphen that is followed by a digit and ends
// with a release such as "-r0".
var apkLine = regexp.MustCompile(`^(\S+)-(\d[^-\s]*-r\d+) .*\[upgradable from: \S+-(\d[^-\s]*-r\d+)\]`)

func (p apkProvider) Scan(ctx context.Context) ([]Update, error) {
	out, err := p.x.Run(ctx, "apk", "list", "-u")
	if err != nil {
		return nil, err
	}
	found := parseApk(out)
	if len(found) > 0 {
		p.fixed(ctx, found, out)
	}
	return found, nil
}

func parseApk(out string) []Update {
	var found []Update
	for _, line := range strings.Split(out, "\n") {
		if m := apkLine.FindStringSubmatch(line); m != nil {
			found = append(found, Update{Provider: "apk", Name: m[1], Current: m[3], Target: m[2]})
		}
	}
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	return found
}

func (p apkProvider) Refresh(ctx context.Context) error {
	_, err := p.x.Run(ctx, "apk", "update", "-q")
	return err
}

func (p apkProvider) Apply(ctx context.Context, updates []Update) error {
	_, err := p.x.Run(ctx, "apk", append([]string{"add", "-u", "-q"}, names(updates)...)...)
	return err
}
