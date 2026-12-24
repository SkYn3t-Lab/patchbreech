// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"os"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// checkTable holds a set of checks to what every set promises: ids that are
// unique, of one shape and start with the set's own prefix, and a title, a
// reason, a function and a reference for each.
func checkTable(t *testing.T, checks []complianceCheck, prefix string, groups ...string) {
	t.Helper()
	known := map[string]bool{}
	for _, g := range groups {
		known[g] = true
	}
	seen := map[string]bool{}
	for _, c := range checks {
		if seen[c.id] {
			t.Errorf("%s is in the table twice", c.id)
		}
		seen[c.id] = true
		if c.id != strings.ToLower(c.id) || strings.ContainsAny(c.id, " _.") || !strings.HasPrefix(c.id, prefix) || !known[c.group] {
			t.Errorf("%s: an id is small letters, digits and hyphens, starts with %q and is in a known group (it has %q)", c.id, prefix, c.group)
		}
		if c.title == "" || !strings.HasSuffix(c.why, ".") || c.run == nil || len(c.refs) == 0 {
			t.Errorf("%s lacks a title, a sentence on why, a function or a reference", c.id)
		}
	}
}

// checkResults compares what a set decided with what was expected, and holds
// every result to saying something: what was found and, when it failed, how
// to fix it; or why there is no answer.
func checkResults(t *testing.T, machine string, checks []complianceCheck, got map[string]model.ComplianceResult, want map[string]string) {
	t.Helper()
	if len(got) != len(checks) || len(want) != len(checks) {
		t.Errorf("%s: %d results and %d expectations for %d checks", machine, len(got), len(want), len(checks))
	}
	var table []string
	for _, c := range checks {
		r := got[c.id]
		if r.Status != want[c.id] {
			t.Errorf("%s: %s is %s, expected %s (%s%s)", machine, c.id, r.Status, want[c.id], r.Found, r.Reason)
		}
		switch r.Status {
		case model.CompliancePassed:
			if r.Found == "" || r.Fix != "" || r.Reason != "" {
				t.Errorf("%s: %s passed but reads found %q, fix %q, reason %q", machine, c.id, r.Found, r.Fix, r.Reason)
			}
		case model.ComplianceFailed:
			if r.Found == "" || r.Fix == "" {
				t.Errorf("%s: %s failed without saying what was found and how to fix it", machine, c.id)
			}
		case model.ComplianceNotApplied, model.ComplianceNotChecked:
			if r.Reason == "" {
				t.Errorf("%s: %s gives no reason", machine, c.id)
			}
		default:
			t.Errorf("%s: %s has the status %q", machine, c.id, r.Status)
		}
		table = append(table, r.Status+"\t"+c.id+"\t"+r.Found+r.Reason)
	}
	if os.Getenv("PATCHBREECH_SHOW_COMPLIANCE") != "" {
		t.Logf("%s\n%s", machine, strings.Join(table, "\n"))
	}
}

// No id of one system's set is an id of another's, and each set says which
// system it is for.
func TestComplianceSetsApart(t *testing.T) {
	seen := map[string]string{}
	for name, checks := range map[string][]complianceCheck{
		complianceCatalog: complianceChecks, complianceBSDCatalog: complianceBSDChecks, complianceWindowsCatalog: complianceWindowsChecks,
	} {
		for _, c := range checks {
			if other, ok := seen[c.id]; ok {
				t.Errorf("%s is in the sets %s and %s", c.id, other, name)
			}
			seen[c.id] = name
		}
	}
	for machine, catalog := range map[string]string{"ubuntu-root": "linux-1", "freebsd-root": "freebsd-1", "windows-system": "windows-1"} {
		if c := judge(parseFacts(guestFacts(t, machine))); c == nil || c.Catalog != catalog {
			t.Errorf("%s was not given the set %s: %+v", machine, catalog, c)
		}
	}
	if c := judge(parseFacts(factMark + "uname 0\nDarwin\n" + factMark + "end 0\n")); c != nil {
		t.Errorf("a system there are no checks for was given some: %+v", c)
	}
}

// The script that is run on a machine with a shell holds both systems'
// questions and decides there which to ask.
func TestComplianceUnixScript(t *testing.T) {
	s := complianceUnixScript()
	if !strings.Contains(s, complianceScript) || !strings.Contains(s, complianceBSDScript) || !strings.HasPrefix(s, "if [") || !strings.HasSuffix(s, "\nfi\n") {
		t.Error("the script does not hold both systems' questions inside one decision")
	}
	for name, script := range map[string]string{"FreeBSD": complianceBSDScript, "Windows": complianceWindowsScript} {
		if !strings.Contains(script, factMark+"end 0") && !strings.Contains(script, "$mark end 0") {
			t.Errorf("the facts script for %s does not say when it is done", name)
		}
	}
}

func TestComplianceBSDTable(t *testing.T) {
	checkTable(t, complianceBSDChecks, "bsd-", "ssh", "accounts", "files", "network", "kernel", "system")
	if len(complianceBSDChecks) < 40 {
		t.Errorf("only %d checks", len(complianceBSDChecks))
	}
}

// What each check decides on the FreeBSD 15 guest, read as root. Every
// expectation here was compared by hand with the guest itself.
func TestComplianceOnFreeBSD(t *testing.T) {
	const p, f, na = model.CompliancePassed, model.ComplianceFailed, model.ComplianceNotApplied
	want := map[string]string{
		"bsd-ssh-root-login": p, "bsd-ssh-password-auth": p, "bsd-ssh-empty-passwords": p, "bsd-ssh-max-auth-tries": p,
		"bsd-ssh-login-grace": p, "bsd-ssh-host-based": p, "bsd-ssh-ignore-rhosts": p, "bsd-ssh-x11-forwarding": p,
		"bsd-ssh-user-environment": p, "bsd-ssh-log-level": p, "bsd-ssh-alive-interval": f, "bsd-ssh-ciphers": p,
		"bsd-ssh-macs": p, "bsd-ssh-kex": p, "bsd-ssh-host-keys": p,
		"bsd-acct-empty-password": f, "bsd-acct-extra-root": p, "bsd-acct-passwd-hashes": p, "bsd-acct-hash-strength": na,
		"bsd-file-master-passwd": p, "bsd-file-passwd": p, "bsd-file-sshd-config": p, "bsd-file-sudoers": p,
		"bsd-file-cron": p, "bsd-file-boot-loader": p, "bsd-file-etc-world-writable": p, "bsd-file-tmp-sticky": p,
		"bsd-kern-securelevel": f, "bsd-kern-see-other-uids": f, "bsd-kern-see-other-gids": f, "bsd-kern-read-msgbuf": f,
		"bsd-kern-proc-debug": f, "bsd-kern-random-pid": f, "bsd-kern-hardlinks": f, "bsd-kern-aslr": p,
		"bsd-net-ip-forward": p, "bsd-net-send-redirects": f, "bsd-net-accept-redirects": f, "bsd-net-source-route": p,
		"bsd-net-syncookies": p, "bsd-net-broadcast-ping": p,
		"bsd-fw-incoming": f, "bsd-svc-cleartext-ports": p, "bsd-time-sync": p, "bsd-periodic-security": p,
		"bsd-pkg-audit": p, "bsd-mnt-tmp": f, "bsd-console-password": f, "bsd-syslogd-remote": p, "bsd-audit-daemon": f,
	}
	got := resultsOf(t, guestFacts(t, "freebsd-root"))
	checkResults(t, "freebsd", complianceBSDChecks, got, want)
	for id, r := range got {
		if text := r.Found + r.Fix + r.Reason; strings.Contains(text, "root:root") || strings.Contains(text, "Red Hat") || strings.Contains(text, "/etc/shadow") {
			t.Errorf("%s speaks of Linux on FreeBSD: %s", id, text)
		}
	}
	expect(t, got, "bsd-acct-empty-password", f, "admin")
	expect(t, got, "bsd-acct-extra-root", p, "toor")
	expect(t, got, "bsd-syslogd-remote", p, "/usr/sbin/syslogd -s")
	expect(t, got, "bsd-mnt-tmp", f, "part of the one mounted at /")
}

// Read without root, a check gives the answer it gives as root or says it
// could not be checked and that root is why. It never gives a different
// answer.
func TestComplianceFreeBSDWithoutRoot(t *testing.T) {
	root, user := resultsOf(t, guestFacts(t, "freebsd-root")), resultsOf(t, guestFacts(t, "freebsd-user"))
	var unchecked []string
	for _, c := range complianceBSDChecks {
		r, u := root[c.id], user[c.id]
		if u.Status == model.ComplianceNotChecked {
			unchecked = append(unchecked, c.id)
			if !strings.Contains(u.Reason, "not running as root") {
				t.Errorf("%s could not be checked without root and does not say root is why: %s", c.id, u.Reason)
			}
			continue
		}
		if u.Status != r.Status {
			t.Errorf("%s is %s without root and %s with it", c.id, u.Status, r.Status)
		}
	}
	// The SSH server's settings, the password file and some of /etc are
	// closed to an ordinary account.
	if len(unchecked) != 19 {
		t.Errorf("%d checks could not be made without root: %s", len(unchecked), strings.Join(unchecked, " "))
	}
	expect(t, user, "bsd-ssh-password-auth", model.ComplianceNotChecked, "sshd -T")
	expect(t, user, "bsd-acct-empty-password", model.ComplianceNotChecked, "/etc/master.passwd")
	expect(t, user, "bsd-file-etc-world-writable", model.ComplianceNotChecked, "Permission denied")
}

// What the kernel printed on the guest in its first minutes, before its
// clock was in step.
const bsdClockNotYet = `ntp_gettime() returns code 5 (ERROR)
  time ee712875.e0884000  Wed, Oct  7 2026 20:22:13.877, (.572877079),
  maximum error 16037500 us, estimated error 16000000 us, TAI offset 0
ntp_adjtime() returns code 5 (ERROR)
  modes 0x0 (),
  status 0x41 (PLL,UNSYNC),`

// What the guest does not have, tried on its facts with one section
// changed. The two files with a packet filter are the guest again, with pf
// and then ipfw switched on for the capture.
func TestComplianceFreeBSDCases(t *testing.T) {
	const p, f, na, nc = model.CompliancePassed, model.ComplianceFailed, model.ComplianceNotApplied, model.ComplianceNotChecked
	base, user := guestFacts(t, "freebsd-root"), guestFacts(t, "freebsd-user")
	pf, ipfw := guestFacts(t, "freebsd-pf"), guestFacts(t, "freebsd-ipfw")
	gone := func(p string) string { return "cannot examine '" + p + "': stat: " + p + ": No such file or directory" }
	for _, c := range []struct {
		name, id, status, says string
		facts                  string
	}{
		{"passwords through PAM", "bsd-ssh-password-auth", f, "asks for the account's password through PAM",
			swap(t, base, "usepam no", "usepam yes")},
		{"passwords outright", "bsd-ssh-password-auth", f, "passwordauthentication yes",
			// The first of the two is the server's own; the second is the build's default.
			strings.Replace(base, "passwordauthentication no", "passwordauthentication yes", 1)},
		{"no SSH server", "bsd-ssh-root-login", na, "No OpenSSH server",
			without(without(without(without(base, "sshd.settings"), "sshd.defaults"), "sshd.match"), "stat.hostkeys")},
		{"every account has a password", "bsd-acct-empty-password", p, "None of the 28",
			swap(t, base, "admin:1001:empty", "admin:1001:scheme-6")},
		{"a good hash", "bsd-acct-hash-strength", p, "All 1 stored",
			swap(t, base, "admin:1001:empty", "admin:1001:scheme-6")},
		{"an MD5 hash", "bsd-acct-hash-strength", f, "admin (MD5)",
			swap(t, base, "admin:1001:empty", "admin:1001:scheme-1")},
		{"a DES hash", "bsd-acct-hash-strength", f, "admin (DES)",
			swap(t, base, "admin:1001:empty", "admin:1001:plain")},
		{"a hash of a kind not known", "bsd-acct-hash-strength", nc, "admin ($9$)",
			swap(t, base, "admin:1001:empty", "admin:1001:scheme-9")},
		{"a second root with a password", "bsd-acct-extra-root", f, "toor",
			swap(t, base, "toor:0:locked", "toor:0:scheme-6")},
		{"only root with user id 0", "bsd-acct-extra-root", p, "only root has user id 0",
			swap(t, base, "toor:0:locked", "toor:1002:locked")},
		{"a hash in the readable file", "bsd-acct-passwd-hashes", f, "admin",
			swap(t, base, "admin:*:1001", "admin:$6$salt$hash:1001")},
		{"a password file others can read", "bsd-file-master-passwd", f, "/etc/master.passwd has mode 644",
			swap(t, base, "0600 0 wheel /etc/master.passwd", "0644 0 wheel /etc/master.passwd")},
		{"a group file not root's", "bsd-file-passwd", f, "/etc/group has mode 644, owner uid 1001",
			swap(t, base, "0644 0 wheel /etc/group", "0644 1001 wheel /etc/group")},
		{"no sudo", "bsd-file-sudoers", na, "does not exist",
			swap(t, base, "0440 0 wheel /usr/local/etc/sudoers", gone("/usr/local/etc/sudoers"))},
		{"a cron table that cannot be examined", "bsd-file-cron", nc, "Permission denied",
			swap(t, base, "0700 0 wheel /var/cron/tabs", "cannot examine '/var/cron/tabs': stat: /var/cron/tabs: Permission denied")},
		{"a temporary directory without the sticky bit", "bsd-file-tmp-sticky", f, "/tmp has mode 777",
			swap(t, base, "1777 0 wheel /tmp", "0777 0 wheel /tmp")},
		{"a file anyone can write", "bsd-file-etc-world-writable", f, "/usr/local/etc/app.conf",
			with(base, "etc.worldwritable", 0, "/usr/local/etc/app.conf")},
		{"a raised security level", "bsd-kern-securelevel", p, "kern.securelevel is 2",
			with(base, "sysctl.kern.securelevel", 0, "2")},
		{"a kernel without the setting", "bsd-kern-aslr", nc, "has no kern.elf64.aslr.enable setting",
			with(base, "sysctl.kern.elf64.aslr.enable", 1, "sysctl: unknown oid 'kern.elf64.aslr.enable'")},
		{"a kernel without IPv6", "bsd-net-ip-forward", p, "net.inet.ip.forwarding is 0.",
			with(base, "sysctl.net.inet6.ip6.forwarding", 1, "sysctl: unknown oid 'net.inet6.ip6.forwarding'")},
		{"one of two settings wrong", "bsd-kern-hardlinks", f, "hardlink_check_uid is 1 and security.bsd.hardlink_check_gid is 0",
			with(base, "sysctl.security.bsd.hardlink_check_uid", 0, "1")},
		{"a router", "bsd-net-ip-forward", f, "this finding is expected",
			with(base, "sysctl.net.inet.ip.forwarding", 0, "1")},
		{"pf with rules", "bsd-fw-incoming", p, "pf is enabled and holds 3 rule(s)", pf},
		{"pf with no rules", "bsd-fw-incoming", f, "pf is enabled but holds no rule", with(pf, "fw.pf.rules", 0, "")},
		{"pf loaded and off", "bsd-fw-incoming", f, "pf is in the kernel but not enabled",
			with(pf, "fw.pf.info", 0, "Status: Disabled for 0 days 00:00:09             Debug: Urgent")},
		{"pf that will not say", "bsd-fw-incoming", nc, "Permission denied",
			with(pf, "fw.pf.info", 1, "pfctl: /dev/pf: Permission denied")},
		{"ipfw with a rule that refuses", "bsd-fw-incoming", p, "ipfw is enabled and holds 4 rule(s), 1 of which refuse", ipfw},
		{"ipfw that allows everything", "bsd-fw-incoming", f, "its rule 65535 allows everything",
			with(ipfw, "fw.ipfw.rules", 0, "65535 count ip from any to any not // orphaned dynamic states counter\n65535 allow ip from any to any")},
		{"ipfw as it loads by default", "bsd-fw-incoming", p, "1 of which refuse",
			with(ipfw, "fw.ipfw.rules", 0, "65535 deny ip from any to any")},
		{"ipfw switched off", "bsd-fw-incoming", f, "net.inet.ip.fw.enable is 0", with(ipfw, "fw.ipfw.enable", 0, "0")},
		{"IPFilter", "bsd-fw-incoming", nc, "does not read its rules", with(base, "fw.module.ipfilter", 0, "")},
		{"telnet listening", "bsd-svc-cleartext-ports", f, "TCP 23 (telnet)",
			swap(t, base, "tcp6           0      0 *.22 ", "tcp6           0      0 *.23 ")},
		{"sockets hidden from an ordinary account", "bsd-svc-cleartext-ports", nc, "hides other users'",
			with(user, "sysctl.security.bsd.see_other_uids", 0, "0")},
		{"a clock not yet in step", "bsd-time-sync", f, "ntp_gettime returns 5", with(base, "time.ntptime", 0, bsdClockNotYet)},
		{"no ntptime", "bsd-time-sync", nc, "not installed", with(base, "time.ntptime", 127, "sh: ntptime: not found")},
		{"the security run switched off", "bsd-periodic-security", f, "daily_status_security_enable is `NO`",
			swap(t, base, "daily_status_security_enable=YES", "daily_status_security_enable=NO")},
		{"nothing starts periodic", "bsd-periodic-security", f, "has a line that runs", with(base, "periodic.crontab", 1, "")},
		{"nothing seen to start periodic, without root", "bsd-periodic-security", nc, "root's own crontab could not be read",
			with(user, "periodic.crontab", 1, "")},
		{"cron stopped", "bsd-periodic-security", f, "cron is not running", with(base, "cron.running", 1, "")},
		{"cron stopped, so no audit", "bsd-pkg-audit", f, "see bsd-periodic-security", with(base, "cron.running", 1, "")},
		{"the audit switched off", "bsd-pkg-audit", f, "security_status_pkgaudit_enable is `NO`",
			swap(t, base, "security_status_pkgaudit_enable=unset", "security_status_pkgaudit_enable=NO")},
		{"an old list of vulnerabilities", "bsd-pkg-audit", f, "30 days old", with(base, "pkgaudit.age", 0, "30")},
		{"a list never fetched", "bsd-pkg-audit", f, "never been fetched",
			with(base, "pkgaudit.age", 2, "stat: /var/db/pkg/vuln.xml: No such file or directory\nsh: arithmetic expression: expecting primary: \" (1791405282 - ) / 86400 \"")},
		{"no pkg", "bsd-pkg-audit", na, "pkg is not installed",
			with(base, "pkgaudit.script", 0, gone("/usr/local/etc/periodic/security/410.pkg-audit"))},
		{"/tmp in memory", "bsd-mnt-tmp", p, "its own filesystem",
			swap(t, base, "devfs\t\t\t/dev\t\t\tdevfs\trw\t\t0 0", "devfs\t\t\t/dev\t\t\tdevfs\trw\t\t0 0\ntmpfs\t\t\t/tmp\t\t\ttmpfs\trw,nosuid,noexec\t0 0")},
		{"a console that asks", "bsd-console-password", p, "marked insecure",
			swap(t, base, "unknown\toff secure", "unknown\toff insecure")},
		{"a log daemon that listens", "bsd-syslogd-remote", f, "Without -s",
			swap(t, base, " /usr/sbin/syslogd -s\n", " /usr/sbin/syslogd -b 192.0.2.1 -a 192.0.2.0/24\n")},
		{"a log daemon with no socket", "bsd-syslogd-remote", p, "syslogd -ss -v",
			swap(t, base, " /usr/sbin/syslogd -s\n", " /usr/sbin/syslogd -ss -v\n")},
		{"no log daemon", "bsd-syslogd-remote", na, "not running", with(base, "syslogd.args", 0, "")},
		{"the audit daemon", "bsd-audit-daemon", p, "process 2231", with(base, "auditd.running", 0, "2231")},
	} {
		got := resultsOf(t, c.facts)
		r := got[c.id]
		if text := r.Found + " " + r.Reason; r.Status != c.status || !strings.Contains(text, c.says) {
			t.Errorf("%s: %s is %s (%s), expected %s saying %q", c.name, c.id, r.Status, strings.TrimSpace(text), c.status, c.says)
		}
	}
}
