// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// The output in these tests is built from what each system's own source and
// manual say it prints (vendor-docs/<system>/2026-12-28/), not captured.

func changes(found []model.Update) []string {
	var out []string
	for _, u := range found {
		out = append(out, u.Name+" "+u.Current+" "+u.Target)
	}
	return out
}

func TestOpenbsdDryRun(t *testing.T) {
	found, odd := readOpenbsd("quirks-7.50 signed on 2026-10-01T00:00:00Z\n"+
		"curl-8.9.0->8.9.1: \n"+
		"curl-8.9.0:vim-9.1.0-gtk3->9.1.1-gtk3: \n"+
		"newdependency-1.0: \n"+
		"foo+bar-1.0->1.1: \n"+
		"old-1.0->renamed-2.0: \n",
		map[string]bool{"curl": true, "vim--gtk3": true, "foo": true, "bar": true})
	want := []string{"bar 1.0 1.1", "curl 8.9.0 8.9.1", "foo 1.0 1.1", "old 1.0 2.0", "vim--gtk3 9.1.0 9.1.1"}
	if got := changes(found); !reflect.DeepEqual(got, want) || odd.n != 0 {
		t.Errorf("got %q, %d lines unread", got, odd.n)
	}
	if got := openbsdJoin("vim--gtk3", "9.1.0"); got != "vim-9.1.0-gtk3" {
		t.Errorf("the installed name is %q", got)
	}
}

func TestSyspatch(t *testing.T) {
	applied := 0
	m := &commands{says: func(line string) (string, error) {
		switch line {
		case "uname -r":
			return "7.9\n", nil
		case "syspatch -l":
			return "001_sshd\n", nil
		case "syspatch -c":
			if applied < 2 {
				return "002_kernel\n003_libcrypto\n", nil
			}
			return "", nil
		case "syspatch":
			applied++
			return "", nil
		}
		return "", nil
	}}
	p := syspatchProvider{m}
	found, err := p.Scan(context.Background())
	if err != nil || len(found) != 1 || found[0].Current != "7.9 001_sshd" || found[0].Target != "7.9 003_libcrypto" {
		t.Fatalf("got %v, %v", found, err)
	}
	// The first run leaves patches behind, as when syspatch patched itself.
	if err := p.Apply(context.Background(), found); err != nil || applied != 2 {
		t.Errorf("ran %d times: %v", applied, err)
	}
}

func TestOpenbsdNextRelease(t *testing.T) {
	for have, want := range map[string]string{"7.9": "8.0", "7.0": "7.1", "8.0": "8.1", "current": ""} {
		if got, _ := nextRelease(have); got != want {
			t.Errorf("after %s: %q", have, got)
		}
	}
	// A mirror that cannot be reached is an error, not "no newer release".
	m := &commands{says: func(line string) (string, error) {
		if line == "uname -r" {
			return "8.0\n", nil
		}
		return "", errors.New("no network")
	}}
	p := openbsdReleaseProvider{releaseMachine{m}}
	if _, err := p.Scan(context.Background()); err == nil {
		t.Error("no error without a mirror")
	}
}

// releaseMachine passes the script that asks the mirror, which commands
// answers by itself for two arguments, on to says.
type releaseMachine struct{ *commands }

func (r releaseMachine) Run(ctx context.Context, name string, args ...string) (string, error) {
	return r.says(strings.Join(append([]string{name}, args...), " "))
}

func TestPkginDryRun(t *testing.T) {
	found, odd := readPkgin("calculating dependencies...done.\n\n"+
		"1 package to refresh:\nzlib-1.3.1\n\n"+
		"2 packages to upgrade:\ncurl-8.9.1\nopenssl-3.3.2nb1\n\n"+
		"1 package to install:\nnghttp2-1.62.1\n\n"+
		"0 to remove, 1 to refresh, 2 to upgrade, 1 to install\n",
		map[string]string{"curl": "8.9.0", "openssl": "3.3.2", "zlib": "1.3.1"})
	want := []string{"curl 8.9.0 8.9.1", "openssl 3.3.2 3.3.2nb1"}
	if got := changes(found); !reflect.DeepEqual(got, want) || odd.n != 0 {
		t.Errorf("got %q, %d lines unread", got, odd.n)
	}
}

func TestXbpsDryRun(t *testing.T) {
	found, odd := readXbps("curl-8.9.1_1 update x86_64 https://repo.example.com 100 50\n"+
		"libfoo-1.0_1 install x86_64 https://repo.example.com 100 50\n",
		map[string]string{"curl": "8.9.0_2"})
	if got := changes(found); !reflect.DeepEqual(got, []string{"curl 8.9.0_2 8.9.1_1"}) || odd.n != 0 {
		t.Errorf("got %q, %d lines unread", got, odd.n)
	}
}

// While xbps itself has a newer version, the dry run lists it alone; what else is
// newer is read from the repository and compared by xbps-uhelper.
func TestXbpsScanWhileXbpsIsBehind(t *testing.T) {
	m := &commands{}
	m.says = func(line string) (string, error) {
		switch {
		case line == "xbps-query -l":
			return "ii xbps-0.59.2_3 The X Binary Package System\nii curl-8.9.0_1 Client\nii zsh-5.9_1 Shell\nii bash-5.3_2 Shell\n", nil
		case line == "xbps-install -u -n":
			return "xbps-0.60.7_1 update x86_64 https://repo.example.com 100 50\n", nil
		case strings.HasPrefix(line, "xbps-query -R -s"):
			return "[-] curl-8.10.1_1   Client\n[-] xbps-0.60.7_1   The X Binary Package System\n" +
				"[-] zsh-5.8_1        Shell\n[*] bash-5.3_2       Shell\n[-] nano-8.2_1       Editor\n", nil
		case strings.HasPrefix(line, "xbps-uhelper cmpver curl-"):
			return "", &errExit{Status: 255}
		case strings.HasPrefix(line, "xbps-uhelper cmpver zsh-"):
			return "", &errExit{Status: 1}
		}
		return "", nil
	}
	found, err := xbpsProvider{m}.Scan(context.Background())
	if got := changes(found); err != nil || !reflect.DeepEqual(got, []string{"curl 8.9.0_1 8.10.1_1", "xbps 0.59.2_3 0.60.7_1"}) {
		t.Errorf("got %q, %v; ran %q", got, err, m.ran)
	}
}

func TestXbpsUpdatesItselfFirst(t *testing.T) {
	m := &commands{}
	m.says = func(line string) (string, error) {
		if len(m.ran) == 1 {
			return "", errors.New("The 'xbps' package must be updated, please run `xbps-install -u xbps`")
		}
		return "", nil
	}
	err := xbpsProvider{m}.Apply(context.Background(), []model.Update{{Name: "curl"}})
	want := []string{"xbps-install -y -u curl", "xbps-install -y -u xbps", "xbps-install -y -u curl"}
	if err != nil || !reflect.DeepEqual(m.ran, want) {
		t.Errorf("ran %q: %v", m.ran, err)
	}
}

func TestEmergeAndAdvisories(t *testing.T) {
	found, odd := readEmerge("These are the packages that would be merged, in order:\n\n" +
		"[ebuild     U  ] dev-lang/python-3.11.5-r1 [3.11.4] USE=\"ssl\"\n" +
		"[ebuild     U  ] net-misc/curl-8.9.1:0::gentoo [8.9.0:0::gentoo]\n" +
		"[ebuild  N     ] dev-libs/new-1.0\n" +
		"[ebuild     UD ] sys-apps/down-1.0 [2.0]\n" +
		"[ebuild   R    ] sys-apps/again-1.0 [1.0]\n")
	want := []string{"dev-lang/python 3.11.4 3.11.5-r1", "net-misc/curl 8.9.0 8.9.1"}
	if got := changes(found); !reflect.DeepEqual(got, want) || odd.n != 0 {
		t.Fatalf("got %q, %d lines unread", got, odd.n)
	}
	markGlsa(found, "202401-01 [N] [remote  ] curl: several (flaws) ( net-misc/curl-8.9.0  ) CVE-2024-1,CVE-2024-2\n"+
		"202401-02 [U] [remote  ] Python ( dev-lang/python  ) CVE-2024-3\n")
	if found[0].Security || !found[1].Security || !reflect.DeepEqual(found[1].CVEs, []string{"CVE-2024-1", "CVE-2024-2"}) {
		t.Errorf("marked %+v", found)
	}
}

func TestSlackpkg(t *testing.T) {
	list := "Looking for packages to upgrade. Please wait... DONE\n\n" +
		"openssl-3.0.15-x86_64-1_slack15.0.txz\nopenssl-solibs-3.0.15-x86_64-1_slack15.0.txz\n\n" +
		"Total package(s): 2\n\nDo you wish to upgrade selected packages (Y/n)? n\n"
	m := &commands{says: func(line string) (string, error) {
		switch {
		case line == "ls /var/log/packages/":
			return "openssl-3.0.14-x86_64-1_slack15.0\nopenssl-solibs-3.0.14-x86_64-1_slack15.0\n", nil
		case strings.HasSuffix(line, "upgrade-all"):
			return list, nil
		}
		return "", nil
	}}
	p := slackpkgProvider{m}
	found, err := p.Scan(context.Background())
	want := []string{"openssl 3.0.14-1_slack15.0 3.0.15-1_slack15.0", "openssl-solibs 3.0.14-1_slack15.0 3.0.15-1_slack15.0"}
	if err != nil || !reflect.DeepEqual(changes(found), want) {
		t.Fatalf("got %q, %v", changes(found), err)
	}
	if err := p.Apply(context.Background(), found[:1]); err != nil {
		t.Fatal(err)
	}
	if last := m.ran[len(m.ran)-1]; last != "slackpkg -batch=on -default_answer=y upgrade openssl-3.0.15-x86_64-1_slack15.0" {
		t.Errorf("ran %q", last)
	}
	// With no mirror chosen slackpkg says so and ends without an error.
	list = "You do not have any mirror selected in /etc/slackpkg/mirrors\n"
	if _, err := p.Scan(context.Background()); err == nil {
		t.Error("a scan that listed nothing passed")
	}
}

// What a job asks of each of these comes out as the tool's own command.
func TestMoreSystemsRemoveAndPutBack(t *testing.T) {
	m := &commands{}
	ctx := context.Background()
	for _, p := range []interface {
		Remover
		downgrader
	}{openbsdPkgProvider{m}, pkginProvider{m}, xbpsProvider{m}, portageProvider{m}, slackpkgProvider{m}} {
		if _, err := p.Remove(ctx, Removal{Name: "-rf"}); err == nil {
			t.Errorf("%s: an option was taken for a name", p.Name())
		}
		p.Downgrade(ctx, Removal{Name: "curl", Version: "1.0"})
	}
	want := []string{"xbps-install -y -f curl-1.0", "emerge --ask=n --color=n --nospinner --oneshot =curl-1.0"}
	if !reflect.DeepEqual(m.ran, want) {
		t.Errorf("ran %q", m.ran)
	}
}
