// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// The forms are those the tools write.
func TestLockfiles(t *testing.T) {
	for name, c := range map[string]struct {
		file, text string
		want       []library
	}{
		"npm": {"package-lock.json", `{"lockfileVersion":3,"packages":{"":{"name":"mine","version":"1.0.0"},"node_modules/@a/b":{"version":"2.0.0"},"node_modules/x/node_modules/y":{"version":"3.0.0"},"node_modules/l":{"link":true}}}`,
			[]library{{"npm", "@a/b", "2.0.0"}, {"npm", "y", "3.0.0"}}},
		"npm 1":        {"package-lock.json", `{"lockfileVersion":1,"dependencies":{"a":{"version":"1.0.0","dependencies":{"b":{"version":"2.0.0"}}}}}`, []library{{"npm", "a", "1.0.0"}, {"npm", "b", "2.0.0"}}},
		"requirements": {"requirements.txt", "Django==4.2.1 \\\n    --hash=sha256:ab\nrequests[socks]==2.31.0 ; python_version > '3'\nflask>=2\n-r other.txt\nx==1.*\n", []library{{"PyPI", "django", "4.2.1"}, {"PyPI", "requests", "2.31.0"}}},
		"pipenv":       {"Pipfile.lock", `{"default":{"Zope.Interface":{"version":"==6.0"}},"develop":{"e":{"editable":true}}}`, []library{{"PyPI", "zope-interface", "6.0"}}},
		"uv":           {"uv.lock", "version = 1\n[[package]]\nname = \"idna\"\nversion = \"3.6\"\nsource = { registry = \"https://pypi.org/simple\" }\n[[package]]\nname = \"mine\"\nversion = \"0.1\"\nsource = { editable = \".\" }\n", []library{{"PyPI", "idna", "3.6"}}},
		"cargo":        {"Cargo.lock", "[[package]]\nname = \"mine\"\nversion = \"0.1.0\"\n\n[[package]]\nname = \"time\"\nversion = \"0.1.45\"\nsource = \"registry+https://github.com/rust-lang/crates.io-index\"\n", []library{{"crates.io", "time", "0.1.45"}}},
		"go":           {"go.mod", "module m\n\ngo 1.22\n\nrequire example.com/a v1.0.0\nrequire (\n\texample.com/b v2.0.0+incompatible // indirect\n\texample.com/c v1.0.0\n)\nreplace example.com/c => ../c\n", []library{{"Go", "example.com/a", "1.0.0"}, {"Go", "example.com/b", "2.0.0+incompatible"}}},
		"gems":         {"Gemfile.lock", "GEM\n  remote: https://rubygems.org/\n  specs:\n    nokogiri (1.15.0-x86_64-linux)\n      racc (~> 1.4)\n    rack (2.2.4)\n\nPATH\n  specs:\n    mine (1.0)\n", []library{{"RubyGems", "nokogiri", "1.15.0"}, {"RubyGems", "rack", "2.2.4"}}},
	} {
		got, err := lockfileReaders[c.file]([]byte(c.text))
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
}

func TestLockfilesFound(t *testing.T) {
	root := t.TempDir()
	for _, f := range []string{"app/go.mod", "app/node_modules/x/package-lock.json", "app/notes.txt"} {
		os.MkdirAll(filepath.Dir(filepath.Join(root, f)), 0o755)
		os.WriteFile(filepath.Join(root, f), nil, 0o644)
	}
	files, err := lockfilesIn(context.Background(), []string{root})
	if err != nil || !reflect.DeepEqual(files, []string{filepath.Join(root, "app/go.mod")}) {
		t.Error(files, err)
	}
	if _, err := lockfilesIn(context.Background(), []string{"relative", filepath.Join(root, "none")}); err == nil {
		t.Error("a folder that cannot be read needs its sentence")
	}
	got := lockfileUpdates([]string{"/p/go.mod"}, map[string][]library{"/p/go.mod": {{"Go", "example.com/a", "1.0.0"}}},
		[]model.Update{{Provider: "go", Name: "example.com/a", Current: "1.0.0", Target: "1.0.1", Security: true}})
	if len(got) != 1 || got[0].Provider != lockfileKind || got[0].Name != "example.com/a 1.0.0 (/p/go.mod)" || got[0].Blocked == "" {
		t.Errorf("%+v", got)
	}
}
