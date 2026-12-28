// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build !windows

package guests

import (
	"context"
	"strings"
	"testing"
)

type psSays string

func (p psSays) Run(_ context.Context, name string, args ...string) (string, error) {
	return string(p), nil
}

func TestTheGuestsOfVirtualBoxAmongProcesses(t *testing.T) {
	was, virsh := hasVirtualBox, hasVirsh
	t.Cleanup(func() { hasVirtualBox, hasVirsh = was, virsh })
	hasVirtualBox, hasVirsh = func() bool { return true }, func() bool { return false }
	ps := psSays("    0 /sbin/init splash\n 1000 /usr/lib/virtualbox/VBoxHeadless --comment web one --startvm " + boxNumber + " --vrde config\n" +
		" 1000 grep VBoxHeadless --startvm " + boxNumber + "\n 1000 /usr/lib/virtualbox/VBoxSVC --auto-shutdown\n")
	all, err := unixGuests{x: ps}.running(context.Background())
	if err != nil || len(all) != 1 || all[0].Owner != "1000" || all[0].Name != "web one" || all[0].ID != boxNumber {
		t.Errorf("found %+v, %v", all, err)
	}
	hasVirtualBox = func() bool { return false }
	if all, err := (unixGuests{x: ps}).running(context.Background()); err != nil || len(all) != 0 {
		t.Errorf("without VirtualBox: %+v, %v", all, err)
	}
	if _, err := boxManageAs(context.Background(), "ann", "list"); err == nil || !strings.Contains(err.Error(), "ann") {
		t.Errorf("an account that is no number: %v", err)
	}
}
