// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build !windows

package updates

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"runtime"
	"slices"
	"strings"
	"syscall"
)

// runAsOwner runs a program as the account that owns a folder, with that
// account's home and groups, and hands back its standard output.
func runAsOwner(ctx context.Context, folder string, env []string, name string, args ...string) (string, error) {
	at, err := os.Stat(folder)
	if err != nil {
		return "", err
	}
	uid := uint32(os.Geteuid())
	if s, ok := at.Sys().(*syscall.Stat_t); ok {
		uid = s.Uid
	}
	return RunAsAccount(ctx, uid, env, name, args...)
}

// RunAsAccount is the same for the account of that number.
func RunAsAccount(ctx context.Context, uid uint32, env []string, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), env...)
	if int(uid) != os.Geteuid() {
		who, err := user.LookupId(fmt.Sprint(uid))
		if err != nil {
			return "", fmt.Errorf("the owner, number %d, is no account of this machine: %w", uid, err)
		}
		as := &syscall.Credential{Uid: uid}
		fmt.Sscan(who.Gid, &as.Gid)
		if ids, err := who.GroupIds(); err == nil {
			for _, id := range ids {
				var g uint32
				if _, err := fmt.Sscan(id, &g); err == nil {
					as.Groups = append(as.Groups, g)
				}
			}
			as.Groups = groupsTaken(runtime.GOOS, as.Gid, as.Groups)
		}
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: as}
		cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + who.HomeDir, "USER=" + who.Username, "LOGNAME=" + who.Username}, env...)
	}
	return runOutput(cmd, name)
}

// groupsTaken cuts a list of groups to what the system lets a program have.
// macOS and most BSDs take 16 (NGROUPS_MAX) and refuse a longer list with
// "invalid argument", and an account of a Mac is easily in more. The account's
// own group stays, and then the lowest numbers, which are the system's, such
// as admin. Linux takes 65,536 and FreeBSD 1,023.
func groupsTaken(goos string, own uint32, groups []uint32) []uint32 {
	const most = 16
	if goos == "linux" || goos == "freebsd" || len(groups) <= most {
		return groups
	}
	rest := slices.DeleteFunc(slices.Clone(groups), func(g uint32) bool { return g == own })
	slices.Sort(rest)
	return append([]uint32{own}, rest[:most-1]...)
}

func runOutput(cmd *exec.Cmd, name string) (string, error) {
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if said := lastLine(stderr.String()); said != "" {
			return string(out), fmt.Errorf("%s: %s", name, said)
		}
		return string(out), fmt.Errorf("%s: %w", name, err)
	}
	return string(out), nil
}
