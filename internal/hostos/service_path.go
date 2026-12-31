// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package hostos

import (
	"os"
	"runtime"
	"slices"
	"strings"
)

// CompletePath adds the folders that packages put their programs in to PATH
// where a service is started without them. service(8) of DragonFly BSD and
// FreeBSD gives /sbin:/bin:/usr/sbin:/usr/bin and no more; DragonFly's pkg
// itself is in /usr/local/sbin.
func CompletePath() {
	if had := os.Getenv("PATH"); completePath(runtime.GOOS, had) != had {
		os.Setenv("PATH", completePath(runtime.GOOS, had))
	}
}

func completePath(goos, path string) string {
	if goos != "dragonfly" && goos != "freebsd" {
		return path
	}
	var dirs []string
	if path != "" {
		dirs = strings.Split(path, ":")
	}
	for _, dir := range []string{"/usr/local/sbin", "/usr/local/bin"} {
		if !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
	}
	return strings.Join(dirs, ":")
}
