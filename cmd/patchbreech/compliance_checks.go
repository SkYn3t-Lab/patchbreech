// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"fmt"
	"strconv"
	"strings"
)

// The checks. Adding one is adding an entry to complianceChecks: an id that
// never changes afterwards, a group, a title, one sentence on why it
// matters, and a function that decides it from the facts. A fact the
// function needs and compliance_facts.sh does not yet print is one more line
// there.
//
// Every check is written from the documentation of what it asks about: the
// manual pages of OpenSSH, shadow, PAM, nftables, systemd, apt, dnf and the
// audit tools, and the kernel's own description of its settings. The
// references are identifiers in NIST SP 800-53 Rev. 5, a work of the United
// States government that may be cited freely; which control a check maps to
// is patchbreech's own reading.

const nist = "NIST SP 800-53 Rev. 5 "

func refs(ids ...string) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = nist + id
	}
	return out
}

var complianceChecks = []complianceCheck{
	// The SSH server, asked for its own effective settings.
	sshSetting("ssh-root-login", "Root cannot sign in over SSH with a password",
		"The root account exists on every machine, so a password for it is the first thing guessed.",
		"permitrootlogin", "PermitRootLogin prohibit-password",
		func(v string) bool {
			return v == "no" || v == "prohibit-password" || v == "without-password" || v == "forced-commands-only"
		}, "AC-17", "AC-6", "IA-2"),
	{"ssh-password-auth", "ssh", "SSH does not accept passwords",
		"A key cannot be guessed the way a password can, and a server that takes passwords is tried by every scanner on the network.",
		refs("AC-17", "IA-2", "IA-5"), checkSSHPasswordAuth},
	sshSetting("ssh-empty-passwords", "SSH refuses accounts with an empty password",
		"An account without a password would otherwise be open to anyone who knows its name.",
		"permitemptypasswords", "PermitEmptyPasswords no",
		func(v string) bool { return v == "no" }, "AC-17", "IA-5"),
	sshSetting("ssh-max-auth-tries", "SSH allows no more sign-in attempts per connection than its default",
		"Each extra attempt in one connection is one more guess before the server hangs up.",
		"maxauthtries", "MaxAuthTries 6",
		func(v string) bool { n, err := strconv.Atoi(v); return err == nil && n >= 1 && n <= 6 }, "AC-7", "AC-17"),
	sshSetting("ssh-login-grace", "SSH drops a connection that has not signed in within two minutes",
		"Connections that never sign in hold a slot each, and with no limit they can use up every one.",
		"logingracetime", "LoginGraceTime 120",
		func(v string) bool { n, err := strconv.Atoi(v); return err == nil && n >= 1 && n <= 120 }, "AC-17", "SC-5"),
	sshSetting("ssh-host-based", "SSH does not trust another machine's word for who a user is",
		"Host-based sign-in lets anyone who controls a trusted machine sign in as any of its users.",
		"hostbasedauthentication", "HostbasedAuthentication no",
		func(v string) bool { return v == "no" }, "AC-17", "IA-2"),
	sshSetting("ssh-ignore-rhosts", "SSH ignores users' .rhosts and .shosts files",
		"Those files let a user declare other machines trusted, outside the administrator's view.",
		"ignorerhosts", "IgnoreRhosts yes",
		func(v string) bool { return v == "yes" }, "AC-17", "IA-2"),
	sshSetting("ssh-x11-forwarding", "SSH does not forward graphical sessions",
		"A forwarded X11 session gives the server's side a way back to the display of whoever connected.",
		"x11forwarding", "X11Forwarding no",
		func(v string) bool { return v == "no" }, "AC-17", "CM-7"),
	sshSetting("ssh-user-environment", "SSH does not let users set their own environment at sign-in",
		"A user-set environment can get around restrictions the server places on that user.",
		"permituserenvironment", "PermitUserEnvironment no",
		func(v string) bool { return v == "no" }, "AC-17", "CM-6"),
	sshSetting("ssh-log-level", "SSH logs sign-ins",
		"Without them there is no record of who signed in, from where, and with which key.",
		"loglevel", "LogLevel INFO",
		func(v string) bool { v = strings.ToUpper(v); return v == "INFO" || v == "VERBOSE" }, "AU-12", "AC-17"),
	{"ssh-alive-interval", "ssh", "SSH ends a session whose client has stopped answering",
		"A session left open by a client that is gone stays usable by whoever takes over its connection.",
		refs("SC-10", "AC-12"), checkSSHAlive},
	sshAlgorithms("ssh-ciphers", "SSH offers no cipher that OpenSSH leaves off by default", "ciphers", "Ciphers"),
	sshAlgorithms("ssh-macs", "SSH offers no integrity algorithm that OpenSSH leaves off by default", "macs", "MACs"),
	sshAlgorithms("ssh-kex", "SSH offers no key exchange that OpenSSH leaves off by default", "kexalgorithms", "KexAlgorithms"),
	{"ssh-host-keys", "ssh", "Only root can read the SSH server's private host keys",
		"Whoever can read a host key can pretend to be this machine to everyone who connects to it.",
		refs("AC-3", "AC-6", "IA-5"), checkSSHHostKeys},

	// Accounts and passwords.
	{"acct-empty-password", "accounts", "No account has an empty password",
		"An account with an empty password can be signed in to by anyone who knows its name.",
		refs("IA-5", "IA-5(1)"), checkEmptyPasswords},
	{"acct-extra-root", "accounts", "Root is the only account with user id 0",
		"Any account with user id 0 is root under another name, with none of the attention root gets.",
		refs("AC-6", "AC-2"), checkExtraRoot},
	{"acct-passwd-hashes", "accounts", "No password is kept in the world-readable account file",
		"Everyone can read /etc/passwd, so a password hash there can be taken away and guessed at leisure.",
		refs("IA-5", "IA-5(1)"), checkPasswdHashes},
	loginDefault("acct-password-max-age", "New accounts get a password that expires within a year",
		"A password that never expires stays good for as long as it takes to steal or guess it.",
		"PASS_MAX_DAYS", "365", "no limit", func(n int) bool { return n >= 1 && n <= 365 }),
	loginDefault("acct-password-min-age", "New accounts must keep a new password for at least a day",
		"Without a minimum age a user made to change a password can change it straight back.",
		"PASS_MIN_DAYS", "1", "0", func(n int) bool { return n >= 1 }),
	loginDefault("acct-password-warning", "New accounts are warned at least a week before a password expires",
		"A user who is not warned finds out by being locked out, and picks the next password in a hurry.",
		"PASS_WARN_AGE", "7", "no warning", func(n int) bool { return n >= 7 }),
	{"pam-password-quality", "accounts", "Changing a password goes through a strength check",
		"Without one, the shortest and most common passwords are accepted.",
		refs("IA-5(1)"), checkPAMQuality},
	{"pam-lockout", "accounts", "Repeated failed sign-ins lock the account for a while",
		"Without a lockout a password can be guessed at as fast as the machine answers.",
		refs("AC-7"), checkPAMLockout},

	// Permissions and ownership.
	fileCheck("file-passwd", "The account file belongs to root and only root can change it",
		"Whoever can write /etc/passwd can add an account with user id 0.",
		"/etc/passwd", 0o644, []string{"root"}, "chown root:root /etc/passwd && chmod 644 /etc/passwd"),
	fileCheck("file-shadow", "Only root can read or change the password hashes",
		"The hashes in /etc/shadow are what an attacker needs to guess passwords offline.",
		"/etc/shadow", 0o640, []string{"root", "shadow"}, "chown root:shadow /etc/shadow && chmod 640 /etc/shadow (group root, mode 000 or 600, on systems without a shadow group)"),
	fileCheck("file-group", "The group file belongs to root and only root can change it",
		"Whoever can write /etc/group can join any group, the administrators' among them.",
		"/etc/group", 0o644, []string{"root"}, "chown root:root /etc/group && chmod 644 /etc/group"),
	fileCheck("file-gshadow", "Only root can read or change the group passwords",
		"/etc/gshadow holds group password hashes and the list of each group's administrators.",
		"/etc/gshadow", 0o640, []string{"root", "shadow"}, "chown root:shadow /etc/gshadow && chmod 640 /etc/gshadow (group root on systems without a shadow group)"),
	fileCheck("file-sshd-config", "Only root can change the SSH server's configuration",
		"Whoever can write it decides who may sign in and how.",
		"/etc/ssh/sshd_config", 0o644, nil, "chown root:root /etc/ssh/sshd_config && chmod 600 /etc/ssh/sshd_config"),
	fileCheck("file-sudoers", "Only root can change who may use sudo, and others cannot read it",
		"Whoever can write /etc/sudoers can make themselves root.",
		"/etc/sudoers", 0o640, nil, "chown root:root /etc/sudoers && chmod 440 /etc/sudoers"),
	{"file-cron", "files", "Only root can change the system's scheduled jobs",
		"What is in the system's cron tables runs as root, so whoever can write there runs as root.",
		refs("AC-3", "AC-6", "CM-5"), checkCronFiles},
	{"file-boot-loader", "files", "Only root can change the boot loader's configuration",
		"It decides which kernel starts and with which options, including ones that switch protections off.",
		refs("AC-3", "AC-6", "CM-5"), checkBootLoader},
	{"file-etc-world-writable", "files", "No file under /etc can be written by everyone",
		"/etc holds the machine's configuration, so a file there that anyone can write is a setting anyone can change.",
		refs("AC-3", "AC-6", "CM-5"), checkEtcWritable},
	{"file-tmp-sticky", "files", "In the temporary directories, only a file's owner can delete it",
		"Without the sticky bit on a directory everyone can write, any user can remove or replace another's files there.",
		refs("AC-3", "AC-6"), checkSticky},

	// What the kernel does with network traffic.
	sysctlCheck("net-ip-forward", "network", "The machine does not route packets between its networks",
		"A machine that forwards is a way from one network into another that no firewall rule was written for.",
		"net/ipv4/ip_forward", "0", func(n int) bool { return n == 0 },
		" A router, a VPN endpoint or a container host has to forward: on one of those this finding is expected.", "CM-7", "SC-7"),
	{"net-send-redirects", "network", "The machine does not send ICMP redirects",
		"Only a router has reason to tell others to use a different route; from anything else it is a way to steer their traffic.",
		refs("CM-7", "SC-7"), checkSendRedirects},
	{"net-accept-redirects", "network", "The machine ignores ICMP redirects over IPv4",
		"A forged redirect makes the machine send its traffic through whoever sent it.",
		refs("CM-7", "SC-7"), checkAcceptRedirects},
	{"net6-accept-redirects", "network", "The machine ignores ICMP redirects over IPv6",
		"A forged redirect makes the machine send its traffic through whoever sent it.",
		refs("CM-7", "SC-7"), checkAcceptRedirects6},
	{"net-source-route", "network", "The machine refuses packets that choose their own route",
		"Source routing lets a sender pick a path that goes around the filters in between.",
		refs("CM-7", "SC-7"), checkSourceRoute},
	{"net-reverse-path", "network", "The machine drops packets whose source address it could not answer",
		"Without the check a packet with a forged source address is accepted from any interface.",
		refs("SC-7", "SC-5"), checkReversePath},
	sysctlCheck("net-syncookies", "network", "The machine keeps answering when flooded with connection requests",
		"SYN cookies let it go on accepting connections once the queue of half-open ones is full.",
		"net/ipv4/tcp_syncookies", "1", func(n int) bool { return n >= 1 }, "", "SC-5"),
	sysctlCheck("net-broadcast-ping", "network", "The machine does not answer pings sent to a whole network",
		"Answering them lets it be used to multiply traffic aimed at someone else.",
		"net/ipv4/icmp_echo_ignore_broadcasts", "1", func(n int) bool { return n == 1 }, "", "SC-5"),

	// How the kernel protects itself and its processes.
	sysctlCheck("kern-aslr", "kernel", "Programs are loaded at random addresses",
		"An attack that needs to know where code or data sits in memory fails when that changes on every start.",
		"kernel/randomize_va_space", "2", func(n int) bool { return n == 2 }, "", "SI-16"),
	sysctlCheck("kern-dmesg", "kernel", "Only administrators can read the kernel's log",
		"The kernel's messages give away addresses and details of hardware and drivers that help an attack on it.",
		"kernel/dmesg_restrict", "1", func(n int) bool { return n == 1 }, "", "SI-11", "AC-6"),
	sysctlCheck("kern-kptr", "kernel", "Kernel addresses are hidden from ordinary users",
		"Knowing where the kernel keeps things in memory is the first step of most attacks on it.",
		"kernel/kptr_restrict", "1", func(n int) bool { return n >= 1 }, "", "SI-11", "SI-16"),
	sysctlCheck("kern-ptrace", "kernel", "A process cannot attach to another that is not its child",
		"Otherwise one program taken over can read the memory, and the secrets, of every other run by the same user.",
		"kernel/yama/ptrace_scope", "1", func(n int) bool { return n >= 1 }, "", "AC-6", "SC-39"),
	sysctlCheck("kern-suid-dumps", "kernel", "A privileged program's memory is not dumped where its user can read it",
		"A core dump of a program that ran with more rights than its user can hold what that user must not see.",
		"fs/suid_dumpable", "0", func(n int) bool { return n == 0 || n == 2 }, "", "AC-6", "SI-11"),
	sysctlCheck("kern-hardlinks", "kernel", "A user cannot hard-link to a file they could not read or write",
		"Such links keep a vulnerable privileged file alive after it is replaced, and are a classic trick in shared directories.",
		"fs/protected_hardlinks", "1", func(n int) bool { return n == 1 }, "", "AC-6"),
	sysctlCheck("kern-symlinks", "kernel", "Symbolic links in shared directories are followed only when safe",
		"A link planted in a directory like /tmp makes a privileged program open a file of the attacker's choosing.",
		"fs/protected_symlinks", "1", func(n int) bool { return n == 1 }, "", "AC-6"),

	// Services and the rest of the system.
	{"fw-incoming", "system", "A firewall filters incoming traffic",
		"Without one, every service that listens is reachable by everything that can reach the machine.",
		refs("SC-7", "CM-7"), checkFirewall},
	{"svc-cleartext-ports", "system", "Nothing listens on the telnet, FTP, rsh or TFTP ports",
		"Those services send passwords and data unencrypted, or ask for none at all.",
		refs("CM-7", "SC-8", "IA-5"), checkCleartextPorts},
	{"time-sync", "system", "The clock is kept in step with a time source",
		"Logs from machines whose clocks disagree cannot be put in order, and certificates and tickets fail on a clock that is off.",
		refs("SC-45", "AU-8"), checkTimeSync},
	{"updates-automatic", "system", "Security updates are installed automatically",
		"A fix that waits for someone to install it leaves the hole open for as long as it waits.",
		refs("SI-2"), checkAutoUpdates},
	{"audit-daemon", "system", "The audit daemon is recording",
		"It keeps the record of who did what that an investigation starts from.",
		refs("AU-12"), checkAudit},
	{"mac-enforcing", "system", "SELinux or AppArmor is enforcing",
		"It confines a program that has been taken over to what that program was meant to do.",
		refs("AC-3(3)", "AC-6"), checkMAC},
	mountCheck("mnt-tmp", "/tmp cannot hold device files, privileged programs or anything that runs", "/tmp"),
	mountCheck("mnt-dev-shm", "/dev/shm cannot hold device files, privileged programs or anything that runs", "/dev/shm"),
}

// ---- SSH ----

func sshFix(setting string) string {
	return "Set `" + setting + "` in /etc/ssh/sshd_config or a file it includes, test it with `sshd -t`, then reload the SSH service."
}

// sshSettings reads one answer of `sshd -T`: a setting to a line, its name
// in small letters.
func sshSettings(out string) map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		key, value, _ := strings.Cut(strings.TrimSpace(line), " ")
		if key = strings.ToLower(key); key != "" {
			if _, seen := m[key]; !seen {
				m[key] = strings.TrimSpace(value)
			}
		}
	}
	return m
}

// sshServer returns the server's effective settings, or the verdict every
// SSH check gives when there is no server or it would not say.
func sshServer(f facts) (map[string]string, *verdict) {
	x, has := f.m["sshd.settings"]
	if !has {
		v := notApplicable("No OpenSSH server is installed.")
		return nil, &v
	}
	if x.status != 0 {
		v := notChecked(f.trouble("sshd.settings", "the SSH server's settings (sshd -T)"))
		return nil, &v
	}
	return sshSettings(x.out), nil
}

// sshMatchGuard turns a pass into "could not be checked" when the server's
// configuration has Match blocks. The server prints its settings outside
// them, and a Match block can change a setting for some connections, so a
// pass read from that answer alone could be wrong.
func sshMatchGuard(f facts, v verdict) verdict {
	if !v.is(compliancePassed) {
		return v
	}
	x, has := f.m["sshd.match"]
	switch {
	case has && x.status == 1 && strings.TrimSpace(x.out) == "":
		return v
	case has && x.status == 0:
		return notChecked("Outside its Match blocks the server passes (" + v.found + "), but its configuration has Match blocks (in " +
			strings.Join(strings.Fields(x.out), ", ") + ") that can change this for some connections, and the server does not print those.")
	}
	return notChecked("Outside any Match block the server passes, but its configuration files could not be searched for Match blocks. " +
		f.trouble("sshd.match", "the SSH server's configuration files"))
}

func sshSetting(id, title, why, key, want string, good func(string) bool, ids ...string) complianceCheck {
	return complianceCheck{id, "ssh", title, why, refs(ids...), func(f facts) verdict {
		set, v := sshServer(f)
		if v != nil {
			return *v
		}
		value, has := set[key]
		if !has {
			return notChecked("The SSH server did not report its " + key + " setting.")
		}
		found := "The server reports `" + key + " " + value + "`."
		if !good(value) {
			return failed(found, sshFix(want))
		}
		return sshMatchGuard(f, passed(found))
	}}
}

// passwordModules are the PAM modules that take an account's password.
var passwordModules = []string{"pam_unix.so", "pam_sss.so", "pam_ldap.so", "pam_krb5.so", "pam_winbind.so", "pam_systemd_home.so"}

// A server takes a password in two ways: outright, and by asking questions
// at the keyboard, which with PAM in use means whatever its PAM stack asks,
// as a rule the account's password. So passwords are off only when both
// ways are. A way the server may use only together with another, by its
// AuthenticationMethods, is not a way in by password alone.
func checkSSHPasswordAuth(f facts) verdict {
	set, v := sshServer(f)
	if v != nil {
		return *v
	}
	password := set["passwordauthentication"]
	keyboard, has := set["kbdinteractiveauthentication"]
	if !has {
		// What the setting was called before OpenSSH 8.7.
		keyboard = set["challengeresponseauthentication"]
	}
	if password == "" || keyboard == "" {
		return notChecked("The SSH server did not report its passwordauthentication and kbdinteractiveauthentication settings.")
	}
	// A build without PAM does not print the setting at all.
	pam, said := set["usepam"], "`usepam "+set["usepam"]+"`"
	if pam == "" {
		pam, said = "no", "no usepam setting, which is a build without PAM"
	}
	found := "The server reports `passwordauthentication " + password + "`, `kbdinteractiveauthentication " + keyboard + "` and " + said + "."
	// With AuthenticationMethods set, a method counts only where it is
	// enough by itself.
	if methods := set["authenticationmethods"]; methods != "" && methods != "any" {
		alone := map[string]bool{}
		for _, list := range strings.Fields(methods) {
			if !strings.Contains(list, ",") {
				name, _, _ := strings.Cut(list, ":")
				alone[name] = true
			}
		}
		if !alone["password"] {
			password = "no"
		}
		if !alone["keyboard-interactive"] {
			keyboard = "no"
		}
		found += " Its `authenticationmethods " + methods + "` decides which of them is enough by itself."
	}
	switch {
	case password != "no":
		return failed(found, sshFix("PasswordAuthentication no"))
	case keyboard != "no" && pam != "no":
		modules, service, none := pamStack(f, "auth", "sshd")
		if none != nil {
			return failed(found+" With the last two on, the server asks for the account's password through PAM.", sshFix("KbdInteractiveAuthentication no"))
		}
		if m := hasModule(modules, passwordModules...); m != "" {
			return failed(found+" With the last two on, the server asks at the keyboard what the PAM service `"+service+"` asks, and that calls "+m+", which takes the account's password.", sshFix("KbdInteractiveAuthentication no"))
		}
		return notChecked(found + " With the last two on, the server asks at the keyboard what the PAM service `" + service + "` asks. That calls " + orNothing(modules) + ", none of which patchbreech knows to take a password, so whether one is accepted was not determined.")
	}
	return sshMatchGuard(f, passed(found))
}

func checkSSHAlive(f facts) verdict {
	set, v := sshServer(f)
	if v != nil {
		return *v
	}
	interval, err1 := strconv.Atoi(set["clientaliveinterval"])
	count, err2 := strconv.Atoi(set["clientalivecountmax"])
	if err1 != nil || err2 != nil {
		return notChecked("The SSH server did not report its clientaliveinterval and clientalivecountmax settings.")
	}
	found := fmt.Sprintf("The server reports `clientaliveinterval %d` and `clientalivecountmax %d`.", interval, count)
	if interval < 1 || count < 1 {
		return failed(found+" With either at 0 the server never checks that a client is still there.", sshFix("ClientAliveInterval 300` and `ClientAliveCountMax 3"))
	}
	return sshMatchGuard(f, passed(found))
}

// sshAlgorithms compares a list of algorithms the server offers with the
// list the same build offers when it has no configuration at all. OpenSSH
// leaves an algorithm out of its defaults when it advises against it, so
// one that is offered and is not a default was switched back on.
func sshAlgorithms(id, title, key, keyword string) complianceCheck {
	why := "OpenSSH switches an algorithm off by default once it is known to be weak, so one that is back on weakens every connection that settles on it."
	return complianceCheck{id, "ssh", title, why, refs("AC-17(2)", "SC-8", "SC-13"), func(f facts) verdict {
		set, v := sshServer(f)
		if v != nil {
			return *v
		}
		base, ok := f.ok("sshd.defaults")
		if !ok {
			return notChecked(f.trouble("sshd.defaults", "this OpenSSH build's default settings (sshd -T -f /dev/null)"))
		}
		offered, defaults := set[key], sshSettings(base)[key]
		if offered == "" || defaults == "" {
			return notChecked("The SSH server did not report its " + key + " setting.")
		}
		isDefault := map[string]bool{}
		for _, a := range strings.Split(defaults, ",") {
			isDefault[a] = true
		}
		var extra []string
		list := strings.Split(offered, ",")
		for _, a := range list {
			if !isDefault[a] {
				extra = append(extra, a)
			}
		}
		if len(extra) > 0 {
			return failed("The server offers "+strings.Join(extra, ", ")+", which this build of OpenSSH leaves off by default.",
				"Take them out of the `"+keyword+"` setting in /etc/ssh/sshd_config or a file it includes (on Red Hat's family, out of the system's crypto policy), test with `sshd -t`, then reload the SSH service.")
		}
		return sshMatchGuard(f, passed(fmt.Sprintf("All %d it offers are among the ones this build of OpenSSH enables by default.", len(list))))
	}}
}

func checkSSHHostKeys(f facts) verdict {
	if _, v := sshServer(f); v != nil {
		return *v
	}
	x, has := f.m["stat.hostkeys"]
	if !has {
		return notChecked("The SSH server did not say where its host keys are.")
	}
	stats := parseStats(x.out)
	if len(stats) == 0 {
		return notChecked(f.trouble("stat.hostkeys", "the SSH server's host key files"))
	}
	var bad []string
	for _, p := range sortedKeys(stats) {
		s := stats[p]
		switch {
		case s.absent:
			// A key the server is set to use and does not have is not a key
			// anyone can read.
		case s.err != "":
			return notChecked(f.unreadable(p, s.err))
		case s.uid != 0, s.mode&^0o640 != 0, s.mode&0o040 != 0 && s.group != "root" && s.group != "ssh_keys":
			bad = append(bad, s.describe(p))
		}
	}
	if len(bad) > 0 {
		return failed(strings.Join(bad, "; ")+".", "For each: chown root:root <file> && chmod 600 <file>.")
	}
	return passed(fmt.Sprintf("All %d host key files belong to root and no one else can read them.", len(stats)))
}

// ---- Accounts ----

func checkEmptyPasswords(f facts) verdict {
	names, ok := f.lines("shadow.empty")
	if !ok {
		return notChecked(f.trouble("shadow.empty", "the password file /etc/shadow"))
	}
	if len(names) > 0 {
		return failed("These accounts have an empty password: "+strings.Join(names, ", ")+".",
			"Give each a password (`passwd <name>`) or lock it (`passwd -l <name>`).")
	}
	return passed("Every account in /etc/shadow has a password or is locked.")
}

// accounts reads the name, password field and user id of every account.
func accounts(f facts) (list [][3]string, v *verdict) {
	lines, ok := f.lines("passwd")
	if !ok || len(lines) == 0 {
		x := notChecked(f.trouble("passwd", "the account file /etc/passwd"))
		return nil, &x
	}
	for _, l := range lines {
		w := strings.Split(l, ":")
		if len(w) != 3 {
			x := notChecked("A line of /etc/passwd could not be read: it has " + strconv.Itoa(len(w)) + " of the fields expected.")
			return nil, &x
		}
		list = append(list, [3]string{w[0], w[1], w[2]})
	}
	return list, nil
}

func checkExtraRoot(f facts) verdict {
	list, v := accounts(f)
	if v != nil {
		return *v
	}
	var extra []string
	for _, a := range list {
		if n, err := strconv.Atoi(a[2]); err == nil && n == 0 && a[0] != "root" {
			extra = append(extra, a[0])
		}
	}
	if len(extra) > 0 {
		return failed("These accounts also have user id 0: "+strings.Join(extra, ", ")+".",
			"Give each its own user id (`usermod -u <id> <name>`) or remove it, and grant what it needs through sudo.")
	}
	return passed(fmt.Sprintf("Of %d accounts, only root has user id 0.", len(list)))
}

func checkPasswdHashes(f facts) verdict {
	list, v := accounts(f)
	if v != nil {
		return *v
	}
	var bad []string
	for _, a := range list {
		switch a[1] {
		case "x", "*", "!", "!!", "*LK*":
		case "":
			bad = append(bad, a[0]+" (no password at all)")
		default:
			bad = append(bad, a[0])
		}
	}
	if len(bad) > 0 {
		return failed("These accounts keep their password in /etc/passwd itself: "+strings.Join(bad, ", ")+".",
			"Run `pwconv` to move every password into /etc/shadow, then set or lock any account that had none.")
	}
	return passed(fmt.Sprintf("All %d accounts keep their password outside /etc/passwd.", len(list)))
}

// loginDefault checks one of the password-aging defaults that new accounts
// are given, from /etc/login.defs. unset is what the manual says happens
// when the setting is not there.
func loginDefault(id, title, why, key, want, unset string, good func(int) bool) complianceCheck {
	return complianceCheck{id, "accounts", title, why, refs("IA-5(1)"), func(f facts) verdict {
		stats := f.stats("stat.files")
		file, known := stats["/etc/login.defs"]
		switch {
		case !known:
			return notChecked(f.trouble("stat.files", "whether /etc/login.defs exists"))
		case file.err != "":
			return notChecked(f.unreadable("/etc/login.defs", file.err))
		case file.absent:
			if alt, ok := stats["/usr/etc/login.defs"]; ok && !alt.absent {
				return notChecked("This system keeps its defaults in /usr/etc/login.defs with changes in /etc/login.defs.d, which patchbreech does not read yet.")
			}
			return notApplicable("There is no /etc/login.defs: accounts here are not made by the shadow tools that read it.")
		}
		x, has := f.m["logindefs"]
		if !has || x.status > 1 {
			return notChecked(f.trouble("logindefs", "/etc/login.defs"))
		}
		value, seen := "", false
		for _, line := range strings.Split(x.out, "\n") {
			w := strings.Fields(line)
			if len(w) < 2 || w[0] != key {
				continue
			}
			if seen && w[1] != value {
				return notChecked(key + " is set more than once in /etc/login.defs, to " + value + " and to " + w[1] + ".")
			}
			value, seen = w[1], true
		}
		fix := "Set `" + key + " " + want + "` in /etc/login.defs. It applies to accounts made from then on; change existing ones with `chage`."
		if !seen {
			return failed(key+" is not set in /etc/login.defs, which means "+unset+".", fix)
		}
		n, err := strconv.Atoi(value)
		if err != nil {
			return notChecked(key + " in /etc/login.defs is `" + value + "`, which is not a number.")
		}
		found := "/etc/login.defs has `" + key + " " + value + "`."
		if !good(n) {
			return failed(found, fix)
		}
		return passed(found)
	}}
}

// pamStack lists the modules of one kind that one of some services calls,
// or the verdict to give when PAM is not there or could not be read whole.
func pamStack(f facts, kind string, services ...string) (modules []string, service string, v *verdict) {
	files := f.pamFiles()
	if len(files) == 0 {
		x := notApplicable("This system has no PAM configuration.")
		if dir, ok := f.stats("stat.files")["/etc/pam.d"]; !ok || !dir.absent {
			x = notChecked(f.trouble("pam./etc/pam.d/other", "the PAM configuration in /etc/pam.d"))
		}
		return nil, "", &x
	}
	if service = pamService(files, services...); service == "" {
		x := notChecked("None of the PAM services " + strings.Join(append(services, "other"), ", ") + " has a file.")
		return nil, "", &x
	}
	modules, whole := pamModules(files, service, kind, 0)
	if !whole {
		x := notChecked("The PAM service `" + service + "` includes a file that could not be read, so its " + kind + " stack is not known in full.")
		return nil, service, &x
	}
	return modules, service, nil
}

func hasModule(modules []string, wanted ...string) string {
	for _, m := range modules {
		for _, w := range wanted {
			if m == w {
				return m
			}
		}
	}
	return ""
}

func checkPAMQuality(f facts) verdict {
	modules, service, v := pamStack(f, "password", "passwd")
	if v != nil {
		return *v
	}
	if m := hasModule(modules, "pam_pwquality.so", "pam_passwdqc.so", "pam_cracklib.so"); m != "" {
		return passed("The password stack of the PAM service `" + service + "` calls " + m + ".")
	}
	return failed("The password stack of the PAM service `"+service+"` calls "+orNothing(modules)+": no strength check among them.",
		"Install pam_pwquality (libpam-pwquality on Debian's family) and add it to the password stack ahead of pam_unix, the way the system does it: `pam-auth-update` on Debian's family, `authselect` on Red Hat's, `pam-config` on SUSE.")
}

func checkPAMLockout(f facts) verdict {
	// The SSH server's own stack counts only when the server uses PAM.
	services := []string{"login"}
	if set, none := sshServer(f); none == nil && set["usepam"] == "yes" {
		services = []string{"sshd", "login"}
	}
	modules, service, v := pamStack(f, "auth", services...)
	if v != nil {
		return *v
	}
	if m := hasModule(modules, "pam_faillock.so", "pam_tally2.so", "pam_tally.so"); m != "" {
		return passed("The auth stack of the PAM service `" + service + "` calls " + m + ".")
	}
	return failed("The auth stack of the PAM service `"+service+"` calls "+orNothing(modules)+": nothing among them counts failed sign-ins.",
		"Add pam_faillock to the auth and account stacks, the way the system does it: `authselect enable-feature with-faillock` on Red Hat's family, `pam-auth-update` with a faillock profile on Debian's, `pam-config` on SUSE.")
}

func orNothing(list []string) string {
	if len(list) == 0 {
		return "no module"
	}
	return strings.Join(list, ", ")
}

// ---- Files ----

// fileFault says what is wrong with a file's owner, group or mode, or
// nothing. limit holds every permission bit the file may have; groups, when
// given, are the groups it may belong to.
func fileFault(p string, s fileStat, limit uint32, groups []string) string {
	groupOK := len(groups) == 0
	for _, g := range groups {
		groupOK = groupOK || s.group == g
	}
	if s.uid == 0 && groupOK && s.mode&^limit == 0 {
		return ""
	}
	return s.describe(p)
}

// oneFile looks one file up among those the script examined.
func oneFile(f facts, p string) (fileStat, *verdict) {
	s, known := f.stats("stat.files")[p]
	var v verdict
	switch {
	case !known:
		v = notChecked(f.trouble("stat.files", "who owns "+p))
	case s.err != "":
		v = notChecked(f.unreadable(p, s.err))
	case s.absent:
		v = notApplicable(p + " does not exist on this system.")
	default:
		return s, nil
	}
	return s, &v
}

func fileCheck(id, title, why, p string, limit uint32, groups []string, fix string) complianceCheck {
	return complianceCheck{id, "files", title, why, refs("AC-3", "AC-6"), func(f facts) verdict {
		s, v := oneFile(f, p)
		if v != nil {
			return *v
		}
		if fault := fileFault(p, s, limit, groups); fault != "" {
			return failed(fault+".", fix)
		}
		return passed(s.describe(p) + ".")
	}}
}

// manyFiles checks every one of some paths that exists. none is the verdict
// when not one of them does.
func manyFiles(f facts, paths []string, limit uint32, fix string, none verdict) verdict {
	stats := f.stats("stat.files")
	var good, bad []string
	for _, p := range paths {
		s, known := stats[p]
		switch {
		case !known:
			return notChecked(f.trouble("stat.files", "who owns "+p))
		case s.err != "":
			return notChecked(f.unreadable(p, s.err))
		case s.absent:
		case fileFault(p, s, limit, nil) != "":
			bad = append(bad, s.describe(p))
		default:
			good = append(good, s.describe(p))
		}
	}
	switch {
	case len(bad) > 0:
		return failed(strings.Join(bad, "; ")+".", fix)
	case len(good) == 0:
		return none
	}
	return passed(strings.Join(good, "; ") + ".")
}

func checkCronFiles(f facts) verdict {
	return manyFiles(f, []string{"/etc/crontab", "/etc/cron.d", "/etc/cron.hourly", "/etc/cron.daily", "/etc/cron.weekly", "/etc/cron.monthly", "/etc/crontabs"},
		0o7755, "For each: chown root <path> && chmod go-w <path>.",
		notApplicable("This system has none of the system cron tables (/etc/crontab, /etc/cron.d and the like)."))
}

func checkBootLoader(f facts) verdict {
	paths := []string{"/boot/grub/grub.cfg", "/boot/grub2/grub.cfg", "/boot/extlinux.conf", "/boot/extlinux/extlinux.conf", "/boot/loader/loader.conf"}
	// A boot loader's own copy on the EFI partition is found by pattern, so
	// its name is only known from what the script found.
	for _, p := range sortedKeys(f.stats("stat.files")) {
		if strings.HasPrefix(p, "/boot/efi/EFI/") && !strings.Contains(p, "*") {
			paths = append(paths, p)
		}
	}
	return manyFiles(f, paths, 0o7755, "For each: chown root:root <file> && chmod 600 <file>.",
		notChecked("No boot loader configuration was found where patchbreech looks: GRUB's grub.cfg under /boot/grub, /boot/grub2 or /boot/efi/EFI, extlinux.conf, or systemd-boot's loader.conf."))
}

func checkEtcWritable(f facts) verdict {
	list, ok := f.lines("etc.worldwritable")
	if !ok {
		return notChecked(f.trouble("etc.worldwritable", "the files under /etc"))
	}
	if len(list) > 0 {
		shown := list
		if len(shown) > 8 {
			shown = shown[:8]
		}
		return failed(fmt.Sprintf("%d file(s) under /etc can be written by everyone: %s.", len(list), strings.Join(shown, ", ")), "For each: chmod o-w <file>.")
	}
	return passed("No file under /etc can be written by everyone.")
}

func checkSticky(f facts) verdict {
	var good, bad []string
	for _, p := range []string{"/tmp", "/var/tmp"} {
		s, v := oneFile(f, p)
		switch {
		case v != nil && v.is(complianceNotApplied):
		case v != nil:
			return *v
		case s.mode&0o002 != 0 && s.mode&0o1000 == 0:
			bad = append(bad, s.describe(p))
		default:
			good = append(good, s.describe(p))
		}
	}
	switch {
	case len(bad) > 0:
		return failed(strings.Join(bad, "; ")+": everyone can write there and the sticky bit is not set.", "For each: chmod +t <directory>.")
	case len(good) == 0:
		return notApplicable("This system has neither /tmp nor /var/tmp.")
	}
	return passed(strings.Join(good, "; ") + ".")
}

// ---- Kernel settings ----

func dotted(key string) string { return strings.ReplaceAll(key, "/", ".") }

func sysctlFix(lines ...string) string {
	return "Put `" + strings.Join(lines, "` and `") + "` in a file under /etc/sysctl.d/ and load it with `sysctl --system` (or restart, where there is no such command)."
}

func sysctlCheck(id, group, title, why, key, want string, good func(int) bool, note string, ids ...string) complianceCheck {
	return complianceCheck{id, group, title, why, refs(ids...), func(f facts) verdict {
		n, ok, absent := f.sysctl(key)
		switch {
		case absent:
			return notChecked("This kernel has no " + dotted(key) + " setting, and whether something else does its work was not determined.")
		case !ok:
			return notChecked(f.trouble("sys."+key, "the kernel setting "+dotted(key)))
		}
		found := fmt.Sprintf("%s is %d.", dotted(key), n)
		if !good(n) {
			return failed(found+note, sysctlFix(dotted(key)+" = "+want))
		}
		return passed(found)
	}}
}

// ifaces reads one per-interface setting for a check, or the verdict to
// give when the kernel did not list it in full.
func ifaces(f facts, family, setting string) (map[string]int, *verdict) {
	m := f.ifaceSettings(family, setting)
	if _, ok := m["all"]; !ok {
		v := notChecked("The kernel did not list its net." + family + ".conf.*." + setting + " settings.")
		return nil, &v
	}
	for _, name := range sortedKeys(m) {
		if m[name] < 0 {
			v := notChecked(f.trouble("sys.net/"+family+"/conf/"+name+"/"+setting, "the kernel setting net."+family+".conf."+name+"."+setting))
			return nil, &v
		}
	}
	return m, nil
}

// ifaceVerdict turns the interfaces a setting is in effect on into a verdict.
// "default" stands for interfaces that do not exist yet. The loopback
// interface is left out: nothing arrives on it from outside.
func ifaceVerdict(m map[string]int, setting string, on func(iface string) bool, want int, family string) verdict {
	var hit []string
	for _, name := range sortedKeys(m) {
		if name != "all" && name != "lo" && on(name) {
			hit = append(hit, name)
		}
	}
	state := fmt.Sprintf("conf.all.%s is %d", setting, m["all"])
	if len(hit) > 0 {
		for i, name := range hit {
			hit[i] = fmt.Sprintf("%s (%d)", name, m[name])
		}
		return failed("In effect on: "+strings.Join(hit, ", ")+"; "+state+". `default` is what a new interface gets.",
			sysctlFix(fmt.Sprintf("net.%s.conf.all.%s = %d", family, setting, want), fmt.Sprintf("net.%s.conf.default.%s = %d", family, setting, want))+
				" Set it too for each interface named here that already exists.")
	}
	return passed("Not in effect on any interface (" + strings.Join(sortedKeys(m), ", ") + "); " + state + ".")
}

// The kernel sends redirects on an interface when the setting is on for
// that interface or for "all".
func checkSendRedirects(f facts) verdict {
	m, v := ifaces(f, "ipv4", "send_redirects")
	if v != nil {
		return *v
	}
	return ifaceVerdict(m, "send_redirects", func(i string) bool { return m["all"] == 1 || m[i] == 1 }, 0, "ipv4")
}

// The kernel accepts redirects on an interface that forwards when the
// setting is on for it and for "all", and on one that does not forward when
// it is on for either.
func checkAcceptRedirects(f facts) verdict {
	m, v := ifaces(f, "ipv4", "accept_redirects")
	if v != nil {
		return *v
	}
	fwd, v := ifaces(f, "ipv4", "forwarding")
	if v != nil {
		return *v
	}
	for name := range m {
		if _, ok := fwd[name]; !ok {
			return notChecked("The kernel did not say whether the interface " + name + " forwards, which decides whether it accepts redirects.")
		}
	}
	return ifaceVerdict(m, "accept_redirects", func(i string) bool {
		if fwd[i] == 1 {
			return m["all"] == 1 && m[i] == 1
		}
		return m["all"] == 1 || m[i] == 1
	}, 0, "ipv4")
}

// Over IPv6 each interface has its own setting, and "all" sets them all.
func checkAcceptRedirects6(f facts) verdict {
	if len(f.ifaceSettings("ipv6", "accept_redirects")) == 0 {
		return notApplicable("IPv6 is not in use: the kernel lists no IPv6 settings.")
	}
	m, v := ifaces(f, "ipv6", "accept_redirects")
	if v != nil {
		return *v
	}
	return ifaceVerdict(m, "accept_redirects", func(i string) bool { return m[i] == 1 }, 0, "ipv6")
}

// The kernel accepts source-routed packets on an interface only when the
// setting is on for that interface and for "all".
func checkSourceRoute(f facts) verdict {
	m, v := ifaces(f, "ipv4", "accept_source_route")
	if v != nil {
		return *v
	}
	return ifaceVerdict(m, "accept_source_route", func(i string) bool { return m["all"] == 1 && m[i] == 1 }, 0, "ipv4")
}

// The kernel validates sources on an interface with the higher of that
// interface's setting and "all"; 0 is no validation.
func checkReversePath(f facts) verdict {
	m, v := ifaces(f, "ipv4", "rp_filter")
	if v != nil {
		return *v
	}
	var off []string
	for _, name := range sortedKeys(m) {
		if name != "all" && name != "lo" && m["all"] == 0 && m[name] == 0 {
			off = append(off, name)
		}
	}
	state := fmt.Sprintf("conf.all.rp_filter is %d", m["all"])
	if len(off) > 0 {
		return failed("No source validation on: "+strings.Join(off, ", ")+"; "+state+". `default` is what a new interface gets.",
			sysctlFix("net.ipv4.conf.all.rp_filter = 1", "net.ipv4.conf.default.rp_filter = 1")+" Use 2, the loose mode, on a machine with asymmetric routes.")
	}
	return passed("Sources are validated on every interface (" + strings.Join(sortedKeys(m), ", ") + "); " + state + ".")
}

// ---- The rest of the system ----

func checkFirewall(f facts) verdict {
	var read, unread []string
	nf, _ := f.ok("fw.nftables")
	switch strings.TrimSpace(nf) {
	case "absent":
		read = append(read, "nftables is not loaded in the kernel")
	case "loaded":
		if rules, ok := f.ok("fw.nft.ruleset"); ok {
			if chains := nftInput(rules); len(chains) > 0 {
				return passed("nftables filters incoming traffic in " + strings.Join(chains, "; ") + ".")
			}
			read = append(read, "nftables has no chain on its input hook that drops by default or holds a rule")
		} else if out, ok := f.ok("fw.iptables.input"); ok && f.missing("fw.nft.ruleset") {
			filtering, described := iptablesInput(out)
			if filtering {
				return passed("iptables filters incoming traffic in " + described + ".")
			}
			if described == "" {
				unread = append(unread, "iptables did not print its INPUT chain")
			} else {
				read = append(read, "iptables shows "+described)
			}
		} else {
			unread = append(unread, f.trouble("fw.nft.ruleset", "the nftables rule set (nft list ruleset)"))
		}
	default:
		unread = append(unread, f.trouble("fw.nftables", "whether nftables is loaded"))
	}
	if tables, ok := f.lines("fw.legacy.tables"); ok {
		hasFilter := false
		for _, t := range tables {
			hasFilter = hasFilter || t == "filter"
		}
		if !hasFilter {
			read = append(read, "the older iptables has no filter table loaded")
		} else if out, ok := f.ok("fw.legacy.input"); ok {
			filtering, described := iptablesInput(out)
			if filtering {
				return passed("iptables filters incoming traffic in " + described + ".")
			}
			if described == "" {
				unread = append(unread, "iptables did not print its INPUT chain")
			} else {
				read = append(read, "the older iptables shows "+described)
			}
		} else {
			unread = append(unread, f.trouble("fw.legacy.input", "the older iptables' INPUT chain"))
		}
	} else if f.absent("fw.legacy.tables") {
		read = append(read, "the older iptables is not loaded in the kernel")
	} else {
		unread = append(unread, f.trouble("fw.legacy.tables", "whether the older iptables is loaded"))
	}
	if len(unread) > 0 {
		return notChecked(strings.Join(unread, " "))
	}
	return failed("Nothing filters incoming traffic: "+strings.Join(read, "; ")+".",
		"Switch on the system's firewall (ufw, firewalld or an nftables rule set) with a rule set that drops incoming traffic the machine does not serve. Allow SSH first if that is how you reach it.")
}

func checkCleartextPorts(f facts) verdict {
	tcp, ok := f.lines("listen.tcp")
	if !ok {
		return notChecked(f.trouble("listen.tcp", "the kernel's list of listening sockets"))
	}
	udp, ok := f.lines("listen.udp")
	if !ok {
		return notChecked(f.trouble("listen.udp", "the kernel's list of UDP sockets"))
	}
	// Without IPv6 the kernel has no such lists, and that is not a fault.
	tcp6, _ := f.lines("listen.tcp6")
	udp6, _ := f.lines("listen.udp6")
	for _, name := range []string{"listen.tcp6", "listen.udp6"} {
		if x, has := f.m[name]; !has || x.status != 0 && !f.absent(name) {
			return notChecked(f.trouble(name, "the kernel's list of IPv6 sockets"))
		}
	}
	t, u := listeningPorts(append(tcp, tcp6...)), listeningPorts(append(udp, udp6...))
	var open []string
	for _, p := range []struct {
		port int
		name string
	}{{21, "FTP"}, {23, "telnet"}, {512, "rexec"}, {513, "rlogin"}, {514, "rsh"}} {
		if t[p.port] {
			open = append(open, fmt.Sprintf("TCP %d (%s)", p.port, p.name))
		}
	}
	if u[69] {
		open = append(open, "UDP 69 (TFTP)")
	}
	if len(open) > 0 {
		return failed("Something listens on "+strings.Join(open, ", ")+".",
			"Find it with `ss -ltnup`, then stop and remove that service; use SSH and SFTP in its place.")
	}
	return passed(fmt.Sprintf("None of the %d TCP and %d UDP ports in use is one of them.", len(t), len(u)))
}

func checkTimeSync(f facts) verdict {
	fix := "Run a time service and give it a source: systemd-timesyncd (`timedatectl set-ntp true`), chrony or ntpd. A guest whose clock its hypervisor sets still shows as not synchronised until one runs."
	if out, ok := f.ok("time.timedatectl"); ok {
		switch strings.TrimSpace(out) {
		case "NTPSynchronized=yes":
			return passed("systemd reports the clock as synchronised.")
		case "NTPSynchronized=no":
			return failed("systemd reports the clock as not synchronised.", fix)
		}
	}
	if out, ok := f.ok("time.adjtimex"); ok {
		for _, line := range strings.Split(out, "\n") {
			rest, is := strings.CutPrefix(strings.TrimSpace(line), "return value:")
			if w := strings.Fields(rest); is && len(w) > 0 {
				// The kernel answers 5 when its clock is not synchronised
				// and 0 to 4 when it is.
				if n, err := strconv.Atoi(w[0]); err == nil && n == 5 {
					return failed("The kernel reports its clock as not synchronised.", fix)
				} else if err == nil && n >= 0 && n <= 4 {
					return passed("The kernel reports its clock as synchronised.")
				}
			}
		}
	}
	if out, ok := f.ok("time.chronyc"); ok {
		for _, line := range strings.Split(out, "\n") {
			key, value, _ := strings.Cut(line, ":")
			if strings.TrimSpace(key) != "Leap status" {
				continue
			}
			if value = strings.TrimSpace(value); value == "Not synchronised" {
				return failed("chrony reports the clock as not synchronised.", fix)
			} else if value != "" {
				return passed("chrony reports the clock as synchronised (leap status: " + value + ").")
			}
		}
	}
	return notChecked("Neither systemd (timedatectl), the kernel (through busybox adjtimex) nor chrony (chronyc) could be asked whether the clock is synchronised.")
}

func checkAutoUpdates(f facts) verdict {
	ids := f.systemIDs()
	switch {
	case ids["debian"] || ids["ubuntu"]:
		return autoUpdatesApt(f)
	case ids["rhel"] || ids["fedora"] || ids["centos"]:
		return autoUpdatesDnf(f)
	case ids["suse"] || ids["opensuse"]:
		if enabled, active, known := f.timer("transactional-update.timer"); known && enabled && active {
			return passed("transactional-update.timer is enabled and running.")
		}
		return notChecked("Apart from transactional-update, which is not running here, SUSE has no one standard way to install updates unattended that patchbreech can read.")
	case ids["alpine"] || ids["arch"]:
		return notApplicable("This system has no automatic updater of its own. A patchbreech policy can install its updates on a schedule.")
	}
	return notChecked("patchbreech does not know how this system installs updates unattended.")
}

func autoUpdatesApt(f facts) verdict {
	periodic, ok := f.lines("upd.apt.periodic")
	if !ok {
		return notChecked(f.trouble("upd.apt.periodic", "apt's configuration (apt-config dump)"))
	}
	origins, ok := f.lines("upd.apt.origins")
	if !ok {
		return notChecked(f.trouble("upd.apt.origins", "apt's configuration (apt-config dump)"))
	}
	var wrong []string
	if pkg, _ := f.ok("upd.apt.package"); !strings.HasPrefix(pkg, "ii") {
		wrong = append(wrong, "the unattended-upgrades package")
	}
	for _, key := range []string{"APT::Periodic::Update-Package-Lists", "APT::Periodic::Unattended-Upgrade"} {
		if v, has := aptValue(periodic, key); !has || v == "" || v == "0" {
			wrong = append(wrong, key+" (it is off)")
		}
	}
	security := false
	for _, l := range origins {
		if strings.HasPrefix(l, "Unattended-Upgrade::Allowed-Origins:: ") || strings.HasPrefix(l, "Unattended-Upgrade::Origins-Pattern:: ") {
			security = security || strings.Contains(strings.ToLower(l), "security")
		}
	}
	if !security {
		wrong = append(wrong, "a security repository among the origins unattended-upgrades may install from")
	}
	for _, unit := range []string{"apt-daily.timer", "apt-daily-upgrade.timer"} {
		enabled, active, known := f.timer(unit)
		if !known {
			return notChecked("systemd could not be asked about " + unit + ", which is what starts the unattended upgrade.")
		}
		if !enabled || !active {
			wrong = append(wrong, unit+" enabled and running")
		}
	}
	if len(wrong) > 0 {
		return failed("Not in place: "+strings.Join(wrong, "; ")+".",
			"Install unattended-upgrades, run `dpkg-reconfigure -plow unattended-upgrades`, and `systemctl enable --now apt-daily.timer apt-daily-upgrade.timer`.")
	}
	return passed("unattended-upgrades is installed and switched on, may install from a security repository, and both apt timers run.")
}

func autoUpdatesDnf(f facts) verdict {
	applies := func(name string) bool {
		lines, _ := f.lines(name)
		on := false
		for _, l := range lines {
			_, v, _ := strings.Cut(l, "=")
			switch strings.ToLower(strings.TrimSpace(v)) {
			case "yes", "true", "1", "on":
				on = true
			default:
				on = false
			}
		}
		return on
	}
	var seen []string
	for _, t := range []struct {
		unit, conf string
		always     bool
	}{
		{"dnf-automatic-install.timer", "", true},
		{"dnf-automatic.timer", "upd.dnf.conf", false},
		{"dnf5-automatic.timer", "upd.dnf5.conf", false},
	} {
		enabled, active, known := f.timer(t.unit)
		if !known {
			return notChecked("systemd could not be asked about " + t.unit + ".")
		}
		if !enabled || !active {
			continue
		}
		if t.always || applies(t.conf) {
			return passed(t.unit + " is enabled and running, and it installs what it finds.")
		}
		seen = append(seen, "installing: "+t.unit+" runs but only downloads or reports (apply_updates is not yes)")
	}
	if len(seen) == 0 {
		seen = []string{"a dnf-automatic timer that is enabled and running"}
	}
	return failed("Not in place: "+strings.Join(seen, "; ")+".",
		"Install dnf-automatic and `systemctl enable --now dnf-automatic-install.timer`, or set `apply_updates = yes` in /etc/dnf/automatic.conf and enable dnf-automatic.timer.")
}

func checkAudit(f facts) verdict {
	fix := "Install the audit package (auditd on Debian's family, audit elsewhere) and enable and start its auditd service."
	if f.missing("audit.status") {
		return failed("The audit tools are not installed (there is no auditctl), so no audit daemon runs.", fix)
	}
	lines, ok := f.lines("audit.status")
	if !ok {
		return notChecked(f.trouble("audit.status", "the kernel's audit status (auditctl -s)"))
	}
	enabled, pid := -1, -1
	for _, l := range lines {
		w := strings.Fields(l)
		if len(w) < 2 {
			continue
		}
		n, err := strconv.Atoi(w[1])
		switch {
		case err != nil:
		case w[0] == "enabled":
			enabled = n
		case w[0] == "pid":
			pid = n
		}
	}
	if enabled < 0 || pid < 0 {
		return notChecked("auditctl did not report whether auditing is enabled and which process records it.")
	}
	found := fmt.Sprintf("The kernel reports auditing `enabled %d` and the recording daemon as `pid %d`.", enabled, pid)
	if enabled == 0 || pid == 0 {
		return failed(found+" With enabled at 0 nothing is audited, and with pid at 0 no daemon records it.", fix)
	}
	return passed(found)
}

func checkMAC(f facts) verdict {
	fix := "Use the one the system ships: on Red Hat's family set `SELINUX=enforcing` in /etc/selinux/config and run `setenforce 1`; on Debian's and SUSE's install and start apparmor and put its profiles in enforce mode with `aa-enforce`."
	lsm, _ := f.ok("mac.lsm")
	if lsm = strings.TrimSpace(lsm); lsm == "" {
		lsm = "not reported"
	}
	if out, ok := f.ok("mac.selinux"); ok {
		switch strings.TrimSpace(out) {
		case "1":
			return passed("SELinux is enforcing.")
		case "0":
			return failed("SELinux is loaded but permissive: it logs what it would refuse and refuses nothing.", fix)
		}
		return notChecked("SELinux reported `" + clip(strings.TrimSpace(out), 40) + "` where 0 or 1 was expected.")
	} else if !f.absent("mac.selinux") {
		return notChecked(f.trouble("mac.selinux", "whether SELinux is enforcing"))
	}
	on, ok := f.ok("mac.apparmor.enabled")
	switch {
	case ok && strings.TrimSpace(on) == "Y":
		x := f.m["mac.apparmor.enforced"]
		n, err := strconv.Atoi(strings.TrimSpace(x.out))
		if x.status > 1 || err != nil {
			return notChecked(f.trouble("mac.apparmor.enforced", "the AppArmor profiles that are loaded"))
		}
		if n == 0 {
			return failed("AppArmor is on, but none of its loaded profiles is in enforce mode.", fix)
		}
		return passed(fmt.Sprintf("AppArmor is on with %d profile(s) in enforce mode.", n))
	case ok && strings.TrimSpace(on) == "N", f.absent("mac.apparmor.enabled"):
		return failed("Neither SELinux nor AppArmor is active. The kernel's security modules: "+lsm+".", fix)
	}
	return notChecked(f.trouble("mac.apparmor.enabled", "whether AppArmor is on"))
}

func mountCheck(id, title, dir string) complianceCheck {
	why := "Everyone can write there, so it is where an attacker's first file lands; these options keep that file from being run or from carrying privileges."
	return complianceCheck{id, "system", title, why, refs("CM-7", "AC-6"), func(f facts) verdict {
		mounts, ok := f.ok("mounts.init")
		if !ok {
			if mounts, ok = f.ok("mounts.self"); !ok {
				return notChecked(f.trouble("mounts.self", "the kernel's list of mounted filesystems"))
			}
		}
		m, found := mountFor(mounts, dir)
		if !found {
			return notChecked("The kernel's list of mounted filesystems has none that holds " + dir + ".")
		}
		var lacking []string
		for _, o := range []string{"nodev", "nosuid", "noexec"} {
			if !m.options[o] {
				lacking = append(lacking, o)
			}
		}
		where := dir + " is its own filesystem, mounted with " + m.raw
		if m.point != dir {
			where = dir + " is not a filesystem of its own: it is part of the one mounted at " + m.point + " with " + m.raw
		}
		if len(lacking) > 0 {
			return failed(where+". Missing: "+strings.Join(lacking, ", ")+".",
				"Give "+dir+" a filesystem of its own (a tmpfs is usual) mounted with nodev,nosuid,noexec: a line in /etc/fstab, or the system's tmp.mount unit for /tmp.")
		}
		return passed(where + ".")
	}}
}
