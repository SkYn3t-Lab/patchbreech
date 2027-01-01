// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
)

// What OpenWrt publishes beside a release says which image is a device's and
// which packages are in it: profiles.json, and a manifest for each target.
// What the device says of itself is held against that.

// openwrtReleases is where OpenWrt publishes the images of its releases.
const openwrtReleases = "https://downloads.openwrt.org/releases/"

var (
	openwrtTarget  = regexp.MustCompile(`^[a-z0-9_-]+/[a-z0-9_-]+$`)
	openwrtPackage = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9+._-]*$`)
	openwrtFile    = regexp.MustCompile(`^openwrt-[A-Za-z0-9._,+-]+$`)
	openwrtSum     = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// openwrtDevice is the image a device gets, where it is and its sum, and the
// packages to put back after it.
type openwrtDevice struct {
	image, sum string
	added      []string
}

// openwrtBoard is what a device says of itself ("ubus call system board").
type openwrtBoard struct {
	Board      string `json:"board_name"`
	Filesystem string `json:"rootfs_type"`
	Release    struct {
		Target string `json:"target"`
	} `json:"release"`
	efi bool
}

// openwrtProfiles is the part of profiles.json that is read here.
type openwrtProfiles struct {
	Default  []string `json:"default_packages"`
	Profiles map[string]openwrtProfile
}

type openwrtProfile struct {
	Devices []string `json:"supported_devices"`
	Own     []string `json:"device_packages"`
	Images  []struct {
		Name, Type, Filesystem string
		Sum                    string `json:"sha256"`
	}
}

// device settles everything that can be settled before anything is changed.
func (p openwrtProvider) device(ctx context.Context, have, to string) (d openwrtDevice, err error) {
	var b openwrtBoard
	out, err := p.x.Run(ctx, "ubus", "call", "system", "board")
	if err != nil {
		return d, err
	}
	if json.Unmarshal([]byte(out), &b) != nil || b.Board == "" || !openwrtTarget.MatchString(b.Release.Target) {
		return d, errors.New("the device does not say which one it is, so its image is not known")
	}
	_, none := p.x.Run(ctx, "test", "-d", "/sys/firmware/efi")
	b.efi = none == nil

	at := openwrtReleases + to + "/targets/" + b.Release.Target + "/"
	next, err := p.profiles(ctx, at)
	if err != nil {
		return d, err
	}
	profile, err := next.of(b)
	if err != nil {
		return d, err
	}
	if d.image, d.sum, err = profile.image(b); err != nil {
		return d, err
	}
	d.image = at + d.image

	// What the image of the release it runs has is not somebody's addition.
	was := openwrtReleases + have + "/targets/" + b.Release.Target + "/"
	old, err := p.profiles(ctx, was)
	if err != nil {
		return d, err
	}
	manifest, err := p.fetch(ctx, was+"openwrt-"+have+"-"+strings.ReplaceAll(b.Release.Target, "/", "-")+".manifest")
	if err != nil {
		return d, err
	}
	known := map[string]bool{}
	for _, line := range strings.Split(manifest, "\n") {
		name, _, _ := strings.Cut(line, " ")
		known[name] = true
	}
	before, _ := old.of(b)
	for _, name := range slices.Concat(old.Default, before.Own, next.Default, profile.Own) {
		known[name] = true
	}
	top, err := p.x.Run(ctx, "sh", "-c", openwrtTop)
	if err != nil {
		return d, err
	}
	added := map[string]bool{}
	for _, line := range strings.Split(top, "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && !known[f[0]] && !known[f[1]] && openwrtPackage.MatchString(f[0]) {
			added[f[1]] = true
			d.added = append(d.added, f[0])
		}
	}
	return d, p.online(ctx, added)
}

func (p openwrtProvider) fetch(ctx context.Context, from string) (string, error) {
	out, err := p.x.Run(ctx, "sh", "-c", openwrtFetch, "sh", "-", from)
	if err != nil {
		return "", errors.New(from + " could not be fetched")
	}
	return out, nil
}

func (p openwrtProvider) profiles(ctx context.Context, at string) (l openwrtProfiles, err error) {
	out, err := p.fetch(ctx, at+"profiles.json")
	if err == nil && (json.Unmarshal([]byte(out), &l) != nil || len(l.Profiles) == 0) {
		err = errors.New(at + "profiles.json was not understood")
	}
	return l, err
}

// of is the profile of a device: the one that names its board first, or the
// only one that names it at all. A target for any computer, as x86 is, has one
// profile, which names none.
func (l openwrtProfiles) of(b openwrtBoard) (openwrtProfile, error) {
	var named []openwrtProfile
	for _, p := range l.Profiles {
		switch i := slices.Index(p.Devices, b.Board); {
		case i == 0, len(l.Profiles) == 1 && len(p.Devices) == 0:
			return p, nil
		case i > 0:
			named = append(named, p)
		}
	}
	if len(named) == 1 {
		return named[0], nil
	}
	return openwrtProfile{}, errors.New("OpenWrt does not name one image of that release for this device (" + b.Board + "). Look it up at https://firmware-selector.openwrt.org")
}

// image is the one image of a profile that sysupgrade takes.
func (p openwrtProfile) image(b openwrtBoard) (name, sum string, err error) {
	kind := "sysupgrade"
	if len(p.Devices) == 0 {
		kind = "combined"
		if b.efi {
			kind = "combined-efi"
		}
	}
	for _, i := range p.Images {
		if i.Type != kind || i.Filesystem != b.Filesystem && b.Filesystem != "" {
			continue
		}
		if name != "" || !openwrtFile.MatchString(i.Name) || !openwrtSum.MatchString(i.Sum) {
			name = ""
			break
		}
		name, sum = i.Name, i.Sum
	}
	if name == "" {
		return "", "", errors.New("OpenWrt publishes no single image of that release that this device can be upgraded with. Look it up at https://firmware-selector.openwrt.org")
	}
	return name, sum, nil
}

// openwrtTop prints the installed packages that no other one needs, from
// the record opkg or apk keeps: what another needs comes back with it. Each
// is printed as somebody would ask for it, and as it is called. A library is
// called after the version of its interface as well, which another release
// does not have; it says that it provides itself without.
const openwrtTop = `f=/lib/apk/db/installed; [ -f $f ] || f=/usr/lib/opkg/status
awk '
function bare(s) { sub(/[<>=~@(].*/, "", s); return s }
{ rest = $0; sub(/^[^:]*: */, "", rest) }
/^(Package: |P:)/ { p = rest; all[p] = 1 }
/^Status: / && !/ installed$/ { delete all[p] }
/^(Depends: |D:)/ { n = split(rest, a, /[ ,]+/); for (i = 1; i <= n; i++) if (bare(a[i]) != p) needed[bare(a[i])] = 1 }
/^(Provides: |p:)/ { n = split(rest, a, /[ ,]+/); for (i = 1; i <= n; i++) { v = bare(a[i]); if (v != "" && index(p, v) == 1 && substr(p, length(v) + 1) ~ /^[0-9.]+$/) short[p] = v } }
END { for (p in all) { s = (p in short) ? short[p] : p; if (!(p in needed) && !(s in needed)) print s, p } }' $f | sort`

// openwrtOwners prints the packages that files belong to, given as patterns.
const openwrtOwners = `for f; do grep -lE "$f" /usr/lib/opkg/info/*.list /lib/apk/packages/*.list 2>/dev/null; done | sed 's|.*/||; s|\.list$||'; true`

// openwrtDrivers prints the drivers of network devices and of what those
// stand on, which are modules.
const openwrtDrivers = `while [ $# -gt 0 ]; do d=$1; shift
for l in /sys/class/net/"$d"/lower_*; do [ -e "$l" ] && set -- "$@" "${l##*/lower_}"; done
m=$(readlink "/sys/class/net/$d/device/driver/module") && echo "${m##*/}"; done; true`

// openwrtServers prints the programs the device gets its names from, and the
// one this agent came in by. Names are asked of port 53, and dnsmasq may pass
// them on to another program on the device.
const openwrtServers = `on() { netstat -lntup 2>/dev/null | sed -n "s|.*:$1 .* [0-9]*/\([^ ]*\).*|\1|p" | sort -u; }
on 53; for s in $(uci -q get dhcp.@dnsmasq[0].server); do case $s in 127.*'#'* | ::1'#'*) on "${s##*'#'}" ;; esac; done
set -- $SSH_CONNECTION; [ -z "${4:-}" ] || on "$4"`

// online says why a device would not be back on the internet, or not be
// reached, with the official image alone: then nothing could put its packages
// back. Of several ways to the internet one that needs no added package is
// enough.
func (p openwrtProvider) online(ctx context.Context, added map[string]bool) error {
	lines := func(script string, args ...string) []string {
		out, _ := p.x.Run(ctx, "sh", append([]string{"-c", script, "sh"}, args...)...)
		return strings.Fields(out)
	}
	needs := func(files []string) (found string) {
		if len(files) == 0 {
			return ""
		}
		for _, owner := range lines(openwrtOwners, files...) {
			if added[owner] {
				found = owner
			}
		}
		return found
	}
	const byHand = ", which the official image does not have, so this device could not get its packages back after it. Upgrade it by hand: https://openwrt.org/docs/guide-user/installation/attended.sysupgrade keeps the packages"

	var servers []string
	for _, name := range lines(openwrtServers) {
		servers = append(servers, "/"+regexp.QuoteMeta(name)+"$")
	}
	if owner := needs(servers); owner != "" {
		return errors.New("its name server or SSH server is from the package " + owner + byHand)
	}
	out, err := p.x.Run(ctx, "ubus", "call", "network.interface", "dump")
	if err != nil {
		return err
	}
	var all struct {
		Interface []struct {
			Proto  string
			Device string
			On     string `json:"l3_device"`
			Route  []struct {
				Target string
				Mask   int
			}
		}
	}
	if err := json.Unmarshal([]byte(out), &all); err != nil {
		return errors.New("the device's network was not understood")
	}
	why := "how this device reaches the internet was not understood, so whether it still would with the official image alone is not known"
	for _, i := range all.Interface {
		out := false
		for _, r := range i.Route {
			out = out || r.Mask == 0 && r.Target != ""
		}
		if !out {
			continue
		}
		files := []string{"^/lib/netifd/proto/" + regexp.QuoteMeta(i.Proto) + `\.sh$`}
		for _, module := range lines(openwrtDrivers, i.Device, i.On) {
			files = append(files, "/"+strings.NewReplacer("_", "[-_]", "-", "[-_]").Replace(module)+`\.ko$`)
		}
		owner := needs(files)
		if owner == "" {
			return nil
		}
		why = "its way to the internet needs the package " + owner + byHand
	}
	return errors.New(why)
}

// openwrtPutBack installs the packages that are not there, together and then,
// when that fails, one at a time, and prints those that are still missing.
const openwrtPutBack = `if command -v apk >/dev/null; then have() { apk info -e "$1" >/dev/null; }; add() { apk add "$@"; }; apk update
else have() { n=$1; case $n in lib*) n="$n*" ;; esac; opkg status "$n" | grep -q '^Status:.* installed'; }; add() { opkg install "$@"; }; opkg update; fi >/dev/null 2>&1 || exit 9
missing() { for p; do have "$p" || echo "$p"; done; }
m=$(missing "$@"); [ -z "$m" ] || add $m >/dev/null 2>&1 || for p in $m; do add "$p" >/dev/null 2>&1; done
missing "$@"`

// putBack installs what somebody had added to the device before.
func (p openwrtProvider) putBack(ctx context.Context, added []string) error {
	if len(added) == 0 {
		return nil
	}
	for began := time.Now(); ; {
		out, err := p.x.Run(ctx, "sh", append([]string{"-c", openwrtPutBack, "sh"}, added...)...)
		left := strings.Fields(out)
		switch {
		case err == nil && len(left) == 0:
			return nil
		case err == nil:
			return errors.New("the release is installed, and these packages somebody had added could not be put back, which OpenWrt may call something else in it or no longer have: " + strings.Join(left, ", "))
		case time.Since(began) > openwrtWaits.online:
			return errors.New("the release is installed, and the device cannot reach OpenWrt's packages, so these that somebody had added are not back: " + strings.Join(added, ", "))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(openwrtWaits.every):
		}
	}
}
