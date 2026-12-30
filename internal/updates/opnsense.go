// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// OPNsense is updated as a whole by its own firmware update, the same one the
// web interface runs; its maker does not support "pkg upgrade" or
// freebsd-update there. What is pending is what the firmware check leaves in
// /tmp/pkg_upgrade.json (opnsense/core, scripts/firmware/check.sh).
const (
	opnsenseKind        = "opnsense"
	opnsenseReleaseKind = "opnsense-release"
)

const opnsenseReleaseByHand = "patchbreech does not move OPNsense to its next release series. Do it in the web interface (System, Firmware) after reading the release notes."

func init() { ReportOnlyKinds[opnsenseReleaseKind] = true }

type opnsenseProvider struct{ x hostos.Executor }

type opnsenseReleaseProvider struct{ x hostos.Executor }

// opnsenseCheck is the fields of the firmware check that are read here.
type opnsenseCheck struct {
	Connection     string            `json:"connection"`
	Repository     string            `json:"repository"`
	NeedsReboot    string            `json:"needs_reboot"`
	ProductVersion string            `json:"product_version"`
	MajorVersion   string            `json:"upgrade_major_version"`
	Upgrade        []opnsensePackage `json:"upgrade_packages"`
	New            []opnsensePackage `json:"new_packages"`
	Downgrade      []opnsensePackage `json:"downgrade_packages"`
	Remove         []opnsensePackage `json:"remove_packages"`
}

type opnsensePackage struct {
	Name string `json:"name"`
	New  string `json:"new_version"`
}

func (opnsenseProvider) Name() string        { return opnsenseKind }
func (opnsenseReleaseProvider) Name() string { return opnsenseReleaseKind }

func (p opnsenseProvider) Present(ctx context.Context) bool { return systemOf(ctx, p.x) == onOPNsense }

func (p opnsenseReleaseProvider) Present(ctx context.Context) bool {
	return systemOf(ctx, p.x) == onOPNsense
}

func opnsenseLast(ctx context.Context, x hostos.Executor) (opnsenseCheck, error) {
	var c opnsenseCheck
	out, err := x.Run(ctx, "cat", "/tmp/pkg_upgrade.json")
	if err != nil {
		return c, errors.New("OPNsense has not looked for updates since it started. Refresh this device, or use Check for updates under System, Firmware")
	}
	if len(out) > 4<<20 || json.Unmarshal([]byte(out), &c) != nil {
		return c, errors.New("the result of OPNsense's update check, /tmp/pkg_upgrade.json, could not be read")
	}
	if c.Connection != "ok" || c.Repository != "ok" {
		return c, fmt.Errorf("OPNsense could not check for updates (connection: %s, repository: %s). Look under System, Firmware", c.Connection, c.Repository)
	}
	return c, nil
}

// changed is how many packages the update would touch.
func (c opnsenseCheck) changed() int {
	return len(c.Upgrade) + len(c.New) + len(c.Downgrade) + len(c.Remove)
}

func (p opnsenseProvider) Scan(ctx context.Context) ([]model.Update, error) {
	c, err := opnsenseLast(ctx, p.x)
	if err != nil || c.changed() == 0 {
		return nil, err
	}
	// The version the system moves to is that of its own package, "opnsense",
	// or "opnsense-business" and the like.
	target := fmt.Sprintf("%s with %d newer packages", c.ProductVersion, c.changed())
	for _, u := range c.Upgrade {
		if u.Name == "opnsense" || u.Name == "opnsense-business" || u.Name == "opnsense-devel" {
			target = u.New
		}
	}
	return []model.Update{{Provider: opnsenseKind, Name: "firmware", Current: c.ProductVersion, Target: target}}, nil
}

// Refresh runs the firmware check and waits for it, which "probe" does and
// "check" does not.
func (p opnsenseProvider) Refresh(ctx context.Context) error {
	_, err := p.x.Run(ctx, "configctl", "firmware", "probe")
	return err
}

// Apply runs the firmware update as the web interface's button does, but in
// the foreground (the button's action puts it in the background). OPNsense
// restarts itself at the end when the kernel or base system changed, or when
// it is set to always restart.
func (p opnsenseProvider) Apply(ctx context.Context, _ []model.Update) error {
	c, err := opnsenseLast(ctx, p.x)
	if err != nil {
		return err
	}
	if c.NeedsReboot == "1" && !mayRestart(ctx) {
		return errors.New("this OPNsense update restarts the firewall by itself, so it is installed only by a job that may restart it, on a device whose restart is allowed. Nothing was changed")
	}
	up, at := upFor(ctx, p.x), time.Now()
	_, err = p.x.Run(Joined(ctx), "/usr/local/opnsense/scripts/firmware/launcher.sh", "update")
	if c.NeedsReboot == "1" {
		restarted, away := restartedItself(ctx, p.x, up, at)
		if away != nil {
			return away
		}
		if restarted {
			// What the check left behind is gone with the restart.
			return p.Refresh(ctx)
		}
	}
	if err != nil {
		return err
	}
	// The script ends without an error whatever happened; its log says.
	log, _ := p.x.Run(ctx, "cat", "/tmp/pkg_upgrade.progress")
	if strings.Contains(log, "Partial update failure detected") {
		return errors.New("OPNsense says the update failed part of the way. Look at the log under System, Firmware, and start the update again there")
	}
	return nil
}

// Confirm asks which version the firewall runs. The scan after an install also
// needs the maker's server, and a firewall that has just restarted may not have
// its way out to the internet yet.
func (p opnsenseProvider) Confirm(ctx context.Context, asked []model.Update) map[string]vouched {
	out, err := p.x.Run(ctx, "opnsense-version", "-v")
	have := strings.TrimSpace(out)
	if err != nil || have == "" {
		return nil
	}
	said := map[string]vouched{}
	for _, u := range asked {
		// A target that is no version is one that only other packages move to.
		if !strings.Contains(u.Target, " ") {
			said[u.Name] = vouched{there: have == u.Target, why: "the firewall runs " + have}
		}
	}
	return said
}

func (p opnsenseReleaseProvider) Scan(ctx context.Context) ([]model.Update, error) {
	c, err := opnsenseLast(ctx, p.x)
	if err != nil || c.MajorVersion == "" || c.MajorVersion == c.ProductVersion {
		return nil, err
	}
	return []model.Update{{Provider: opnsenseReleaseKind, Name: "release", Current: c.ProductVersion, Target: c.MajorVersion,
		Blocked: opnsenseReleaseByHand}}, nil
}
