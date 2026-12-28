// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// winget's word for an upgrade that failed is its word for the last step it
// took, and the program can be on the machine all the same: a packaged
// framework has its files put on the disk and is then registered for the
// account that asked, and it is the registering that Windows refuses some
// accounts. Seen on a Windows 11 machine with the service's own account: an
// upgrade of a C++ runtime package was recorded as not confirmed, the next
// scan no longer listed it, and Windows had it at the version asked for, for
// every account. What winget printed that time was not kept. So after an
// install that reported a failure winget is asked what is installed.

// Confirm asks winget for its list of what is installed and says of each
// update whether the program is there at the version asked for. A program
// the list does not name whole is one it cannot speak for.
func (p WingetProvider) Confirm(ctx context.Context, asked []model.Update) map[string]vouched {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	out, err := p.winget(ctx, "list", "--accept-source-agreements", "--disable-interactivity")
	if err != nil {
		// Where winget cannot start, the install went through its PowerShell
		// module, which names itself what it did not install.
		return nil
	}
	return wingetVouches(parseWingetList(out), asked)
}

// numbered is a version made of numbers and dots alone, which two of can be
// put in order.
var numbered = regexp.MustCompile(`^\d+(\.\d+)*$`)

// wingetVouches sets the rows of "winget list" beside the updates asked for.
// A program listed at the version asked for or above it is there; one listed
// only below it is not, with the version it is at; and one that is not
// listed by its whole identifier, or whose versions are not numbers, is left
// out, because the list shortens a long identifier and then names no
// program for certain.
func wingetVouches(rows []wingetListed, asked []model.Update) map[string]vouched {
	at := map[string][]string{}
	for _, r := range rows {
		id := strings.ToLower(r.ID)
		at[id] = append(at[id], r.Version)
	}
	said := map[string]vouched{}
	for _, u := range asked {
		versions := at[strings.ToLower(u.Name)]
		if len(versions) == 0 {
			continue
		}
		there, sure := false, true
		for _, v := range versions {
			switch {
			case v == u.Target:
				there = true
			case numbered.MatchString(v) && numbered.MatchString(u.Target):
				if model.CompareNumbers(strings.Split(v, "."), strings.Split(u.Target, ".")) >= 0 {
					there = true
				}
			default:
				sure = false
			}
		}
		switch {
		case there:
			said[u.Name] = vouched{there: true}
		case sure:
			said[u.Name] = vouched{why: "winget lists it at " + strings.Join(versions, " and ") + ", below the " + u.Target + " that was asked for"}
		}
	}
	return said
}
