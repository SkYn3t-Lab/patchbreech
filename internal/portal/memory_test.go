// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"errors"
	"math"
	"runtime/debug"
	"testing"
)

// What Linux writes in the file of a group's limit is read as a limit only
// when it is one.
func TestGroupLimit(t *testing.T) {
	for _, c := range []struct {
		text string
		want int64
		ok   bool
	}{
		{"max\n", 0, false},                 // the newer kind of group with no limit
		{"", 0, false},                      // an empty file
		{"1073741824\n", 1 << 30, true},     // a gigabyte
		{"9223372036854771712\n", 0, false}, // the older kind with no limit
		{"0\n", 0, false},
		{"-1\n", 0, false},
		{"lots\n", 0, false},
		{"99999999999999999999999\n", 0, false},
	} {
		if got, ok := groupLimit(c.text); got != c.want || ok != c.ok {
			t.Errorf("%q is read as %d, %v; want %d, %v", c.text, got, ok, c.want, c.ok)
		}
	}
}

// Go is told nine tenths of the smallest limit on the groups the program
// is in, and nothing when there is none, when Linux does not say which
// groups those are, or when the environment already says.
func TestHeedMemoryLimit(t *testing.T) {
	defer debug.SetMemoryLimit(math.MaxInt64)
	files := func(have map[string]string) func(string) ([]byte, error) {
		return func(name string) ([]byte, error) {
			if text, ok := have[name]; ok {
				return []byte(text), nil
			}
			return nil, errors.New("no such file")
		}
	}
	const groups = "/proc/self/cgroup"
	gb := int64(1 << 30)
	for _, c := range []struct {
		what string
		have map[string]string
		env  string
		want int64
	}{
		{"a container limited to a gigabyte",
			map[string]string{groups: "0::/\n", "/sys/fs/cgroup/memory.max": "1073741824\n"}, "", gb - gb/10},
		{"a container with no limit",
			map[string]string{groups: "0::/\n", "/sys/fs/cgroup/memory.max": "max\n"}, "", 0},
		{"a system that is not Linux, which has none of these files", nil, "", 0},
		{"a service limited to two gigabytes, in a slice with no limit",
			map[string]string{groups: "0::/system.slice/patchbreech.service\n",
				"/sys/fs/cgroup/system.slice/patchbreech.service/memory.max": "2147483648\n",
				"/sys/fs/cgroup/system.slice/memory.max":                     "max\n"}, "", 2*gb - 2*gb/10},
		{"a service with no limit of its own, in a slice limited to a gigabyte",
			map[string]string{groups: "0::/app.slice/patchbreech.service\n",
				"/sys/fs/cgroup/app.slice/patchbreech.service/memory.max": "max\n",
				"/sys/fs/cgroup/app.slice/memory.max":                     "1073741824\n"}, "", gb - gb/10},
		{"a service under no limit anywhere, on a machine whose top group has no such file",
			map[string]string{groups: "0::/system.slice/patchbreech.service\n",
				"/sys/fs/cgroup/system.slice/patchbreech.service/memory.max": "max\n"}, "", 0},
		{"the older kind of group, limited to two gigabytes",
			map[string]string{groups: "12:pids:/docker/abc\n5:cpu,memory:/docker/abc\n",
				"/sys/fs/cgroup/memory/memory.limit_in_bytes": "2147483648\n"}, "", 2*gb - 2*gb/10},
		{"the older kind of group saying there is no limit",
			map[string]string{groups: "5:memory:/\n", "/sys/fs/cgroup/memory/memory.limit_in_bytes": "9223372036854771712\n"}, "", 0},
		{"a limit below what a portal starts in",
			map[string]string{groups: "0::/\n", "/sys/fs/cgroup/memory.max": "1048576\n"}, "", 0},
		{"a path that tries to climb out of where the groups are",
			map[string]string{groups: "0::/../../etc\n", "/etc/memory.max": "1073741824\n"}, "", 0},
		{"a limit, when the environment already says",
			map[string]string{groups: "0::/\n", "/sys/fs/cgroup/memory.max": "1073741824\n"}, "500MiB", 0},
	} {
		debug.SetMemoryLimit(math.MaxInt64)
		t.Setenv("GOMEMLIMIT", c.env)
		got := heedMemoryLimit(files(c.have))
		// A negative limit changes nothing and answers what is set.
		set := debug.SetMemoryLimit(-1)
		want := c.want
		if want == 0 {
			want = math.MaxInt64
		}
		if got != c.want || set != want {
			t.Errorf("%s: Go was told %d and holds %d; want %d and %d", c.what, got, set, c.want, want)
		}
	}
}
