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

var procNamedSecurityInfo = syscall.NewLazyDLL(System32("advapi32.dll")).NewProc("GetNamedSecurityInfoW")

// The accounts whose files may be run with the system account's rights: the
// system account, the Administrators group and Windows' own installer.
var trustedOwners = map[string]bool{"S-1-5-18": true, "S-1-5-32-544": true, "S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464": true}

// ownedByAdministrators refuses a file or folder somebody else owns, who
// could put anything in it.
func ownedByAdministrators(paths ...string) error {
	for _, path := range paths {
		name, err := syscall.UTF16PtrFromString(path)
		if err != nil {
			return err
		}
		var owner *syscall.SID
		var descriptor uintptr
		const fileObject, ownerInformation = 1, 1
		r, _, _ := procNamedSecurityInfo.Call(uintptr(unsafe.Pointer(name)), fileObject, ownerInformation,
			uintptr(unsafe.Pointer(&owner)), 0, 0, 0, uintptr(unsafe.Pointer(&descriptor)))
		if r != 0 {
			return fmt.Errorf("who owns %s could not be read: %w", path, syscall.Errno(r))
		}
		sid, err := owner.String()
		syscall.LocalFree(syscall.Handle(descriptor))
		if err != nil {
			return err
		}
		if !trustedOwners[sid] {
			return fmt.Errorf("%s belongs to the account %s and not to the Administrators group, so whoever that is could have put anything there. If it is meant to be there, an administrator can give it to the group with: takeown /a /r /f \"%s\"", path, sid, path)
		}
	}
	return nil
}
