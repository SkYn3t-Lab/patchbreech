// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// Every text a kind can give for an update it will not install arrives at
// a portal whole. A portal keeps 255 characters of it, and the words that
// say what to do stand at the end: winget's were released 292 characters
// long and reached a device's page cut off in the middle of them. Where a
// text has a package's name set into it, the name here is 60 characters
// and the version beside it 40: longer than nearly any real one, and the
// limit is the portal's, so a text has to fit with that much set in.
func TestEveryReasonAnUpdateIsNotOfferedArrivesWhole(t *testing.T) {
	name, version := strings.Repeat("a-long-name-", 5), strings.Repeat("1.2.3-4+", 5)
	if len(name) != 60 || len(version) != 40 {
		t.Fatalf("the name has %d characters and the version %d", len(name), len(version))
	}
	texts := map[string]string{
		"apt, kept back":                    AptKeptBack,
		"pacman, ignored":                   pacmanIgnored,
		"container, started from an ID":     containerNoTag,
		"container, pinned by digest":       ContainerPinned,
		"container, report-only":            containerReportOnly,
		"container, another hangs on it":    containerRidden(name),
		"Homebrew, pinned":                  brewPinned(name),
		"winget, not offered by the module": wingetHeld,
		"winget, identifier shortened":      wingetCutShort,
		"container, across a major version": containerMigration("17.10-alpine3.21 to 18.10-alpine3.22"),
		"container, built by hand":          containerBuiltByHand,
		"container, in no registry":         containerNowhere,
		"container, no Compose file":        containerNoComposeFile,
		"container, no build":               containerNoBuild,
		"container, built from an address":  containerRemoteBuild,
		"container, Git not watched":        containerGitUnwatched,
		"container, built from nothing":     containerFromScratch,
		"container, its base pinned":        containerBasePinned,
		"the agent itself, put back":        selfPutBack,
		"the agent itself, from a package":  selfPackaged,
		"checkout, changed by hand":         gitChanged,
		"checkout, on no version":           gitNoVersion,
		"a lockfile's library":              lockfileReason,
		"held on the portal":                model.Hold{Pattern: strings.Repeat("p", model.HeldLong), Why: strings.Repeat("w", model.HeldLong)}.Says(strings.Repeat("p", model.HeldLong), "1"),
		"held to another device's version":  model.Hold{Pattern: "p", Why: strings.Repeat("w", model.HeldLong), LimitName: strings.Repeat("n", model.HeldLong), LimitDevice: "d", LimitVersion: "1." + strings.Repeat("1", 200), LimitOn: strings.Repeat("o", 255)}.Says("p", "latest"),
		"phone, for its model":              managedAppleModel("iPadOS", version),
		"phone, for every model":            managedAppleEvery("iPadOS", version, "27"),
		"Chromebook":                        managedChrome(version),
		"OpenWrt, a newer release":          openwrtByImage,
		"OpenBSD, a newer release":          openbsdReleaseByHand,
		"OPNsense, a newer series":          opnsenseReleaseByHand,
		"NixOS built from a flake":          nixosFlakeByHand,
		"OpenWrt, and a newer series":       openwrtAndStable(openwrtByImage, "25.12.10"),
		"OpenWrt, from the device itself":   openwrtAndStable(openwrtByAnother, "25.12.10"),
	}
	// A package whose installation did not finish: dpkg's, in each state it
	// has for one, and apk's, with and without the words apk puts before it.
	for state := range dpkgNotWhole {
		found := dpkgStates(name + "\t" + version + "\t" + state + "\n")
		if found[name].Blocked == "" {
			t.Fatalf("dpkg's state %s gave no reason", state)
		}
		texts["dpkg, "+state] = found[name].Blocked
	}
	for label, before := range map[string]string{"apk, broken": "", "apk, broken and not to be had": "[APK unavailable, skipped] "} {
		found := parseApkBroken("(1/1) " + before + "Reinstalling " + name + " (" + version + ")\n")
		if len(found) != 1 {
			t.Fatalf("%s: read %d packages", label, len(found))
		}
		texts[label] = found[0].Blocked
	}
	if len(texts) != 34+len(dpkgNotWhole)+2 {
		t.Fatalf("%d texts gathered", len(texts))
	}
	for label, words := range texts {
		if kept := text.ClipWords(words, BlockedMost); kept != words {
			t.Errorf("%s: a portal keeps %d of its %d characters, ending %q:\n%s", label, len(kept), len(words), kept[len(kept)-40:], words)
		}
	}

	// A new reason has to be given a name and added above, not written
	// where it is used, or this test would pass without having seen it.
	inline := regexp.MustCompile(`Blocked\s*(:|=|:=)\s*"`)
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) < 50 {
		t.Fatalf("the program's files were not found: %d, %v", len(files), err)
	}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		source, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(source), "\n") {
			if inline.MatchString(line) {
				t.Errorf("%s line %d writes a reason where it is used; name it and add it to this test: %s", file, i+1, strings.TrimSpace(line))
			}
		}
	}
}

// Words that are too long for a portal, from an agent older than this
// rule or from another program, are never cut without saying so: what is
// kept ends with three dots, within the limit, and no character is cut in
// two. Words that fit are left exactly as they are.
func TestWordsAreNeverCutWithoutSayingSo(t *testing.T) {
	if got := text.ClipWords("short", 255); got != "short" {
		t.Errorf("words that fit became %q", got)
	}
	exact := strings.Repeat("x", 255)
	if got := text.ClipWords(exact, 255); got != exact {
		t.Error("words of exactly the limit were changed")
	}
	long := strings.Repeat("word ", 80)
	got := text.ClipWords(long, 255)
	if len(got) != 255 || !strings.HasSuffix(got, " ...") || !strings.HasPrefix(long, strings.TrimSuffix(got, " ...")) {
		t.Errorf("long words were kept as %d characters ending %q", len(got), got[len(got)-12:])
	}
	// Two bytes to a character: the cut falls between characters.
	accented := strings.Repeat("\u00e9", 200)
	got = text.ClipWords(accented, 255)
	if len(got) > 255 || len(got) < 252 || !utf8.ValidString(got) || !strings.HasSuffix(got, " ...") {
		t.Errorf("accented words were kept as %d bytes, valid: %v, ending %q", len(got), utf8.ValidString(got), got[len(got)-8:])
	}
	// The released words of winget's held-back update, as an agent before
	// this one sends them: a reader now sees that some are missing.
	old := "winget lists a newer version and does not offer it on this machine: the package is pinned, or asks to be updated only when named, or was installed in a way winget's installer for it does not match. It may update itself. To update it by hand, on the machine: winget upgrade, naming the package"
	if got := text.ClipWords(old, BlockedMost); len(got) != BlockedMost || !strings.HasSuffix(got, " ...") {
		t.Errorf("an older agent's words are kept as %q", got)
	}

	// A portal takes an update's reason in at two places, a device's own
	// report and the report of a device it looks after, and both cut it
	// this way and no other.
	source, err := os.ReadFile("../portal/portal.go")
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(source), "text.ClipWords(u.Blocked, updates.BlockedMost)"); n != 2 || strings.Contains(string(source), "clip(u.Blocked") {
		t.Errorf("internal/portal/portal.go cuts an update's reason the saying way in %d places, want 2 and no other way", n)
	}
}
