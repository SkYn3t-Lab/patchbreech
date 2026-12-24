// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// The checks for Windows. They have the same shape as the ones for Linux
// in compliance_checks.go: an id that never changes, a group, a title, one
// sentence on why it matters and a function that decides it from the facts,
// which here come from compliance_microsoft_facts.ps1.
//
// Every check is written from Microsoft's own documentation of what it asks
// about: the reference pages of the cmdlets and management classes the
// facts script calls (Get-NetFirewallProfile, Get-MpComputerStatus,
// Get-BitLockerVolume, Confirm-SecureBootUEFI, Win32_UserAccount,
// Win32_TSGeneralSetting, Get-SmbServerConfiguration, Win32_DeviceGuard),
// of secedit and auditpol, and the pages that describe each security policy
// setting and the registry value it is kept in. Where a check holds a
// number to a bar, the bar is the one those pages advise, or patchbreech's
// own, and the title says which number it is.

const complianceWindowsCatalog = "windows-1"

func winCheck(id, group, title, why string, run func(f facts) verdict, ids ...string) complianceCheck {
	return complianceCheck{id, group, title, why, refs(ids...), run}
}

var complianceWindowsChecks = []complianceCheck{
	// The firewall, as it is in effect.
	winFirewallOn("win-fw-domain", "Domain", "The firewall is on for domain networks"),
	winFirewallOn("win-fw-private", "Private", "The firewall is on for private networks"),
	winFirewallOn("win-fw-public", "Public", "The firewall is on for public networks"),
	winCheck("win-fw-inbound", "network", "The firewall refuses incoming connections no rule allows",
		"With the default set to allow, every program that listens is reachable whether or not anyone decided it should be.",
		checkWinFirewallInbound, "SC-7", "CM-7"),

	// Protection against malicious software, and of the disk and the start-up.
	winCheck("win-av-realtime", "protection", "Microsoft Defender checks files as they are opened",
		"With real-time protection off, malicious software is found only by a later scan, after it has run.",
		checkWinRealtime, "SI-3"),
	winCheck("win-av-tamper", "protection", "Microsoft Defender's settings cannot be changed by other programs",
		"The first thing malicious software with administrative rights does is switch the antivirus off; tamper protection refuses that.",
		checkWinTamper, "SI-3", "CM-5"),
	winCheck("win-av-signatures", "protection", "Microsoft Defender's definitions are no more than a week old",
		"Definitions are how new malicious software is recognized, and they are published several times a day.",
		checkWinSignatures, "SI-3"),
	winCheck("win-bitlocker-system", "protection", "BitLocker protects the system drive",
		"Without it, whoever takes the disk or starts the machine from another one reads everything on it.",
		checkWinBitLocker, "SC-28", "MP-5"),
	winCheck("win-secure-boot", "protection", "Secure Boot is on",
		"It keeps the firmware from starting a boot loader nobody signed, which is where the most persistent malicious software hides.",
		checkWinSecureBoot, "SI-7"),
	winCheck("win-lsa-protection", "protection", "The process that holds sign-in secrets is protected",
		"With LSA protection off, any program with administrative rights can read passwords and tickets out of that process's memory.",
		checkWinLSAProtection, "AC-6", "IA-5", "SC-39"),
	winCheck("win-credential-guard", "protection", "Credential Guard keeps sign-in secrets out of the system's reach",
		"It holds them where even the system's own kernel cannot read them, so taking over the machine does not give away its users' credentials.",
		checkWinCredentialGuard, "IA-5", "SC-39"),

	// User Account Control.
	winCheck("win-uac-enabled", "protection", "User Account Control is on",
		"With it off, everything an administrator starts runs with full rights and nothing asks first.",
		winPolicyValue("EnableLUA", func(n int) bool { return n == 1 }, "1",
			"Set the policy \"User Account Control: Run all administrators in Admin Approval Mode\" to Enabled, then restart."), "AC-6", "CM-6"),
	winCheck("win-uac-admin-prompt", "protection", "An administrator is asked before a program is given full rights",
		"Set to elevate without asking, any program an administrator runs can take full rights unseen.",
		winPolicyValue("ConsentPromptBehaviorAdmin", func(n int) bool { return n >= 1 && n <= 5 }, "2",
			"Set the policy \"User Account Control: Behavior of the elevation prompt for administrators in Admin Approval Mode\" to a setting that prompts, such as \"Prompt for consent on the secure desktop\"."), "AC-6", "CM-6"),
	winCheck("win-uac-secure-desktop", "protection", "The question about full rights is asked on the secure desktop",
		"On the ordinary desktop another program can press the button or draw over the question.",
		winPolicyValue("PromptOnSecureDesktop", func(n int) bool { return n == 1 }, "1",
			"Set the policy \"User Account Control: Switch to the secure desktop when prompting for elevation\" to Enabled."), "AC-6", "CM-6"),
	winCheck("win-uac-remote", "protection", "A local administrator who connects over the network does not get full rights",
		"Otherwise one local administrator password that is the same on several machines opens all of them from any of them.",
		checkWinRemoteUAC, "AC-6", "AC-17"),

	// Accounts and passwords.
	winBuiltIn("win-acct-administrator", "500", "The built-in Administrator account is disabled",
		"It exists under a known identifier on every machine and never locks out, so it is the account that is guessed at.",
		"Disable-LocalUser -SID <its SID>, after making sure another administrator account can sign in."),
	winBuiltIn("win-acct-guest", "501", "The built-in Guest account is disabled",
		"It lets anyone use the machine without a password.",
		"Disable-LocalUser -SID <its SID>."),
	winCheck("win-acct-password-required", "accounts", "Every local account that can sign in must have a password",
		"An account marked as needing no password may have none, whatever the password policy says.",
		checkWinPasswordRequired, "IA-5", "IA-5(1)"),
	winCheck("win-acct-password-expires", "accounts", "No local account that can sign in has a password that never expires",
		"A password that never expires stays good for as long as it takes to steal or guess it.",
		checkWinPasswordExpires, "IA-5(1)"),
	winSecPolicy("win-pw-length", "Passwords must be at least eight characters long",
		"Every character less makes a password many times quicker to guess, and at 0 an account may have none.",
		"MinimumPasswordLength", func(n int) bool { return n >= 8 }, "net accounts /minpwlen:8"),
	winSecPolicy("win-pw-complexity", "Passwords must mix kinds of characters",
		"Without the rule, a password of one word in small letters is accepted.",
		"PasswordComplexity", func(n int) bool { return n == 1 },
		"Enable \"Password must meet complexity requirements\" in the local security policy (secpol.msc, Account Policies, Password Policy)."),
	winSecPolicy("win-pw-history", "The last 24 passwords cannot be used again",
		"Without a history a user made to change a password changes it and then changes it straight back.",
		"PasswordHistorySize", func(n int) bool { return n >= 24 }, "net accounts /uniquepw:24"),
	winSecPolicy("win-pw-max-age", "Passwords expire within a year",
		"A password that never expires stays good for as long as it takes to steal or guess it.",
		"MaximumPasswordAge", func(n int) bool { return n >= 1 && n <= 365 }, "net accounts /maxpwage:365 (or fewer days)"),
	winSecPolicy("win-pw-min-age", "A new password must be kept for at least a day",
		"Without a minimum age the password history is run through in a minute to get the old password back.",
		"MinimumPasswordAge", func(n int) bool { return n >= 1 }, "net accounts /minpwage:1"),
	winSecPolicy("win-pw-reversible", "Passwords are not stored in a form that can be turned back into the password",
		"Stored that way, whoever reads the account database has every password itself and not a hash to guess at.",
		"ClearTextPassword", func(n int) bool { return n == 0 },
		"Disable \"Store passwords using reversible encryption\" in the local security policy (secpol.msc, Account Policies, Password Policy)."),
	winSecPolicy("win-lockout-threshold", "An account locks after at most ten failed sign-ins",
		"With no lockout a password can be guessed at as fast as the machine answers.",
		"LockoutBadCount", func(n int) bool { return n >= 1 && n <= 10 }, "net accounts /lockoutthreshold:10"),
	winCheck("win-lockout-duration", "accounts", "A locked account stays locked for at least fifteen minutes",
		"A lock that lifts after a moment slows guessing down by almost nothing.",
		checkWinLockoutDuration, "AC-7"),
	winCheck("win-screen-lock", "accounts", "The machine locks itself within fifteen minutes without input, whoever is signed in",
		"A session left open at an empty desk is open to whoever walks past.",
		checkWinScreenLock, "AC-11"),
	winCheck("win-auto-logon", "accounts", "Nobody is signed in automatically when the machine starts",
		"Automatic sign-in opens a session for whoever switches the machine on, and keeps the password in the registry in plain text.",
		checkWinAutoLogon, "IA-2", "IA-5"),

	// Updates.
	winCheck("win-updates-automatic", "system", "Automatic updates are not switched off",
		"A fix that waits for someone to install it leaves the hole open for as long as it waits.",
		checkWinUpdates, "SI-2"),

	// Reaching the machine from elsewhere.
	winCheck("win-rdp-nla", "remote", "Remote Desktop asks who is connecting before it opens a session",
		"Without Network Level Authentication anyone who can reach the port gets a sign-in screen, and the session behind it, to attack.",
		checkWinRDP, "AC-17", "IA-2"),
	winCheck("win-winrm", "remote", "Windows Remote Management takes no unencrypted traffic and no Basic sign-in",
		"Either one sends what is typed, passwords included, where anyone on the network can read it.",
		checkWinRM, "AC-17", "SC-8"),
	winCheck("win-remote-registry", "remote", "The Remote Registry service is disabled",
		"It lets the registry be read and changed over the network, which few machines need and attackers use.",
		checkWinRemoteRegistry, "CM-7"),

	// File sharing and sign-in over the network.
	winCheck("win-smb1-server", "network", "The machine does not serve files over SMB version 1",
		"SMB 1 has no protection against tampering and is the protocol the largest worms of the last decade spread through.",
		winSMB("smb.server", "the file server's settings (Get-SmbServerConfiguration)", "EnableSMB1Protocol", "False",
			"Set-SmbServerConfiguration -EnableSMB1Protocol $false"), "CM-7", "SC-8"),
	winCheck("win-smb1-client", "network", "The machine does not connect to file servers over SMB version 1",
		"A client that still speaks SMB 1 can be talked down to it by whoever sits between it and the server.",
		checkWinSMB1Client, "CM-7", "SC-8"),
	winCheck("win-smb-signing-server", "network", "The file server insists that clients sign what they send",
		"Unsigned traffic can be changed or relayed on its way by whoever sits in between.",
		winSMB("smb.server", "the file server's settings (Get-SmbServerConfiguration)", "RequireSecuritySignature", "True",
			"Set-SmbServerConfiguration -RequireSecuritySignature $true"), "SC-8", "SC-23"),
	winCheck("win-smb-signing-client", "network", "The machine insists that file servers sign what they send",
		"Unsigned traffic can be changed or relayed on its way by whoever sits in between.",
		winSMB("smb.client", "the file client's settings (Get-SmbClientConfiguration)", "RequireSecuritySignature", "True",
			"Set-SmbClientConfiguration -RequireSecuritySignature $true"), "SC-8", "SC-23"),
	winCheck("win-smb-guest", "network", "The machine does not sign in to file servers as a guest",
		"A guest session is neither signed nor encrypted, and a server that offers one may not be the server it claims to be.",
		winSMB("smb.client", "the file client's settings (Get-SmbClientConfiguration)", "EnableInsecureGuestLogons", "False",
			"Set-SmbClientConfiguration -EnableInsecureGuestLogons $false"), "IA-2", "SC-8"),
	winCheck("win-lm-hash", "network", "Passwords are not also kept as LAN Manager hashes",
		"The LAN Manager hash of a password is weak enough to be broken in minutes.",
		winLsaValue("NoLMHash", func(n int) bool { return n == 1 },
			"Enable the policy \"Network security: Do not store LAN Manager hash value on next password change\", then change every password."), "IA-5(1)"),
	winCheck("win-anon-sam", "network", "Someone who has not signed in cannot list the accounts",
		"A list of account names is half of what is needed to guess a password.",
		winLsaValue("RestrictAnonymousSAM", func(n int) bool { return n == 1 },
			"Enable the policy \"Network access: Do not allow anonymous enumeration of SAM accounts\"."), "AC-14", "AC-3"),
	winCheck("win-anon-shares", "network", "Someone who has not signed in cannot list the accounts and shared folders",
		"It tells an attacker who to be and where to look before they have any access at all.",
		winLsaValue("RestrictAnonymous", func(n int) bool { return n == 1 },
			"Enable the policy \"Network access: Do not allow anonymous enumeration of SAM accounts and shares\"."), "AC-14", "AC-3"),

	// Records.
	winCheck("win-ps-scriptblock-logging", "logging", "PowerShell records the scripts it runs",
		"Most attacks on Windows run PowerShell at some point, and without the record there is nothing to show what it did.",
		checkWinScriptBlockLogging, "AU-12", "AU-3"),
	winAudit("win-audit-logon", "Sign-ins are recorded, the failed ones too", "{0CCE9215-69AE-11D9-BED3-505054503030}", "Logon", true),
	winAudit("win-audit-account-changes", "Changes to user accounts are recorded", "{0CCE9235-69AE-11D9-BED3-505054503030}", "User Account Management", false),
	winAudit("win-audit-group-changes", "Changes to who is in which group are recorded", "{0CCE9237-69AE-11D9-BED3-505054503030}", "Security Group Management", false),
	winAudit("win-audit-policy-changes", "Changes to what is recorded are themselves recorded", "{0CCE922F-69AE-11D9-BED3-505054503030}", "Audit Policy Change", false),
}

// ---- Reading the facts ----

// winValues reads a section of name=value lines.
func winValues(out string) map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if key, value, ok := strings.Cut(strings.TrimSpace(line), "="); ok && key != "" {
			m[key] = strings.TrimSpace(value)
		}
	}
	return m
}

// winElevated says whether the facts were read with administrative rights.
func winElevated(f facts) bool {
	out, ok := f.ok("token")
	return ok && winValues(out)["elevated"] == "True"
}

// winTrouble says, for a reader, why a fact could not be had. what names the
// thing that was asked, such as "the firewall's profiles".
func winTrouble(f facts, name, what string) string {
	x, has := f.m[name]
	var why string
	switch {
	case !has:
		why = "Windows gave no answer about " + what + "."
	case x.status == 0:
		why = "Windows answered about " + what + " in a form patchbreech does not read: " + text.Clip(text.FirstLine(strings.TrimSpace(x.out)), 200) + "."
	default:
		said := text.FirstLine(strings.TrimSpace(x.out))
		// The section starts with the kind of error, which is for the
		// checks and not for a reader.
		if kind, rest, ok := strings.Cut(said, ": "); ok && strings.HasSuffix(kind, "Exception") {
			said = rest
		}
		said = strings.TrimRight(text.Clip(said, 300), ".: ")
		if said == "" {
			said = "no reason was given"
		}
		why = "Asking Windows about " + what + " failed: " + said + "."
	}
	if !winElevated(f) {
		why += " patchbreech was not running as an administrator here, which this needs."
	}
	return why
}

// winSection reads a section of name=value lines, or gives the verdict for
// a section that is not there or failed.
func winSection(f facts, name, what string) (map[string]string, *verdict) {
	out, ok := f.ok(name)
	if !ok {
		v := notChecked(winTrouble(f, name, what))
		return nil, &v
	}
	return winValues(out), nil
}

// winNumber reads one value of a registry key as a number. absent says the
// key or the value is not there.
func winNumber(m map[string]string, name string) (n int, ok, absent bool) {
	v, has := m[name]
	if m["key"] == "absent" || has && v == "absent" {
		return 0, false, true
	}
	n, err := strconv.Atoi(v)
	return n, has && err == nil, false
}

// winSystem says what the machine is: its name for itself, its build
// number, and whether it is a domain controller.
func winSystem(f facts) (caption string, build int, controller bool) {
	out, _ := f.ok("os")
	m := winValues(out)
	if w := strings.Split(m["Version"], "."); len(w) == 3 {
		build, _ = strconv.Atoi(w[2])
	}
	return m["Caption"], build, m["DomainRole"] == "4" || m["DomainRole"] == "5"
}

// ---- The firewall ----

// winFirewall reads each profile's two settings: whether it is on, and what
// it does with incoming connections no rule covers.
func winFirewall(f facts) (map[string][2]string, *verdict) {
	lines, ok := f.lines("fw.profiles")
	if !ok {
		v := notChecked(winTrouble(f, "fw.profiles", "the firewall's profiles (Get-NetFirewallProfile)"))
		return nil, &v
	}
	m := map[string][2]string{}
	for _, l := range lines {
		w := strings.Fields(l)
		if len(w) != 3 {
			continue
		}
		on, ok1 := strings.CutPrefix(w[1], "Enabled=")
		in, ok2 := strings.CutPrefix(w[2], "Inbound=")
		if ok1 && ok2 {
			m[w[0]] = [2]string{on, in}
		}
	}
	return m, nil
}

func winFirewallOn(id, profile, title string) complianceCheck {
	return winCheck(id, "network", title,
		"Without the firewall, every service that listens is reachable by everything that can reach the machine.",
		func(f facts) verdict {
			m, v := winFirewall(f)
			if v != nil {
				return *v
			}
			found := "The " + profile + " profile reports Enabled=" + m[profile][0] + "."
			switch m[profile][0] {
			case "True":
				return passed(found)
			case "False":
				return failed(found, "Set-NetFirewallProfile -Profile "+profile+" -Enabled True (where group policy switches it off, change the policy).")
			}
			return notChecked(winTrouble(f, "fw.profiles", "whether the firewall's "+profile+" profile is on"))
		}, "SC-7", "CM-7")
}

func checkWinFirewallInbound(f facts) verdict {
	m, v := winFirewall(f)
	if v != nil {
		return *v
	}
	var said, allowing []string
	for _, p := range []string{"Domain", "Private", "Public"} {
		switch m[p][1] {
		case "Block":
		case "Allow":
			allowing = append(allowing, p)
		default:
			return notChecked(winTrouble(f, "fw.profiles", "what the firewall's "+p+" profile does with incoming connections"))
		}
		said = append(said, p+" "+m[p][1])
	}
	found := "Incoming connections no rule covers: " + strings.Join(said, ", ") + "."
	if len(allowing) > 0 {
		return failed(found, "Set-NetFirewallProfile -Profile "+strings.Join(allowing, ",")+" -DefaultInboundAction Block, after allowing what the machine serves.")
	}
	return passed(found)
}

// ---- Protection ----

// winDefender returns Microsoft Defender's own report of its state, or the
// verdict its checks give when it is not the antivirus in use or would not
// say.
func winDefender(f facts) (map[string]string, *verdict) {
	out, ok := f.ok("av.status")
	m := winValues(out)
	if ok && m["AMServiceEnabled"] == "True" && m["AntivirusEnabled"] == "True" {
		return m, nil
	}
	// Another product takes Defender's place; Windows lists the ones it knows.
	var others []string
	products, _ := f.lines("av.products")
	for _, p := range products {
		if !strings.Contains(p, "Defender") {
			others = append(others, p)
		}
	}
	var v verdict
	switch {
	case len(others) > 0:
		v = notApplicable("Microsoft Defender is not the antivirus in use here: Windows lists " + strings.Join(others, ", ") + ", whose state patchbreech does not read.")
	case !ok:
		v = notChecked(winTrouble(f, "av.status", "Microsoft Defender (Get-MpComputerStatus)"))
	default:
		v = failed("Microsoft Defender reports AMServiceEnabled="+m["AMServiceEnabled"]+" and AntivirusEnabled="+m["AntivirusEnabled"]+", and Windows lists no other antivirus product.",
			"Switch Microsoft Defender Antivirus back on in Windows Security, or by removing the policy that turns it off.")
	}
	return nil, &v
}

func winDefenderFlag(key, good, fix string) func(f facts) verdict {
	return func(f facts) verdict {
		m, v := winDefender(f)
		if v != nil {
			return *v
		}
		found := "Microsoft Defender reports " + key + "=" + m[key] + "."
		switch m[key] {
		case good:
			return passed(found)
		case "True", "False":
			return failed(found, fix)
		}
		return notChecked("Microsoft Defender did not report " + key + ".")
	}
}

var checkWinRealtime = winDefenderFlag("RealTimeProtectionEnabled", "True",
	"Set-MpPreference -DisableRealtimeMonitoring $false, or switch real-time protection on in Windows Security.")

var checkWinTamper = winDefenderFlag("IsTamperProtected", "True",
	"Switch tamper protection on in Windows Security, under Virus & threat protection settings; it cannot be switched on from a script, by design.")

func checkWinSignatures(f facts) verdict {
	m, v := winDefender(f)
	if v != nil {
		return *v
	}
	age, err := strconv.Atoi(m["AntivirusSignatureAge"])
	if err != nil {
		return notChecked("Microsoft Defender did not report the age of its definitions.")
	}
	fix := "Run Update-MpSignature, and find out why the definitions stopped arriving: they come with Windows Update."
	switch {
	case age == 65535:
		return failed("Microsoft Defender reports that its definitions have never been updated.", fix)
	case age > 7:
		return failed(fmt.Sprintf("Microsoft Defender's definitions are %d days old.", age), fix)
	}
	return passed(fmt.Sprintf("Microsoft Defender's definitions are %d day(s) old.", age))
}

func checkWinBitLocker(f facts) verdict {
	x, has := f.m["bitlocker"]
	if has && x.status != 0 && strings.HasPrefix(x.out, "CommandNotFoundException") {
		return notChecked("This Windows has no BitLocker cmdlets (Get-BitLockerVolume), so whether the system drive is encrypted was not determined.")
	}
	m, v := winSection(f, "bitlocker", "BitLocker on the system drive (Get-BitLockerVolume)")
	if v != nil {
		return *v
	}
	found := "Drive " + m["MountPoint"] + " reports VolumeStatus=" + m["VolumeStatus"] + " and ProtectionStatus=" + m["ProtectionStatus"] + "."
	fix := "Switch BitLocker on for the system drive (Enable-BitLocker, or Settings, Privacy & security, Device encryption) and keep its recovery key somewhere else."
	switch m["ProtectionStatus"] {
	case "On":
		if m["VolumeStatus"] != "FullyEncrypted" {
			return failed(found+" Protection is on, but not all of the drive is encrypted yet.", "Let the encryption finish; `manage-bde -status` shows how far it is.")
		}
		return passed(found)
	case "Off":
		if m["VolumeStatus"] == "FullyEncrypted" {
			return failed(found+" The drive is encrypted but no key protector guards its key, so the disk can be read by whoever has it.",
				"Resume-BitLocker -MountPoint "+m["MountPoint"]+" if protection was suspended; if `manage-bde -protectors -get "+m["MountPoint"]+"` lists no protector, add one (Add-BitLockerKeyProtector).")
		}
		return failed(found, fix)
	}
	return notChecked(winTrouble(f, "bitlocker", "whether BitLocker protects the system drive"))
}

func checkWinSecureBoot(f facts) verdict {
	x, has := f.m["secureboot"]
	if has && x.status != 0 && strings.Contains(x.out, "not supported on this platform") {
		return notApplicable("This machine's firmware has no Secure Boot: Windows answered that the question is not supported on this platform.")
	}
	m, v := winSection(f, "secureboot", "Secure Boot (Confirm-SecureBootUEFI)")
	if v != nil {
		return *v
	}
	switch m["enabled"] {
	case "True":
		return passed("The firmware reports Secure Boot as on.")
	case "False":
		return failed("The firmware reports Secure Boot as off.", "Switch Secure Boot on in the firmware's setup. A disk that is started the old way (MBR) has to be converted first.")
	}
	return notChecked(winTrouble(f, "secureboot", "Secure Boot (Confirm-SecureBootUEFI)"))
}

func checkWinLSAProtection(f facts) verdict {
	m, v := winSection(f, "lsa", "the registry key HKLM\\SYSTEM\\CurrentControlSet\\Control\\Lsa")
	if v != nil {
		return *v
	}
	_, build, _ := winSystem(f)
	fix := "Set RunAsPPL (a DWORD) to 1 under HKLM\\SYSTEM\\CurrentControlSet\\Control\\Lsa, or enable the policy \"Configure LSASS to run as a protected process\", then restart."
	n, ok, absent := winNumber(m, "RunAsPPL")
	switch {
	case absent && build >= 22621:
		return notChecked("RunAsPPL is not set in the registry. Windows 11 from version 22H2 can switch this protection on by itself, which the registry does not show, so whether it is on was not determined.")
	case absent:
		return failed("RunAsPPL is not set under HKLM\\SYSTEM\\CurrentControlSet\\Control\\Lsa.", fix)
	case !ok:
		return notChecked(winTrouble(f, "lsa", "the RunAsPPL value"))
	}
	found := fmt.Sprintf("RunAsPPL is %d under HKLM\\SYSTEM\\CurrentControlSet\\Control\\Lsa.", n)
	switch {
	case n == 1, n == 2 && build >= 22621:
		return passed(found)
	case n == 2:
		return failed(found+" The value 2 is honored only from Windows 11 version 22H2, and this is build "+strconv.Itoa(build)+".", fix)
	}
	return failed(found, fix)
}

func checkWinCredentialGuard(f facts) verdict {
	m, v := winSection(f, "deviceguard", "virtualization-based security (the Win32_DeviceGuard class)")
	if v != nil {
		return *v
	}
	running, has := m["SecurityServicesRunning"]
	if !has {
		return notChecked(winTrouble(f, "deviceguard", "which security services are running"))
	}
	for _, s := range strings.Split(running, ",") {
		if s == "1" {
			return passed("Windows reports Credential Guard as running (SecurityServicesRunning=" + running + ").")
		}
	}
	if running == "" {
		running = "none"
	}
	found := "Windows reports Credential Guard as not running (SecurityServicesRunning=" + running + ", where 1 is Credential Guard)."
	caption, _, _ := winSystem(f)
	edition := strings.Contains(caption, "Enterprise") || strings.Contains(caption, "Server") ||
		strings.Contains(caption, "Education") && !strings.Contains(caption, "Pro Education")
	if !edition {
		return notApplicable(found + " This edition (" + caption + ") does not have it: Microsoft lists Credential Guard for the Enterprise and Education editions.")
	}
	return failed(found, "Enable the policy \"Turn On Virtualization Based Security\" with Credential Guard configured, then restart. It needs virtualization support and Secure Boot.")
}

// ---- User Account Control ----

const winPoliciesKey = "HKLM\\SOFTWARE\\Microsoft\\Windows\\CurrentVersion\\Policies\\System"

func winPolicyValue(name string, good func(int) bool, want, fix string) func(f facts) verdict {
	return func(f facts) verdict {
		m, v := winSection(f, "policies.system", "the registry key "+winPoliciesKey)
		if v != nil {
			return *v
		}
		n, ok, absent := winNumber(m, name)
		switch {
		case absent:
			return notChecked(name + " is not set under " + winPoliciesKey + ", where Windows keeps it, so what is in effect was not determined.")
		case !ok:
			return notChecked(winTrouble(f, "policies.system", "the "+name+" value"))
		}
		found := fmt.Sprintf("%s is %d under %s.", name, n, winPoliciesKey)
		if !good(n) {
			return failed(found, fix+" The registry value is then "+want+".")
		}
		return passed(found)
	}
}

func checkWinRemoteUAC(f facts) verdict {
	m, v := winSection(f, "policies.system", "the registry key "+winPoliciesKey)
	if v != nil {
		return *v
	}
	n, ok, absent := winNumber(m, "LocalAccountTokenFilterPolicy")
	switch {
	case absent:
		return passed("LocalAccountTokenFilterPolicy is not set, which leaves the restriction on.")
	case !ok:
		return notChecked(winTrouble(f, "policies.system", "the LocalAccountTokenFilterPolicy value"))
	case n == 0:
		return passed("LocalAccountTokenFilterPolicy is 0.")
	}
	return failed(fmt.Sprintf("LocalAccountTokenFilterPolicy is %d under %s, which switches the restriction off.", n, winPoliciesKey),
		"Remove the LocalAccountTokenFilterPolicy value or set it to 0, and manage the machine with a domain account or a different local password on each machine.")
}

// ---- Accounts ----

type winAccount struct {
	rid, name                   string
	disabled, required, expires bool
}

// winAccounts reads the machine's local accounts, or gives the verdict for
// a machine that has none of its own or would not list them.
func winAccounts(f facts) ([]winAccount, *verdict) {
	if _, _, controller := winSystem(f); controller {
		v := notApplicable("This machine is a domain controller: it has no local accounts, and its accounts are the domain's.")
		return nil, &v
	}
	lines, ok := f.lines("accounts")
	if !ok {
		v := notChecked(winTrouble(f, "accounts", "the local accounts (the Win32_UserAccount class)"))
		return nil, &v
	}
	var list []winAccount
	for _, l := range lines {
		w := strings.Split(l, "|")
		if len(w) != 5 {
			v := notChecked("One of the local accounts was listed in a form patchbreech does not read.")
			return nil, &v
		}
		a := winAccount{rid: w[0], name: w[1]}
		for i, field := range []struct {
			key string
			to  *bool
		}{{"disabled", &a.disabled}, {"required", &a.required}, {"expires", &a.expires}} {
			value, ok := strings.CutPrefix(w[i+2], field.key+"=")
			if !ok || value != "True" && value != "False" {
				v := notChecked("Windows did not say whether the account " + a.name + " is " + field.key + ".")
				return nil, &v
			}
			*field.to = value == "True"
		}
		list = append(list, a)
	}
	if len(list) == 0 {
		v := notChecked("Windows listed no local account at all.")
		return nil, &v
	}
	return list, nil
}

func winBuiltIn(id, rid, title, why, fix string) complianceCheck {
	return winCheck(id, "accounts", title, why, func(f facts) verdict {
		list, v := winAccounts(f)
		if v != nil {
			return *v
		}
		for _, a := range list {
			if a.rid != rid {
				continue
			}
			found := "The account whose identifier ends in -" + rid + " is called " + a.name + " and is "
			if a.disabled {
				return passed(found + "disabled.")
			}
			return failed(found+"enabled.", fix)
		}
		return notChecked("No local account has an identifier that ends in -" + rid + ".")
	}, "AC-2", "AC-6")
}

// winAccountsWith fails when an account that can sign in has a property.
func winAccountsWith(f facts, has func(a winAccount) bool, bad, good, fix string) verdict {
	list, v := winAccounts(f)
	if v != nil {
		return *v
	}
	var names []string
	enabled := 0
	for _, a := range list {
		if a.disabled {
			continue
		}
		enabled++
		if has(a) {
			names = append(names, a.name)
		}
	}
	if len(names) > 0 {
		return failed(bad+": "+strings.Join(names, ", ")+".", fix)
	}
	return passed(fmt.Sprintf(good, enabled))
}

func checkWinPasswordRequired(f facts) verdict {
	return winAccountsWith(f, func(a winAccount) bool { return !a.required },
		"These enabled accounts are marked as not needing a password", "All %d enabled local account(s) are required to have a password.",
		"For each: net user <name> /passwordreq:yes, and give it a password if it has none.")
}

func checkWinPasswordExpires(f facts) verdict {
	return winAccountsWith(f, func(a winAccount) bool { return !a.expires },
		"These enabled accounts have a password that never expires", "The password of each of the %d enabled local account(s) can expire.",
		"For each: Set-LocalUser -Name <name> -PasswordNeverExpires $false. A service's account is better replaced by a managed service account than left with a password that never changes.")
}

// winPolicy reads the password and lockout policy that secedit exported.
func winPolicy(f facts, name string) (int, *verdict) {
	m, v := winSection(f, "secedit", "the password and lockout policy (secedit /export)")
	if v != nil {
		return 0, v
	}
	n, err := strconv.Atoi(m[name])
	if err != nil {
		x := notChecked("The exported security policy has no " + name + " setting.")
		return 0, &x
	}
	return n, nil
}

func winSecPolicy(id, title, why, name string, good func(int) bool, fix string) complianceCheck {
	return winCheck(id, "accounts", title, why, func(f facts) verdict {
		n, v := winPolicy(f, name)
		if v != nil {
			return *v
		}
		found := fmt.Sprintf("The security policy has %s = %d.", name, n)
		if !good(n) {
			return failed(found, fix+" On a machine in a domain, the domain's policy sets this.")
		}
		return passed(found)
	}, "IA-5(1)", "AC-7")
}

func checkWinLockoutDuration(f facts) verdict {
	threshold, v := winPolicy(f, "LockoutBadCount")
	if v != nil {
		return *v
	}
	if threshold == 0 {
		return notApplicable("Accounts never lock here (LockoutBadCount = 0), so there is no lock to last; the check win-lockout-threshold reports that.")
	}
	n, v := winPolicy(f, "LockoutDuration")
	if v != nil {
		return *v
	}
	found := fmt.Sprintf("The security policy has LockoutDuration = %d.", n)
	switch {
	case n == -1:
		return passed(found + " At -1 an account stays locked until an administrator unlocks it.")
	case n >= 15:
		return passed(found)
	}
	return failed(found+" That is the number of minutes.", "net accounts /lockoutduration:15 /lockoutwindow:15. On a machine in a domain, the domain's policy sets this.")
}

func checkWinScreenLock(f facts) verdict {
	m, v := winSection(f, "policies.system", "the registry key "+winPoliciesKey)
	if v != nil {
		return *v
	}
	fix := "Set the policy \"Interactive logon: Machine inactivity limit\" to 900 seconds or fewer."
	n, ok, absent := winNumber(m, "InactivityTimeoutSecs")
	switch {
	case absent:
		return failed("No machine inactivity limit is set (InactivityTimeoutSecs is not there under "+winPoliciesKey+"), so whether a session locks is left to each user's own settings.", fix)
	case !ok:
		return notChecked(winTrouble(f, "policies.system", "the InactivityTimeoutSecs value"))
	}
	found := fmt.Sprintf("The machine inactivity limit (InactivityTimeoutSecs) is %d seconds.", n)
	if n < 1 || n > 900 {
		return failed(found+" At 0 a session is never locked.", fix)
	}
	return passed(found)
}

func checkWinAutoLogon(f facts) verdict {
	m, v := winSection(f, "winlogon", "the registry key HKLM\\SOFTWARE\\Microsoft\\Windows NT\\CurrentVersion\\Winlogon")
	if v != nil {
		return *v
	}
	auto, stored := m["AutoAdminLogon"], m["DefaultPassword"]
	if stored != "absent" && stored != "present" || auto == "" {
		return notChecked(winTrouble(f, "winlogon", "automatic sign-in"))
	}
	fix := "Set AutoAdminLogon to 0 and delete the DefaultPassword value under HKLM\\SOFTWARE\\Microsoft\\Windows NT\\CurrentVersion\\Winlogon, then change that account's password."
	switch {
	case auto == "1":
		return failed("AutoAdminLogon is 1: an account is signed in by itself at start-up.", fix)
	case stored == "present":
		return failed("Automatic sign-in is off (AutoAdminLogon is "+auto+"), but a DefaultPassword value is still stored in the registry in plain text.", fix)
	}
	return passed("AutoAdminLogon is " + auto + " and no password is stored for it.")
}

// ---- Updates ----

func checkWinUpdates(f facts) verdict {
	m, v := winSection(f, "wu.policy", "the Windows Update policy in the registry")
	if v != nil {
		return *v
	}
	svc, v := winSection(f, "wu.service", "the Windows Update service")
	if v != nil {
		return *v
	}
	if svc["present"] != "True" || svc["StartMode"] == "" {
		return notChecked(winTrouble(f, "wu.service", "the Windows Update service"))
	}
	const key = "HKLM\\SOFTWARE\\Policies\\Microsoft\\Windows\\WindowsUpdate\\AU"
	fix := "Remove the policy that switches automatic updates off (\"Configure Automatic Updates\" set to Disabled), or set it to download and install."
	if svc["StartMode"] == "Disabled" {
		return failed("The Windows Update service (wuauserv) is disabled.", "Set-Service -Name wuauserv -StartupType Manual, and find what disabled it.")
	}
	if no, ok, absent := winNumber(m, "NoAutoUpdate"); !absent && !ok {
		return notChecked(winTrouble(f, "wu.policy", "the NoAutoUpdate value"))
	} else if ok && no == 1 {
		return failed("NoAutoUpdate is 1 under "+key+": automatic updates are switched off by policy.", fix)
	}
	// Updates that are paused are switched off for as long as the pause
	// lasts, whatever the policy says. Windows records the pause itself.
	const pausedKey = "HKLM\\SOFTWARE\\Microsoft\\WindowsUpdate\\UpdatePolicy\\Settings"
	paused, v := winSection(f, "wu.paused", "whether updates are paused (the registry key "+pausedKey+")")
	if v != nil {
		return *v
	}
	quality, ok, absent := winNumber(paused, "PausedQualityStatus")
	switch {
	case absent:
		return notChecked("Windows did not record whether updates are paused (there is no PausedQualityStatus under " + pausedKey + "), so a pause could not be ruled out.")
	case !ok:
		return notChecked(winTrouble(f, "wu.paused", "the PausedQualityStatus value"))
	case quality == 1:
		return failed("Quality updates, which carry the security fixes, are paused (PausedQualityStatus is 1 under "+pausedKey+").",
			"Resume updates in Settings, Windows Update, or remove the policy that pauses them (\"Select when Quality Updates are received\").")
	}
	not := fmt.Sprintf(" Updates are not paused (PausedQualityStatus is %d).", quality)
	if feature, ok, _ := winNumber(paused, "PausedFeatureStatus"); ok && feature == 1 {
		not = fmt.Sprintf(" Quality updates are not paused (PausedQualityStatus is %d); feature updates are (PausedFeatureStatus is 1).", quality)
	}
	options, ok, absent := winNumber(m, "AUOptions")
	switch {
	case absent:
		return passed("No policy switches automatic updates off, and the Windows Update service is not disabled." + not)
	case !ok:
		return notChecked(winTrouble(f, "wu.policy", "the AUOptions value"))
	case options == 1:
		return failed("AUOptions is 1 under "+key+": keeping the machine up to date is switched off.", fix)
	}
	means := map[int]string{
		2: "updates are announced, and are downloaded and installed when someone says so",
		3: "updates are downloaded by themselves and installed when someone says so",
		4: "updates are downloaded and installed by themselves",
		7: "updates are announced for installing and for restarting",
	}[options]
	if means == "" {
		means = "a setting patchbreech has no description for"
	}
	return passed(fmt.Sprintf("Automatic updates are on by policy (AUOptions is %d: %s), and the Windows Update service is not disabled.", options, means) + not)
}

// ---- Reaching the machine from elsewhere ----

func checkWinRDP(f facts) verdict {
	m, v := winSection(f, "rdp", "Remote Desktop's settings (the Win32_TSGeneralSetting class)")
	if v != nil {
		return *v
	}
	switch m["AllowTSConnections"] {
	case "0":
		return notApplicable("Remote Desktop is switched off on this machine (AllowTSConnections=0).")
	case "1":
	default:
		return notChecked(winTrouble(f, "rdp", "whether Remote Desktop is on"))
	}
	found := "Remote Desktop is on and reports UserAuthenticationRequired=" + m["UserAuthenticationRequired"] + "."
	switch m["UserAuthenticationRequired"] {
	case "1":
		return passed(found)
	case "0":
		return failed(found, "In Settings, System, Remote Desktop, require devices to use Network Level Authentication; or enable the policy \"Require user authentication for remote connections by using Network Level Authentication\".")
	}
	return notChecked(winTrouble(f, "rdp", "whether Remote Desktop requires Network Level Authentication"))
}

func checkWinRM(f facts) verdict {
	svc, v := winSection(f, "winrm.service", "the Windows Remote Management service")
	if v != nil {
		return *v
	}
	switch {
	case svc["present"] == "False":
		return notApplicable("This machine has no Windows Remote Management service.")
	case svc["State"] == "":
		return notChecked(winTrouble(f, "winrm.service", "the Windows Remote Management service"))
	case svc["State"] != "Running":
		return notApplicable("The Windows Remote Management service is not running (state " + svc["State"] + ", start mode " + svc["StartMode"] + "), so it takes no traffic at all.")
	}
	m, v := winSection(f, "winrm.config", "the Windows Remote Management service's settings (WSMan:\\localhost\\Service)")
	if v != nil {
		return *v
	}
	found := "The service reports AllowUnencrypted=" + m["AllowUnencrypted"] + " and Basic=" + m["Basic"] + "."
	if m["AllowUnencrypted"] == "false" && m["Basic"] == "false" {
		return passed(found)
	}
	if m["AllowUnencrypted"] == "true" || m["Basic"] == "true" {
		return failed(found, "Set-Item WSMan:\\localhost\\Service\\AllowUnencrypted $false and Set-Item WSMan:\\localhost\\Service\\Auth\\Basic $false.")
	}
	return notChecked(winTrouble(f, "winrm.config", "the Windows Remote Management service's settings"))
}

func checkWinRemoteRegistry(f facts) verdict {
	svc, v := winSection(f, "remoteregistry", "the Remote Registry service")
	if v != nil {
		return *v
	}
	switch {
	case svc["present"] == "False":
		return passed("This machine has no Remote Registry service.")
	case svc["StartMode"] == "":
		return notChecked(winTrouble(f, "remoteregistry", "the Remote Registry service"))
	}
	found := "The Remote Registry service has start mode " + svc["StartMode"] + " and is " + svc["State"] + "."
	if svc["StartMode"] == "Disabled" {
		return passed(found)
	}
	return failed(found, "Stop-Service RemoteRegistry; Set-Service RemoteRegistry -StartupType Disabled. Check first that no management or backup tool reads this machine's registry over the network.")
}

// ---- File sharing and sign-in over the network ----

func winSMB(section, what, key, good, fix string) func(f facts) verdict {
	return func(f facts) verdict {
		m, v := winSection(f, section, what)
		if v != nil {
			return *v
		}
		found := "Windows reports " + key + "=" + m[key] + "."
		switch m[key] {
		case good:
			return passed(found)
		case "True", "False":
			return failed(found, fix)
		}
		return notChecked(winTrouble(f, section, key+" in "+what))
	}
}

func checkWinSMB1Client(f facts) verdict {
	m, v := winSection(f, "smb1.client", "the SMB 1 client driver (mrxsmb10)")
	if v != nil {
		return *v
	}
	n, ok, absent := winNumber(m, "Start")
	switch {
	case m["key"] == "absent":
		return passed("The SMB 1 client driver (mrxsmb10) is not installed.")
	case absent || !ok:
		return notChecked(winTrouble(f, "smb1.client", "how the SMB 1 client driver (mrxsmb10) starts"))
	case n == 4:
		return passed("The SMB 1 client driver (mrxsmb10) is installed and disabled (Start is 4).")
	}
	return failed(fmt.Sprintf("The SMB 1 client driver (mrxsmb10) is installed and not disabled (Start is %d, where 4 is disabled).", n),
		"Disable-WindowsOptionalFeature -Online -FeatureName SMB1Protocol, then restart.")
}

func winLsaValue(name string, good func(int) bool, fix string) func(f facts) verdict {
	const key = "HKLM\\SYSTEM\\CurrentControlSet\\Control\\Lsa"
	return func(f facts) verdict {
		m, v := winSection(f, "lsa", "the registry key "+key)
		if v != nil {
			return *v
		}
		n, ok, absent := winNumber(m, name)
		switch {
		case absent:
			return notChecked(name + " is not set under " + key + ", where Windows keeps it, so what is in effect was not determined.")
		case !ok:
			return notChecked(winTrouble(f, "lsa", "the "+name+" value"))
		}
		found := fmt.Sprintf("%s is %d under %s.", name, n, key)
		if !good(n) {
			return failed(found, fix)
		}
		return passed(found)
	}
}

// ---- Records ----

// Windows PowerShell and PowerShell 7 are two programs with a policy each,
// so scripts are recorded only when both record them. PowerShell 7 takes
// its policy from its own key, or from Windows PowerShell's when it is set
// to; where neither says, an installation's configuration file can switch
// the logging on, but a user's own file overrides that one, so it is not
// taken for an answer.
func checkWinScriptBlockLogging(f facts) verdict {
	const key = "HKLM\\SOFTWARE\\Policies\\Microsoft\\Windows\\PowerShell\\ScriptBlockLogging"
	const key7 = "HKLM\\SOFTWARE\\Policies\\Microsoft\\PowerShellCore\\ScriptBlockLogging"
	m, v := winSection(f, "ps.scriptblock", "the PowerShell logging policy in the registry")
	if v != nil {
		return *v
	}
	fix := "Enable the policy \"Turn on PowerShell Script Block Logging\" (Administrative Templates, Windows Components, Windows PowerShell)."
	fix7 := "Enable PowerShell 7's own policy \"Turn on PowerShell Script Block Logging\" (Administrative Templates, PowerShell Core; its templates are installed with InstallPSCorePolicyDefinitions.ps1 from PowerShell 7's folder), or tick \"Use Windows PowerShell Policy setting\" in it."
	n, ok, absent := winNumber(m, "EnableScriptBlockLogging")
	if !absent && !ok {
		return notChecked(winTrouble(f, "ps.scriptblock", "the EnableScriptBlockLogging value"))
	}
	on := ok && n == 1
	said := "For Windows PowerShell the policy is not set (no EnableScriptBlockLogging under " + key + "), so only scripts PowerShell itself finds suspicious are recorded."
	if !absent {
		said = fmt.Sprintf("For Windows PowerShell, EnableScriptBlockLogging is %d under %s.", n, key)
	}

	// PowerShell 7, where it is installed.
	x, has := f.m["ps7.installed"]
	if !has || x.status != 0 {
		return notChecked(said + " Whether PowerShell 7 is installed, which has a policy of its own, could not be read. " + winTrouble(f, "ps7.installed", "the installed copies of PowerShell 7"))
	}
	homes, _ := f.lines("ps7.installed")
	if len(homes) == 0 {
		if !on {
			return failed(said+" PowerShell 7 is not installed.", fix)
		}
		return passed(said + " PowerShell 7 is not installed.")
	}
	where := "PowerShell 7 is installed (" + strings.Join(homes, ", ") + ")"
	p7, v := winSection(f, "ps7.policy", "PowerShell 7's logging policy in the registry")
	if v != nil {
		return notChecked(said + " " + where + ", and its own policy could not be read. " + v.reason)
	}
	follow, okFollow, absentFollow := winNumber(p7, "UseWindowsPowerShellPolicySetting")
	own, okOwn, absentOwn := winNumber(p7, "EnableScriptBlockLogging")
	if !absentFollow && !okFollow || !absentOwn && !okOwn {
		return notChecked(said + " " + where + ". " + winTrouble(f, "ps7.policy", "PowerShell 7's logging policy"))
	}
	switch {
	case okFollow && follow == 1:
		said += " " + where + " and set to follow Windows PowerShell's policy (UseWindowsPowerShellPolicySetting is 1)."
		if !on {
			return failed(said, fix)
		}
		return passed(said)
	case okOwn && own == 1:
		said += fmt.Sprintf(" %s, and its own EnableScriptBlockLogging is 1 under %s.", where, key7)
		if !on {
			return failed(said, fix)
		}
		return passed(said)
	case okOwn:
		return failed(said+fmt.Sprintf(" %s, and its own EnableScriptBlockLogging is %d under %s.", where, own, key7), fix7)
	}
	// Policy is silent about PowerShell 7: its configuration files.
	lines, okConfig := f.lines("ps7.config")
	if !okConfig || len(lines) != len(homes) {
		return notChecked(said + " " + where + " with no policy of its own, and its configuration file could not be read. " + winTrouble(f, "ps7.config", "PowerShell 7's configuration file (powershell.config.json)"))
	}
	byFile := 0
	for _, l := range lines {
		if _, value, _ := strings.Cut(l, "|"); strings.EqualFold(value, "True") {
			byFile++
		}
	}
	if byFile == len(lines) {
		return notChecked(said + " " + where + " with no policy of its own. Its configuration file switches the logging on, but a user's own configuration file overrides that one, so whether every script is recorded was not determined.")
	}
	return failed(said+" "+where+", and nothing switches its logging on: its own policy is not set (no EnableScriptBlockLogging under "+key7+") and it is not set to follow Windows PowerShell's.", fix7)
}

// winAudit checks one subcategory of the audit policy, found by its
// identifier, which is the same in every language Windows speaks. What is
// recorded is read only in English: in another language the check says it
// could not read the answer.
func winAudit(id, title, guid, name string, failures bool) complianceCheck {
	return winCheck(id, "logging", title,
		"The security log is what an investigation starts from, and what is not recorded cannot be found afterward.",
		func(f facts) verdict {
			lines, ok := f.lines("audit")
			if !ok {
				return notChecked(winTrouble(f, "audit", "the audit policy (auditpol /get /category:*)"))
			}
			for _, l := range lines {
				w := strings.Split(l, ",")
				if len(w) < 5 || !strings.EqualFold(w[3], guid) {
					continue
				}
				setting := strings.TrimSpace(w[4])
				found := "The audit policy for \"" + name + "\" is \"" + setting + "\"."
				want := "Success"
				if failures {
					want = "Success and Failure"
				}
				fix := "auditpol /set /subcategory:" + guid + " /success:enable"
				if failures {
					fix += " /failure:enable"
				}
				fix += " (where group policy sets the audit policy, change it there)."
				switch setting {
				case "Success and Failure":
					return passed(found)
				case "Success":
					if failures {
						return failed(found+" Failed attempts are not recorded.", fix)
					}
					return passed(found)
				case "Failure", "No Auditing":
					return failed(found+" It should be \""+want+"\".", fix)
				}
				return notChecked("The audit policy for \"" + name + "\" was reported as \"" + text.Clip(setting, 60) + "\", which patchbreech reads only in English.")
			}
			return notChecked("The audit policy that auditpol printed has no line for \"" + name + "\" (" + guid + ").")
		}, "AU-2", "AU-12")
}
