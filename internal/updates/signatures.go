// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// Security data: ClamAV's virus database (brought up to date by freshclam),
// Suricata's rules (by suricata-update) and Pi-hole's blocklists (by
// "pihole updateGravity", docs.pi-hole.net "The pihole command"), each as its
// documentation says. No tool says cheaply what is newest, so what is
// reported is age: data older than signaturesOld is offered for renewal. The
// first two are published about daily. Pi-hole renews its lists itself once a
// week, so those are offered only when older than blocklistsOld.
//
// fail2ban and the system firewalls are not here: they download no lists.
//
// Microsoft Defender's security intelligence is not here: Windows Update
// offers it and the windows-update kind installs it.

const (
	signaturesOld = 48 * time.Hour
	blocklistsOld = 8 * 24 * time.Hour
)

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
	// old is the age at which the data is offered, signaturesOld when unset.
	old time.Duration
	// stamp, when set, asks the tool when its data was last renewed, for a
	// file that is also written for other reasons.
	stamp []string
	root  string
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
		// gravity.db also changes when somebody edits a list, so its own time
		// does not say when the lists were last downloaded. Gravity records
		// that in the database's "info" table (gravity.sh of Pi-hole).
		&signatureProvider{x: x, kind: "pihole-blocklists", what: "Pi-hole blocklists",
			files: []string{"/etc/pihole/gravity.db"},
			tools: []string{"/usr/local/bin/pihole"},
			renew: []string{"updateGravity"},
			old:   blocklistsOld,
			stamp: []string{"/usr/bin/pihole-FTL", "sqlite3", "-ni", "/etc/pihole/gravity.db", "SELECT value FROM info WHERE property='updated';"}},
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

func (p *signatureProvider) Scan(ctx context.Context) ([]model.Update, error) {
	data, path, _ := p.find()
	if data == nil {
		return nil, nil
	}
	at, old := data.ModTime(), p.old
	if old == 0 {
		old = signaturesOld
	}
	if len(p.stamp) > 0 {
		var err error
		if at, err = p.stamped(ctx, path); err != nil {
			return nil, err
		}
	}
	if time.Since(at) < old {
		return nil, nil
	}
	return []model.Update{{Provider: p.kind, Name: p.what, Current: "of " + at.UTC().Format("2006-01-02"), Target: "newest"}}, nil
}

// stamped runs the tool's own question about when the data was renewed. The
// answer is a number of seconds since 1970.
func (p *signatureProvider) stamped(ctx context.Context, path string) (time.Time, error) {
	args := slices.Clone(p.stamp[1:])
	args[len(args)-2] = path
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	out, err := p.x.Run(ctx, p.root+p.stamp[0], args...)
	if err != nil {
		return time.Time{}, fmt.Errorf("when the %s were last renewed could not be read from %s: %w", p.what, path, err)
	}
	seconds, err := strconv.ParseInt(strings.TrimSpace(out), 10, 64)
	if err != nil || seconds <= 0 {
		return time.Time{}, fmt.Errorf("when the %s were last renewed cannot be told: %s does not record it. Run \"pihole updateGravity\" once on this machine", p.what, path)
	}
	return time.Unix(seconds, 0), nil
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
