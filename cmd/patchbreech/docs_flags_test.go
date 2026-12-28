// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package main

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/mcp"
)

// Every --flag the README and the documents name is one the program
// defines, and every flag the program defines is named in one of them: a
// flag that was renamed or removed cannot stay in a document, and a new
// one cannot go unsaid.
func TestTheDocumentsNameTheProgramsFlags(t *testing.T) {
	sources, _ := filepath.Glob("*.go")
	parts, _ := filepath.Glob("../../internal/*/*.go")
	sources = append(sources, parts...)
	var code strings.Builder
	for _, name := range sources {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		code.Write(b)
	}
	defined := map[string]bool{}
	for _, pattern := range []string{
		`flag\.\w+\(\s*"([a-z0-9-]+)"`,
		// A command with options of its own keeps them in a set named options.
		`options\.\w+\(\s*"([a-z0-9-]+)"`,
		`flag\.\w*Var\(\s*&?[\w.]+,\s*"([a-z0-9-]+)"`,
		`flag\.\w+Var\(\s*&?[\w.]+,\s*(?:environ\.)?[eE]arlier\("([a-z0-9-]+)"\)`,
	} {
		for _, m := range regexp.MustCompile(pattern).FindAllStringSubmatch(code.String(), -1) {
			defined[m[1]] = true
		}
	}
	if len(defined) < 40 {
		t.Fatalf("only %d flags were found in the program: the way they are looked for no longer fits it", len(defined))
	}
	// Flags of other programs that the documents show in a command, and
	// the earlier spelling of one of this program's, which earlier() makes.
	// --check and --diff are Ansible's.
	// --user is for "patchbreech install home", which keeps it from the service.
	// --help is the answer of every part, and no option that one of them defines.
	// Watchtower's names for options, in the table of what each is called here.
	foreign := map[string]bool{"cooldown-delay": true, "disk-space-max": true, "disk-space-warn": true, "registry-tls-min-version": true, "registry-tls-skip": true, "tlsverify": true,
		"check": true, "diff": true, "help": true, "user": true, "system": true, "enable": true, "name": true, "now": true, "list": true, "enrol-file": true, "enrol": true,
		"link": true, "rolling-restart": true, "enable-lifecycle-hooks": true, "update-on-start": true,
		"http-api-update": true, "git-enable": true, "git-auth-token": true, "git-password": true, "git-username": true, "git-dockerfile": true, "git-context": true, "http-api-containers": true, "http-api-metrics": true, "http-api-periodic-polls": true, "http-api-host": true, "http-api-port": true,
		"http-api-token": true, "http-api-tls-cert": true, "http-api-tls-key": true}
	documents, _ := filepath.Glob("../../docs/*.md")
	documents = append(documents, "../../README.md")
	named := map[string]string{}
	for _, name := range documents {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile(`(?:^|[^\w-])--([a-z][a-z0-9-]+)`).FindAllStringSubmatch(string(b), -1) {
			named[m[1]] = filepath.Base(name)
		}
	}
	// The options of "patchbreech api" are made from the table of the API's
	// requests and defined nowhere by name. One that a document shows is a
	// flag of the program; none of them has to be shown, since each command
	// lists its own with --help and a test of that package holds the table
	// to the API's description.
	for _, option := range mcp.ApiOptions() {
		if _, shown := named[option]; shown {
			defined[option] = true
		}
	}
	var wrong []string
	for flag, where := range named {
		if !defined[flag] && !foreign[flag] {
			wrong = append(wrong, "--"+flag+" is named in "+where+" and the program has no such flag")
		}
	}
	for flag := range defined {
		if _, ok := named[flag]; !ok && !foreign[flag] {
			wrong = append(wrong, "--"+flag+" is a flag of the program that no document names")
		}
	}
	sort.Strings(wrong)
	for _, line := range wrong {
		t.Error(line)
	}
}
