// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package window

import (
	"encoding/binary"
	"errors"
	"net/url"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

var (
	user32 = syscall.NewLazyDLL(system32("user32.dll"))
	ole32  = syscall.NewLazyDLL(system32("ole32.dll"))
	dwmapi = syscall.NewLazyDLL(system32("dwmapi.dll"))
	gdi32  = syscall.NewLazyDLL(system32("gdi32.dll"))

	coInitializeEx  = ole32.NewProc("CoInitializeEx")
	coTaskMemFree   = ole32.NewProc("CoTaskMemFree")
	dwmSetAttribute = dwmapi.NewProc("DwmSetWindowAttribute")
	solidBrush      = gdi32.NewProc("CreateSolidBrush")

	registerClass   = user32.NewProc("RegisterClassExW")
	createWindow    = user32.NewProc("CreateWindowExW")
	defWindowProc   = user32.NewProc("DefWindowProcW")
	destroyWindow   = user32.NewProc("DestroyWindow")
	showWindow      = user32.NewProc("ShowWindow")
	setWindowPos    = user32.NewProc("SetWindowPos")
	getClientRect   = user32.NewProc("GetClientRect")
	getMessage      = user32.NewProc("GetMessageW")
	translate       = user32.NewProc("TranslateMessage")
	dispatch        = user32.NewProc("DispatchMessageW")
	postQuit        = user32.NewProc("PostQuitMessage")
	postMessage     = user32.NewProc("PostMessageW")
	sendMessage     = user32.NewProc("SendMessageW")
	findWindow      = user32.NewProc("FindWindowW")
	setForeground   = user32.NewProc("SetForegroundWindow")
	isIconic        = user32.NewProc("IsIconic")
	isZoomed        = user32.NewProc("IsZoomed")
	metricsForDPI   = user32.NewProc("GetSystemMetricsForDpi")
	dpiForWindow    = user32.NewProc("GetDpiForWindow")
	dpiForSystem    = user32.NewProc("GetDpiForSystem")
	dpiAwareness    = user32.NewProc("SetProcessDpiAwarenessContext")
	iconFromPicture = user32.NewProc("CreateIconFromResourceEx")
	workArea        = user32.NewProc("SystemParametersInfoW")
	messageBox      = user32.NewProc("MessageBoxW")
	processStation  = user32.NewProc("GetProcessWindowStation")
	objectInfo      = user32.NewProc("GetUserObjectInformationW")
)

const (
	wmDestroy       = 0x0002
	wmMove          = 0x0003
	wmSize          = 0x0005
	wmSetFocus      = 0x0007
	wmGetMinMaxInfo = 0x0024
	wmSetIcon       = 0x0080
	wmNCCalcSize    = 0x0083
	wmNCHitTest     = 0x0084
	wmSysCommand    = 0x0112
	wmDPIChanged    = 0x02e0

	scMinimize, scMaximize, scRestore, scClose = 0xf020, 0xf030, 0xf120, 0xf060

	htClient, htTop = 1, 12
)

type rect struct{ left, top, right, bottom int32 }

type windowClass struct {
	size, style        uint32
	proc               uintptr
	extra, extraWindow int32
	instance, icon     uintptr
	cursor, background uintptr
	menu, name         *uint16
	small              uintptr
}

type message struct {
	window  uintptr
	kind    uint32
	w, l    uintptr
	time    uint32
	x, y    int32
	private uint32
}

// shown is the window of this process. There is one: Open runs until it is
// closed.
type shown struct {
	Options
	handle   uintptr
	page     *webview
	failed   error
	titleBar bool
}

var current *shown

// Open shows a page in a window of its own and returns when it is closed. An
// error means that no page was shown, and that a browser is needed.
func Open(o Options) error {
	Identify()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	from, err := url.Parse(o.Address)
	if err != nil || from.Host == "" {
		return errors.New("the page's address cannot be read")
	}
	if _, err := findRuntime(); err != nil {
		return err
	}
	// A window that is there already comes to the front.
	class, _ := syscall.UTF16PtrFromString("patchbreech." + o.Name)
	if old, _, _ := findWindow.Call(uintptr(unsafe.Pointer(class)), 0); old != 0 {
		if small, _, _ := isIconic.Call(old); small != 0 {
			postMessage.Call(old, wmSysCommand, scRestore, 0)
		}
		setForeground.Call(old)
		return nil
	}
	const perMonitor = ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2, which is -4
	dpiAwareness.Call(perMonitor)
	if hr, _, _ := coInitializeEx.Call(0, 2); int32(hr) < 0 { // one thread for all of it
		return errors.New("Windows did not let this program use its components")
	}
	s := &shown{Options: o}
	current = s
	brush, _, _ := solidBrush.Call(0x1a1715) // the page's own background, as blue, green, red
	wc := windowClass{proc: syscall.NewCallback(s.proc), background: brush, name: class}
	wc.size = uint32(unsafe.Sizeof(wc))
	if got, _, err := registerClass.Call(uintptr(unsafe.Pointer(&wc))); got == 0 {
		return err
	}
	title, _ := syscall.UTF16PtrFromString(o.Title)
	place := s.place()
	const overlapped = 0x00cf0000
	s.handle, _, err = createWindow.Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)), overlapped,
		uintptr(place.left), uintptr(place.top), uintptr(place.right-place.left), uintptr(place.bottom-place.top), 0, 0, 0, 0)
	if s.handle == 0 {
		return err
	}
	dark := uint32(1)
	dwmSetAttribute.Call(s.handle, 20, uintptr(unsafe.Pointer(&dark)), 4)
	SetIcon(s.handle, o.Icon)
	// The frame is worked out anew, now that the title bar is ours.
	const frameChanged = 0x0020 | 0x0001 | 0x0002 | 0x0004
	setWindowPos.Call(s.handle, 0, 0, 0, 0, 0, frameChanged)
	if err := newWebview(s.handle, o.Folder, func(page *webview, err error) { s.ready(page, err, from) }); err != nil {
		destroyWindow.Call(s.handle)
		return err
	}
	var m message
	for {
		got, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(got) <= 0 {
			return s.failed
		}
		translate.Call(uintptr(unsafe.Pointer(&m)))
		dispatch.Call(uintptr(unsafe.Pointer(&m)))
	}
}

// Minimize puts a window of a kind away to the taskbar, if this account has
// one open.
func Minimize(name string) {
	class, _ := syscall.UTF16PtrFromString("patchbreech." + name)
	if old, _, _ := findWindow.Call(uintptr(unsafe.Pointer(class)), 0); old != 0 {
		if small, _, _ := isIconic.Call(old); small == 0 {
			postMessage.Call(old, wmSysCommand, scMinimize, 0)
		}
	}
}

// ready is called when the page's part of the window is there.
func (s *shown) ready(page *webview, err error, from *url.URL) {
	if err == nil {
		s.page = page
		s.titleBar, err = page.plain()
	}
	if err == nil {
		err = errors.Join(
			// The window shows this program's own page and nothing else. Any
			// other address goes to the browser.
			page.on(viewOnNavigate, func(e *object) {
				to, err := url.Parse(e.text(argURI))
				stays := err == nil && to.Scheme == from.Scheme && to.Host == from.Host
				trace("the page goes to %q, allowed: %v", e.text(argURI), stays)
				if !stays {
					e.call(argCancel, 1)
				}
			}),
			page.on(viewOnNewWindow, func(e *object) {
				e.call(argHandled, 1)
				elsewhere(e.text(argURI))
			}),
			page.on(viewOnMessage, func(e *object) {
				if at, err := url.Parse(e.text(argMessageSource)); err == nil && at.Scheme == from.Scheme && at.Host == from.Host {
					s.told(e.text(argMessageAsWords))
				}
			}),
			page.navigate(s.Address))
	}
	trace("the page is made ready: %v, the page can be the title bar: %v", err, s.titleBar)
	if err != nil {
		s.failed = err
		destroyWindow.Call(s.handle)
		return
	}
	s.fit()
	showWindow.Call(s.handle, 1)
	s.page.show(true)
	setForeground.Call(s.handle)
}

// told is what the buttons of the page's title bar ask for.
func (s *shown) told(word string) {
	command := uintptr(0)
	switch word {
	case "minimize":
		command = scMinimize
	case "maximize":
		command = scMaximize
		if big, _, _ := isZoomed.Call(s.handle); big != 0 {
			command = scRestore
		}
	case "close":
		command = scClose
	case "grow":
		big, _, _ := isZoomed.Call(s.handle)
		if s.Grown[0] == 0 || big != 0 {
			return
		}
		s.Width, s.Height = s.Grown[0], s.Grown[1]
		const keepOrder = 0x0004
		r := s.place()
		setWindowPos.Call(s.handle, 0, uintptr(r.left), uintptr(r.top), uintptr(r.right-r.left), uintptr(r.bottom-r.top), keepOrder)
		return
	case "hello": // the page asks what it is in
		s.state()
		return
	default:
		if s.Said != nil {
			go s.Said(word)
		}
		return
	}
	postMessage.Call(s.handle, wmSysCommand, command, 0)
}

// state tells the page whether the window fills the screen, for its button.
func (s *shown) state() {
	if s.page == nil {
		return
	}
	word := "normal"
	if big, _, _ := isZoomed.Call(s.handle); big != 0 {
		word = "maximized"
	}
	s.page.say(word)
}

// Quiet starts a program without a window for its text.
func Quiet(c *exec.Cmd) {
	const createNoWindow = 0x08000000
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
}

// Say shows a few words in a box of Windows' own and returns when it is
// closed. Where no person could see the box, as in a remote shell or a
// service, it shows nothing: the box would wait for a click that cannot come.
func Say(title, words string) {
	var flags struct {
		inherit, reserved int32
		flags             uint32
	}
	var needed uint32
	const stationFlags, seen = 1, 1 // UOI_FLAGS, WSF_VISIBLE
	station, _, _ := processStation.Call()
	if ok, _, _ := objectInfo.Call(station, stationFlags, uintptr(unsafe.Pointer(&flags)), unsafe.Sizeof(flags), uintptr(unsafe.Pointer(&needed))); ok == 0 || flags.flags&seen == 0 {
		return
	}
	t, _ := syscall.UTF16PtrFromString(title)
	w, _ := syscall.UTF16PtrFromString(words)
	const warning, inFront = 0x30, 0x10000
	messageBox.Call(0, uintptr(unsafe.Pointer(w)), uintptr(unsafe.Pointer(t)), warning|inFront)
}

// elsewhere opens an address of the web in the browser, and nothing else.
func elsewhere(address string) {
	if to, err := url.Parse(address); err == nil && (to.Scheme == "https" || to.Scheme == "http") && !strings.ContainsAny(address, "\"\x00\r\n") {
		exec.Command(system32("rundll32.exe"), "url.dll,FileProtocolHandler", to.String()).Start()
	}
}

func (s *shown) dpi() int32 {
	if s.handle != 0 {
		if d, _, _ := dpiForWindow.Call(s.handle); d != 0 {
			return int32(d)
		}
	}
	d, _, _ := dpiForSystem.Call()
	return max(int32(d), 96)
}

func (s *shown) metric(n int) int32 {
	v, _, _ := metricsForDPI.Call(uintptr(n), uintptr(s.dpi()))
	return int32(v)
}

// frame is how thick the edge is that a window is made larger by.
func (s *shown) frame() int32 { return s.metric(33) + s.metric(92) }

// place is where the window opens: in the middle of the screen, or where the
// taskbar's icons are when that was asked for, and never larger than the room
// there is.
func (s *shown) place() rect {
	var room rect
	workArea.Call(48, 0, uintptr(unsafe.Pointer(&room)), 0)
	scale := func(n int) int32 { return int32(n) * s.dpi() / 96 }
	w, h := min(scale(s.Width), room.right-room.left), min(scale(s.Height), room.bottom-room.top)
	x, y := room.left+(room.right-room.left-w)/2, room.top+(room.bottom-room.top-h)/2
	if s.Corner {
		x, y = room.right-w-scale(12), room.bottom-h-scale(12)
	}
	return rect{max(x, room.left), max(y, room.top), max(x, room.left) + w, max(y, room.top) + h}
}

// fit gives the page the whole window but a sliver at the top, by which the
// window can be made taller.
func (s *shown) fit() {
	if s.page == nil {
		return
	}
	var r rect
	getClientRect.Call(s.handle, uintptr(unsafe.Pointer(&r)))
	if big, _, _ := isZoomed.Call(s.handle); big == 0 {
		r.top += 4 * s.dpi() / 96
	}
	trace("the page is put at %d,%d to %d,%d: %v", r.left, r.top, r.right, r.bottom, s.page.bounds(r))
}

func (s *shown) proc(handle, kind, w, l uintptr) uintptr {
	pass := func() uintptr {
		r, _, _ := defWindowProc.Call(handle, kind, w, l)
		return r
	}
	switch kind {
	case wmNCCalcSize:
		if w == 0 {
			break
		}
		// Windows takes its edges off all four sides and its title bar off
		// the top. The top is given back: the page draws the title bar.
		area := (*rect)(at(l))
		top := area.top
		r := pass()
		area.top = top
		if big, _, _ := isZoomed.Call(handle); big != 0 {
			area.top += s.frame() // that much of it is beyond the screen
		}
		return r
	case wmNCHitTest:
		if r := pass(); r != htClient {
			return r
		}
		return htTop // the sliver above the page
	case wmGetMinMaxInfo:
		// The fourth of its five pairs is the smallest the window may be.
		pairs := (*[5][2]int32)(at(l))
		pairs[3] = [2]int32{360 * s.dpi() / 96, 480 * s.dpi() / 96}
		return 0
	case wmSize:
		s.fit()
		s.state()
	case wmMove:
		if s.page != nil {
			s.page.control.call(ctlMoved)
		}
	case wmSetFocus:
		if s.page != nil {
			s.page.control.call(ctlMoveFocus, 0)
		}
	case wmDPIChanged:
		r := (*rect)(at(l))
		const keepOrder = 0x0004 | 0x0010
		setWindowPos.Call(handle, 0, uintptr(r.left), uintptr(r.top), uintptr(r.right-r.left), uintptr(r.bottom-r.top), keepOrder)
		return 0
	case wmDestroy:
		if s.page != nil {
			s.page.control.call(ctlClose)
			s.page = nil
		}
		postQuit.Call(0)
		return 0
	}
	return pass()
}

// SetIcon gives a window the pictures of an .ico file, one for its corner and
// one for the taskbar.
func SetIcon(window uintptr, ico []byte) {
	for which, size := range []int{16, 32} {
		if h := loadIcon(ico, size*int(max(current.dpi(), 96))/96); h != 0 {
			sendMessage.Call(window, wmSetIcon, uintptr(which), h)
		}
	}
}

// loadIcon makes an icon of the picture of an .ico file that is nearest to a
// size, and not smaller when there is one.
func loadIcon(ico []byte, size int) uintptr {
	picture := pickIcon(ico, size)
	if picture == nil {
		return 0
	}
	h, _, _ := iconFromPicture.Call(uintptr(unsafe.Pointer(&picture[0])), uintptr(len(picture)), 1, 0x00030000, uintptr(size), uintptr(size), 0)
	return h
}

func pickIcon(ico []byte, size int) []byte {
	le := binary.LittleEndian
	if len(ico) < 6 || le.Uint16(ico[2:]) != 1 {
		return nil
	}
	var best []byte
	bestSize := 0
	for i := range int(le.Uint16(ico[4:])) {
		e := 6 + 16*i
		if len(ico) < e+16 {
			return nil
		}
		wide, long, from := int(ico[e]), int(le.Uint32(ico[e+8:])), int(le.Uint32(ico[e+12:]))
		if wide == 0 {
			wide = 256
		}
		if from < 0 || long <= 0 || from+long > len(ico) {
			return nil
		}
		if better := bestSize == 0 || bestSize < size && wide > bestSize || wide >= size && wide < bestSize; better {
			best, bestSize = ico[from:from+long], wide
		}
	}
	return best
}
