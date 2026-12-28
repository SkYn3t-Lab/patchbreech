// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build !windows

package updates

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// homeFolders are those of the people with an account on this computer.
func homeFolders() []string {
	if runtime.GOOS == "darwin" {
		all, _ := filepath.Glob("/Users/*")
		return all
	}
	b, _ := os.ReadFile("/etc/passwd")
	return homesIn(string(b))
}

// homesIn reads them out of the list of accounts. The numbers of people begin
// at 1000 nearly everywhere, and root's is 0.
func homesIn(passwd string) []string {
	var all []string
	for _, line := range strings.Split(passwd, "\n") {
		f := strings.Split(line, ":")
		if len(f) != 7 || !filepath.IsAbs(f[5]) || filepath.Clean(f[5]) == "/" {
			continue
		}
		if id, err := strconv.Atoi(f[2]); err != nil || id != 0 && (id < 1000 || id >= 60000) {
			continue
		}
		all = append(all, f[5])
	}
	return all
}
