// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build windows || linux || freebsd || darwin

package home

import (
	"os"
	"path/filepath"

	"github.com/SkYn3t-Lab/patchbreech/internal/window"
)

// inWindow shows the page in a window of this program's own until it is
// closed, and says whether it did. The first run has a smaller one, which
// grows when it is done.
func inWindow(address string, small, first bool, full func()) (bool, error) {
	folder, err := os.UserCacheDir() // on Windows the account's own, not roaming, folder
	if err != nil {
		return false, err
	}
	folder = filepath.Join(folder, "patchbreech", "window")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return false, err
	}
	icon, _ := web.ReadFile("web/icon-calm.ico")
	o := window.Options{Name: "home", Title: "patchbreech", Address: address, Folder: folder, Icon: icon, Width: 1280, Height: 860}
	if first {
		o.Grown = [2]int{o.Width, o.Height}
		o.Width, o.Height = 960, 640
	}
	if small {
		o.Name, o.Width, o.Height, o.Corner = "small", 400, 760, true
		o.Said = func(word string) {
			if word == "full" {
				full()
			}
		}
	}
	err = window.Open(o)
	return err == nil, err
}
