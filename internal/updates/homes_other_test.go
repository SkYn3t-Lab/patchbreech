// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build !windows

package updates

import (
	"slices"
	"testing"
)

func TestHomesIn(t *testing.T) {
	got := homesIn("root:x:0:0:root:/root:/bin/bash\ndaemon:x:1:1::/usr/sbin:/usr/sbin/nologin\nann:x:1000:1000:Ann,,,:/home/ann:/bin/bash\nnobody:x:65534:65534::/nonexistent:/usr/sbin/nologin\nodd:x:1001:1001::/:/bin/sh\nbroken\n")
	if !slices.Equal(got, []string{"/root", "/home/ann"}) {
		t.Errorf("got %q", got)
	}
}
