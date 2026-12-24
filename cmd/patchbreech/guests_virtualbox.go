// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"regexp"
	"strings"
)

// VirtualBox. Its guests belong to the account that made them, and nobody
// else's VBoxManage knows of them. So those that run are found by their
// processes, and VBoxManage is run as the account each belongs to.
//
// A guest is told to shut down as by its power button, which any system
// answers that is set to. One that does not stays up, and the machine is
// then not restarted. It is started again without a window: the one it may
// have had was in somebody's session.

// boxManage runs VBoxManage as an account of this machine.
type boxManage func(ctx context.Context, owner string, args ...string) (string, error)

func (m boxManage) stop(ctx context.Context, g guest) error {
	_, err := m(ctx, g.Owner, "controlvm", g.ID, "acpipowerbutton")
	return err
}

func (m boxManage) start(ctx context.Context, g guest) error {
	_, err := m(ctx, g.Owner, "startvm", g.ID, "--type", "headless")
	return err
}

// boxCard is a network card in what "showvminfo --machinereadable" prints.
var boxCard = regexp.MustCompile(`(?m)^macaddress\d+="([0-9A-Fa-f]{12})"`)

func (m boxManage) cards(ctx context.Context, g guest) ([]string, error) {
	out, err := m(ctx, g.Owner, "showvminfo", g.ID, "--machinereadable")
	var all []string
	for _, found := range boxCard.FindAllStringSubmatch(out, -1) {
		var pairs []string
		for i := 0; i < 12; i += 2 {
			pairs = append(pairs, found[1][i:i+2])
		}
		all = append(all, strings.ToLower(strings.Join(pairs, ":")))
	}
	return all, err
}

var (
	boxID   = regexp.MustCompile(`(?i)--?startvm "?\{?([0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12})`)
	boxName = regexp.MustCompile(`--?comment (.*?) --?startvm`)
)

// boxGuest reads the command line of a guest's process. VirtualBox starts
// each with the guest's name as a comment and its number.
func boxGuest(line, owner string) (guest, bool) {
	id := boxID.FindStringSubmatch(line)
	if id == nil {
		return guest{}, false
	}
	g := guest{Kind: "virtualbox", ID: strings.ToLower(id[1]), Name: strings.ToLower(id[1]), Owner: owner}
	if name := boxName.FindStringSubmatch(line); name != nil {
		if s := strings.Trim(name[1], `" `); s != "" {
			g.Name = s
		}
	}
	return g, true
}
