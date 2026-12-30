// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package agent

import (
	"errors"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
	"os/exec"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestRemote(t *testing.T) {
	got := updates.ParseOpkg("luci-base - 24.10.1 - 24.10.2\nlibustream - 2024.07.28 - 2025.01.04\n\nnot a package line\n")
	want := []model.Update{
		{Provider: "opkg", Name: "libustream", Current: "2024.07.28", Target: "2025.01.04"},
		{Provider: "opkg", Name: "luci-base", Current: "24.10.1", Target: "24.10.2"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseOpkg = %+v, want %+v", got, want)
	}
	// A hostile package name must stay one word on the far side.
	x := SSH{Target{Name: "r", SSH: "admin@192.0.2.1", Sudo: true}}
	if got, want := x.command("opkg", "upgrade", "a b; reboot", "it's"), "sudo -n env LC_ALL=C DEBIAN_FRONTEND=noninteractive 'opkg' 'upgrade' 'a b; reboot' 'it'\\''s'"; got != want {
		t.Errorf("command = %s, want %s", got, want)
	}
	if got := (SSH{Target{SSH: "a@b", Port: 2222, Key: "/k"}}).base(); !reflect.DeepEqual(got[len(got)-6:], []string{"-i", "/k", "-p", "2222", "a@b", "--"}) {
		t.Errorf("ssh arguments = %v", got)
	}
}

// The status of ssh is 255 whatever went wrong; what it said is the reason.
func TestWhyADeviceCannotBeReachedIsSaid(t *testing.T) {
	for said, want := range map[string]string{
		"Offending key in some file\r\nHost key verification failed.\r\n": " (Host key verification failed.)",
		"": "",
	} {
		if got := sshSaid(&exec.ExitError{Stderr: []byte(said)}); got != want {
			t.Errorf("of %q it said %q", said, got)
		}
	}
	if got := sshSaid(errors.New("no answer in time")); got != "" {
		t.Errorf("said %q of something that is not ssh's", got)
	}
}

// The shell of the account on the far side sees two words it cannot misread, and sh
// gets the line: csh, which OPNsense gives root, takes "LC_ALL=C" for a command.
func TestTheFarSideReadsALineWithSh(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh here")
	}
	x := SSH{Target{Name: "fw", SSH: "root@192.0.2.1"}}
	word := "it's $HOME! `x`\nand a second line"
	cmd := x.onSh(t.Context(), x.command("sh", "-c", `printf '%s' "$1"; cat; printf '%s' "$LC_ALL"; exit 7`, "sh", word))
	if last := cmd.Args[len(cmd.Args)-1]; last != "sh -s" {
		t.Errorf("the far shell is handed %q", last)
	}
	here := exec.Command("sh", "-s")
	here.Stdin = cmd.Stdin
	out, err := here.Output()
	var exit *exec.ExitError
	if string(out) != word+"C" || !errors.As(err, &exit) || exit.ExitCode() != 7 {
		t.Errorf("sh printed %q and ended with %v", out, err)
	}
	// What is asked first of all goes the same way.
	here = exec.Command("sh", "-s")
	here.Stdin = x.onSh(t.Context(), "uname -s; "+updates.RestartCheck).Stdin
	if out, _ := here.Output(); !strings.EqualFold(strings.Fields(string(out) + " none")[0], runtime.GOOS) {
		t.Errorf("the first question printed %q", out)
	}
}
