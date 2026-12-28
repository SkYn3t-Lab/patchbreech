// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

// The words a kind gives for an update it reports and will not install:
// why not, and where there is something a person can do, what. A portal
// keeps BlockedMost characters of them, so each has to say all of it within
// that, with a long name set in where it carries one; a test puts every one
// of them through the portal's own cut. winget's two, and those of a
// package whose installation did not finish, stand with their kinds.
const (
	AptKeptBack            = "kept back: installing it would add or remove other packages"
	pacmanIgnored          = "ignored: this machine is set never to upgrade it"
	containerNoTag         = "started from an image ID, which names no tag to follow"
	ContainerPinned        = "pinned by digest; the pin has to be moved by hand"
	containerReportOnly    = "report-only by its own label"
	containerBuiltByHand   = "built on this machine and not by Compose, so nothing says how to build it again"
	containerNowhere       = "its registry does not have it, or says so only after a sign-in; if it was built on this machine, that was not by Compose, so nothing says how to build it again"
	containerNoComposeFile = "built on this machine, and the Compose file it came from is no longer there"
	containerNoBuild       = "built on this machine, and its Compose service no longer says how"
	containerGitUnwatched  = "built from a Git repository, which is watched only with the label patchbreech.git-watch=true or the option --git"
	containerRemoteBuild   = "built from an address and not from a folder on this machine, so its Dockerfile cannot be read here"
	containerFromScratch   = "built on this machine from nothing (FROM scratch), so there is no image under it to follow"
	containerBasePinned    = "the image it is built on is pinned by digest in its Dockerfile; the pin has to be moved by hand"
	selfPutBack            = "it was installed and did not reach the portal, so the version before was put back; it is tried again after a day"
	selfPackaged           = "installed as a package, so its next version comes as a package too"
)

// containerRidden is said of a container that another one, which is left out
// of updates, has to be made again with.
func containerRidden(by string) string {
	return "it cannot be replaced alone: " + by + " uses its network or is linked to it, and is left out of updates"
}

// brewPinned is said of a formula Homebrew is told to leave as it is.
func brewPinned(name string) string {
	return "pinned in Homebrew: brew unpin " + name + " lets it be upgraded"
}

// BlockedMost is how much a portal keeps of why an update is not offered.
const BlockedMost = 255
