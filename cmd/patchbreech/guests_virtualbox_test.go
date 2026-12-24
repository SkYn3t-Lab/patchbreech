// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

const boxNumber = "0f9b2a3c-1d2e-4f50-8a6b-7c8d9e0f1a2b"

func TestTheGuestsOfVirtualBox(t *testing.T) {
	all, err := parseGuests("vmware\tV:\\b\\b.vmx\r\n" +
		"virtualbox\tPC\\ann\t\"C:\\Program Files\\Oracle\\VirtualBox\\VirtualBoxVM.exe\" --comment \"web one\" --startvm " + boxNumber + " --no-startvm-errormsgbox\r\n" +
		"virtualbox\tPC\\ann\t\"C:\\Program Files\\Oracle\\VirtualBox\\VirtualBoxVM.exe\" --comment \"web one\" --startvm " + boxNumber + " --no-startvm-errormsgbox\r\n" +
		"virtualbox\tPC\\ben\tC:\\VBoxHeadless.exe --startvm {" + strings.ToUpper(boxNumber) + "} --vrde config\r\ndone\r\n")
	want := []guest{{Kind: "vmware", Name: `V:\b\b.vmx`}, {Kind: "virtualbox", Name: "web one", ID: boxNumber, Owner: `PC\ann`}, {Kind: "virtualbox", Name: boxNumber, ID: boxNumber, Owner: `PC\ben`}}
	if err != nil || !reflect.DeepEqual(all, want) {
		t.Errorf("found %+v, %v", all, err)
	}
	// One whose number or owner is not known cannot be shut down, so the
	// machine is not restarted.
	for _, line := range []string{"PC\\ann\tVBoxHeadless.exe --startvm web", "\tVBoxHeadless.exe --startvm " + boxNumber} {
		if _, err := parseGuests("virtualbox\t" + line + "\ndone\n"); !errors.Is(err, errGuestUnknown) {
			t.Errorf("%q: %v", line, err)
		}
	}
}

func TestWhatVirtualBoxIsTold(t *testing.T) {
	var told []string
	m := boxManage(func(_ context.Context, owner string, args ...string) (string, error) {
		told = append(told, owner+": "+strings.Join(args, " "))
		return "name=\"web\"\nmacaddress1=\"080027AB12CD\"\ncableconnected1=\"on\"\nmacaddress2=\"080027000001\"\n", nil
	})
	g := guest{Kind: "virtualbox", Name: "web", ID: boxNumber, Owner: "1000"}
	ctx := context.Background()
	if err := errors.Join(m.stop(ctx, g), m.start(ctx, g)); err != nil {
		t.Fatal(err)
	}
	if cards, err := m.cards(ctx, g); err != nil || !reflect.DeepEqual(cards, []string{"08:00:27:ab:12:cd", "08:00:27:00:00:01"}) {
		t.Errorf("cards %v, %v", cards, err)
	}
	want := []string{"1000: controlvm " + boxNumber + " acpipowerbutton", "1000: startvm " + boxNumber + " --type headless", "1000: showvminfo " + boxNumber + " --machinereadable"}
	if !reflect.DeepEqual(told, want) {
		t.Errorf("told %q", told)
	}
}
