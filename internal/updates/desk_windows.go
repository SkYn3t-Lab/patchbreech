// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"syscall"
	"time"
	"unsafe"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// KeepAtDesk keeps a program running on the desktop of one account for as long
// as it is signed in, with that account's own rights and no more: Windows hands
// out the token of a session without its administrative half. It is for the
// service of the system account, and returns when ctx ends, with the programs
// it started ended too. A program that ends well was closed by its person and
// is left alone until the next sign-in; one that ends otherwise is started
// again after a minute.
func KeepAtDesk(ctx context.Context, sid, program string, args ...string) {
	type started struct {
		process syscall.Handle // 0 once it has ended
		again   time.Time      // when it is to be started again; zero is not before the next sign-in
	}
	of := map[uint32]*started{}
	line := syscall.EscapeArg(program)
	for _, a := range args {
		line += " " + syscall.EscapeArg(a)
	}
	look := func() {
		people, err := signedIn()
		if err != nil {
			return
		}
		there := map[uint32]bool{}
		for _, who := range people {
			if who.SID != sid {
				continue
			}
			there[who.Session] = true
			s := of[who.Session]
			if s != nil && s.process != 0 {
				if got, _ := syscall.WaitForSingleObject(s.process, 0); got != syscall.WAIT_OBJECT_0 {
					continue
				}
				var code uint32
				syscall.GetExitCodeProcess(s.process, &code)
				syscall.CloseHandle(s.process)
				s.process = 0
				if code != 0 {
					s.again = time.Now().Add(time.Minute)
				}
			}
			if s != nil && (s.again.IsZero() || time.Now().Before(s.again)) {
				continue
			}
			p, err := startAtDesk(who.Session, line)
			if err != nil {
				logs.Logf("warn", "The icon beside the clock could not be started; it is tried again in a minute", "why", err)
				of[who.Session] = &started{again: time.Now().Add(time.Minute)}
				continue
			}
			of[who.Session] = &started{process: p}
		}
		for session, s := range of {
			if !there[session] {
				if s.process != 0 {
					syscall.CloseHandle(s.process)
				}
				delete(of, session)
			}
		}
	}
	every := time.NewTicker(5 * time.Second)
	defer every.Stop()
	for {
		look()
		select {
		case <-ctx.Done():
			for _, s := range of {
				if s.process != 0 {
					syscall.TerminateProcess(s.process, 0)
					syscall.CloseHandle(s.process)
				}
			}
			return
		case <-every.C:
		}
	}
}

// startAtDesk starts a command line on the desktop somebody sees.
func startAtDesk(session uint32, line string) (syscall.Handle, error) {
	tok, err := sessionToken(session)
	if err != nil {
		return 0, err
	}
	defer tok.Close()
	p, err := startShown(tok, line)
	return p.Process, err
}

// startShown starts a command line on the desktop of the session a token is of,
// with the rights that token has.
func startShown(tok syscall.Token, line string) (pi syscall.ProcessInformation, err error) {
	var block *uint16
	if r, _, err := procCreateEnvironmentBlock.Call(uintptr(unsafe.Pointer(&block)), uintptr(tok), 0); r == 0 {
		return pi, err
	}
	defer procDestroyEnvironmentBlock.Call(uintptr(unsafe.Pointer(block)))
	command, err := syscall.UTF16PtrFromString(line)
	if err != nil {
		return pi, err
	}
	desktop, _ := syscall.UTF16PtrFromString(`winsta0\default`)
	dir, _ := syscall.UTF16PtrFromString(System32(""))
	const (
		createNoWindow     = 0x08000000
		unicodeEnvironment = 0x00000400
	)
	si := syscall.StartupInfo{Desktop: desktop}
	si.Cb = uint32(unsafe.Sizeof(si))
	if err := syscall.CreateProcessAsUser(tok, nil, command, nil, nil, false, createNoWindow|unicodeEnvironment, block, dir, &si, &pi); err != nil {
		return pi, err
	}
	syscall.CloseHandle(pi.Thread)
	return pi, nil
}
