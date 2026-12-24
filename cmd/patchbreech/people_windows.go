// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

//go:build windows

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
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
// session and no token, and nothing here can act as them.
//
// The token of an administrator who is signed in is the limited one that
// person's own programs get, so nothing started with it runs with
// administrative rights, and nothing asks for them.

// system32 is where Windows keeps its own libraries. Each is loaded by its
// whole path, so that a file of the same name beside this program is
// never taken for it.
func system32(name string) string {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	return filepath.Join(root, "System32", name)
}

var (
	wtsapi32                    = syscall.NewLazyDLL(system32("wtsapi32.dll"))
	userenv                     = syscall.NewLazyDLL(system32("userenv.dll"))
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
		people = append(people, person{s.SessionID, name, sid})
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

// asPerson runs commands as somebody who is signed in.
type asPerson struct{ who person }

// command is a command made ready to run as that person, and what has to
// be closed when it has run.
func (a asPerson) command(ctx context.Context, name string, args ...string) (*exec.Cmd, func(), error) {
	tok, err := sessionToken(a.who.Session)
	if err != nil {
		return nil, nil, fmt.Errorf("%s is no longer signed in: %w", a.who.Name, err)
	}
	// A session's number is given to the next person once it is free.
	if _, sid, err := whose(tok); err != nil || sid != a.who.SID {
		tok.Close()
		return nil, nil, fmt.Errorf("%s is no longer signed in", a.who.Name)
	}
	env, err := environmentOf(tok)
	if err != nil {
		tok.Close()
		return nil, nil, fmt.Errorf("Windows did not give the environment of %s: %w", a.who.Name, err)
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = env
	cmd.Dir = envValue(env, "USERPROFILE")
	const createNoWindow = 0x08000000
	cmd.SysProcAttr = &syscall.SysProcAttr{Token: tok, HideWindow: true, CreationFlags: createNoWindow}
	return cmd, func() { tok.Close() }, nil
}

// Run runs a command as that person and hands back what it printed.
func (a asPerson) Run(ctx context.Context, name string, args ...string) (string, error) {
	cmd, done, err := a.command(ctx, name, args...)
	if err != nil {
		return "", err
	}
	defer done()
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return stdout.String(), fmt.Errorf("%s as %s: %w: %s", name, a.who.Name, err, strings.SplitN(msg, "\n", 2)[0])
		}
		return stdout.String(), fmt.Errorf("%s as %s: %w", name, a.who.Name, err)
	}
	return stdout.String(), nil
}

// folderOf is one of that person's folders, by the name Windows gives it
// in their environment (LOCALAPPDATA, USERPROFILE).
func (a asPerson) folderOf(name string) (string, error) {
	tok, err := sessionToken(a.who.Session)
	if err != nil {
		return "", err
	}
	defer tok.Close()
	env, err := environmentOf(tok)
	if err != nil {
		return "", err
	}
	if v := envValue(env, name); v != "" {
		return v, nil
	}
	return "", errors.New(name + " is not in the environment of " + a.who.Name)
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

// runsAsSystem reports whether this program runs as the system account,
// the only one Windows hands another person's token.
func runsAsSystem() bool {
	tok, err := syscall.OpenCurrentProcessToken()
	if err != nil {
		return false
	}
	defer tok.Close()
	_, sid, err := whose(tok)
	return err == nil && sid == "S-1-5-18"
}
