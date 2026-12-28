// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build windows

package updates

import (
	"fmt"
	"syscall"
	"unsafe"
)

var indirectString = syscall.NewLazyDLL(System32("shlwapi.dll")).NewProc("SHLoadIndirectString")

// readText reads a text of a packaged application out of its file of texts.
func readText(address string) (string, error) {
	from, err := syscall.UTF16PtrFromString(address)
	if err != nil {
		return "", err
	}
	var to [512]uint16
	if r, _, _ := indirectString.Call(uintptr(unsafe.Pointer(from)), uintptr(unsafe.Pointer(&to[0])), uintptr(len(to)), 0); r != 0 {
		return "", fmt.Errorf("Windows has no such text: 0x%08x", uint32(r))
	}
	return syscall.UTF16ToString(to[:]), nil
}
