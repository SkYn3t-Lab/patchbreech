// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package home

import (
	"errors"
	"fmt"
	"slices"

	"github.com/SkYn3t-Lab/patchbreech/internal/support"
	"github.com/SkYn3t-Lab/patchbreech/internal/window"
)

// What the icon beside the clock tells in a notification: "action" is only
// what asks something of the person, "all" is every installation as well,
// "off" is nothing.
var tells = []string{"action", "all", "off"}

// SetTell keeps when a notification is shown.
func (h *Home) SetTell(way string) error {
	if !slices.Contains(tells, way) {
		return errors.New("Notifications are for what needs you, for every installation, or off.")
	}
	return h.change(func(k *kept) error {
		k.Tell = way
		return nil
	})
}

// told is when a notification is shown, and nothing on a system that has no
// icon to show one by.
func told(k kept) string {
	if !window.Icons {
		return ""
	}
	if k.Tell == "" {
		return "action"
	}
	return k.Tell
}

// waits counts the updates nothing installs by itself: those a person set to
// manual, all of them where automatic updates are off, and all but the
// security updates where only those are installed.
func waits(s *State) int {
	n := 0
	for _, u := range s.Updates {
		if u.Way == "excluded" || u.Skipped || u.Blocked != "" || u.To == "" {
			continue
		}
		if u.Way == "manual" || s.Schedule.Mode == "off" || s.Schedule.Mode == "safe" && !u.Security {
			n++
		}
	}
	return n
}

// fresh says that an update is there that was not at the look before. More
// that wait because somebody just chose so are no news to that person.
func fresh(before, now *State) bool {
	return slices.ContainsFunc(now.Updates, func(u Waiting) bool {
		return !slices.ContainsFunc(before.Updates, func(b Waiting) bool { return b.Key == u.Key && b.To == u.To })
	})
}

// over says that the support of the system has ended.
func over(s *State) bool { return s.Support != nil && s.Support.State == support.Ended }

func counted(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// News is the notification for what changed between two looks at the
// service, and no title where there is none to show. One change gets one
// notification: a failure before a restart, a restart before the rest.
func News(before, now *State) (title, words string) {
	if before == nil || now == nil || now.Tell == "off" {
		return "", ""
	}
	ended := now.Work != nil && now.Work.Done && before.Work != nil && !before.Work.Done
	installed, failed := 0, 0
	if ended {
		for _, k := range now.Work.Keys {
			if now.Work.State[k] == "installed" {
				installed++
			} else {
				failed++
			}
		}
	}
	switch {
	case failed > 0:
		return "Updates could not be installed", counted(failed, "update was", "updates were") + " not installed. Open patchbreech for what the installer said."
	case now.Restart && !before.Restart:
		return "Restart required", "Restart this computer to finish installing updates."
	case over(now) && before.Support != nil && !over(before):
		return "This system is out of support", now.Support.Text
	case installed > 0 && now.Tell == "all":
		return "Updates installed", counted(installed, "update was", "updates were") + " installed."
	case waits(now) > waits(before) && fresh(before, now):
		return "Updates are waiting for you", counted(waits(now), "update is", "updates are") + " not installed automatically. Open patchbreech to choose."
	}
	return "", ""
}
