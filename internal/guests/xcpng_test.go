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

type xe struct{ ran []string }

func (x *xe) Run(_ context.Context, name string, args ...string) (string, error) {
	if name == "sh" {
		return "11111111-2222-3333-4444-555555555555\n", nil
	}
	x.ran = append(x.ran, strings.Join(args, " "))
	if args[0] == "vm-param-get" {
		return "web server\n", nil
	}
	return "aaaaaaaa-2222-3333-4444-555555555555,bbbbbbbb-2222-3333-4444-555555555555\n", nil
}

func TestXcpGuests(t *testing.T) {
	x := &xe{}
	var h guestHost = xcpGuests{x}
	all, err := h.running(context.Background())
	if err != nil || len(all) != 2 || all[1].short() != "web server" {
		t.Fatalf("got %v, %v", all, err)
	}
	if err := h.stop(context.Background(), all[0]); err != nil || x.ran[len(x.ran)-1] != "vm-shutdown uuid=aaaaaaaa-2222-3333-4444-555555555555" {
		t.Errorf("ran %q: %v", x.ran, err)
	}
}
