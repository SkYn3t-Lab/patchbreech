// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package hostos

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

var (
	advapi32           = syscall.NewLazyDLL(filepath.Join(os.Getenv("SystemRoot"), "System32", "advapi32.dll"))
	descriptorFromText = advapi32.NewProc("ConvertStringSecurityDescriptorToSecurityDescriptorW")
)

// onlyOurs gives a folder and all that is put into it to the system, to
// administrators and to whoever made it, and takes over nothing from the
// folder around it.
const onlyOurs = "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;OW)"

// PrivateFolder makes an empty folder that nobody without the machine's full
// rights can put anything into. Everybody who signs in can add files to a
// folder made the usual way in the system's folder for temporary files, and
// an installer started from there would take a library lying beside it.
func PrivateFolder() (string, error) {
	text, err := syscall.UTF16PtrFromString(onlyOurs)
	if err != nil {
		return "", err
	}
	var descriptor uintptr
	if done, _, err := descriptorFromText.Call(uintptr(unsafe.Pointer(text)), 1, uintptr(unsafe.Pointer(&descriptor)), 0); done == 0 {
		return "", os.NewSyscallError("ConvertStringSecurityDescriptorToSecurityDescriptor", err)
	}
	defer syscall.LocalFree(syscall.Handle(descriptor))
	access := syscall.SecurityAttributes{SecurityDescriptor: descriptor}
	access.Length = uint32(unsafe.Sizeof(access))
	dir := filepath.Join(os.TempDir(), "patchbreech-"+rand.Text())
	name, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return "", err
	}
	// It fails for a folder that is there, so nobody can have made it first.
	if err := syscall.CreateDirectory(name, &access); err != nil {
		return "", &os.PathError{Op: "mkdir", Path: dir, Err: err}
	}
	return dir, nil
}
