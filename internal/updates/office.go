// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// Microsoft Office installed by Click-to-Run (Microsoft 365 Apps). Its
// version and update channel are in the registry, in VersionToReport,
// UpdateChannel and CDNBaseUrl under ClickToRun\Configuration, and the
// channel is named by the address of its download folder (Microsoft Learn,
// "Update Microsoft 365 Apps with the settings catalog in Intune"). The
// newest build of each channel is in the table "Supported Versions" of
// Microsoft's "Update history for Microsoft 365 Apps (listed by date)".
//
// An update is started with OfficeC2RClient.exe. Office programs that are
// open are never closed for it, since that loses unsaved work.

const (
	officeKind = "office"
	officeName = "Microsoft Office (Click-to-Run)"
	officeKey  = `HKLM\SOFTWARE\Microsoft\Office\ClickToRun\Configuration`
)

// officeHistory is Microsoft's release table, as text, and another address in
// a test.
var officeHistory = struct {
	at    string
	local bool
}{at: "https://learn.microsoft.com/en-us/officeupdates/update-history-microsoft365-apps-by-date?accept=text/markdown"}

// officeChannels are the channels the table has a row for, by the number at
// the end of their address.
var officeChannels = map[string]string{
	"492350f6-3a01-4f97-b9c0-c7c6ddf67d60": "Current Channel",
	"55336b82-a18d-4dd6-b5f6-9e5095c314a6": "Monthly Enterprise Channel",
	"7ffbc6bf-bc32-4f92-8982-f9dd17fd3114": "Semi-Annual Enterprise Channel",
}

// officeWait is how long an update may take, and officeLook how often its
// outcome is looked at.
var officeWait, officeLook = time.Hour, 30 * time.Second

type officeProvider struct {
	x     hostos.Executor
	proxy string
	found []model.Package
}

func (*officeProvider) Name() string { return officeKind }

// configuration reads the values of Office's registry key; "reg query"
// prints each as name, type and value.
func (p *officeProvider) configuration(ctx context.Context) (map[string]string, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	out, err := p.x.Run(ctx, "reg", "query", officeKey)
	if err != nil {
		return nil, err
	}
	values := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if name, value, ok := strings.Cut(strings.TrimSpace(line), "REG_SZ"); ok {
			values[strings.TrimSpace(name)] = strings.TrimSpace(value)
		}
	}
	return values, nil
}

func (p *officeProvider) Present(ctx context.Context) bool {
	values, err := p.configuration(ctx)
	return err == nil && values["VersionToReport"] != ""
}

// officeChannel is the channel the computer takes its updates from.
func officeChannel(values map[string]string) string {
	address := values["UpdateChannel"]
	if address == "" {
		address = values["CDNBaseUrl"]
	}
	address = strings.TrimRight(address, "/")
	return officeChannels[strings.ToLower(address[strings.LastIndex(address, "/")+1:])]
}

// officeNewest reads the newest build of a channel from the table: the first
// row of that channel, "| Channel | Version | Build | ...".
func officeNewest(page, channel string) string {
	_, table, ok := strings.Cut(page, "## Supported Versions")
	if !ok {
		return ""
	}
	table, _, _ = strings.Cut(table, "\n## ")
	for _, line := range strings.Split(table, "\n") {
		f := strings.Split(line, "|")
		if len(f) < 4 {
			continue
		}
		name, _, _ := strings.Cut(strings.TrimSpace(f[1]), "<br>")
		if build := strings.TrimSpace(f[3]); name == channel && versionIn.FindString(build) == build {
			return build
		}
	}
	return ""
}

func (p *officeProvider) Scan(ctx context.Context) ([]model.Update, error) {
	values, err := p.configuration(ctx)
	if err != nil {
		return nil, fmt.Errorf("Office's version could not be read from the registry: %w", err)
	}
	have := values["VersionToReport"]
	p.found = []model.Package{{Kind: officeKind, Name: officeName, Version: have}}
	channel := officeChannel(values)
	if channel == "" {
		return nil, errors.New("Office takes its updates from a channel that Microsoft's release table does not list, so nothing can be said about newer builds")
	}
	page, err := (releaseProvider{proxy: p.proxy, public: !officeHistory.local}).text(ctx, officeHistory.at)
	if err != nil {
		return nil, fmt.Errorf("Microsoft's list of Office releases could not be fetched: %w", err)
	}
	newest := officeNewest(page, channel)
	build, ok := strings.CutPrefix(have, "16.0.")
	if newest == "" || !ok {
		return nil, errors.New("Microsoft's list of Office releases could not be read for the " + channel)
	}
	if !releaseNewer(newest, build) {
		return nil, nil
	}
	return []model.Update{{Provider: officeKind, Name: officeName, Current: have, Target: "16.0." + newest}}, nil
}

func (p *officeProvider) Software(context.Context) []model.Package { return p.found }

// Apply starts Office's own updater and waits for the version in the registry
// to change, because the updater returns before the update is done.
func (p *officeProvider) Apply(ctx context.Context, updates []model.Update) error {
	if len(updates) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(Joined(ctx), officeWait)
	defer cancel()
	before, err := p.configuration(ctx)
	if err != nil {
		return err
	}
	client := os.Getenv("CommonProgramFiles") + `\microsoft shared\ClickToRun\OfficeC2RClient.exe`
	if _, err := p.x.Run(ctx, client, "/update", "user", "displaylevel=false", "forceappshutdown=false"); err != nil {
		return fmt.Errorf("Office's updater could not be started: %w", err)
	}
	for {
		select {
		case <-ctx.Done():
			return errors.New("Office's updater was started and Office still reports version " + before["VersionToReport"] + ". Close the Office programs on this computer and install the update again")
		case <-time.After(officeLook):
		}
		if now, err := p.configuration(ctx); err == nil && now["VersionToReport"] != before["VersionToReport"] {
			return nil
		}
	}
}
