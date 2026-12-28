// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
)

// Some systems have to be told apart from the one they are built on, because
// their maker supports only its own way of updating them: OPNsense and
// pfSense are FreeBSD underneath, TrueNAS is FreeBSD or Debian underneath,
// and the "pkg" of illumos and Solaris is another program than FreeBSD's.
const (
	onOPNsense = "opnsense"
	onPfSense  = "pfsense"
	onTrueNAS  = "truenas"
	onNixOS    = "nixos"
	onGuix     = "guix"
	onSunOS    = "sunos"
)

// platformScript prints which of those systems a machine is, or nothing.
// OPNsense has opnsense-version, pfSense its pfSense-upgrade, TrueNAS its
// midclt; /etc/NIXOS marks NixOS, as nixos-rebuild itself reads it.
const platformScript = `if command -v opnsense-version >/dev/null 2>&1; then echo opnsense
elif command -v pfSense-upgrade >/dev/null 2>&1; then echo pfsense
elif command -v midclt >/dev/null 2>&1; then echo truenas
elif [ -e /etc/NIXOS ]; then echo nixos
elif grep -q '^ID="\{0,1\}guix' /etc/os-release 2>/dev/null; then echo guix
elif [ "$(uname -s)" = SunOS ]; then echo sunos
fi`

// systemOf asks the machine which of those systems it is. A machine that has
// no shell to ask, such as Windows, is none of them.
func systemOf(ctx context.Context, x hostos.Executor) string {
	out, err := x.Run(ctx, "sh", "-c", platformScript)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}
