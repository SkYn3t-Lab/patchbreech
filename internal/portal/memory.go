// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"os"
	"path"
	"runtime/debug"
	"strconv"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// A portal holds every device in memory, so what it needs grows with the
// fleet, and Go lets a program's memory grow to about twice what it holds
// before it collects what is no longer used. Under a limit, whether a
// container's or a service's (systemd's MemoryMax=), that doubling is what
// gets a portal ended by the kernel while it still had room: the kernel
// counts all of it, used or not.
//
// So a portal that runs under such a limit tells Go about it, and Go then
// collects harder as the limit comes near instead of growing past it. Go
// keeps to it as well as it can and no better: a portal that truly holds
// more than its limit gets slower, and is still ended if it keeps growing.
//
// Only a limit set for this program is heeded. The memory of a whole
// machine is shared with whatever else runs on it, which this program
// cannot know, so it is left alone. GOMEMLIMIT in the environment, which
// is Go's own way of saying the same, is never overridden.

// memoryLimitMost is past what any machine has. The older kind of control
// group says "no limit" with a number near the largest there is.
const memoryLimitMost = 1 << 50

// memoryLimitLeast is below what a portal needs to start at all. A limit
// under it is left for the kernel to enforce: telling Go would only have
// it collect without end.
const memoryLimitLeast = 64 << 20

// groupLimit reads what Linux wrote in the file of one group's limit: the
// limit in bytes, and whether it is one.
func groupLimit(text string) (int64, bool) {
	text = strings.TrimSpace(text)
	if text == "" || text == "max" {
		return 0, false
	}
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil || n <= 0 || n >= memoryLimitMost {
		return 0, false
	}
	return n, true
}

// ownMemoryLimit is the smallest limit on the control groups this program
// is in, from its own up to the top, and whether there is any. Linux names
// the program's groups in /proc/self/cgroup: one line "0::/path" where
// there is the one newer hierarchy, and a line for each controller,
// "5:memory:/path", where there are the older ones. Inside a container the
// path is "/" and the files are the container's own.
func ownMemoryLimit(read func(string) ([]byte, error)) (int64, bool) {
	groups, err := read("/proc/self/cgroup")
	if err != nil {
		return 0, false
	}
	var least int64
	for _, line := range strings.Split(string(groups), "\n") {
		part := strings.SplitN(strings.TrimSpace(line), ":", 3)
		if len(part) != 3 {
			continue
		}
		base, file := "/sys/fs/cgroup", "memory.max"
		switch {
		case part[0] == "0" && part[1] == "":
		case model.Has(strings.Split(part[1], ","), "memory"):
			base, file = "/sys/fs/cgroup/memory", "memory.limit_in_bytes"
		default:
			continue
		}
		for at := path.Clean("/" + part[2]); ; at = path.Dir(at) {
			if b, err := read(path.Join(base, at, file)); err == nil {
				if n, ok := groupLimit(string(b)); ok && (least == 0 || n < least) {
					least = n
				}
			}
			if at == "/" {
				break
			}
		}
	}
	return least, least > 0
}

// heedMemoryLimit tells Go of the limit this program runs under, if it
// runs under one and was not told already, and returns what it told Go:
// nine tenths of the limit, the rest being what Go does not count, or 0.
func heedMemoryLimit(read func(string) ([]byte, error)) int64 {
	if os.Getenv("GOMEMLIMIT") != "" {
		return 0
	}
	limit, ok := ownMemoryLimit(read)
	if !ok || limit < memoryLimitLeast {
		return 0
	}
	told := limit - limit/10
	debug.SetMemoryLimit(told)
	logs.Logf("info", "This portal runs under a memory limit, and collects what it no longer uses before it reaches it", "limit_mb", limit>>20, "collects_from_mb", told>>20)
	return told
}
