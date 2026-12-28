// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package guests

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const testVmx = `.encoding = "windows-1252"
displayName = "web"
ethernet0.present = "TRUE"
ethernet0.addressType = "generated"
ethernet0.generatedAddress = "00:0C:29:00:53:01"
ethernet0.generatedAddressOffset = "0"
ethernet1.addressType = "static"
ethernet1.address = "00:50:56:00:53:02"
uuid.bios = "56 4d 00 0c 29 00 53 01-00 00 00 00 00 00 00 00"
`

// madeUpGuests is a host whose list of guests is made up.
type madeUpGuests struct {
	guestHost
	all []guest
	err error
}

func (m madeUpGuests) running(context.Context) ([]guest, error) { return m.all, m.err }

type virshSays string

func (v virshSays) Run(context.Context, string, ...string) (string, error) { return string(v), nil }

func TestTheCardsOfAGuest(t *testing.T) {
	file := filepath.Join(t.TempDir(), "web.vmx")
	if err := os.WriteFile(file, []byte(testVmx), 0o600); err != nil {
		t.Fatal(err)
	}
	list := virshSays(` Interface   Type      Source    Model    MAC
-----------------------------------------------------------
 vnet3       bridge    br0       virtio   52:54:00:00:53:0A

`)
	got := Seen(context.Background(), list, madeUpGuests{all: []guest{{Kind: "vmware", Name: file}, {Kind: "libvirt", Name: "db"}, {Kind: "vmware", Name: file + ".gone"}}})
	if len(got) != 2 || got[0].Name != "web" || got[1].Name != "db" ||
		!slices.Equal(got[0].MACs, []string{"00:0c:29:00:53:01", "00:50:56:00:53:02"}) || !slices.Equal(got[1].MACs, []string{"52:54:00:00:53:0a"}) {
		t.Errorf("%+v", got)
	}
	if got := Seen(context.Background(), list, madeUpGuests{err: errGuestUnknown}); got != nil {
		t.Errorf("a list that could not be read: %+v", got)
	}
}
