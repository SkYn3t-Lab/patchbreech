// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// freebsdUpdateProvider covers the base system of a FreeBSD release that is
// patched as a whole by freebsd-update: every release before 15, and later
// ones installed the old way. Where the base system is packaged, the tool
// refuses to run and pkg covers the base system instead.
//
// The base system is one thing with one patch level, so there is only ever
// one update: the whole of it, from the level it is at to the newest.
type freebsdUpdateProvider struct{ x hostos.Executor }

func (freebsdUpdateProvider) Name() string { return "freebsd-update" }

// ready asks whether patches have been fetched and are waiting. The tool
// answers with its exit status: 0 when some are, 2 when none are, and
// anything else when it cannot be used on this system.
func (p freebsdUpdateProvider) ready(ctx context.Context) (waiting, usable bool) {
	_, err := p.x.Run(ctx, "freebsd-update", "--not-running-from-cron", "updatesready")
	switch exitCode(err) {
	case 0:
		return true, true
	case 2:
		return false, true
	}
	return false, false
}

func (p freebsdUpdateProvider) Present(ctx context.Context) bool {
	// The appliances built on FreeBSD are updated by their maker's own tool.
	switch systemOf(ctx, p.x) {
	case onOPNsense, onPfSense, onTrueNAS:
		return false
	}
	_, usable := p.ready(ctx)
	return usable
}

// Scan reports the fetched patches, if there are any. It fetches nothing.
func (p freebsdUpdateProvider) Scan(ctx context.Context) ([]model.Update, error) {
	waiting, usable := p.ready(ctx)
	if !usable {
		return nil, errors.New("freebsd-update cannot be used on this system")
	}
	if !waiting {
		return nil, nil
	}
	current, _ := p.x.Run(ctx, "freebsd-version", "-u")
	tag, _ := p.x.Run(ctx, "cat", "/var/db/freebsd-update/tag")
	u := model.Update{
		Provider: "freebsd-update",
		Name:     "base-system",
		Current:  strings.TrimSpace(current),
		Target:   patchLevel(tag),
		Security: true,
	}
	u.CVEs = p.fixed(ctx, u.Current, u.Target)
	return []model.Update{u}, nil
}

// auditName turns "14.4-RELEASE-p7" into the "14.4_7" the base system goes
// by in FreeBSD's list of published problems (VuXML), and nothing for a
// version that is no release.
func auditName(version string) string {
	m := releaseVersion.FindStringSubmatch(strings.TrimSpace(version))
	if m == nil {
		return ""
	}
	if m[2] == "" || m[2] == "0" {
		return m[1]
	}
	return m[1] + "_" + m[2]
}

var releaseVersion = regexp.MustCompile(`^(\d+\.\d+)-RELEASE(?:-p(\d+))?$`)

// fixed is the CVE numbers the update fixes: those of the published problems
// of the userland and the kernel as they are, less those they still have at
// the new patch level. It asks as FreeBSD's own daily check of the base
// system does (405.pkg-base-audit of pkg: "pkg audit FreeBSD-14.4_5" and
// "pkg audit FreeBSD-kernel-14.4_5"). Without pkg, or without the list it
// fetches, nothing is claimed.
func (p freebsdUpdateProvider) fixed(ctx context.Context, userland, target string) []string {
	to := auditName(target)
	from := auditName(userland)
	if from == "" || to == "" {
		return nil
	}
	// "pkg -N" only asks whether pkg is there: any other use of a pkg that
	// is not would install it.
	if _, err := p.x.Run(ctx, "pkg", "-N"); err != nil {
		return nil
	}
	kernel, _ := p.x.Run(ctx, "freebsd-version", "-k")
	have := []string{"FreeBSD-" + from}
	if k := auditName(kernel); k != "" {
		have = append(have, "FreeBSD-kernel-"+k)
	}
	before, ok := p.audit(ctx, have)
	if !ok {
		return nil
	}
	after, ok := p.audit(ctx, []string{"FreeBSD-" + to, "FreeBSD-kernel-" + to})
	if !ok {
		return nil
	}
	return TidyCVEs(notIn(before, after))
}

// audit asks about some names. The tool exits with an error when it finds a
// problem, so what tells an answer from a failure is its closing count.
func (p freebsdUpdateProvider) audit(ctx context.Context, names []string) ([]string, bool) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	out, err := p.x.Run(ctx, "pkg", append([]string{"audit"}, names...)...)
	if !strings.Contains(out, "problem(s)") {
		logs.Logf("warn", "What the FreeBSD base update fixes could not be told: \"pkg audit\" gave no answer. Run \"pkg audit -F\" on the machine to fetch the list of published problems", "error", err)
		return nil, false
	}
	var ids []string
	for _, more := range parsePkgAudit(out) {
		ids = append(ids, more...)
	}
	return ids, true
}

// patchLevel reads the newest patch level from the tool's own record of
// what it last fetched, which is one line of fields joined by bars:
//
//	freebsd-update|amd64|14.4-RELEASE|7|<hash>|<date>
func patchLevel(tag string) string {
	f := strings.Split(strings.TrimSpace(tag), "|")
	if len(f) < 4 || f[2] == "" {
		return "newest patch level"
	}
	if f[3] == "0" || f[3] == "" {
		return f[2]
	}
	return f[2] + "-p" + f[3]
}

// Refresh fetches the patches for this release. PAGER is set because the
// tool would otherwise stop to show a list and wait for a key.
func (p freebsdUpdateProvider) Refresh(ctx context.Context) error {
	_, err := p.x.Run(ctx, "env", "PAGER=cat", "freebsd-update", "--not-running-from-cron", "fetch")
	return err
}

// Apply installs the fetched patches. The tool installs a new kernel
// first and the rest after a restart, so when there is more to do after
// one pass, the update stays pending and the device reports that a restart
// is needed.
func (p freebsdUpdateProvider) Apply(ctx context.Context, _ []model.Update) error {
	_, err := p.x.Run(Joined(ctx), "env", "PAGER=cat", "freebsd-update", "--not-running-from-cron", "install")
	return err
}
