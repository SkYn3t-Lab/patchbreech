// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

type searched struct{ n int }

func (s *searched) Run(context.Context, string, ...string) (string, error) {
	s.n++
	row := func(id, title, sort string) string {
		return strings.Join([]string{id, "False", "KB1", "", "", "0", "False", title, sort}, "\t")
	}
	return row("aaaaaaaa-1", "An update", "") + "\r\n" + row("bbbbbbbb-2", "A driver", "driver") + "\r\n" + row("cccccccc-3", "A preview", "optional") + "\r\n", nil
}

func TestWindowsUpdatesAreSortedIntoThreeKindsFromOneSearch(t *testing.T) {
	x := &searched{}
	a, b, c := windowsUpdateKinds(x, "")
	for round := 1; round <= 2; round++ {
		for _, one := range []struct {
			p    winUpdateProvider
			name string
		}{{a, "An update"}, {b, "A driver"}, {c, "A preview"}} {
			got, err := one.p.Scan(context.Background())
			if err != nil || len(got) != 1 || got[0].Name != one.name || got[0].Provider != one.p.Name() {
				t.Errorf("%s: %+v %v", one.p.Name(), got, err)
			}
		}
		if x.n != round {
			t.Errorf("%d searches after %d scans of all three", x.n, round)
		}
	}
	if !model.IsWindowsUpdate(b.Name()) || b.Name() != model.WindowsDriverKind {
		t.Error("the driver kind is not one of Windows Update's")
	}
}
