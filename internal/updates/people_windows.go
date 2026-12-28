// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build windows

package updates

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

// A program installed for one person is in that person's own part of the
// registry and of the disk, and winget run as the system account neither
// lists it nor can update it. Windows gives a service that runs as the
// system account one documented way to act as a person who is signed in:
// WTSEnumerateSessions names the sessions on the machine, and
// WTSQueryUserToken hands "the primary access token of the logged-on user
// specified by the session ID" to a caller "running within the context of
// the LocalSystem account" that has the privilege to act as part of the
// system. A program started with that token runs as that person, with
// that person's rights and no more. Somebody who is not signed in has no
// session; logon_windows.go says how they are reached.
//
// The token of an administrator who is signed in is the limited one that
// person's own programs get, so nothing started with it runs with
// administrative rights, and nothing asks for them.

// System32 is where Windows keeps its own libraries. Each is loaded by its
// whole path, so that a file of the same name beside this program is
// never taken for it.
func System32(name string) string {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	return filepath.Join(root, "System32", name)
}

var (
	wtsapi32                    = syscall.NewLazyDLL(System32("wtsapi32.dll"))
	userenv                     = syscall.NewLazyDLL(System32("userenv.dll"))
	procWTSEnumerateSessions    = wtsapi32.NewProc("WTSEnumerateSessionsW")
	procWTSFreeMemory           = wtsapi32.NewProc("WTSFreeMemory")
	procWTSQueryUserToken       = wtsapi32.NewProc("WTSQueryUserToken")
	procCreateEnvironmentBlock  = userenv.NewProc("CreateEnvironmentBlock")
	procDestroyEnvironmentBlock = userenv.NewProc("DestroyEnvironmentBlock")
)

// wtsSessionInfo is WTS_SESSION_INFOW.
type wtsSessionInfo struct {
	SessionID      uint32
	WinStationName *uint16
	State          uint32
}

// sessionToken takes the token of whoever is signed in to a session. It
// fails for a session nobody is signed in to, and for a caller that is not
// the system account.
func sessionToken(session uint32) (syscall.Token, error) {
	var tok syscall.Token
	r, _, err := procWTSQueryUserToken.Call(uintptr(session), uintptr(unsafe.Pointer(&tok)))
	if r == 0 {
		return 0, err
	}
	return tok, nil
}

// whose names the account a token is of.
func whose(tok syscall.Token) (name, sid string, err error) {
	u, err := tok.GetTokenUser()
	if err != nil {
		return "", "", err
	}
	if sid, err = u.User.Sid.String(); err != nil {
		return "", "", err
	}
	account, domain, _, err := u.User.Sid.LookupAccount("")
	if err != nil {
		return sid, sid, nil // an account with no name to look up goes by its number
	}
	return domain + `\` + account, sid, nil
}

// signedIn lists the people signed in to this machine, each once: at its
// screen, over Remote Desktop, or with a session left disconnected. It
// lists nobody when this program does not run as the system account.
func signedIn() ([]person, error) {
	var info *wtsSessionInfo
	var n uint32
	r, _, err := procWTSEnumerateSessions.Call(0, 0, 1, uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&n)))
	if r == 0 {
		return nil, fmt.Errorf("Windows did not list the sessions on this machine: %w", err)
	}
	defer procWTSFreeMemory.Call(uintptr(unsafe.Pointer(info)))
	var people []person
	seen := map[string]bool{}
	for _, s := range unsafe.Slice(info, n) {
		tok, err := sessionToken(s.SessionID)
		if err != nil {
			continue // nobody is signed in to it
		}
		name, sid, err := whose(tok)
		tok.Close()
		if err != nil || seen[sid] {
			continue
		}
		seen[sid] = true
		people = append(people, person{SignedIn: true, Session: s.SessionID, Name: name, SID: sid})
	}
	return people, nil
}

// environmentOf is the environment Windows gives that person's own
// programs: their folders, their path, their temporary folder.
func environmentOf(tok syscall.Token) ([]string, error) {
	var block *uint16
	r, _, err := procCreateEnvironmentBlock.Call(uintptr(unsafe.Pointer(&block)), uintptr(tok), 0)
	if r == 0 {
		return nil, err
	}
	defer procDestroyEnvironmentBlock.Call(uintptr(unsafe.Pointer(block)))
	var env []string
	// The block is one string after another, each ended by a zero, and the
	// last followed by one more.
	for p := unsafe.Pointer(block); ; {
		n := 0
		for *(*uint16)(unsafe.Add(p, 2*n)) != 0 {
			n++
		}
		if n == 0 {
			break
		}
		env = append(env, syscall.UTF16ToString(unsafe.Slice((*uint16)(p), n)))
		p = unsafe.Add(p, 2*(n+1))
	}
	return env, nil
}

// AsPerson runs commands as somebody with an account here, signed in or
// not (tokenOf).
type AsPerson struct{ Who person }

// Run runs a command as that person and hands back what it printed.
//
// The standard library can start a program with somebody's token, but only
// on the desktop this program is on, which is the system account's and
// closed to an account without administrative rights: Windows ended each
// program started so with status 0xc0000142. Opening that desktop to the
// person would let their programs at the agent's. Started with an empty
// name for the desktop, a program gets one that is the person's own, as
// the page of STARTUPINFO says.
func (a AsPerson) Run(ctx context.Context, name string, args ...string) (string, error) {
	fail := func(err error) (string, error) { return "", fmt.Errorf("%s as %s: %w", name, a.Who.Name, err) }
	tok, done, err := tokenOf(a.Who)
	if err != nil {
		return "", err
	}
	defer done()
	env, err := environmentOf(tok)
	if err != nil {
		return fail(err)
	}
	words := make([]string, 0, len(args)+1)
	for _, w := range append([]string{name}, args...) {
		words = append(words, syscall.EscapeArg(w))
	}
	line, err := syscall.UTF16PtrFromString(strings.Join(words, " "))
	if err != nil {
		return fail(err)
	}
	var block []uint16
	for _, e := range env {
		one, err := syscall.UTF16FromString(e)
		if err != nil {
			return fail(err)
		}
		block = append(block, one...)
	}
	block = append(block, 0)
	var dir *uint16
	if home := envValue(env, "USERPROFILE"); home != "" {
		if dir, err = syscall.UTF16PtrFromString(home); err != nil {
			return fail(err)
		}
	}

	in, err := os.Open(os.DevNull)
	if err != nil {
		return fail(err)
	}
	defer in.Close()
	r, w, err := os.Pipe()
	if err != nil {
		return fail(err)
	}
	defer r.Close()
	pid, handle, err := startWith(tok, line, &block[0], dir, in, w)
	w.Close()
	if err != nil {
		return fail(err)
	}
	proc, err := os.FindProcess(int(pid))
	if err != nil {
		syscall.TerminateProcess(handle, 1)
		syscall.CloseHandle(handle)
		return fail(err)
	}
	syscall.CloseHandle(handle) // held until here so that the number stayed this program's
	defer context.AfterFunc(ctx, func() { proc.Kill(); r.Close() })()
	var out bytes.Buffer
	io.Copy(&out, r)
	state, err := proc.Wait()
	switch {
	case ctx.Err() != nil:
		err = ctx.Err()
	case err == nil && !state.Success():
		err = &exec.ExitError{ProcessState: state}
	}
	if err != nil {
		return out.String(), fmt.Errorf("%s as %s: %w", name, a.Who.Name, err)
	}
	return out.String(), nil
}

// startWith starts a command line with a token, on a desktop of its own,
// reading in and writing both of its outputs to out.
func startWith(tok syscall.Token, line, env, dir *uint16, in, out *os.File) (uint32, syscall.Handle, error) {
	self, err := syscall.GetCurrentProcess()
	if err != nil {
		return 0, 0, err
	}
	// Whatever is inheritable at this moment goes to the new program. This
	// lock is the standard library's own for that: while it is held nothing
	// else in this program makes such a handle or starts anything.
	syscall.ForkLock.Lock()
	defer syscall.ForkLock.Unlock()
	var std [2]syscall.Handle
	for i, f := range []*os.File{in, out} {
		if err := syscall.DuplicateHandle(self, syscall.Handle(f.Fd()), self, &std[i], 0, true, syscall.DUPLICATE_SAME_ACCESS); err != nil {
			return 0, 0, err
		}
		defer syscall.CloseHandle(std[i])
	}
	const (
		createNoWindow     = 0x08000000
		unicodeEnvironment = 0x00000400
	)
	desktop := new(uint16) // the empty string
	si := syscall.StartupInfo{Desktop: desktop, Flags: syscall.STARTF_USESTDHANDLES, StdInput: std[0], StdOutput: std[1], StdErr: std[1]}
	si.Cb = uint32(unsafe.Sizeof(si))
	var pi syscall.ProcessInformation
	if err := syscall.CreateProcessAsUser(tok, nil, line, nil, nil, true, createNoWindow|unicodeEnvironment, env, dir, &si, &pi); err != nil {
		return 0, 0, err
	}
	syscall.CloseHandle(pi.Thread)
	return pi.ProcessId, pi.Process, nil
}

// folderOf is one of that person's folders, by the name Windows gives it
// in their environment (LOCALAPPDATA, USERPROFILE).
func (a AsPerson) folderOf(name string) (string, error) {
	tok, done, err := tokenOf(a.Who)
	if err != nil {
		return "", err
	}
	defer done()
	env, err := environmentOf(tok)
	if err != nil {
		return "", err
	}
	if v := envValue(env, name); v != "" {
		return v, nil
	}
	return "", errors.New(name + " is not in the environment of " + a.Who.Name)
}

// envValue reads one value out of an environment.
func envValue(env []string, name string) string {
	for _, e := range env {
		if k, v, ok := strings.Cut(e, "="); ok && strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

// RunsAsSystem reports whether this program runs as the system account,
// the only one Windows hands another person's token.
func RunsAsSystem() bool {
	tok, err := syscall.OpenCurrentProcessToken()
	if err != nil {
		return false
	}
	defer tok.Close()
	_, sid, err := whose(tok)
	return err == nil && sid == "S-1-5-18"
}
