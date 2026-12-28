// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package window

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

// address is what a click on a notification opens. Windows finds the program
// by it (OpenedBy), so that a notification that has waited in the list for
// days works as well as one just shown.
const address = "patchbreech-home:"

var (
	combase       = syscall.NewLazyDLL(system32("combase.dll"))
	roInitialize  = combase.NewProc("RoInitialize")
	roEnd         = combase.NewProc("RoUninitialize")
	roFactory     = combase.NewProc("RoGetActivationFactory")
	roActivate    = combase.NewProc("RoActivateInstance")
	createString  = combase.NewProc("WindowsCreateString")
	deleteString  = combase.NewProc("WindowsDeleteString")
	advapi32      = syscall.NewLazyDLL(system32("advapi32.dll"))
	setKeyValue   = advapi32.NewProc("RegSetKeyValueW")
	deleteKeyTree = advapi32.NewProc("RegDeleteTreeW")

	iidToastManager = guid{0x50ac103f, 0xd235, 0x4598, [8]byte{0xbb, 0xef, 0x98, 0xfe, 0x4d, 0x1a, 0x3a, 0xd4}}
	iidToastFactory = guid{0x04124b20, 0x82c6, 0x4229, [8]byte{0xb1, 0x09, 0xfd, 0x9e, 0xd4, 0x66, 0x2b, 0x53}}
	iidToastNamed   = guid{0x9dfb9fd1, 0x143a, 0x490e, [8]byte{0x90, 0xbf, 0xb9, 0xfb, 0xa7, 0x13, 0x2d, 0xe7}}
	iidXML          = guid{0xf7f3a506, 0x1e87, 0x42d6, [8]byte{0xbc, 0xfb, 0xb8, 0xc8, 0x09, 0xfa, 0x54, 0x94}}
	iidXMLRead      = guid{0x6cd0e74e, 0xee65, 0x4489, [8]byte{0x9e, 0xbf, 0xca, 0x43, 0xe8, 0x7b, 0xa6, 0x37}}
)

// toast shows a notification that Windows keeps in its list until it is
// clicked or taken away. A newer one takes the place of the one before.
// picture is a file, or empty.
func toast(title, words, picture string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const manyThreads = 1
	if r, _, _ := roInitialize.Call(manyThreads); int32(r) >= 0 {
		defer roEnd.Call()
	}
	const query, release, setting, first = 0, 2, 8, 6 // first is the first call of an object's own

	var document, loader, xmlDocument *object
	name, err := newString("Windows.Data.Xml.Dom.XmlDocument")
	if err != nil {
		return err
	}
	defer deleteString.Call(name)
	if r, _, _ := roActivate.Call(name, uintptr(unsafe.Pointer(&document))); int32(r) < 0 || document == nil {
		return fmt.Errorf("Windows made no document: 0x%08x", uint32(r))
	}
	defer document.call(release)
	if err := document.call(query, uintptr(unsafe.Pointer(&iidXMLRead)), uintptr(unsafe.Pointer(&loader))); err != nil {
		return err
	}
	defer loader.call(release)
	text, err := newString(toastWords(title, words, picture))
	if err != nil {
		return err
	}
	defer deleteString.Call(text)
	if err := loader.call(first, text); err != nil {
		return err
	}
	if err := document.call(query, uintptr(unsafe.Pointer(&iidXML)), uintptr(unsafe.Pointer(&xmlDocument))); err != nil {
		return err
	}
	defer xmlDocument.call(release)

	manager, err := factory("Windows.UI.Notifications.ToastNotificationManager", &iidToastManager)
	if err != nil {
		return err
	}
	defer manager.call(release)
	id, err := newString(identity)
	if err != nil {
		return err
	}
	defer deleteString.Call(id)
	var notifier, note, named *object
	if err := manager.call(first+1, id, uintptr(unsafe.Pointer(&notifier))); err != nil {
		return err
	}
	defer notifier.call(release)
	// Windows knows no setting of an application that is not in the Start
	// menu, and would drop its notification without a word.
	var off int32
	if err := notifier.call(setting, uintptr(unsafe.Pointer(&off))); err != nil {
		return err
	}
	if off != 0 {
		return nil // the person turned them off in Windows
	}
	maker, err := factory("Windows.UI.Notifications.ToastNotification", &iidToastFactory)
	if err != nil {
		return err
	}
	defer maker.call(release)
	if err := maker.call(first, uintptr(unsafe.Pointer(xmlDocument)), uintptr(unsafe.Pointer(&note))); err != nil {
		return err
	}
	defer note.call(release)
	if note.call(query, uintptr(unsafe.Pointer(&iidToastNamed)), uintptr(unsafe.Pointer(&named))) == nil {
		defer named.call(release)
		if tag, err := newString("news"); err == nil {
			named.call(first, tag)
			deleteString.Call(tag)
		}
	}
	return notifier.call(first, uintptr(unsafe.Pointer(note)))
}

// factory asks for what makes the objects of a class.
func factory(class string, of *guid) (*object, error) {
	name, err := newString(class)
	if err != nil {
		return nil, err
	}
	defer deleteString.Call(name)
	var made *object
	if r, _, _ := roFactory.Call(name, uintptr(unsafe.Pointer(of)), uintptr(unsafe.Pointer(&made))); int32(r) < 0 || made == nil {
		return nil, fmt.Errorf("Windows has no %s: 0x%08x", class, uint32(r))
	}
	return made, nil
}

func newString(s string) (uintptr, error) {
	words, err := syscall.UTF16FromString(s)
	if err != nil {
		return 0, err
	}
	var h uintptr
	if r, _, _ := createString.Call(uintptr(unsafe.Pointer(&words[0])), uintptr(len(words)-1), uintptr(unsafe.Pointer(&h))); int32(r) < 0 {
		return 0, fmt.Errorf("Windows took no text: 0x%08x", uint32(r))
	}
	return h, nil
}

// toastWords is the notification as Windows reads it.
func toastWords(title, words, picture string) string {
	safe := func(s string) string {
		var b bytes.Buffer
		xml.EscapeText(&b, []byte(s))
		return b.String()
	}
	image := ""
	if picture != "" {
		place := url.URL{Scheme: "file", Path: "/" + strings.ReplaceAll(picture, `\`, "/")}
		image = `<image placement="appLogoOverride" src="` + safe(place.String()) + `"/>`
	}
	return `<toast activationType="protocol" launch="` + address + `open"><visual><binding template="ToastGeneric"><text>` +
		safe(title) + `</text><text>` + safe(words) + `</text>` + image + `</binding></visual></toast>`
}

// pictureFile puts a picture out of an icon where Windows can read it for a
// notification, which takes a file and not the picture itself.
func pictureFile(name string, ico []byte) string {
	picture := pickIcon(ico, 128)
	folder, err := os.UserCacheDir()
	if err != nil || !bytes.HasPrefix(picture, []byte("\x89PNG")) {
		return ""
	}
	folder = filepath.Join(folder, "patchbreech")
	file := filepath.Join(folder, name+".png")
	if there, err := os.ReadFile(file); err == nil && bytes.Equal(there, picture) {
		return file
	}
	if os.MkdirAll(folder, 0o700) != nil || os.WriteFile(file, picture, 0o600) != nil {
		return ""
	}
	return file
}

const (
	addressKey   = `SOFTWARE\Classes\patchbreech-home`
	localMachine = 0x80000002
)

// OpenedBy has a click on a notification start a program with these
// arguments. Any page can name an address, so nothing of the address reaches
// the program: it is not among the arguments, and what Windows might add is
// after the two dashes that end them.
func OpenedBy(program, arguments string) error {
	for _, v := range []struct{ key, name, value string }{
		{addressKey, "", "URL:patchbreech"},
		{addressKey, "URL Protocol", ""},
		{addressKey + `\shell\open\command`, "", `"` + program + `" ` + arguments + " --"},
	} {
		key, err := syscall.UTF16PtrFromString(v.key)
		if err != nil {
			return err
		}
		name, _ := syscall.UTF16PtrFromString(v.name)
		value, err := syscall.UTF16FromString(v.value)
		if err != nil {
			return err
		}
		const words = 1
		if r, _, _ := setKeyValue.Call(localMachine, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(name)), words, uintptr(unsafe.Pointer(&value[0])), uintptr(2*len(value))); r != 0 {
			return syscall.Errno(r)
		}
	}
	return nil
}

// OpenedByNothing takes away what OpenedBy wrote.
func OpenedByNothing() error {
	key, _ := syscall.UTF16PtrFromString(addressKey)
	if r, _, _ := deleteKeyTree.Call(localMachine, uintptr(unsafe.Pointer(key))); r != 0 && syscall.Errno(r) != syscall.ERROR_FILE_NOT_FOUND {
		return syscall.Errno(r)
	}
	return nil
}
