// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package window

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

// identity is what Windows knows this program's windows, its icon beside the
// clock and its entry in the Start menu by as one application.
const identity = "SkYn3tLab.patchbreech"

var (
	setIdentity    = shell32.NewProc("SetCurrentProcessExplicitAppUserModelID")
	coCreate       = ole32.NewProc("CoCreateInstance")
	coUninitialize = ole32.NewProc("CoUninitialize")

	clsidShellLink   = guid{0x00021401, 0, 0, [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidShellLink     = guid{0x000214f9, 0, 0, [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidPersistFile   = guid{0x0000010b, 0, 0, [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidPropertyStore = guid{0x886d8eeb, 0x8cf2, 0x4446, [8]byte{0x8d, 0x02, 0xcd, 0xba, 0x1d, 0xbd, 0xcf, 0x99}}
)

// propertyKey is PROPERTYKEY, and appIdentity is System.AppUserModel.ID.
type propertyKey struct {
	set guid
	id  uint32
}

// appToast is System.AppUserModel.ToastActivatorCLSID. Windows keeps the
// notifications of an application whose entry has one. What it names is not
// there and need not be: a click opens an address instead (OpenedBy).
var (
	appIdentity = propertyKey{guid{0x9f4c2855, 0x9f79, 0x4b39, [8]byte{0xa8, 0xd0, 0xe1, 0xd4, 0x2d, 0xe1, 0xd5, 0xf3}}, 5}
	appToast    = propertyKey{appIdentity.set, 26}
	toastClass  = guid{0x3d0f8a5e, 0x6b1c, 0x4e27, [8]byte{0x9a, 0x44, 0x71, 0x0c, 0xb8, 0x5e, 0xd2, 0x96}}
)

// Identify tells Windows which application this process belongs to. It is
// called before the process shows anything.
func Identify() {
	id, _ := syscall.UTF16PtrFromString(identity)
	setIdentity.Call(uintptr(unsafe.Pointer(id)))
}

// Shortcut writes a shortcut to a program, with that program's own icon and
// this application's identity on it. Windows shows and keeps the notifications
// of an application it finds in the Start menu by its identity.
func Shortcut(file, program, arguments, words string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const apartment, inProcess = 2, 1
	if r, _, _ := coInitializeEx.Call(0, apartment); int32(r) >= 0 {
		defer coUninitialize.Call()
	}
	var link, store, saved *object
	if r, _, _ := coCreate.Call(uintptr(unsafe.Pointer(&clsidShellLink)), 0, inProcess, uintptr(unsafe.Pointer(&iidShellLink)), uintptr(unsafe.Pointer(&link))); int32(r) < 0 || link == nil {
		return fmt.Errorf("Windows made no shortcut: 0x%08x", uint32(r))
	}
	const query, release = 0, 2 // of every object
	defer link.call(release)
	const setDescription, setArguments, setIconLocation, setPath = 7, 11, 17, 20
	text := func(s string) uintptr {
		p, err := syscall.UTF16PtrFromString(s)
		if err != nil {
			p = new(uint16)
		}
		keep = append(keep, p)
		return uintptr(unsafe.Pointer(p))
	}
	defer func() { keep = nil }()
	for _, step := range []struct {
		call int
		args []uintptr
	}{
		{setPath, []uintptr{text(program)}},
		{setArguments, []uintptr{text(arguments)}},
		{setDescription, []uintptr{text(words)}},
		{setIconLocation, []uintptr{text(program), 0}},
	} {
		if err := link.call(step.call, step.args...); err != nil {
			return err
		}
	}
	if err := link.call(query, uintptr(unsafe.Pointer(&iidPropertyStore)), uintptr(unsafe.Pointer(&store))); err != nil {
		return err
	}
	defer store.call(release)
	// PROPVARIANT, holding a string.
	value := struct {
		kind    uint16
		_       [6]byte
		text, _ uintptr
	}{kind: 31, text: text(identity)}
	const setValue, commit = 6, 7
	if err := store.call(setValue, uintptr(unsafe.Pointer(&appIdentity)), uintptr(unsafe.Pointer(&value))); err != nil {
		return err
	}
	value.kind, value.text = 72, uintptr(unsafe.Pointer(&toastClass))
	if err := store.call(setValue, uintptr(unsafe.Pointer(&appToast)), uintptr(unsafe.Pointer(&value))); err != nil {
		return err
	}
	if err := store.call(commit); err != nil {
		return err
	}
	if err := link.call(query, uintptr(unsafe.Pointer(&iidPersistFile)), uintptr(unsafe.Pointer(&saved))); err != nil {
		return err
	}
	defer saved.call(release)
	const save = 6
	return saved.call(save, text(file), 1)
}

// keep holds the words of a shortcut while Windows reads them by address.
var keep []*uint16

// AtSignIn has nothing to write: the service starts the icon.
func AtSignIn(program, arguments string) error { return nil }

// NotAtSignIn has nothing to take away.
func NotAtSignIn() error { return nil }

// NoShortcut takes away what Shortcut wrote.
func NoShortcut(file string) error {
	if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
