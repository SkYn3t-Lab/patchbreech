// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package window

import (
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// Moments says whether this system tells what the functions below ask.
const Moments = true

var (
	kernel32         = syscall.NewLazyDLL(system32("kernel32.dll"))
	userState        = shell32.NewProc("SHQueryUserNotificationState")
	powerStatus      = kernel32.NewProc("GetSystemPowerStatus")
	executionState   = kernel32.NewProc("SetThreadExecutionState")
	createTimer      = kernel32.NewProc("CreateWaitableTimerW")
	setWaitableTimer = kernel32.NewProc("SetWaitableTimer")
	cancelTimer      = kernel32.NewProc("CancelWaitableTimer")

	clsidDevices      = guid{0xbcde0395, 0xe52f, 0x467c, [8]byte{0x8e, 0x3d, 0xc4, 0x57, 0x92, 0x91, 0x69, 0x2e}}
	iidDevices        = guid{0xa95664d2, 0x9614, 0x4f35, [8]byte{0xa7, 0x46, 0xde, 0x8d, 0xb6, 0x36, 0x17, 0xe6}}
	iidSessionManager = guid{0x77aa99a0, 0x1bd6, 0x484f, [8]byte{0x8b, 0xc7, 0x2c, 0x65, 0x4c, 0x9a, 0x9b, 0x6f}}
	clsidNetworks     = guid{0xdcb00c01, 0x570f, 0x4a9b, [8]byte{0x8d, 0x69, 0x19, 0x9f, 0xdb, 0xa5, 0x72, 0x3b}}
	iidNetworkCost    = guid{0xdcb00008, 0x570f, 0x4a9b, [8]byte{0x8d, 0x69, 0x19, 0x9f, 0xdb, 0xa5, 0x72, 0x3b}}
)

// FullScreen says whether something fills the screen of the person this runs
// for, such as a game, a film or a presentation. A service has no screen and
// is always told no.
func FullScreen() bool {
	const busy, game, presentation = 2, 3, 4
	var state int32
	r, _, _ := userState.Call(uintptr(unsafe.Pointer(&state)))
	return int32(r) >= 0 && (state == busy || state == game || state == presentation)
}

// withCOM runs something that talks to objects of Windows, on one thread.
func withCOM(do func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const manyThreads = 0
	if r, _, _ := coInitializeEx.Call(0, manyThreads); int32(r) >= 0 {
		defer coUninitialize.Call()
	}
	do()
}

func create(class, as *guid) *object {
	const anywhere = 0x17
	var made *object
	if r, _, _ := coCreate.Call(uintptr(unsafe.Pointer(class)), 0, anywhere, uintptr(unsafe.Pointer(as)), uintptr(unsafe.Pointer(&made))); int32(r) < 0 {
		return nil
	}
	return made
}

// Microphone says whether a program of the person this runs for records from
// any microphone now, as one does during a call.
func Microphone() (used bool) {
	const release, capture, connected, anywhere, active = 2, 1, 1, 0x17, 1
	const listDevices, count, item, activate, sessions, state = 3, 3, 4, 3, 5, 3
	withCOM(func() {
		all := create(&clsidDevices, &iidDevices)
		if all == nil {
			return // a computer without sound
		}
		defer all.call(release)
		var devices *object
		if all.call(listDevices, capture, connected, uintptr(unsafe.Pointer(&devices))) != nil || devices == nil {
			return
		}
		defer devices.call(release)
		var n uint32
		devices.call(count, uintptr(unsafe.Pointer(&n)))
		for i := uint32(0); i < n && !used; i++ {
			func() {
				var device, manager, list *object
				if devices.call(item, uintptr(i), uintptr(unsafe.Pointer(&device))) != nil || device == nil {
					return
				}
				defer device.call(release)
				if device.call(activate, uintptr(unsafe.Pointer(&iidSessionManager)), anywhere, 0, uintptr(unsafe.Pointer(&manager))) != nil || manager == nil {
					return
				}
				defer manager.call(release)
				if manager.call(sessions, uintptr(unsafe.Pointer(&list))) != nil || list == nil {
					return
				}
				defer list.call(release)
				var m int32
				list.call(count, uintptr(unsafe.Pointer(&m)))
				for k := int32(0); k < m; k++ {
					var one *object
					if list.call(item, uintptr(k), uintptr(unsafe.Pointer(&one))) != nil || one == nil {
						continue
					}
					var now int32
					if one.call(state, uintptr(unsafe.Pointer(&now))) == nil && now == active {
						used = true
					}
					one.call(release)
				}
			}()
		}
	})
	return used
}

// Battery says whether the computer runs on its battery.
func Battery() bool {
	var s struct {
		line, battery, percent, saver byte
		left, full                    uint32
	}
	r, _, _ := powerStatus.Call(uintptr(unsafe.Pointer(&s)))
	return r != 0 && s.line == 0
}

// Metered says whether the connection to the internet is paid for by what
// goes over it, or has a limit.
func Metered() (paid bool) {
	const release, getCost = 2, 3
	const fixed, variable, overLimit, roaming = 0x2, 0x4, 0x10000, 0x40000
	withCOM(func() {
		networks := create(&clsidNetworks, &iidNetworkCost)
		if networks == nil {
			return
		}
		defer networks.call(release)
		var cost uint32
		if networks.call(getCost, uintptr(unsafe.Pointer(&cost)), 0) == nil {
			paid = cost&(fixed|variable|overLimit|roaming) != 0
		}
	})
	return paid
}

// Awake keeps the computer from going to sleep by itself until the function
// it returns is called.
func Awake() (done func()) {
	end, ended := make(chan struct{}), make(chan struct{})
	go func() {
		// Windows ties the wish to the thread that has it.
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(ended)
		const lasting, system = 0x80000000, 0x1
		executionState.Call(lasting | system)
		<-end
		executionState.Call(lasting)
	}()
	var once sync.Once
	return func() { once.Do(func() { close(end); <-ended }) }
}

var wake struct {
	sync.Mutex
	timer uintptr
	at    time.Time
}

// WakeAt has the computer woken at a time if it sleeps then, and not at all
// for no time. Windows may have been told to allow no such timers.
func WakeAt(at time.Time) {
	wake.Lock()
	defer wake.Unlock()
	if wake.at.Equal(at) {
		return
	}
	if wake.timer == 0 {
		if wake.timer, _, _ = createTimer.Call(0, 0, 0); wake.timer == 0 {
			return
		}
	}
	wake.at = at
	if at.IsZero() {
		cancelTimer.Call(wake.timer)
		return
	}
	ft := syscall.NsecToFiletime(at.UnixNano())
	due := int64(ft.HighDateTime)<<32 | int64(ft.LowDateTime)
	const resume = 1
	setWaitableTimer.Call(wake.timer, uintptr(unsafe.Pointer(&due)), 0, 0, 0, resume)
}
