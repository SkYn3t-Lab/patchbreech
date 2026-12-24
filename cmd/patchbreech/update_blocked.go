// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import "github.com/SkYn3t-Lab/patchbreech/internal/text"

// The words a kind gives for an update it reports and will not install:
// why not, and where there is something a person can do, what. A portal
// keeps blockedMost characters of them, so each has to say all of it within
// that, with a long name set in where it carries one; a test puts every one
// of them through the portal's own cut. winget's two, and those of a
// package whose installation did not finish, stand with their kinds.
const (
	aptKeptBack            = "kept back: installing it would add or remove other packages"
	pacmanIgnored          = "ignored: this machine is set never to upgrade it"
	containerNoTag         = "started from an image ID, which names no tag to follow"
	containerPinned        = "pinned by digest; the pin has to be moved by hand"
	containerReportOnly    = "report-only by its own label"
	containerNoPull        = "its Watchtower label no-pull says that no image is to be pulled for it; the label patchbreech.enable=true has it updated all the same"
	containerBuiltByHand   = "built on this machine and not by Compose, so nothing says how to build it again"
	containerNowhere       = "its registry does not have it, or says so only after a sign-in; if it was built on this machine, that was not by Compose, so nothing says how to build it again"
	containerNoComposeFile = "built on this machine, and the Compose file it came from is no longer there"
	containerNoBuild       = "built on this machine, and its Compose service no longer says how"
	containerRemoteBuild   = "built from an address and not from a folder on this machine, so its Dockerfile cannot be read here"
	containerFromScratch   = "built on this machine from nothing (FROM scratch), so there is no image under it to follow"
	containerBasePinned    = "the image it is built on is pinned by digest in its Dockerfile; the pin has to be moved by hand"
	selfPutBack            = "it was installed and did not reach the portal, so the version before was put back; it is tried again after a day"
	selfPackaged           = "installed as a package, so its next version comes as a package too"
	containerHook          = "it has a Watchtower label with a command to run around an update, which patchbreech does not run; the label patchbreech.enable=true has it updated without the command"
)

// brewPinned is said of a formula Homebrew is told to leave as it is.
func brewPinned(name string) string {
	return "pinned in Homebrew: brew unpin " + name + " lets it be upgraded"
}

// blockedMost is how much a portal keeps of why an update is not offered.
const blockedMost = 255

// clipWords holds words written for a person to a number of bytes, as clip
// does, and never cuts them without saying so: what is kept of words that
// were too long ends with three dots, inside the limit, so that a reader
// knows some are missing. It cuts between characters, not inside one.
func clipWords(s string, n int) string {
	const more = " ..."
	if len(s) <= n {
		return s
	}
	if n <= len(more) {
		return text.Clip(s, n)
	}
	cut := n - len(more)
	// A byte that continues a character is not where one begins.
	for cut > 0 && s[cut]&0xC0 == 0x80 {
		cut--
	}
	return s[:cut] + more
}
