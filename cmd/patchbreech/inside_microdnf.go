// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// microdnfProvider asks an image that has only microdnf, as the minimal ones
// of Red Hat and its relatives do. It has no list of pending updates, but it
// prints the whole of what it would do before it asks whether to do it, and
// is told beforehand that the answer is no. It says nothing of security.
//
// It is for containers and for nothing else: no machine is updated with it.
type microdnfProvider struct{ x Executor }

func (microdnfProvider) Name() string { return "dnf" }

func (p microdnfProvider) Present(ctx context.Context) bool {
	_, err := p.x.Run(ctx, "microdnf", "--help")
	return err == nil
}

// Refresh does nothing: the plan is made on lists fetched for it.
func (microdnfProvider) Refresh(context.Context) error { return nil }

func (p microdnfProvider) Scan(ctx context.Context) ([]Update, error) {
	// microdnf 3.8, of version 8, takes yes for an answer unless told
	// otherwise, so this word is what keeps it from installing.
	out, err := p.x.Run(ctx, "microdnf", "upgrade", "--assumeno", "--refresh")
	if err != nil {
		return nil, err
	}
	return parseMicrodnf(out)
}

func (p microdnfProvider) Apply(ctx context.Context, updates []Update) error {
	args := []string{"-y", "upgrade"}
	for _, u := range updates {
		args = append(args, u.Name)
	}
	_, err := p.x.Run(ctx, "microdnf", args...)
	return err
}

var microdnfCount = regexp.MustCompile(`^ ?Upgrading:\s+(\d+) packages?$`)

// versionOf is the "version-release" of a package written in full, with its
// epoch in front when it has one other than 0, as rpm writes it.
func versionOf(nevra string) string {
	dot := strings.LastIndex(nevra, ".")
	if dot < 0 {
		return ""
	}
	rest, release, ok := cutLast(nevra[:dot], "-")
	_, version, also := cutLast(rest, "-")
	if !ok || !also {
		return ""
	}
	return strings.TrimPrefix(version, "0:") + "-" + release
}

func cutLast(s, sep string) (before, after string, ok bool) {
	if i := strings.LastIndex(s, sep); i > 0 {
		return s[:i], s[i+len(sep):], true
	}
	return s, "", false
}

// parseMicrodnf reads the plan. Under "Upgrading:" stands each new package,
// written in full, with the one it replaces on the line below. The plan ends
// with how many there are, which has to be as many as were read: a plan that
// cannot be read is never "nothing is out of date".
func parseMicrodnf(out string) ([]Update, error) {
	var found []Update
	upgrading := false
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
		if m := microdnfCount.FindStringSubmatch(line); m != nil {
			if n, _ := strconv.Atoi(m[1]); n != len(found) {
				return nil, fmt.Errorf("microdnf would upgrade %d packages, and %d of them could be read", n, len(found))
			}
			return found, nil
		}
		f := strings.Fields(line)
		switch {
		case len(f) == 0:
		case !strings.HasPrefix(line, " "):
			upgrading = f[0] == "Upgrading:"
			if line == "Nothing to do." {
				return nil, nil
			}
		case !upgrading:
		case f[0] == "replacing" && len(f) == 2 && len(found) > 0:
			// One package can take the place of several: its own is the
			// one of the same name.
			if u := &found[len(found)-1]; nevraKey(f[1]) == u.Name || u.Current == "" {
				u.Current = versionOf(f[1])
			}
		case nevraKey(f[0]) != "" && versionOf(f[0]) != "":
			found = append(found, Update{Provider: "dnf", Name: nevraKey(f[0]), Target: versionOf(f[0])})
		}
	}
	return nil, errors.New("microdnf did not say what it would do")
}
