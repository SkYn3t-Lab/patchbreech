// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package agent

import (
	"flag"
	"io"
	"testing"
)

// A command line an older version wrote is still understood, in each of the
// forms the flag package takes a switch in.
func TestACommandLineOfAnOlderVersionStillStarts(t *testing.T) {
	for _, line := range [][]string{{"--no-compliance"}, {"-no-compliance"}, {"--no-compliance=true"}, {"--no-compliance=false"}} {
		f := flag.NewFlagSet("agent", flag.ContinueOnError)
		f.SetOutput(io.Discard)
		olderFlags(f)
		if err := f.Parse(line); err != nil {
			t.Errorf("%v: %v", line, err)
		}
	}
}
