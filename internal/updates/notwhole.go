// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"sort"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// A package whose installation did not finish is at its new version as far
// as apt can tell, so apt offers no update of it, and a machine with one
// would read as up to date while a package on it is broken and every later
// install ends with an error. So the apt scan also asks dpkg how far the
// installation of each package got, and reports each one that is not whole
// beside the updates, marked as what it is (Update.Unfinished): its name,
// the version dpkg has, no version to move to, and what is wrong with what
// to do about it.

// dpkgNotWhole is what to do about a package in each of the states dpkg(1)
// lists under "Package states" that are an installation which did not
// finish. The other three are whole: not-installed, config-files (removed,
// its settings kept) and installed.
var dpkgNotWhole = map[string]string{
	// "The installation of the package has been started, but not completed
	// for some reason": its files may not all be there, so it is put on
	// again.
	"half-installed": "apt-get install --reinstall ",
	// "The package is unpacked, but not configured", and "configuration has
	// been started, but not yet completed for some reason": dpkg's own
	// action for both is --configure, for all of them with -a.
	"unpacked":        "dpkg --configure -a",
	"half-configured": "dpkg --configure -a",
	// "The package awaits trigger processing by another package", and "The
	// package has been triggered": left so when a run was cut short, and
	// the same action runs what waits.
	"triggers-awaited": "dpkg --configure -a",
	"triggers-pending": "dpkg --configure -a",
}

// dpkgStates reads what dpkg-query printed, a name, a version and a state
// to a line with tabs between, and gives the reason to report for each
// package that is not whole, by name, with its version.
func dpkgStates(out string) map[string]model.Update {
	found := map[string]model.Update{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimRight(line, "\r"), "\t")
		if len(f) != 3 {
			continue
		}
		todo, is := dpkgNotWhole[f[2]]
		if !is {
			continue
		}
		// The package to put on again is named after the command for it.
		if strings.HasSuffix(todo, " ") {
			todo += f[0]
		}
		found[f[0]] = model.Update{Provider: "apt", Name: f[0], Current: f[1], Unfinished: true,
			Blocked: unfinishedReason("dpkg", f[2], todo)}
	}
	return found
}

// The reason reported for a package that is not whole is one sentence for
// a person, and is what a portal or a caller of the API that knows nothing
// more shows as it is: the program that keeps the machine's packages, then
// these words around that program's word for the state and the command.
const (
	unfinishedAs   = " has this package as "
	unfinishedRun  = ": its installation did not finish. On the machine: "
	unfinishedThen = ", and read what it prints"
)

// unfinishedReason puts that sentence together: who keeps the packages,
// its word for the state, and the command that sees to it.
func unfinishedReason(who, state, command string) string {
	return who + unfinishedAs + state + unfinishedRun + command + unfinishedThen
}

// UnfinishedParts takes out of such a reason who has the package so, the
// state and the command, for a page that says them in a sentence of its
// own with the command set apart to be typed. A reason in other words, as
// another version of the agent may give, is not taken apart, and the page
// shows it whole.
func UnfinishedParts(reason string) (who, state, command string, ok bool) {
	rest, is := strings.CutSuffix(reason, unfinishedThen)
	if !is {
		return "", "", "", false
	}
	if rest, command, is = strings.Cut(rest, unfinishedRun); !is {
		return "", "", "", false
	}
	if who, state, is = strings.Cut(rest, unfinishedAs); !is || who == "" || strings.Contains(who, " ") || state == "" || command == "" {
		return "", "", "", false
	}
	return who, state, command, true
}

// withNotWhole adds to what a scan found the packages dpkg has not finished
// installing, each as an entry of its own: an update apt offers of such a
// package stays what it is, beside it. A scan that runs while another
// program is installing can catch a package on its way through one of
// these states; the next scan no longer lists it.
func (p aptProvider) withNotWhole(ctx context.Context, found []model.Update) []model.Update {
	// If dpkg cannot be asked, the updates are still what they are.
	out, err := p.x.Run(ctx, "dpkg-query", "-W", "-f", `${binary:Package}\t${Version}\t${db:Status-Status}\n`)
	if err != nil {
		return found
	}
	for _, b := range dpkgStates(out) {
		found = append(found, b)
	}
	// By name, and of two with one name the update before the package.
	sort.SliceStable(found, func(i, j int) bool {
		if found[i].Name != found[j].Name {
			return found[i].Name < found[j].Name
		}
		return found[i].Target > found[j].Target
	})
	return found
}
