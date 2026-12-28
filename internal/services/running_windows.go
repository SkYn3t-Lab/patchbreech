package services

import (
	"os"
	"strings"
	"syscall"
	"unsafe"
)

var fullImageName = syscall.NewLazyDLL("kernel32.dll").NewProc("QueryFullProcessImageNameW")

// endRunning ends every other process that runs this program file or what an
// earlier version of it was renamed to. A window of the page stays open when its
// service is gone, to say so, and Windows does not let a file go that is being
// run.
func endRunning(program string) {
	const limitedInformation = 0x1000
	snap, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return
	}
	defer syscall.CloseHandle(snap)
	var e syscall.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = syscall.Process32First(snap, &e); err == nil; err = syscall.Process32Next(snap, &e) {
		if int(e.ProcessID) == os.Getpid() {
			continue
		}
		h, err := syscall.OpenProcess(limitedInformation|syscall.PROCESS_TERMINATE, false, e.ProcessID)
		if err != nil {
			continue
		}
		var path [1024]uint16
		size := uint32(len(path))
		r, _, _ := fullImageName.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&path[0])), uintptr(unsafe.Pointer(&size)))
		runs, _, _ := strings.Cut(strings.ToLower(syscall.UTF16ToString(path[:])), ".old-")
		if r != 0 && runs == strings.ToLower(program) {
			syscall.TerminateProcess(h, 0)
		}
		syscall.CloseHandle(h)
	}
}
