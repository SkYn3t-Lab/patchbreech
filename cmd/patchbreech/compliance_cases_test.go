// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// swap returns a guest's facts with one piece of text replaced, and stops
// the test when that text is not there to replace.
func swap(t *testing.T, out, old, new string) string {
	t.Helper()
	if strings.Count(out, old) != 1 {
		t.Fatalf("the facts hold %q %d times, not once", old, strings.Count(out, old))
	}
	return strings.Replace(out, old, new, 1)
}

// expect checks one result's status and that it says a given thing.
func expect(t *testing.T, got map[string]model.ComplianceResult, id, status, says string) {
	t.Helper()
	r := got[id]
	text := r.Found + " " + r.Reason
	if r.Status != status || !strings.Contains(text, says) {
		t.Errorf("%s is %s (%s), expected %s saying %q", id, r.Status, strings.TrimSpace(text), status, says)
	}
}

// Read without root, a check gives the answer it gives as root or says it
// could not be checked. It never gives a different answer.
func TestComplianceWithoutRoot(t *testing.T) {
	for _, guest := range []string{"ubuntu", "rocky", "suse", "alpine"} {
		root, user := resultsOf(t, guestFacts(t, guest+"-root")), resultsOf(t, guestFacts(t, guest+"-user"))
		unchecked := 0
		for _, c := range complianceChecks {
			r, u := root[c.id], user[c.id]
			if u.Status == model.ComplianceNotChecked {
				unchecked++
				if r.Status != model.ComplianceNotChecked && !strings.Contains(u.Reason, "not running as root") {
					t.Errorf("%s: %s could not be checked without root and does not say root is why: %s", guest, c.id, u.Reason)
				}
				continue
			}
			if u.Status != r.Status {
				t.Errorf("%s: %s is %s without root and %s with it", guest, c.id, u.Status, r.Status)
			}
		}
		// The SSH server's settings and the password file are closed to
		// an ordinary account on every guest.
		if unchecked < 16 {
			t.Errorf("%s: only %d checks could not be made without root", guest, unchecked)
		}
		expect(t, user, "ssh-password-auth", model.ComplianceNotChecked, "sshd -T")
		expect(t, user, "acct-empty-password", model.ComplianceNotChecked, "/etc/shadow")
	}
}

func TestComplianceSSH(t *testing.T) {
	const p, f, na, nc = model.CompliancePassed, model.ComplianceFailed, model.ComplianceNotApplied, model.ComplianceNotChecked
	ubuntu := guestFacts(t, "ubuntu-root")

	// A Match block can change a setting for some connections, so a pass
	// read outside it is not a pass. A failure outside it stays a failure.
	got := resultsOf(t, with(ubuntu, "sshd.match", 0, "/etc/ssh/sshd_config.d/60-sftp.conf"))
	expect(t, got, "ssh-password-auth", nc, "Match blocks (in /etc/ssh/sshd_config.d/60-sftp.conf)")
	expect(t, got, "ssh-ciphers", nc, "Match blocks")
	expect(t, got, "ssh-x11-forwarding", f, "x11forwarding yes")
	// So is a configuration that could not be searched for one.
	got = resultsOf(t, with(ubuntu, "sshd.match", 2, "grep: /etc/ssh/sshd_config: Permission denied"))
	expect(t, got, "ssh-root-login", nc, "could not be searched")

	// No server installed: the SSH checks do not apply, its file included.
	none := without(without(without(without(ubuntu, "sshd.settings"), "sshd.defaults"), "sshd.match"), "stat.hostkeys")
	none = swap(t, none, "644 0 root /etc/ssh/sshd_config", "stat: cannot statx '/etc/ssh/sshd_config': No such file or directory")
	got = resultsOf(t, none)
	for _, c := range complianceChecks {
		if c.group == "ssh" {
			expect(t, got, c.id, na, "No OpenSSH server")
		}
	}
	expect(t, got, "file-sshd-config", na, "does not exist")
	// Without a server that uses PAM, the lockout is looked for where
	// people sign in at the console.
	expect(t, got, "pam-lockout", f, "PAM service `login`")

	// A server that will not print its settings.
	got = resultsOf(t, with(ubuntu, "sshd.settings", 255, "sshd: no hostkeys available -- exiting."))
	expect(t, got, "ssh-root-login", nc, "no hostkeys available")
	expect(t, got, "ssh-host-keys", nc, "no hostkeys available")

	// Each setting the other way.
	bad := ubuntu
	for _, pair := range [][2]string{
		{"\npermitrootlogin without-password\n", "\npermitrootlogin yes\n"},
		{"\npasswordauthentication no\n", "\npasswordauthentication yes\n"},
		{"\npermitemptypasswords no\n", "\npermitemptypasswords yes\n"},
		{"\nmaxauthtries 6\n", "\nmaxauthtries 10\n"},
		{"\nlogingracetime 120\n", "\nlogingracetime 0\n"},
		{"\nhostbasedauthentication no\n", "\nhostbasedauthentication yes\n"},
		{"\nignorerhosts yes\n", "\nignorerhosts no\n"},
		{"\npermituserenvironment no\n", "\npermituserenvironment yes\n"},
		{"\nloglevel INFO\n", "\nloglevel QUIET\n"},
	} {
		// The defaults hold the same lines, so only the first is changed.
		i := strings.Index(bad, pair[0])
		if i < 0 {
			t.Fatalf("the facts do not hold %q", pair[0])
		}
		bad = bad[:i] + pair[1] + bad[i+len(pair[0]):]
	}
	got = resultsOf(t, bad)
	for _, id := range []string{"ssh-root-login", "ssh-password-auth", "ssh-empty-passwords", "ssh-max-auth-tries", "ssh-login-grace",
		"ssh-host-based", "ssh-ignore-rhosts", "ssh-user-environment", "ssh-log-level"} {
		expect(t, got, id, f, "The server reports")
		if !strings.Contains(got[id].Fix, "sshd -t") {
			t.Errorf("%s does not say how to fix it: %q", id, got[id].Fix)
		}
	}

	// A client that has gone is noticed once both settings are above 0.
	// The defaults hold the same line, so only the first is changed.
	alive := strings.Replace(ubuntu, "\nclientaliveinterval 0\n", "\nclientaliveinterval 300\n", 1)
	expect(t, resultsOf(t, alive), "ssh-alive-interval", p, "clientaliveinterval 300")

	// An algorithm that is offered and is not one of the build's defaults.
	line := "ciphers chacha20-poly1305@openssh.com,aes128-ctr,aes192-ctr,aes256-ctr,aes128-gcm@openssh.com,aes256-gcm@openssh.com"
	i := strings.Index(ubuntu, line)
	weak := ubuntu[:i] + line + ",3des-cbc" + ubuntu[i+len(line):]
	got = resultsOf(t, weak)
	expect(t, got, "ssh-ciphers", f, "offers 3des-cbc,")
	expect(t, got, "ssh-macs", p, "All 10")
	// With no defaults to compare with there is no answer.
	expect(t, resultsOf(t, with(ubuntu, "sshd.defaults", 1, "sshd: unknown option")), "ssh-kex", nc, "default settings")

	// A host key others can read, and one a group other than the server's
	// own may read.
	got = resultsOf(t, swap(t, ubuntu, "600 0 root /etc/ssh/ssh_host_rsa_key", "644 0 root /etc/ssh/ssh_host_rsa_key"))
	expect(t, got, "ssh-host-keys", f, "/etc/ssh/ssh_host_rsa_key has mode 644")
	got = resultsOf(t, swap(t, ubuntu, "600 0 root /etc/ssh/ssh_host_rsa_key", "640 0 users /etc/ssh/ssh_host_rsa_key"))
	expect(t, got, "ssh-host-keys", f, "group users")
	got = resultsOf(t, swap(t, ubuntu, "600 0 root /etc/ssh/ssh_host_rsa_key", "640 0 ssh_keys /etc/ssh/ssh_host_rsa_key"))
	expect(t, got, "ssh-host-keys", p, "All 3")
}

func TestComplianceAccounts(t *testing.T) {
	const p, f, na, nc = model.CompliancePassed, model.ComplianceFailed, model.ComplianceNotApplied, model.ComplianceNotChecked
	ubuntu := guestFacts(t, "ubuntu-root")

	got := resultsOf(t, with(ubuntu, "shadow.empty", 0, "guest\nkiosk"))
	expect(t, got, "acct-empty-password", f, "guest, kiosk")

	extra := swap(t, ubuntu, "\nroot:x:0\n", "\nroot:x:0\ntoor:x:0\nold:$6$abc:1001\nopen::1002\n")
	got = resultsOf(t, extra)
	expect(t, got, "acct-extra-root", f, "user id 0: toor.")
	expect(t, got, "acct-passwd-hashes", f, "old, open (no password at all)")

	// An account file that is not what it should be is not judged.
	got = resultsOf(t, with(ubuntu, "passwd", 0, "+"))
	expect(t, got, "acct-extra-root", nc, "could not be read")

	// The aging defaults: good values, a setting that is not there, one set
	// twice, and no file at all.
	aged := with(ubuntu, "logindefs", 0, "PASS_MAX_DAYS\t90\nPASS_MIN_DAYS 1\n  PASS_WARN_AGE   14")
	got = resultsOf(t, aged)
	expect(t, got, "acct-password-max-age", p, "PASS_MAX_DAYS 90")
	expect(t, got, "acct-password-min-age", p, "PASS_MIN_DAYS 1")
	expect(t, got, "acct-password-warning", p, "PASS_WARN_AGE 14")
	got = resultsOf(t, with(ubuntu, "logindefs", 0, "PASS_MAX_DAYS 90\nPASS_MAX_DAYS 99999"))
	expect(t, got, "acct-password-max-age", nc, "more than once")
	expect(t, got, "acct-password-min-age", f, "not set")
	got = resultsOf(t, with(ubuntu, "logindefs", 2, "grep: /etc/login.defs: Permission denied"))
	expect(t, got, "acct-password-max-age", nc, "Permission denied")
	gone := swap(t, ubuntu, "644 0 root /etc/login.defs", "stat: cannot statx '/etc/login.defs': No such file or directory")
	expect(t, resultsOf(t, gone), "acct-password-max-age", na, "no /etc/login.defs")
	moved := swap(t, gone, "stat: cannot statx '/usr/etc/login.defs': No such file or directory", "644 0 root /usr/etc/login.defs")
	expect(t, resultsOf(t, moved), "acct-password-max-age", nc, "/usr/etc/login.defs")

	// PAM: a strength check and a lockout that are in the stack, a stack
	// that includes a file nobody read, and a system with no PAM.
	strong := swap(t, ubuntu, "password\t[success=1 default=ignore]\tpam_unix.so obscure yescrypt",
		"password\trequisite\tpam_pwquality.so retry=3\npassword\t[success=1 default=ignore]\tpam_unix.so obscure use_authtok yescrypt")
	expect(t, resultsOf(t, strong), "pam-password-quality", p, "pam_pwquality.so")
	locked := swap(t, ubuntu, "auth\t[success=1 default=ignore]\tpam_unix.so nullok",
		"auth\trequired\tpam_faillock.so preauth\nauth\t[success=1 default=ignore]\tpam_unix.so nullok")
	expect(t, resultsOf(t, locked), "pam-lockout", p, "PAM service `sshd` calls pam_faillock.so")
	expect(t, resultsOf(t, without(ubuntu, "pam./etc/pam.d/common-password")), "pam-password-quality", nc, "could not be read")
	bare := ubuntu
	for name := range parseFacts(ubuntu).m {
		if strings.HasPrefix(name, "pam.") {
			bare = without(bare, name)
		}
	}
	expect(t, resultsOf(t, bare), "pam-lockout", nc, "/etc/pam.d")
	bare = swap(t, bare, "755 0 root /etc/pam.d", "stat: cannot statx '/etc/pam.d': No such file or directory")
	expect(t, resultsOf(t, bare), "pam-lockout", na, "no PAM")
}

func TestPAMModules(t *testing.T) {
	files := map[string]string{
		"/etc/pam.d/passwd":           "password   substack\tsystem-auth\n-password   optional\tpam_gnome_keyring.so use_authtok",
		"/etc/pam.d/system-auth":      "auth required pam_env.so\npassword requisite /usr/lib64/security/pam_pwquality.so retry=3\npassword [success=1 default=ignore] pam_unix.so\n@include extra",
		"/usr/lib/pam.d/extra":        "password optional pam_extra.so",
		"/etc/pam.d/loop":             "auth include loop",
		"/etc/pam.d/broken":           "auth include nowhere",
		"/usr/lib/pam.d/vendor":       "auth required pam_vendor.so",
		"/etc/pam.d/system-login":     "auth required pam_faillock.so",
		"/usr/lib/pam.d/system-login": "auth required pam_shadowed.so",
	}
	got, ok := pamModules(files, "passwd", "password", 0)
	if !ok || strings.Join(got, " ") != "pam_pwquality.so pam_unix.so pam_extra.so pam_gnome_keyring.so" {
		t.Errorf("the password stack is %v, whole %v", got, ok)
	}
	if _, ok := pamModules(files, "loop", "auth", 0); ok {
		t.Error("a file that includes itself was read as whole")
	}
	if _, ok := pamModules(files, "broken", "auth", 0); ok {
		t.Error("a file that includes a missing one was read as whole")
	}
	// A file under /etc is used ahead of one of the same name the system ships.
	if got, _ := pamModules(files, "system-login", "auth", 0); strings.Join(got, " ") != "pam_faillock.so" {
		t.Errorf("the auth stack is %v", got)
	}
	if pamService(files, "sshd", "vendor") != "vendor" || pamService(files, "sshd") != "" {
		t.Error("the service to read was picked wrongly")
	}
}

func TestComplianceFiles(t *testing.T) {
	const p, f, na, nc = model.CompliancePassed, model.ComplianceFailed, model.ComplianceNotApplied, model.ComplianceNotChecked
	ubuntu := guestFacts(t, "ubuntu-root")

	got := resultsOf(t, swap(t, ubuntu, "640 0 shadow /etc/shadow", "644 0 shadow /etc/shadow"))
	expect(t, got, "file-shadow", f, "/etc/shadow has mode 644")
	got = resultsOf(t, swap(t, ubuntu, "640 0 shadow /etc/shadow", "640 0 users /etc/shadow"))
	expect(t, got, "file-shadow", f, "group users")
	got = resultsOf(t, swap(t, ubuntu, "644 0 root /etc/passwd", "644 1000 root /etc/passwd"))
	expect(t, got, "file-passwd", f, "owner uid 1000")
	got = resultsOf(t, swap(t, ubuntu, "644 0 root /etc/group", "664 0 root /etc/group"))
	expect(t, got, "file-group", f, "mode 664")
	got = resultsOf(t, swap(t, ubuntu, "440 0 root /etc/sudoers", "stat: cannot statx '/etc/sudoers': Permission denied"))
	expect(t, got, "file-sudoers", nc, "Permission denied")
	got = resultsOf(t, swap(t, ubuntu, "440 0 root /etc/sudoers", "stat: cannot statx '/etc/sudoers': No such file or directory"))
	expect(t, got, "file-sudoers", na, "does not exist")
	// A file the script was never asked about is not taken for a missing one.
	got = resultsOf(t, swap(t, ubuntu, "440 0 root /etc/sudoers\n", ""))
	expect(t, got, "file-sudoers", nc, "who owns /etc/sudoers")

	got = resultsOf(t, swap(t, ubuntu, "755 0 root /etc/cron.d\n", "777 0 root /etc/cron.d\n"))
	expect(t, got, "file-cron", f, "/etc/cron.d has mode 777")
	got = resultsOf(t, swap(t, ubuntu, "600 0 root /boot/grub/grub.cfg", "666 0 root /boot/grub/grub.cfg"))
	expect(t, got, "file-boot-loader", f, "/boot/grub/grub.cfg has mode 666")
	// A machine with no boot loader patchbreech knows: not judged.
	noBoot := swap(t, ubuntu, "600 0 root /boot/grub/grub.cfg", "stat: cannot statx '/boot/grub/grub.cfg': No such file or directory")
	noBoot = swap(t, noBoot, "700 0 root /boot/efi/EFI/ubuntu/grub.cfg", "stat: cannot statx '/boot/efi/EFI/*/grub.cfg': No such file or directory")
	expect(t, resultsOf(t, noBoot), "file-boot-loader", nc, "No boot loader configuration was found")

	got = resultsOf(t, with(ubuntu, "etc.worldwritable", 0, "/etc/motd\n/etc/app/secret.conf"))
	expect(t, got, "file-etc-world-writable", f, "2 file(s) under /etc")
	got = resultsOf(t, swap(t, ubuntu, "1777 0 root /tmp", "777 0 root /tmp"))
	expect(t, got, "file-tmp-sticky", f, "/tmp has mode 777")

	// The stat that busybox has says the same in other words.
	stats := parseStats("644 0 root /etc/passwd\nstat: can't stat '/etc/gshadow': No such file or directory\nstat: can't stat '/boot/x': Permission denied\n1777 0 root /tmp")
	if s := stats["/etc/passwd"]; s.mode != 0o644 || s.uid != 0 || s.group != "root" || !stats["/etc/gshadow"].absent ||
		stats["/boot/x"].err == "" || stats["/boot/x"].absent || stats["/tmp"].mode != 0o1777 {
		t.Errorf("stat was read as %+v", stats)
	}
}

func TestComplianceKernelSettings(t *testing.T) {
	const p, f, na, nc = model.CompliancePassed, model.ComplianceFailed, model.ComplianceNotApplied, model.ComplianceNotChecked
	rocky := guestFacts(t, "rocky-root")

	got := resultsOf(t, with(rocky, "sys.kernel/randomize_va_space", 0, "0"))
	expect(t, got, "kern-aslr", f, "kernel.randomize_va_space is 0")
	if !strings.Contains(got["kern-aslr"].Fix, "kernel.randomize_va_space = 2") {
		t.Errorf("the fix reads %q", got["kern-aslr"].Fix)
	}
	got = resultsOf(t, with(rocky, "sys.fs/suid_dumpable", 0, "1"))
	expect(t, got, "kern-suid-dumps", f, "fs.suid_dumpable is 1")
	got = resultsOf(t, with(rocky, "sys.net/ipv4/tcp_syncookies", 1, "cat: /proc/sys/net/ipv4/tcp_syncookies: Permission denied"))
	expect(t, got, "net-syncookies", nc, "Permission denied")
	got = resultsOf(t, with(rocky, "sys.net/ipv4/tcp_syncookies", 0, "on"))
	expect(t, got, "net-syncookies", nc, "net.ipv4.tcp_syncookies")

	// What the kernel does on an interface follows from that interface's
	// setting and the one for "all", by the rule the kernel documents.
	iface := func(setting string, all, eth int) string {
		out := with(rocky, "sys.net/ipv4/conf/all/"+setting, 0, itoa(all))
		out = with(out, "sys.net/ipv4/conf/default/"+setting, 0, "0")
		return with(out, "sys.net/ipv4/conf/eth0/"+setting, 0, itoa(eth))
	}
	// Sent when on for either.
	expect(t, resultsOf(t, iface("send_redirects", 0, 0)), "net-send-redirects", p, "Not in effect")
	expect(t, resultsOf(t, iface("send_redirects", 0, 1)), "net-send-redirects", f, "eth0 (1)")
	expect(t, resultsOf(t, iface("send_redirects", 1, 0)), "net-send-redirects", f, "default (0), eth0 (0)")
	// Accepted when on for either, on an interface that does not forward;
	// only when on for both, on one that does.
	expect(t, resultsOf(t, iface("accept_redirects", 0, 1)), "net-accept-redirects", f, "eth0 (1)")
	forwarding := with(iface("accept_redirects", 0, 1), "sys.net/ipv4/conf/eth0/forwarding", 0, "1")
	expect(t, resultsOf(t, forwarding), "net-accept-redirects", p, "Not in effect")
	forwarding = with(iface("accept_redirects", 1, 1), "sys.net/ipv4/conf/eth0/forwarding", 0, "1")
	expect(t, resultsOf(t, forwarding), "net-accept-redirects", f, "eth0 (1)")
	expect(t, resultsOf(t, without(iface("accept_redirects", 0, 0), "sys.net/ipv4/conf/eth0/forwarding")), "net-accept-redirects", nc, "eth0 forwards")
	// Source-routed packets are taken only when on for both.
	expect(t, resultsOf(t, iface("accept_source_route", 0, 1)), "net-source-route", p, "Not in effect")
	expect(t, resultsOf(t, iface("accept_source_route", 1, 1)), "net-source-route", f, "eth0 (1)")
	// Sources are validated with the higher of the two.
	expect(t, resultsOf(t, iface("rp_filter", 0, 0)), "net-reverse-path", f, "default, eth0")
	expect(t, resultsOf(t, iface("rp_filter", 2, 0)), "net-reverse-path", p, "conf.all.rp_filter is 2")
	// A setting the kernel listed and would not show.
	hidden := with(rocky, "sys.net/ipv4/conf/eth0/rp_filter", 1, "cat: /proc/sys/net/ipv4/conf/eth0/rp_filter: Permission denied")
	expect(t, resultsOf(t, hidden), "net-reverse-path", nc, "Permission denied")

	// A machine without IPv6.
	plain := rocky
	for name := range parseFacts(rocky).m {
		if strings.HasPrefix(name, "sys.net/ipv6/") {
			plain = without(plain, name)
		}
	}
	plain = with(with(plain, "listen.tcp6", 2, "awk: cannot open /proc/net/tcp6 (No such file or directory)"), "listen.udp6", 2, "awk: cannot open /proc/net/udp6 (No such file or directory)")
	got = resultsOf(t, plain)
	expect(t, got, "net6-accept-redirects", na, "IPv6 is not in use")
	expect(t, got, "svc-cleartext-ports", p, "None of the")
}

// The firewall rule sets here are in the form nft and iptables print, made
// from what the Ubuntu guest printed with an input chain added: none of the
// four guests has a firewall switched on to capture one from.
func TestComplianceFirewall(t *testing.T) {
	const p, f, nc = model.CompliancePassed, model.ComplianceFailed, model.ComplianceNotChecked
	ubuntu := guestFacts(t, "ubuntu-root")
	nft := func(rules string) map[string]model.ComplianceResult {
		return resultsOf(t, with(ubuntu, "fw.nft.ruleset", 0, rules))
	}

	dropping := "table inet filter {\n\tset allowed {\n\t\ttype ipv4_addr\n\t\telements = { 192.0.2.1,\n\t\t\t     192.0.2.2 }\n\t}\n\n" +
		"\tchain input {\n\t\ttype filter hook input priority filter; policy drop;\n\t\tct state established,related accept\n\t\ttcp dport { 22, 443 } accept\n\t}\n\n" +
		"\tchain forward {\n\t\ttype filter hook forward priority filter; policy drop;\n\t}\n}"
	expect(t, nft(dropping), "fw-incoming", p, "table inet filter, chain input (policy drop, 2 rule(s))")
	jumping := "table inet firewalld {\n\tchain filter_INPUT {\n\t\ttype filter hook input priority filter + 10; policy accept;\n\t\tct state { established, related } accept\n\t\tjump filter_INPUT_ZONES\n\t\treject with icmpx admin-prohibited\n\t}\n}"
	expect(t, nft(jumping), "fw-incoming", p, "chain filter_INPUT (policy accept, 3 rule(s))")
	// A chain on the input hook that accepts everything filters nothing,
	// and neither does one for IPv6 alone or one that only rewrites.
	for _, open := range []string{
		"table ip filter {\n\tchain INPUT {\n\t\ttype filter hook input priority filter; policy accept;\n\t}\n}",
		"table ip6 filter {\n\tchain INPUT {\n\t\ttype filter hook input priority filter; policy drop;\n\t}\n}",
		"table ip nat {\n\tchain INPUT {\n\t\ttype nat hook input priority 100; policy accept;\n\t\tcounter packets 1 bytes 60\n\t}\n}",
		"",
	} {
		expect(t, nft(open), "fw-incoming", f, "nftables has no chain on its input hook")
	}

	// nftables loaded and its rules unreadable: no answer, whatever else says.
	got := resultsOf(t, with(ubuntu, "fw.nft.ruleset", 1, "Operation not permitted (you must be root)"))
	expect(t, got, "fw-incoming", nc, "Operation not permitted")
	// With no nft program, the iptables that reads nftables is asked.
	viaIptables := with(with(ubuntu, "fw.nft.ruleset", 127, "sh: 1: nft: not found"), "fw.iptables.input", 0, "-P INPUT DROP\n-A INPUT -i lo -j ACCEPT")
	viaIptables = with(viaIptables, "fw.ip6tables.input", 0, "-P INPUT DROP\n-A INPUT -i lo -j ACCEPT")
	expect(t, resultsOf(t, viaIptables), "fw-incoming", p, "the INPUT chain (policy DROP, 1 rule(s))")
	expect(t, resultsOf(t, without(with(ubuntu, "fw.nft.ruleset", 127, "sh: 1: nft: not found"), "fw.iptables.input")), "fw-incoming", nc, "not installed")

	// The older iptables, on a machine without nftables.
	rocky := ipv6Unasked(guestFacts(t, "rocky-root"))
	legacy := with(with(rocky, "fw.legacy.tables", 0, "nat\nfilter"), "fw.legacy.input", 0, "-P INPUT ACCEPT\n-A INPUT -p tcp -m tcp --dport 23 -j DROP")
	expect(t, resultsOf(t, legacy), "fw-incoming", p, "the INPUT chain (policy ACCEPT, 1 rule(s))")
	legacy = with(with(rocky, "fw.legacy.tables", 0, "filter"), "fw.legacy.input", 0, "-P INPUT ACCEPT")
	expect(t, resultsOf(t, legacy), "fw-incoming", f, "policy ACCEPT, 0 rule(s)")
	expect(t, resultsOf(t, with(rocky, "fw.legacy.tables", 0, "filter")), "fw-incoming", nc, "INPUT chain")
	expect(t, resultsOf(t, with(rocky, "fw.legacy.tables", 1, "cat: /proc/net/ip_tables_names: Permission denied")), "fw-incoming", nc, "Permission denied")
	expect(t, resultsOf(t, without(rocky, "fw.nftables")), "fw-incoming", nc, "whether nftables is loaded")
}

func TestComplianceSystem(t *testing.T) {
	const p, f, na, nc = model.CompliancePassed, model.ComplianceFailed, model.ComplianceNotApplied, model.ComplianceNotChecked
	ubuntu, rocky, alpine := guestFacts(t, "ubuntu-root"), guestFacts(t, "rocky-root"), guestFacts(t, "alpine-root")

	// Cleartext services, by the port the kernel says is listened on.
	got := resultsOf(t, with(with(rocky, "listen.tcp", 0, "00000000:0016\n00000000:0017"), "listen.udp", 0, "00000000:0045"))
	expect(t, got, "svc-cleartext-ports", f, "TCP 23 (telnet), UDP 69 (TFTP)")
	got = resultsOf(t, with(rocky, "listen.tcp6", 0, "00000000000000000000000000000000:0015"))
	expect(t, got, "svc-cleartext-ports", f, "TCP 21 (FTP)")
	got = resultsOf(t, with(rocky, "listen.tcp", 2, "awk: cannot open /proc/net/tcp (Permission denied)"))
	expect(t, got, "svc-cleartext-ports", nc, "listening sockets")

	// The clock, by whichever of the three can be asked.
	got = resultsOf(t, with(rocky, "time.timedatectl", 0, "NTPSynchronized=no"))
	expect(t, got, "time-sync", f, "systemd reports the clock as not synchronized")
	unsynced := swap(t, alpine, "return value: 0 (clock synchronized)", "return value: 5 (clock not synchronized)")
	expect(t, resultsOf(t, unsynced), "time-sync", f, "The kernel reports its clock as not synchronized")
	viaChrony := with(without(rocky, "time.timedatectl"), "time.chronyc", 0, "Reference ID    : 00000000 ()\nStratum         : 0\nLeap status     : Not synchronized")
	expect(t, resultsOf(t, viaChrony), "time-sync", f, "chrony reports")
	expect(t, resultsOf(t, without(rocky, "time.timedatectl")), "time-sync", p, "chrony reports the clock as synchronized")
	expect(t, resultsOf(t, without(without(rocky, "time.timedatectl"), "time.chronyc")), "time-sync", nc, "could be asked")

	// Automatic updates: apt with its timers back on, and each thing that
	// can be missing.
	on := ubuntu
	for _, unit := range []string{"apt-daily.timer", "apt-daily-upgrade.timer"} {
		on = with(with(on, "timer."+unit+".enabled", 0, "enabled"), "timer."+unit+".active", 0, "active")
	}
	expect(t, resultsOf(t, on), "updates-automatic", p, "unattended-upgrades is installed and switched on")
	expect(t, resultsOf(t, with(on, "upd.apt.package", 1, "dpkg-query: no packages found matching unattended-upgrades")), "updates-automatic", f, "the unattended-upgrades package")
	off := swap(t, on, `APT::Periodic::Unattended-Upgrade "1";`, `APT::Periodic::Unattended-Upgrade "0";`)
	expect(t, resultsOf(t, off), "updates-automatic", f, "APT::Periodic::Unattended-Upgrade (it is off)")
	noSecurity := with(on, "upd.apt.origins", 0, `Unattended-Upgrade::Allowed-Origins:: "${distro_id}:${distro_codename}";`)
	expect(t, resultsOf(t, noSecurity), "updates-automatic", f, "a security repository")
	expect(t, resultsOf(t, with(on, "timer.apt-daily.timer.enabled", 127, "sh: 1: systemctl: not found")), "updates-automatic", nc, "systemd could not be asked")
	// dnf: the timer that installs, and the one that only does so when told.
	dnf := func(unit string) string {
		return with(with(rocky, "timer."+unit+".enabled", 0, "enabled"), "timer."+unit+".active", 0, "active")
	}
	expect(t, resultsOf(t, dnf("dnf-automatic-install.timer")), "updates-automatic", p, "dnf-automatic-install.timer is enabled and running")
	expect(t, resultsOf(t, dnf("dnf-automatic.timer")), "updates-automatic", f, "only downloads or reports")
	expect(t, resultsOf(t, with(dnf("dnf-automatic.timer"), "upd.dnf.conf", 0, "apply_updates = yes")), "updates-automatic", p, "dnf-automatic.timer is enabled")
	// A system patchbreech does not know is not guessed at.
	unknown := swap(t, swap(t, rocky, "\nID=\"rocky\"\n", "\nID=\"plan9\"\n"), "\nID_LIKE=\"rhel centos fedora\"\n", "\n")
	expect(t, resultsOf(t, unknown), "updates-automatic", nc, "does not know")

	// The audit daemon.
	expect(t, resultsOf(t, swap(t, rocky, "\npid 701\n", "\npid 0\n")), "audit-daemon", f, "`pid 0`")
	expect(t, resultsOf(t, swap(t, rocky, "\nenabled 1\nfailure 1\n", "\nenabled 0\nfailure 1\n")), "audit-daemon", f, "`enabled 0`")
	expect(t, resultsOf(t, with(rocky, "audit.status", 4, "You must be root to run this program.")), "audit-daemon", nc, "must be root")
	expect(t, resultsOf(t, with(rocky, "audit.status", 0, "AUDIT_STATUS: unexpected")), "audit-daemon", nc, "did not report")

	// SELinux and AppArmor.
	expect(t, resultsOf(t, with(rocky, "mac.selinux", 0, "0")), "mac-enforcing", f, "permissive")
	expect(t, resultsOf(t, with(rocky, "mac.selinux", 1, "cat: /sys/fs/selinux/enforce: Permission denied")), "mac-enforcing", nc, "Permission denied")
	expect(t, resultsOf(t, with(ubuntu, "mac.apparmor.enforced", 1, "0")), "mac-enforcing", f, "none of its loaded profiles")
	expect(t, resultsOf(t, with(ubuntu, "mac.apparmor.enforced", 2, "grep: /sys/kernel/security/apparmor/profiles: Permission denied")), "mac-enforcing", nc, "Permission denied")

	// A /tmp of its own with every option, and one that hides the first.
	mounts := parseFacts(ubuntu).m["mounts.init"].out
	tmp := with(ubuntu, "mounts.init", 0, mounts+"\ntmpfs /tmp tmpfs rw,nosuid,nodev,noexec,relatime 0 0")
	expect(t, resultsOf(t, tmp), "mnt-tmp", p, "/tmp is its own filesystem")
	tmp = with(ubuntu, "mounts.init", 0, mounts+"\ntmpfs /tmp tmpfs rw,nosuid,nodev,noexec 0 0\n/dev/sdb1 /tmp ext4 rw,relatime 0 0")
	expect(t, resultsOf(t, tmp), "mnt-tmp", f, "Missing: nodev, nosuid, noexec")
	// The first process's list is closed to an ordinary account, and this
	// process's own is read in its place.
	closed := with(ubuntu, "mounts.init", 1, "cat: /proc/1/mounts: Permission denied")
	expect(t, resultsOf(t, closed), "mnt-dev-shm", f, "Missing: noexec")
	expect(t, resultsOf(t, without(closed, "mounts.self")), "mnt-dev-shm", nc, "mounted filesystems")
	_ = na
}

func TestMountFor(t *testing.T) {
	mounts := "/dev/sda1 / ext4 rw,relatime 0 0\ntmpfs /tmp tmpfs rw,nosuid,nodev,noexec 0 0\n/dev/sdb1 /tmp ext4 rw 0 0\n/dev/sdc1 /tmpfiles ext4 rw,nodev 0 0\n/dev/sdd1 /var/my\\040dir xfs rw 0 0"
	if m, ok := mountFor(mounts, "/tmp"); !ok || m.point != "/tmp" || m.raw != "rw" {
		t.Errorf("/tmp is on %+v: the later of two mounts on one point is the one in use", m)
	}
	if m, _ := mountFor(mounts, "/dev/shm"); m.point != "/" || !m.options["relatime"] {
		t.Errorf("/dev/shm is on %+v", m)
	}
	if m, _ := mountFor(mounts, "/var/my dir/x"); m.point != "/var/my dir" {
		t.Errorf("a mount point with a space was read as %+v", m)
	}
	if _, ok := mountFor("", "/tmp"); ok {
		t.Error("an empty list of mounts held /tmp")
	}
}

// How the results travel: through the Executor, in a field of the report
// that an older portal does not know and so leaves alone, and not at all
// when switched off or where there are no checks.
func TestComplianceInTheReport(t *testing.T) {
	defer func(off bool) { complianceOff = off }(complianceOff)
	ubuntu := guestFacts(t, "ubuntu-root")

	complianceOff = false
	x := &pretend{out: ubuntu}
	c := compliance(context.Background(), x, false)
	if c == nil || c.Catalog != complianceCatalog || len(c.Results) != len(complianceChecks) {
		t.Fatalf("the results are %+v", c)
	}
	if len(x.ran) != 1 || !strings.HasPrefix(x.ran[0], "sh -c ") || !strings.Contains(x.ran[0], factMark) {
		t.Errorf("the checks ran %d command(s) through the Executor, not the one script", len(x.ran))
	}
	n := c.Tally()
	if n[model.CompliancePassed]+n[model.ComplianceFailed]+n[model.ComplianceNotApplied]+n[model.ComplianceNotChecked] != len(complianceChecks) || n[model.CompliancePassed] == 0 || n[model.ComplianceFailed] == 0 {
		t.Errorf("the tally is %v", n)
	}

	b, err := json.Marshal(model.Report{Hostname: "web-01", Compliance: c})
	if err != nil || !strings.Contains(string(b), `"compliance":{"catalog":"`+complianceCatalog+`","catalogue":"`+complianceCatalog+`","results":[{"id":"ssh-root-login","group":"ssh"`) {
		t.Errorf("the report reads %.200s (%v)", b, err)
	}
	// The name of the set of checks travels under the spelling it has now
	// and the one it had until 0.55.0, and is read under either: from an
	// agent of today, from an earlier one, and with both.
	for said, want := range map[string]string{
		`{"catalog":"linux-9","results":[]}`:                       "linux-9",
		`{"catalogue":"linux-8","results":[]}`:                     "linux-8",
		`{"catalog":"linux-9","catalogue":"linux-8","results":[]}`: "linux-9",
		`{"results":[]}`: "",
	} {
		var got model.Compliance
		if err := json.Unmarshal([]byte(said), &got); err != nil || got.Catalog != want {
			t.Errorf("%s is read as the set of checks %q (%v), want %q", said, got.Catalog, err, want)
		}
	}
	var old struct {
		Hostname string         `json:"hostname"`
		Updates  []model.Update `json:"updates"`
	}
	if err := json.Unmarshal(b, &old); err != nil || old.Hostname != "web-01" {
		t.Errorf("a portal that does not know the field could not read the report: %v", err)
	}
	if b, _ := json.Marshal(model.Report{}); strings.Contains(string(b), "compliance") {
		t.Errorf("a report without results still names them: %s", b)
	}

	// Switched off: nothing is run and nothing is reported.
	complianceOff = true
	x = &pretend{out: ubuntu}
	if compliance(context.Background(), x, false) != nil || len(x.ran) != 0 {
		t.Errorf("switched off, the checks still ran %v", x.ran)
	}
	complianceOff = false

	// A system there is no set of checks for gets none.
	if c := compliance(context.Background(), &pretend{out: swap(t, ubuntu, factMark+"uname 0\nLinux\n", factMark+"uname 0\nDarwin\n")}, false); c != nil {
		t.Errorf("a macOS machine got Linux's checks: %d results", len(c.Results))
	}
	// A device that could not be reached, or said nothing.
	if c := compliance(context.Background(), &pretend{err: errors.New("ssh: connect to host: timed out")}, false); c != nil {
		t.Errorf("an unreachable device got results: %+v", c)
	}
	// One that stopped part of the way: no check is judged on half the facts.
	half := ubuntu[:strings.Index(ubuntu, factMark+"mounts.init")]
	c = compliance(context.Background(), &pretend{out: half, err: errors.New("signal: killed")}, false)
	if c == nil || c.Tally()[model.ComplianceNotChecked] != len(complianceChecks) {
		t.Fatalf("on half the facts the tally is %v", c.Tally())
	}
	if !strings.Contains(c.Results[0].Reason, "stopped answering") {
		t.Errorf("the reason reads %q", c.Results[0].Reason)
	}
}

// A check that breaks says so; it does not take the others down or pass.
func TestComplianceCheckThatBreaks(t *testing.T) {
	v := runCheck(complianceCheck{id: "x", run: func(facts) verdict { var m map[string]int; m["a"] = 1; return passed("") }}, facts{})
	if v.status != model.ComplianceNotChecked || !strings.Contains(v.reason, "own check failed") {
		t.Errorf("a broken check gave %+v", v)
	}
}

func TestParseFacts(t *testing.T) {
	f := parseFacts("noise before\r\n" + factMark + "uid 0\r\n0\r\n" + factMark + "two 3\nfirst\n\nthird\n" + factMark + "bad header here\nlost\n" + factMark + "empty 1\n\n" + factMark + "end 0\n")
	if out, ok := f.ok("uid"); !ok || out != "0" || !f.root() || !f.complete {
		t.Errorf("uid was read as %q %v", out, ok)
	}
	if x := f.m["two"]; x.status != 3 || x.out != "first\n\nthird" {
		t.Errorf("a section with an empty line was read as %+v", x)
	}
	if _, has := f.m["bad"]; has || len(f.m) != 4 {
		t.Errorf("a header that is not one was read: %v", f.m)
	}
	if lines, ok := f.lines("empty"); ok || lines != nil || f.missing("empty") || f.absent("empty") {
		t.Error("a failed command with nothing to say was read as something")
	}
	if !strings.Contains(f.trouble("nowhere", "the thing"), "gave no answer about the thing") {
		t.Errorf("trouble reads %q", f.trouble("nowhere", "the thing"))
	}
	if parseFacts(factMark + "uid 0\n0\n").complete {
		t.Error("facts without their end were taken as whole")
	}
}
