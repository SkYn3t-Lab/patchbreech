// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// Devices that no agent can run on: network gear, storage servers,
// hypervisors and old Unix systems. An agent elsewhere signs in and asks
// what they run. Every kind here only reports: nothing is ever installed
// on one, and what is newer is said only where the device itself or its
// maker can be asked without an account.

// ApplianceKind is the one kind of update all of them report under.
const ApplianceKind = "appliance"

// ApplianceReportOnly is why nothing is installed on such a device.
const ApplianceReportOnly = "patchbreech only reports on this kind of device and installs nothing on it. Install the new release with the maker's own tools"

// ApplianceTypes are the values a targets file may give as "type" for a
// device that is reached over SSH, with what each is in words.
var ApplianceTypes = map[string]string{
	"ios": "Cisco IOS or IOS XE", "junos": "Juniper Junos", "routeros": "MikroTik RouterOS", "fortios": "Fortinet FortiOS",
	"esxi": "VMware ESXi", "dsm": "Synology DSM", "qts": "QNAP QTS", "unraid": "Unraid", "aix": "IBM AIX", "hpux": "HP-UX",
}

// NetworkGear are those whose sign-in gives the maker's own command line
// and no shell, so a command is sent to them as it is written.
var NetworkGear = map[string]bool{"ios": true, "junos": true, "routeros": true, "fortios": true}

// Appliance is a connection to such a device: it runs a command there and
// says what sort of device it is. depot and profile are ESXi's alone.
type Appliance interface {
	hostos.Executor
	Appliance() (kind, depot, profile string)
}

// Reading is what a device said about itself.
type Reading struct {
	Asset    *model.Asset
	Software []model.Package
	Update   *model.Update
	// Unknown says why nobody can say whether something newer exists.
	Unknown string
}

func init() { ReportOnlyKinds[ApplianceKind] = true }

type applianceProvider struct{ x hostos.Executor }

func (applianceProvider) Name() string { return ApplianceKind }

func (p applianceProvider) Present(context.Context) bool {
	_, ok := p.x.(Appliance)
	return ok
}

func (p applianceProvider) Scan(ctx context.Context) ([]model.Update, error) {
	a, ok := p.x.(Appliance)
	if !ok {
		return nil, nil
	}
	r, err := ReadAppliance(ctx, a)
	if err != nil {
		return nil, err
	}
	if r.Unknown != "" {
		return nil, errors.New(r.Unknown)
	}
	if r.Update != nil {
		return []model.Update{*r.Update}, nil
	}
	return nil, nil
}

// ApplianceProviders is the list of kinds looked at on such a device.
func ApplianceProviders(x Appliance) []Provider { return []Provider{applianceProvider{x}} }

// ReadAppliance asks a device what it is and what it runs. An error means
// that not even the version could be read.
func ReadAppliance(ctx context.Context, x Appliance) (Reading, error) {
	kind, depot, profile := x.Appliance()
	switch kind {
	case "ios":
		return readIOS(ctx, x)
	case "junos":
		return readJunos(ctx, x)
	case "routeros":
		return readRouterOS(ctx, x)
	case "fortios":
		return readFortiOS(ctx, x)
	case "esxi":
		return readESXi(ctx, x, depot, profile)
	case "dsm":
		return readDSM(ctx, x)
	case "qts":
		return readQTS(ctx, x)
	case "unraid":
		return readUnraid(ctx, x)
	case "aix":
		return readAIX(ctx, x)
	case "hpux":
		return readHPUX(ctx, x)
	}
	return Reading{}, fmt.Errorf("%q is not a type of device this program knows", kind)
}

// ask runs one command and gives a failure words of its own.
func ask(ctx context.Context, x hostos.Executor, name string, args ...string) (string, error) {
	out, err := x.Run(ctx, name, args...)
	if err != nil {
		return "", fmt.Errorf("the command %q did not work on this device (is it of the type the targets file says, and may this login run it?): %s", strings.Join(append([]string{name}, args...), " "), text.Clip(err.Error(), 200))
	}
	return strings.ReplaceAll(out, "\r", ""), nil
}

// notUnderstood is the answer to a command that ran and said something else
// than its documentation shows, which is what a command line says to a
// command it does not know or does not allow.
func notUnderstood(command, out string) error {
	return fmt.Errorf("the answer to %q was not understood, so what this device runs is not known. It began: %q", command, text.Clip(strings.TrimSpace(text.FirstLine(strings.TrimSpace(out))), 120))
}

func group1(re *regexp.Regexp, s string) string {
	if m := re.FindStringSubmatch(s); m != nil {
		return text.Clip(strings.TrimSpace(m[1]), 120)
	}
	return ""
}

func reading(maker, device, system, id, version, serial string) Reading {
	return Reading{
		Asset:    &model.Asset{Maker: maker, Model: device, Serial: serial, System: strings.TrimSpace(system + " " + version), SystemID: id, Version: version},
		Software: []model.Package{{Kind: ApplianceKind, Name: system, Version: version}},
	}
}

func newer(name, from, to string) *model.Update {
	return &model.Update{Provider: ApplianceKind, Name: name, Current: from, Target: to, Blocked: ApplianceReportOnly}
}

// "show version" as the real outputs in Cisco's own test repository have it
// (github.com/CiscoTestAutomation/genieparser, ShowVersion of ios and iosxe):
// "Cisco IOS XE Software, Version 16.06.05"; IOS XE 3 says "Cisco IOS
// Software, IOS-XE Software, ..., Version 03.06.07E"; IOS says "Cisco IOS
// Software, ..., Version 15.2(2)E8, ..." and before that "IOS (tm) ...,
// Version 12.2(18)SXF7, ...". The model stands before the memory, with and
// without the word processor.
var (
	iosXE     = regexp.MustCompile(`(?m)^Cisco IOS XE Software, Version (\S+)`)
	iosXE3    = regexp.MustCompile(`(?m)^Cisco IOS Software, IOS-XE Software,.*, Version ([^,\s]+)`)
	iosOld    = regexp.MustCompile(`(?m)^(?:Cisco IOS Software|(?:Cisco )?IOS \(tm\)).*, (?:Experimental )?Version ([^,\s]+)`)
	iosModel  = regexp.MustCompile(`(?m)^(?:[Cc]isco|Allen-Bradley) (\S+) .*with .*bytes of (?:physical )?memory`)
	iosSerial = regexp.MustCompile(`(?m)^Processor board ID (\S+)`)
)

func readIOS(ctx context.Context, x hostos.Executor) (Reading, error) {
	out, err := ask(ctx, x, "show", "version")
	if err != nil {
		return Reading{}, err
	}
	system, version := "Cisco IOS XE", group1(iosXE, out)
	if version == "" {
		version = group1(iosXE3, out)
	}
	if version == "" {
		system, version = "Cisco IOS", group1(iosOld, out)
	}
	if version == "" {
		return Reading{}, notUnderstood("show version", out)
	}
	r := reading("Cisco", group1(iosModel, out), system, "ios", version, group1(iosSerial, out))
	r.Unknown = "Nobody here can say whether anything newer than " + system + " " + version + " exists: Cisco tells that only to registered accounts (its openVuln API needs a registered key, which patchbreech does not use)."
	return r, nil
}

// "show version" as Juniper's CLI reference shows it: "Hostname:", "Model:"
// and, on releases that print it, "Junos:"; older ones give the release in
// brackets after the names of the packages.
var (
	junosModel = regexp.MustCompile(`(?m)^Model: (\S+)`)
	junosNew   = regexp.MustCompile(`(?m)^Junos: (\S+)`)
	junosOld   = regexp.MustCompile(`(?m)^JUNOS .*\[([0-9][^\]\s]*)\]`)
)

func readJunos(ctx context.Context, x hostos.Executor) (Reading, error) {
	out, err := ask(ctx, x, "show", "version")
	if err != nil {
		return Reading{}, err
	}
	version := group1(junosNew, out)
	if version == "" {
		version = group1(junosOld, out)
	}
	if version == "" {
		return Reading{}, notUnderstood("show version", out)
	}
	r := reading("Juniper", group1(junosModel, out), "Junos", "junos", version, "")
	r.Unknown = "Nobody here can say whether anything newer than Junos " + version + " exists: Juniper publishes its releases only to signed-in accounts."
	return r, nil
}

// "get system status" as Fortinet shows it: "Version: FortiGate-100E
// v7.2.9,build1688,240813 (GA.M)" and "Serial-Number: ...".
var (
	fortiVersion = regexp.MustCompile(`(?m)^Version:\s+(\S+)\s+v([0-9][0-9.]*),build(\d+)`)
	fortiSerial  = regexp.MustCompile(`(?m)^Serial-Number:\s+(\S+)`)
)

func readFortiOS(ctx context.Context, x hostos.Executor) (Reading, error) {
	out, err := ask(ctx, x, "get", "system", "status")
	if err != nil {
		return Reading{}, err
	}
	m := fortiVersion.FindStringSubmatch(out)
	if m == nil {
		return Reading{}, notUnderstood("get system status", out)
	}
	version := m[2] + " build " + m[3]
	r := reading("Fortinet", text.Clip(m[1], 120), "FortiOS", "fortios", version, group1(fortiSerial, out))
	r.Unknown = "Nobody here can say whether anything newer than FortiOS " + version + " exists: Fortinet publishes its releases only to signed-in accounts."
	return r, nil
}

// RouterOS's own manual (Resource; Upgrade): "/system/resource/print" lists
// "version: 7.11.2 (stable)" and "board-name: ...";
// "/system/package/update/check-for-updates" asks MikroTik's server and
// lists channel, installed-version, latest-version and status. The statuses
// are "New version is available", "System is already up to date" and ones
// that begin "ERROR:". While it asks it prints more than one block, so the
// last value of each counts.
var (
	rosVersion = regexp.MustCompile(`(?m)^\s*version: ([0-9][0-9a-z.]*)`)
	rosBoard   = regexp.MustCompile(`(?m)^\s*board-name: (.+)$`)
	rosRelease = regexp.MustCompile(`^[0-9][0-9a-z.]*$`)
)

func readRouterOS(ctx context.Context, x hostos.Executor) (Reading, error) {
	out, err := ask(ctx, x, "/system/resource/print")
	if err != nil {
		return Reading{}, err
	}
	version := group1(rosVersion, out)
	if version == "" {
		return Reading{}, notUnderstood("/system/resource/print", out)
	}
	r := reading("MikroTik", group1(rosBoard, out), "RouterOS", "routeros", version, "")
	out, err = ask(ctx, x, "/system/package/update/check-for-updates")
	if err != nil {
		r.Unknown = "Whether anything newer than RouterOS " + version + " exists is not known: " + err.Error()
		return r, nil
	}
	last := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if k, v, ok := strings.Cut(line, ":"); ok {
			last[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	latest, status := last["latest-version"], last["status"]
	switch {
	case status == "System is already up to date":
	case status == "New version is available" && rosRelease.MatchString(latest):
		// A channel can offer an older release than the one installed, which
		// is no update.
		if latest != version && !openwrtLess(latest, version) {
			r.Update = newer("RouterOS", version, latest)
		}
	default:
		if status == "" {
			status = text.FirstLine(strings.TrimSpace(out))
		}
		r.Unknown = "Whether anything newer than RouterOS " + version + " exists is not known. The router's own check answered: " + text.Clip(status, 160)
	}
	return r, nil
}

// ESXi: "vmware -v" prints "VMware ESXi 8.0.3 build-24022510". The image
// profile and the dry run are from the ESXCLI reference, namespace
// "software": "software profile get", and "software profile update
// --dry-run", which reports what would be done and changes nothing. Its
// result lists "Reboot Required:", "VIBs Installed:" and "VIBs Removed:"
// (Broadcom knowledge article 415302).
var (
	esxiVersion = regexp.MustCompile(`(?m)^VMware ESXi (\S+) build-(\d+)`)
	esxiProfile = regexp.MustCompile(`(?m)^\s*Name: (.+)$`)
	esxiReboot  = regexp.MustCompile(`(?m)^\s*Reboot Required: (\S+)`)
	esxiVIBs    = regexp.MustCompile(`(?m)^\s*VIBs Installed:(.*)$`)
)

func readESXi(ctx context.Context, x hostos.Executor, depot, profile string) (Reading, error) {
	out, err := ask(ctx, x, "vmware", "-v")
	if err != nil {
		return Reading{}, err
	}
	m := esxiVersion.FindStringSubmatch(out)
	if m == nil {
		return Reading{}, notUnderstood("vmware -v", out)
	}
	version := m[1] + " build " + m[2]
	r := reading("", "", "VMware ESXi", "esxi", version, "")
	have := ""
	if out, err := ask(ctx, x, "esxcli", "software", "profile", "get"); err == nil {
		if have = group1(esxiProfile, out); have != "" {
			r.Software = append(r.Software, model.Package{Kind: ApplianceKind, Name: "image profile", Version: have})
		}
	}
	if depot == "" || profile == "" {
		r.Unknown = "Whether anything newer than VMware ESXi " + version + " exists is not known: the targets file names no depot and image profile to compare with (\"depot\" and \"profile\")."
		return r, nil
	}
	out, err = ask(ctx, x, "esxcli", "software", "profile", "update", "--dry-run", "-d", depot, "-p", profile)
	if err != nil {
		r.Unknown = "What the image profile " + profile + " would change is not known: " + err.Error()
		return r, nil
	}
	installs := esxiVIBs.FindStringSubmatch(out)
	switch {
	case installs == nil:
		r.Unknown = "What the image profile " + profile + " would change is not known: " + notUnderstood("esxcli software profile update --dry-run", out).Error()
	case strings.TrimSpace(installs[1]) != "":
		u := newer("ESXi image profile", have, text.Clip(profile, 200))
		if u.Current == "" {
			u.Current = version
		}
		switch group1(esxiReboot, out) {
		case "true":
			u.Restart = "always"
		case "false":
			u.Restart = "never"
		}
		r.Update = u
	}
	return r, nil
}

// DSM keeps its own version as productversion, buildnumber and
// smallfixnumber: Synology's own build scripts read those names
// (github.com/SynologyOpenSource/pkgscripts-ng, include/check). That the file
// is /etc.defaults/VERSION is in no document of Synology's; owners show it on
// Synology's community pages.
var (
	dsmProduct = regexp.MustCompile(`(?m)^productversion="([0-9.]+)"`)
	dsmBuild   = regexp.MustCompile(`(?m)^buildnumber="(\d+)"`)
	dsmFix     = regexp.MustCompile(`(?m)^smallfixnumber="(\d+)"`)
)

func readDSM(ctx context.Context, x hostos.Executor) (Reading, error) {
	out, err := ask(ctx, x, "cat", "/etc.defaults/VERSION")
	if err != nil {
		return Reading{}, err
	}
	version, build := group1(dsmProduct, out), group1(dsmBuild, out)
	if version == "" || build == "" {
		return Reading{}, notUnderstood("cat /etc.defaults/VERSION", out)
	}
	version += "-" + build
	if fix := group1(dsmFix, out); fix != "" && fix != "0" {
		version += " Update " + fix
	}
	r := reading("Synology", "", "DSM", "dsm", version, "")
	r.Unknown = "Nobody here can say whether anything newer than DSM " + version + " exists: Synology publishes no list of releases that a program can read. Look in DSM's own Update page."
	return r, nil
}

// getcfg is how QNAP's own development kit (QDK) reads QTS's settings
// files. That the version is under System, Version is in no document of
// QNAP's; owners show it on QNAP's community pages. No file is named, since
// QuTS hero keeps the setting in another one than QTS.
func readQTS(ctx context.Context, x hostos.Executor) (Reading, error) {
	get := func(key string) (string, error) {
		out, err := ask(ctx, x, "getcfg", "System", key)
		return text.Clip(strings.TrimSpace(out), 120), err
	}
	version, err := get("Version")
	if err != nil {
		return Reading{}, err
	}
	if version == "" || version[0] < '0' || version[0] > '9' {
		return Reading{}, notUnderstood("getcfg System Version", version)
	}
	if build, err := get("Build Number"); err == nil && build != "" {
		version += " build " + build
	}
	device, _ := get("Model")
	r := reading("QNAP", device, "QTS", "qts", version, "")
	r.Unknown = "Nobody here can say whether anything newer than QTS " + version + " exists: QNAP publishes no list of releases that patchbreech can read. Look in QTS's own Firmware Update page."
	return r, nil
}

// /etc/unraid-version is what Unraid's own web interface reads: version="6.8.3".
var unraidVersion = regexp.MustCompile(`(?m)^version="([0-9][^"]*)"`)

func readUnraid(ctx context.Context, x hostos.Executor) (Reading, error) {
	out, err := ask(ctx, x, "cat", "/etc/unraid-version")
	if err != nil {
		return Reading{}, err
	}
	version := group1(unraidVersion, out)
	if version == "" {
		return Reading{}, notUnderstood("cat /etc/unraid-version", out)
	}
	r := reading("", "", "Unraid", "unraid", version, "")
	r.Unknown = "Nobody here can say whether anything newer than Unraid " + version + " exists: patchbreech has no documented list of Unraid releases to read. Look in Unraid's own Tools, Update OS."
	return r, nil
}

// AIX: "oslevel -s" prints the level as 7200-05-03-2148, and "instfix -icq"
// a line for each fix and fileset, Keyword:Fileset:ReqLevel:InstLevel:Status:
// Abstract, where the status is = or + for one that is there, - for one below
// the level and ! for one not installed (IBM's own Ansible modules,
// github.com/IBM/ansible-power-aix, lpp_facts.py and emgr.py).
var aixLevel = regexp.MustCompile(`(?m)^(\d{4}-\d\d-\d\d-\d{4})\s*$`)

// aixFixes says of each fix whether all of it is there, in the order listed.
func aixFixes(out string) []model.Package {
	var list []model.Package
	at := map[string]int{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.SplitN(line, ":", 6)
		if len(f) < 6 || strings.TrimSpace(f[0]) == "" || !strings.Contains("=+-!", strings.TrimSpace(f[4])) || strings.TrimSpace(f[4]) == "" {
			continue
		}
		name := text.Clip(strings.TrimSpace(f[0]), 120)
		i, known := at[name]
		if !known {
			if len(list) == 2000 {
				break
			}
			i = len(list)
			at[name] = i
			list = append(list, model.Package{Kind: ApplianceKind, Name: name, Version: "installed"})
		}
		if s := strings.TrimSpace(f[4]); s == "-" || s == "!" {
			list[i].Version = "incomplete"
		}
	}
	return list
}

func readAIX(ctx context.Context, x hostos.Executor) (Reading, error) {
	out, err := ask(ctx, x, "oslevel", "-s")
	if err != nil {
		return Reading{}, err
	}
	version := group1(aixLevel, out)
	if version == "" {
		return Reading{}, notUnderstood("oslevel -s", out)
	}
	r := reading("IBM", "", "AIX", "aix", version, "")
	if out, err := ask(ctx, x, "instfix", "-icq"); err == nil {
		r.Software = append(r.Software, aixFixes(out)...)
	}
	r.Unknown = "Nobody here can say whether anything newer than AIX " + version + " exists: patchbreech does not ask IBM's Fix Central. On the machine, \"suma -x -a Action=Preview -a RqType=Latest\" lists what IBM would send."
	return r, nil
}

// HP-UX: "uname -r" prints the release as B.11.31, and "swlist -l bundle"
// lists each bundle with its revision and description, after lines that
// begin with "#". HPE's manual pages could not be read; owners show these
// outputs on HPE's community pages.
var (
	hpuxRelease = regexp.MustCompile(`^[A-Z]\.\d\d\.\d\d$`)
	hpuxBundle  = regexp.MustCompile(`(?m)^\s+(\S+)\s+([A-Z]\.\S+)\s`)
)

func readHPUX(ctx context.Context, x hostos.Executor) (Reading, error) {
	out, err := ask(ctx, x, "uname", "-r")
	if err != nil {
		return Reading{}, err
	}
	version := strings.TrimSpace(out)
	if !hpuxRelease.MatchString(version) {
		return Reading{}, notUnderstood("uname -r", out)
	}
	r := reading("HPE", "", "HP-UX", "hpux", version, "")
	if out, err := ask(ctx, x, "swlist", "-l", "bundle"); err == nil {
		for _, m := range hpuxBundle.FindAllStringSubmatch(out, 2000) {
			r.Software = append(r.Software, model.Package{Kind: ApplianceKind, Name: text.Clip(m[1], 120), Version: text.Clip(m[2], 64)})
		}
	}
	r.Unknown = "Nobody here can say whether anything newer than what this HP-UX " + version + " machine has exists: HPE gives patches only to signed-in accounts with a support contract."
	return r, nil
}

// WindowsInventory reads what a Windows machine is and has installed,
// through a connection to it: the same script the agent runs on itself.
func WindowsInventory(ctx context.Context, x hostos.Executor) (*model.Asset, []model.Package, error) {
	out, err := hostos.Powershell(ctx, x, inventoryPowerShell)
	if err != nil {
		return nil, nil, err
	}
	a, software := parseInventory(out)
	return a, software, nil
}

// FarWindows is a connection to a Windows machine elsewhere.
type FarWindows interface{ FarWindows() }

// WindowsReportOnly is why nothing is installed over such a connection.
const WindowsReportOnly = "patchbreech only reports on a machine it reaches over WinRM and installs nothing on it: Windows does not let updates be installed over a remote sign-in. Install an agent on it to have them installed"

type reportOnly struct{ Provider }

func (p reportOnly) Scan(ctx context.Context) ([]model.Update, error) {
	found, err := p.Provider.Scan(ctx)
	for i := range found {
		found[i].Blocked = WindowsReportOnly
	}
	return found, err
}

// FarWindowsProviders are Windows Update's three kinds, asked through x.
// Each is wrapped so that it has a scan and nothing that installs.
func FarWindowsProviders(x hostos.Executor) []Provider {
	a, b, c := windowsUpdateKinds(x, "")
	return []Provider{reportOnly{a}, reportOnly{b}, reportOnly{c}}
}
