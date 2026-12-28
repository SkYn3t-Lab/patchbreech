// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"regexp"
	"sort"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/support"
)

// yumProvider covers the systems of Red Hat's family from before dnf:
// Amazon Linux 2, and Red Hat Enterprise Linux 7 and what was built from
// it. On a system that has dnf, yum is another name for dnf, and that
// system's updates are dnf's: this kind stands aside there.
type yumProvider struct{ x hostos.Executor }

func (yumProvider) Name() string { return "yum" }

func (p yumProvider) Present(ctx context.Context) bool {
	if _, err := p.x.Run(ctx, "dnf", "--version"); err == nil {
		return false
	}
	_, err := p.x.Run(ctx, "yum", "--version")
	return err == nil
}

// Check runs "yum check-update", which ends with status 100 when there are
// updates and 0 when there are none, and prints them as dnf does.
func (p yumProvider) Check(ctx context.Context, extra ...string) (map[string]string, error) {
	out, err := p.x.Run(ctx, "yum", append([]string{"-q", "check-update"}, extra...)...)
	if code := exitCode(err); code != 0 && code != 100 {
		return nil, err
	}
	return dnfList("yum", out), nil
}

// Scan lists packages with a newer version, marks the ones a security
// advisory covers, and reads the installed versions from the rpm database.
// The security option is yum's own from Red Hat Enterprise Linux 7 on and
// on Amazon Linux 2; before that it came from a plugin, and a yum without
// it refuses the option, which leaves every update unmarked.
func (p yumProvider) Scan(ctx context.Context) ([]model.Update, error) {
	all, err := p.Check(ctx)
	if err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, nil
	}
	security, _ := p.Check(ctx, "--security")
	installed := rpmInstalled(ctx, p.x, rpmNameArch)
	var found []model.Update
	for name, target := range all {
		_, sec := security[name]
		found = append(found, model.Update{Provider: "yum", Name: name, Current: installed[name], Target: target, Security: sec})
	}
	p.fixed(ctx, all).mark(found, byName)
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	return found, nil
}

// yum prints one line for each CVE an advisory fixes in a package, as its
// publishers show it for Amazon Linux 2 and for Red Hat Enterprise Linux 7:
//
//	CVE-2020-8648 medium/Sec.  kernel-livepatch-5.10.102-99.473-1.0-4.amzn2.x86_64
//	 CVE-2016-10002 Moderate/Sec. squid-7:3.5.20-2.el7_3.2.x86_64
//
// An advisory with no rating has its kind alone in the middle column
// ("security"), and the CVE still counts.
var yumCveLine = regexp.MustCompile(`^(CVE-\d{4}-\d{4,})\s+(\S+)\s+(\S+)$`)

// yum lists a package once for each version an advisory was published for
// that is newer than the installed one. The pending update is the newest
// version the machine may have, so it fixes all of those up to itself; an
// advisory for a version beyond it, which a machine held to older versions
// can be shown, is not something this update fixes and is left out.
// The targets are the pending versions by "name.arch".
func parseYumAdvisories(out string, targets map[string]string) fixList {
	list := fixList{}
	for _, line := range strings.Split(out, "\n") {
		m := yumCveLine.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		key := nevraKey(m[3])
		if key == "" {
			continue
		}
		// What is left between the name and the architecture is the version.
		name, arch := key[:strings.LastIndex(key, ".")], key[strings.LastIndex(key, "."):]
		version := strings.TrimSuffix(strings.TrimPrefix(m[3], name+"-"), arch)
		if target := targets[key]; target != "" {
			if d, ok := support.RpmCompare(version, target); ok && d > 0 {
				continue
			}
		}
		list.add(key, []string{m[1]}, strings.TrimSuffix(m[2], "/Sec."))
	}
	return list
}

// fixed asks yum which CVEs the pending updates fix. A yum too old to know
// the command, or a repository that publishes no advisories, gives nothing.
func (p yumProvider) fixed(ctx context.Context, targets map[string]string) fixList {
	out, _ := p.x.Run(ctx, "yum", "-q", "updateinfo", "list", "cves")
	return parseYumAdvisories(out, targets)
}

// Refresh downloads the current package lists.
func (p yumProvider) Refresh(ctx context.Context) error {
	if _, err := p.x.Run(ctx, "yum", "-q", "makecache"); err != nil {
		return err
	}
	// As for dnf: a repository that was passed over is no error the first
	// time and is one the second.
	_, err := p.x.Run(ctx, "yum", "-q", "--setopt=*.skip_if_unavailable=0", "makecache")
	return err
}

// Apply updates the named packages, with whatever they depend on.
func (p yumProvider) Apply(ctx context.Context, updates []model.Update) error {
	args := []string{"-y", "-q", "update"}
	for _, u := range updates {
		args = append(args, u.Name)
	}
	_, err := p.x.Run(Joined(ctx), "yum", args...)
	return err
}
