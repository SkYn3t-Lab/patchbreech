// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package guests

import (
	"slices"
	"strings"
)

// libvirtSystem is the libvirt whose guests are the machine's own.
const libvirtSystem = "qemu:///system"

// parseGuests reads the lines "vmware", a tab and the .vmx file, and
// "virtualbox", the account and the command line of a guest's process, ended
// by a line "done". A line "boxes" is an account whose guests VirtualBox has
// to be asked for (boxManage.named). A line "unknown" is a guest of another
// kind.
func parseGuests(out string) ([]guest, error) {
	var all []guest
	done := false
	for _, line := range strings.Split(out, "\n") {
		kind, name, _ := strings.Cut(strings.TrimRight(line, "\r"), "\t")
		switch {
		case kind == "done":
			done = true
		case kind == "unknown":
			return nil, errGuestUnknown
		case kind == "vmware" && name != "":
			all = append(all, guest{Kind: kind, Name: name})
		case kind == "boxes" && name != "":
			if g := (guest{Kind: "virtualbox", Owner: name}); !slices.Contains(all, g) {
				all = append(all, g)
			}
		case kind == "virtualbox":
			owner, line, _ := strings.Cut(name, "\t")
			g, ok := boxGuest(line, owner)
			if !ok || owner == "" {
				return nil, errGuestUnknown
			}
			if !slices.Contains(all, g) {
				all = append(all, g)
			}
		}
	}
	if !done {
		return nil, errGuestsCutShort
	}
	return all, nil
}
