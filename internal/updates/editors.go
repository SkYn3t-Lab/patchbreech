// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Extensions of Visual Studio Code and its open builds, one person and one
// editor at a time, through the editor's own command (VS Code's page "Command
// line interface").
//
// Which version is the newest is only known for VSCodium, whose gallery is
// Open VSX (VSCodium's docs/extensions.md) and has a published interface,
// GET /api/{namespace}/{extension}. The gallery of Microsoft's builds has no
// published interface, so their extensions are listed and can be installed
// and removed, and nothing is reported as pending for them.
//
// Plugins of JetBrains' tools are not looked after: their command line
// documents only "installPlugins", with no way to list what is installed or
// what is newer.

const editorKind = "editor-extensions"

type editor struct {
	label, command, dir string
	openVSX             bool
}

// The first that is there wins for a folder two of them share.
var editors = []editor{
	{"VSCodium", "codium", ".vscode-oss/extensions", true},
	{"Code - OSS", "code-oss", ".vscode-oss/extensions", false},
	{"Visual Studio Code", "code", ".vscode/extensions", false},
	{"Visual Studio Code Insiders", "code-insiders", ".vscode-insiders/extensions", false},
}

// openVSX is Open VSX, and another address in a test.
var openVSX = struct {
	at    string
	local bool
}{at: "https://open-vsx.org"}

var editorSpec = &toolSpec{
	kind: editorKind,
	places: func(t *toolProvider) []toolPlace {
		var out []toolPlace
		for _, home := range t.homes() {
			var taken []string
			for _, e := range editors {
				if slices.Contains(taken, e.dir) {
					continue
				}
				if any, _ := filepath.Glob(filepath.Join(home, e.dir, "*")); len(any) == 0 {
					continue
				}
				bin := firstProgram(t.system(e.command)...)
				if bin == "" {
					continue
				}
				taken = append(taken, e.dir)
				out = append(out, toolPlace{who: filepath.Base(home) + ", " + e.label, home: home, bin: bin, dir: e.command})
			}
		}
		return out
	},
	list: func(ctx context.Context, t *toolProvider, at toolPlace) ([]toolItem, error) {
		out, err := t.run(ctx, at, toolQuick, nil, at.bin, "--list-extensions", "--show-versions")
		if err != nil {
			return nil, err
		}
		items := readExtensions(out)
		if !slices.ContainsFunc(editors, func(e editor) bool { return e.command == at.dir && e.openVSX }) {
			return items, nil
		}
		var failures []error
		for i := range items {
			if i == 200 {
				failures = append(failures, fmt.Errorf("only the first 200 of %d extensions were looked up", len(items)))
				break
			}
			latest, err := openVSXLatest(ctx, t.proxy, items[i].name)
			if err != nil {
				failures = append(failures, fmt.Errorf("%s: %w", items[i].name, err))
				break // one sentence is enough when it cannot be reached
			}
			if releaseNewer(latest, items[i].current) {
				items[i].latest = latest
			}
		}
		return items, errors.Join(failures...)
	},
	upgrade: func(ctx context.Context, t *toolProvider, at toolPlace, name string) error {
		_, err := t.run(ctx, at, toolLong, nil, at.bin, "--install-extension", name, "--force")
		return err
	},
	remove: func(ctx context.Context, t *toolProvider, at toolPlace, name string) (string, error) {
		return t.run(ctx, at, toolSlow, nil, at.bin, "--uninstall-extension", name)
	},
	install: func(ctx context.Context, t *toolProvider, at toolPlace, name, version string) (string, error) {
		return t.run(ctx, at, toolLong, nil, at.bin, "--install-extension", atVersion(name, "@", version), "--force")
	},
}

// An extension is "publisher.name@version"; other lines, such as a heading,
// are not taken.
var extensionLine = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9_-]*\.[A-Za-z0-9][A-Za-z0-9._-]*)@([0-9][A-Za-z0-9.+-]*)\s*$`)

func readExtensions(out string) (items []toolItem) {
	for _, line := range strings.Split(out, "\n") {
		if m := extensionLine.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			items = append(items, toolItem{name: m[1], current: m[2]})
		}
	}
	return items
}

// openVSXLatest is the newest released version Open VSX has, or nothing when
// it does not have the extension.
func openVSXLatest(ctx context.Context, proxy, id string) (string, error) {
	publisher, name, _ := strings.Cut(id, ".")
	ctx, cancel := context.WithTimeout(ctx, toolQuick)
	defer cancel()
	resp, err := (releaseProvider{proxy: proxy, public: !openVSX.local}).get(ctx, openVSX.at+"/api/"+publisher+"/"+name)
	if err != nil {
		if strings.HasSuffix(err.Error(), http.StatusText(http.StatusNotFound)) {
			return "", nil
		}
		return "", err
	}
	defer resp.Body.Close()
	var answer struct {
		Version    string `json:"version"`
		PreRelease bool   `json:"preRelease"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 4<<20)).Decode(&answer); err != nil {
		return "", errors.New("what Open VSX answered could not be read")
	}
	if answer.PreRelease || !toolVersion.MatchString(answer.Version) {
		return "", nil
	}
	return answer.Version, nil
}
