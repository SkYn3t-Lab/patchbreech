// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package services

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// Each service manager is found from what a machine has, and a machine
// with none that is known is told what to do instead.
func TestManagerHere(t *testing.T) {
	has := func(paths ...string) func(string) bool {
		return func(p string) bool {
			for _, have := range paths {
				if have == p {
					return true
				}
			}
			return false
		}
	}
	for _, c := range []struct {
		what, goos string
		paths      []string
		want, home string
	}{
		{"Windows", "windows", nil, "service", ""},
		{"a Linux with systemd", "linux", []string{"/run/systemd/system"}, "systemd", "/usr/local/bin/patchbreech"},
		{"Alpine", "linux", []string{"/sbin/openrc-run"}, "openrc", "/usr/local/bin/patchbreech"},
		{"a system with OpenRC elsewhere", "linux", []string{"/usr/sbin/openrc-run"}, "openrc", "/usr/local/bin/patchbreech"},
		{"OpenWrt", "linux", []string{"/etc/rc.common"}, "procd", "/usr/bin/patchbreech"},
		{"FreeBSD", "freebsd", nil, "rc.d", "/usr/local/bin/patchbreech"},
		// macOS has a file of the name that marks an OpenWrt.
		{"macOS", "darwin", []string{"/etc/rc.common"}, "launchd", "/usr/local/bin/patchbreech"},
		// systemd running wins over an OpenRC that is merely installed.
		{"systemd beside OpenRC", "linux", []string{"/run/systemd/system", "/sbin/openrc-run"}, "systemd", "/usr/local/bin/patchbreech"},
	} {
		got, err := ManagerHere(c.goos, has(c.paths...))
		if err != nil || got != c.want {
			t.Errorf("%s keeps services with %q (%v), want %q", c.what, got, err, c.want)
		}
		if _, ok := Managers[got]; !ok {
			t.Errorf("%s: nothing is known of %q", c.what, got)
		}
		if c.home != "" && homeOf(c.goos, has(c.paths...)) != c.home {
			t.Errorf("%s keeps the program at %q, want %q", c.what, homeOf(c.goos, has(c.paths...)), c.home)
		}
	}
	if _, err := ManagerHere("linux", has()); err == nil || !strings.Contains(err.Error(), "without the word install") {
		t.Errorf("a machine with no known way is not told what to do instead: %v", err)
	}
	if home := homeOf("windows", has()); !strings.HasSuffix(home, `patchbreech.exe`) || !strings.Contains(home, "patchbreech") {
		t.Errorf("Windows keeps the program at %q", home)
	}
}

// What the service is started with is what the installer was given,
// without what is for the first run alone.
func TestServiceArgs(t *testing.T) {
	for _, c := range []struct{ given, want []string }{
		{[]string{"--portal", "https://p.example", "--enroll-file", "/tmp/t", "--allow-scripts"}, []string{"--portal", "https://p.example", "--allow-scripts"}},
		{[]string{"--enroll-file=-", "--poll", "15", "--once"}, []string{"--poll", "15"}},
		{[]string{"-enroll-file", "-", "-proxy=http://g.example:8481"}, []string{"-proxy=http://g.example:8481"}},
		{[]string{"--listen", ":8481"}, []string{"--listen", ":8481"}},
		{nil, nil},
	} {
		if got := serviceArgs(c.given); !reflect.DeepEqual(got, c.want) {
			t.Errorf("given %q the service is started with %q, want %q", c.given, got, c.want)
		}
	}
	if v, ok := flagOf([]string{"--poll", "15", "--state=/x/agent.json"}, "state"); !ok || v != "/x/agent.json" {
		t.Errorf("an option joined to its value is read as %q, %v", v, ok)
	}
	if v, ok := flagOf([]string{"-state", "/y", "--poll", "15"}, "state"); !ok || v != "/y" {
		t.Errorf("an option followed by its value is read as %q, %v", v, ok)
	}
	if _, ok := flagOf([]string{"--poll", "15"}, "state"); ok {
		t.Error("an option that was not given is found")
	}
}

// Every definition starts the program with exactly the arguments given,
// however awkward: a space, a quote of each kind, a dollar and a percent
// sign, a backslash at the end.
func TestServiceDefinitionsKeepArgumentsWhole(t *testing.T) {
	awkward := []string{"--portal", "https://portal.example", "--ca", "/etc/my certs/it's.pem", "--note", `say "hi" $HOME 100% \`, "--allow-scripts"}
	bin := "/usr/local/bin/patchbreech"

	unit := systemdUnit("agent", bin, awkward)
	for _, want := range []string{
		`ExecStart="/usr/local/bin/patchbreech" agent "--portal" "https://portal.example" "--ca" "/etc/my certs/it's.pem" "--note" "say \"hi\" $$HOME 100%% \\" "--allow-scripts"`,
		"Restart=always", "After=network-online.target", "WantedBy=multi-user.target", "Description=patchbreech agent",
	} {
		if !strings.Contains(unit, want) {
			t.Errorf("the systemd unit lacks %s:\n%s", want, unit)
		}
	}

	// The three that are shell scripts are run by a real shell, with a
	// stand-in for what would start the program, which prints what it was
	// given, one argument to a line.
	if _, err := exec.LookPath("sh"); err != nil || runtime.GOOS == "windows" {
		t.Skip("no sh to read the scripts with")
	}
	dir := t.TempDir()
	want := strings.Join(append([]string{"agent"}, awkward...), "\n") + "\n"
	read := func(what, script string) {
		t.Helper()
		path := filepath.Join(dir, strings.ReplaceAll(what, " ", "-")+".sh")
		if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command("sh", path).CombinedOutput()
		if err != nil || string(out) != want {
			t.Errorf("%s starts the program with (%v):\n%s\nwant:\n%s\nthe script:\n%s", what, err, out, want, script)
		}
	}
	show := filepath.Join(dir, "show")
	if err := os.WriteFile(show, []byte("#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\"; done\n"), 0o700); err != nil {
		t.Fatal(err)
	}

	// OpenRC: command and command_args, which it hands to the supervisor
	// as words read back by a shell.
	rc := openrcScript("agent", show, awkward)
	for _, need := range []string{"#!/sbin/openrc-run", "supervisor=supervise-daemon", "respawn_delay=10", "need net"} {
		if !strings.Contains(rc, need) {
			t.Errorf("the OpenRC script lacks %q", need)
		}
	}
	read("the OpenRC script", strings.Replace(rc, "#!/sbin/openrc-run", "#!/bin/sh", 1)+"\neval \"$command $command_args\"\n")

	// What an upgrade of OpenWrt keeps: the service and that it starts, the
	// identity, the files it was told of, and the list itself. Never the
	// program, which could cut the archive with the owner's settings short.
	file, text := procdKeep("agent", []string{"--portal", "https://portal.example", "--state", "/root/device.json", "--ca", "/etc/ssl/our.pem"})
	if file != "/lib/upgrade/keep.d/patchbreech-agent" {
		t.Errorf("the list is in %s", file)
	}
	for _, need := range []string{file, "/etc/init.d/patchbreech-agent", "/etc/rc.d/S95patchbreech-agent", "/etc/patchbreech", "/root/device.json", "/etc/ssl/our.pem"} {
		if !strings.Contains("\n"+text, "\n"+need+"\n") {
			t.Errorf("the list lacks %s:\n%s", need, text)
		}
	}
	if !strings.Contains(procdScript("agent", "x", nil), "START=95\nSTOP=10\n") {
		t.Error("the links that start the service are not the ones the list names")
	}
	if got := logFolder("/etc/patchbreech", true); got != "/var/log/patchbreech" {
		t.Errorf("on OpenWrt the log is in %s", got)
	}
	if got := logFolder("/var/lib/patchbreech", false); filepath.ToSlash(got) != "/var/lib/patchbreech/logs" {
		t.Errorf("the log is in %s", got)
	}
	if strings.Contains(text, "/bin/") {
		t.Errorf("the list holds the program:\n%s", text)
	}
	// procd: the script runs itself, and starts the program from there.
	wrt := procdScript("agent", show, awkward)
	for _, need := range []string{"#!/bin/sh /etc/rc.common", "USE_PROCD=1", "procd_set_param respawn", "START=95", "procd_set_param command /bin/sh /etc/init.d/patchbreech-agent run"} {
		if !strings.Contains(wrt, need) {
			t.Errorf("the procd script lacks %q", need)
		}
	}
	read("the procd script", "set -- run\n"+wrt)

	// rc.d: daemon(8) is given the command as words read back by a shell.
	bsd := rcdScript("agent", show, awkward)
	for _, need := range []string{"# PROVIDE: patchbreech_agent", `rcvar="patchbreech_agent_enable"`, "/usr/sbin/daemon", "-f -r -R 10 -P /var/run/patchbreech_agent.pid -o /var/log/patchbreech_agent.log", "run_rc_command"} {
		if !strings.Contains(bsd, need) {
			t.Errorf("the rc.d script lacks %q", need)
		}
	}
	// A stand-in for daemon(8) passes over its own eight words and
	// starts what follows them; rc.subr's part is the one eval.
	daemon := filepath.Join(dir, "daemon")
	if err := os.WriteFile(daemon, []byte("#!/bin/sh\nshift 8\nexec \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	read("the rc.d script", "load_rc_config() { :; }\nrun_rc_command() { eval \"$command $command_args\"; }\n"+
		strings.Replace(strings.Replace(bsd, ". /etc/rc.subr", "", 1), "/usr/sbin/daemon", daemon, 1))
}

// A Windows service is the system account's, starts with the machine, is
// started again when it stops, and runs the program with the arguments
// written as Windows reads a command line.
func TestWindowsService(t *testing.T) {
	bin := `C:\Program Files\patchbreech\patchbreech.exe`
	said := winService("create", "agent", bin, []string{"--state", `C:\ProgramData\patchbreech\agent.json`, "--note", `a "b" & <c> \`, "--allow-reboot"})
	want := [][]string{
		{"sc.exe", "create", "patchbreech-agent", "binPath=", `"C:\Program Files\patchbreech\patchbreech.exe" agent "--state" "C:\ProgramData\patchbreech\agent.json" "--note" "a \"b\" & <c> \\" "--allow-reboot"`,
			"start=", "auto", "obj=", "LocalSystem", "DisplayName=", "patchbreech agent"},
		{"sc.exe", "description", "patchbreech-agent", "patchbreech agent: keeps this machine's software up to date"},
		{"sc.exe", "failure", "patchbreech-agent", "reset=", "86400", "actions=", "restart/60000/restart/60000/restart/60000"},
	}
	if !reflect.DeepEqual(said, want) {
		t.Errorf("the service control manager is told:\n%q\nwant:\n%q", said, want)
	}
	if again := winService("config", "gateway", bin, nil); again[0][1] != "config" || again[0][2] != "patchbreech-gateway" || again[0][4] != `"C:\Program Files\patchbreech\patchbreech.exe" gateway` {
		t.Errorf("a service that is there is told its new command: %q", again[0])
	}
	for given, want := range map[string]string{`plain`: `"plain"`, `two words`: `"two words"`, `a\b`: `"a\b"`, `ends\`: `"ends\\"`, `q"q`: `"q\"q"`, `s\"q`: `"s\\\"q"`, ``: `""`} {
		if got := windowsWord(given); got != want {
			t.Errorf("the argument %q is written %s, want %s", given, got, want)
		}
	}
}

// After an upgrade of OpenWrt the program is gone and the service is not: the
// script fetches it from the portal, and takes nothing but what the portal's
// own sum names.
func TestProcdFetchesTheProgram(t *testing.T) {
	if _, err := exec.LookPath("sha256sum"); err != nil || runtime.GOOS == "windows" {
		t.Skip("no sh and sha256sum to run the script with")
	}
	program := "#!/bin/sh\necho \"started: $*\"\n"
	sum := sha256.Sum256([]byte(program))
	right := hex.EncodeToString(sum[:]) + "  patchbreech-linux-" + runtime.GOARCH + "\n"
	for _, c := range []struct{ name, portal, sums, want string }{
		{"the portal has it", "https://portal.example/", right, "started: agent --portal https://portal.example/ --ca /etc/our ca.pem"},
		{"it is not what the sum says", "https://portal.example/", strings.Replace(right, right[:4], "0000", 1), "is not what the portal says it hands out"},
		{"the portal has no program of that name", "https://portal.example/", "", "the portal did not give"},
		{"there is no portal", "", right, "no portal to fetch it from"},
	} {
		dir := t.TempDir()
		bin := filepath.Join(dir, "patchbreech")
		args := []string{"--portal", c.portal, "--ca", "/etc/our ca.pem"}
		for name, text := range map[string]string{
			"program": program, "sums": c.sums,
			"wget": "#!/bin/sh\nd=$(dirname \"$0\")\n[ \"$2\" = '--ca-certificate=/etc/our ca.pem' ] || exit 9\n" +
				"case $5 in https://portal.example/download/sha256sums) cat \"$d/sums\" ;; https://portal.example/download/patchbreech-linux-" + runtime.GOARCH + ") cat \"$d/program\" >\"$4\" ;; *) exit 8 ;; esac\n",
			"service": procdScript("agent", bin, args),
		} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command("sh", filepath.Join(dir, "service"), "run")
		cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "PATCHBREECH_WAIT=0")
		out, err := cmd.CombinedOutput()
		if good := strings.HasPrefix(c.want, "started"); good != (err == nil) || !strings.Contains(string(out), c.want) {
			t.Errorf("%s: %v\n%s", c.name, err, out)
		}
		if _, err := os.Stat(bin + ".new"); err == nil {
			t.Errorf("%s: a half-fetched program was left behind", c.name)
		}
	}
}

// The Start menu opens the window of the service as it was installed.
func TestWhatTheStartMenuOpens(t *testing.T) {
	for want, args := range map[string][]string{
		"home open": {"--user", "somebody"},
		`home open --state "C:\Our Data\home" --port 9000`: {"--port", "9000", `--state=C:\Our Data\home`},
	} {
		if got := opens(args); got != want {
			t.Errorf("%q opens %q, not %q", args, got, want)
		}
	}
}

// A computer is personal or managed, and one that has both can still be
// brought up to date.
func TestOneEditionToAComputer(t *testing.T) {
	for _, c := range []struct {
		part  string
		there []string
		says  string
	}{
		{"home", nil, ""},
		{"home", []string{"home"}, ""},
		{"home", []string{"agent"}, "is managed"},
		{"home", []string{"agent", "home"}, ""},
		{"home", []string{"gateway", "portal"}, ""},
		{"agent", nil, ""},
		{"agent", []string{"agent"}, ""},
		{"agent", []string{"home"}, "patchbreech Personal"},
		{"agent", []string{"agent", "home"}, ""},
		{"portal", []string{"home"}, ""},
	} {
		got := otherEdition(c.part, func(part string) bool { return slices.Contains(c.there, part) })
		if (got == "") != (c.says == "") || !strings.Contains(got, c.says) {
			t.Errorf("%s where there is %v: %q", c.part, c.there, got)
		}
	}
	if !packaged("linux", "/usr/bin/patchbreech") || packaged("linux", "/usr/local/bin/patchbreech") || packaged("freebsd", "/usr/bin/patchbreech") {
		t.Error("a package's program is told from another's by where it is")
	}
}

func TestTheProgramGoesWithItsEarlierNames(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "patchbreech.exe")
	kept := filepath.Join(dir, "added-to-path")
	for _, file := range []string{bin, bin + ".old-1", bin + ".old-22", kept} {
		if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 { // the second time there is nothing to remove
		if err := removeProgram(bin); err != nil {
			t.Fatal(err)
		}
	}
	left, _ := filepath.Glob(filepath.Join(dir, "*"))
	if len(left) != 1 || left[0] != kept {
		t.Errorf("left: %v", left)
	}
}
