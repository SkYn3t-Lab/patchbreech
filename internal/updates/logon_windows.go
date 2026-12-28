// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build windows

package updates

import (
	"errors"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// Somebody who is not signed in has no session to take a token from. For
// an account of the machine itself Windows lets a service that may act as
// part of the system log the person on without a password: LsaLogonUser
// with a "service for user" (S4U) logon, which is what Task Scheduler does
// for a task told to run "whether the user is logged on or not" with no
// password stored. Such a logon has no password to answer another machine
// with and cannot open files the person encrypted; it can use the internet
// and that person's own programs. Task Scheduler itself is no way in: it
// refused the system account's request to register such a task for
// somebody else, "Access is denied".
//
// An account of a domain is logged on the same way by Kerberos, which asks
// a domain controller, so one has to answer. Microsoft's cloud directory
// has no such logon: somebody whose account is there is reached while they
// are signed in.

var (
	secur32                   = syscall.NewLazyDLL(System32("secur32.dll"))
	procLsaRegister           = secur32.NewProc("LsaRegisterLogonProcess")
	procLsaLookupPackage      = secur32.NewProc("LsaLookupAuthenticationPackage")
	procLsaLogonUser          = secur32.NewProc("LsaLogonUser")
	procLsaFreeBuffer         = secur32.NewProc("LsaFreeReturnBuffer")
	procLsaDeregister         = secur32.NewProc("LsaDeregisterLogonProcess")
	procLoadUserProfile       = userenv.NewProc("LoadUserProfileW")
	procUnloadUserProfile     = userenv.NewProc("UnloadUserProfile")
	advapi                    = syscall.NewLazyDLL(System32("advapi32.dll"))
	procLsaNtStatusToError    = advapi.NewProc("LsaNtStatusToWinError")
	procCreateRestrictedToken = advapi.NewProc("CreateRestrictedToken")
	procSetTokenInformation   = advapi.NewProc("SetTokenInformation")
	procDuplicateTokenEx      = advapi.NewProc("DuplicateTokenEx")
	procStringToDescriptor    = advapi.NewProc("ConvertStringSecurityDescriptorToSecurityDescriptorW")
	procDescriptorDacl        = advapi.NewProc("GetSecurityDescriptorDacl")
)

// lsaString is LSA_STRING, and unicodeString is UNICODE_STRING with its
// pointer as a number, because it points into the buffer it is part of.
type lsaString struct {
	Length, MaximumLength uint16
	Buffer                *byte
}

type unicodeString struct {
	Length, MaximumLength uint16
	Buffer                uintptr
}

// s4uLogon is MSV1_0_S4U_LOGON. The two names follow it in one buffer.
type s4uLogon struct {
	MessageType uint32
	Flags       uint32
	User        unicodeString
	Domain      unicodeString
}

type tokenSource struct {
	Name       [8]byte
	Identifier [2]uint32
}

type quotaLimits struct {
	PagedPool, NonPagedPool, MinimumWorkingSet, MaximumWorkingSet, Pagefile uintptr
	Time                                                                    int64
}

// profileInfo is PROFILEINFOW.
type profileInfo struct {
	Size, Flags                                        uint32
	UserName, ProfilePath, DefaultPath, Server, Policy *uint16
	Profile                                            syscall.Handle
}

func newLsaString(s string) lsaString {
	b := append([]byte(s), 0)
	return lsaString{uint16(len(s)), uint16(len(b)), &b[0]}
}

// lsaError turns the status an LSA function answers with into an error.
func lsaError(what string, status uintptr) error {
	code, _, _ := procLsaNtStatusToError.Call(status)
	return fmt.Errorf("%s: %w (status 0x%08x)", what, syscall.Errno(code), uint32(status))
}

// logOnWithoutPassword logs a person on, of this machine (local) or of a
// domain, and hands back the token a program is started with. The two take
// the same structure: MSV1_0_S4U_LOGON and KERB_S4U_LOGON, each with the
// message type 12 and the two names, of the account and of where it is.
//
// With atDesk the token carries the group INTERACTIVE, as at the screen.
// Some programs are open to that group alone: VirtualBox refused a logon
// without it, "E_ACCESSDENIED". It gives no administrative right.
func logOnWithoutPassword(user, domain string, local, atDesk bool) (syscall.Token, error) {
	process := newLsaString("patchbreech")
	var lsa syscall.Handle
	var mode uint32
	if s, _, _ := procLsaRegister.Call(uintptr(unsafe.Pointer(&process)), uintptr(unsafe.Pointer(&lsa)), uintptr(unsafe.Pointer(&mode))); s != 0 {
		return 0, lsaError("Windows did not let this program log people on", s)
	}
	defer procLsaDeregister.Call(uintptr(lsa))
	name := newLsaString("Kerberos")
	if local {
		name = newLsaString("MICROSOFT_AUTHENTICATION_PACKAGE_V1_0")
	}
	var pkg uint32
	if s, _, _ := procLsaLookupPackage.Call(uintptr(lsa), uintptr(unsafe.Pointer(&name)), uintptr(unsafe.Pointer(&pkg))); s != 0 {
		return 0, lsaError("Windows has no logon for this sort of account", s)
	}

	u, err := syscall.UTF16FromString(user)
	if err != nil {
		return 0, err
	}
	d, err := syscall.UTF16FromString(domain)
	if err != nil {
		return 0, err
	}
	head := int(unsafe.Sizeof(s4uLogon{}))
	// A slice of 64-bit numbers, so that the structure is aligned.
	buf := make([]uint64, (head+2*(len(u)+len(d))+7)/8)
	base := unsafe.Pointer(&buf[0])
	names := unsafe.Slice((*uint16)(unsafe.Add(base, head)), len(u)+len(d))
	copy(names, u)
	copy(names[len(u):], d)
	at := func(i, n int) unicodeString {
		return unicodeString{uint16(2 * (n - 1)), uint16(2 * n), uintptr(unsafe.Pointer(&names[i]))}
	}
	const s4u = 12 // MsV1_0S4ULogon, KerbS4ULogon
	*(*s4uLogon)(base) = s4uLogon{MessageType: s4u, User: at(0, len(u)), Domain: at(len(u), len(d))}

	groups := struct {
		Count  uint32
		Groups [1]syscall.SIDAndAttributes
	}{Count: 1}
	var extra unsafe.Pointer
	if atDesk {
		const enabled = 7 // SE_GROUP_MANDATORY, _ENABLED_BY_DEFAULT, _ENABLED
		interactive, err := syscall.StringToSid("S-1-5-4")
		if err != nil {
			return 0, err
		}
		groups.Groups[0] = syscall.SIDAndAttributes{Sid: interactive, Attributes: enabled}
		extra = unsafe.Pointer(&groups)
	}

	source := tokenSource{Name: [8]byte{'p', 'a', 't', 'c', 'h', 'b', 'r', ' '}}
	var (
		profile       uintptr
		profileLength uint32
		logon         [2]uint32
		tok           syscall.Token
		quotas        quotaLimits
		sub           uint32
	)
	// The kind of logon a scheduled task has gives a token that can start a
	// program. Windows lets administrators have it and nobody else, unless
	// a policy says so, and refused it to an ordinary user of a Windows 11
	// machine. A logon as over the network is every user's right.
	const (
		network    = 3
		batch      = 4
		notGranted = 0xc000015b // STATUS_LOGON_TYPE_NOT_GRANTED
	)
	kind, s := uintptr(batch), uintptr(0)
	for {
		s, _, _ = procLsaLogonUser.Call(uintptr(lsa), uintptr(unsafe.Pointer(&process)), kind, uintptr(pkg),
			uintptr(base), uintptr(head+2*len(names)), uintptr(extra), uintptr(unsafe.Pointer(&source)),
			uintptr(unsafe.Pointer(&profile)), uintptr(unsafe.Pointer(&profileLength)), uintptr(unsafe.Pointer(&logon)),
			uintptr(unsafe.Pointer(&tok)), uintptr(unsafe.Pointer(&quotas)), uintptr(unsafe.Pointer(&sub)))
		runtime.KeepAlive(buf)
		runtime.KeepAlive(&groups)
		if profile != 0 {
			procLsaFreeBuffer.Call(profile)
			profile = 0
		}
		if uint32(s) != notGranted || kind == network {
			break
		}
		kind = network
	}
	if s != 0 {
		return 0, lsaError("Windows did not log "+domain+`\`+user+" on", s)
	}
	if kind == network {
		// Its token is one to act as the person with, and a program is
		// started with the other sort.
		const (
			maximumAllowed = 0x02000000
			impersonation  = 2 // SecurityImpersonation
			primary        = 1 // TokenPrimary
		)
		var out syscall.Token
		r, _, err := procDuplicateTokenEx.Call(uintptr(tok), maximumAllowed, 0, impersonation, primary, uintptr(unsafe.Pointer(&out)))
		tok.Close()
		if r == 0 {
			return 0, fmt.Errorf("Windows did not make a token that can start a program for %s\\%s: %w", domain, user, err)
		}
		tok = out
	}
	return withoutAdministration(tok)
}

// withoutAdministration makes sure that what runs as a person runs without
// administrative rights. That matters because the program that is run is in
// a folder the person can write to: with an administrator's full token,
// whatever had been put in its place there would run with every right.
//
// A token that is not elevated stays as it is. For an elevated one Windows
// keeps the limited token beside it when it split the two at the logon, as
// it does for somebody at the screen. It does not split a logon without a
// password: on a Windows 11 machine an administrator's came back whole, at
// the high integrity level. From such a one a limited token is made, with
// the administrators group good only for being refused, the privileges
// that come with it gone, and the integrity level of ordinary programs.
func withoutAdministration(tok syscall.Token) (syscall.Token, error) {
	defer tok.Close()
	elevated, err := isElevated(tok)
	if err != nil {
		return 0, err
	}
	const (
		linkedToken    = 19
		integrityLevel = 25
		owner          = 4
		luaToken       = 4 // CreateRestrictedToken: what a limited administrator has
		groupIntegrity = 0x20
	)
	var out syscall.Token
	if !elevated {
		self, err := syscall.GetCurrentProcess()
		if err != nil {
			return 0, err
		}
		if err := syscall.DuplicateHandle(self, syscall.Handle(tok), self, (*syscall.Handle)(&out), 0, false, syscall.DUPLICATE_SAME_ACCESS); err != nil {
			return 0, err
		}
		return out, nil
	}
	var n uint32
	if err := syscall.GetTokenInformation(tok, linkedToken, (*byte)(unsafe.Pointer(&out)), uint32(unsafe.Sizeof(out)), &n); err != nil {
		if r, _, err := procCreateRestrictedToken.Call(uintptr(tok), luaToken, 0, 0, 0, 0, 0, 0, uintptr(unsafe.Pointer(&out))); r == 0 {
			return 0, fmt.Errorf("Windows did not make a limited token of an administrator's: %w", err)
		}
		medium, err := syscall.StringToSid("S-1-16-8192")
		if err != nil {
			out.Close()
			return 0, err
		}
		label := syscall.SIDAndAttributes{Sid: medium, Attributes: groupIntegrity}
		if r, _, err := procSetTokenInformation.Call(uintptr(out), integrityLevel, uintptr(unsafe.Pointer(&label)), unsafe.Sizeof(label)+uintptr(medium.Len())); r == 0 {
			out.Close()
			return 0, fmt.Errorf("Windows did not lower the integrity level of a token: %w", err)
		}
		// What the person's programs make is theirs, not the administrators'.
		u, err := out.GetTokenUser()
		if err != nil {
			out.Close()
			return 0, err
		}
		if r, _, err := procSetTokenInformation.Call(uintptr(out), owner, uintptr(unsafe.Pointer(&u.User.Sid)), unsafe.Sizeof(u.User.Sid)); r == 0 {
			out.Close()
			return 0, fmt.Errorf("Windows did not set whose a token's files are: %w", err)
		}
		if err := openToOwner(out, u.User.Sid); err != nil {
			out.Close()
			return 0, err
		}
	}
	// Whichever way it came: nothing is run with one that is still elevated.
	if still, err := isElevated(out); err != nil || still {
		out.Close()
		return 0, errors.New("a token without administrative rights could not be had, so nothing is run as this person")
	}
	return out, nil
}

// openToOwner sets who may use what a program makes without saying who
// may: the person and the system. In an administrator's full token that is
// the administrators and the system, and a limited token made of it could
// not use what it had made itself, its own desktop to begin with.
func openToOwner(tok syscall.Token, sid *syscall.SID) error {
	const defaultDacl = 6
	who, err := sid.String()
	if err != nil {
		return err
	}
	text, err := syscall.UTF16PtrFromString("D:(A;;GA;;;" + who + ")(A;;GA;;;SY)")
	if err != nil {
		return err
	}
	var sd uintptr
	if r, _, err := procStringToDescriptor.Call(uintptr(unsafe.Pointer(text)), 1, uintptr(unsafe.Pointer(&sd)), 0); r == 0 {
		return fmt.Errorf("Windows did not take an access list: %w", err)
	}
	defer syscall.LocalFree(syscall.Handle(sd))
	var present, defaulted uint32
	var dacl uintptr
	if r, _, err := procDescriptorDacl.Call(sd, uintptr(unsafe.Pointer(&present)), uintptr(unsafe.Pointer(&dacl)), uintptr(unsafe.Pointer(&defaulted))); r == 0 || present == 0 {
		return fmt.Errorf("Windows did not give an access list back: %w", err)
	}
	if r, _, err := procSetTokenInformation.Call(uintptr(tok), defaultDacl, uintptr(unsafe.Pointer(&dacl)), unsafe.Sizeof(dacl)); r == 0 {
		return fmt.Errorf("Windows did not set a token's default access list: %w", err)
	}
	return nil
}

// isElevated reports whether a token carries administrative rights in use:
// by Windows's own mark, or by an integrity level above that of ordinary
// programs.
func isElevated(tok syscall.Token) (bool, error) {
	const (
		elevation      = 20
		integrityLevel = 25
		medium         = 0x2000
	)
	var is, n uint32
	if err := syscall.GetTokenInformation(tok, elevation, (*byte)(unsafe.Pointer(&is)), 4, &n); err != nil {
		return false, err
	}
	buf := make([]uint64, 16)
	if err := syscall.GetTokenInformation(tok, integrityLevel, (*byte)(unsafe.Pointer(&buf[0])), uint32(8*len(buf)), &n); err != nil {
		return false, err
	}
	s, err := (*syscall.SIDAndAttributes)(unsafe.Pointer(&buf[0])).Sid.String()
	runtime.KeepAlive(buf)
	if err != nil {
		return false, err
	}
	level, err := strconv.Atoi(s[strings.LastIndex(s, "-")+1:])
	if err != nil {
		return false, err
	}
	return is != 0 || level > medium, nil
}

// loadProfile loads a person's part of the registry for as long as
// something runs as them, and hands back what unloads it. Windows counts
// how often it was loaded, so one in use by somebody else stays.
func loadProfile(tok syscall.Token, user string) (func(), error) {
	name, err := syscall.UTF16PtrFromString(user)
	if err != nil {
		return nil, err
	}
	const noUI = 1
	info := profileInfo{Flags: noUI, UserName: name}
	info.Size = uint32(unsafe.Sizeof(info))
	if r, _, err := procLoadUserProfile.Call(uintptr(tok), uintptr(unsafe.Pointer(&info))); r == 0 {
		return nil, fmt.Errorf("Windows did not load the profile of %s: %w", user, err)
	}
	return func() { procUnloadUserProfile.Call(uintptr(tok), uintptr(info.Profile)) }, nil
}

// tokenOf is the token to run something as somebody with, and what to do
// when it has run: from their session when they are signed in, and by a
// logon without a password when they are not.
func tokenOf(who person) (syscall.Token, func(), error) {
	if who.SignedIn {
		// A session's number is given to the next person once it is free.
		if tok, err := sessionToken(who.Session); err == nil {
			if _, sid, err := whose(tok); err == nil && sid == who.SID {
				return tok, func() { tok.Close() }, nil
			}
			tok.Close()
		}
	}
	domain, user, ok := strings.Cut(who.Name, `\`)
	machine, err := syscall.ComputerName()
	if err != nil {
		return 0, nil, err
	}
	local := strings.EqualFold(domain, machine)
	if !ok {
		return 0, nil, fmt.Errorf("%s: %w", who.Name, errAway)
	}
	tok, err := logOnWithoutPassword(user, domain, local, who.AtDesk)
	if err != nil {
		if !local {
			logs.Logf("debug", "Somebody who is not signed in could not be logged on", "who", who.Name, "why", err.Error())
			return 0, nil, fmt.Errorf("%s: %w", who.Name, errAway)
		}
		return 0, nil, err
	}
	unload, err := loadProfile(tok, user)
	if err != nil {
		tok.Close()
		return 0, nil, err
	}
	return tok, func() { unload(); tok.Close() }, nil
}

// profileList is where Windows lists everybody who has a profile here.
const profileList = `SOFTWARE\Microsoft\Windows NT\CurrentVersion\ProfileList`

// Everybody lists the people who have a profile on this machine, whether
// they are signed in or not.
func Everybody() ([]person, error) {
	people, err := signedIn()
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, p := range people {
		seen[p.SID] = true
	}
	path, err := syscall.UTF16PtrFromString(profileList)
	if err != nil {
		return nil, err
	}
	var key syscall.Handle
	if err := syscall.RegOpenKeyEx(syscall.HKEY_LOCAL_MACHINE, path, 0, syscall.KEY_READ, &key); err != nil {
		return nil, fmt.Errorf("the list of people with a profile here cannot be read: %w", err)
	}
	defer syscall.RegCloseKey(key)
	for i := uint32(0); ; i++ {
		var name [256]uint16
		n := uint32(len(name))
		if err := syscall.RegEnumKeyEx(key, i, &name[0], &n, nil, nil, nil, nil); err != nil {
			break // no more
		}
		sid := syscall.UTF16ToString(name[:n])
		// S-1-5-21 begins the accounts of people, of this machine or of a
		// domain, and S-1-12-1 those of Microsoft's cloud directory; the
		// system's own accounts have profiles too.
		if !strings.HasPrefix(sid, "S-1-5-21-") && !strings.HasPrefix(sid, "S-1-12-1-") || seen[sid] {
			continue
		}
		s, err := syscall.StringToSid(sid)
		if err != nil {
			continue
		}
		account, domain, _, err := s.LookupAccount("")
		if err != nil {
			continue // the account was removed and its profile left behind
		}
		seen[sid] = true
		people = append(people, person{Name: domain + `\` + account, SID: sid})
	}
	return people, nil
}
