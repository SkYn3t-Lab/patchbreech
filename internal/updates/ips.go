// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// The Image Packaging System of illumos (OmniOS, OpenIndiana) and Oracle
// Solaris 11. Its program is called "pkg" like FreeBSD's and is another one
// (pkg(1) in omniosorg/pkg5). Its packages are held together by
// "incorporations", so the whole image is updated at once, and it updates a
// copy of the system, a new boot environment, which is used after a restart.
const ipsKind = "ips"

type ipsProvider struct{ x hostos.Executor }

func (ipsProvider) Name() string { return ipsKind }

func (p ipsProvider) Present(ctx context.Context) bool { return systemOf(ctx, p.x) == onSunOS }

// "pkg update -n -v" lists the changes under "Changed packages:" as a
// publisher at the margin, a package indented by two and then its versions
// indented by four, "old -> new". A package that is new or goes away has
// "None" on one side.
var ipsChange = regexp.MustCompile(`^    (\S+) -> (\S+)$`)

// ipsPlan is how many packages a plan changes, and the old and new version
// of "entire", the package that stands for the release of the whole system,
// where the plan changes it.
func ipsPlan(out string) (changed int, from, to string) {
	_, list, ok := strings.Cut(out, "Changed packages:\n")
	if !ok {
		return 0, "", ""
	}
	name := ""
	for _, line := range strings.Split(list, "\n") {
		if m := ipsChange.FindStringSubmatch(line); m != nil {
			changed++
			if name == "entire" || name == "consolidation/osnet/osnet-incorporation" && to == "" {
				from, to = m[1], m[2]
			}
			continue
		}
		if strings.HasPrefix(line, "  ") {
			name = strings.TrimSpace(line)
		}
	}
	return changed, from, to
}

// ipsNextStart succeeds while another boot environment than the running one
// is set for the next start.
const ipsNextStart = `beadm list -H 2>/dev/null | awk -F';' '$3 ~ /R/ && $3 !~ /N/ {f=1} END {exit !f}'`

// Scan plans an update and carries none of it out. Status 4 means there is
// nothing to do (pkg(1), "Exit Status"). An update that waits in its new boot
// environment is installed: pkg plans for the running one, and would plan it again.
func (p ipsProvider) Scan(ctx context.Context) ([]model.Update, error) {
	if _, err := p.x.Run(ctx, "sh", "-c", ipsNextStart); err == nil {
		return nil, nil
	}
	out, err := p.x.Run(ctx, "pkg", "update", "-n", "-v", "--no-refresh", "--accept")
	switch exitCode(err) {
	case 0:
	case 4:
		return nil, nil
	default:
		return nil, fmt.Errorf("pkg could not work out what there is to update: %w", err)
	}
	changed, from, to := ipsPlan(out)
	if changed == 0 {
		return nil, errors.New("pkg has an update to make, but its list of changes could not be read")
	}
	if to == "" {
		from, to = "installed", fmt.Sprintf("%d newer packages", changed)
	}
	return []model.Update{{Provider: ipsKind, Name: "system", Current: from, Target: to}}, nil
}

// Refresh fetches the publishers' catalogs.
func (p ipsProvider) Refresh(ctx context.Context) error {
	_, err := p.x.Run(ctx, "pkg", "refresh")
	return err
}

// Apply updates the whole image. "--accept" agrees to the licenses the new
// packages ask for, without which pkg stops with status 6.
func (p ipsProvider) Apply(ctx context.Context, _ []model.Update) error {
	_, err := p.x.Run(Joined(ctx), "pkg", "update", "--accept")
	if exitCode(err) == 4 {
		return nil
	}
	return err
}
