// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

//go:build !windows

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/user"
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
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), env...)
	if s, ok := at.Sys().(*syscall.Stat_t); ok && int(s.Uid) != os.Geteuid() {
		who, err := user.LookupId(fmt.Sprint(s.Uid))
		if err != nil {
			return "", fmt.Errorf("the owner of %s is no account of this machine: %w", folder, err)
		}
		as := &syscall.Credential{Uid: s.Uid}
		fmt.Sscan(who.Gid, &as.Gid)
		if ids, err := who.GroupIds(); err == nil {
			for _, id := range ids {
				var g uint32
				if _, err := fmt.Sscan(id, &g); err == nil {
					as.Groups = append(as.Groups, g)
				}
			}
		}
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: as}
		cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + who.HomeDir, "USER=" + who.Username, "LOGNAME=" + who.Username}, env...)
	}
	return runOutput(cmd, name)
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
