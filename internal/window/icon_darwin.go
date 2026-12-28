// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package window

import (
	_ "embed"
	"errors"
	"os/exec"
)

// The icon in the menu bar is an NSStatusItem, held by osascript as the window
// is (open_darwin.go). See icon_darwin.js.
//
//go:embed icon_darwin.js
var iconScript string

// ShowIcon shows the icon until its menu takes it away, Watch says so, or the
// session ends. A second one of an account ends at once.
func ShowIcon(t Tray) error {
	at, err := socketOf("icon")
	if err != nil {
		return err
	}
	if tellRunning(at, "") == nil {
		return nil // there is one in the menu bar already
	}
	if l, err := listenAt(at, func(string) {}); err == nil {
		defer l.Close()
	}
	// The largest picture, which the menu bar draws small; a notification
	// of a script has no picture of its own.
	return runIcon(exec.Command(osascript, "-l", "JavaScript", "-e", iconScript), t, func(ico []byte) (any, error) {
		p, err := pngs(ico)
		if err != nil || len(p) == 0 {
			return nil, errors.New("this icon has no picture")
		}
		largest := p[0]
		for _, one := range p {
			if len(one) > len(largest) {
				largest = one
			}
		}
		return largest, nil
	}, nil)
}
