// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"regexp"
	"sort"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// apkProvider covers Alpine Linux.
type apkProvider struct{ x hostos.Executor }

func (apkProvider) Name() string { return "apk" }

func (p apkProvider) Present(ctx context.Context) bool {
	_, err := p.x.Run(ctx, "apk", "--version")
	return err == nil
}

// One line per package that has a newer version:
//
//	libssl3-3.3.7-r0 x86_64 {openssl} (Apache-2.0) [upgradable from: libssl3-3.3.0-r2]
//
// A version starts at the last hyphen that is followed by a digit. The
// release at its end, such as "-r0", can be missing (apk-package.5.scd, in
// vendor-docs/alpine/version-order-2026-10-07/), and is for the parts of
// OpenWrt's web interface, whose versions end with a commit:
// luci-26.358.38238~4f54d58.
var apkLine = regexp.MustCompile(`^(\S+)-(\d[^-\s]*(?:-r\d+)?) .*\[upgradable from: \S+-(\d[^-\s]*(?:-r\d+)?)\]`)

func (p apkProvider) Scan(ctx context.Context) ([]model.Update, error) {
	out, err := p.x.Run(ctx, "apk", "list", "-u")
	if err != nil {
		return nil, err
	}
	found, odd := readApk(out)
	odd.Say("apk", len(found))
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
func (p apkProvider) withBroken(ctx context.Context, found []model.Update) []model.Update {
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

func parseApkBroken(out string) []model.Update {
	var found []model.Update
	for _, line := range strings.Split(out, "\n") {
		if m := apkBroken.FindStringSubmatch(strings.TrimRight(line, "\r")); m != nil {
			found = append(found, model.Update{Provider: "apk", Name: m[1], Current: m[2], Unfinished: true,
				Blocked: unfinishedReason("apk", "broken", "apk fix "+m[1])})
		}
	}
	return found
}

func parseApk(out string) []model.Update {
	found, _ := readApk(out)
	return found
}

// readApk is parseApk, with a count of the lines that are not rows. What
// apk says of itself, its lines that begin "WARNING:", and the row of a
// package that is installed and has nothing newer are known and not
// counted.
func readApk(out string) (found []model.Update, odd unread) {
	for _, line := range strings.Split(out, "\n") {
		if m := apkLine.FindStringSubmatch(line); m != nil {
			found = append(found, model.Update{Provider: "apk", Name: m[1], Current: m[3], Target: m[2]})
		} else if s := strings.TrimSpace(line); s != "" && !strings.HasPrefix(s, "WARNING: ") && !strings.HasSuffix(s, " [installed]") {
			odd.add(line)
		}
	}
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	return found, odd
}

func (p apkProvider) Refresh(ctx context.Context) error {
	_, err := p.x.Run(ctx, "apk", "update", "-q")
	return err
}

func (p apkProvider) Apply(ctx context.Context, updates []model.Update) error {
	_, err := p.x.Run(Joined(ctx), "apk", append([]string{"add", "-u", "-q"}, Names(updates)...)...)
	return err
}

// What apk does when a package's script fails, as seen on Alpine 3.20
// with apk run as Apply runs it (testdata/apk-failed-pre.txt and
// testdata/apk-failed-post.txt): it prints what the script printed and
// then one line of its own,
//
//	ERROR: <name>-<version>.pre-upgrade: script exited with error 1
//
// ends with status 1, and has the package at the new version all the
// same, whether the script ran before the files were put on or after. apk
// marks such a package as broken, which is what a scan reports of it
// (withBroken), so a job says the same: it has failed, with apk's word for
// it, what to run, and what its script printed. A package at its target
// that apk has not marked is installed.

// apkInstalled is a line of "apk list -I", which starts as a line of a
// scan does, with the name and the version.
var apkInstalled = regexp.MustCompile(`^(\S+)-(\d[^-\s]*(?:-r\d+)?) `)

// Confirm asks apk which packages it has marked as broken, as a scan does
// and with a scan's words, and then for the installed version of each of
// the others. Its manual says of that option: "Consider only installed
// packages".
func (p apkProvider) Confirm(ctx context.Context, asked []model.Update) map[string]vouched {
	said := map[string]vouched{}
	// The simulation ends with an error when there is a package to repair.
	fix, _ := p.x.Run(ctx, "apk", "fix", "--simulate")
	want := map[string]bool{}
	for _, u := range asked {
		want[u.Name] = true
	}
	for _, b := range parseApkBroken(fix) {
		if want[b.Name] {
			said[b.Name] = vouched{why: b.Blocked}
		}
	}
	out, err := p.x.Run(ctx, "apk", append([]string{"list", "-I"}, Names(asked)...)...)
	if err != nil {
		return said
	}
	have := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if m := apkInstalled.FindStringSubmatch(line); m != nil {
			have[m[1]] = m[2]
		}
	}
	// With nothing read, nothing is said: the question may not have been
	// understood.
	if len(have) == 0 {
		return said
	}
	for _, u := range asked {
		if _, broken := said[u.Name]; broken {
			continue
		}
		version, ok := have[u.Name]
		if !ok {
			said[u.Name] = vouched{why: "apk no longer has this package installed"}
			continue
		}
		d, answered := apkCompare(version, u.Target)
		switch {
		case !answered:
		case d < 0:
			said[u.Name] = vouched{why: "apk has this package installed at " + version + ", not at " + u.Target}
		default:
			said[u.Name] = vouched{there: true}
		}
	}
	return said
}

// apkSaid finds what an install printed of one package's script: apk's
// own line that the script ended with an error, and before it the lines
// the script printed, back to another line of apk's.
func apkSaid(printed, name string) string {
	lines := strings.Split(printed, "\n")
	for i, l := range lines {
		rest, ok := strings.CutPrefix(l, "ERROR: "+name+"-")
		// What follows the name is a version, which begins with a digit:
		// another package's name can begin with this one's.
		if !ok || rest == "" || rest[0] < '0' || rest[0] > '9' || !strings.Contains(rest, ": script exited with error ") {
			continue
		}
		said := []string{l}
		for j := i - 1; j >= 0 && len(said) < 5; j-- {
			if strings.HasPrefix(lines[j], "ERROR: ") || strings.HasPrefix(lines[j], "WARNING: ") {
				break
			}
			said = append([]string{strings.TrimSpace(lines[j])}, said...)
		}
		return strings.Join(said, "; ")
	}
	return ""
}

// WordsFor is what a failed install printed about one package.
func (apkProvider) WordsFor(printed, name string) string { return apkSaid(printed, name) }
