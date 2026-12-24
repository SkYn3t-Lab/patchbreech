// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
)

// Only the end of a long output is kept.
func TestTheEndOfWhatIsPrintedIsKept(t *testing.T) {
	var p hostos.PrintedEnd
	for i := 0; i < 4000; i++ {
		fmt.Fprintf(&p, "line %d of many\n", i)
	}
	got := p.String()
	if len(got) != hostos.PrintedMost || !strings.HasSuffix(got, "line 3999 of many\n") {
		t.Errorf("%d characters kept, ending %q", len(got), got[len(got)-20:])
	}
}
