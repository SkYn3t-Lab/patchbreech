// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// The captures under testdata/compliance named windows-* are what
// compliance_microsoft_facts.ps1 printed on a Windows 11 Pro machine: run
// by SYSTEM from a scheduled task, by an administrator signed in over SSH,
// and by the account LOCAL SERVICE, which has no administrative rights.
// The machine's name and its account's name are replaced and nothing else.

func TestComplianceWindowsTable(t *testing.T) {
	checkTable(t, complianceWindowsChecks, "win-", "network", "protection", "accounts", "system", "remote", "logging")
	if len(complianceWindowsChecks) < 40 {
		t.Errorf("only %d checks", len(complianceWindowsChecks))
	}
}

// What each check decides on that machine. Every expectation here was
// compared by hand with the machine itself.
func TestComplianceOnWindows(t *testing.T) {
	const p, f, na = model.CompliancePassed, model.ComplianceFailed, model.ComplianceNotApplied
	want := map[string]string{
		"win-fw-domain": p, "win-fw-private": p, "win-fw-public": p, "win-fw-inbound": p,
		"win-av-realtime": p, "win-av-tamper": p, "win-av-signatures": p, "win-bitlocker-system": f,
		"win-secure-boot": p, "win-lsa-protection": p, "win-credential-guard": na,
		"win-uac-enabled": p, "win-uac-admin-prompt": f, "win-uac-secure-desktop": f, "win-uac-remote": p,
		"win-acct-administrator": p, "win-acct-guest": p, "win-acct-password-required": f, "win-acct-password-expires": f,
		"win-pw-length": f, "win-pw-complexity": f, "win-pw-history": f, "win-pw-max-age": p, "win-pw-min-age": f,
		"win-pw-reversible": p, "win-lockout-threshold": p, "win-lockout-duration": f, "win-screen-lock": f, "win-auto-logon": p,
		"win-updates-automatic": p, "win-rdp-nla": p, "win-winrm": na, "win-remote-registry": p,
		"win-smb1-server": p, "win-smb1-client": p, "win-smb-signing-server": p, "win-smb-signing-client": p, "win-smb-guest": p,
		"win-lm-hash": p, "win-anon-sam": p, "win-anon-shares": f,
		"win-ps-scriptblock-logging": f, "win-audit-logon": p, "win-audit-account-changes": p, "win-audit-group-changes": p,
		"win-audit-policy-changes": p,
	}
	for _, who := range []string{"system", "admin"} {
		got := resultsOf(t, guestFacts(t, "windows-"+who))
		checkResults(t, "windows as "+who, complianceWindowsChecks, got, want)
		expect(t, got, "win-bitlocker-system", f, "VolumeStatus=FullyEncrypted and ProtectionStatus=Off")
		expect(t, got, "win-credential-guard", na, "Microsoft Windows 11 Pro")
		expect(t, got, "win-acct-administrator", p, "called Administrator and is disabled")
		expect(t, got, "win-acct-password-required", f, "needing a password: admin.")
		expect(t, got, "win-lockout-duration", f, "LockoutDuration = 10")
		expect(t, got, "win-updates-automatic", p, "AUOptions is 3")
		expect(t, got, "win-winrm", na, "not running (state Stopped, start mode Manual)")
		expect(t, got, "win-audit-logon", p, "\"Success and Failure\"")
		expect(t, got, "win-smb1-client", p, "not installed")
	}
}

// Read without administrative rights, a check gives the answer it gives
// with them or says it could not be checked and that this is why. It never
// gives a different answer.
func TestComplianceWindowsWithoutAdmin(t *testing.T) {
	system, service := resultsOf(t, guestFacts(t, "windows-system")), resultsOf(t, guestFacts(t, "windows-service"))
	var unchecked []string
	for _, c := range complianceWindowsChecks {
		s, u := system[c.id], service[c.id]
		if u.Status == model.ComplianceNotChecked {
			unchecked = append(unchecked, c.id)
			if !strings.Contains(u.Reason, "not running as an administrator") {
				t.Errorf("%s could not be checked without administrative rights and does not say that is why: %s", c.id, u.Reason)
			}
			continue
		}
		if u.Status != s.Status {
			t.Errorf("%s is %s without administrative rights and %s with them", c.id, u.Status, s.Status)
		}
	}
	// The password and lockout policy, Secure Boot and the audit policy are
	// closed to an account without those rights.
	if got := strings.Join(unchecked, " "); got != "win-secure-boot win-pw-length win-pw-complexity win-pw-history win-pw-max-age win-pw-min-age win-pw-reversible win-lockout-threshold win-lockout-duration win-audit-logon win-audit-account-changes win-audit-group-changes win-audit-policy-changes" {
		t.Errorf("could not be checked without administrative rights: %s", got)
	}
	expect(t, service, "win-secure-boot", model.ComplianceNotChecked, "Access was denied")
	expect(t, service, "win-pw-length", model.ComplianceNotChecked, "secedit ended with status 740")
	expect(t, service, "win-audit-logon", model.ComplianceNotChecked, "0x00000522")
}

// What the machine does not have, tried on its facts with one section
// changed.
func TestComplianceWindowsCases(t *testing.T) {
	const p, f, na, nc = model.CompliancePassed, model.ComplianceFailed, model.ComplianceNotApplied, model.ComplianceNotChecked
	base := guestFacts(t, "windows-system")
	// The machine with Windows PowerShell's own policy switched on.
	winPS := with(base, "ps.scriptblock", 0, "key=present\nEnableScriptBlockLogging=1")
	for _, c := range []struct {
		name, id, status, says string
		facts                  string
	}{
		{"a profile switched off", "win-fw-public", f, "Enabled=False",
			swap(t, base, "Public Enabled=True Inbound=Block", "Public Enabled=False Inbound=Block")},
		{"a profile that allows by default", "win-fw-inbound", f, "Public Allow",
			swap(t, base, "Public Enabled=True Inbound=Block", "Public Enabled=True Inbound=Allow")},
		{"the firewall cmdlet failing", "win-fw-domain", nc, "Get-NetFirewallProfile",
			with(base, "fw.profiles", 1, "CimException: Access is denied.")},
		{"real-time protection off", "win-av-realtime", f, "RealTimeProtectionEnabled=False",
			swap(t, base, "RealTimeProtectionEnabled=True", "RealTimeProtectionEnabled=False")},
		{"tamper protection off", "win-av-tamper", f, "IsTamperProtected=False",
			swap(t, base, "IsTamperProtected=True", "IsTamperProtected=False")},
		{"old definitions", "win-av-signatures", f, "12 days old",
			swap(t, base, "AntivirusSignatureAge=1", "AntivirusSignatureAge=12")},
		{"definitions never updated", "win-av-signatures", f, "never been updated",
			swap(t, base, "AntivirusSignatureAge=1", "AntivirusSignatureAge=65535")},
		{"another antivirus product", "win-av-realtime", na, "Contoso Endpoint",
			with(swap(t, base, "AntivirusEnabled=True", "AntivirusEnabled=False"), "av.products", 0, "Windows Defender\nContoso Endpoint")},
		{"Defender off and nothing else", "win-av-tamper", f, "lists no other antivirus product",
			swap(t, base, "AntivirusEnabled=True", "AntivirusEnabled=False")},
		{"Defender not answering", "win-av-signatures", nc, "Get-MpComputerStatus",
			with(base, "av.status", 1, "CimException: The service cannot be started")},
		{"BitLocker on", "win-bitlocker-system", p, "ProtectionStatus=On",
			swap(t, base, "ProtectionStatus=Off", "ProtectionStatus=On")},
		{"BitLocker never switched on", "win-bitlocker-system", f, "VolumeStatus=FullyDecrypted",
			swap(t, base, "VolumeStatus=FullyEncrypted", "VolumeStatus=FullyDecrypted")},
		{"no BitLocker cmdlets", "win-bitlocker-system", nc, "no BitLocker cmdlets",
			with(base, "bitlocker", 1, "CommandNotFoundException: The term 'Get-BitLockerVolume' is not recognized as the name of a cmdlet")},
		{"Secure Boot off", "win-secure-boot", f, "as off", swap(t, base, "enabled=True", "enabled=False")},
		{"firmware without Secure Boot", "win-secure-boot", na, "no Secure Boot",
			with(base, "secureboot", 1, "PlatformNotSupportedException: Cmdlet not supported on this platform: 0xC0000002")},
		{"LSA protection off", "win-lsa-protection", f, "RunAsPPL is 0", swap(t, base, "RunAsPPL=2", "RunAsPPL=0")},
		{"LSA protection unset on Windows 11", "win-lsa-protection", nc, "can switch this protection on by itself",
			swap(t, base, "RunAsPPL=2", "RunAsPPL=absent")},
		{"LSA protection unset on Windows 10", "win-lsa-protection", f, "RunAsPPL is not set",
			swap(t, swap(t, base, "RunAsPPL=2", "RunAsPPL=absent"), "Version=10.0.26200", "Version=10.0.19045")},
		{"the value 2 on Windows 10", "win-lsa-protection", f, "honored only from Windows 11",
			swap(t, base, "Version=10.0.26200", "Version=10.0.19045")},
		{"Credential Guard running", "win-credential-guard", p, "SecurityServicesRunning=1,2",
			swap(t, base, "SecurityServicesRunning=2", "SecurityServicesRunning=1,2")},
		{"Credential Guard off on Enterprise", "win-credential-guard", f, "not running",
			swap(t, base, "Caption=Microsoft Windows 11 Pro", "Caption=Microsoft Windows 11 Enterprise")},
		{"no Device Guard class", "win-credential-guard", nc, "Win32_DeviceGuard",
			with(base, "deviceguard", 1, "CimException: Invalid namespace")},
		{"User Account Control off", "win-uac-enabled", f, "EnableLUA is 0", swap(t, base, "EnableLUA=1", "EnableLUA=0")},
		{"an administrator is asked", "win-uac-admin-prompt", p, "ConsentPromptBehaviorAdmin is 5",
			swap(t, base, "ConsentPromptBehaviorAdmin=0", "ConsentPromptBehaviorAdmin=5")},
		{"remote restriction lifted", "win-uac-remote", f, "switches the restriction off",
			swap(t, base, "LocalAccountTokenFilterPolicy=absent", "LocalAccountTokenFilterPolicy=1")},
		{"the policy key missing", "win-uac-enabled", nc, "EnableLUA is not set",
			with(base, "policies.system", 0, "key=absent")},
		{"Administrator enabled", "win-acct-administrator", f, "is enabled",
			swap(t, base, "500|Administrator|disabled=True", "500|Administrator|disabled=False")},
		{"Guest renamed and enabled", "win-acct-guest", f, "called Visitor and is enabled",
			swap(t, base, "501|Guest|disabled=True", "501|Visitor|disabled=False")},
		{"every account needs a password", "win-acct-password-required", p, "All 1 enabled",
			swap(t, base, "1001|admin|disabled=False|required=False", "1001|admin|disabled=False|required=True")},
		{"a domain controller", "win-acct-password-expires", na, "domain controller",
			swap(t, base, "DomainRole=0", "DomainRole=5")},
		{"accounts not listed", "win-acct-guest", nc, "Win32_UserAccount",
			with(base, "accounts", 1, "CimException: Access denied")},
		{"long passwords", "win-pw-length", p, "MinimumPasswordLength = 14",
			swap(t, base, "MinimumPasswordLength=0", "MinimumPasswordLength=14")},
		{"passwords that never expire", "win-pw-max-age", f, "MaximumPasswordAge = -1",
			swap(t, base, "MaximumPasswordAge=42", "MaximumPasswordAge=-1")},
		{"no lockout", "win-lockout-threshold", f, "LockoutBadCount = 0", swap(t, base, "LockoutBadCount=10", "LockoutBadCount=0")},
		{"no lockout, so no duration", "win-lockout-duration", na, "never lock", swap(t, base, "LockoutBadCount=10", "LockoutBadCount=0")},
		{"locked until an administrator unlocks", "win-lockout-duration", p, "until an administrator",
			swap(t, base, "LockoutDuration=10", "LockoutDuration=-1")},
		{"a machine inactivity limit", "win-screen-lock", p, "600 seconds",
			swap(t, base, "InactivityTimeoutSecs=absent", "InactivityTimeoutSecs=600")},
		{"a limit of an hour", "win-screen-lock", f, "3600 seconds",
			swap(t, base, "InactivityTimeoutSecs=absent", "InactivityTimeoutSecs=3600")},
		{"automatic sign-in", "win-auto-logon", f, "AutoAdminLogon is 1", swap(t, base, "AutoAdminLogon=0", "AutoAdminLogon=1")},
		{"a stored password", "win-auto-logon", f, "plain text", swap(t, base, "DefaultPassword=absent", "DefaultPassword=present")},
		{"updates off by policy", "win-updates-automatic", f, "NoAutoUpdate is 1", swap(t, base, "NoAutoUpdate=0", "NoAutoUpdate=1")},
		{"no update policy", "win-updates-automatic", p, "No policy", with(base, "wu.policy", 0, "key=absent")},
		{"quality updates paused", "win-updates-automatic", f, "are paused (PausedQualityStatus is 1",
			swap(t, base, "PausedQualityStatus=0", "PausedQualityStatus=1")},
		{"a pause that ran out", "win-updates-automatic", p, "Updates are not paused (PausedQualityStatus is 2)",
			swap(t, base, "PausedQualityStatus=0", "PausedQualityStatus=2")},
		{"feature updates alone paused", "win-updates-automatic", p, "feature updates are (PausedFeatureStatus is 1)",
			swap(t, base, "PausedFeatureStatus=0", "PausedFeatureStatus=1")},
		{"no record of a pause", "win-updates-automatic", nc, "a pause could not be ruled out",
			with(base, "wu.paused", 0, "key=absent")},
		{"the record of a pause not read", "win-updates-automatic", nc, "whether updates are paused",
			with(base, "wu.paused", 1, "SecurityException: Requested registry access is not allowed.")},
		{"the record of a pause not asked for", "win-updates-automatic", nc, "whether updates are paused",
			without(base, "wu.paused")},
		{"the update service disabled", "win-updates-automatic", f, "is disabled",
			with(base, "wu.service", 0, "present=True\nStartMode=Disabled\nState=Stopped")},
		{"Remote Desktop off", "win-rdp-nla", na, "switched off", swap(t, base, "AllowTSConnections=1", "AllowTSConnections=0")},
		{"Remote Desktop without the question", "win-rdp-nla", f, "UserAuthenticationRequired=0",
			swap(t, base, "UserAuthenticationRequired=1", "UserAuthenticationRequired=0")},
		{"Remote Management as it ships", "win-winrm", p, "AllowUnencrypted=false and Basic=false",
			with(with(base, "winrm.service", 0, "present=True\nStartMode=Auto\nState=Running"), "winrm.config", 0, "AllowUnencrypted=false\nBasic=false")},
		{"Remote Management with Basic", "win-winrm", f, "Basic=true",
			with(with(base, "winrm.service", 0, "present=True\nStartMode=Auto\nState=Running"), "winrm.config", 0, "AllowUnencrypted=false\nBasic=true")},
		{"Remote Management not answering", "win-winrm", nc, "WSMan",
			with(base, "winrm.service", 0, "present=True\nStartMode=Auto\nState=Running")},
		{"Remote Registry on demand", "win-remote-registry", f, "start mode Manual",
			with(base, "remoteregistry", 0, "present=True\nStartMode=Manual\nState=Stopped")},
		{"SMB 1 served", "win-smb1-server", f, "EnableSMB1Protocol=True", swap(t, base, "EnableSMB1Protocol=False", "EnableSMB1Protocol=True")},
		{"SMB 1 client installed", "win-smb1-client", f, "Start is 2", with(base, "smb1.client", 0, "key=present\nStart=2")},
		{"SMB 1 client disabled", "win-smb1-client", p, "disabled (Start is 4)", with(base, "smb1.client", 0, "key=present\nStart=4")},
		{"guest sign-in to servers", "win-smb-guest", f, "EnableInsecureGuestLogons=True",
			swap(t, base, "EnableInsecureGuestLogons=False", "EnableInsecureGuestLogons=True")},
		{"the file server stopped", "win-smb-signing-server", nc, "Get-SmbServerConfiguration",
			with(base, "smb.server", 1, "CimException: The Server service is not started.")},
		{"LAN Manager hashes kept", "win-lm-hash", f, "NoLMHash is 0", swap(t, base, "NoLMHash=1", "NoLMHash=0")},
		{"anonymous listing refused", "win-anon-shares", p, "RestrictAnonymous is 1", swap(t, base, "RestrictAnonymous=0", "RestrictAnonymous=1")},
		{"Windows PowerShell records and PowerShell 7 does not", "win-ps-scriptblock-logging", f, "nothing switches its logging on", winPS},
		{"both record, each by its own policy", "win-ps-scriptblock-logging", p, "its own EnableScriptBlockLogging is 1",
			with(winPS, "ps7.policy", 0, "key=present\nEnableScriptBlockLogging=1\nUseWindowsPowerShellPolicySetting=absent")},
		{"PowerShell 7 follows Windows PowerShell, which records", "win-ps-scriptblock-logging", p, "set to follow Windows PowerShell's policy",
			with(winPS, "ps7.policy", 0, "key=present\nEnableScriptBlockLogging=absent\nUseWindowsPowerShellPolicySetting=1")},
		{"PowerShell 7 follows Windows PowerShell, which does not", "win-ps-scriptblock-logging", f, "set to follow Windows PowerShell's policy",
			with(base, "ps7.policy", 0, "key=present\nEnableScriptBlockLogging=absent\nUseWindowsPowerShellPolicySetting=1")},
		{"PowerShell 7 records and Windows PowerShell does not", "win-ps-scriptblock-logging", f, "For Windows PowerShell the policy is not set",
			with(base, "ps7.policy", 0, "key=present\nEnableScriptBlockLogging=1\nUseWindowsPowerShellPolicySetting=absent")},
		{"PowerShell 7's policy says no", "win-ps-scriptblock-logging", f, "its own EnableScriptBlockLogging is 0",
			with(winPS, "ps7.policy", 0, "key=present\nEnableScriptBlockLogging=0\nUseWindowsPowerShellPolicySetting=absent")},
		{"no PowerShell 7, scripts recorded", "win-ps-scriptblock-logging", p, "PowerShell 7 is not installed", with(winPS, "ps7.installed", 0, "")},
		{"no PowerShell 7, scripts not recorded", "win-ps-scriptblock-logging", f, "PowerShell 7 is not installed", with(base, "ps7.installed", 0, "")},
		{"PowerShell 7 not looked for", "win-ps-scriptblock-logging", nc, "Whether PowerShell 7 is installed", without(winPS, "ps7.installed")},
		{"the search for PowerShell 7 failing", "win-ps-scriptblock-logging", nc, "Access is denied",
			with(winPS, "ps7.installed", 1, "UnauthorizedAccessException: Access is denied.")},
		{"PowerShell 7's policy not read", "win-ps-scriptblock-logging", nc, "its own policy could not be read", without(winPS, "ps7.policy")},
		{"switched on in a configuration file only", "win-ps-scriptblock-logging", nc, "a user's own configuration file overrides",
			swap(t, winPS, "powershell\\7|unset", "powershell\\7|True")},
		{"a configuration file that could not be read", "win-ps-scriptblock-logging", nc, "configuration file could not be read",
			with(winPS, "ps7.config", 1, "ArgumentException: Invalid JSON primitive: .")},
		{"failed sign-ins not recorded", "win-audit-logon", f, "Failed attempts are not recorded",
			swap(t, base, "{0CCE9215-69AE-11D9-BED3-505054503030},Success and Failure,", "{0CCE9215-69AE-11D9-BED3-505054503030},Success,")},
		{"account changes not recorded", "win-audit-account-changes", f, "No Auditing",
			swap(t, base, "{0CCE9235-69AE-11D9-BED3-505054503030},Success,", "{0CCE9235-69AE-11D9-BED3-505054503030},No Auditing,")},
		{"an audit policy in German", "win-audit-policy-changes", nc, "only in English",
			swap(t, base, "{0CCE922F-69AE-11D9-BED3-505054503030},Success,", "{0CCE922F-69AE-11D9-BED3-505054503030},Erfolg,")},
	} {
		got := resultsOf(t, c.facts)
		r := got[c.id]
		if text := r.Found + " " + r.Reason; r.Status != c.status || !strings.Contains(text, c.says) {
			t.Errorf("%s: %s is %s (%s), expected %s saying %q", c.name, c.id, r.Status, strings.TrimSpace(text), c.status, c.says)
		}
	}
}

// A script that stopped half way judges nothing, and one that never ran
// gives no results at all.
func TestComplianceWindowsCutShort(t *testing.T) {
	base := guestFacts(t, "windows-system")
	cut := base[:strings.Index(base, factMark+"rdp ")]
	for id, r := range resultsOf(t, cut) {
		if r.Status != model.ComplianceNotChecked || !strings.Contains(r.Reason, "stopped answering") {
			t.Errorf("%s is %s on facts that were cut short: %s", id, r.Status, r.Reason)
		}
	}
	if c := judge(parseFacts("")); c != nil {
		t.Errorf("no facts gave results: %+v", c)
	}
}
