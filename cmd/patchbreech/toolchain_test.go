// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package main

import (
	"os"
	"regexp"
	"runtime"
	"testing"
)

// The image and every other build use one toolchain, named in full in
// three places: go.mod, which a go command obeys by fetching it, the
// Dockerfile, whose tag would otherwise drift to whatever was pulled
// last, and the workflow that runs these tests on GitHub. The three
// agree, and these tests were built with it.
func TestOneToolchainBuildsEverything(t *testing.T) {
	read := func(name, pattern string) string {
		b, err := os.ReadFile("../../" + name)
		if err != nil {
			t.Fatal(err)
		}
		m := regexp.MustCompile(pattern).FindSubmatch(b)
		if m == nil {
			t.Fatalf("%s names no toolchain", name)
		}
		return string(m[1])
	}
	mod := read("go.mod", `(?m)^toolchain go(\d+\.\d+\.\d+)$`)
	image := read("Dockerfile", `(?m)^FROM golang:(\d+\.\d+\.\d+)-alpine AS build$`)
	if mod != image {
		t.Errorf("go.mod names Go %s and the Dockerfile Go %s", mod, image)
	}
	if hosted := read(".github/workflows/tests.yml", `(?m)^\s+go-version: '(\d+\.\d+\.\d+)'$`); mod != hosted {
		t.Errorf("go.mod names Go %s and the workflow that runs the tests Go %s", mod, hosted)
	}
	if got := runtime.Version(); got != "go"+mod {
		t.Errorf("these tests were built with %s, and go.mod names go%s", got, mod)
	}
}
