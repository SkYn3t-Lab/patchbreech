// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// The forms of the lines are those of each tool's documentation or source.
func TestToolchainAnswers(t *testing.T) {
	pipx, _, err := readPipxList(`{"pipx_spec_version":"0.1","venvs":{"black":{"metadata":{"main_package":{"package":"black","package_version":"24.2.0","pinned":true}}}}}`)
	if err != nil || len(pipx) != 1 || pipx[0].current != "24.2.0" || !strings.Contains(pipx[0].blocked, "pipx unpin black") {
		t.Errorf("pipx: %+v %v", pipx, err)
	}
	npm, err := readNpm(`{"dependencies":{"a":{"version":"1.0.0"},"@s/b":{"version":"2.0.0"}}}`, nil,
		`{"a":{"current":"1.0.0","wanted":"1.1.0","latest":"2.0.0"}}`, errors.New("exit status 1"))
	if err != nil {
		t.Error("npm ends with 1 when something is behind:", err)
	}
	if _, err := readNpm(`{}`, nil, ``, errors.New("no network")); err == nil {
		t.Error("an npm that failed and printed nothing is no empty list")
	}
	for name, c := range map[string]struct{ got, want []toolItem }{
		"npm": {npm, []toolItem{{name: "@s/b", current: "2.0.0"}, {name: "a", current: "1.0.0", latest: "2.0.0"}}},
		"uv":  {readUvList("black v24.2.0\n- black\n- blackd\nruff v0.1.0\n- ruff\n", "black v24.2.0 [latest: 24.3.0]\n- black\n"), []toolItem{{name: "black", current: "24.2.0", latest: "24.3.0"}, {name: "ruff", current: "0.1.0"}}},
		"uv held": {readUvList("black v24.2.0 [required: <24.3.0]\n- black\nruff v0.1.0 [required: ==0.1.0]\n- ruff\n", "black v24.2.0 [latest: 24.3.0]\n- black\n"),
			[]toolItem{{name: "black", current: "24.2.0", latest: "24.3.0", blocked: uvHeld("black", "<24.3.0")}, {name: "ruff", current: "0.1.0"}}},
		"cargo": {readCargoList("ripgrep v13.0.0:\n    rg\nmine v0.1.0 (/home/x/mine):\n    mine\n"), []toolItem{{name: "ripgrep", current: "13.0.0"}}},
		"gem":   {readGem("rake (13.0.0, 12.0.0)\njson (default: 2.6.0)\n", "rake (13.0.0 < 13.2.1)\n"), []toolItem{{name: "rake", current: "13.0.0", latest: "13.2.1"}, {name: "json", current: "2.6.0"}}},
		"rustup": {readRustupCheck("stable-x86_64-unknown-linux-gnu - update available: 1.80.0 (051478957 2024-07-21) -> 1.81.0 (eeb90cda1 2024-09-04)\nrustup - up to date: 1.27.1\n"),
			[]toolItem{{name: "stable-x86_64-unknown-linux-gnu", current: "1.80.0", latest: "1.81.0"}, {name: "rustup", current: "1.27.1"}}},
	} {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("%s: %+v", name, c.got)
		}
	}
	if v := readCargoSearch("ripgrep = \"14.1.1\"    # search\n", "ripgrep"); v != "14.1.1" {
		t.Error("cargo search:", v)
	}
	if v := readCargoSearch("ripgrep-all = \"1.0.0\"\n", "ripgrep"); v != "" {
		t.Error("another crate's version was taken:", v)
	}
	built := readGoVersion("/h/go/bin/x: go1.22\n\tpath\texample.com/m/cmd/x\n\tmod\texample.com/m\tv1.0.0\th1:abc=\n/h/go/bin/y: go1.22\n\tpath\texample.com/y\n\tmod\texample.com/y\t(devel)\t\n")
	if len(built) != 1 || built[0] != (goProgram{"x", "example.com/m/cmd/x", "example.com/m", "v1.0.0"}) {
		t.Errorf("go: %+v", built)
	}
}

// A person's tool is run as that person, its program is named with whose it
// is, and nothing is run on a machine that has none.
func TestToolchainPerPerson(t *testing.T) {
	home := filepath.Join(t.TempDir(), "alice")
	var ran []string
	p := &toolProvider{spec: cargoSpec, root: t.TempDir(), homes: func() []string { return []string{home} },
		asOwner: func(_ context.Context, at string, _ []string, _ string, args ...string) (string, error) {
			if at != home {
				t.Error("not run as the owner of", home)
			}
			ran = append(ran, strings.Join(args, " "))
			switch args[0] {
			case "search":
				return "hello = \"1.1.0\"\n", nil
			}
			return "hello v1.0.0:\n    hello\n", nil
		}}
	ctx := context.Background()
	if len(p.spec.places(p)) != 0 {
		t.Fatal("a machine without cargo has a place")
	}
	for _, f := range []string{".cargo/.crates.toml", ".cargo/bin/cargo"} {
		os.MkdirAll(filepath.Dir(filepath.Join(home, f)), 0o755)
		os.WriteFile(filepath.Join(home, f), nil, 0o755)
	}
	found, err := p.Scan(ctx)
	want := []model.Update{{Provider: "cargo", Name: "hello (alice)", Current: "1.0.0", Target: "1.1.0"}}
	if err != nil || !reflect.DeepEqual(found, want) {
		t.Fatalf("%+v %v", found, err)
	}
	if s := p.Software(ctx); len(s) != 1 || s[0].Name != "hello (alice)" {
		t.Errorf("software: %+v", s)
	}
	if err := p.Apply(ctx, found); err != nil || ran[len(ran)-1] != "install hello" {
		t.Error(ran, err)
	}
	for _, bad := range []string{"--root=/ (alice)", "hello (bob)", "hello"} {
		if err := p.Apply(ctx, []model.Update{{Name: bad}}); err == nil {
			t.Error("installed", bad)
		}
	}
	os.Remove(filepath.Join(home, ".cargo/bin/cargo"))
	if _, err := p.Scan(ctx); err == nil || !strings.Contains(err.Error(), "was not found") {
		t.Error("a missing program needs its sentence:", err)
	}
}

// On FreeBSD the system's own packages put Python modules where pip puts its
// machine-wide ones, and there need not be a pip at all.
func TestPipLeavesTheSystemsModulesAlone(t *testing.T) {
	root := t.TempDir()
	module := func(name, by string) {
		dir := filepath.Join(root, "usr/local/lib/python3.12/site-packages", name+".dist-info")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if by != "" {
			os.WriteFile(filepath.Join(dir, "INSTALLER"), []byte(by+"\n"), 0o644)
		}
	}
	p := &toolProvider{spec: pipSpec, root: root, homes: func() []string { return nil }}
	module("numpy-2.4.6", "")
	module("pip-26.0", "pip")
	if got := pipSpec.places(p); len(got) != 0 {
		t.Errorf("the system's modules are taken for pip's: %+v", got)
	}
	module("requests-2.32.0", "pip")
	if got := pipSpec.places(p); len(got) != 1 {
		t.Errorf("what pip installed is not found: %+v", got)
	}
	list, err := readPipList(`[{"name":"numpy","version":"2.4.6","location":"/x","installer":""},{"name":"requests","version":"2.32.0","location":"/x","installer":"pip"}]`)
	if err != nil || len(list) != 2 || list[0].Installer != "" || list[1].Installer != "pip" {
		t.Errorf("who installed them is not read: %+v, %v", list, err)
	}
}
