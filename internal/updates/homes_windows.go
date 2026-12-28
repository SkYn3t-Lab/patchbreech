// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build windows

package updates

import (
	"syscall"
	"unsafe"
)

// homeFolders are those of the people with a profile on this computer.
func homeFolders() []string {
	people, err := Everybody()
	if err != nil {
		return nil
	}
	var all []string
	for _, who := range people {
		if dir := profileFolder(who.SID); dir != "" {
			all = append(all, dir)
		}
	}
	return all
}

// profileFolder is where Windows keeps somebody's profile.
func profileFolder(sid string) string {
	path, err := syscall.UTF16PtrFromString(profileList + `\` + sid)
	if err != nil {
		return ""
	}
	var key syscall.Handle
	if syscall.RegOpenKeyEx(syscall.HKEY_LOCAL_MACHINE, path, 0, syscall.KEY_READ, &key) != nil {
		return ""
	}
	defer syscall.RegCloseKey(key)
	name, _ := syscall.UTF16PtrFromString("ProfileImagePath")
	var kind uint32
	var value [1024]uint16
	n := uint32(len(value) * 2)
	if syscall.RegQueryValueEx(key, name, nil, &kind, (*byte)(unsafe.Pointer(&value[0])), &n) != nil {
		return ""
	}
	return syscall.UTF16ToString(value[:])
}
