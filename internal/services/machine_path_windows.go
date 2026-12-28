// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package services

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"
)

// Where Windows keeps the machine's environment, and how it is changed:
// "add them to the HKEY_LOCAL_MACHINE\System\CurrentControlSet\Control\Session
// Manager\Environment registry key, then broadcast a WM_SETTINGCHANGE message
// with lParam set to the string "Environment"" (Microsoft, "Environment
// Variables").
const environmentKey = `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`

var (
	regSetValueEx      = advapi32.NewProc("RegSetValueExW")
	sendMessageTimeout = syscall.NewLazyDLL("user32.dll").NewProc("SendMessageTimeoutW")
)

const (
	regSZ       = 1
	regExpandSZ = 2
	// A PATH longer than this is somebody's mistake, and is left alone.
	pathMost = 32767
)

// machinePath reads the machine's PATH and the kind of value it is.
func machinePath(key syscall.Handle) (string, uint32, error) {
	name, _ := syscall.UTF16PtrFromString("Path")
	var kind, size uint32
	if err := syscall.RegQueryValueEx(key, name, nil, &kind, nil, &size); err != nil {
		return "", 0, err
	}
	if kind != regSZ && kind != regExpandSZ {
		return "", 0, fmt.Errorf("it is a value of kind %d, which is no text", kind)
	}
	if size == 0 || size > 2*(pathMost+1) {
		return "", 0, fmt.Errorf("it is %d bytes long", size)
	}
	buf := make([]uint16, size/2+1)
	if err := syscall.RegQueryValueEx(key, name, nil, &kind, (*byte)(unsafe.Pointer(&buf[0])), &size); err != nil {
		return "", 0, err
	}
	return syscall.UTF16ToString(buf[:size/2]), kind, nil
}

// changeMachinePath has change make a new PATH of the machine's own, writes
// it as the same kind of value, reads it back, and tells the programs that
// are open. It says whether anything was changed.
func changeMachinePath(change func(string) (string, bool)) (bool, error) {
	path, _ := syscall.UTF16PtrFromString(environmentKey)
	var key syscall.Handle
	if err := syscall.RegOpenKeyEx(syscall.HKEY_LOCAL_MACHINE, path, 0, syscall.KEY_QUERY_VALUE|syscall.KEY_SET_VALUE, &key); err != nil {
		return false, err
	}
	defer syscall.RegCloseKey(key)
	was, kind, err := machinePath(key)
	if err != nil {
		return false, err
	}
	if was == "" {
		return false, errors.New("it is empty")
	}
	now, changed := change(was)
	if !changed {
		return false, nil
	}
	if len(now) > pathMost {
		return false, errors.New("it would be longer than Windows takes")
	}
	text, err := syscall.UTF16FromString(now)
	if err != nil {
		return false, err
	}
	name, _ := syscall.UTF16PtrFromString("Path")
	if r, _, _ := regSetValueEx.Call(uintptr(key), uintptr(unsafe.Pointer(name)), 0, uintptr(kind), uintptr(unsafe.Pointer(&text[0])), uintptr(2*len(text))); r != 0 {
		return false, syscall.Errno(r)
	}
	if is, _, err := machinePath(key); err != nil || is != now {
		return true, errors.New("it does not read back as it was written")
	}
	// Told to the programs that are open, so that a terminal opened from now
	// on has it. One that hangs is not waited for.
	const broadcast, settingChange, abortIfHung = 0xffff, 0x001A, 0x0002
	what, _ := syscall.UTF16PtrFromString("Environment")
	var answer uintptr
	sendMessageTimeout.Call(broadcast, settingChange, 0, uintptr(unsafe.Pointer(what)), abortIfHung, 5000, uintptr(unsafe.Pointer(&answer)))
	return true, nil
}

// onPathNote is the file beside the program that says this program put its
// folder into the machine's PATH, so that only what it put there is taken
// out again: a folder somebody added by hand stays.
func onPathNote(dir string) string { return filepath.Join(dir, "added-to-path") }

// OnPath puts the program's folder at the end of the machine's PATH, so that
// "patchbreech" can be typed by its name. It says whether it was added.
func OnPath(dir string) (bool, error) {
	added, err := changeMachinePath(func(path string) (string, bool) { return pathWith(path, dir) })
	if added && err == nil {
		err = os.WriteFile(onPathNote(dir), []byte(dir+"\r\n"), 0o644)
	}
	if err != nil {
		return added, fmt.Errorf("the machine's PATH could not be given %s: %w", dir, err)
	}
	return added, nil
}

// OffPath takes the folder out again when OnPath put it there and no other
// part of patchbreech is a service of this machine still.
func OffPath(dir, part string) error {
	if _, err := os.Stat(onPathNote(dir)); err != nil {
		return nil
	}
	for _, other := range []string{"agent", "gateway", "portal", "home"} {
		if other != part && exec.Command("sc.exe", "query", serviceName(other)).Run() == nil {
			return nil
		}
	}
	if _, err := changeMachinePath(func(path string) (string, bool) { return pathWithout(path, dir) }); err != nil {
		return fmt.Errorf("%s could not be taken out of the machine's PATH: %w", dir, err)
	}
	return os.Remove(onPathNote(dir))
}
