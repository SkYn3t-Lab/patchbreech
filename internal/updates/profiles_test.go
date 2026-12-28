// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"reflect"
	"testing"
)

// The forms are those of Nix's and Guix's manuals and sources, and of VS
// Code's command line.
func TestProfileAndExtensionAnswers(t *testing.T) {
	hash := "/nix/store/i6i08pl20rh0lm46g38wk3bfnvhdl43d-"
	elements, err := readNixProfile(`{"version":3,"elements":{"gdb":{"attrPath":"legacyPackages.x86_64-linux.gdb","originalUrl":"flake:nixpkgs","url":"github:NixOS/nixpkgs/7b38","storePaths":["` + hash + `gdb-11.1"]},"byhand":{"storePaths":["` + hash + `x-1.0"]}}}`)
	if err != nil || len(elements) != 2 || elements[0].ref != "" || elements[1].ref != "flake:nixpkgs#legacyPackages.x86_64-linux.gdb" {
		t.Fatalf("%+v %v", elements, err)
	}
	if v := nixVersion(elements[1].paths); v != "11.1" {
		t.Error("version:", v)
	}
	if _, err := readNixProfile(`{"version":2,"elements":[]}`); err == nil {
		t.Error("an older form needs its sentence")
	}
	for name, c := range map[string]struct{ out, want string }{
		"same":    {`{"v":"11.1","o":["` + hash + `gdb-11.1"]}`, ""},
		"newer":   {`{"v":"12.0","o":["` + hash + `gdb-12.0"]}`, "12.0"},
		"rebuilt": {`{"v":"11.1","o":["` + hash + `gdb-11.1-x"]}`, "newer build"},
		"nothing": {`error`, ""},
	} {
		if got := nixNewer(c.out, elements[1].paths, "11.1"); got != c.want {
			t.Errorf("%s: %q", name, got)
		}
	}
	for name, c := range map[string]struct{ got, want []toolItem }{
		"nix-env": {readNixEnv("firefox-1.0.4      < 1.0.7\nautoconf-2.59      = 2.59\nacrobat-reader-7.0 - ?\n"),
			[]toolItem{{name: "firefox", current: "1.0.4", latest: "1.0.7"}, {name: "autoconf", current: "2.59"}, {name: "acrobat-reader", current: "7.0"}}},
		"guix": {readGuixInstalled("hello\t2.10\tout\t/gnu/store/x-hello-2.10\nnot a row\n"), []toolItem{{name: "hello", current: "2.10"}}},
		"extensions": {readExtensions("Extensions installed on SSH: host1:\nms-python.python@2024.1.0\nredhat.vscode-yaml@1.14.0\n"),
			[]toolItem{{name: "ms-python.python", current: "2024.1.0"}, {name: "redhat.vscode-yaml", current: "1.14.0"}}},
	} {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("%s: %+v", name, c.got)
		}
	}
}
