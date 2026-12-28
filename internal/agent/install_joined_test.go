// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package agent

import (
	"context"
	"os/exec"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// Over SSH the far shell joins the outputs, after the command's words and
// outside every quote. The line made for the far side is given here to a
// real shell, as the far side would run it: a word with both kinds of
// quote, a dollar sign, a backslash and spaces arrives as it was given,
// joined or not, and joined, what the command writes to standard error
// comes back on standard output, in its place.
func TestTheFarShellJoinsWithoutTouchingTheCommandsWords(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("needs sh")
	}
	const word = `it's "quoted" $HOME \ $(id) and  two spaces; echo more`
	for _, sudo := range []bool{false} {
		s := SSH{Target{Name: "web-01", SSH: "admin@192.0.2.1", Sudo: sudo}}
		plain, together := s.far(context.Background(), "printf", "%s\n", word), s.far(updates.Joined(context.Background()), "printf", "%s\n", word)
		if together != plain+" 2>&1" || plain != s.command("printf", "%s\n", word) {
			t.Errorf("the far line is %q joined and %q apart", together, plain)
		}
		for _, line := range []string{plain, together} {
			out, err := exec.Command("sh", "-c", line).Output()
			if err != nil || string(out) != word+"\n" {
				t.Errorf("%q gave %q, %v", line, out, err)
			}
		}
		both := s.far(updates.Joined(context.Background()), "sh", "-c", `echo "to $1"; echo 'to error' >&2; echo after`, "sh", "output")
		out, err := exec.Command("sh", "-c", both).Output()
		if err != nil || string(out) != "to output\nto error\nafter\n" {
			t.Errorf("joined on the far side: %q, %v", out, err)
		}
	}
	// With sudo the joining still stands last, after the quoted words.
	withSudo := SSH{Target{Name: "web-01", SSH: "admin@192.0.2.1", Sudo: true}}.far(updates.Joined(context.Background()), "apt-get", "-y", "install", word)
	if !strings.HasPrefix(withSudo, "sudo -n env ") || !strings.HasSuffix(withSudo, quote(word)+" 2>&1") {
		t.Errorf("with sudo the far line is %q", withSudo)
	}
}
