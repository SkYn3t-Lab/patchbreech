// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

// Package services installs a part of patchbreech as a service of the
// machine it is on, and runs it as one on Windows.
package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
	"github.com/SkYn3t-Lab/patchbreech/internal/window"
)

// Installing a part of patchbreech as a service of the machine it is on.
//
//	patchbreech install agent --portal https://portal.example --enroll-file token
//	patchbreech install gateway --listen :8481
//	patchbreech install portal --database-file /etc/patchbreech/database
//	patchbreech uninstall agent
//
// What follows the part is what that part is started with, exactly as it
// would be typed after "patchbreech agent". The program is copied to the
// place programs live on this system, the machine's own service manager is
// given a service that starts it with the machine and starts it again if it
// stops, and the service is started. An agent that has no identity yet is
// enrolled first, in the foreground, so that a token that is refused is
// refused in front of whoever is installing and not in a log.
//
// One command does it, the same on every system, so that it can be put in
// whatever an organization installs with: a line of a script, a start-up
// task, a configuration tool, an image.

// manager is a way a machine keeps a service running.
type manager struct {
	// Name is what the way is called, for a person.
	Name string
	// File is where the service's definition is written.
	File func(part string) string
	// Text makes the definition.
	Text func(part, bin string, args []string) string
	// Mode is the definition's permissions: a script has to be executable.
	Mode os.FileMode
	// Start has the manager take the definition up and start the service
	// now and with the machine; Stop stops it and takes it out.
	Start, Stop func(part string) [][]string
	// Keep is for a system whose upgrade writes over everything it is not
	// told to keep: the file that says what, and what stands in it.
	Keep func(part string, args []string) (file, text string)
}

// runitStart links a runit service in and waits until runsv has it, or
// restarts it when it was linked in already; $0 is its name.
const runitStart = `if [ -L "/var/service/$0" ]; then sv restart "$0"; exit; fi
ln -sfn "/etc/sv/$0" "/var/service/$0" || exit
for i in 1 2 3 4 5 6 7 8 9 10; do sv status "$0" >/dev/null 2>&1 && exit 0; sleep 1; done
sv status "$0"`

// Managers are the ways known, by name.
var Managers = map[string]manager{
	"launchd": launchdManager,
	"systemd": {
		Name: "systemd",
		File: func(part string) string { return "/etc/systemd/system/" + serviceName(part) + ".service" },
		Text: systemdUnit, Mode: 0o644,
		Start: func(part string) [][]string {
			return [][]string{{"systemctl", "daemon-reload"}, {"systemctl", "enable", serviceName(part)}, {"systemctl", "restart", serviceName(part)}}
		},
		Stop: func(part string) [][]string {
			return [][]string{{"systemctl", "disable", "--now", serviceName(part)}}
		},
	},
	"openrc": {
		Name: "OpenRC",
		File: func(part string) string { return "/etc/init.d/" + serviceName(part) },
		Text: openrcScript, Mode: 0o755,
		Start: func(part string) [][]string {
			return [][]string{{"rc-update", "add", serviceName(part), "default"}, {"rc-service", serviceName(part), "restart"}}
		},
		Stop: func(part string) [][]string {
			return [][]string{{"rc-service", serviceName(part), "stop"}, {"rc-update", "del", serviceName(part), "default"}}
		},
	},
	"procd": {
		Name: "procd",
		File: func(part string) string { return "/etc/init.d/" + serviceName(part) },
		Text: procdScript, Mode: 0o755,
		Start: func(part string) [][]string {
			return [][]string{{"/etc/init.d/" + serviceName(part), "enable"}, {"/etc/init.d/" + serviceName(part), "restart"}}
		},
		Stop: func(part string) [][]string {
			return [][]string{{"/etc/init.d/" + serviceName(part), "stop"}, {"/etc/init.d/" + serviceName(part), "disable"}}
		},
		Keep: procdKeep,
	},
	"rc.d": {
		Name: "rc.d",
		File: func(part string) string { return "/usr/local/etc/rc.d/" + rcdName(part) },
		Text: rcdScript, Mode: 0o755,
		Start: func(part string) [][]string {
			return [][]string{{"sysrc", rcdName(part) + "_enable=YES"}, {"service", rcdName(part), "restart"}}
		},
		Stop: func(part string) [][]string {
			return [][]string{{"service", rcdName(part), "stop"}, {"sysrc", "-x", rcdName(part) + "_enable"}}
		},
	},
	"rc.d-openbsd": {
		Name: "rc.d",
		File: func(part string) string { return "/etc/rc.d/" + rcdName(part) },
		Text: openbsdScript, Mode: 0o755,
		Start: func(part string) [][]string {
			return [][]string{{"rcctl", "enable", rcdName(part)}, {"rcctl", "restart", rcdName(part)}}
		},
		Stop: func(part string) [][]string {
			return [][]string{{"rcctl", "stop", rcdName(part)}, {"rcctl", "disable", rcdName(part)}}
		},
	},
	"rc.d-netbsd": {
		Name: "rc.d",
		File: func(part string) string { return "/etc/rc.d/" + rcdName(part) },
		Text: netbsdScript, Mode: 0o755,
		Start: func(part string) [][]string {
			return [][]string{rcConfAdd(rcdName(part) + "=YES"), {"/etc/rc.d/" + rcdName(part), "restart"}}
		},
		Stop: func(part string) [][]string {
			return [][]string{{"/etc/rc.d/" + rcdName(part), "stop"}, rcConfDrop(rcdName(part))}
		},
	},
	// DragonFly BSD has FreeBSD's daemon(8) and rc.subr and no sysrc.
	"rc.d-dragonfly": {
		Name: "rc.d",
		File: func(part string) string { return "/usr/local/etc/rc.d/" + rcdName(part) },
		Text: rcdScript, Mode: 0o755,
		Start: func(part string) [][]string {
			return [][]string{rcConfAdd(rcdName(part) + `_enable="YES"`), {"service", rcdName(part), "restart"}}
		},
		Stop: func(part string) [][]string {
			return [][]string{{"service", rcdName(part), "stop"}, rcConfDrop(rcdName(part) + "_enable")}
		},
	},
	// illumos and Solaris: a manifest under /var/svc/manifest/site, which
	// svccfg imports and svcadm starts (smf(7)).
	"smf": {
		Name: "SMF",
		File: func(part string) string { return "/var/svc/manifest/site/" + serviceName(part) + ".xml" },
		Text: smfManifest, Mode: 0o444,
		Start: func(part string) [][]string {
			name := "site/" + serviceName(part)
			return [][]string{
				{"svccfg", "import", "/var/svc/manifest/site/" + serviceName(part) + ".xml"},
				{"svcadm", "enable", "-s", name},
				{"svcadm", "restart", name},
			}
		},
		Stop: func(part string) [][]string {
			name := "site/" + serviceName(part)
			return [][]string{{"svcadm", "disable", "-s", name}, {"svccfg", "delete", "-f", name}}
		},
	},
	"runit": {
		Name: "runit",
		File: func(part string) string { return "/etc/sv/" + serviceName(part) + "/run" },
		Text: runitScript, Mode: 0o755,
		// runsvdir takes up to five seconds to notice a new link, and sv
		// can say nothing of a service before it has. It then starts the
		// service by itself, so a new one is only waited for: restarting it
		// would end its first run, a refresh of the package lists with it. One
		// that was there already is restarted, which puts a new program to work.
		Start: func(part string) [][]string {
			return [][]string{{"sh", "-c", runitStart, serviceName(part)}}
		},
		Stop: func(part string) [][]string {
			return [][]string{{"sv", "down", serviceName(part)}, {"rm", "-f", "/var/service/" + serviceName(part)}}
		},
	},
	// Slackware starts what is its administrator's own from rc.local.
	"rc.local": {
		Name: "rc.local",
		File: func(part string) string { return "/etc/rc.d/rc." + rcdName(part) },
		Text: slackwareScript, Mode: 0o755,
		Start: func(part string) [][]string {
			file := "/etc/rc.d/rc." + rcdName(part)
			return [][]string{
				{"sh", "-c", `grep -qxF "$0 start" /etc/rc.d/rc.local 2>/dev/null || printf '%s start\n' "$0" >>/etc/rc.d/rc.local; chmod +x /etc/rc.d/rc.local`, file},
				{file, "restart"},
			}
		},
		Stop: func(part string) [][]string {
			file := "/etc/rc.d/rc." + rcdName(part)
			return [][]string{{file, "stop"}, {"sh", "-c", `[ ! -f /etc/rc.d/rc.local ] || { grep -vxF "$0 start" /etc/rc.d/rc.local >/etc/rc.d/rc.local.new; cat /etc/rc.d/rc.local.new >/etc/rc.d/rc.local; rm /etc/rc.d/rc.local.new; }`, file}}
		},
	},
	// Windows keeps a service in its own records and not in a file: the
	// installer tells the service control manager what to run (winService).
	"service": {
		Name: "a Windows service",
		File: func(part string) string { return "" },
		Stop: func(part string) [][]string {
			return [][]string{{"sc.exe", "stop", serviceName(part)}, {"sc.exe", "delete", serviceName(part)}}
		},
	},
}

// winService is what the service control manager is told, in order: the
// service as the system account, started with the machine, with the
// command it runs; what it is; and that it is started again a minute after
// it stops, however often. The first is "create" for a service that is not
// there yet and "config" for one that is.
func winService(verb, part, bin string, args []string) [][]string {
	name := serviceName(part)
	return [][]string{
		{"sc.exe", verb, name, "binPath=", windowsLine(bin, part, args), "start=", "auto", "obj=", "LocalSystem", "DisplayName=", "patchbreech " + part},
		{"sc.exe", "description", name, "patchbreech " + part + ": keeps this machine's software up to date"},
		{"sc.exe", "failure", name, "reset=", "86400", "actions=", "restart/60000/restart/60000/restart/60000"},
	}
}

// windowsData is where patchbreech keeps what it writes on Windows.
func windowsData() string {
	dir := os.Getenv("ProgramData")
	if dir == "" {
		dir = `C:\ProgramData`
	}
	return filepath.Join(dir, "patchbreech")
}

// startMenu is the entry of the part "home" in the Start menu of every
// account, in the applications menu of a desktop, or the application in
// /Applications on macOS. It is nothing where a system without the menu's
// folder has no desktop.
func startMenu(goos string, exists func(string) bool) string {
	if goos == "darwin" {
		return "/Applications/patchbreech.app"
	}
	if goos != "windows" && !exists("/usr/share/applications") && !exists("/usr/local/share/applications") {
		return ""
	}
	if goos != "windows" {
		return "/usr/local/share/applications/patchbreech.desktop"
	}
	return filepath.Join(filepath.Dir(windowsData()), "Microsoft", "Windows", "Start Menu", "Programs", "patchbreech.lnk")
}

// opens is what follows the program's name to open the window of the part
// "home" that is installed with these words.
func opens(args []string) string { return homeWords("open", args) }

func homeWords(what string, args []string) string {
	s := "home " + what
	if folder, given := flagOf(args, "state"); given {
		s += ` --state "` + folder + `"`
	}
	if port, given := flagOf(args, "port"); given {
		s += " --port " + port
	}
	return s
}

// ManagerHere finds how this machine keeps services running. exists says
// whether a path is there, so that a test can ask about any machine.
func ManagerHere(goos string, exists func(string) bool) (string, error) {
	switch {
	case goos == "windows":
		return "service", nil
	case goos == "darwin":
		// First, because macOS has an /etc/rc.common too, OpenWrt's mark below.
		return "launchd", nil
	// NixOS and Guix System write their services from their configuration,
	// and a file put there by hand does not last.
	case exists("/etc/NIXOS"):
		return "", errors.New("NixOS takes its services from its configuration, so patchbreech cannot add one here. Put the service in /etc/nixos/configuration.nix as the manual shows (docs/UPDATES.md, \"NixOS\")")
	case exists("/run/current-system/configuration.scm"):
		return "", errors.New("Guix System takes its services from its configuration, so patchbreech cannot add one here. Add it to your operating-system declaration, or have another agent look after this machine over SSH")
	// The appliances are the maker's to change: nothing is added to them.
	case exists("/usr/local/opnsense") || exists("/usr/local/sbin/pfSense-upgrade") || exists("/usr/bin/midclt") || exists("/usr/local/bin/midclt"):
		return "", errors.New("patchbreech does not add a service to OPNsense, pfSense or TrueNAS. Have an agent on another machine look after this one over SSH (docs/UPDATES.md)")
	case exists("/run/systemd/system"):
		return "systemd", nil
	case exists("/etc/rc.common"):
		return "procd", nil
	case exists("/sbin/openrc-run") || exists("/usr/sbin/openrc-run"):
		return "openrc", nil
	case goos == "freebsd":
		return "rc.d", nil
	case goos == "openbsd":
		return "rc.d-openbsd", nil
	case goos == "netbsd":
		return "rc.d-netbsd", nil
	case goos == "dragonfly":
		return "rc.d-dragonfly", nil
	case goos == "illumos" || goos == "solaris":
		return "smf", nil
	case exists("/etc/runit/runsvdir"):
		return "runit", nil
	case exists("/etc/slackware-version"):
		return "rc.local", nil
	}
	return "", errors.New("this machine's way of running services is not one patchbreech knows (systemd, OpenRC, procd, runit, the rc.d of the BSDs, SMF, Slackware's rc.local, launchd, a Windows service). Start it yourself with whatever the machine uses: the command is this one without the word install")
}

// otherEdition is why a part is not installed beside the one that is there,
// or nothing. A computer is looked after by the person who uses it (home) or
// from a portal (agent): both at once would install the same updates twice,
// each by a schedule the other knows nothing of. One that has both already
// keeps them, and each can be brought up to date.
func otherEdition(part string, there func(part string) bool) string {
	switch {
	case part == "home" && there("agent") && !there("home"):
		return "This computer is managed: it has a patchbreech agent, which a portal looks after, so patchbreech Personal is not installed beside it. If it is your own and nobody manages it any more, take the agent off first: patchbreech uninstall agent, or remove \"patchbreech agent\" where its package was installed."
	case part == "agent" && there("home") && !there("agent"):
		return "This computer has patchbreech Personal, which installs updates by a schedule of its own, so an agent is not installed beside it. Take it off first: patchbreech uninstall home, or remove \"patchbreech Personal\" where its package was installed."
	}
	return ""
}

// serviceThere says whether a part is a service of this machine, made by this
// program or by a package that has it started.
func serviceThere(m manager, exists func(string) bool) func(part string) bool {
	return func(part string) bool {
		if runtime.GOOS == "windows" {
			return exec.Command("sc.exe", "query", serviceName(part)).Run() == nil
		}
		return exists(m.File(part)) || exists("/etc/systemd/system/multi-user.target.wants/"+serviceName(part)+".service")
	}
}

// packaged says whether a program is where a Linux package puts it, which
// then owns it: it is run from there, and no second copy is made.
func packaged(goos, program string) bool { return goos == "linux" && program == "/usr/bin/patchbreech" }

// homeOf is where the program is put on this system.
func homeOf(goos string, exists func(string) bool) string {
	switch {
	case goos == "windows":
		dir := os.Getenv("ProgramFiles")
		if dir == "" {
			dir = `C:\Program Files`
		}
		return filepath.Join(dir, "patchbreech", "patchbreech.exe")
	case goos == "linux" && exists("/etc/rc.common"):
		// OpenWrt has no /usr/local. macOS has that file as well.
		return "/usr/bin/patchbreech"
	}
	return "/usr/local/bin/patchbreech"
}

// serviceArgs is what the service is started with, out of what the
// installer was given: everything but what is for the first run alone, the
// token's file and the word that has an agent stop after one scan.
func serviceArgs(args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		a := strings.TrimLeft(args[i], "-")
		name, _, joined := strings.Cut(a, "=")
		if !strings.HasPrefix(args[i], "-") {
			out = append(out, args[i])
			continue
		}
		switch name {
		case "enroll-file", "enrol-file", "user":
			if !joined {
				i++
			}
		case "once":
		default:
			out = append(out, args[i])
		}
	}
	return out
}

// flagOf is the value an option was given in args, and whether it was.
func flagOf(args []string, name string) (string, bool) {
	for i, a := range args {
		if !strings.HasPrefix(a, "-") {
			continue
		}
		n, v, joined := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if n != name {
			continue
		}
		if joined {
			return v, true
		}
		if i+1 < len(args) {
			return args[i+1], true
		}
	}
	return "", false
}

// hasFlag says whether an option was given.
func hasFlag(args []string, name string) bool { _, ok := flagOf(args, name); return ok }

// InstallCmd is "patchbreech install <part> ..." and "patchbreech
// uninstall <part>".
func InstallCmd(remove bool) {
	stop := func(msg string) {
		fmt.Fprintln(os.Stderr, msg)
		os.Exit(1)
	}
	if len(os.Args) < 2 || !slices.Contains([]string{"agent", "gateway", "portal", "home"}, os.Args[1]) {
		stop("Say which part: patchbreech install home for this computer by itself, or install agent, install gateway or install portal, followed by what that part is started with. patchbreech uninstall takes the same word.")
	}
	part, args := os.Args[1], os.Args[2:]
	exists := func(path string) bool { _, err := os.Stat(path); return err == nil }
	kind, err := ManagerHere(runtime.GOOS, exists)
	if err != nil {
		stop(err.Error())
	}
	m := Managers[kind]
	run := func(words []string, must bool) {
		out, err := exec.Command(words[0], words[1:]...).CombinedOutput()
		if err != nil && must {
			stop(fmt.Sprintf("%s did not work: %v\n%s\nNothing else was done. This needs an administrator: run it as root, or on Windows from a terminal opened as administrator.", strings.Join(words, " "), err, strings.TrimSpace(string(out))))
		}
	}
	if remove {
		for _, words := range m.Stop(part) {
			run(words, false)
		}
		if m.File(part) == "" {
		} else if err := os.Remove(m.File(part)); err != nil && !errors.Is(err, os.ErrNotExist) {
			stop("The service was stopped, and its definition could not be removed: " + err.Error())
		}
		if m.Keep != nil {
			list, _ := m.Keep(part, nil)
			if err := os.Remove(list); err != nil && !errors.Is(err, os.ErrNotExist) {
				stop("The service was removed, and the list of what an upgrade of the system keeps could not be: " + err.Error())
			}
		}
		if (runtime.GOOS == "windows" || runtime.GOOS == "linux") && part == "agent" {
			removed(args)
		}
		if part == "home" {
			if err := window.NoShortcut(startMenu(runtime.GOOS, exists)); err != nil {
				fmt.Fprintln(os.Stderr, "The entry in the menu could not be removed: "+err.Error())
			}
			if err := window.NotAtSignIn(); err != nil {
				fmt.Fprintln(os.Stderr, "The icon beside the clock will still be started at a sign-in: "+err.Error())
			}
			if err := window.OpenedByNothing(); err != nil {
				fmt.Fprintln(os.Stderr, "What a click on a notification opens could not be removed: "+err.Error())
			}
		}
		if err := OffPath(filepath.Dir(homeOf(runtime.GOOS, exists)), part); err != nil {
			fmt.Fprintln(os.Stderr, err.Error())
		}
		if slices.Contains(args, "--program") {
			// What the installer of patchbreech Personal asks for. The icon
			// beside the clock runs this file and ends once the service is
			// gone, which takes it a moment; what still runs after that, such
			// as an open window, is ended.
			bin := homeOf(runtime.GOOS, exists)
			for try := 0; ; try++ {
				err := removeProgram(bin)
				if err == nil {
					break
				}
				if try == 20 {
					stop("The service was removed, and the program could not be: " + err.Error())
				}
				time.Sleep(time.Second)
				if try >= 4 {
					endRunning(bin)
				}
			}
			fmt.Printf("patchbreech %s is no longer on this machine. What it kept was left where it is.\n", part)
			return
		}
		fmt.Printf("patchbreech %s is no longer a service of this machine. The program and what it kept (an agent's identity, a gateway's cache) were left where they are.\n", part)
		return
	}

	// The program, where programs live.
	self, err := os.Executable()
	if err != nil {
		stop("Cannot tell where this program is: " + err.Error())
	}
	if why := otherEdition(part, serviceThere(m, exists)); why != "" {
		stop(why)
	}
	bin := homeOf(runtime.GOOS, exists)
	if packaged(runtime.GOOS, self) {
		bin = self
	}
	if same, _ := sameFile(self, bin); !same {
		if err := copyProgram(self, bin); err != nil {
			stop("Could not put the program at " + bin + ": " + err.Error() + "\nNothing else was done. This needs an administrator: run it as root, or on Windows from a terminal opened as administrator.")
		}
	}
	// On Windows nothing is typed by its name unless its folder is in the
	// machine's PATH.
	if added, err := OnPath(filepath.Dir(bin)); err != nil {
		fmt.Fprintln(os.Stderr, err.Error()+". Until then the program is typed with its folder: "+bin)
	} else if added {
		fmt.Println("A terminal opened from now on knows the program by its name, patchbreech: its folder was added to the end of the machine's PATH.")
	}
	// On Windows the identity goes where the system account and
	// administrators alone can read it, whoever installs.
	if runtime.GOOS == "windows" && part == "agent" {
		if _, given := flagOf(args, "state"); !given {
			args = append(args, "--state", filepath.Join(windowsData(), "agent.json"))
		}
		if err := os.MkdirAll(windowsData(), 0o700); err == nil {
			run([]string{"icacls", windowsData(), "/inheritance:r", "/grant", "*S-1-5-18:(OI)(CI)F", "*S-1-5-32-544:(OI)(CI)F"}, true)
		}
	}
	if part == "home" {
		folder, given := flagOf(args, "state")
		if !given {
			folder = HomeFolder()
		}
		who, _ := flagOf(args, "user")
		if err := PrepareHome(folder, who); err != nil {
			stop("The service was not made. " + err.Error())
		}
		// Without these everything works but finding it by its name, or by a
		// click on what it said.
		if err := window.Shortcut(startMenu(runtime.GOOS, exists), bin, opens(args), "Updates of this computer"); err != nil {
			fmt.Fprintln(os.Stderr, "There is no entry in the menu: "+err.Error())
		}
		if startMenu(runtime.GOOS, exists) != "" {
			if err := window.AtSignIn(bin, homeWords("icon", args)); err != nil {
				fmt.Fprintln(os.Stderr, "The icon beside the clock is not started at a sign-in: "+err.Error())
			}
		}
		if err := window.OpenedBy(bin, opens(args)); err != nil {
			fmt.Fprintln(os.Stderr, "A click on a notification will open nothing: "+err.Error())
		}
	}
	// An agent with no identity is enrolled now, where a refusal is seen.
	if part == "agent" {
		state, given := flagOf(args, "state")
		if !given {
			state = DefaultStatePath()
		}
		if !exists(state) {
			if _, ok := flagOf(args, "enroll-file"); !ok && !hasFlag(args, "enrol-file") {
				stop("This machine is not enrolled yet. Give the token the portal's Add a device page made, in a file: --enroll-file <file>, or --enroll-file - to read it from standard input, with --portal <the portal's address>.")
			}
			first := exec.Command(bin, append([]string{"agent", "--once"}, args...)...)
			first.Stdin, first.Stdout, first.Stderr = os.Stdin, os.Stdout, os.Stderr
			first.Env = append(os.Environ(), updates.ServiceFollows+"=1")
			if err := first.Run(); err != nil || !exists(state) {
				stop("The machine could not be enrolled, so no service was made. What the agent said is above.")
			}
		}
		// Where an upgrade of the system leaves the program behind, the
		// service has to know where to fetch it.
		if _, given := flagOf(args, "portal"); !given && m.Keep != nil {
			var known struct {
				Portal string `json:"portal"`
			}
			if b, err := os.ReadFile(state); err == nil && json.Unmarshal(b, &known) == nil && known.Portal != "" {
				args = append(args, "--portal", known.Portal)
			}
		}
	}
	if kind == "service" {
		// A service that is there is told its new command; one that is
		// not is made. It is stopped first, and started last.
		exec.Command("sc.exe", "stop", serviceName(part)).Run()
		there := exec.Command("sc.exe", "query", serviceName(part)).Run() == nil
		verb := "create"
		if there {
			verb = "config"
		}
		for _, words := range winService(verb, part, bin, serviceArgs(args)) {
			run(words, true)
		}
		// Stopping takes a moment, and a service that is still stopping
		// cannot be started: tried for up to half a minute.
		var err error
		for try := 0; try < 15; try++ {
			if err = exec.Command("sc.exe", "start", serviceName(part)).Run(); err == nil {
				break
			}
			time.Sleep(2 * time.Second)
		}
		if err != nil {
			stop("The service was made and could not be started: sc.exe start " + serviceName(part) + " says " + err.Error() + ". The program's own log says why: it is beside what it keeps, under logs. When the program is gone from " + bin + ", Microsoft Defender took it for a threat because it has no publisher's signature yet (Windows Security, Protection history, says so): docs/HOME.md, \"Microsoft Defender and a program without a signature\", has what worked.")
		}
		fmt.Printf("patchbreech %s is installed as a service of this machine (%s, %s): it starts with the machine and is started again if it stops. The program is at %s. Remove it with: patchbreech uninstall %s\n", part, m.Name, serviceName(part), bin, part)
		return
	}
	text := m.Text(part, bin, serviceArgs(args))
	if err := os.MkdirAll(filepath.Dir(m.File(part)), 0o755); err != nil {
		stop("Could not make the folder for the service's definition: " + err.Error())
	}
	if err := os.WriteFile(m.File(part), []byte(text), m.Mode); err != nil {
		stop("Could not write the service's definition to " + m.File(part) + ": " + err.Error() + "\nThis needs an administrator.")
	}
	if m.Keep != nil {
		list, text := m.Keep(part, serviceArgs(args))
		if err := os.WriteFile(list, []byte(text), 0o644); err != nil {
			stop("Could not write the list of what an upgrade of the system keeps to " + list + ": " + err.Error())
		}
	}
	for _, words := range m.Start(part) {
		run(words, true)
	}
	if part == "home" && kind == "systemd" && startMenu(runtime.GOOS, exists) != "" {
		iconNow(bin, args)
	}
	fmt.Printf("patchbreech %s is installed as a service of this machine (%s, %s): it starts with the machine and is started again if it stops. The program is at %s. Remove it with: patchbreech uninstall %s\n", part, m.Name, m.File(part), bin, part)
}

// iconNow shows the icon beside the clock to the account the page is for when
// it is signed in already. Its next sign-in does so otherwise.
func iconNow(bin string, args []string) {
	folder, given := flagOf(args, "state")
	if !given {
		folder = HomeFolder()
	}
	b, err := os.ReadFile(HomeAccount(folder))
	if err != nil {
		return
	}
	who, err := user.LookupId(strings.TrimSpace(string(b)))
	if err != nil {
		return
	}
	if _, err := os.Stat("/run/user/" + who.Uid + "/bus"); err != nil {
		return
	}
	words := append([]string{"--quiet", "--collect", "--user", "--machine=" + who.Username + "@", bin, "home", "icon"}, serviceArgs(args)...)
	exec.Command("systemd-run", words...).Run()
}

// RecoveryCmd is "patchbreech service-recovery <part>", which the Windows
// installer runs once the service is made: it tells the service control
// manager to start the service again a minute after it stops, which a
// package cannot say of a service by itself.
func RecoveryCmd() {
	if len(os.Args) < 2 || !slices.Contains([]string{"agent", "gateway", "portal", "home"}, os.Args[1]) {
		fmt.Fprintln(os.Stderr, "Say which part: patchbreech service-recovery agent, gateway or portal.")
		os.Exit(1)
	}
	if self, err := os.Executable(); err == nil {
		if _, err := OnPath(filepath.Dir(self)); err != nil {
			fmt.Fprintln(os.Stderr, err.Error())
		}
	}
	words := winService("config", os.Args[1], "", nil)[2]
	if out, err := exec.Command(words[0], words[1:]...).CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "%s did not work: %v\n%s\n", strings.Join(words, " "), err, strings.TrimSpace(string(out)))
		os.Exit(1)
	}
}

// RemovedCmd is "patchbreech service-removed agent", which the Windows
// installer and the Linux packages run as they take the agent off the machine.
func RemovedCmd() {
	if len(os.Args) < 2 || os.Args[1] != "agent" {
		fmt.Fprintln(os.Stderr, "Say which part: patchbreech service-removed agent.")
		os.Exit(1)
	}
	removed(os.Args[2:])
	if self, err := os.Executable(); err == nil {
		if err := OffPath(filepath.Dir(self), os.Args[1]); err != nil {
			fmt.Fprintln(os.Stderr, err.Error())
		}
	}
}

// removed takes back what an agent changed on this machine for its own
// sake, once its service is gone.
func removed(args []string) {
	state, given := flagOf(args, "state")
	if !given {
		state = DefaultStatePath()
		if runtime.GOOS == "windows" {
			state = filepath.Join(windowsData(), "agent.json")
		}
	}
	updates.EngineGateway(context.Background(), "", false, state)
	updates.AllowGateway(context.Background(), hostos.Local{}, nil, state)
}

// removeProgram removes the program and what earlier versions of it were
// renamed to while they still ran (copyProgram).
func removeProgram(bin string) error {
	files, _ := filepath.Glob(bin + ".old-*")
	for _, file := range append(files, bin) {
		if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// sameFile says whether two paths are one file.
func sameFile(a, b string) (bool, error) {
	x, err := os.Stat(a)
	if err != nil {
		return false, err
	}
	y, err := os.Stat(b)
	if err != nil {
		return false, err
	}
	return os.SameFile(x, y), nil
}

// copyProgram puts a copy of the running program at to, whole or not at
// all: written beside it under another name and moved into place, which
// also works while a service is running the copy that is there.
func copyProgram(from, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := to + ".new"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if runtime.GOOS == "windows" {
		// Windows does not let a running program be replaced, and lets it
		// be renamed: the one in the way steps aside. It does so under a
		// name of its own each time, because the one that stepped aside
		// the time before may be running still, and cannot be removed or
		// written over until it ends. Those that have ended are removed.
		if earlier, _ := filepath.Glob(to + ".old*"); len(earlier) > 0 {
			for _, name := range earlier {
				os.Remove(name)
			}
		}
		if _, err := os.Stat(to); err == nil {
			if err := os.Rename(to, fmt.Sprintf("%s.old-%d", to, time.Now().UnixNano())); err != nil {
				os.Remove(tmp)
				return err
			}
		}
	}
	return os.Rename(tmp, to)
}

// openwrtData is where an agent on OpenWrt keeps its identity. All of /var is
// in memory there, and gone after a restart.
const openwrtData = "/etc/patchbreech"

func onOpenWrt() bool {
	_, err := os.Stat("/etc/rc.common")
	return err == nil && runtime.GOOS == "linux"
}

// LogFolder is where a part writes its log, of the folder it keeps things in:
// inside it, and on OpenWrt, whose own log is in memory as well, not on the
// flash the folder is on.
func LogFolder(kept string) string { return logFolder(kept, onOpenWrt()) }

func logFolder(kept string, openwrt bool) string {
	if openwrt && kept == openwrtData {
		return "/var/log/patchbreech"
	}
	return filepath.Join(kept, "logs")
}

func DefaultStatePath() string {
	if os.Geteuid() == 0 {
		switch {
		case runtime.GOOS == "darwin":
			return filepath.Join(macData, "agent.json")
		case onOpenWrt():
			return openwrtData + "/agent.json"
		}
		return "/var/lib/patchbreech/agent.json"
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "patchbreech", "agent.json")
}
