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
	return p.withBroken(ctx, found), nil
}

// A package whose install or upgrade script ended with an error is one apk
// "will mark ... as broken" (APKBUILD.5.scd, in vendor-docs/alpine/
// failed-install-2026-10-10/): it is on the machine at its new version, so
// apk offers no update of it, and the mark stays in apk's database until
// the package is put on again. "apk fix" with no package named is what
// repairs every package so marked (apk-tools-2.14-app_fix.c), and
// simulated it changes nothing, opens the database to read only
// (apk.8-2.14.scd) and prints one line for each:
//
//	(1/1) Reinstalling patchbreech-test-broken-post (2.0-r0)
//
// or, when no repository has the package's file to put it on again from,
// the same with "[APK unavailable, skipped]" before the word
// (apk-tools-2.14-commit.c).
var apkBroken = regexp.MustCompile(`^\(\d+/\d+\) (?:\[APK unavailable, skipped\] )?Reinstalling (\S+) \((\S+)\)\s*$`)

// withBroken adds to what a scan found the packages apk has marked as
// broken, each as a package whose installation did not finish and not as
// an update. The simulation ends with an error when there is one to
// report, so what it printed is read whatever it ended with; an apk that
// cannot be asked prints no such line, and the updates are what they are.
func (p apkProvider) withBroken(ctx context.Context, found []Update) []Update {
	out, _ := p.x.Run(ctx, "apk", "fix", "--simulate")
	broken := parseApkBroken(out)
	if len(broken) == 0 {
		return found
	}
	found = append(found, broken...)
	// By name, and of two with one name the update before the package.
	sort.SliceStable(found, func(a, b int) bool {
		if found[a].Name != found[b].Name {
			return found[a].Name < found[b].Name
		}
		return found[a].Target > found[b].Target
	})
	return found
}

func parseApkBroken(out string) []Update {
	var found []Update
	for _, line := range strings.Split(out, "\n") {
		if m := apkBroken.FindStringSubmatch(strings.TrimRight(line, "\r")); m != nil {
			found = append(found, Update{Provider: "apk", Name: m[1], Current: m[2], Unfinished: true,
				Blocked: "apk" + unfinishedAs + "broken" + unfinishedRun + "apk fix " + m[1] + unfinishedThen})
		}
	}
	return found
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
