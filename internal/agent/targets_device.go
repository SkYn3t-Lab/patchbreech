// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package agent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
	"github.com/SkYn3t-Lab/patchbreech/internal/version"
)

// Targets that are only reported on: a device with a "type" reached over
// SSH, one asked over SNMP, and a Windows machine reached over WinRM.

// reportOnlyTarget says the target is one of those.
func (t Target) reportOnlyTarget() bool {
	return t.Type != "" || t.SNMP != "" || t.WinRM != "" || t.managed()
}

// check says what is wrong with a target's description, or nothing.
func (t Target) check() error {
	if t.managed() {
		return t.checkManaged()
	}
	ways := 0
	for _, w := range []string{t.SSH, t.SNMP, t.WinRM} {
		if w != "" {
			ways++
		}
	}
	switch {
	case t.Name == "":
		return errors.New("every target needs a name")
	case ways != 1:
		return fmt.Errorf("%s: give exactly one of \"ssh\", \"snmp\" and \"winrm\"", t.Name)
	case t.SSH != "" && !strings.Contains(t.SSH, "@"):
		return fmt.Errorf("%s: an ssh login has the form user@host, such as admin@192.0.2.1", t.Name)
	case t.Type != "" && t.SSH == "":
		return fmt.Errorf("%s: \"type\" goes with \"ssh\" alone", t.Name)
	case t.Type != "" && updates.ApplianceTypes[t.Type] == "":
		return fmt.Errorf("%s: \"type\" is %q; it must be one of %s", t.Name, t.Type, strings.Join(text.SortedKeys(updates.ApplianceTypes), ", "))
	case (t.Depot != "" || t.Profile != "") && t.Type != "esxi":
		return fmt.Errorf("%s: \"depot\" and \"profile\" are for the type esxi alone", t.Name)
	case (t.Depot == "") != (t.Profile == ""):
		return fmt.Errorf("%s: \"depot\" and \"profile\" go together", t.Name)
	case strings.HasPrefix(t.Depot, "-") || strings.HasPrefix(t.Profile, "-"):
		return fmt.Errorf("%s: \"depot\" and \"profile\" cannot begin with a dash", t.Name)
	case t.reportOnlyTarget() && t.AllowReboot:
		return fmt.Errorf("%s: patchbreech does not restart a device it only reports on, so \"allow_reboot\" cannot be set", t.Name)
	}
	if t.SNMP != "" {
		switch {
		case t.SNMPVersion == "2c":
			if t.CommunityFile == "" {
				return fmt.Errorf("%s: SNMP version 2c needs \"community_file\"", t.Name)
			}
		case t.SNMPVersion != "" && t.SNMPVersion != "3":
			return fmt.Errorf("%s: \"snmp_version\" is 3, or 2c", t.Name)
		case t.CommunityFile != "":
			return fmt.Errorf("%s: a community is used only with \"snmp_version\": \"2c\"", t.Name)
		case t.User == "" || t.PasswordFile == "":
			return fmt.Errorf("%s: SNMP version 3 needs \"user\" and \"password_file\"", t.Name)
		case t.Auth != "" && snmpAuths[t.Auth].new == nil:
			return fmt.Errorf("%s: \"auth\" is %s", t.Name, strings.Join(text.SortedKeys(snmpAuths), ", "))
		}
	}
	if t.WinRM != "" {
		cert := t.Cert != "" || t.Key != ""
		switch {
		case cert && (t.Cert == "" || t.Key == ""):
			return fmt.Errorf("%s: a certificate sign-in needs both \"cert\" and \"key\"", t.Name)
		case cert == (t.PasswordFile != ""):
			return fmt.Errorf("%s: sign in with \"password_file\", or with \"cert\" and \"key\", one of the two", t.Name)
		case !cert && t.User == "":
			return fmt.Errorf("%s: a password sign-in needs \"user\"", t.Name)
		}
	}
	return nil
}

func secretFile(what, path string) (string, error) {
	s, _, err := hostos.SecretFrom(what, "password_file", "", path, nil)
	return s, err
}

// deviceMost is the most read from a device's answer to one command.
const deviceMost = 2 << 20

type capped struct {
	bytes.Buffer
	cut bool
}

func (c *capped) Write(p []byte) (int, error) {
	if room := deviceMost - c.Len(); len(p) > room {
		c.cut = true
		c.Buffer.Write(p[:max(room, 0)])
	} else {
		c.Buffer.Write(p)
	}
	return len(p), nil
}

// appliance is a device with a "type", reached over SSH.
type appliance struct{ SSH }

func (a appliance) Appliance() (string, string, string) { return a.t.Type, a.t.Depot, a.t.Profile }

// line is what is sent. Network gear gets the command as it is written,
// since it has no shell to quote for; the words are this program's own.
func (a appliance) line(name string, args []string) string {
	if updates.NetworkGear[a.t.Type] {
		return strings.Join(append([]string{name}, args...), " ")
	}
	return a.command(name, args...)
}

func (a appliance) Run(ctx context.Context, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ssh", append(a.base(), a.line(name, args))...)
	var out, said capped
	cmd.Stdout, cmd.Stderr = &out, &said
	start := time.Now()
	err := cmd.Run()
	hostos.LogCommand(a.t.Name, name, args, start, err, said.String())
	switch {
	case out.cut:
		return "", fmt.Errorf("%s printed more than %d bytes, which is more than is read", a.t.Name, deviceMost)
	case err != nil:
		return out.String(), fmt.Errorf("%w: %s", err, text.FirstLine(strings.TrimSpace(said.String())))
	}
	return out.String(), nil
}

const reportOnlyScript = "Scripts are not run on this device: patchbreech only reports on it."

// reportHost is what a job sent to a device that is only reported on is
// carried out with: nothing on it installs.
func reportHost(t Target) updates.Host {
	h := updates.Host{
		Name: t.Name,
		Script: func(context.Context, string, string) (int, string) {
			return 1, reportOnlyScript
		},
		Software:    func(context.Context) []model.Package { return nil },
		NeedsReboot: func(context.Context) bool { return false },
	}
	switch {
	case t.Type != "":
		h.List = updates.ApplianceProviders(appliance{SSH{t}})
	case t.WinRM != "":
		if w, err := newWinRM(t); err == nil {
			h.List = updates.FarWindowsProviders(w)
		}
	}
	return h
}

// scanReportOnly reports on such a device.
func scanReportOnly(ctx context.Context, t Target, caps model.Caps) model.TargetReport {
	r := model.Report{Hostname: t.Name, Agent: version.Version, Updates: []model.Update{}, Errors: map[string]string{}}
	switch {
	case t.Type != "":
		scanAppliance(ctx, t.Type, appliance{SSH{t}}, &r)
	case t.SNMP != "":
		scanSNMP(ctx, t, &r)
	default:
		scanWinRM(ctx, t, &r)
	}
	return model.TargetReport{Name: t.Name, Caps: model.Caps{}, Report: r}
}

func scanAppliance(ctx context.Context, kind string, x updates.Appliance, r *model.Report) {
	r.OS = kind
	got, err := updates.ReadAppliance(ctx, x)
	if err != nil {
		r.Errors["connection"] = err.Error()
		return
	}
	r.Providers = []string{updates.ApplianceKind}
	r.Asset, r.Software = got.Asset, got.Software
	if got.Update != nil {
		r.Updates = append(r.Updates, *got.Update)
	}
	if got.Unknown != "" {
		r.Errors[updates.ApplianceKind] = got.Unknown
	}
}

func scanSNMP(ctx context.Context, t Target, r *model.Report) {
	fail := func(err error) { r.Errors["connection"] = err.Error() }
	l := snmpLogin{user: t.User}
	var err error
	if t.SNMPVersion == "2c" {
		if l.community, err = secretFile("the SNMP community of "+t.Name, t.CommunityFile); err != nil {
			fail(err)
			return
		}
	} else {
		l.auth = snmpAuths["sha256"]
		if t.Auth != "" {
			l.auth = snmpAuths[t.Auth]
		}
		if l.password, err = secretFile("the SNMP password of "+t.Name, t.PasswordFile); err != nil {
			fail(err)
			return
		}
		if t.PrivacyFile != "" {
			if l.privacy, err = secretFile("the SNMP privacy password of "+t.Name, t.PrivacyFile); err != nil {
				fail(err)
				return
			}
		}
	}
	address := t.SNMP
	if _, _, err := net.SplitHostPort(address); err != nil {
		port := t.Port
		if port == 0 {
			port = 161
		}
		address = net.JoinHostPort(strings.Trim(address, "[]"), strconv.Itoa(port))
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	exchange, done, err := snmpUDP(ctx, address)
	if err != nil {
		fail(err)
		return
	}
	defer done()
	readSNMP(l, exchange, r)
}

func readSNMP(l snmpLogin, exchange snmpExchange, r *model.Report) {
	got, err := snmpGet(l, []string{oidSysDescr, oidSysName, oidSysObjectID}, exchange)
	if err != nil {
		r.Errors["connection"] = err.Error()
		return
	}
	says := func(oid string, most int) string {
		return text.Clip(strings.Join(strings.Fields(strings.ToValidUTF8(got[oid], "")), " "), most)
	}
	descr := says(oidSysDescr, 250)
	if descr == "" {
		r.Errors["connection"] = "the device answered SNMP and gave no description of itself (sysDescr)"
		return
	}
	r.OS = "snmp"
	r.Providers = []string{updates.ApplianceKind}
	// The description is the device's own free text: it names the system and
	// often the version, in no fixed form, so it is shown as it is.
	r.Asset = &model.Asset{Model: says(oidSysObjectID, 120), System: text.Clip(descr, 120), SystemID: "snmp"}
	r.Software = []model.Package{{Kind: updates.ApplianceKind, Name: "description", Version: descr}}
	if name := says(oidSysName, 120); name != "" {
		r.Software = append(r.Software, model.Package{Kind: updates.ApplianceKind, Name: "system name", Version: name})
	}
	r.Errors[updates.ApplianceKind] = "Nobody here can say whether anything newer exists for this device: SNMP gives its own description and nothing about releases."
}

func scanWinRM(ctx context.Context, t Target, r *model.Report) {
	r.OS = "windows"
	w, err := newWinRM(t)
	if err != nil {
		r.Errors["connection"] = err.Error()
		return
	}
	if r.Asset, r.Software, err = updates.WindowsInventory(ctx, w); err != nil {
		r.Errors["connection"] = err.Error()
		return
	}
	// A PowerShell too old for the inventory script answers it with nothing,
	// which must not read as a machine with nothing on it.
	if r.Asset.System == "" {
		r.Errors["inventory"] = "What this machine is and has installed could not be read: it needs PowerShell 3.0 or newer."
	}
	for _, p := range updates.FarWindowsProviders(w) {
		r.Providers = append(r.Providers, p.Name())
		found, err := updates.ScanOf(ctx, p)
		r.Updates = append(r.Updates, found...)
		if err != nil {
			r.Errors[p.Name()] = err.Error()
		}
	}
}
