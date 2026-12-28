// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
)

func TestAuditName(t *testing.T) {
	for in, want := range map[string]string{
		"14.4-RELEASE": "14.4", "14.4-RELEASE-p0": "14.4", "15.1-RELEASE-p8\n": "15.1_8",
		"16.0-CURRENT": "", "14.4-STABLE": "", "newest patch level": "",
	} {
		if got := auditName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

type baseRun struct {
	hostos.Local
	answers map[string]string
}

func (r baseRun) Run(_ context.Context, name string, args ...string) (string, error) {
	out, is := r.answers[strings.Join(append([]string{name}, args...), " ")]
	if !is {
		return "", errors.New("exit status 1")
	}
	return out, errors.New("exit status 1") // "pkg audit" says so when it finds any
}

type pkgThere struct{ baseRun }

func (r pkgThere) Run(ctx context.Context, name string, args ...string) (string, error) {
	if name == "pkg" && len(args) == 1 && args[0] == "-N" {
		return "", nil
	}
	return r.baseRun.Run(ctx, name, args...)
}

// What the base update fixes is what is open before it and not after it.
func TestBaseSystemFixes(t *testing.T) {
	// One header for each name, then each of its problems (print_issue in
	// pkg's src/audit.c).
	problem := func(name string, cves ...string) string {
		out := name + " is vulnerable:\n"
		for _, cve := range cves {
			out += "  FreeBSD -- made up\n  CVE: " + cve + "\n  WWW: https://vuxml.FreeBSD.org/freebsd/x.html\n\n"
		}
		return out
	}
	const none = "0 problem(s) in 0 installed package(s) found.\n"
	answers := map[string]string{
		"freebsd-version -k": "14.4-RELEASE-p5\n",
		"pkg audit FreeBSD-14.4_6 FreeBSD-kernel-14.4_5": problem("FreeBSD-14.4_6", "CVE-2026-1111") +
			problem("FreeBSD-kernel-14.4_5", "CVE-2026-2222", "CVE-2026-3333") + "3 problem(s) in 2 installed package(s) found.\n",
		"pkg audit FreeBSD-14.4_7 FreeBSD-kernel-14.4_7": problem("FreeBSD-kernel-14.4_7", "CVE-2026-3333") + "1 problem(s) in 1 installed package(s) found.\n",
	}
	p := freebsdUpdateProvider{pkgThere{baseRun{answers: answers}}}
	got := p.fixed(context.Background(), "14.4-RELEASE-p6", "14.4-RELEASE-p7")
	if want := []string{"CVE-2026-1111", "CVE-2026-2222"}; !slices.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
	// Without pkg nothing is claimed, and nothing is installed to ask.
	if got := (freebsdUpdateProvider{baseRun{answers: answers}}).fixed(context.Background(), "14.4-RELEASE-p6", "14.4-RELEASE-p7"); got != nil {
		t.Errorf("without pkg: %v", got)
	}
	// An answer that is no audit is not "nothing is left".
	delete(answers, "pkg audit FreeBSD-14.4_7 FreeBSD-kernel-14.4_7")
	if got := p.fixed(context.Background(), "14.4-RELEASE-p6", "14.4-RELEASE-p7"); got != nil {
		t.Errorf("with no answer about the new level: %v", got)
	}
	answers["pkg audit FreeBSD-14.4_7 FreeBSD-kernel-14.4_7"] = none
	if got := p.fixed(context.Background(), "14.4-RELEASE-p6", "14.4-RELEASE-p7"); len(got) != 3 {
		t.Errorf("all fixed: %v", got)
	}
}
