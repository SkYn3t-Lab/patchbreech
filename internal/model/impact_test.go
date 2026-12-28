// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package model

import (
	"fmt"
	"strings"
	"testing"
)

func TestImpactOf(t *testing.T) {
	for _, c := range []struct {
		u     Update
		class string
	}{
		{Update{Provider: "apt", Name: "curl", Current: "8.5.0-2ubuntu10.6", Target: "8.5.0-2ubuntu10.7"}, ImpactRoutine},
		{Update{Provider: "apt", Name: "tzdata", Current: "2025a-0ubuntu0.24.04", Target: "2025b-0ubuntu0.24.04"}, ImpactRoutine},
		{Update{Provider: "apt", Name: "linux-image-6.8.0-60-generic", Current: "6.8.0-60.63", Target: "6.8.0-60.64"}, ImpactRestart},
		{Update{Provider: "dnf", Name: "kernel-core", Current: "5.14.0-427.el9", Target: "5.14.0-570.el9"}, ImpactRestart},
		{Update{Provider: "apk", Name: "linux-virt", Current: "6.6.31-r0", Target: "6.6.142-r0"}, ImpactRestart},
		{Update{Provider: "pacman", Name: "linux", Current: "6.9.7.arch1-1", Target: "6.9.9.arch1-1"}, ImpactRestart},
		{Update{Provider: "apt", Name: "libc6", Current: "2.39-0ubuntu8.4", Target: "2.39-0ubuntu8.5"}, ImpactRestart},
		{Update{Provider: "zypper", Name: "systemd", Current: "254.10", Target: "254.24"}, ImpactRestart},
		{Update{Provider: "apt", Name: "intel-microcode", Current: "3.20240910", Target: "3.20250211"}, ImpactRestart},
		{Update{Provider: "freebsd-update", Name: "base-system", Current: "14.4-RELEASE", Target: "14.4-RELEASE-p10"}, ImpactRestart},
		{Update{Provider: "apt", Name: "openssh-server", Current: "1:9.6p1-3ubuntu13.5", Target: "1:9.6p1-3ubuntu13.8"}, ImpactHands},
		{Update{Provider: "apt", Name: "postgresql-16", Current: "16.4-0ubuntu0.24.04", Target: "16.8-0ubuntu0.24.04"}, ImpactHands},
		{Update{Provider: "apt", Name: "docker-ce", Current: "5:27.1.1-1", Target: "5:27.5.1-1"}, ImpactHands},
		{Update{Provider: "apt", Name: "grub-efi-amd64", Current: "2.12-1ubuntu7", Target: "2.12-1ubuntu7.1"}, ImpactHands},
		// dnf and apt write the architecture into the name.
		{Update{Provider: "dnf", Name: "kernel.x86_64", Current: "5.14.0-427.el9", Target: "5.14.0-570.el9"}, ImpactRestart},
		{Update{Provider: "dnf", Name: "glibc.x86_64", Current: "2.34-100.el9", Target: "2.34-125.el9"}, ImpactRestart},
		{Update{Provider: "dnf", Name: "openssh-server.x86_64", Current: "8.7p1-38.el9", Target: "8.7p1-45.el9"}, ImpactHands},
		{Update{Provider: "dnf", Name: "tzdata.noarch", Current: "2024a-1.el9", Target: "2025b-1.el9"}, ImpactRoutine},
		{Update{Provider: "apt", Name: "libc6:amd64", Current: "2.39-0ubuntu8.4", Target: "2.39-0ubuntu8.5"}, ImpactRestart},
		// A new major version of anything may need a person.
		{Update{Provider: "apt", Name: "nodejs", Current: "18.19.1+dfsg-6ubuntu5", Target: "20.11.0+dfsg-1"}, ImpactHands},
		{Update{Provider: "winget", Name: "Git.Git", Current: "2.47.1", Target: "3.0.0"}, ImpactHands},
		{Update{Provider: "winget", Name: "7zip.7zip", Current: "24.09", Target: "25.01"}, ImpactHands},
		{Update{Provider: "winget", Name: "Git.Git", Current: "2.47.1", Target: "2.51.2"}, ImpactRoutine},
		// A kernel that also jumps a major version is both.
		{Update{Provider: "pkg", Name: "FreeBSD-kernel-generic", Current: "14.3p2", Target: "15.0"}, ImpactRestartHands},
		{Update{Provider: "windows-update", Name: "2026-09 Cumulative Update for Windows 11 (KB5099999)", Target: "KB5099999"}, ImpactRestart},
		{Update{Provider: "windows-update", Name: "Security Intelligence Update for Microsoft Defender Antivirus - KB2267602", Target: "KB2267602"}, ImpactRoutine},
		{Update{Provider: "windows-update", Name: "Feature update to Windows 11, version 25H2", Target: "25H2"}, ImpactRestartHands},
		{Update{Provider: "windows-update", Name: "Dell, Inc. - Firmware - 1.31.0", Target: "1.31.0"}, ImpactRestartHands},
		// A container's version is a digest, and a date is not a major version.
		{Update{Provider: "container", Name: "proxy", Current: "nginx:alpine (5e1bcd7a10b0)", Target: "a3f9c21d04be"}, ImpactRoutine},
		{Update{Provider: "apt", Name: "ca-certificates", Current: "20240203", Target: "20250419"}, ImpactRoutine},
	} {
		got := ImpactOf(c.u)
		if got.Class() != c.class {
			t.Errorf("%s %s (%s to %s) is %q, want %q: %s", c.u.Provider, c.u.Name, c.u.Current, c.u.Target, got.Class(), c.class, got.Reason())
		}
		if c.class != ImpactRoutine && len(got.Why) == 0 {
			t.Errorf("%s %s is %q and says no reason", c.u.Provider, c.u.Name, c.class)
		}
	}
	if r := ImpactOf(Update{Provider: "apt", Name: "nodejs", Current: "18.1", Target: "20.2"}).Reason(); !strings.Contains(r, "18 to 20") {
		t.Errorf("the reason for a major version is %q", r)
	}
}

func TestMajorOf(t *testing.T) {
	for in, want := range map[string]string{"2:15.4-1ubuntu2": "15", "1.2.3": "1", "v3.1": "3", "0.9.1": "0", "20240203": "", "": "", "a3f9c21d04be": "", "KB5099999": "", "5:27.1.1-1": "27", "007": "7"} {
		if got := majorOf(in); got != want {
			t.Errorf("majorOf(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPickByImpact(t *testing.T) {
	pending := []Update{
		{Provider: "apt", Name: "curl", Current: "8.5.0-1", Target: "8.5.0-2", Security: true},
		{Provider: "apt", Name: "tzdata", Current: "2025a", Target: "2025b"},
		{Provider: "apt", Name: "linux-image-generic", Current: "6.8.0-60", Target: "6.8.0-61", Security: true},
		{Provider: "apt", Name: "openssh-server", Current: "1:9.6p1-1", Target: "1:9.6p1-2", Security: true},
		{Provider: "apt", Name: "held", Current: "1", Blocked: "kept back"},
	}
	names := func(us []Update) string {
		var out []string
		for _, u := range us {
			out = append(out, u.Name)
		}
		return strings.Join(out, " ")
	}
	for _, c := range []struct {
		s                        Selection
		chosen, blocked, skipped string
	}{
		{Selection{Mode: "all"}, "curl tzdata linux-image-generic openssh-server", "held", ""},
		{Selection{Mode: "all", Only: "routine"}, "curl tzdata", "held", "linux-image-generic openssh-server"},
		{Selection{Mode: "all", Only: "no-hands"}, "curl tzdata linux-image-generic", "held", "openssh-server"},
		{Selection{Mode: "security", Only: "routine"}, "curl", "", "linux-image-generic openssh-server"},
		// As it reaches an agent: joined to the mode.
		{Selection{Mode: "security+routine"}, "curl", "", "linux-image-generic openssh-server"},
		{Selection{Mode: "all+no-hands"}, "curl tzdata linux-image-generic", "held", "openssh-server"},
		// A narrowing this version does not know installs nothing.
		{Selection{Mode: "all+something-new"}, "", "held", "curl tzdata linux-image-generic openssh-server"},
		// And a mode it does not know chooses nothing at all, which is what
		// an agent older than this does with every narrowed job.
		{Selection{Mode: "newmode"}, "", "", ""},
	} {
		chosen, blocked, skipped := c.s.Pick(pending)
		if names(chosen) != c.chosen || names(blocked) != c.blocked || names(skipped) != c.skipped {
			t.Errorf("%+v picked [%s] blocked [%s] skipped [%s]; want [%s] [%s] [%s]", c.s, names(chosen), names(blocked), names(skipped), c.chosen, c.blocked, c.skipped)
		}
	}
}

func TestNarrowingReadsBothForms(t *testing.T) {
	for _, c := range []struct {
		s    Selection
		want string
	}{{Selection{Mode: "all"}, ""}, {Selection{Mode: "all", Only: "routine"}, "routine"}, {Selection{Mode: "security+no-hands"}, "no-hands"}, {Selection{Mode: "match+routine", Match: "a*"}, "routine"}} {
		if got := c.s.Narrowing(); got != c.want {
			t.Errorf("%+v narrows by %q, want %q", c.s, got, c.want)
		}
	}
}

// What the rules say about a name is kept. A kept answer must be the one
// the table gives, and one update's own reason must never reach another
// update of the same name.
func TestImpactKeptIsWhatTheRulesSay(t *testing.T) {
	names := []string{"curl", "linux-image-generic", "openssh-server", "libc6", "grub-efi-amd64", "postgresql-16", "kernel.x86_64", "Feature update to Windows 11"}
	for round := 0; round < 3; round++ {
		for _, kind := range []string{"apt", "dnf", "pacman", "windows-update", "container"} {
			for _, name := range names {
				u := Update{Provider: kind, Name: name, Current: "1.2", Target: "1.3"}
				got, want := ImpactOf(u), ruledImpactFresh(kind, packageName(u), "")
				if kind == "pacman" {
					want.Restart = want.Restart || strings.HasPrefix(packageName(u), "linux")
				}
				if got.Restart != want.Restart || got.Hands != want.Hands || strings.Join(got.Why, "|") != strings.Join(want.Why, "|") {
					t.Fatalf("round %d: %s %s is %+v, and the rules say %+v", round, kind, name, got, want)
				}
			}
		}
	}
	jump := ImpactOf(Update{Provider: "apt", Name: "openssh-server", Current: "8.1", Target: "9.1"})
	same := ImpactOf(Update{Provider: "apt", Name: "openssh-server", Current: "9.1", Target: "9.2"})
	if len(jump.Why) != 2 || len(same.Why) != 1 || strings.Contains(same.Reason(), "major version") {
		t.Fatalf("a jump to a new major version gave %q, and the next update of that name %q", jump.Reason(), same.Reason())
	}
	// Windows Update's own record of an update is part of what is kept by.
	title := "2026-09 Cumulative Update for Windows 11 (KB5099999)"
	never := ImpactOf(Update{Provider: "windows-update", Name: title, Target: "KB5099999", Restart: "never"})
	always := ImpactOf(Update{Provider: "windows-update", Name: title, Target: "KB5099999", Restart: "always"})
	if never.Restart || !always.Restart || !ImpactOf(Update{Provider: "windows-update", Name: title, Target: "KB5099999"}).Restart {
		t.Fatalf("one Windows update with three records of a restart: never %+v, always %+v", never, always)
	}
	// Past the bound everything is forgotten, and the answers stay right.
	impactKept.Lock()
	for i := 0; len(impactKept.m) < impactKeptMost; i++ {
		impactKept.m[impactKey{"filler", fmt.Sprint(i), ""}] = Impact{Hands: true}
	}
	impactKept.Unlock()
	if got := ImpactOf(Update{Provider: "apt", Name: "never-asked-about-before", Current: "1", Target: "1"}); got.Class() != ImpactRoutine {
		t.Fatalf("after the bound was reached a routine update is %q", got.Class())
	}
	impactKept.RLock()
	kept := len(impactKept.m)
	impactKept.RUnlock()
	if kept != 1 {
		t.Fatalf("past the bound %d answers are kept, want 1", kept)
	}
	if got := ImpactOf(Update{Provider: "apt", Name: "libc6", Current: "2.1", Target: "2.2"}); got.Class() != ImpactRestart {
		t.Fatalf("after forgetting, libc6 is %q", got.Class())
	}
}
