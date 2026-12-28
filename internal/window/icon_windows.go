// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package window

import (
	"errors"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	shell32         = syscall.NewLazyDLL(system32("shell32.dll"))
	notifyIcon      = shell32.NewProc("Shell_NotifyIconW")
	registerMessage = user32.NewProc("RegisterWindowMessageW")
	createMenu      = user32.NewProc("CreatePopupMenu")
	appendMenu      = user32.NewProc("AppendMenuW")
	setDefaultItem  = user32.NewProc("SetMenuDefaultItem")
	trackMenu       = user32.NewProc("TrackPopupMenu")
	destroyMenu     = user32.NewProc("DestroyMenu")
	getCursor       = user32.NewProc("GetCursorPos")
	setTimer        = user32.NewProc("SetTimer")
	killTimer       = user32.NewProc("KillTimer")
	doubleClickTime = user32.NewProc("GetDoubleClickTime")
)

const (
	wmNull     = 0x0000
	wmApp      = 0x8000
	wmIcon     = wmApp + 1 // something was done to the icon
	wmNews     = wmApp + 2 // there is something new to show
	wmTell     = wmApp + 3 // there is a notification to show
	wmContext  = 0x007b
	wmTimer    = 0x0113
	wmTwice    = 0x0203 // the left button, twice
	ninSelect  = 0x0400
	ninKey     = 0x0401
	ninTold    = 0x0405 // a notification was clicked
	nimAdd     = 0
	nimModify  = 1
	nimDelete  = 2
	nimVersion = 4
)

// Icons says whether this system has an icon beside the clock.
const Icons = true

// notifyIconData is NOTIFYICONDATAW.
type notifyIconData struct {
	size      uint32
	window    uintptr
	id, flags uint32
	callback  uint32
	icon      uintptr
	tip       [128]uint16
	state     uint32
	stateMask uint32
	info      [256]uint16
	version   uint32
	infoTitle [64]uint16
	infoFlags uint32
	item      guid
	balloon   uintptr
}

type trayIcon struct {
	Tray
	handle  uintptr
	created uint32 // what Windows sends when the taskbar was made anew
	icons   map[string]uintptr
	mu      sync.Mutex
	name    string
	tip     string
	picture string // of a notification, with its title and its words
	title   string
	words   string
	there   bool
	over    bool
	clicks  clicks
}

// ShowIcon puts an icon beside the clock and keeps it there until the account
// signs out or it is taken away by its own menu.
func ShowIcon(t Tray) error {
	Identify()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	class, _ := syscall.UTF16PtrFromString("patchbreech.icon")
	if old, _, _ := findWindow.Call(uintptr(unsafe.Pointer(class)), 0); old != 0 {
		return nil // this account has one
	}
	i := &trayIcon{Tray: t, icons: map[string]uintptr{}}
	word, _ := syscall.UTF16PtrFromString("TaskbarCreated")
	made, _, _ := registerMessage.Call(uintptr(unsafe.Pointer(word)))
	i.created = uint32(made)
	wc := windowClass{proc: syscall.NewCallback(i.proc), name: class}
	wc.size = uint32(unsafe.Sizeof(wc))
	if got, _, err := registerClass.Call(uintptr(unsafe.Pointer(&wc))); got == 0 {
		return err
	}
	// A window that is never shown. It is no message-only window, because
	// those are not told of a new taskbar.
	var err error
	if i.handle, _, err = createWindow.Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(class)), 0, 0, 0, 0, 0, 0, 0, 0, 0); i.handle == 0 {
		return err
	}
	go t.Watch(func(name, tip string) {
		i.mu.Lock()
		i.name, i.tip, i.over = name, tip, name == ""
		i.mu.Unlock()
		postMessage.Call(i.handle, wmNews, 0, 0)
	}, func(name, title, words string) {
		i.mu.Lock()
		i.picture, i.title, i.words = name, title, words
		i.mu.Unlock()
		postMessage.Call(i.handle, wmTell, 0, 0)
	})
	var m message
	for {
		got, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(got) == 0 {
			return nil
		}
		if int32(got) < 0 {
			return errors.New("Windows sends this program nothing any more")
		}
		translate.Call(uintptr(unsafe.Pointer(&m)))
		dispatch.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func (i *trayIcon) data(flags uint32) *notifyIconData {
	d := &notifyIconData{window: i.handle, id: 1, flags: flags, callback: wmIcon}
	d.size = uint32(unsafe.Sizeof(*d))
	return d
}

func (i *trayIcon) show() {
	i.mu.Lock()
	name, tip, over := i.name, i.tip, i.over
	i.mu.Unlock()
	if over {
		destroyWindow.Call(i.handle)
		return
	}
	if name == "" {
		return
	}
	h, known := i.icons[name]
	if !known {
		dpi, _, _ := dpiForSystem.Call()
		size, _, _ := metricsForDPI.Call(49, max(dpi, 96)) // as wide as an icon beside the clock
		h = loadIcon(i.Icon(name), int(size))
		i.icons[name] = h
	}
	const useMessage, useIcon, useTip, showTip = 1, 2, 4, 0x80
	d := i.data(useMessage | useIcon | useTip | showTip)
	d.icon = h
	words, _ := syscall.UTF16FromString(tip)
	copy(d.tip[:len(d.tip)-1], words)
	if i.there {
		if ok, _, _ := notifyIcon.Call(nimModify, uintptr(unsafe.Pointer(d))); ok != 0 {
			return
		}
	}
	ok, _, _ := notifyIcon.Call(nimAdd, uintptr(unsafe.Pointer(d)))
	if i.there = ok != 0; i.there {
		d.version = 4 // how Windows tells of a click since Windows 7
		notifyIcon.Call(nimVersion, uintptr(unsafe.Pointer(d)))
	}
}

func (i *trayIcon) menu() {
	m, _, _ := createMenu.Call()
	if m == 0 {
		return
	}
	defer destroyMenu.Call(m)
	for n, item := range i.Menu {
		const separator = 0x0800
		if item.Words == "" {
			appendMenu.Call(m, separator, 0, 0)
			continue
		}
		words, _ := syscall.UTF16PtrFromString(item.Words)
		appendMenu.Call(m, 0, uintptr(n+1), uintptr(unsafe.Pointer(words)))
	}
	setDefaultItem.Call(m, 1, 0)
	var at [2]int32
	getCursor.Call(uintptr(unsafe.Pointer(&at)))
	// Without the first the menu stays open when something else is clicked,
	// and without the last it does not open a second time.
	setForeground.Call(i.handle)
	const rightButton, noNotify, giveBack = 0x0002, 0x0080, 0x0100
	picked, _, _ := trackMenu.Call(m, rightButton|noNotify|giveBack, uintptr(at[0]), uintptr(at[1]), 0, i.handle, 0)
	postMessage.Call(i.handle, wmNull, 0, 0)
	if picked == 0 || int(picked) > len(i.Menu) {
		return
	}
	if do := i.Menu[picked-1].Do; do != nil {
		go do()
		return
	}
	destroyWindow.Call(i.handle)
}

// tell shows a notification by the icon. Windows keeps it to its own quiet
// hours and to what the person allows this program.
func (i *trayIcon) tell() {
	i.mu.Lock()
	title, words, name := i.title, i.words, i.picture
	i.mu.Unlock()
	if title == "" {
		return
	}
	// The kind Windows keeps in its list, and the icon's own where that one
	// is not to be had.
	done := make(chan error, 1)
	go func() { done <- toast(title, words, pictureFile(name, i.Icon(name))) }()
	select {
	case err := <-done:
		if err == nil {
			return
		}
		trace("no kept notification: %v", err)
	case <-time.After(5 * time.Second):
		return // it may still come, and two would be one too many
	}
	if !i.there {
		return
	}
	const useInfo, plain, ownIcon, large = 0x10, 1, 4, 0x20
	d := i.data(useInfo)
	t, _ := syscall.UTF16FromString(title)
	copy(d.infoTitle[:len(d.infoTitle)-1], t)
	w, _ := syscall.UTF16FromString(words)
	copy(d.info[:len(d.info)-1], w)
	d.infoFlags = plain
	// The icon beside the clock is far smaller than the picture here, and
	// enlarged it is all grain.
	h, known := i.icons[name+" large"]
	if !known {
		h = loadIcon(i.Icon(name), 128)
		i.icons[name+" large"] = h
	}
	if h != 0 {
		d.infoFlags, d.balloon = ownIcon|large, h
	}
	notifyIcon.Call(nimModify, uintptr(unsafe.Pointer(d)))
}

// open is what a double click on the icon does.
func (i *trayIcon) open() {
	if i.Twice != nil {
		i.Twice()
		return
	}
	i.Click()
}

// did acts on a click, a double click or the end of the wait for one.
func (i *trayIcon) did(what int, within int64) {
	switch i.clicks.on(what, time.Now().UnixMilli(), within) {
	case doWait:
		setTimer.Call(i.handle, 1, uintptr(within), 0)
	case doClick:
		go i.Click()
	case doTwice:
		killTimer.Call(i.handle, 1)
		if i.Twice != nil {
			go i.Twice()
		} else {
			go i.Click()
		}
	}
}

func (i *trayIcon) proc(handle, kind, w, l uintptr) uintptr {
	switch {
	case kind == wmNews:
		i.show()
		return 0
	case kind == wmTell:
		i.tell()
		return 0
	case kind == wmIcon:
		within, _, _ := doubleClickTime.Call()
		what := -1
		switch l & 0xffff {
		case ninSelect:
			what = iconClicked
		case wmTwice:
			what = iconClickedTwice
		case ninKey:
			go i.Click()
		case ninTold:
			go i.open()
		case wmContext:
			i.menu()
		}
		if what >= 0 {
			i.did(what, int64(within))
		}
		return 0
	case kind == wmTimer && w == 1:
		killTimer.Call(handle, 1)
		i.did(iconWaitOver, 0)
		return 0
	case i.created != 0 && uint32(kind) == i.created:
		i.there = false
		i.show()
		return 0
	case kind == wmDestroy:
		notifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(i.data(0))))
		postQuit.Call(0)
		return 0
	}
	r, _, _ := defWindowProc.Call(handle, kind, w, l)
	return r
}
