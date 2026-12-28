// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"bufio"
	"context"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// menuEntries is where the packages of a Linux system put the entries of its
// menu: what has one is a program to whoever uses the computer, and the
// thousands of other packages are the system.
const menuEntries = "/usr/share/applications"

// MarkApps notes on each package that has an entry in the menu what the menu
// calls it. It changes the list it is given.
func MarkApps(ctx context.Context, x hostos.Executor, software []model.Package) {
	files, _ := filepath.Glob(filepath.Join(menuEntries, "*.desktop"))
	called, shown := map[string]string{}, []string{}
	for _, file := range files {
		f, err := os.Open(file)
		if err != nil {
			continue
		}
		if name := menuName(f); name != "" {
			called[file] = name
			shown = append(shown, file)
		}
		f.Close()
	}
	if len(shown) == 0 {
		return
	}
	names := map[string]string{} // of packages, by kind and name
	for _, p := range packageOwners {
		// A manager the machine does not have answers nothing. A file that
		// belongs to no package is an error to all of them, and the others are
		// answered all the same.
		out, _ := x.Run(ctx, p.program, append(append([]string{}, p.args...), shown...)...)
		for file, owner := range p.read(out, shown) {
			key := p.kind + "\x00" + owner
			// A package with several entries goes by the one most like it.
			if was := names[key]; was == "" || strings.EqualFold(called[file], owner) {
				names[key] = called[file]
			}
		}
	}
	for i, s := range software {
		software[i].App = names[s.Kind+"\x00"+s.Name]
	}
}

// menuName is what a menu entry calls its program, or nothing for one that
// the menu does not show.
func menuName(r io.Reader) string {
	name, is, inside := "", false, false
	lines := bufio.NewScanner(io.LimitReader(r, 1<<20))
	for lines.Scan() {
		line := strings.TrimSpace(lines.Text())
		if strings.HasPrefix(line, "[") {
			inside = line == "[Desktop Entry]"
			continue
		}
		key, value, _ := strings.Cut(line, "=")
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		switch {
		case !inside:
		case key == "Name":
			name = value
		case key == "Type":
			is = value == "Application"
		case (key == "NoDisplay" || key == "Hidden") && value == "true":
			return ""
		}
	}
	if !is {
		return ""
	}
	return name
}

var (
	dpkgOwns   = regexp.MustCompile(`(?m)^([^\s:,]+)(?::[a-z0-9]+)?: (/.+)$`)
	pacmanOwns = regexp.MustCompile(`(?m)^(/.+) is owned by (\S+) \S+$`)
	apkOwns    = regexp.MustCompile(`(?m)^(/.+) is owned by (\S+?)-\d\S*$`)
)

// packageOwners is how each package manager says which package a file is of.
var packageOwners = []struct {
	kind, program string
	args          []string
	read          func(out string, asked []string) map[string]string
}{
	{"apt", "dpkg-query", []string{"-S"}, func(out string, _ []string) map[string]string { return owns(dpkgOwns, out, 2, 1) }},
	{"rpm", "rpm", []string{"-qf", "--qf", "%{NAME}\n"}, func(out string, asked []string) map[string]string {
		// One line for each file, in the order asked.
		all, lines := map[string]string{}, strings.Split(strings.TrimSpace(out), "\n")
		if len(lines) == len(asked) {
			for i, l := range lines {
				if !strings.Contains(l, " ") {
					all[asked[i]] = l
				}
			}
		}
		return all
	}},
	{"pacman", "pacman", []string{"-Qo"}, func(out string, _ []string) map[string]string { return owns(pacmanOwns, out, 1, 2) }},
	{"apk", "apk", []string{"info", "-W"}, func(out string, _ []string) map[string]string { return owns(apkOwns, out, 1, 2) }},
}

func owns(is *regexp.Regexp, out string, file, owner int) map[string]string {
	all := map[string]string{}
	for _, m := range is.FindAllStringSubmatch(strings.ReplaceAll(out, "\r", ""), -1) {
		all[m[file]] = m[owner]
	}
	return all
}
