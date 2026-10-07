// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"fmt"
	"strconv"
	"strings"
)

// The checks for FreeBSD. They have the same shape as the ones for Linux in
// compliance_checks.go, and the SSH server's are the same checks under ids
// of their own, because OpenSSH answers the same way on both. The facts come
// from compliance_bsd_facts.sh.
//
// Every check is written from FreeBSD's own documentation of what it asks
// about: the manual pages security(7), init(8), passwd(5), crypt(3), pw(8),
// ttys(5), syslogd(8), periodic.conf(5), pfctl(8), ipfw(8), ntptime(8),
// mount(8) and the kernel's own description of each setting (sysctl -d),
// and the Handbook's chapters on security and on the installer's hardening
// options.

const complianceBSDCatalogue = "freebsd-1"

var complianceBSDChecks = bsdChecks()

func bsdChecks() []complianceCheck {
	var list []complianceCheck
	// The SSH server's checks, with what they say about fixing put the way
	// FreeBSD has it.
	for _, c := range complianceChecks {
		if c.group != "ssh" {
			continue
		}
		run := c.run
		if c.id == "ssh-password-auth" {
			run = checkBSDPasswordAuth
		}
		c.id = "bsd-" + c.id
		c.run = func(f facts) verdict {
			v := run(f)
			v.fix = strings.ReplaceAll(v.fix, "root:root", "root:wheel")
			v.fix = strings.ReplaceAll(v.fix, " (on Red Hat's family, out of the system's crypto policy)", "")
			return v
		}
		list = append(list, c)
	}
	return append(list, bsdOwnChecks...)
}

var bsdOwnChecks = []complianceCheck{
	// Accounts and passwords.
	{"bsd-acct-empty-password", "accounts", "No account has an empty password",
		"An account with an empty password can be signed in to at the console by anyone who knows its name.",
		refs("IA-5", "IA-5(1)"), checkBSDEmptyPasswords},
	{"bsd-acct-extra-root", "accounts", "No account other than root with user id 0 has a password",
		"Any account with user id 0 is root under another name, with none of the attention root gets.",
		refs("AC-6", "AC-2"), checkBSDExtraRoot},
	{"bsd-acct-passwd-hashes", "accounts", "No password is kept in the world-readable account file",
		"Everyone can read /etc/passwd, so a password hash there can be taken away and guessed at leisure.",
		refs("IA-5", "IA-5(1)"), checkBSDPasswdHashes},
	{"bsd-acct-hash-strength", "accounts", "Every stored password is hashed with a method that is slow to guess at",
		"A password hashed with DES, MD5 or the NT method can be guessed at billions of times a second once the hash is taken.",
		refs("IA-5(1)", "SC-13"), checkBSDHashStrength},

	// Permissions and ownership.
	{"bsd-file-master-passwd", "files", "Only root can read or change the password hashes",
		"The hashes in /etc/master.passwd and /etc/spwd.db are what an attacker needs to guess passwords offline.",
		refs("AC-3", "AC-6"), func(f facts) verdict {
			return manyFiles(f, []string{"/etc/master.passwd", "/etc/spwd.db"}, 0o600,
				"For each: chown root:wheel <file> && chmod 600 <file>.",
				notChecked("Neither /etc/master.passwd nor /etc/spwd.db was found, which a FreeBSD system cannot do without."))
		}},
	{"bsd-file-passwd", "files", "The account and group files belong to root and only root can change them",
		"Whoever can write /etc/passwd or /etc/group can add an account with user id 0 or join any group.",
		refs("AC-3", "AC-6"), func(f facts) verdict {
			return manyFiles(f, []string{"/etc/passwd", "/etc/pwd.db", "/etc/group"}, 0o644,
				"For each: chown root:wheel <file> && chmod 644 <file>.",
				notChecked("None of /etc/passwd, /etc/pwd.db and /etc/group was found, which a FreeBSD system cannot do without."))
		}},
	fileCheck("bsd-file-sshd-config", "Only root can change the SSH server's configuration",
		"Whoever can write it decides who may sign in and how.",
		"/etc/ssh/sshd_config", 0o644, nil, "chown root:wheel /etc/ssh/sshd_config && chmod 644 /etc/ssh/sshd_config"),
	fileCheck("bsd-file-sudoers", "Only root can change who may use sudo, and others cannot read it",
		"Whoever can write the sudoers file can make themselves root.",
		"/usr/local/etc/sudoers", 0o440, nil, "chown root:wheel /usr/local/etc/sudoers && chmod 440 /usr/local/etc/sudoers"),
	{"bsd-file-cron", "files", "Only root can change the system's scheduled jobs",
		"What is in the system's cron tables runs as root, so whoever can write there runs as root.",
		refs("AC-3", "AC-6", "CM-5"), func(f facts) verdict {
			return manyFiles(f, []string{"/etc/crontab", "/etc/cron.d", "/var/cron/tabs"}, 0o7755,
				"For each: chown root <path> && chmod go-w <path>.",
				notApplicable("This system has none of the cron tables /etc/crontab, /etc/cron.d and /var/cron/tabs."))
		}},
	{"bsd-file-boot-loader", "files", "Only root can change the boot loader's configuration",
		"It decides which kernel and modules start and with which settings, including ones that switch protections off.",
		refs("AC-3", "AC-6", "CM-5"), func(f facts) verdict {
			return manyFiles(f, []string{"/boot/loader.conf", "/boot/loader.conf.local", "/boot/device.hints"}, 0o755,
				"For each: chown root:wheel <file> && chmod 644 <file>.",
				notChecked("None of /boot/loader.conf, /boot/loader.conf.local and /boot/device.hints was found."))
		}},
	{"bsd-file-etc-world-writable", "files", "No file under /etc or /usr/local/etc can be written by everyone",
		"Those directories hold the machine's configuration, so a file there that anyone can write is a setting anyone can change.",
		refs("AC-3", "AC-6", "CM-5"), checkBSDEtcWritable},
	{"bsd-file-tmp-sticky", "files", "In the temporary directories, only a file's owner can delete it",
		"Without the sticky bit on a directory everyone can write, any user can remove or replace another's files there.",
		refs("AC-3", "AC-6"), checkSticky},

	// How the kernel protects itself and its processes.
	bsdSettings("bsd-kern-securelevel", "kernel", "The kernel runs at a security level that holds even root back",
		"Below level 1, whoever becomes root can clear the flags that protect system files, load a kernel module and write to disks directly.",
		" The level can only be raised while the system runs, and at 1 and above an upgrade of the system has to be done in single-user mode.",
		"Put `kern_securelevel_enable=\"YES\"` and `kern_securelevel=\"1\"` in /etc/rc.conf and restart; security(7) says what each level stops.",
		[]bsdSetting{{"kern.securelevel", "1 or more", func(n int) bool { return n >= 1 }, false}}, "AC-6", "CM-5", "SI-7"),
	bsdSettings("bsd-kern-see-other-uids", "kernel", "Users cannot see other users' processes",
		"A process list shows what everyone else runs and with which arguments, which sometimes include a password.",
		"", "", []bsdSetting{{"security.bsd.see_other_uids", "0", isZero, false}}, "AC-6", "SC-4"),
	bsdSettings("bsd-kern-see-other-gids", "kernel", "Users cannot see the processes of groups they are not in",
		"A process list shows what everyone else runs and with which arguments, which sometimes include a password.",
		"", "", []bsdSetting{{"security.bsd.see_other_gids", "0", isZero, false}}, "AC-6", "SC-4"),
	bsdSettings("bsd-kern-read-msgbuf", "kernel", "Only root can read the kernel's log",
		"The kernel's messages give away details of hardware, drivers and addresses that help an attack on it.",
		"", "", []bsdSetting{{"security.bsd.unprivileged_read_msgbuf", "0", isZero, false}}, "SI-11", "AC-6"),
	bsdSettings("bsd-kern-proc-debug", "kernel", "Ordinary users cannot attach a debugger to a process",
		"Otherwise one program taken over can read the memory, and the secrets, of every other run by the same user.",
		"", "", []bsdSetting{{"security.bsd.unprivileged_proc_debug", "0", isZero, false}}, "AC-6", "SC-39"),
	bsdSettings("bsd-kern-random-pid", "kernel", "New processes get process ids that cannot be predicted",
		"A process id that can be guessed in advance is what several attacks on temporary files and signals start from.",
		"", "", []bsdSetting{{"kern.randompid", "1", func(n int) bool { return n != 0 }, false}}, "SI-16"),
	bsdSettings("bsd-kern-hardlinks", "kernel", "A user cannot hard-link to a file that belongs to someone else",
		"Such links keep a vulnerable privileged file alive after it is replaced, and are a classic trick in shared directories.",
		"", "", []bsdSetting{{"security.bsd.hardlink_check_uid", "1", isOne, false}, {"security.bsd.hardlink_check_gid", "1", isOne, false}}, "AC-6"),
	bsdSettings("bsd-kern-aslr", "kernel", "Programs are loaded at random addresses",
		"An attack that needs to know where code or data sits in memory fails when that changes on every start.",
		"", "", []bsdSetting{{"kern.elf64.aslr.enable", "1", isOne, false}}, "SI-16"),

	// What the kernel does with network traffic.
	bsdSettings("bsd-net-ip-forward", "network", "The machine does not route packets between its networks",
		"A machine that forwards is a way from one network into another that no firewall rule was written for.",
		" A router, a VPN endpoint or a host of jails has to forward: on one of those this finding is expected.",
		"Put `gateway_enable=\"NO\"` and `ipv6_gateway_enable=\"NO\"` in /etc/rc.conf, and set both to 0 now with sysctl.",
		[]bsdSetting{{"net.inet.ip.forwarding", "0", isZero, false}, {"net.inet6.ip6.forwarding", "0", isZero, true}}, "CM-7", "SC-7"),
	bsdSettings("bsd-net-send-redirects", "network", "The machine does not send ICMP redirects",
		"Only a router has reason to tell others to use a different route; from anything else it is a way to steer their traffic.",
		"", "", []bsdSetting{{"net.inet.ip.redirect", "0", isZero, false}, {"net.inet6.ip6.redirect", "0", isZero, true}}, "CM-7", "SC-7"),
	bsdSettings("bsd-net-accept-redirects", "network", "The machine ignores ICMP redirects",
		"A forged redirect makes the machine send its traffic through whoever sent it.",
		"", "", []bsdSetting{{"net.inet.icmp.drop_redirect", "1", isOne, false}, {"net.inet6.icmp6.rediraccept", "0", isZero, true}}, "CM-7", "SC-7"),
	bsdSettings("bsd-net-source-route", "network", "The machine neither accepts nor forwards packets that choose their own route",
		"Source routing lets a sender pick a path that goes around the filters in between.",
		"", "", []bsdSetting{{"net.inet.ip.sourceroute", "0", isZero, false}, {"net.inet.ip.accept_sourceroute", "0", isZero, false}}, "CM-7", "SC-7"),
	bsdSettings("bsd-net-syncookies", "network", "The machine keeps answering when flooded with connection requests",
		"SYN cookies let it go on accepting connections once the queue of half-open ones is full.",
		"", "", []bsdSetting{{"net.inet.tcp.syncookies", "1", isOne, false}}, "SC-5"),
	bsdSettings("bsd-net-broadcast-ping", "network", "The machine does not answer pings sent to a whole network",
		"Answering them lets it be used to multiply traffic aimed at someone else.",
		"", "", []bsdSetting{{"net.inet.icmp.bmcastecho", "0", isZero, false}}, "SC-5"),

	// Services and the rest of the system.
	{"bsd-fw-incoming", "system", "A packet filter is switched on and holds rules",
		"Without one, every service that listens is reachable by everything that can reach the machine.",
		refs("SC-7", "CM-7"), checkBSDFirewall},
	{"bsd-svc-cleartext-ports", "system", "Nothing listens on the telnet, FTP, rsh or TFTP ports",
		"Those services send passwords and data unencrypted, or ask for none at all.",
		refs("CM-7", "SC-8", "IA-5"), checkBSDCleartextPorts},
	{"bsd-time-sync", "system", "The clock is kept in step with a time source",
		"Logs from machines whose clocks disagree cannot be put in order, and certificates and tickets fail on a clock that is off.",
		refs("SC-45", "AU-8"), checkBSDTimeSync},
	{"bsd-periodic-security", "system", "The nightly security run is switched on and has something to start it",
		"It is what reports new setuid programs, accounts without passwords, failed sign-ins and refused packets to root every morning.",
		refs("SI-4", "AU-6", "CM-6"), checkBSDPeriodic},
	{"bsd-pkg-audit", "system", "Installed packages are compared with the list of known vulnerabilities every night",
		"A package with a published hole is otherwise found only when someone thinks to run `pkg audit`.",
		refs("RA-5", "SI-2"), checkBSDPkgAudit},
	{"bsd-mnt-tmp", "system", "/tmp cannot hold privileged programs or anything that runs",
		"Everyone can write there, so it is where an attacker's first file lands; these options keep that file from being run or from carrying privileges.",
		refs("CM-7", "AC-6"), checkBSDTmpMount},
	{"bsd-console-password", "system", "Single-user mode asks for root's password",
		"With the console marked secure, whoever can reach it and restart the machine gets a root shell without being asked anything.",
		refs("AC-3", "IA-2"), checkBSDConsole},
	{"bsd-syslogd-remote", "system", "The log daemon takes no messages from other machines",
		"A log daemon that listens to the network lets anyone fill the logs, or the disk, with messages of their own.",
		refs("CM-7", "AU-9"), checkBSDSyslogd},
	{"bsd-audit-daemon", "system", "The audit daemon is running",
		"It keeps the record of who did what that an investigation starts from.",
		refs("AU-12"), checkBSDAudit},
}

func isZero(n int) bool { return n == 0 }
func isOne(n int) bool  { return n == 1 }

// ---- SSH ----

// On FreeBSD the server also takes a password through PAM when it is set to
// ask questions at the keyboard, which is how it ships. So passwords are off
// only when both ways are.
func checkBSDPasswordAuth(f facts) verdict {
	set, v := sshServer(f)
	if v != nil {
		return *v
	}
	password, keyboard, pam := set["passwordauthentication"], set["kbdinteractiveauthentication"], set["usepam"]
	if password == "" || keyboard == "" || pam == "" {
		return notChecked("The SSH server did not report its passwordauthentication, kbdinteractiveauthentication and usepam settings.")
	}
	found := "The server reports `passwordauthentication " + password + "`, `kbdinteractiveauthentication " + keyboard + "` and `usepam " + pam + "`."
	switch {
	case password != "no":
		return failed(found, sshFix("PasswordAuthentication no"))
	case keyboard != "no" && pam != "no":
		return failed(found+" With the last two on, the server asks for the account's password through PAM.", sshFix("KbdInteractiveAuthentication no"))
	}
	return sshMatchGuard(f, passed(found))
}

// ---- Accounts ----

// bsdAccount is one line of the password file: a name, a user id and what
// kind of thing the password field holds ("empty", "locked", "plain" or
// "scheme-" and the method's name).
type bsdAccount struct {
	name string
	uid  int
	kind string
}

func bsdAccounts(f facts) ([]bsdAccount, *verdict) {
	lines, ok := f.lines("master.accounts")
	if !ok || len(lines) == 0 {
		v := notChecked(f.trouble("master.accounts", "the password file /etc/master.passwd"))
		return nil, &v
	}
	var list []bsdAccount
	for _, l := range lines {
		w := strings.Split(l, ":")
		if len(w) != 3 || w[0] == "" || w[2] == "" {
			v := notChecked("A line of /etc/master.passwd could not be read.")
			return nil, &v
		}
		uid, err := strconv.Atoi(w[1])
		if err != nil {
			v := notChecked("The account " + w[0] + " in /etc/master.passwd has a user id that is not a number.")
			return nil, &v
		}
		list = append(list, bsdAccount{w[0], uid, w[2]})
	}
	return list, nil
}

func checkBSDEmptyPasswords(f facts) verdict {
	list, v := bsdAccounts(f)
	if v != nil {
		return *v
	}
	var names []string
	for _, a := range list {
		if a.kind == "empty" {
			names = append(names, a.name)
		}
	}
	if len(names) > 0 {
		return failed("These accounts have an empty password: "+strings.Join(names, ", ")+".",
			"Give each a password (`passwd <name>`), or take the password away from one that signs in with a key only (`pw usermod <name> -h -`).")
	}
	return passed(fmt.Sprintf("None of the %d accounts in /etc/master.passwd has an empty password.", len(list)))
}

func checkBSDExtraRoot(f facts) verdict {
	list, v := bsdAccounts(f)
	if v != nil {
		return *v
	}
	var open, shut []string
	for _, a := range list {
		switch {
		case a.uid != 0 || a.name == "root":
		case a.kind == "locked":
			shut = append(shut, a.name)
		default:
			open = append(open, a.name)
		}
	}
	if len(open) > 0 {
		return failed("These accounts also have user id 0, and a password or an empty one: "+strings.Join(open, ", ")+".",
			"Take the password away from each (`pw usermod <name> -h -`) or remove the account, and grant what it was for through sudo or doas.")
	}
	if len(shut) > 0 {
		return passed("Besides root, user id 0 belongs to " + strings.Join(shut, ", ") + ", which has no password that could be typed.")
	}
	return passed(fmt.Sprintf("Of %d accounts, only root has user id 0.", len(list)))
}

func checkBSDPasswdHashes(f facts) verdict {
	list, v := accounts(f)
	if v != nil {
		return *v
	}
	var bad []string
	for _, a := range list {
		if a[1] != "*" {
			bad = append(bad, a[0])
		}
	}
	if len(bad) > 0 {
		return failed("These accounts have something other than `*` as their password in /etc/passwd: "+strings.Join(bad, ", ")+".",
			"Make the file again from the protected one: `pwd_mkdb -p /etc/master.passwd`.")
	}
	return passed(fmt.Sprintf("All %d accounts keep their password outside /etc/passwd.", len(list)))
}

func checkBSDHashStrength(f facts) verdict {
	list, v := bsdAccounts(f)
	if v != nil {
		return *v
	}
	var weak, unknown []string
	hashed := 0
	for _, a := range list {
		method, is := strings.CutPrefix(a.kind, "scheme-")
		switch {
		case a.kind == "plain":
			weak = append(weak, a.name+" (DES)")
		case !is:
			continue
		case method == "1":
			weak = append(weak, a.name+" (MD5)")
		case method == "3":
			weak = append(weak, a.name+" (NT)")
		case method == "5", method == "6", strings.HasPrefix(method, "2"):
		default:
			unknown = append(unknown, a.name+" ($"+method+"$)")
		}
		hashed++
	}
	switch {
	case len(weak) > 0:
		return failed("These accounts have a password hashed with a method that is quick to guess at: "+strings.Join(weak, ", ")+".",
			"Set `:passwd_format=sha512:` for the login class in /etc/login.conf, run `cap_mkdb /etc/login.conf`, then have each of them set a new password.")
	case len(unknown) > 0:
		return notChecked("These accounts have a password hashed with a method patchbreech does not know: " + strings.Join(unknown, ", ") + ".")
	case hashed == 0:
		return notApplicable("No account here has a stored password: every password field is locked or empty.")
	}
	return passed(fmt.Sprintf("All %d stored password(s) are hashed with SHA-512, SHA-256 or Blowfish.", hashed))
}

// ---- Files ----

func checkBSDEtcWritable(f facts) verdict {
	list, ok := f.lines("etc.worldwritable")
	if !ok {
		return notChecked(f.trouble("etc.worldwritable", "the files under /etc and /usr/local/etc"))
	}
	if len(list) > 0 {
		shown := list
		if len(shown) > 8 {
			shown = shown[:8]
		}
		return failed(fmt.Sprintf("%d file(s) can be written by everyone: %s.", len(list), strings.Join(shown, ", ")), "For each: chmod o-w <file>.")
	}
	return passed("No file under /etc or /usr/local/etc can be written by everyone.")
}

// ---- Kernel settings ----

// bsdSetting is one kernel setting a check reads. optional marks one that a
// kernel may be built without, such as IPv6's.
type bsdSetting struct {
	key, want string
	good      func(int) bool
	optional  bool
}

// bsdSettings makes a check that passes when every one of some kernel
// settings is as wanted. note is added to a failure; fix replaces the usual
// advice.
func bsdSettings(id, group, title, why, note, fix string, settings []bsdSetting, ids ...string) complianceCheck {
	return complianceCheck{id, group, title, why, refs(ids...), func(f facts) verdict {
		var said, wrong, lines []string
		for _, s := range settings {
			name := "sysctl." + s.key
			x, has := f.m[name]
			if has && x.status != 0 && strings.Contains(x.out, "unknown oid") {
				if s.optional {
					continue
				}
				return notChecked("This kernel has no " + s.key + " setting, and whether something else does its work was not determined.")
			}
			out, ok := f.ok(name)
			n, err := strconv.Atoi(strings.TrimSpace(out))
			if !ok || err != nil {
				return notChecked(f.trouble(name, "the kernel setting "+s.key))
			}
			said = append(said, fmt.Sprintf("%s is %d", s.key, n))
			if !s.good(n) {
				wrong = append(wrong, s.key)
				lines = append(lines, s.key+"="+s.want)
			}
		}
		found := strings.Join(said, " and ") + "."
		if len(wrong) > 0 {
			if fix == "" {
				fix = "Put `" + strings.Join(lines, "` and `") + "` in /etc/sysctl.conf, and set it now with `sysctl " + strings.Join(lines, " ") + "`."
			}
			return failed(found+note, fix)
		}
		return passed(found)
	}}
}

// bsdSeesAll says whether the facts were read by someone who is shown every
// process and socket: root, or anyone where users may see each other's.
func bsdSeesAll(f facts) bool {
	out, ok := f.ok("sysctl.security.bsd.see_other_uids")
	return f.root() || ok && strings.TrimSpace(out) == "1"
}

const bsdHidden = " This system hides other users' processes and sockets, and patchbreech was not running as root here, so not all of them were seen."

// ---- The rest of the system ----

func checkBSDFirewall(f facts) verdict {
	loaded := func(module string) (bool, bool) {
		x, has := f.m["fw.module."+module]
		return has && x.status == 0, has && (x.status == 0 || x.status == 1)
	}
	var read, unread []string
	for _, module := range []string{"pf", "ipfw", "ipfilter"} {
		in, known := loaded(module)
		switch {
		case !known:
			unread = append(unread, f.trouble("fw.module."+module, "whether "+module+" is in the kernel (kldstat)"))
		case !in:
			read = append(read, module+" is not in the kernel")
		case module == "pf":
			info, ok1 := f.ok("fw.pf.info")
			rules, ok2 := f.lines("fw.pf.rules")
			switch {
			case !ok1:
				unread = append(unread, f.trouble("fw.pf.info", "pf's state (pfctl -s info)"))
			case !ok2:
				unread = append(unread, f.trouble("fw.pf.rules", "pf's rules (pfctl -s rules)"))
			case !strings.HasPrefix(strings.TrimSpace(info), "Status: Enabled"):
				read = append(read, "pf is in the kernel but not enabled")
			case len(rules) == 0:
				read = append(read, "pf is enabled but holds no rule")
			default:
				return passed(fmt.Sprintf("pf is enabled and holds %d rule(s).", len(rules)))
			}
		case module == "ipfw":
			on, ok1 := f.ok("fw.ipfw.enable")
			rules, ok2 := f.lines("fw.ipfw.rules")
			switch {
			case !ok1:
				unread = append(unread, f.trouble("fw.ipfw.enable", "whether ipfw is enabled"))
			case !ok2:
				unread = append(unread, f.trouble("fw.ipfw.rules", "ipfw's rules (ipfw list)"))
			case strings.TrimSpace(on) != "1":
				read = append(read, "ipfw is in the kernel but not enabled (net.inet.ip.fw.enable is "+strings.TrimSpace(on)+")")
			default:
				// A rule that lets everything through, ahead of any that
				// refuses, makes the rest of the list decoration.
				open, refusing := "", 0
				for _, r := range rules {
					number, rest, _ := strings.Cut(r, " ")
					rest = strings.Join(strings.Fields(rest), " ")
					if open == "" && refusing == 0 && (rest == "allow ip from any to any" || rest == "allow all from any to any") {
						open = number
					}
					if w := strings.Fields(rest); len(w) > 0 && (w[0] == "deny" || w[0] == "reject" || w[0] == "unreach" || w[0] == "reset") {
						refusing++
					}
				}
				switch {
				case open != "":
					read = append(read, "ipfw is enabled, but its rule "+open+" allows everything before any rule refuses anything")
				case refusing == 0:
					read = append(read, "ipfw is enabled but none of its rules refuses anything")
				default:
					return passed(fmt.Sprintf("ipfw is enabled and holds %d rule(s), %d of which refuse traffic.", len(rules), refusing))
				}
			}
		default:
			unread = append(unread, "IPFilter is in the kernel, and patchbreech does not read its rules.")
		}
	}
	if len(unread) > 0 {
		return notChecked(strings.Join(unread, " "))
	}
	return failed("Nothing filters traffic: "+strings.Join(read, "; ")+".",
		"Write a rule set that blocks incoming traffic the machine does not serve (/etc/pf.conf), put `pf_enable=\"YES\"` in /etc/rc.conf and start it with `service pf start`. Allow SSH first if that is how you reach it.")
}

// bsdPorts reads the local port of each line of `netstat -an` that the
// filter accepts. The local end is the fourth column, an address and a port
// joined by a dot.
func bsdPorts(lines []string, proto string, listening bool) map[int]bool {
	ports := map[int]bool{}
	for _, l := range lines {
		w := strings.Fields(l)
		if len(w) < 5 || !strings.HasPrefix(w[0], proto) || listening && w[len(w)-1] != "LISTEN" {
			continue
		}
		if i := strings.LastIndex(w[3], "."); i >= 0 {
			if n, err := strconv.Atoi(w[3][i+1:]); err == nil {
				ports[n] = true
			}
		}
	}
	return ports
}

func checkBSDCleartextPorts(f facts) verdict {
	tcp, ok := f.lines("listen.tcp")
	if !ok {
		return notChecked(f.trouble("listen.tcp", "the listening sockets (netstat -an -p tcp)"))
	}
	udp, ok := f.lines("listen.udp")
	if !ok {
		return notChecked(f.trouble("listen.udp", "the UDP sockets (netstat -an -p udp)"))
	}
	t, u := bsdPorts(tcp, "tcp", true), bsdPorts(udp, "udp", false)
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
			"Find it with `sockstat -l`, then stop and remove that service (an entry in /etc/inetd.conf, usually); use SSH and SFTP in its place.")
	}
	if !bsdSeesAll(f) {
		return notChecked("None of the sockets patchbreech was shown is one of them." + bsdHidden)
	}
	return passed(fmt.Sprintf("None of the %d TCP and %d UDP ports in use is one of them.", len(t), len(u)))
}

func checkBSDTimeSync(f facts) verdict {
	x, has := f.m["time.ntptime"]
	if has {
		for _, line := range strings.Split(x.out, "\n") {
			rest, is := strings.CutPrefix(strings.TrimSpace(line), "ntp_gettime() returns code ")
			if w := strings.Fields(rest); is && len(w) > 0 {
				// The kernel answers 5 when its clock is not synchronised
				// and 0 to 4 when it is.
				if n, err := strconv.Atoi(w[0]); err == nil && n == 5 {
					return failed("The kernel reports its clock as not synchronised (ntp_gettime returns 5).",
						"Put `ntpd_enable=\"YES\"` and `ntpd_sync_on_start=\"YES\"` in /etc/rc.conf and `service ntpd start`. After a start it takes some minutes before the kernel reports the clock as synchronised.")
				} else if err == nil && n >= 0 && n <= 4 {
					return passed(fmt.Sprintf("The kernel reports its clock as synchronised (ntp_gettime returns %d).", n))
				}
			}
		}
	}
	return notChecked(f.trouble("time.ntptime", "whether the kernel's clock is synchronised (ntptime)"))
}

// bsdPeriodic reads periodic's configuration as periodic itself comes to it.
func bsdPeriodic(f facts) (map[string]string, *verdict) {
	out, ok := f.ok("periodic.conf")
	if !ok {
		v := notChecked(f.trouble("periodic.conf", "periodic's configuration (/etc/defaults/periodic.conf and what overrides it)"))
		return nil, &v
	}
	m := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if key, value, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			m[key] = value
		}
	}
	return m, nil
}

// bsdNightly says what keeps the nightly security run from happening, or
// nothing when it happens.
func bsdNightly(f facts) (missing []string, v *verdict) {
	m, v := bsdPeriodic(f)
	if v != nil {
		return nil, v
	}
	if !strings.EqualFold(m["daily_status_security_enable"], "YES") {
		missing = append(missing, "daily_status_security_enable is `"+m["daily_status_security_enable"]+"` where it has to be YES")
	}
	x, has := f.m["periodic.crontab"]
	switch {
	case has && x.status == 0 && strings.TrimSpace(x.out) != "":
	case has && x.status == 1 && f.root():
		missing = append(missing, "neither /etc/crontab, a file in /etc/cron.d nor root's own crontab has a line that runs `periodic daily`")
	case has && x.status == 1:
		n := notChecked("No line that runs `periodic daily` is in /etc/crontab or /etc/cron.d, and root's own crontab could not be read. patchbreech was not running as root here, which this needs.")
		return nil, &n
	default:
		n := notChecked(f.trouble("periodic.crontab", "the system's cron tables"))
		return nil, &n
	}
	x, has = f.m["cron.running"]
	switch {
	case has && x.status == 0:
	case has && x.status == 1 && bsdSeesAll(f):
		missing = append(missing, "cron is not running")
	case has && x.status == 1:
		n := notChecked("No cron process was seen." + bsdHidden)
		return nil, &n
	default:
		n := notChecked(f.trouble("cron.running", "whether cron is running"))
		return nil, &n
	}
	return missing, nil
}

const bsdNightlyFix = "Put `daily_status_security_enable=\"YES\"` in /etc/periodic.conf, keep the `periodic daily` line in /etc/crontab, and `sysrc cron_enable=YES && service cron start`."

func checkBSDPeriodic(f facts) verdict {
	missing, v := bsdNightly(f)
	if v != nil {
		return *v
	}
	if len(missing) > 0 {
		return failed("Not in place: "+strings.Join(missing, "; ")+".", bsdNightlyFix)
	}
	return passed("daily_status_security_enable is YES, a cron table runs `periodic daily`, and cron is running.")
}

func checkBSDPkgAudit(f facts) verdict {
	const script = "/usr/local/etc/periodic/security/410.pkg-audit"
	s, known := f.stats("pkgaudit.script")[script]
	switch {
	case !known:
		return notChecked(f.trouble("pkgaudit.script", "pkg's nightly audit script"))
	case s.err != "":
		return notChecked(f.unreadable(script, s.err))
	case s.absent:
		return notApplicable("pkg is not installed here (there is no " + script + "), so there are no packages to compare.")
	}
	m, v := bsdPeriodic(f)
	if v != nil {
		return *v
	}
	missing, v := bsdNightly(f)
	if v != nil {
		return *v
	}
	if len(missing) > 0 {
		missing = []string{"the nightly security run that starts it (see bsd-periodic-security)"}
	}
	if s.mode&0o111 == 0 {
		missing = append(missing, script+" is not executable, so periodic skips it")
	}
	// The script itself takes an unset switch as YES and an unset period as daily.
	if on := m["security_status_pkgaudit_enable"]; on != "unset" && !strings.EqualFold(on, "YES") {
		missing = append(missing, "security_status_pkgaudit_enable is `"+on+"`")
	}
	if period := strings.ToLower(m["security_status_pkgaudit_period"]); period != "unset" && period != "daily" {
		missing = append(missing, "security_status_pkgaudit_period is `"+period+"` where daily was expected")
	}
	fix := "Put `security_status_pkgaudit_enable=\"YES\"` in /etc/periodic.conf and see that the nightly security run happens; `pkg audit -F` fetches the list and compares now."
	if len(missing) > 0 {
		return failed("Not in place: "+strings.Join(missing, "; ")+".", fix)
	}
	out, ok := f.ok("pkgaudit.age")
	days, err := strconv.Atoi(strings.TrimSpace(out))
	switch {
	case !ok && strings.Contains(f.m["pkgaudit.age"].out, "No such file or directory"):
		return failed("The audit is switched on, but the list of vulnerabilities (/var/db/pkg/vuln.xml) has never been fetched.", fix)
	case !ok || err != nil:
		return notChecked(f.trouble("pkgaudit.age", "the age of the list of vulnerabilities (/var/db/pkg/vuln.xml)"))
	case days > 7:
		return failed(fmt.Sprintf("The audit is switched on, but the list of vulnerabilities it compares with is %d days old, where the nightly run fetches a new one every two days.", days), fix)
	}
	return passed(fmt.Sprintf("pkg's audit is part of the nightly security run, and the list of vulnerabilities it compares with is %d day(s) old.", days))
}

func checkBSDTmpMount(f facts) verdict {
	mounts, ok := f.ok("mounts")
	if !ok {
		return notChecked(f.trouble("mounts", "the mounted filesystems (mount -p)"))
	}
	m, found := mountFor(mounts, "/tmp")
	if !found {
		return notChecked("The list of mounted filesystems has none that holds /tmp.")
	}
	var lacking []string
	for _, o := range []string{"nosuid", "noexec"} {
		if !m.options[o] {
			lacking = append(lacking, o)
		}
	}
	where := "/tmp is its own filesystem, mounted with " + m.raw
	if m.point != "/tmp" {
		where = "/tmp is not a filesystem of its own: it is part of the one mounted at " + m.point + " with " + m.raw
	}
	if len(lacking) > 0 {
		return failed(where+". Missing: "+strings.Join(lacking, ", ")+".",
			"Give /tmp a filesystem of its own mounted with nosuid,noexec: a tmpfs line in /etc/fstab (`tmpfs /tmp tmpfs rw,nosuid,noexec,mode=1777 0 0`) is usual.")
	}
	return passed(where + ".")
}

func checkBSDConsole(f facts) verdict {
	lines, ok := f.lines("ttys.console")
	if !ok || len(lines) != 1 {
		if x, has := f.m["ttys.console"]; has && x.status == 1 && strings.TrimSpace(x.out) == "" {
			return notChecked("/etc/ttys has no line for the console.")
		}
		return notChecked(f.trouble("ttys.console", "the console's line in /etc/ttys"))
	}
	flags := strings.Fields(lines[0])
	secure := false
	for _, w := range flags[1:] {
		if strings.HasPrefix(w, "#") {
			break
		}
		if w == "insecure" {
			return passed("The console's line in /etc/ttys is marked insecure, so init asks for root's password before a single-user shell.")
		}
		secure = secure || w == "secure"
	}
	if !secure {
		return passed("The console's line in /etc/ttys is not marked secure, so init asks for root's password before a single-user shell.")
	}
	return failed("The console's line in /etc/ttys is marked secure: `"+strings.Join(flags, " ")+"`.",
		"Change `secure` to `insecure` on the console line of /etc/ttys. Root then needs a password that is known, or single-user mode cannot be entered at all.")
}

func checkBSDSyslogd(f facts) verdict {
	x, has := f.m["syslogd.args"]
	if !has || x.status != 0 {
		return notChecked(f.trouble("syslogd.args", "the running log daemon (ps)"))
	}
	for _, line := range strings.Split(x.out, "\n") {
		w := strings.Fields(line)
		// The daemon's helpers show a title, "syslogd: ...", and not a command.
		if len(w) == 0 || w[0] != "syslogd" && !strings.HasSuffix(w[0], "/syslogd") {
			continue
		}
		found := "syslogd runs as `" + strings.Join(w, " ") + "`."
		for _, a := range w[1:] {
			if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.Contains(a, "s") && strings.Trim(a[1:], "s468AcCdFHknNuvT") == "" {
				return passed(found)
			}
		}
		return failed(found+" Without -s it logs what other machines send it.", "Put `syslogd_flags=\"-s\"` in /etc/rc.conf (`-ss` when it sends nothing to another machine either) and `service syslogd restart`.")
	}
	if !bsdSeesAll(f) {
		return notChecked("No syslogd process was seen." + bsdHidden)
	}
	return notApplicable("syslogd is not running on this machine.")
}

func checkBSDAudit(f facts) verdict {
	x, has := f.m["auditd.running"]
	switch {
	case has && x.status == 0:
		return passed("The audit daemon is running (process " + strings.Join(strings.Fields(x.out), ", ") + ").")
	case has && x.status == 1 && bsdSeesAll(f):
		return failed("No audit daemon (auditd) is running.", "Put `auditd_enable=\"YES\"` in /etc/rc.conf and `service auditd start`; /etc/security/audit_control says what is recorded.")
	case has && x.status == 1:
		return notChecked("No auditd process was seen." + bsdHidden)
	}
	return notChecked(f.trouble("auditd.running", "whether the audit daemon is running"))
}
