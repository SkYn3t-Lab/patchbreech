// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"os"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// Security data: ClamAV's virus database (brought up to date by freshclam)
// and Suricata's rules (by suricata-update, both as their documentation
// says). Neither tool says cheaply what is newest, so what is reported is age:
// data older than signaturesOld is offered for renewal. Both are published
// about daily.
//
// Microsoft Defender's security intelligence is not here: Windows Update
// offers it and the windows-update kind installs it.

const signaturesOld = 48 * time.Hour

type signatureProvider struct {
	x hostos.Executor
	// kind, the name it is listed under, the files that carry the data (the
	// first there is read), and the commands that renew it.
	kind, what string
	files      []string
	tools      []string
	renew      []string
	// reload tells a running program to read the new data; it may fail, when
	// the program is not running.
	reload []string
	root   string
}

func signatureProviders(x hostos.Executor) []Provider {
	return []Provider{
		&signatureProvider{x: x, kind: "clamav-signatures", what: "ClamAV virus signatures",
			files: []string{"/var/lib/clamav/daily.cld", "/var/lib/clamav/daily.cvd"},
			tools: []string{"/usr/bin/freshclam", "/usr/local/bin/freshclam"}},
		&signatureProvider{x: x, kind: "suricata-rules", what: "Suricata detection rules",
			files:  []string{"/var/lib/suricata/rules/suricata.rules"},
			tools:  []string{"/usr/bin/suricata-update", "/usr/local/bin/suricata-update"},
			reload: []string{"suricatasc", "-c", "reload-rules"}},
	}
}

func (p *signatureProvider) Name() string { return p.kind }

// find is the data file and the tool, both under root.
func (p *signatureProvider) find() (data os.FileInfo, path, tool string) {
	for _, f := range p.files {
		if at, err := os.Stat(p.root + f); err == nil {
			data, path = at, p.root+f
			break
		}
	}
	for _, t := range p.tools {
		if tool = firstProgram(p.root + t); tool != "" {
			break
		}
	}
	return data, path, tool
}

func (p *signatureProvider) Present(context.Context) bool {
	data, _, tool := p.find()
	return data != nil && tool != ""
}

func (p *signatureProvider) Scan(context.Context) ([]model.Update, error) {
	data, _, _ := p.find()
	if data == nil || time.Since(data.ModTime()) < signaturesOld {
		return nil, nil
	}
	return []model.Update{{Provider: p.kind, Name: p.what, Current: "of " + data.ModTime().UTC().Format("2006-01-02"), Target: "newest"}}, nil
}

// Apply renews the data. A tool that finds nothing newer leaves the file as
// it was, so its time is set to now: it was checked and is current.
func (p *signatureProvider) Apply(ctx context.Context, _ []model.Update) error {
	_, path, tool := p.find()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	if _, err := p.x.Run(Joined(ctx), tool, p.renew...); err != nil {
		return err
	}
	// freshclam may have turned daily.cvd into daily.cld.
	if _, now, _ := p.find(); now != "" {
		path = now
	}
	os.Chtimes(path, time.Time{}, time.Now())
	if len(p.reload) > 0 {
		p.x.Run(ctx, p.reload[0], p.reload[1:]...)
	}
	return nil
}
