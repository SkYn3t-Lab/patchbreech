// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package mcp

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// The manual's table of commands is the commands there are, each with the
// request it makes.
func TestTheManualListsEveryCommandOfTheAPI(t *testing.T) {
	manual, err := os.ReadFile(filepath.Join("..", "..", "docs", "API.md"))
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]string{}
	for _, m := range regexp.MustCompile("(?m)^\\| `patchbreech api ([a-z-]+)` \\| `([A-Z]+ [^`]+)` \\|$").FindAllSubmatch(manual, -1) {
		listed[string(m[1])] = string(m[2])
	}
	for _, tool := range tools {
		name, request := commandName(tool.name), tool.method+" "+tool.path
		if listed[name] != request {
			t.Errorf("docs/API.md says of %s: %q, and it asks for %s", name, listed[name], request)
		}
		delete(listed, name)
	}
	for name := range listed {
		t.Errorf("docs/API.md lists %s, which is no command", name)
	}
}
