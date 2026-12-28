// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build !windows

package guests

import (
	"context"
	"os"
	"os/exec"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// guestsSettle is nothing: no other system restarts by itself after a
// restart to go on with an update.
const guestsSettle = 0

// startedAt is when this machine was started, and the zero time where that
// cannot be read, which is then the same before and after a restart.
func startedAt() time.Time {
	out, _ := exec.Command("sh", "-c", "sed -n 's/^btime //p' /proc/stat 2>/dev/null || true; sysctl -n kern.boottime 2>/dev/null | sed -n 's/.*[{ ]sec = \\([0-9]*\\).*/\\1/p'").Output()
	n, err := strconv.ParseInt(text.FirstLine(strings.TrimSpace(string(out))), 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(n, 0)
}

func installing(context.Context) bool { return false }

func restartNow(ctx context.Context) error {
	return exec.CommandContext(ctx, "shutdown", "-r", "now").Run()
}

func Local() guestHost {
	if _, err := os.Stat("/etc/xensource-inventory"); err == nil {
		return xcpGuests{hostos.Local{}}
	}
	return unixGuests{libvirtGuests{hostos.Local{}}, hostos.Local{}, boxManageAs}
}

// unixGuests is libvirt and VirtualBox.
type unixGuests struct {
	libvirtGuests
	x hostos.Executor
	boxManage
}

var hasVirtualBox = func() bool {
	_, err := exec.LookPath("VBoxManage")
	return err == nil
}

func (u unixGuests) running(ctx context.Context) ([]guest, error) {
	all, err := u.libvirtGuests.running(ctx)
	if err != nil || !hasVirtualBox() {
		return all, err
	}
	out, err := u.x.Run(ctx, "ps", "-axww", "-o", "uid=", "-o", "args=")
	if err != nil {
		return nil, err
	}
	var lines strings.Builder
	for _, line := range strings.Split(out, "\n") {
		uid, args, _ := strings.Cut(strings.TrimSpace(line), " ")
		program, _, _ := strings.Cut(strings.TrimSpace(args), " ")
		if base := path.Base(program); base == "VBoxHeadless" || base == "VirtualBoxVM" {
			lines.WriteString("virtualbox\t" + uid + "\t" + args + "\n")
		}
	}
	boxes, err := parseGuests(lines.String() + "done\n")
	return append(all, boxes...), err
}

func (u unixGuests) stop(ctx context.Context, g guest) error {
	if g.Kind == "virtualbox" {
		return u.boxManage.stop(ctx, g)
	}
	return u.libvirtGuests.stop(ctx, g)
}

func (u unixGuests) start(ctx context.Context, g guest) error {
	if g.Kind == "virtualbox" {
		return u.boxManage.start(ctx, g)
	}
	return u.libvirtGuests.start(ctx, g)
}

// boxManageAs runs VBoxManage as the account of that number.
func boxManageAs(ctx context.Context, owner string, args ...string) (string, error) {
	uid, err := strconv.ParseUint(owner, 10, 32)
	if err != nil {
		return "", err
	}
	return updates.RunAsAccount(ctx, uint32(uid), nil, "VBoxManage", args...)
}
