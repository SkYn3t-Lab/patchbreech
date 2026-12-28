// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// Firmware and drivers of HP machines on Windows, through HP Image Assistant
// where it has been unpacked. The words of its command line and its statuses
// are those of HP's user guide; the shape of its report is that of version
// 5.3.7. It was written without a machine made by HP to try it on.
//
// As with all firmware, a job or a policy has to name this kind. The tool is
// told the numbers of the SoftPaqs to install, so nothing else is installed.

type hpProvider struct {
	x hostos.Executor
	// tool is where HPImageAssistant.exe is, or nothing.
	tool func() string
}

func (hpProvider) Name() string { return model.HPKind }

// hpTool looks in the folders of installed programs and nowhere else. HP's
// download unpacks to any folder, but one like C:\SWSetup can be written by
// everybody who signs in, and what is started here has every right.
func hpTool() string {
	for _, folder := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)")} {
		for _, in := range []string{"HPImageAssistant", filepath.Join("HP", "HPImageAssistant"), filepath.Join("HP", "HP Image Assistant"), "HPIA"} {
			at := filepath.Join(folder, in, "HPImageAssistant.exe")
			if _, err := os.Stat(at); folder != "" && err == nil {
				return at
			}
		}
	}
	return ""
}

func (p hpProvider) Present(context.Context) bool { return p.tool() != "" }

type hpAdvice struct {
	Current  string `xml:"TargetVersion"`
	Comments string `xml:"Comments"`
	ID       string `xml:"Solution>Softpaq>Id"`
	Name     string `xml:"Solution>Softpaq>Name"`
	Version  string `xml:"Solution>Softpaq>Version"`
	Alone    string `xml:"Solution>Softpaq>SSMCompliant"`
}

type hpUpdate struct {
	number string // of the SoftPaq, as the tool is told it
	alone  bool   // it installs with nobody there
	u      model.Update
}

var hpNumber = regexp.MustCompile(`(?i)^sp([0-9]{5,6})$`)

// parseHP reads the tool's report: under Recommendations, a list for each of
// HP's categories, whose names are the same in every language. Software that
// is not on the machine is not an update of it and is left out.
func parseHP(report []byte) ([]hpUpdate, error) {
	var read struct {
		XMLName xml.Name `xml:"HPIA"`
		Advice  *struct {
			Kinds []struct {
				XMLName xml.Name
				List    []hpAdvice `xml:"Recommendation"`
			} `xml:",any"`
		} `xml:"Recommendations"`
	}
	if err := xml.Unmarshal(report, &read); err != nil {
		return nil, fmt.Errorf("the report of HP Image Assistant could not be read: %w", err)
	}
	if read.Advice == nil {
		return nil, errors.New("the report of HP Image Assistant has no list of updates")
	}
	var list []hpUpdate
	for _, kind := range read.Advice.Kinds {
		for _, a := range kind.List {
			id := hpNumber.FindStringSubmatch(strings.TrimSpace(a.ID))
			if id == nil { // advice with nothing to install
				continue
			}
			has := strings.TrimSpace(a.Current)
			if !strings.ContainsAny(has, "0123456789") {
				if kind.XMLName.Local == "Software" {
					continue
				}
				has = ""
			}
			// One SoftPaq can bring several devices up to date.
			if slices.ContainsFunc(list, func(o hpUpdate) bool { return o.number == id[1] }) {
				continue
			}
			u := model.Update{Provider: model.HPKind, Name: strings.TrimSpace(a.Name), Current: has, Target: strings.TrimSpace(a.Version)}
			if u.Name == "" {
				u.Name = "SoftPaq " + id[1]
			}
			if u.Target == "" {
				u.Target = "sp" + id[1]
			}
			if strings.Contains(strings.ToLower(a.Comments), "critical") {
				u.Severity = "critical"
			}
			list = append(list, hpUpdate{id[1], strings.EqualFold(a.Alone, "true"), u})
		}
	}
	return list, nil
}

// hpSaid turns a status of the tool into words, those of HP's user guide.
func hpSaid(err error) error {
	why := map[int]string{
		3020:  "one or more updates could not be installed",
		4096:  "it does not know this machine: it works on HP's business machines only",
		4097:  "it does not know a word of its command line; a newer or older version of it may be needed",
		4098:  "it has no connection to the internet",
		4102:  "it needs TLS 1.2 or newer",
		4103:  "it could not reach HP",
		8192:  "it failed, and did not say why",
		8196:  "it could not download HP's list of machines",
		8197:  "it could not download what HP knows about this machine",
		8199:  "an update could not be downloaded",
		8200:  "an update could not be unpacked",
		16386: "HP has no list for this machine with this Windows",
	}[exitCode(err)]
	if why == "" {
		return fmt.Errorf("HP Image Assistant: %w", err)
	}
	return errors.New("HP Image Assistant: " + why)
}

// run starts the tool with a folder of its own for its report and downloads.
func (p hpProvider) run(ctx context.Context, work string, words ...string) error {
	_, err := p.x.Run(ctx, p.tool(), append([]string{"/Operation:Analyze", "/Silent", "/IgnoreGenericOsError",
		"/ReportFilePath:" + filepath.Join(work, "report.xml"), "/SoftPaqDownloadFolder:" + work}, words...)...)
	return err
}

func (p hpProvider) pending(ctx context.Context, work string) ([]hpUpdate, error) {
	err := p.run(ctx, work, "/Action:List")
	switch code := exitCode(err); {
	case code == 256: // "the analysis returned no recommendations"
		return nil, nil
	case err != nil:
		return nil, hpSaid(err)
	}
	report, err := os.ReadFile(filepath.Join(work, "report.xml"))
	if err != nil {
		return nil, fmt.Errorf("HP Image Assistant wrote no report: %w", err)
	}
	return parseHP(report)
}

func hpMark(u model.Update) string { return model.HPKind + "\x00" + u.Name + "\x00" + u.Target }

func (p hpProvider) Scan(ctx context.Context) ([]model.Update, error) {
	work, err := hostos.PrivateFolder()
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	list, err := p.pending(ctx, work)
	if err != nil {
		return nil, err
	}
	firmwareWritten.Lock()
	defer firmwareWritten.Unlock()
	var out []model.Update
	for _, h := range list {
		if firmwareWritten.of[hpMark(h.u)] {
			h.u.Restart = "pending"
		}
		out = append(out, h.u)
	}
	return out, nil
}

func (p hpProvider) Apply(ctx context.Context, updates []model.Update) error {
	work, err := hostos.PrivateFolder()
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	list, err := p.pending(ctx, work)
	if err != nil {
		return err
	}
	var failed, numbers []string
	var chosen []hpUpdate
	for _, h := range list {
		switch {
		case !slices.ContainsFunc(updates, func(u model.Update) bool { return hpMark(u) == hpMark(h.u) }):
		case !h.alone:
			failed = append(failed, h.u.Name+": HP says that its installer needs somebody at the machine, so it was not started")
		default:
			chosen, numbers = append(chosen, h), append(numbers, h.number)
		}
	}
	if len(numbers) > 0 {
		names := filepath.Join(work, "install.txt")
		if err := os.WriteFile(names, []byte(strings.Join(numbers, "\r\n")+"\r\n"), 0o600); err != nil {
			return err
		}
		err := p.run(ctx, work, "/Action:Install", "/SPList:"+names)
		if exitCode(err) == 3010 { // "at least one requires a reboot"
			firmwareWritten.Lock()
			for _, h := range chosen {
				firmwareWritten.of[hpMark(h.u)] = true
			}
			firmwareWritten.Unlock()
			err = nil
		}
		if err != nil {
			failed = append(failed, hpSaid(err).Error())
		}
	}
	if len(failed) > 0 {
		return errors.New(strings.Join(failed, "; "))
	}
	return nil
}
