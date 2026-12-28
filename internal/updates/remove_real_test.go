// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// TestRemoveOnThisMachine takes a package off this machine with its real
// package manager and puts it back, and runs only where it is asked to, as
// root, on a machine kept for tests:
//
//	PATCHBREECH_REMOVE_REAL=<kind>:<package>[:<a package it needs>]
//
// The package is installed first, so that the test has something to take
// off. Named with what it needs, the test also asks for that to be taken
// off while the package is there, which must be refused and change nothing.
// At the end the package is there if it was before, and gone if it was not.
func TestRemoveOnThisMachine(t *testing.T) {
	spec := os.Getenv("PATCHBREECH_REMOVE_REAL")
	if spec == "" {
		t.Skip("PATCHBREECH_REMOVE_REAL names no package")
	}
	part := strings.Split(spec, ":")
	kind, name, needs := part[0], part[1], ""
	if len(part) > 2 {
		needs = part[2]
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	list := Removers(ctx, Providers("", Options{}, ""))
	var names []string
	for _, p := range list {
		names = append(names, p.Name())
	}
	t.Logf("what can uninstall here: %s", strings.Join(names, ", "))
	// The scan's own list of software says what is installed, by the names
	// an uninstall is then asked with.
	has := func(what string) bool {
		if kind == "flatpak" {
			// The scan lists a flatpak by its ID; a branch after the ID is
			// there to say which one a remote should send.
			what, _, _ = strings.Cut(what, "/")
		}
		_, software := Inventory(ctx, hostos.Local{}, true)
		return slices.ContainsFunc(software, func(p model.Package) bool { return p.Kind == kind && p.Name == what })
	}
	r := Removal{Kind: kind, Name: name}
	had := has(name)
	t.Logf("%s was installed before the test: %v", name, had)

	out, err := PutBack(ctx, list, r)
	if err != nil {
		t.Fatalf("installing %s: %v\n%s", name, err, out)
	}
	if !has(name) {
		t.Fatalf("%s was installed without an error, and the scan does not list a %s package of that name\n%s", name, kind, out)
	}
	t.Logf("installed %s, and the scan lists it", name)

	if needs != "" {
		if !has(needs) {
			t.Fatalf("%s is not listed, so nothing can be said about taking it off", needs)
		}
		out, err := Remove(ctx, list, Removal{Kind: kind, Name: needs})
		if err == nil {
			t.Errorf("taking off %s, which %s needs, ended without an error\n%s", needs, name, out)
		}
		if !has(needs) || !has(name) {
			t.Fatalf("after the refusal %s is there: %v, %s is there: %v\n%s", needs, has(needs), name, has(name), out)
		}
		t.Logf("%s, which %s needs, was refused and both are still there: %v", needs, name, err)
	}

	out, err = Remove(ctx, list, r)
	if err != nil {
		t.Fatalf("taking off %s: %v\n%s", name, err, out)
	}
	if has(name) {
		t.Fatalf("%s was taken off without an error, and the scan still lists it\n%s", name, out)
	}
	t.Logf("took off %s, and the scan no longer lists it", name)
	if needs != "" && !has(needs) {
		// apk and flatpak take what was installed only for the package.
		if kind != "apk" && kind != "flatpak" {
			t.Errorf("%s went with %s: only the package named may be taken off", needs, name)
		}
		t.Logf("%s went with %s", needs, name)
	}

	out, err = Remove(ctx, list, r)
	t.Logf("asked once more for %s, which is no longer there: error %v, said %q", name, err, strings.TrimSpace(out))

	if had {
		if out, err := PutBack(ctx, list, r); err != nil || !has(name) {
			t.Fatalf("putting %s back as it was: %v\n%s", name, err, out)
		}
		t.Logf("%s is back, as before the test", name)
	}
}
