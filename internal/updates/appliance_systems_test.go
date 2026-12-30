// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// A machine that answers each command line as it is told to, and knows which
// system it is.
type appliance struct {
	platform string
	answers  map[string]string
	fails    map[string]error
	ran      []string
}

func (m *appliance) Run(_ context.Context, name string, args ...string) (string, error) {
	line := strings.Join(append([]string{name}, args...), " ")
	if line == "sh -c "+platformScript {
		return m.platform + "\n", nil
	}
	m.ran = append(m.ran, line)
	return m.answers[line], m.fails[line]
}

// endedWith is the error of a command that ended with a status.
func endedWith(status string) error { return exec.Command("sh", "-c", "exit "+status).Run() }

// Only the maker's own way of updating is offered on an appliance, and
// FreeBSD's "pkg" is not taken for the one of illumos.
func TestNotTheSystemUnderneath(t *testing.T) {
	for _, on := range []string{onOPNsense, onPfSense, onTrueNAS, onSunOS} {
		m := &appliance{platform: on}
		if (pkgProvider{m}).Present(context.Background()) {
			t.Errorf("%s: pkg is offered", on)
		}
		if on != onSunOS && (freebsdUpdateProvider{m}).Present(context.Background()) {
			t.Errorf("%s: freebsd-update is offered", on)
		}
	}
	if (aptProvider{x: &appliance{platform: onTrueNAS}}).Present(context.Background()) {
		t.Error("apt is offered on TrueNAS")
	}
	if !(pkgProvider{&appliance{}}).Present(context.Background()) {
		t.Error("pkg is not offered on FreeBSD")
	}
}

func TestOPNsense(t *testing.T) {
	check := `{"connection":"ok","repository":"ok","needs_reboot":"1","product_version":"26.1.1","upgrade_major_version":"26.7",
	"upgrade_packages":[{"name":"opnsense","current_version":"26.1.1","new_version":"26.1.2"},{"name":"curl","new_version":"8.1"}],
	"new_packages":[],"downgrade_packages":[],"remove_packages":[]}`
	m := &appliance{platform: onOPNsense, answers: map[string]string{"cat /tmp/pkg_upgrade.json": check}}
	p := opnsenseProvider{m}
	found, err := p.Scan(context.Background())
	if err != nil || !reflect.DeepEqual(changes(found), []string{"firmware 26.1.1 26.1.2"}) {
		t.Fatalf("got %v, %v", changes(found), err)
	}
	next, err := opnsenseReleaseProvider{m}.Scan(context.Background())
	if err != nil || len(next) != 1 || next[0].Target != "26.7" || next[0].Blocked == "" {
		t.Errorf("the next series: %v, %v", next, err)
	}
	// It restarts by itself, so a job that may not restart changes nothing.
	m.ran = nil
	if err := p.Apply(context.Background(), found); err == nil || len(m.ran) != 1 {
		t.Errorf("ran %q: %v", m.ran, err)
	}
	waits := restartWaits
	defer func() { restartWaits = waits }()
	restartWaits.every, restartWaits.begins, restartWaits.most = time.Millisecond, 5*time.Millisecond, 200*time.Millisecond
	m.answers["ps -o etimes= -p 1"] = "5000" // it does not restart after all
	m.answers["cat /tmp/pkg_upgrade.progress"] = "Partial update failure detected: report this"
	if err := p.Apply(context.WithValue(context.Background(), restartGiven{}, true), found); err == nil {
		t.Error("a failed update was taken for done")
	}
	m.answers["cat /tmp/pkg_upgrade.json"] = `{"connection":"unresolved","repository":"error"}`
	if _, err := p.Scan(context.Background()); err == nil {
		t.Error("an update check that failed was taken for nothing to do")
	}
}

// restarting is an appliance that says for how long it has been up, a different
// answer each time and the last one from then on; "" is no answer.
type restarting struct {
	*appliance
	ups []string
}

func (r *restarting) Run(ctx context.Context, name string, args ...string) (string, error) {
	if name != "ps" {
		return r.appliance.Run(ctx, name, args...)
	}
	up := r.ups[0]
	if len(r.ups) > 1 {
		r.ups = r.ups[1:]
	}
	if up == "" {
		return "", errors.New("no answer")
	}
	return up + "\n", nil
}

// The connection an update was started through ends when the firewall restarts, as
// seen on a real OPNsense: that is no failure once it is back.
func TestAFirewallThatRestartsItselfIsWaitedFor(t *testing.T) {
	waits := restartWaits
	defer func() { restartWaits = waits }()
	restartWaits.every, restartWaits.begins, restartWaits.most = time.Millisecond, 20*time.Millisecond, 200*time.Millisecond
	may := context.WithValue(context.Background(), restartGiven{}, true)
	cut := errors.New("exit status 255")
	const update = "/usr/local/opnsense/scripts/firmware/launcher.sh update"
	for name, c := range map[string]struct {
		ups  []string
		want string // a part of the error; "" is none
	}{
		"it restarts":                        {[]string{"5000", "5001", "", "", "14"}, ""},
		"it had only just been started":      {[]string{"40", "", "12"}, ""},
		"it was not seen away":               {[]string{"5000", "14"}, ""},
		"it could not be asked before":       {[]string{"", "", "14"}, ""},
		"the update failed, it goes on":      {[]string{"5000", "5001"}, "255"},
		"it stays away":                      {[]string{"5000", ""}, "has not answered"},
		"the connection broke, nothing else": {[]string{"5000", "", "5030"}, "255"},
	} {
		m := &restarting{&appliance{platform: onOPNsense, fails: map[string]error{update: cut},
			answers: map[string]string{"cat /tmp/pkg_upgrade.json": `{"connection":"ok","repository":"ok","needs_reboot":"1","product_version":"26.7"}`}}, c.ups}
		err := opnsenseProvider{m}.Apply(may, nil)
		if (c.want == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
		if last := m.ran[len(m.ran)-1]; err == nil && last != "configctl firmware probe" {
			t.Errorf("%s: the firewall was not asked again what is pending, and the last command was %q", name, last)
		}
	}
	p := &restarting{&appliance{platform: onPfSense, fails: map[string]error{"pfSense-upgrade -y": cut}}, []string{"5000", "", "14"}}
	if err := (pfsenseProvider{p}).Apply(may, nil); err != nil {
		t.Errorf("pfSense: %v", err)
	}
	// Without the maker's server the version it runs has to do.
	v := opnsenseProvider{&appliance{answers: map[string]string{"opnsense-version -v": "26.7.11p3\n"}}}
	said := v.Confirm(may, []model.Update{{Name: "firmware", Target: "26.7.11p3"}})
	if !said["firmware"].there {
		t.Errorf("the version it runs is not taken for installed: %+v", said)
	}
	if said := v.Confirm(may, []model.Update{{Name: "firmware", Target: "26.7.12"}}); said["firmware"].there || said["firmware"].why == "" {
		t.Errorf("another version was taken for the one asked for: %+v", said)
	}
	if said := v.Confirm(may, []model.Update{{Name: "firmware", Target: "26.7.11p3 with 2 newer packages"}}); len(said) != 0 {
		t.Errorf("vouched for packages it cannot see: %+v", said)
	}
}

func TestPfsense(t *testing.T) {
	m := &appliance{platform: onPfSense,
		answers: map[string]string{"pfSense-upgrade -c": "2.8.1 version of pfSense is available\n", "cat /etc/version": "2.8.0-RELEASE\n"},
		fails:   map[string]error{"pfSense-upgrade -c": endedWith("2")}}
	found, err := pfsenseProvider{m}.Scan(context.Background())
	if err != nil || !reflect.DeepEqual(changes(found), []string{"system 2.8.0-RELEASE 2.8.1"}) {
		t.Fatalf("got %v, %v", changes(found), err)
	}
	m.answers["pfSense-upgrade -c"], m.fails = "Your system is up to date\n", nil
	if found, err := (pfsenseProvider{m}).Scan(context.Background()); err != nil || len(found) != 0 {
		t.Errorf("up to date: %v, %v", found, err)
	}
	m.fails = map[string]error{"pfSense-upgrade -c": endedWith("1")}
	if _, err := (pfsenseProvider{m}).Scan(context.Background()); err == nil {
		t.Error("a check that failed was taken for nothing to do")
	}
}

func TestTrueNAS(t *testing.T) {
	m := &appliance{platform: onTrueNAS, answers: map[string]string{
		"midclt call update.status":  `{"code":"NORMAL","status":{"current_version":{"train":"a"},"new_version":{"version":"25.10.1"}},"error":null}`,
		"midclt call system.version": "25.10.0\n",
	}}
	p := truenasProvider{m}
	found, err := p.Scan(context.Background())
	if err != nil || !reflect.DeepEqual(changes(found), []string{"system 25.10.0 25.10.1"}) {
		t.Fatalf("got %v, %v", changes(found), err)
	}
	if err := p.Apply(context.Background(), found); err != nil || m.ran[len(m.ran)-1] != `midclt call -j -jp description update.run {"reboot": false}` {
		t.Errorf("ran %q: %v", m.ran, err)
	}
	// An earlier release, such as CORE, has no "update.status".
	m.fails = map[string]error{"midclt call update.status": errors.New("Method does not exist")}
	m.answers["midclt call update.check_available"] = `{"status":"AVAILABLE","version":"TrueNAS-13.3-U1"}`
	if err := p.Apply(context.Background(), found); err != nil || m.ran[len(m.ran)-1] != `midclt call -j -jp description update.update {"reboot": false}` {
		t.Errorf("ran %q: %v", m.ran, err)
	}
	m.answers["midclt call failover.licensed"] = "True\n"
	if err := p.Apply(context.Background(), found); err == nil {
		t.Error("one of a pair was updated")
	}
}

func TestNixOS(t *testing.T) {
	m := &appliance{platform: onNixOS, fails: map[string]error{"test -e /etc/nixos/flake.nix": endedWith("1")}, answers: map[string]string{
		"nixos-version":                "25.11.100.aaaaaaaaaaaa (Xantusia)\n",
		"sh -c " + nixosChannelVersion: "25.11.200.bbbbbbbbbbbb\n",
	}}
	ctx := context.Background()
	if !(nixosProvider{m}).Present(ctx) || (nixosFlakeProvider{m}).Present(ctx) {
		t.Error("without a flake the channels are the way")
	}
	found, err := nixosProvider{m}.Scan(ctx)
	if err != nil || !reflect.DeepEqual(changes(found), []string{"system 25.11.100.aaaaaaaaaaaa 25.11.200.bbbbbbbbbbbb"}) {
		t.Errorf("got %v, %v", changes(found), err)
	}
	lock := func(rev string) string {
		return `{"root":"root","nodes":{"root":{"inputs":{"nixpkgs":"nixpkgs","same":["nixpkgs"]}},"nixpkgs":{"locked":{"rev":"` + rev + `"}}}}`
	}
	found, err = parseFlakeLocks(lock(strings.Repeat("a", 40)) + "\n----\n" + lock(strings.Repeat("b", 40)))
	if err != nil || !reflect.DeepEqual(changes(found), []string{"nixpkgs aaaaaaaaaaaa bbbbbbbbbbbb"}) || found[0].Blocked == "" {
		t.Errorf("got %v, %v", changes(found), err)
	}
}

// A service has no HOME and no NIX_PATH, and nixos-rebuild needs both.
func TestNixOSSwitchInAService(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "nixos-rebuild"), []byte("#!/bin/sh\necho \"$HOME $USER $*\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("/bin/sh", "-c", nixosSwitch)
	cmd.Env = []string{"PATH=" + dir + ":/usr/bin:/bin"}
	out, err := cmd.CombinedOutput()
	if err != nil || string(out) != "/root root switch --upgrade\n" {
		t.Errorf("got %q, %v", out, err)
	}
	if !strings.Contains(nixosSwitch, ". /etc/set-environment") {
		t.Error("NixOS's own environment, with NIX_PATH, is not read")
	}
}

func TestGuixSystem(t *testing.T) {
	old, next := strings.Repeat("a", 40), strings.Repeat("b", 40)
	m := &appliance{platform: onGuix, answers: map[string]string{
		"guix system describe":               "Generation 3\tOct 01 2026 10:00:00\t(current)\n  file name: /var/guix/profiles/system-3-link\n  channels:\n    guix:\n      repository URL: https://git.guix.gnu.org/guix.git\n      branch: master\n      commit: " + old + "\n  configuration file: /gnu/store/x-configuration.scm\n",
		rootGuix + " describe --format=json": `[{"name":"guix","url":"https://git.guix.gnu.org/guix.git","commit":"` + next + `"}]` + "\n",
	}}
	found, err := guixSystemProvider{m}.Scan(context.Background())
	if err != nil || !reflect.DeepEqual(changes(found), []string{"system aaaaaaaaaaaa bbbbbbbbbbbb"}) {
		t.Errorf("got %v, %v", changes(found), err)
	}
}

func TestIPS(t *testing.T) {
	plan := "            Packages to update:  2\n       Create boot environment: Yes\n\nChanged packages:\nomnios\n  entire\n    11-151054.0 -> 11-151054.1\n  library/zlib\n    1.3-151054.0 -> 1.3.1-151054.0\n"
	line := "pkg update -n -v --no-refresh --accept"
	next, running := "sh -c "+ipsNextStart, endedWith("1")
	m := &appliance{platform: onSunOS, answers: map[string]string{line: plan}, fails: map[string]error{next: running}}
	p := ipsProvider{m}
	found, err := p.Scan(context.Background())
	if err != nil || !reflect.DeepEqual(changes(found), []string{"system 11-151054.0 11-151054.1"}) {
		t.Fatalf("got %v, %v", changes(found), err)
	}
	m.answers[line] = strings.Replace(plan, "  entire\n", "  library/other\n", 1)
	if found, _ = p.Scan(context.Background()); !reflect.DeepEqual(changes(found), []string{"system installed 2 newer packages"}) {
		t.Errorf("without entire: %v", changes(found))
	}
	m.fails = map[string]error{next: running, line: endedWith("4")}
	if found, err = p.Scan(context.Background()); err != nil || len(found) != 0 {
		t.Errorf("nothing to do: %v, %v", found, err)
	}
	m.fails = map[string]error{next: running, line: endedWith("7")}
	if _, err = p.Scan(context.Background()); err == nil {
		t.Error("an image in use was taken for nothing to do")
	}
	m.fails = nil
	if found, err = p.Scan(context.Background()); err != nil || len(found) != 0 {
		t.Errorf("an update that waits for a restart is offered again: %v, %v", found, err)
	}
}

// The scripts given to the shell are read by one.
func TestApplianceScriptsAreShell(t *testing.T) {
	for name, text := range map[string]string{"platform": platformScript, "restart": RestartCheck, "inventory": inventoryScript, "locks": nixosLocks, "channel": nixosChannelVersion, "switch": nixosSwitch} {
		cmd := exec.Command("sh", "-n")
		cmd.Stdin = strings.NewReader(text)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s: %v: %s", name, err, out)
		}
	}
}

// OpenMandriva's updates are dnf's. Its packages built for AMD's Zen
// processors have an architecture of their own.
func TestOpenMandrivaIsDnf(t *testing.T) {
	found := parseDnfCheck("curl.znver1    8.11.0-1-omv2590    rome-main\nfilesystem.x86_64    4.0-2-omv2590    rome-main\n")
	if found["curl.znver1"] != "8.11.0-1-omv2590" {
		t.Errorf("got %v", found)
	}
	if _, name, _ := InstalledAs(model.Update{Provider: "dnf", Name: "curl.znver1"}); name != "curl" {
		t.Errorf("the installed name is %q", name)
	}
}
