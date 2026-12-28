// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// An uninstaller that asks a question must be where somebody can answer it. A
// service has a desktop nobody sees, and a window opened there waits for ever:
// AnyDesk's did, started by winget, which runs the one command a program
// names even when that program has none for an uninstall without questions.
//
// So what a program wrote down for Windows' list is read first. One that is
// known to ask is opened on the screen of the person whose page this is, with
// administrative rights where that person has them. One that should be quiet
// is watched, and when it opens a window all the same and then does nothing,
// it is ended and opened on the screen as well.

const (
	unseenFor = 45 * time.Second // how long a window nobody sees may do nothing
	answerIn  = 30 * time.Minute // how long an uninstaller on the screen waits for its person
)

// ErrCanceled is an uninstall that was called off.
var ErrCanceled = errors.New("You canceled it. The program is still installed.")

func (r Removal) tell(step string) {
	if r.Told != nil {
		r.Told(step)
	}
}

// removeHere takes a program off this Windows. quietly is how one that asks
// nothing is taken off.
func removeHere(ctx context.Context, r Removal, quietly func(context.Context, Removal) (string, error)) (string, error) {
	if !oneArgument(r.Name) {
		return "", fmt.Errorf("%q does not name a program", r.Name)
	}
	out, err := hostos.Powershell(ctx, hostos.Local{}, windowsRemoveScript, "-Name", r.Name, "-Look")
	if err != nil {
		return out, err
	}
	l := windowsLook(out)
	switch l.how {
	case "asks":
		return atDesk(ctx, r, l)
	case "own": // winget would run this one without the words that keep it quiet
		quietly = windowsRemover{hostos.Local{}}.Remove
	}
	return watched(ctx, r, l, quietly)
}

// watched runs an uninstaller that should ask nothing, and ends it when it
// waits for an answer all the same or when ctx ends.
func watched(ctx context.Context, r Removal, l windowsLooked, quietly func(context.Context, Removal) (string, error)) (string, error) {
	type ended struct {
		out string
		err error
	}
	k := &kin{root: uint32(os.Getpid()), since: time.Now(), near: true}
	done := make(chan ended, 1)
	go func() {
		out, err := quietly(ctx, r)
		done <- ended{out, err}
	}()
	every := time.NewTicker(2 * time.Second)
	defer every.Stop()
	var still time.Time
	var spent time.Duration
	for {
		select {
		case e := <-done:
			return e.out, e.err
		case <-ctx.Done():
			k.end()
			e := <-done
			return e.out, ErrCanceled
		case <-every.C:
		}
		alive := k.look()
		now := busyFor(alive)
		if len(windowsOf(alive)) == 0 || now-spent > 250*time.Millisecond {
			still, spent = time.Time{}, now
			continue
		}
		if still.IsZero() {
			still = time.Now()
		}
		if time.Since(still) < unseenFor {
			continue
		}
		logs.Logf("warn", "An uninstaller asks a question where nobody sees it; it is opened on the screen instead", "program", r.Name)
		k.end()
		<-done
		return atDesk(ctx, r, l)
	}
}

// atDesk opens a program's own uninstaller on the screen of the person whose
// page this is, and waits until it has ended or the program is gone.
func atDesk(ctx context.Context, r Removal, l windowsLooked) (string, error) {
	if l.file == "" {
		return "", windowsRemoved("result\tmissing")
	}
	people, err := signedIn()
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(people, func(p person) bool { return r.Desk != "" && p.SID == r.Desk })
	if i < 0 {
		return "", windowsRemoved("result\tasks")
	}
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	tok, err := sessionToken(people[i].Session)
	if err != nil {
		return "", err
	}
	defer tok.Close()
	if full, ok := fullToken(tok); ok {
		defer full.Close()
		tok = full
	}
	var line []string
	for _, a := range []string{self, "home", "uninstaller", l.file, l.words} {
		line = append(line, syscall.EscapeArg(a))
	}
	p, err := startShown(tok, strings.Join(line, " "))
	if err != nil {
		return "", err
	}
	defer syscall.CloseHandle(p.Process)
	logs.Logf("info", "The program's own uninstaller asks questions and is open on the screen", "program", r.Name, "file", l.file)
	r.tell("desk")
	k := &kin{root: p.ProcessId, since: time.Now().Add(-time.Minute)}
	late, gone := time.Now().Add(answerIn), time.Time{}
	for {
		if got, _ := syscall.WaitForSingleObject(p.Process, 1000); got == syscall.WAIT_OBJECT_0 {
			var code uint32
			syscall.GetExitCodeProcess(p.Process, &code)
			switch {
			case !listedAt(l.key):
				return "", nil
			case code == consentRefused:
				return "", errors.New("Windows asked for an administrator's consent and did not get it.")
			}
			return "", errors.New("Its uninstaller was closed, and the program is still installed.")
		}
		k.look()
		switch {
		case ctx.Err() != nil:
			k.end()
			return "", ErrCanceled
		case time.Now().After(late):
			k.end()
			return "", errors.New("Its uninstaller was open on the screen for 30 minutes without an answer, and was closed.")
		case gone.IsZero() && !listedAt(l.key):
			gone = time.Now()
		case !gone.IsZero() && time.Since(gone) > 20*time.Second:
			return "", nil // what is still open says goodbye, or asks why
		}
	}
}

// listedAt says whether a key of the machine's registry is there.
func listedAt(key string) bool {
	path, err := syscall.UTF16PtrFromString(key)
	if key == "" || err != nil {
		return true
	}
	const read64 = syscall.KEY_READ | syscall.KEY_WOW64_64KEY
	var h syscall.Handle
	if err := syscall.RegOpenKeyEx(syscall.HKEY_LOCAL_MACHINE, path, 0, read64, &h); err != nil {
		return !errors.Is(err, syscall.ERROR_FILE_NOT_FOUND)
	}
	syscall.RegCloseKey(h)
	return true
}

// fullToken is the other half of an administrator's token: Windows gives the
// programs of a person who is signed in the half without administrative
// rights, and hands the system account the whole one.
func fullToken(tok syscall.Token) (syscall.Token, bool) {
	const (
		elevationType = 18
		linkedToken   = 19
		limited       = 3
	)
	var kind, n uint32
	if syscall.GetTokenInformation(tok, elevationType, (*byte)(unsafe.Pointer(&kind)), 4, &n) != nil || kind != limited {
		return 0, false
	}
	var full syscall.Token
	if syscall.GetTokenInformation(tok, linkedToken, (*byte)(unsafe.Pointer(&full)), uint32(unsafe.Sizeof(full)), &n) != nil {
		return 0, false
	}
	return full, true
}

// The programs one program started, and those they started, followed from one
// look to the next: an uninstaller often copies itself elsewhere, starts the
// copy and ends.
type kin struct {
	root  uint32
	since time.Time // what the root started before this is not looked at
	near  bool      // leave out what kid in another session
	seen  map[uint32]time.Time
}

type kid struct {
	id   uint32
	name string
}

var (
	kernel32         = syscall.NewLazyDLL(System32("kernel32.dll"))
	procSessionOf    = kernel32.NewProc("ProcessIdToSessionId")
	user32           = syscall.NewLazyDLL(System32("user32.dll"))
	procEnumWindows  = user32.NewProc("EnumWindows")
	procWindowStyle  = user32.NewProc("GetWindowLongW")
	procWindowOwner  = user32.NewProc("GetWindowThreadProcessId")
	procWindowRect   = user32.NewProc("GetWindowRect")
	procClassName    = user32.NewProc("GetClassNameW")
	procPlaceWindow  = user32.NewProc("SetWindowPos")
	procFrontWindow  = user32.NewProc("SetForegroundWindow")
	shell32          = syscall.NewLazyDLL(System32("shell32.dll"))
	procShellExecute = shell32.NewProc("ShellExecuteExW")
)

func sessionOf(pid uint32) uint32 {
	var s uint32
	if r, _, _ := procSessionOf.Call(uintptr(pid), uintptr(unsafe.Pointer(&s))); r == 0 {
		return ^uint32(0)
	}
	return s
}

// times says when a process began and how long it has kept a processor busy.
func times(pid uint32) (born time.Time, busy time.Duration, ok bool) {
	const limitedInformation = 0x1000
	h, err := syscall.OpenProcess(limitedInformation, false, pid)
	if err != nil {
		return
	}
	defer syscall.CloseHandle(h)
	var created, exited, kernel, user syscall.Filetime
	if syscall.GetProcessTimes(h, &created, &exited, &kernel, &user) != nil {
		return
	}
	span := func(f syscall.Filetime) time.Duration {
		return time.Duration(int64(f.HighDateTime)<<32|int64(f.LowDateTime)) * 100
	}
	return time.Unix(0, created.Nanoseconds()), span(kernel) + span(user), true
}

// look brings what is known up to date and returns the ones that run.
func (k *kin) look() []kid {
	if k.seen == nil {
		k.seen = map[uint32]time.Time{}
	}
	snap, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer syscall.CloseHandle(snap)
	type one struct {
		kid
		parent uint32
		born   time.Time
	}
	var all []one
	var e syscall.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = syscall.Process32First(snap, &e); err == nil; err = syscall.Process32Next(snap, &e) {
		all = append(all, one{kid: kid{e.ProcessID, strings.ToLower(syscall.UTF16ToString(e.ExeFile[:]))}, parent: e.ParentProcessID})
	}
	mine := sessionOf(k.root)
	alive := map[uint32]bool{}
	var out []kid
	for more := true; more; {
		more = false
		for i := range all {
			p := &all[i]
			from, child := k.seen[p.parent]
			if p.parent == k.root {
				from, child = k.since, true
			}
			if alive[p.id] || !child || p.id == k.root {
				continue
			}
			if p.born.IsZero() {
				var ok bool
				if p.born, _, ok = times(p.id); !ok {
					p.born = time.Now()
				}
			}
			// The number of a process that ended is given out again.
			if p.born.Before(from.Add(-time.Second)) || k.near && sessionOf(p.id) != mine {
				continue
			}
			if _, known := k.seen[p.id]; !known {
				k.seen[p.id] = p.born
			}
			alive[p.id], more = true, true
			out = append(out, p.kid)
		}
	}
	return out
}

// allNamed lists the processes with this name, whoever started them.
func allNamed(name string) []kid {
	snap, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer syscall.CloseHandle(snap)
	var out []kid
	var e syscall.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = syscall.Process32First(snap, &e); err == nil; err = syscall.Process32Next(snap, &e) {
		if strings.EqualFold(syscall.UTF16ToString(e.ExeFile[:]), name) {
			out = append(out, kid{e.ProcessID, name})
		}
	}
	return out
}

// end ends them all, and the root when it is not this program.
func (k *kin) end() {
	for range 3 { // one may have started another meanwhile
		alive := k.look()
		if int(k.root) != os.Getpid() {
			alive = append(alive, kid{id: k.root})
		}
		for _, p := range alive {
			if h, err := syscall.OpenProcess(syscall.PROCESS_TERMINATE, false, p.id); err == nil {
				syscall.TerminateProcess(h, 1)
				syscall.CloseHandle(h)
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// busyFor is how long an uninstaller has kept a processor busy. What started
// it only waits, however busily, and Windows Installer works for it in a
// service of its own.
func busyFor(list []kid) time.Duration {
	var all time.Duration
	for _, p := range slices.Concat(list, allNamed("msiexec.exe")) {
		if slices.Contains([]string{"winget.exe", "windowspackagemanagerserver.exe", "powershell.exe", "pwsh.exe", "conhost.exe"}, p.name) {
			continue
		}
		_, busy, _ := times(p.id)
		all += busy
	}
	return all
}

var seeing struct {
	sync.Mutex
	of map[uintptr]uint32
}

// Windows' own callback numbers are few and never given back, so there is one.
var seeWindow = syscall.NewCallback(func(w, _ uintptr) uintptr {
	// Its style says whether a window was shown. On a desktop without a screen
	// Windows calls none visible.
	const style, visible = ^uintptr(15), 0x10000000 // the style is number -16
	if is, _, _ := procWindowStyle.Call(w, style); is&visible == 0 {
		return 1
	}
	var at [4]int32
	procWindowRect.Call(w, uintptr(unsafe.Pointer(&at)))
	if at[2] <= at[0] || at[3] <= at[1] {
		return 1
	}
	var pid uint32
	procWindowOwner.Call(w, uintptr(unsafe.Pointer(&pid)))
	seeing.of[w] = pid
	return 1
})

// windowsOf lists the windows of these programs that would be seen if
// somebody looked at this desktop. A console is none that asks: what runs in
// one is told not to.
func windowsOf(list []kid) []uintptr {
	if len(list) == 0 {
		return nil
	}
	seeing.Lock()
	defer seeing.Unlock()
	seeing.of = map[uintptr]uint32{}
	procEnumWindows.Call(seeWindow, 0)
	var out []uintptr
	for w, pid := range seeing.of {
		var class [64]uint16
		procClassName.Call(w, uintptr(unsafe.Pointer(&class)), uintptr(len(class)))
		if name := syscall.UTF16ToString(class[:]); name == "ConsoleWindowClass" || name == "PseudoConsoleWindow" {
			continue
		}
		if slices.ContainsFunc(list, func(p kid) bool { return p.id == pid }) {
			out = append(out, w)
		}
	}
	return out
}

// What Windows says when the question for consent is answered with no.
const consentRefused = 1223

// RunUninstaller runs a program's own uninstaller on the desktop this program
// is on, brings its windows to the front, and returns its exit code once it
// and what it started have ended. It is what the service starts there.
func RunUninstaller(file, words string) int {
	k := &kin{root: uint32(os.Getpid()), since: time.Now()}
	line := syscall.EscapeArg(file)
	if words != "" {
		line += " " + words
	}
	const newConsole = 0x10 // one that asks in a console gets one that is seen
	var first syscall.Handle
	cmd := exec.Command(file)
	cmd.Dir = System32("") // not the folder that is about to go
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: line, CreationFlags: newConsole}
	if IsAdmin() {
		if err := cmd.Start(); err != nil {
			fmt.Fprintln(os.Stderr, err.Error())
			return 1
		}
		defer cmd.Wait()
		const query = 0x1000 | syscall.SYNCHRONIZE
		first, _ = syscall.OpenProcess(query, false, uint32(cmd.Process.Pid))
	} else {
		var no syscall.Errno
		if first, no = asAdministrator(file, words); no != 0 {
			return int(no)
		}
	}
	if first == 0 {
		return 1
	}
	defer syscall.CloseHandle(first)
	shown := map[uintptr]bool{}
	for {
		alive := slices.DeleteFunc(k.look(), func(p kid) bool {
			// A page in the browser that asks why is no part of it.
			return slices.Contains([]string{"msedge.exe", "chrome.exe", "firefox.exe", "brave.exe", "opera.exe", "iexplore.exe", "explorer.exe", "conhost.exe"}, p.name)
		})
		for _, w := range windowsOf(alive) {
			if !shown[w] {
				shown[w] = true
				const noMoveNoSize = 0x0001 | 0x0002
				procPlaceWindow.Call(w, ^uintptr(0), 0, 0, 0, 0, noMoveNoSize)   // above every window
				procPlaceWindow.Call(w, ^uintptr(0)-1, 0, 0, 0, 0, noMoveNoSize) // and no longer kept there
				procFrontWindow.Call(w)
			}
		}
		if got, _ := syscall.WaitForSingleObject(first, 250); got == syscall.WAIT_OBJECT_0 && len(alive) == 0 {
			var code uint32
			syscall.GetExitCodeProcess(first, &code)
			return int(code)
		}
	}
}

// shellExecuteInfo is SHELLEXECUTEINFOW.
type shellExecuteInfo struct {
	size       uint32
	mask       uint32
	window     uintptr
	verb       *uint16
	file       *uint16
	parameters *uint16
	directory  *uint16
	show       int32
	instance   uintptr
	idList     uintptr
	class      *uint16
	classKey   uintptr
	hotKey     uint32
	icon       uintptr
	process    syscall.Handle
}

// asAdministrator starts a program after Windows has asked for an
// administrator's consent.
func asAdministrator(file, words string) (syscall.Handle, syscall.Errno) {
	const keepProcessAndWait = 0x40 | 0x100
	verb, _ := syscall.UTF16PtrFromString("runas")
	name, err := syscall.UTF16PtrFromString(file)
	if err != nil {
		return 0, syscall.EINVAL
	}
	with, err := syscall.UTF16PtrFromString(words)
	if err != nil {
		return 0, syscall.EINVAL
	}
	dir, _ := syscall.UTF16PtrFromString(System32(""))
	s := shellExecuteInfo{mask: keepProcessAndWait, verb: verb, file: name, parameters: with, directory: dir, show: 1}
	s.size = uint32(unsafe.Sizeof(s))
	if r, _, e := procShellExecute.Call(uintptr(unsafe.Pointer(&s))); r == 0 {
		no, _ := e.(syscall.Errno)
		if no == 0 {
			no = syscall.EINVAL
		}
		return 0, no
	}
	return s.process, 0
}
