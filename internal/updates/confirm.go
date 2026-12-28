// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/support"
)

// After an install that reported a failure, an update a scan no longer
// lists is not thereby installed: the failed install may have taken the
// thing away, or left it half done. A kind of update that can look at the
// machine and say which named updates are there, at the version asked for,
// is a Confirmer, and is asked only then. What it vouches for is recorded
// as installed, what it says is not there as failed, and what no kind can
// vouch for as unconfirmed, for a person to look at.

// vouched is what a kind says of one update after an install.
type vouched struct {
	// there is true when the update is on the machine as asked for.
	there bool
	// why says what was found when it is not.
	why string
}

// Confirmer is a kind of update that can say, after an install, which of
// the updates asked for are on the machine at their target. An update it
// leaves out of its answer is one it cannot speak for.
type Confirmer interface {
	Confirm(ctx context.Context, asked []model.Update) map[string]vouched
}

// apt asks dpkg, whose record of a package holds both its version and how
// far its installation got. dpkg's manual gives the states: "installed" is
// "correctly unpacked and configured"; unpacked, half-configured,
// half-installed and the two that wait on triggers are a package whose
// installation has not finished, which is how a failed install script
// leaves it, at the new version, and why apt then no longer offers it.
func (p aptProvider) Confirm(ctx context.Context, asked []model.Update) map[string]vouched {
	args := []string{"-W", "-f", `${binary:Package}\t${Version}\t${db:Status-Status}\n`, "--"}
	for _, u := range asked {
		args = append(args, u.Name)
	}
	// dpkg-query ends with an error when one name is unknown to it, and has
	// still printed the others.
	out, _ := p.x.Run(ctx, "dpkg-query", args...)
	return dpkgVouches(out, asked)
}

// What a package's install script printed, and what dpkg said of it, is
// not in the one line apt writes to its standard error, "E: Sub-process
// /usr/bin/dpkg returned an error code (1)", which names neither the
// package nor the script. apt runs dpkg on a terminal of its own and
// passes what is printed there to its standard output, the script's
// standard error with it. Seen on Ubuntu 24.04 with a package whose script
// printed one line to standard error and ended with 1. A failed install
// brings the end of both streams with its error, so the words about one
// package are found there.

// WordsFor is what an install printed about one package, for the reason
// recorded when it failed.
func (aptProvider) WordsFor(printed, name string) string { return dpkgSaid(printed, name) }

// dpkgSaid finds, in what an install printed, what was printed while a
// package was being set up and what dpkg said when that failed: the lines
// between the one that starts on the package and dpkg's "error processing
// package" for it, and the reason dpkg gives beneath. It returns nothing
// when there is no such error for the package.
func dpkgSaid(printed, name string) string {
	lines := strings.Split(printed, "\n")
	at := -1
	for i, l := range lines {
		if rest, ok := strings.CutPrefix(l, "dpkg: error processing package "); ok && (strings.HasPrefix(rest, name+" ") || strings.HasPrefix(rest, name+":")) {
			at = i
		}
		// A script that fails before the files are put on is reported by
		// the file the package came in, "<name>_<version>_<architecture>.deb"
		// with the directory it lay in before it (seen on Debian 13).
		if rest, ok := strings.CutPrefix(l, "dpkg: error processing archive "); ok {
			file, _, _ := strings.Cut(rest, " ")
			if strings.HasPrefix(file[strings.LastIndex(file, "/")+1:], name+"_") {
				at = i
			}
		}
	}
	if at < 0 {
		return ""
	}
	var said []string
	for i := at - 1; i >= 0 && len(said) < 4; i-- {
		l := strings.TrimSpace(lines[i])
		if dpkgOwnLine(l) {
			break
		}
		if l != "" {
			said = append([]string{l}, said...)
		}
	}
	if at+1 < len(lines) && strings.HasPrefix(lines[at+1], " ") {
		// "installed <name> package post-installation script subprocess
		// returned error exit status 1": the package is known already.
		why := strings.TrimSpace(lines[at+1])
		if _, rest, ok := strings.Cut(why, " package "); ok {
			why = rest
		}
		said = append(said, why)
	}
	// A reason takes of these as much as it has room for, from the end:
	// the last words are the ones that say what went wrong.
	return strings.Join(said, "; ")
}

// dpkgOwnLine reports whether a line an install printed is dpkg's or apt's
// own, which marks where a package's script began to speak.
func dpkgOwnLine(l string) bool {
	for _, start := range []string{"Setting up ", "Unpacking ", "Preparing to unpack ", "Processing triggers for ", "Selecting previously unselected ", "Removing ", "Purging ", "(Reading database", "dpkg: ", "Errors were encountered"} {
		if strings.HasPrefix(l, start) {
			return true
		}
	}
	return false
}

// dpkgVouches reads what dpkg-query printed: a package's name, with its
// architecture after a colon where it is installed for several, its
// version and its state, separated by tabs.
func dpkgVouches(out string, asked []model.Update) map[string]vouched {
	type record struct{ version, state string }
	have := map[string]record{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimRight(line, "\r"), "\t")
		if len(f) != 3 || f[0] == "" {
			continue
		}
		have[f[0]] = record{f[1], f[2]}
		// An update is named with or without the architecture.
		if name, _, withArch := strings.Cut(f[0], ":"); withArch {
			if _, taken := have[name]; !taken {
				have[name] = record{f[1], f[2]}
			}
		}
	}
	found := map[string]vouched{}
	for _, u := range asked {
		r, ok := have[u.Name]
		switch {
		case !ok || r.state == "not-installed" || r.state == "config-files":
			found[u.Name] = vouched{why: "dpkg no longer has this package installed"}
		case r.state != "installed":
			found[u.Name] = vouched{why: "dpkg has this package at " + r.version + " as " + r.state + ": its installation did not finish. On the machine: dpkg --configure -a"}
		case u.Target != "" && debCompare(r.version, u.Target) < 0:
			found[u.Name] = vouched{why: "dpkg has this package installed at " + r.version + ", not at " + u.Target}
		default:
			found[u.Name] = vouched{there: true}
		}
	}
	return found
}

// The kinds that install rpm packages ask the rpm database. rpm keeps no
// state between unpacked and installed: its manual says a script that
// fails before a package is put on stops that package and nothing else,
// and that rpm "cannot undo or roll back a transaction", so a package
// whose script failed afterward is installed all the same. A package in
// the database at the version asked for is therefore installed, and the
// script's failure stays in what the install said.
func (p dnfProvider) Confirm(ctx context.Context, asked []model.Update) map[string]vouched {
	return rpmVouches(rpmInstalled(ctx, p.x, rpmNameArch), asked)
}

func (p yumProvider) Confirm(ctx context.Context, asked []model.Update) map[string]vouched {
	return rpmVouches(rpmInstalled(ctx, p.x, rpmNameArch), asked)
}

func (p zypperProvider) Confirm(ctx context.Context, asked []model.Update) map[string]vouched {
	return rpmVouches(rpmInstalled(ctx, p.x, rpmName), asked)
}

// rpmVouches compares what the rpm database has with what was asked for.
// With nothing read from the database, it speaks for nothing. Versions it
// cannot compare it does not speak for either.
func rpmVouches(installed map[string]string, asked []model.Update) map[string]vouched {
	said := map[string]vouched{}
	if len(installed) == 0 {
		return said
	}
	for _, u := range asked {
		have, ok := installed[u.Name]
		if !ok {
			said[u.Name] = vouched{why: "rpm no longer has this package installed"}
			continue
		}
		d, answered := support.RpmCompare(have, u.Target)
		switch {
		case !answered:
		case d < 0:
			said[u.Name] = vouched{why: "rpm has this package installed at " + have + ", not at " + u.Target}
		default:
			said[u.Name] = vouched{there: true}
		}
	}
	return said
}

// A container's update is there when a container of that name is running
// on the new image. A replacement that failed can leave the name with no
// container at all, when the old one could not be put back, or with one
// that is not running; neither is in a scan, which lists running
// containers, and neither is an installed update.
func (p containerProvider) Confirm(ctx context.Context, asked []model.Update) map[string]vouched {
	said := map[string]vouched{}
	d, err := NewDocker(ctx, p.sock)
	if err != nil {
		return said
	}
	for _, u := range asked {
		c, err := d.Inspect(ctx, u.Name)
		if v, can := containerVouches(c, err, u.Target); can {
			said[u.Name] = v
		}
	}
	return said
}

// onTag reports whether a container was made from that tag, which is what
// an update that follows version tags is named by.
func onTag(c *Container, tag string) bool {
	image, _ := c.Config["Image"].(string)
	return image != "" && ParseRef(image).Tag == tag
}

// containerVouches judges one container from what the engine answered for
// its name. The second result is false when the engine gave no answer to
// judge by.
func containerVouches(c *Container, err error, target string) (vouched, bool) {
	var api *apiError
	switch {
	case errors.As(err, &api) && api.Status == 404:
		return vouched{why: "there is no container of this name any more: the new one did not start and the old one was not put back. A container named after it with -patchbreech-old at the end, if there is one, is the old one"}, true
	case err != nil:
		return vouched{}, false
	case !c.State.Running:
		return vouched{why: "the container of this name is not running"}, true
	case target != "" && short(c.Image) != target && !onTag(c, target):
		return vouched{why: "the container of this name is running on image " + short(c.Image) + ", not on " + target}, true
	}
	return vouched{there: true}, true
}
