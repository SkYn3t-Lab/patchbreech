// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package home

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/agent"
	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/services"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
	"github.com/SkYn3t-Lab/patchbreech/internal/window"
)

// here is this computer: scanned and changed as an agent does it.
type here struct {
	list   []updates.Provider
	takes  []updates.Remover // the kinds that can uninstall
	caps   model.Caps
	host   updates.Host
	folder string
	known  *updates.Exploited
	likely *updates.LikelihoodFeed
}

// Here is this computer. What a scan learned that takes long to ask for
// again is kept in the folder.
func Here(sock, folder string) Machine {
	h := here{folder: folder, likely: &updates.LikelihoodFeed{}, caps: model.Caps{Root: updates.IsAdmin(), Reboot: true}}
	h.known = &updates.Exploited{File: h.at("exploited")}
	h.list = updates.Providers(sock, updates.Options{Cleanup: true, StopTimeout: 10, Settle: 10, HealthTimeout: 300}, "")
	h.host = agent.LocalHost(h.list, h.caps, h.at("home"))
	if h.caps.Root {
		h.takes = updates.Removers(context.Background(), h.list)
	}
	updates.Changelogs.Read(h.at("fixes"), updates.ChangelogsKept)
	updates.PeopleRead.Read(updates.PeopleFile(h.at("home")), updates.PeopleKept)
	updates.HeldUpdates.Read(updates.HeldFile(h.at("home")), updates.HeldFor)
	updates.StoreSeen.File = h.at("store")
	updates.PatchedInPlace.File = h.at("inside")
	return h
}

func (h here) at(name string) string { return filepath.Join(h.folder, name) }

func (h here) Scan(ctx context.Context) model.Report {
	logs.Quiet = true
	defer logs.Unquiet()
	if h.caps.Root {
		updates.Lists.Keep(ctx, "", h.list, time.Now())
	}
	r := agent.Scan(ctx, h.list)
	updates.Lists.Say(ctx, "", h.list, &r, time.Now())
	if err := os.MkdirAll(h.folder, 0o700); err == nil {
		updates.Changelogs.Write(h.at("fixes"))
		updates.PeopleRead.Write(updates.PeopleFile(h.at("home")))
		updates.HeldUpdates.Write(updates.HeldFile(h.at("home")))
	}
	h.known.Mark(ctx, r.Updates, time.Now())
	h.likely.Mark(ctx, r.Updates, time.Now())
	switch r.OS {
	case "linux":
		updates.MarkApps(ctx, hostos.Local{}, r.Software)
	case "windows":
		apps, err := updates.StoreApps(ctx, hostos.Local{})
		if err != nil {
			logs.Logf("warn", "The applications of the Store could not be listed", "error", err.Error())
		}
		r.Software = append(r.Software, apps...)
	}
	return r
}

func (h here) Removable(kind string) bool {
	for _, p := range h.takes {
		if p.Removes(kind) {
			return true
		}
	}
	return false
}

func (h here) Remove(ctx context.Context, r updates.Removal, back bool) (string, error) {
	if back {
		logs.Logf("info", "A program is installed anew", "program", r.Name, "id", r.ID)
		return updates.PutBack(ctx, h.takes, r)
	}
	logs.Logf("info", "A program is uninstalled", "program", r.Name, "id", r.ID)
	if b, err := os.ReadFile(services.HomeAccount(h.folder)); err == nil {
		r.Desk = strings.TrimSpace(string(b))
	}
	return updates.Remove(ctx, h.takes, r)
}

// Strains, WakeAt and Awake say how the moment is, on a system that tells.
func (h here) Strains() []string {
	var out []string
	if window.Battery() {
		out = append(out, "battery")
	}
	if window.Metered() {
		out = append(out, "metered")
	}
	return out
}

func (h here) Together(ctx context.Context, chosen []model.Update) (map[string][]string, map[string]bool) {
	return updates.Together(ctx, h.list, chosen)
}

func (h here) FindSource(ctx context.Context, name, address string) (updates.Source, error) {
	return updates.FindSource(ctx, hostos.Local{}, name, address)
}

func (h here) Leftovers(names, makers, others []string) []updates.Leftover {
	return updates.Leftovers(names, makers, others)
}

func (h here) Follow(all []updates.VendorProgram) { updates.VendorPrograms.Set(all) }

func (h here) WakeAt(at time.Time) { window.WakeAt(at) }

func (h here) Awake() func() { return window.Awake() }

func (h here) Rollback(ctx context.Context, r updates.Removal) (string, error) {
	logs.Logf("info", "A program is taken back to an earlier version", "program", r.Name, "id", r.ID, "to", r.Version)
	return updates.Rollback(ctx, h.takes, r)
}

func (h here) Run(ctx context.Context, t model.Task) (string, []model.StepResult) {
	return updates.RunTask(ctx, t, h.caps, h.host)
}
