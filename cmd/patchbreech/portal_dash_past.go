// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"math"
	"strconv"
	"time"
)

// madePast is a made-up past for a portal that has none: the numbers of
// the days before today, as many as asked for, of a small fleet that grew
// and was brought up to date in weekly rounds. It is for this program's own
// tests and pictures of the Dashboard page ("portal test-database past"),
// which cannot wait a season for a past to show; nothing in it is random,
// so the same days are made every time. Three days in it were not counted,
// as when a portal was stopped. The fleet ends as large as fleet says, so
// that the past meets the portal's own today.
func madePast(today time.Time, days int, fleet int) []dayNumber {
	size := float64(max(fleet, 1)) / 48
	var out []dayNumber
	carry := map[string]float64{}
	put := func(day, scope, name string, v float64) {
		if v < 0 {
			v = 0
		}
		out = append(out, dayNumber{day, scope, name, int64(math.Round(v))})
	}
	for back := days; back >= 1; back-- {
		if back >= 40 && back <= 42 {
			continue
		}
		at := today.AddDate(0, 0, -back)
		day := numberDay(at)
		done := 1 - float64(back)/float64(days) // 0 long ago, 1 yesterday
		// Each week new updates come out on its second day and are worked
		// off over the days after.
		week := float64((int(at.Weekday())+5)%7) / 6 // 0 the day they come out, 1 six days on
		devices := size * (40 + 8*done)
		reporting := devices - size*(1+float64(back%9/8))
		current := reporting * (0.30 + 0.45*done + 0.20*week)
		secure := reporting * (0.55 + 0.30*done + 0.13*week)
		put(day, "", "devices", devices)
		put(day, "", "reporting", reporting)
		put(day, "", "current", current)
		put(day, "", "secure", secure)
		put(day, "", "silent", size*float64(back%9/8))
		// The oldest twenty days are as a portal up to 0.69.0 kept them:
		// without the number that says only reporting devices are counted.
		if back <= days-20 {
			put(day, "", gaugeReportingOnly, 1)
		}
		put(day, "", "restart", size*(6*(1-done)+3*(1-week)))
		updates := (reporting - current) * (9 - 4*done)
		put(day, "", "updates", updates)
		put(day, "", "security_updates", (reporting-secure)*(3-done))
		vulns := size * (90*(1-done) + 30*(1-week) + 6)
		put(day, "", "vulns", vulns)
		put(day, "", "vulns:critical", vulns*0.08)
		put(day, "", "vulns:important", vulns*0.27)
		put(day, "", "vulns:moderate", vulns*0.45)
		put(day, "", "vulns:low", vulns*0.20)
		put(day, "", "vuln_devices", reporting-secure)

		// The work of the day: most of it in the two days after updates
		// come out, more of it as the weeks go by.
		work := 0.0
		if n := (int(at.Weekday()) + 5) % 7; n == 1 || n == 2 {
			work = size * (30 + 50*done)
		} else if n == 3 {
			work = size * (8 + 10*done)
		}
		if work > 0 {
			put(day, "", "installed", work)
			put(day, "", "install_failed", work*(0.12-0.09*done))
			// Now and then an install reports a failure and the update is
			// gone from the list all the same: nobody can say it is
			// installed. A part of one is carried to the next day that has
			// work, so that a small fleet has whole ones in time.
			carry["unconfirmed"] += work * 0.03
			if unsure := math.Floor(carry["unconfirmed"]); unsure > 0 {
				carry["unconfirmed"] -= unsure
				put(day, "", "install_unconfirmed", unsure)
			}
			put(day, "", "runs:done", work/4)
			put(day, "", "runs:failed", work/4*(0.15-0.10*done))
			put(day, "", "restarts", work/12)
			// What left the lists, and how long it had waited: sooner as
			// the weeks go by.
			for _, r := range []struct {
				rating      string
				share, slow float64
			}{{"critical", 0.06, 0.5}, {"important", 0.18, 0.8}, {"moderate", 0.22, 1.2}, {"unrated", 0.10, 1.0}, {"other", 0.44, 1.6}} {
				n := work * r.share
				late := (1 - done) * r.slow
				parts := []float64{0.45 - 0.25*late, 0.25, 0.15 + 0.05*late, 0.08 + 0.08*late, 0.05 + 0.07*late, 0.02 + 0.04*late, 0.01 * late}
				total, longest := 0.0, 0
				for i, part := range parts {
					// A part of an update is carried to the next day that
					// has work, so that a small fleet's rare classes add
					// up to whole updates in time and are not rounded away.
					key := r.rating + ":" + strconv.Itoa(i)
					carry[key] += n * part
					count := math.Floor(carry[key])
					carry[key] -= count
					if count <= 0 {
						continue
					}
					bucket, middle := 0, 120
					if i < len(waitBuckets) {
						bucket = waitBuckets[i]
						middle = bucket
						if i > 0 {
							middle = (waitBuckets[i-1] + bucket + 1) / 2
						}
					}
					put(day, "", "left:"+r.rating+":"+strconv.Itoa(bucket), count)
					total += count * float64(middle)
					longest = max(longest, middle)
				}
				if total > 0 || longest > 0 {
					put(day, "", "left_days:"+r.rating, total)
					put(day, "", "left_longest:"+r.rating, float64(longest))
				}
			}
		}

		// By tag: the sites and the rings tools/demo.sh makes, some ahead
		// of the others. The broad ring was never more than a tenth up to
		// date, so that the demo, where one of its four devices is, shows
		// a tag that got better. A ring that was retired a fortnight ago
		// had devices until then and has none since: a tag with a past
		// and nothing to say of now.
		for _, t := range []struct {
			name               string
			part, behind, most float64
			until              int
		}{{"site:berlin", 0.5, 0, 1, 0}, {"site:lisbon", 0.3, 0.25, 1, 0}, {"site:austin", 0.2, 0.1, 1, 0}, {"ring:canary", 0.15, -0.1, 1, 0},
			{"ring:broad", 0.85, 0.05, 0.1, 0}, {"ring:retired", 0.2, 0.1, 1, 14}} {
			if back <= t.until {
				continue
			}
			n := math.Round(reporting * t.part)
			share := math.Min(t.most, math.Max(0, current/reporting-t.behind*(1-done)-t.behind/3))
			put(day, "tag:"+t.name, "devices", n)
			put(day, "tag:"+t.name, "current", n*share)
			put(day, "tag:"+t.name, "secure", n*math.Min(1, share+0.2))
		}
	}
	return out
}
