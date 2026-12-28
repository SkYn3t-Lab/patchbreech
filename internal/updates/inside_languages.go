// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// What is out of date among the packages of a language that an image was
// built with: Python's, Node's and Ruby's. Each language's own tool says it,
// in the container made to be asked (inside_updates.go), where the image has
// that tool. It says what is newest, which is not always what the program in
// the image can take: that is for whoever builds the image to know.
//
// What was compiled into a program, as with Go, or packed into a jar, no
// tool in the image can list: see inside_compiled.go.

// languageScript asks each tool there is, one after the other, and marks
// where the words of each begin and with which status it ended. Node's looks
// in the folder the image starts in, and among what is installed for all.
const languageScript = `
ask() { kind=$1; shift; command -v "$1" >/dev/null 2>&1 || return 0; echo "#ask $kind"; "$@" 2>/dev/null; echo; echo "#end $kind $?"; }
pip=
for p in python3 python; do command -v $p >/dev/null 2>&1 && $p -m pip --version >/dev/null 2>&1 && { pip=$p; break; }; done
[ -z "$pip" ] || ask pip $pip -m pip list --outdated --format json --disable-pip-version-check
ask npm npm outdated --global --json
[ ! -f package.json ] || ask npm npm outdated --json
ask gem gem outdated
exit 0
`

var gemLine = regexp.MustCompile(`^(\S+) \((\S+) < (\S+)\)$`)

// parseLanguages reads what the script printed, and names the tools whose
// answer could not be had.
func parseLanguages(out string) (found []model.Update, failed []string) {
	kind, text := "", ""
	seen := map[string]bool{}
	add := func(name, current, target string) {
		if u := (model.Update{Provider: kind, Name: name, Current: current, Target: target}); name != "" && target != "" && current != target && !seen[kind+name+current] {
			seen[kind+name+current] = true
			found = append(found, u)
		}
	}
	for _, line := range strings.Split(out, "\n") {
		if k, ok := strings.CutPrefix(line, "#ask "); ok {
			kind, text = k, ""
			continue
		}
		if !strings.HasPrefix(line, "#end ") {
			text += line + "\n"
			continue
		}
		ok := false
		switch kind {
		case "pip":
			var list []struct {
				Name, Version string
				Latest        string `json:"latest_version"`
			}
			if ok = json.Unmarshal([]byte(text), &list) == nil; ok {
				for _, p := range list {
					add(p.Name, p.Version, p.Latest)
				}
			}
		case "npm":
			// It ends with 1 when there is something, and prints an object
			// by name, or nothing at all. A failure is an object too.
			var list map[string]json.RawMessage
			ok = strings.TrimSpace(text) == "" && strings.HasSuffix(line, " 0") || json.Unmarshal([]byte(text), &list) == nil
			if _, is := list["error"]; is {
				ok, list = false, nil
			}
			for name, raw := range list {
				var p struct{ Current, Latest string }
				if json.Unmarshal(raw, &p) == nil && p.Current != "" {
					add(name, p.Current, p.Latest)
				}
			}
		case "gem":
			ok = strings.HasSuffix(line, " 0")
			for _, l := range strings.Split(text, "\n") {
				if m := gemLine.FindStringSubmatch(strings.TrimSpace(l)); m != nil {
					add(m[1], m[2], m[3])
				}
			}
		}
		if !ok {
			failed = append(failed, kind)
		}
		kind, text = "", ""
	}
	sort.SliceStable(found, func(a, b int) bool {
		if found[a].Provider != found[b].Provider {
			return found[a].Provider < found[b].Provider
		}
		return found[a].Name < found[b].Name
	})
	return found, failed
}

// lateLanguages asks the container made to be asked.
func lateLanguages(ctx context.Context, x hostos.Executor) ([]model.Update, error) {
	out, err := x.Run(ctx, "sh", "-c", languageScript)
	if err != nil {
		return nil, fmt.Errorf("the packages of the languages in its image could not be asked about: %w", err)
	}
	found, failed := parseLanguages(out)
	if len(failed) > 0 {
		return found, fmt.Errorf("%s in its image did not say what is out of date", strings.Join(failed, " and "))
	}
	return found, nil
}
