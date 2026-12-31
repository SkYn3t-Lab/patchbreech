// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// Trials: asking each package manager what installing some updates would
// install, without changing anything. A job that leaves some updates out
// uses the answer to keep them from arriving as dependencies (keepClear).
// Each parser is written from what that package manager really prints, and
// the tests hold a piece of that output.

// rpmArch is every architecture an rpm package can be built for that the
// transaction table of dnf may name.
var rpmArch = map[string]bool{"x86_64": true, "noarch": true, "aarch64": true, "i686": true, "i386": true, "armv7hl": true, "s390x": true, "ppc64le": true, "riscv64": true, "src": true}

// parseDnfTransaction reads the table dnf prints before it asks whether to
// go ahead. Each package is returned twice, as "name" and as "name.arch",
// because a scan names dnf's updates the second way.
//
// A row begins one space in from the margin. dnf prints a name too wide for
// its column alone on its line and the rest of the row on the next, further
// in; so a name that stands alone waits for the architecture beneath it.
func parseDnfTransaction(out string) []string {
	var names []string
	alone := ""
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 || !strings.HasPrefix(line, " ") {
			alone = ""
			continue
		}
		if !strings.HasPrefix(line, "  ") {
			// The start of a row.
			alone = ""
			if len(f) >= 2 && rpmArch[f[1]] {
				names = append(names, f[0], f[0]+"."+f[1])
			} else if len(f) == 1 {
				alone = f[0]
			}
			continue
		}
		// Further in: the rest of the row above, if that was a name alone.
		if alone != "" && rpmArch[f[0]] {
			names = append(names, alone, alone+"."+f[0])
		}
		alone = ""
	}
	return names
}

// WouldInstall asks dnf, which answers "no" to its own question and stops.
func (p dnfProvider) WouldInstall(ctx context.Context, updates []model.Update) ([]string, error) {
	out, err := p.dnf(ctx, append([]string{"upgrade", "--assumeno"}, Names(updates)...)...)
	// Saying no makes dnf exit with a failure, so the table is what counts.
	if !strings.Contains(out, "Transaction Summary") {
		if strings.Contains(out, "Nothing to do") {
			return nil, nil
		}
		if err == nil {
			err = errors.New("dnf printed no transaction")
		}
		return nil, err
	}
	return parseDnfTransaction(out), nil
}

// yumSaved is where yum keeps a transaction it was told not to carry out:
// "Your transaction was saved, rerun it with:" and then "yum load-transaction
// /tmp/yum_save_tx....yumtx" on the next line.
var yumSaved = regexp.MustCompile(`(?m)^\s*yum load-transaction (/tmp/yum_save_tx\.[A-Za-z0-9._-]+\.yumtx)\s*$`)

// WouldInstall asks yum, which answers "no" to its own question. Its table is
// dnf's (testdata/yum-assumeno-xcpng83.txt). yum keeps the transaction it did
// not carry out as a file, which is removed, so trials leave nothing behind.
func (p yumProvider) WouldInstall(ctx context.Context, updates []model.Update) ([]string, error) {
	out, err := p.x.Run(ctx, "yum", append([]string{"update", "--assumeno"}, Names(updates)...)...)
	if m := yumSaved.FindStringSubmatch(out); m != nil {
		p.x.Run(ctx, "rm", "-f", m[1])
	}
	if !strings.Contains(out, "Transaction Summary") {
		if strings.Contains(out, "No packages marked for update") {
			return nil, nil
		}
		if err == nil {
			err = errors.New("yum printed no transaction")
		}
		return nil, err
	}
	return parseDnfTransaction(out), nil
}

var zypperSolvable = regexp.MustCompile(`<solvable type="package" name="([^"]+)"`)

func parseZypperDryRun(out string) []string {
	var names []string
	for _, m := range zypperSolvable.FindAllStringSubmatch(out, -1) {
		names = append(names, m[1])
	}
	return names
}

// WouldInstall asks zypper for a dry run, in the form meant to be read by
// a program.
func (p zypperProvider) WouldInstall(ctx context.Context, updates []model.Update) ([]string, error) {
	out, err := p.x.Run(ctx, "zypper", append([]string{"--non-interactive", "--xmlout", "update", "--dry-run"}, Names(updates)...)...)
	if err != nil {
		return nil, err
	}
	if !strings.Contains(out, "<install-summary") {
		return nil, errors.New("zypper printed no summary")
	}
	return parseZypperDryRun(out), nil
}

var apkStep = regexp.MustCompile(`(?m)^\(\d+/\d+\) (?:Upgrading|Installing|Downgrading|Reinstalling|Replacing) (\S+)`)

func parseApkSimulation(out string) []string {
	var names []string
	for _, m := range apkStep.FindAllStringSubmatch(out, -1) {
		names = append(names, m[1])
	}
	return names
}

// WouldInstall asks apk to simulate.
func (p apkProvider) WouldInstall(ctx context.Context, updates []model.Update) ([]string, error) {
	out, err := p.x.Run(ctx, "apk", append([]string{"add", "-u", "--simulate"}, Names(updates)...)...)
	if err != nil {
		return nil, err
	}
	return parseApkSimulation(out), nil
}

var opkgStep = regexp.MustCompile(`(?m)^(?:Upgrading|Installing) (\S+) `)

func parseOpkgNoAction(out string) []string {
	var names []string
	for _, m := range opkgStep.FindAllStringSubmatch(out, -1) {
		names = append(names, m[1])
	}
	return names
}

// WouldInstall asks opkg to test only.
func (p opkgProvider) WouldInstall(ctx context.Context, updates []model.Update) ([]string, error) {
	out, err := p.x.Run(ctx, "opkg", append([]string{"--noaction", "upgrade"}, Names(updates)...)...)
	if err != nil {
		return nil, err
	}
	return parseOpkgNoAction(out), nil
}

var pkgDryLine = regexp.MustCompile(`(?m)^\t([^:\s]+): \S`)

func parsePkgDryRun(out string) []string {
	var names []string
	for _, m := range pkgDryLine.FindAllStringSubmatch(out, -1) {
		names = append(names, m[1])
	}
	return names
}

// WouldInstall asks pkg for a dry run.
func (p pkgProvider) WouldInstall(ctx context.Context, updates []model.Update) ([]string, error) {
	out, _, err := p.upgrade(ctx, append([]string{"-n", "-U"}, Names(updates)...)...)
	// A dry run that found something to do exits with a failure on some
	// versions of pkg, so the list is what counts.
	found := parsePkgDryRun(out)
	if len(found) == 0 && err != nil && !strings.Contains(out, "up to date") {
		return nil, err
	}
	return found, nil
}
