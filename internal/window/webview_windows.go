// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package window

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"
)

// Windows shows web pages in a program's own window with a part of its own,
// the WebView2 runtime. Microsoft's way in is a file each program brings along,
// whose work is to find the runtime and to call it. That is done here instead:
// the registry says where the runtime is, and it is called directly. The order
// of the calls is that of Microsoft's interface definitions.

// runtimeKey is where the runtime's updater writes down where it is.
const runtimeKey = `Microsoft\EdgeUpdate\ClientState\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`

// findRuntime gives the file of the installed runtime.
func findRuntime() (string, error) {
	arch := map[string]string{"amd64": "x64", "arm64": "arm64", "386": "x86"}[runtime.GOARCH]
	for _, at := range []struct {
		root syscall.Handle
		key  string
	}{
		{syscall.HKEY_LOCAL_MACHINE, `SOFTWARE\WOW6432Node\` + runtimeKey},
		{syscall.HKEY_LOCAL_MACHINE, `SOFTWARE\` + runtimeKey},
		{syscall.HKEY_CURRENT_USER, `Software\` + runtimeKey},
	} {
		folder := registryText(at.root, at.key, "EBWebView")
		if folder == "" || !filepath.IsAbs(folder) {
			continue
		}
		file := filepath.Join(folder, "EBWebView", arch, "EmbeddedBrowserWebView.dll")
		if _, err := os.Stat(file); err == nil {
			return file, nil
		}
	}
	return "", errors.New("the WebView2 runtime of Windows is not installed")
}

func registryText(root syscall.Handle, key, name string) string {
	k, _ := syscall.UTF16PtrFromString(key)
	n, _ := syscall.UTF16PtrFromString(name)
	var h syscall.Handle
	if syscall.RegOpenKeyEx(root, k, 0, syscall.KEY_READ, &h) != nil {
		return ""
	}
	defer syscall.RegCloseKey(h)
	var buf [1024]uint16
	size, kind := uint32(len(buf)*2), uint32(0)
	if syscall.RegQueryValueEx(h, n, nil, &kind, (*byte)(unsafe.Pointer(&buf[0])), &size) != nil || kind != syscall.REG_SZ {
		return ""
	}
	return syscall.UTF16ToString(buf[:size/2])
}

// at makes a pointer of an address Windows handed over.
func at(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

// object is something of the runtime's: a table of calls and what is behind it.
type object struct{ calls *[64]uintptr }

// call makes one of the calls. An address among the arguments has to stay
// true while Windows writes to it, which a variable on a stack that grows
// would not: the line below has the compiler keep such a variable elsewhere.
//
//go:uintptrescapes
func (o *object) call(n int, args ...uintptr) error {
	r, _, _ := syscall.SyscallN(o.calls[n], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	if int32(r) < 0 {
		return fmt.Errorf("call %d ended with 0x%08x", n, uint32(r))
	}
	return nil
}

// get asks for another object.
func (o *object) get(n int) (*object, error) {
	var out *object
	err := o.call(n, uintptr(unsafe.Pointer(&out)))
	if err == nil && out == nil {
		err = fmt.Errorf("call %d gave nothing", n)
	}
	return out, err
}

// text asks for words, whose memory is the caller's to give back.
func (o *object) text(n int) string {
	var p *uint16
	if o.call(n, uintptr(unsafe.Pointer(&p))) != nil || p == nil {
		return ""
	}
	defer coTaskMemFree.Call(uintptr(unsafe.Pointer(p)))
	size := 0
	for q := p; *q != 0 && size < 1<<16; size++ {
		q = (*uint16)(unsafe.Add(unsafe.Pointer(q), 2))
	}
	return syscall.UTF16ToString(unsafe.Slice(p, size))
}

type guid struct {
	a    uint32
	b, c uint16
	d    [8]byte
}

var (
	iidUnknown   = guid{0, 0, 0, [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidSettings3 = guid{0xfdb5ab74, 0xaf33, 0x4854, [8]byte{0x84, 0xf0, 0x0a, 0x63, 0x1d, 0xeb, 0x5e, 0xba}}
	iidSettings9 = guid{0x0528a73b, 0xe92d, 0x49f4, [8]byte{0x92, 0x7a, 0xe5, 0x47, 0xdd, 0xda, 0xa3, 0x7d}}

	// What each listener of ours is. The runtime asks a listener for its
	// interface by these before it keeps it; tracing shows what it asked.
	iidStarted   = guid{0x4e8a3389, 0xc9d8, 0x4bd2, [8]byte{0xb6, 0xb5, 0x12, 0x4f, 0xee, 0x6c, 0xc1, 0x4d}}
	iidMade      = guid{0x6c4819f3, 0xc9b7, 0x4260, [8]byte{0x81, 0x27, 0xc9, 0xf5, 0xbd, 0xe7, 0xf6, 0x8c}}
	iidNavigate  = guid{0x9adbe429, 0xf36d, 0x432b, [8]byte{0x9d, 0xdc, 0xf8, 0x88, 0x1f, 0xbd, 0x76, 0xe3}}
	iidMessage   = guid{0x57213f19, 0x00e6, 0x49fa, [8]byte{0x8e, 0x07, 0x89, 0x8e, 0xa0, 0x1e, 0xcb, 0xd2}}
	iidNewWindow = guid{0xd4c185fe, 0xc81c, 0x4989, [8]byte{0x97, 0xaf, 0x2d, 0x3f, 0xa7, 0xab, 0x56, 0x51}}
)

func (g guid) String() string {
	return fmt.Sprintf("{%08x-%04x-%04x-%x-%x}", g.a, g.b, g.c, g.d[:2], g.d[2:])
}

// tracing writes down what the runtime asks of our listeners and how each
// step ends, for finding a fault on a machine where the window does not open.
var tracing = os.Getenv("PATCHBREECH_WINDOW_TRACE") != ""

func trace(format string, a ...any) {
	if tracing {
		fmt.Fprintf(os.Stderr, "window: "+format+"\n", a...)
	}
}

// as asks an object for a later form of itself.
func (o *object) as(id *guid) (*object, error) {
	var out *object
	err := o.call(0, uintptr(unsafe.Pointer(id)), uintptr(unsafe.Pointer(&out)))
	return out, err
}

// Places of the calls used here.
const (
	envCreateController = 3

	ctlGetIsVisible = 3
	ctlPutIsVisible = 4
	ctlPutBounds    = 6
	ctlMoveFocus    = 12
	ctlMoved        = 23
	ctlClose        = 24
	ctlGetView      = 25

	viewGetSettings = 3
	viewNavigate    = 5
	viewOnNavigate  = 7
	viewPostText    = 33
	viewOnMessage   = 34
	viewOnNewWindow = 44

	setDialogs      = 8
	setStatusBar    = 10
	setDevTools     = 12
	setContextMenus = 14
	setHostObjects  = 16
	setBrowserKeys  = 24 // of the third form
	setDragRegion   = 38 // of the ninth

	argURI            = 3 // of a navigation, and of a window asked for
	argCancel         = 8
	argHandled        = 6
	argMessageSource  = 3
	argMessageAsWords = 5
)

// listener is an object of ours that the runtime calls when something is done
// or happens.
type listener struct {
	calls *[4]uintptr
	then  func(a, b uintptr)
	id    guid // the interface it is, beside the one every object is
}

const noInterface = 0x80004002

// The runtime keeps the address of a listener, so none is given up while the
// program runs; there is a handful of them.
var (
	listeners     []*listener
	listenerCalls = [4]uintptr{
		syscall.NewCallback(func(l *listener, id *guid, out *uintptr) uintptr {
			if *id != iidUnknown && *id != l.id {
				trace("a listener that is %v was asked for %v and has none", l.id, *id)
				*out = 0
				return noInterface
			}
			*out = uintptr(unsafe.Pointer(l))
			return 0
		}),
		syscall.NewCallback(func(*listener) uintptr { return 1 }),
		syscall.NewCallback(func(*listener) uintptr { return 1 }),
		syscall.NewCallback(func(l *listener, a, b uintptr) uintptr { l.then(a, b); return 0 }),
	}
)

func listen(id guid, then func(a, b uintptr)) uintptr {
	l := &listener{&listenerCalls, then, id}
	listeners = append(listeners, l)
	return uintptr(unsafe.Pointer(l))
}

// webview is one page inside a window.
type webview struct {
	control, view *object
}

// newWebview starts the runtime and puts a page into a window. It returns at
// once; then is called, on the same thread, when the page is there or is not.
func newWebview(window uintptr, folder string, then func(*webview, error)) error {
	file, err := findRuntime()
	if err != nil {
		return err
	}
	// Nothing in the account's environment changes how the runtime starts.
	for _, name := range []string{"WEBVIEW2_PIPE_FOR_SCRIPT_DEBUGGER", "WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "WEBVIEW2_BROWSER_EXECUTABLE_FOLDER", "WEBVIEW2_USER_DATA_FOLDER"} {
		os.Setenv(name, "")
	}
	// The page's own background until the page is drawn, opaque. Without it the
	// window is white for a moment, and Microsoft says that setting the color
	// by a call comes too late for that.
	os.Setenv("WEBVIEW2_DEFAULT_BACKGROUND_COLOR", "0xFF15171A")
	dll, err := syscall.LoadDLL(file)
	if err != nil {
		return err
	}
	create, err := dll.FindProc("CreateWebViewEnvironmentWithOptionsInternal")
	if err != nil {
		return err
	}
	where, err := syscall.UTF16PtrFromString(folder)
	if err != nil {
		return err
	}
	failed := func(what string, hr uintptr) error {
		return fmt.Errorf("%s: 0x%08x", what, uint32(hr))
	}
	made := listen(iidMade, func(hr, control uintptr) {
		trace("the page for the window: 0x%08x", uint32(hr))
		if int32(hr) < 0 || control == 0 {
			then(nil, failed("the page could not be put into the window", hr))
			return
		}
		w := &webview{control: (*object)(at(control))}
		w.control.call(1) // it is kept
		view, err := w.control.get(ctlGetView)
		w.view = view
		then(w, err)
	})
	started := listen(iidStarted, func(hr, env uintptr) {
		trace("the runtime started: 0x%08x", uint32(hr))
		if int32(hr) < 0 || env == 0 {
			then(nil, failed("the WebView2 runtime did not start", hr))
			return
		}
		if err := (*object)(at(env)).call(envCreateController, window, made); err != nil {
			then(nil, err)
		}
	})
	// The first word is not known to mean anything; the second says that the
	// runtime is the installed one.
	trace("the runtime is %s", file)
	if hr, _, _ := create.Call(1, 0, uintptr(unsafe.Pointer(where)), 0, started); int32(hr) < 0 {
		return failed("the WebView2 runtime could not be started", hr)
	}
	return nil
}

// bounds puts the page at its place in the window. How four numbers are
// handed over differs from one kind of processor to the next.
func (w *webview) bounds(r rect) error {
	switch runtime.GOARCH {
	case "arm64":
		two := *(*[2]uintptr)(unsafe.Pointer(&r))
		return w.control.call(ctlPutBounds, two[0], two[1])
	case "386":
		return w.control.call(ctlPutBounds, uintptr(r.left), uintptr(r.top), uintptr(r.right), uintptr(r.bottom))
	default:
		return w.control.call(ctlPutBounds, uintptr(unsafe.Pointer(&r)))
	}
}

// show has the page drawn or not. A page made while its window was not on
// the screen yet is not drawn until it is told to be.
func (w *webview) show(yes bool) error {
	var was int32
	w.control.call(ctlGetIsVisible, uintptr(unsafe.Pointer(&was)))
	n := uintptr(0)
	if yes {
		n = 1
	}
	err := w.control.call(ctlPutIsVisible, n)
	trace("the page was shown: %v, and is told %v: %v", was != 0, yes, err)
	return err
}

func (w *webview) navigate(address string) error {
	p, err := syscall.UTF16PtrFromString(address)
	if err != nil {
		return err
	}
	return w.view.call(viewNavigate, uintptr(unsafe.Pointer(p)))
}

// say sends the page a word.
func (w *webview) say(word string) {
	if p, err := syscall.UTF16PtrFromString(word); err == nil {
		w.view.call(viewPostText, uintptr(unsafe.Pointer(p)))
	}
}

// on has a listener called for a kind of event, with the event itself.
func (w *webview) on(kind int, then func(event *object)) error {
	var token int64
	id := map[int]guid{viewOnNavigate: iidNavigate, viewOnMessage: iidMessage, viewOnNewWindow: iidNewWindow}[kind]
	return w.view.call(kind, listen(id, func(_, event uintptr) {
		if event != 0 {
			then((*object)(at(event)))
		}
	}), uintptr(unsafe.Pointer(&token)))
}

// plain takes away what belongs to a browser and not to a program: its menus,
// its keys, its tools. It says whether the page can be the title bar.
func (w *webview) plain() (titleBar bool, err error) {
	set, err := w.view.get(viewGetSettings)
	if err != nil {
		return false, err
	}
	for _, off := range []int{setDialogs, setStatusBar, setDevTools, setContextMenus, setHostObjects} {
		if err := set.call(off, 0); err != nil {
			return false, err
		}
	}
	if three, err := set.as(&iidSettings3); err == nil && three != nil {
		three.call(setBrowserKeys, 0)
	}
	nine, err := set.as(&iidSettings9)
	return err == nil && nine != nil && nine.call(setDragRegion, 1) == nil, nil
}

// system32 is a file of Windows' own, and never one of that name beside the
// program.
func system32(name string) string {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	return filepath.Join(root, "System32", name)
}
