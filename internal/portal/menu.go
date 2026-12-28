// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// The menu at the side, and the tabs at the head of a page.
//
// The portal has twenty pages, and a menu of twenty has to be scrolled.
// The menu has eight entries, each a part of the work, and a part that is
// more than one page shows its pages as tabs at the head of each of them:
// Inventory is the assets, the software, the containers, which systems are
// past their support and the rules about software. Every page keeps its
// own address. An entry leads to the first of its pages the reader may
// see, and a tab the reader may not see is not there; a part with one
// page left has no tabs.

// menuPage is one page of a part: what its tab says, where it is, the
// area a reader needs to see it, and how a view says it is on that page.
type menuPage struct {
	Label, URL, Area string
	// Nav is the page's name in the views that are on it; Under, when
	// set, is how an address has to begin as well, which tells apart two
	// pages that share a name.
	Nav   []string
	Under string
}

// menuPart is one entry of the menu with its pages.
type menuPart struct {
	Label string
	Pages []menuPage
}

// menuParts is the menu, in its order.
var menuParts = []menuPart{
	{"Dashboard", []menuPage{
		{Label: "Dashboard", URL: "/dashboard", Area: areaOverview, Nav: []string{"dashboard"}}}},
	{"Devices", []menuPage{
		{Label: "Devices", URL: "/", Area: areaDevices, Nav: []string{"devices", "add"}}}},
	{"Patches", []menuPage{
		{Label: "Patches", URL: "/patches", Area: areaDevices, Nav: []string{"patches"}},
		{Label: "Not covered", URL: "/not-covered", Area: areaDevices, Nav: []string{"gaps"}},
		{Label: "Held", URL: "/held", Area: areaDevices, Nav: []string{"holds"}},
		{Label: "Vendor releases", URL: "/vendor-releases", Area: areaScripts, Nav: []string{"releases"}},
		{Label: "Vulnerabilities", URL: "/vulnerabilities", Area: areaVulns, Nav: []string{"vulns"}},
		{Label: "Patching times", URL: "/patching-times", Area: areaOverview, Nav: []string{"fixes"}}}},
	{"Inventory", []menuPage{
		{Label: "Assets", URL: "/inventory", Area: areaInventory, Nav: []string{"inventory"}},
		{Label: "Software", URL: "/inventory/software", Area: areaInventory, Nav: []string{"inventory"}, Under: "/inventory/software"},
		{Label: "Containers", URL: "/containers", Area: areaInventory, Nav: []string{"containers"}},
		{Label: "End of support", URL: "/support", Area: areaInventory, Nav: []string{"support"}},
		{Label: "Software rules", URL: "/rules", Area: areaInventory, Nav: []string{"rules"}}}},
	{"Jobs", []menuPage{
		{Label: "Jobs", URL: "/jobs", Area: areaJobs, Nav: []string{"jobs"}},
		{Label: "Policies", URL: "/policies", Area: areaJobs, Nav: []string{"policies"}},
		{Label: "Scripts", URL: "/scripts", Area: areaScripts, Nav: []string{"scripts"}},
		{Label: "Package checks", URL: "/package-checks", Area: areaScripts, Nav: []string{"package-checks"}}}},
	{"Tags", []menuPage{
		{Label: "Tags", URL: "/tags", Area: areaTags, Nav: []string{"tags"}}}},
	{"Reports", []menuPage{
		{Label: "Reports", URL: "/reports", Area: areaReports, Nav: []string{"reports"}}}},
	{"Admin", []menuPage{
		{Label: "Settings", URL: "/settings", Area: areaSettings, Nav: []string{"settings"}},
		{Label: "Sign-in providers", URL: "/settings/sign-in", Area: areaSettings, Nav: []string{"providers"}},
		{Label: "Webhooks", URL: "/settings/webhooks", Area: areaSettings, Nav: []string{"webhooks"}},
		{Label: "Accounts", URL: "/accounts", Area: areaAccounts, Nav: []string{"accounts"}},
		{Label: "Roles", URL: "/roles", Area: areaAccounts, Nav: []string{"roles"}},
		{Label: "Activity", URL: "/activity", Area: areaActivity, Nav: []string{"activity"}},
		{Label: "Logs", URL: "/logs", Area: areaLogs, Nav: []string{"logs"}}}},
}

// menuLink is an entry of the menu or a tab, as a page draws it.
type menuLink struct {
	Label, URL string
	Current    bool
}

// on says whether a view is on this page.
func (m menuPage) on(v view) bool {
	if !model.Has(m.Nav, v.Nav) {
		return false
	}
	return m.Under == "" || strings.HasPrefix(v.Path, m.Under)
}

// here is the page of a part a view is on, or -1. Of two pages that share
// a name the one whose address the view is under wins.
func (m menuPart) here(v view) int {
	at := -1
	for i, page := range m.Pages {
		if page.on(v) && (at < 0 || page.Under != "") {
			at = i
		}
	}
	return at
}

// Menu is the entries of the menu the reader may use.
func (v view) Menu() []menuLink {
	var out []menuLink
	for _, part := range menuParts {
		for _, page := range part.Pages {
			if v.May(page.Area, levelRead) {
				out = append(out, menuLink{part.Label, page.URL, part.here(v) >= 0})
				break
			}
		}
	}
	return out
}

// Tabs is the pages of the part the view is in that the reader may see,
// when there is more than one.
func (v view) Tabs() []menuLink {
	for _, part := range menuParts {
		at := part.here(v)
		if at < 0 {
			continue
		}
		var out []menuLink
		for i, page := range part.Pages {
			if v.May(page.Area, levelRead) {
				out = append(out, menuLink{page.Label, page.URL, i == at})
			}
		}
		if len(out) > 1 {
			return out
		}
		return nil
	}
	return nil
}
