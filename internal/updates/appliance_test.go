// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

// fakeDevice answers commands with what the maker's documentation prints.
type fakeDevice struct {
	kind, depot, profile string
	answers              map[string]string
	ran                  []string
}

func (f *fakeDevice) Appliance() (string, string, string) { return f.kind, f.depot, f.profile }

func (f *fakeDevice) Run(_ context.Context, name string, args ...string) (string, error) {
	line := strings.Join(append([]string{name}, args...), " ")
	f.ran = append(f.ran, line)
	if out, ok := f.answers[line]; ok {
		return out, nil
	}
	return "", errors.New("command not found")
}

// The outputs below follow, in order: the outputs in Cisco's own test
// repository, genieparser ("show version"); Juniper's CLI reference ("show version");
// MikroTik's manual ("Resource", "Upgrade"); Fortinet's "get system status";
// VMware's ESXCLI reference and Broadcom article 415302; QNAP's QDK for
// getcfg; Unraid's web interface for /etc/unraid-version; IBM's Ansible
// modules for oslevel and instfix; HP-UX's swlist. Models and serial numbers are made up.
var fakeAnswers = map[string]map[string]string{
	"ios":   {"show version": "Cisco IOS XE Software, Version 16.09.04\nCisco IOS Software [Fuji], Catalyst L3 Switch Software (CAT9K_IOSXE), Version 16.9.4, RELEASE SOFTWARE (fc2)\ncisco C9300-24U (X86) processor with 1415813K/6147K bytes of memory.\nProcessor board ID FOC00000000\n"},
	"junos": {"show version": "Hostname: mx480-a\nModel: mx480\nFamily: junos\nJunos: 24.4R1.9\nJUNOS OS Kernel 64-bit  [20241104.1ed86e6_builder_bsd15_244]\n"},
	"routeros": {
		"/system/resource/print":                   "                   uptime: 2h31m3s\r\n                  version: 7.11.2 (stable)\r\n               board-name: hAP ax lite LTE6\r\n",
		"/system/package/update/check-for-updates": "  channel: stable\r\n  installed-version: 7.11.2\r\n  status: finding out latest version...\r\n\r\n  channel: stable\r\n  installed-version: 7.11.2\r\n  latest-version: 7.11.3\r\n  status: New version is available\r\n",
	},
	"fortios": {"get system status": "Version: FortiGate-100E v7.2.9,build1688,240813 (GA.M)\nSecurity Level: 2\nSerial-Number: FG100E0000000000\nHostname: host1\n"},
	"esxi": {
		"vmware -v":                   "VMware ESXi 8.0.3 build-24022510\n",
		"esxcli software profile get": "(Updated) ESXi-8.0U3-standard\n   Name: (Updated) ESXi-8.0U3-standard\n   Vendor: VMware, Inc.\n",
		"esxcli software profile update --dry-run -d /vmfs/depot.zip -p ESXi-8.0U3b-standard": "Update Result\n   Message: Dryrun only, host not changed. The following installers will be applied: [BootBankInstaller]\n   Reboot Required: true\n   VIBs Installed: VMware_bootbank_esx-base_8.0.3-0.35.24280767\n   VIBs Removed: VMware_bootbank_esx-base_8.0.3-0.0.24022510\n   VIBs Skipped:\n",
	},
	"dsm":    {"cat /etc.defaults/VERSION": "majorversion=\"7\"\nproductversion=\"7.4.1\"\nbuildnumber=\"90080\"\nsmallfixnumber=\"1\"\n"},
	"qts":    {"getcfg System Version": "5.2.1\n", "getcfg System Build Number": "20240930\n", "getcfg System Model": "TS-000\n"},
	"unraid": {"cat /etc/unraid-version": "version=\"6.8.3\"\n"},
	"aix":    {"oslevel -s": "7200-05-03-2148\n", "instfix -icq": "#Keyword:Fileset:ReqLevel:InstLevel:Status:Abstract\nIV00001:bos.example.one:7.2.1.0:7.2.5.1:+:FIRST: WITH A COLON\nIV00001:bos.example.two:7.2.1.0:7.2.1.0:=:FIRST: WITH A COLON\nIV00002:bos.example.one:7.2.6.0:7.2.5.1:-:SECOND\nIV00002:bos.example.two:7.2.1.0:7.2.1.0:=:SECOND\n"},
	"hpux":   {"uname -r": "B.11.31\n", "swlist -l bundle": "# Initializing...\n# Contacting target \"host1\"...\n#\n  HPUX11i-DC-OE    B.11.31.1103   HP-UX Data Center Operating Environment\n"},
}

func TestEveryTypeOfDeviceIsReadAndNothingIsEverInstalled(t *testing.T) {
	want := map[string]struct{ version, update string }{
		"ios": {"16.09.04", ""}, "junos": {"24.4R1.9", ""}, "routeros": {"7.11.2", "7.11.3"}, "fortios": {"7.2.9 build 1688", ""},
		"esxi": {"8.0.3 build 24022510", "ESXi-8.0U3b-standard"}, "dsm": {"7.4.1-90080 Update 1", ""}, "qts": {"5.2.1 build 20240930", ""},
		"unraid": {"6.8.3", ""}, "aix": {"7200-05-03-2148", ""}, "hpux": {"B.11.31", ""},
	}
	if len(want) != len(ApplianceTypes) {
		t.Fatalf("%d types are tested of %d", len(want), len(ApplianceTypes))
	}
	for kind, w := range want {
		d := &fakeDevice{kind: kind, answers: fakeAnswers[kind]}
		if kind == "esxi" {
			d.depot, d.profile = "/vmfs/depot.zip", "ESXi-8.0U3b-standard"
		}
		r, err := ReadAppliance(context.Background(), d)
		if err != nil {
			t.Errorf("%s: %v", kind, err)
			continue
		}
		if r.Asset.Version != w.version {
			t.Errorf("%s: version %q, want %q", kind, r.Asset.Version, w.version)
		}
		switch {
		case w.update == "" && r.Update != nil:
			t.Errorf("%s: told of %s", kind, r.Update.Target)
		case w.update != "" && (r.Update == nil || r.Update.Target != w.update || r.Update.Blocked == ""):
			t.Errorf("%s: update %+v, want %s, held back", kind, r.Update, w.update)
		}
		// Either something newer was found out, or it is said why not.
		if known := kind == "routeros" || kind == "esxi"; known != (r.Unknown == "") {
			t.Errorf("%s: unknown %q", kind, r.Unknown)
		}
		for _, line := range d.ran {
			if strings.Contains(line, "install") && !strings.HasPrefix(line, "instfix -icq") || strings.Contains(line, "update ") && !strings.Contains(line, "--dry-run") {
				t.Errorf("%s ran %q", kind, line)
			}
		}
	}
}

func TestEveryGenerationOfCiscoIsRead(t *testing.T) {
	for _, c := range []struct{ out, system, model string }{
		{"Cisco IOS XE Software, Version 16.06.05\nCisco IOS Software [Everest], ISR Software (X86_64_LINUX_IOSD-UNIVERSALK9-M), Version 16.6.5, RELEASE SOFTWARE (fc3)\ncisco ISR4451-X/K9 (2RU) processor with 1795979K/6147K bytes of memory.\n", "Cisco IOS XE 16.06.05", "ISR4451-X/K9"},
		{"Cisco IOS Software, IOS-XE Software, Catalyst L3 Switch Software (CAT3K_CAA-UNIVERSALK9-M), Version 03.06.07E RELEASE SOFTWARE (fc3)\ncisco WS-C3650-48PD (MIPS) processor with 4194304K bytes of physical memory.\n", "Cisco IOS XE 03.06.07E", "WS-C3650-48PD"},
		{"Cisco IOS Software, C1900 Software (C1900-UNIVERSALK9-M), Version 15.1(4)M8, RELEASE SOFTWARE (fc2)\nCisco CISCO1941/K9 (revision 1.0) with 491520K/32768K bytes of memory.\n", "Cisco IOS 15.1(4)M8", "CISCO1941/K9"},
		{"Cisco Internetwork Operating System Software \nIOS (tm) s72033_rp Software (s72033_rp-ADVENTERPRISEK9_WAN-M), Version 12.2(18)SXF7, RELEASE SOFTWARE (fc1)\ncisco WS-C6503-E (R7000) processor (revision 1.4) with 983008K/65536K bytes of memory.\n", "Cisco IOS 12.2(18)SXF7", "WS-C6503-E"},
	} {
		r, err := ReadAppliance(context.Background(), &fakeDevice{kind: "ios", answers: map[string]string{"show version": c.out}})
		if err != nil || r.Asset.System != c.system || r.Asset.Model != c.model {
			t.Errorf("want %s on %s, got %+v %v", c.system, c.model, r.Asset, err)
		}
	}
}

func TestAFixOfAIXIsWholeOnlyWithAllItsFilesets(t *testing.T) {
	got := aixFixes(fakeAnswers["aix"]["instfix -icq"])
	if len(got) != 2 || got[0].Name != "IV00001" || got[0].Version != "installed" || got[1].Name != "IV00002" || got[1].Version != "incomplete" {
		t.Errorf("%+v", got)
	}
}

func TestADeviceThatSaysSomethingElseIsNotCalledUpToDate(t *testing.T) {
	for kind := range ApplianceTypes {
		// Missing altogether.
		if r, err := ReadAppliance(context.Background(), &fakeDevice{kind: kind}); err == nil {
			t.Errorf("%s: a missing command read as %+v", kind, r)
		}
		// Refused in the way command lines refuse: words and a good status.
		refused := map[string]string{}
		for command := range fakeAnswers[kind] {
			refused[command] = "% Invalid input detected\n"
		}
		if r, err := ReadAppliance(context.Background(), &fakeDevice{kind: kind, answers: refused}); err == nil {
			t.Errorf("%s: a refusal read as %+v", kind, r.Asset)
		}
	}
}

func TestRouterOSIsOnlyUpToDateWhenItSaysSo(t *testing.T) {
	for _, c := range []struct {
		check   string
		update  bool
		unknown bool
	}{
		{"status: System is already up to date\n", false, false},
		{"latest-version: 7.11.2\nstatus: ERROR: could not resolve dns name\n", false, true},
		{"not enough permissions (9)\n", false, true},
		{"", false, true},
		// The long-term channel can offer an older release.
		{"latest-version: 7.10.9\nstatus: New version is available\n", false, false},
		{"latest-version: 7.12\nstatus: New version is available\n", true, false},
	} {
		d := &fakeDevice{kind: "routeros", answers: map[string]string{"/system/resource/print": "version: 7.11.2 (stable)\n", "/system/package/update/check-for-updates": c.check}}
		r, err := ReadAppliance(context.Background(), d)
		if err != nil || (r.Update != nil) != c.update || (r.Unknown != "") != c.unknown {
			t.Errorf("%q: update %v, unknown %q, %v", c.check, r.Update, r.Unknown, err)
		}
	}
}

func TestESXiWithoutADepotOrWithNothingToInstall(t *testing.T) {
	d := &fakeDevice{kind: "esxi", answers: fakeAnswers["esxi"]}
	r, err := ReadAppliance(context.Background(), d)
	if err != nil || r.Update != nil || !strings.Contains(r.Unknown, "depot") || slices.ContainsFunc(d.ran, func(s string) bool { return strings.Contains(s, "update") }) {
		t.Errorf("%+v %v %v", r, err, d.ran)
	}
	d = &fakeDevice{kind: "esxi", depot: "d", profile: "p", answers: map[string]string{"vmware -v": "VMware ESXi 8.0.3 build-24022510\n", "esxcli software profile update --dry-run -d d -p p": "Update Result\n   Reboot Required: false\n   VIBs Installed: \n   VIBs Removed: \n"}}
	if r, err = ReadAppliance(context.Background(), d); err != nil || r.Update != nil || r.Unknown != "" {
		t.Errorf("%+v %v", r, err)
	}
}

func TestTheApplianceKindIsOnlyForADevice(t *testing.T) {
	for _, p := range Providers("", Options{}, "") {
		if p.Name() == ApplianceKind && p.Present(context.Background()) {
			t.Error("this machine reads as a device")
		}
	}
	found, err := ApplianceProviders(&fakeDevice{kind: "routeros", answers: fakeAnswers["routeros"]})[0].Scan(context.Background())
	if err != nil || len(found) != 1 || found[0].Blocked != ApplianceReportOnly {
		t.Errorf("%+v %v", found, err)
	}
	for _, p := range FarWindowsProviders(&fakeDevice{}) {
		if _, installs := p.(interface{ Apply(context.Context) error }); installs {
			t.Errorf("%s can install over WinRM", p.Name())
		}
		if _, ok := p.(reportOnly); !ok {
			t.Errorf("%s is not wrapped", p.Name())
		}
	}
}
