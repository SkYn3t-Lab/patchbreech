// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech
package updates

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// What holds an update back: an image that is too young, and images that
// already take more of the disk than allowed.

var ageParts = regexp.MustCompile(`([0-9]+)([smhdwM])`)

// ParseAge reads how old an image must be: numbers with s, m, h, d, w or M
// (30 days), such as 24h, 3d or 1w12h. Empty and 0 are no wait at all.
func ParseAge(s string) (time.Duration, error) {
	if s == "" || s == "0" {
		return 0, nil
	}
	units := map[string]time.Duration{"s": time.Second, "m": time.Minute, "h": time.Hour, "d": 24 * time.Hour, "w": 7 * 24 * time.Hour, "M": 30 * 24 * time.Hour}
	var total time.Duration
	rest := s
	for _, m := range ageParts.FindAllStringSubmatch(s, -1) {
		n, err := strconv.Atoi(m[1])
		if err != nil || n > 100000 {
			return 0, fmt.Errorf("%q is too long a time", s)
		}
		total += time.Duration(n) * units[m[2]]
		rest = strings.Replace(rest, m[0], "", 1)
	}
	if rest != "" || total < 0 || total > 3650*24*time.Hour {
		return 0, fmt.Errorf("%q is not an age such as 24h, 3d or 1w", s)
	}
	return total, nil
}

// minAge is how old this container's new image has to be: its own label,
// patchbreech's or the one of Watchtower's fork, or else the program's.
func minAge(labels map[string]string, def time.Duration) time.Duration {
	v, ok := labels["patchbreech.min-age"]
	if !ok {
		v, ok = labels[watchtowerPrefix+"cooldown-delay"]
	}
	if !ok {
		return def
	}
	age, err := ParseAge(v)
	if err != nil {
		logs.Logf("warn", "A label asks for a least age and "+err.Error()+"; the program's own is used")
		return def
	}
	return age
}

// waiting is why the image a registry has is not to be taken yet, or
// nothing. The age is by the image's own creation time, which whoever built
// it wrote: a guard against a release taken back within days, not against a
// forged one. An age that cannot be told holds the update back.
func (d *Docker) waiting(ctx context.Context, r Ref, cred *Cred, labels map[string]string, def time.Duration) string {
	age := minAge(labels, def)
	if age <= 0 {
		return ""
	}
	unknown := "held back: it has to be " + span(age) + " old, and the day it was made cannot be read"
	image, err := remoteImageFor(ctx, r, cred, platform{OS: "linux", Architecture: d.arch, Variant: d.variant})
	if err != nil {
		return unknown + " (" + err.Error() + ")"
	}
	if image == nil {
		return unknown + " (the registry has no image for this machine)"
	}
	made, err := time.Parse(time.RFC3339, image.Created)
	if err != nil {
		return unknown + " (the image does not say)"
	}
	if made.After(time.Now()) {
		logs.Logf("warn", "The new "+r.Familiar()+":"+r.Tag+" says it was made in the future, so its age is not waited for; check this machine's clock")
		return ""
	}
	if due := made.Add(age); time.Now().Before(due) {
		return "waits until " + due.Local().Format("2006-01-02 15:04 MST") + ": its image was made " + made.Local().Format("2006-01-02 15:04") + " and has to be " + span(age) + " old"
	}
	return ""
}

func span(d time.Duration) string {
	if d%(24*time.Hour) == 0 {
		if d == 24*time.Hour {
			return "1 day"
		}
		return fmt.Sprintf("%d days", d/(24*time.Hour))
	}
	return d.String()
}

// DiskLimits is how much the engine's images may take, in bytes; zero is no
// limit.
type DiskLimits struct{ Max, Warn int64 }

var sizeShape = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?)\s*(|B|[KMGTP]B|[KMGTP]iB)$`)

func parseSize(s string) (int64, error) {
	m := sizeShape.FindStringSubmatch(s)
	if m == nil {
		return 0, fmt.Errorf("%q is not a size such as 40GB or 20GiB", s)
	}
	n, _ := strconv.ParseFloat(m[1], 64)
	if unit := m[2]; len(unit) > 1 {
		base := 1000.0
		if len(unit) == 3 {
			base = 1024
		}
		n *= math.Pow(base, float64(strings.IndexByte("KMGTP", unit[0])+1))
	}
	if n < 1 || n >= math.MaxInt64 {
		return 0, fmt.Errorf("%q is not a size that can be used", s)
	}
	return int64(n), nil
}

// ParseDiskLimits reads --disk-max, a size, and --disk-warn, a size or a
// percentage of the first.
func ParseDiskLimits(most, warn string) (DiskLimits, error) {
	var l DiskLimits
	var err error
	if most != "" {
		if l.Max, err = parseSize(most); err != nil {
			return l, err
		}
	}
	if p, ok := strings.CutSuffix(warn, "%"); ok {
		n, err := strconv.ParseFloat(p, 64)
		if err != nil || n <= 0 || n >= 100 || l.Max == 0 {
			return l, errors.New("a percentage to warn at is between 0 and 100, of a --disk-max that is given")
		}
		l.Warn = int64(float64(l.Max) * n / 100)
		return l, nil
	}
	if warn != "" {
		if l.Warn, err = parseSize(warn); err != nil {
			return l, err
		}
	}
	if l.Max > 0 && l.Warn >= l.Max {
		return l, errors.New("the size to warn at has to be below the maximum")
	}
	return l, nil
}

// DiskAllows asks the engine what its images take, warns over the warning
// size and returns why nothing may be pulled when the maximum is reached or
// the figure cannot be had. It is not the free space of the disk, which the
// engine does not tell.
func (d *Docker) DiskAllows(ctx context.Context, l DiskLimits) error {
	if l == (DiskLimits{}) {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	// API 1.52 answers with ImageUsage, the versions before it with
	// LayersSize (Docker Engine API, "/system/df").
	var df struct {
		LayersSize *int64
		ImageUsage *struct{ TotalSize *int64 }
	}
	if err := d.call(ctx, "GET", "/system/df", url.Values{"type": {"image"}}, nil, &df); err != nil {
		return fmt.Errorf("the engine does not say what its images take, so nothing is pulled: %w", err)
	}
	used := df.LayersSize
	if df.ImageUsage != nil && df.ImageUsage.TotalSize != nil {
		used = df.ImageUsage.TotalSize
	}
	if used == nil {
		return errors.New("the engine's answer on what its images take was not understood, so nothing is pulled")
	}
	gb := func(n int64) string { return fmt.Sprintf("%.1f GB", float64(n)/1e9) }
	if l.Max > 0 && *used >= l.Max {
		return fmt.Errorf("images take %s of the %s allowed, so nothing is pulled: remove unused images (docker image prune) or raise --disk-max", gb(*used), gb(l.Max))
	}
	if l.Warn > 0 && *used >= l.Warn {
		logs.Logf("warn", "Images take "+gb(*used)+", at or over the "+gb(l.Warn)+" to warn at")
	}
	return nil
}
