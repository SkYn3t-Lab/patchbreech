// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build windows

package services

import (
	"sync"
	"syscall"
	"unsafe"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
)

// Running as a Windows service.
//
// Windows starts a service through its service control manager, and
// expects the program to say so to the manager: to register for the
// manager's orders, to report that it is running, and to stop when told.
// A program that does not is ended after thirty seconds as one that did
// not start. This is that conversation, in the calls Windows itself
// documents (StartServiceCtrlDispatcherW, RegisterServiceCtrlHandlerExW,
// SetServiceStatus), with nothing but the standard library.
//
// Started any other way, from a terminal or a task, the first call fails
// at once with "not started by the service control manager" and the
// program runs as it always did.

const (
	serviceWin32OwnProcess = 0x10
	serviceStopPending     = 3
	serviceRunning         = 4
	serviceStopped         = 1
	serviceAcceptStop      = 0x1
	serviceAcceptShutdown  = 0x4
	serviceControlStop     = 1
	serviceControlShutdown = 5
	serviceControlAsk      = 4 // SERVICE_CONTROL_INTERROGATE
	// errorNotAService is ERROR_FAILED_SERVICE_CONTROLLER_CONNECT: the
	// program was not started by the service control manager.
	errorNotAService = 1063
)

type scmStatus struct {
	ServiceType, CurrentState, ControlsAccepted, Win32ExitCode, ServiceSpecificExitCode, CheckPoint, WaitHint uint32
}

type scmEntry struct {
	name *uint16
	proc uintptr
}

var (
	advapi32     = syscall.NewLazyDLL("advapi32.dll")
	scmDispatch  = advapi32.NewProc("StartServiceCtrlDispatcherW")
	scmRegister  = advapi32.NewProc("RegisterServiceCtrlHandlerExW")
	scmSetStatus = advapi32.NewProc("SetServiceStatus")
	scmHandle    uintptr
	scmWork      func()
	scmStopOnce  sync.Once
)

// The name holds no zero byte, so it always converts.
var scmNameForService, _ = syscall.UTF16PtrFromString("patchbreech")

// scmSay tells the manager how the service stands.
func scmSay(state, accepts uint32) {
	st := scmStatus{ServiceType: serviceWin32OwnProcess, CurrentState: state, ControlsAccepted: accepts}
	if state == serviceStopPending {
		st.WaitHint = 20000
	}
	scmSetStatus.Call(scmHandle, uintptr(unsafe.Pointer(&st)))
}

// scmOrders is called by the manager with each order for the service.
func scmOrders(control, _ uint32, _, _ uintptr) uintptr {
	switch control {
	case serviceControlStop, serviceControlShutdown:
		scmSay(serviceStopPending, 0)
		scmStopOnce.Do(func() { close(hostos.ServiceStop) })
	case serviceControlAsk:
		scmSay(serviceRunning, serviceAcceptStop|serviceAcceptShutdown)
	}
	return 0
}

// scmMain is called by the manager, on a thread of its own, to run the
// service: it registers for orders, says it is running, does the work,
// and says it has stopped.
func scmMain(_ uint32, _ **uint16) uintptr {
	h, _, _ := scmRegister.Call(uintptr(unsafe.Pointer(scmNameForService)), syscall.NewCallback(scmOrders), 0)
	if h == 0 {
		return 0
	}
	scmHandle = h
	scmSay(serviceRunning, serviceAcceptStop|serviceAcceptShutdown)
	scmWork()
	scmSay(serviceStopped, 0)
	return 0
}

// AsService runs work as a Windows service when the program was started
// by the service control manager, and says whether it was. When it was
// not, nothing has been done and the caller runs the work itself.
func AsService(work func()) bool {
	scmWork = work
	table := []scmEntry{{scmNameForService, syscall.NewCallback(scmMain)}, {nil, 0}}
	ok, _, err := scmDispatch.Call(uintptr(unsafe.Pointer(&table[0])))
	if ok != 0 {
		return true
	}
	if errno, is := err.(syscall.Errno); is && errno == errorNotAService {
		return false
	}
	return false
}
