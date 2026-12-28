// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"os/exec"
	"strings"
	"testing"
)

// A container's list is its packages. What stands in /usr/local/bin and
// /opt of a container is what its image was built to hold, and is not
// listed as put there by hand: the script is told that it runs inside one.
// A full pass found the list of an Ubuntu container one longer than dpkg's.
func TestWhatAnImageHoldsIsNotListedAsPutByHand(t *testing.T) {
	if !strings.Contains(insidePrelude, "inside_container=1\n") || !strings.Contains(inventoryScript, `[ -n "${inside_container:-}" ] && asks=`) {
		t.Fatal("the script inside a container is no longer told that it is one, in the words the inventory's script reads")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh on this machine")
	}
	// On this machine itself: with the word, no line of the kind file,
	// whatever stands in those folders here.
	out, _ := exec.Command(sh, "-c", insidePrelude+inventoryScript).Output()
	if !strings.Contains(string(out), "\n") {
		t.Fatalf("the script printed nothing: %q", out)
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "pkg\t"+KindFile+"\t") {
			t.Errorf("listed inside a container: %s", line)
		}
	}
}
