// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// openwrtProvider says of a machine that runs OpenWrt whether a newer
// release of OpenWrt exists than the one it runs, and installs that release
// from an agent on another machine: openwrt_install.go.
//
// OpenWrt's packages are one thing and its release another: opkg or apk
// brings packages up to date, and a machine whose every package is current
// can still run a release several behind, because a release is installed by
// writing a new image of the whole system. A portal that asks only for
// packages calls such a machine up to date.
//
// The machine says what it runs in /etc/openwrt_release, and OpenWrt
// publishes what it has released at openwrtVersions, a file its own
// firmware selector reads: "stable_version", "oldstable_version" and
// "versions_list", every release there has been. The machine itself
// fetches it, with the program OpenWrt has for that.
type openwrtProvider struct{ x hostos.Executor }

// openwrtVersions is where OpenWrt publishes the list of its releases.
const openwrtVersions = "https://downloads.openwrt.org/.versions.json"

func (openwrtProvider) Name() string { return "openwrt" }

// Present is true on OpenWrt itself. A system built from OpenWrt under
// another name has releases of its own, which that file does not list.
func (p openwrtProvider) Present(ctx context.Context) bool {
	out, err := p.x.Run(ctx, "cat", "/etc/openwrt_release")
	return err == nil && openwrtValue(out, "DISTRIB_ID") == "OpenWrt"
}

// openwrtValue is one value of /etc/openwrt_release, whose lines are a
// name, an equals sign and the value in single quotes.
func openwrtValue(out, name string) string {
	for _, line := range strings.Split(out, "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok && k == name {
			return strings.Trim(v, `'"`)
		}
	}
	return ""
}

// openwrtByImage is why a release is not installed from here, and where a
// person finds the image.
const openwrtByImage = "a release of OpenWrt is installed by writing a new image of the whole system (sysupgrade), which is done here only from 24.10 on. The image for this device: https://firmware-selector.openwrt.org"

// openwrtByAnother is the same for an agent on the device itself: it would
// be written over while it works, and nobody could say how it ended.
const openwrtByAnother = "a release of OpenWrt is written over the whole system, an agent on it included. Install it from an agent on another machine that looks after this device over SSH, or by hand with owut upgrade"

// openwrtAndStable adds, for a machine told of the newest release of its own
// series while a newer series is the stable one, what that is.
func openwrtAndStable(why, stable string) string {
	return why + ". The stable release of OpenWrt is " + stable
}

// ReportOnlyKinds are the kinds of update that say what is pending and
// install nothing, so that nothing counts them among the kinds proved by
// installing.
var ReportOnlyKinds = map[string]bool{}

func (p openwrtProvider) Scan(ctx context.Context) ([]model.Update, error) {
	out, err := p.x.Run(ctx, "cat", "/etc/openwrt_release")
	if err != nil {
		return nil, err
	}
	have := openwrtValue(out, "DISTRIB_RELEASE")
	if !openwrtRelease.MatchString(have) {
		// A snapshot, or a release candidate: built from the tree as it
		// was that day, and measured against no release.
		return nil, nil
	}
	list, err := p.x.Run(ctx, "sh", "-c", "uclient-fetch -q -T 20 -O - "+openwrtVersions+" 2>/dev/null || wget -q -T 20 -O - "+openwrtVersions)
	if err != nil {
		return nil, errors.New("the list of OpenWrt's releases could not be fetched from " + openwrtVersions + ", so whether a newer release exists is not known: " + text.Clip(strings.TrimSpace(err.Error()), 200))
	}
	u, stable, err := openwrtNewer(have, list)
	if err != nil || u == nil {
		return nil, err
	}
	// A release newer than the one named is no reason not to install it, so
	// it is said only where something else already stands in the way.
	if u.Blocked = p.stands(have); u.Blocked != "" && stable != u.Target {
		u.Blocked = openwrtAndStable(u.Blocked, stable)
	}
	return []model.Update{*u}, nil
}

// openwrtRelease is a release as OpenWrt numbers them: the year, the month
// and a count, as 24.10.5.
var openwrtRelease = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

// openwrtNewer is the release a machine on have should move to, by the
// list OpenWrt publishes, or nothing when it runs the newest. The newest
// of its own series comes first, because that is the small step; a machine
// that has it and whose series is older than the stable one is told of the
// stable release, which is handed back as well.
func openwrtNewer(have, list string) (u *model.Update, stable string, err error) {
	var l struct {
		Stable   string   `json:"stable_version"`
		Versions []string `json:"versions_list"`
	}
	if err := json.Unmarshal([]byte(list), &l); err != nil || !openwrtRelease.MatchString(l.Stable) {
		return nil, "", errors.New("the list of OpenWrt's releases at " + openwrtVersions + " was not understood, so whether a newer release exists is not known")
	}
	series := func(v string) string { return v[:strings.LastIndex(v, ".")] }
	newest := have
	for _, v := range append(l.Versions, l.Stable) {
		if openwrtRelease.MatchString(v) && series(v) == series(have) && openwrtLess(newest, v) {
			newest = v
		}
	}
	u = &model.Update{Provider: "openwrt", Name: "openwrt", Current: have, Target: newest}
	switch {
	case newest != have && openwrtLess(series(have)+".0", series(l.Stable)+".0"):
		return u, l.Stable, nil
	case newest != have:
	case openwrtLess(have, l.Stable):
		u.Target = l.Stable
	default:
		return nil, "", nil
	}
	return u, u.Target, nil
}

// openwrtLess reports whether release a is older than release b, number
// by number.
func openwrtLess(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(x) && i < len(y); i++ {
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if m != n {
			return m < n
		}
	}
	return len(x) < len(y)
}
