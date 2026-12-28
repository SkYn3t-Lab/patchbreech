// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

// A package installed in several versions at once is known at its newest,
// in whatever order rpm lists them, and by RPM's ordering, not the text's:
// 5.14.0-70 is older than 5.14.0-503, and an epoch outranks a version.
func TestTheInstalledVersionIsTheNewestInstalled(t *testing.T) {
	for _, list := range []string{
		"kernel.x86_64 5.14.0-503.el9\nkernel.x86_64 5.14.0-70.el9\nkernel.x86_64 5.14.0-427.el9\n",
		"kernel.x86_64 5.14.0-70.el9\nkernel.x86_64 5.14.0-427.el9\nkernel.x86_64 5.14.0-503.el9\n",
		"kernel.x86_64 5.14.0-427.el9\nkernel.x86_64 5.14.0-503.el9\nkernel.x86_64 5.14.0-70.el9\n",
	} {
		got := parseRpmInstalled(list + "tool.noarch 9.0-1\ntool.noarch 1:2.0-1\nkernel.aarch64 5.14.0-1.el9\n\nnot a line of it\n")
		if got["kernel.x86_64"] != "5.14.0-503.el9" {
			t.Errorf("of three kernels the installed one is %q, listed as %q", got["kernel.x86_64"], list)
		}
		if got["tool.noarch"] != "1:2.0-1" || got["kernel.aarch64"] != "5.14.0-1.el9" || len(got) != 3 {
			t.Errorf("the rest: %+v", got)
		}
	}
}

// kernelMachine has a kernel installed three times and an update for it,
// and answers as dnf, yum or zypper would.
type kernelMachine struct{ has string }

func (m kernelMachine) Run(_ context.Context, name string, args ...string) (string, error) {
	line := name + " " + strings.Join(args, " ")
	pending := exec.Command("sh", "-c", "exit 100").Run()
	switch {
	case name == "rpm" && strings.Contains(line, "%{NAME}.%{ARCH} "):
		return "kernel.x86_64 5.14.0-503.el9\nkernel.x86_64 5.14.0-70.el9\nkernel.x86_64 5.14.0-427.el9\n", nil
	case name == "rpm" && strings.Contains(line, "%{NAME} "):
		return "kernel-default 6.4.0-150600.23.25.1\nkernel-default 6.4.0-150600.21.3\nzlib 1.2.13-1\n", nil
	case name != m.has:
		return "", errors.New("not found")
	case strings.HasSuffix(line, " -q check-update"):
		return "\nkernel.x86_64    5.14.0-570.el9    baseos\n", pending
	case strings.HasSuffix(line, " list-updates"):
		return `<?xml version='1.0'?><stream><update-status version="0.6"><update-list>` +
			`<update name="kernel-default" edition="6.4.0-150600.23.30.1" arch="x86_64" kind="package" edition-old="6.4.0-150600.21.3"/>` +
			`<update name="zlib" edition="1.2.13-2" arch="x86_64" kind="package" edition-old="1.2.13-1"/>` +
			`</update-list></update-status></stream>`, nil
	}
	return "", nil
}

// Beside a kernel's update, each of the three package managers of RPM's
// family shows the newest kernel installed, not whichever was listed last
// or the one zypper happened to name.
func TestAKernelUpdateShowsTheNewestInstalledKernel(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs sh")
	}
	ctx := context.Background()
	for kind, p := range map[string]Provider{"dnf": dnfProvider{kernelMachine{"dnf"}}, "yum": yumProvider{kernelMachine{"yum"}}} {
		found, err := p.Scan(ctx)
		if err != nil || len(found) != 1 || found[0].Current != "5.14.0-503.el9" || found[0].Target != "5.14.0-570.el9" {
			t.Errorf("%s: %+v, %v", kind, found, err)
		}
	}
	found, err := zypperProvider{kernelMachine{"zypper"}}.Scan(ctx)
	if err != nil || len(found) != 2 {
		t.Fatalf("zypper: %+v, %v", found, err)
	}
	if u := found[0]; u.Name != "kernel-default" || u.Current != "6.4.0-150600.23.25.1" {
		t.Errorf("zypper's kernel: %+v", u)
	}
	if u := found[1]; u.Name != "zlib" || u.Current != "1.2.13-1" {
		t.Errorf("zypper's other package: %+v", u)
	}
}
