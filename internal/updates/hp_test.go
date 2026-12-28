// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// hpReport has the elements HP Image Assistant 5.3.7 writes.
const hpReport = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<HPIA><Version>1</Version><ToolVersion>5.3.7</ToolVersion><Recommendations>
<BIOS><Recommendation><TargetComponent>System BIOS</TargetComponent><TargetVersion>01.08.00</TargetVersion><ReferenceVersion>01.10.02</ReferenceVersion><Comments>HP Critical Update</Comments>
 <Solution><Softpaq><Id>sp150001</Id><Name>Example System BIOS</Name><Version>01.10.02</Version><SSMCompliant>True</SSMCompliant><Url>x</Url></Softpaq></Solution></Recommendation></BIOS>
<Drivers><Recommendation><TargetComponent>Example Audio</TargetComponent><TargetVersion>6.0.1</TargetVersion><Comments></Comments>
 <Solution><Softpaq><Id>sp150002</Id><Name>Example Audio Driver</Name><Version>6.0.2</Version><SSMCompliant>True</SSMCompliant></Softpaq></Solution></Recommendation>
 <Recommendation><TargetComponent>Its other half</TargetComponent><TargetVersion>6.0.1</TargetVersion>
 <Solution><Softpaq><Id>sp150002</Id><Name>Example Audio Driver</Name><Version>6.0.2</Version><SSMCompliant>True</SSMCompliant></Softpaq></Solution></Recommendation>
 <Recommendation><TargetComponent>No driver yet</TargetComponent><TargetVersion>Not installed</TargetVersion>
 <Solution><Softpaq><Id>sp150003</Id><Name>Example Reader Driver</Name><Version>3.1</Version><SSMCompliant>False</SSMCompliant></Softpaq></Solution></Recommendation></Drivers>
<Software><Recommendation><TargetComponent>Not there</TargetComponent><TargetVersion></TargetVersion>
 <Solution><Softpaq><Id>sp150004</Id><Name>Example Extra Program</Name><Version>1.0</Version><SSMCompliant>True</SSMCompliant></Softpaq></Solution></Recommendation></Software>
<BIOSSettings><Recommendation><TargetComponent>A setting</TargetComponent><Solution /></Recommendation></BIOSSettings>
</Recommendations></HPIA>`

func TestWhatHPsToolReports(t *testing.T) {
	list, err := parseHP([]byte(hpReport))
	if err != nil || len(list) != 3 {
		t.Fatalf("%+v, %v", list, err)
	}
	if h := list[0]; h.number != "150001" || h.u.Name != "Example System BIOS" || h.u.Current != "01.08.00" || h.u.Target != "01.10.02" || h.u.Severity != "critical" || !h.alone {
		t.Errorf("%+v", h)
	}
	if h := list[2]; h.u.Name != "Example Reader Driver" || h.u.Current != "" || h.alone {
		t.Errorf("%+v", h)
	}
	for _, odd := range []string{"", "<HPIA></HPIA>", hpReport[:900]} {
		if list, err := parseHP([]byte(odd)); err == nil {
			t.Errorf("%.40q was read as %+v", odd, list)
		}
	}
	if none, err := parseHP([]byte("<HPIA><Recommendations /></HPIA>")); err != nil || len(none) != 0 {
		t.Errorf("none: %+v, %v", none, err)
	}
}

// hpMachine answers as HP Image Assistant does. A shell cannot end with the
// tool's larger statuses, so those are given the way a container's are.
type hpMachine struct {
	report     string
	list, does int
	ran        []string
	asked      string // the numbers it was told to install
}

func (m *hpMachine) Run(_ context.Context, _ string, args ...string) (string, error) {
	line := strings.Join(args, " ")
	m.ran = append(m.ran, line)
	status := m.does
	if strings.Contains(line, "/Action:List") {
		status = m.list
	}
	for _, a := range args {
		if at, is := strings.CutPrefix(a, "/ReportFilePath:"); is {
			os.WriteFile(at, []byte(m.report), 0o600)
		}
		if at, is := strings.CutPrefix(a, "/SPList:"); is {
			told, _ := os.ReadFile(at)
			m.asked = strings.Join(strings.Fields(string(told)), " ")
		}
	}
	if status == 0 {
		return "", nil
	}
	return "", &errExit{Status: status}
}

func TestHPInstallsWhatWasNamedAndNothingElse(t *testing.T) {
	defer func() { firmwareWritten.of = map[string]bool{} }()
	ctx := context.Background()
	m := &hpMachine{report: hpReport, does: 3010}
	p := hpProvider{m, func() string { return `C:\HPImageAssistant.exe` }}
	found, err := p.Scan(ctx)
	if err != nil || len(found) != 3 || model.ImpactOf(found[0]).Class() != model.ImpactRestartHands {
		t.Fatalf("%+v, %v", found, err)
	}
	if err := p.Apply(ctx, found[:1]); err != nil || m.asked != "150001" {
		t.Errorf("%v, asked for %q", err, m.asked)
	}
	if again, err := p.Scan(ctx); err != nil || again[0].Restart != "pending" || again[1].Restart != "" {
		t.Errorf("after the BIOS: %+v, %v", again, err)
	}
	// One that needs somebody there is not started, and the other is.
	m.does = 0
	if err := p.Apply(ctx, found[1:]); err == nil || !strings.Contains(err.Error(), "Example Reader Driver: HP says") || m.asked != "150002" {
		t.Errorf("%v, asked for %q", err, m.asked)
	}
	m.does = 3020
	if err := p.Apply(ctx, found[1:2]); err == nil || !strings.Contains(err.Error(), "could not be installed") {
		t.Errorf("a failure: %v", err)
	}
	m.list = 256
	if none, err := p.Scan(ctx); err != nil || len(none) != 0 {
		t.Errorf("nothing to do: %+v, %v", none, err)
	}
	m.list = 4096
	if _, err := p.Scan(ctx); err == nil || !strings.Contains(err.Error(), "does not know this machine") {
		t.Errorf("another machine: %v", err)
	}
	for _, line := range m.ran {
		if !strings.Contains(line, "/Silent") {
			t.Errorf("run with a window: %s", line)
		}
	}
}
