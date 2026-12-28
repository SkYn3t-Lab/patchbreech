// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"strings"
)

// Amazon Linux 2023 holds a machine to the release it was installed from:
// its repositories are versioned, and dnf looks only at the one the
// installed system-release names, so "dnf check-update" finds nothing
// however old the machine is. Its publisher's way to see and install what
// has come out since is to name the release to look at,
// "--releasever=latest", on each command; named packages are then upgraded
// and system-release stays as it is.
//
// A machine whose administrator has chosen a release for it, in
// /etc/dnf/vars/releasever, is left to that choice: nothing is added.

// amazonHeld asks the machine whether it is an Amazon Linux 2023 that
// nobody has chosen a release for.
const amazonHeld = `. /etc/os-release 2>/dev/null && [ "$ID" = amzn ] && [ "$VERSION_ID" = 2023 ] && [ ! -s /etc/dnf/vars/releasever ] && echo held`

// dnf runs dnf with what it was given, and on an Amazon Linux 2023 held
// to its release, against the latest one.
func (p dnfProvider) dnf(ctx context.Context, args ...string) (string, error) {
	if out, _ := p.x.Run(unjoined(ctx), "sh", "-c", amazonHeld); strings.TrimSpace(out) == "held" {
		args = append(args, "--releasever=latest")
	}
	return p.x.Run(ctx, "dnf", args...)
}
