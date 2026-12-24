// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package portal

import (
	"net/http"
	"sort"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// The Security settings page: what each device's last scan found when it
// checked the machine's security settings (internal/hardening/hardening.go), across devices
// and for one device. The page only reads what the devices' reports hold.
// It belongs to the inventory area: like the hardware and the software, it
// is what a device is, read with every scan.

// settingOrder is the four results in the order a reader needs them: what
// is wrong, what is not known, what is right, what does not matter here.
var settingOrder = []string{model.ComplianceFailed, model.ComplianceNotChecked, model.CompliancePassed, model.ComplianceNotApplied}

// settingStatus is the result a stored status counts as. Anything that is
// not one of the four is a check that could not be made, never one that
// passed.
func settingStatus(s string) string {
	switch s {
	case model.CompliancePassed, model.ComplianceFailed, model.ComplianceNotApplied:
		return s
	}
	return model.ComplianceNotChecked
}

// settingWords is how a result reads on the page and in the spreadsheet.
func settingWords(status string) string {
	switch status {
	case model.CompliancePassed:
		return "passed"
	case model.ComplianceFailed:
		return "failed"
	case model.ComplianceNotApplied:
		return "does not apply"
	}
	return "could not be checked"
}

// settingOn names one device.
type settingOn struct{ ID, Name string }

// settingCheck is one check across the devices: which of them it failed
// on, could not be made on, passed on and does not apply to.
type settingCheck struct {
	ID, Group, Title, Why string
	On                    map[string][]settingOn
}

// Failed, NotChecked, Passed and NotApplied are the devices with each result.
func (c settingCheck) Failed() []settingOn     { return c.On[model.ComplianceFailed] }
func (c settingCheck) NotChecked() []settingOn { return c.On[model.ComplianceNotChecked] }
func (c settingCheck) Passed() []settingOn     { return c.On[model.CompliancePassed] }
func (c settingCheck) NotApplied() []settingOn { return c.On[model.ComplianceNotApplied] }

// settingCount is how many results of each kind there are.
type settingCount struct{ Failed, NotChecked, Passed, NotApplied int }

func (n *settingCount) add(status string) {
	switch status {
	case model.ComplianceFailed:
		n.Failed++
	case model.ComplianceNotChecked:
		n.NotChecked++
	case model.CompliancePassed:
		n.Passed++
	default:
		n.NotApplied++
	}
}

// of is the count for one result.
func (n settingCount) of(status string) int {
	switch status {
	case model.ComplianceFailed:
		return n.Failed
	case model.ComplianceNotChecked:
		return n.NotChecked
	case model.CompliancePassed:
		return n.Passed
	}
	return n.NotApplied
}

// Checked is how many results there are in all.
func (n settingCount) Checked() int { return n.Failed + n.NotChecked + n.Passed + n.NotApplied }

// settingDevice is one device's results, each check once, with each
// status as one of the four.
type settingDevice struct {
	ID, Name, Catalog string
	settingCount
	Results []model.ComplianceResult
}

// settingTotals is the whole picture: the devices that report security
// settings, the ones that report none, how many different checks there
// are, and every result counted.
type settingTotals struct {
	Devices, Checks int
	Silent          []settingOn
	settingCount
}

// settingsOf turns the devices' latest reports into the checks across
// devices, the one failed on the most devices first, and the devices, the
// one with the most failures first. A device whose access was ended is
// left out; one that reports no security settings is named in the totals.
func settingsOf(devices []Device) ([]settingCheck, []settingDevice, settingTotals) {
	found := map[string]*settingCheck{}
	var devs []settingDevice
	var totals settingTotals
	for _, d := range devices {
		if d.Revoked {
			continue
		}
		on := settingOn{d.ID, d.Name}
		if d.Report == nil || d.Report.Compliance == nil {
			totals.Silent = append(totals.Silent, on)
			continue
		}
		dev := settingDevice{ID: d.ID, Name: d.Name, Catalog: text.Clip(d.Report.Compliance.Catalog, 64)}
		seen := map[string]bool{}
		for _, r := range d.Report.Compliance.Results {
			// A check is known by its ID. One without, or one a report
			// holds twice, cannot be counted as a check of its own.
			if r.ID == "" || seen[r.ID] {
				continue
			}
			seen[r.ID] = true
			r.ID, r.Group, r.Title, r.Why = text.Clip(r.ID, 120), text.Clip(r.Group, 64), text.Clip(r.Title, 300), text.Clip(r.Why, 600)
			r.Found, r.Fix, r.Reason = text.Clip(r.Found, 600), text.Clip(r.Fix, 600), text.Clip(r.Reason, 600)
			r.Status = settingStatus(r.Status)
			dev.Results = append(dev.Results, r)
			dev.add(r.Status)
			totals.add(r.Status)
			c := found[r.ID]
			if c == nil {
				c = &settingCheck{ID: r.ID, Group: r.Group, Title: r.Title, Why: r.Why, On: map[string][]settingOn{}}
				found[r.ID] = c
			}
			c.On[r.Status] = append(c.On[r.Status], on)
		}
		if len(dev.Results) == 0 {
			totals.Silent = append(totals.Silent, on)
			continue
		}
		devs = append(devs, dev)
	}
	byName := func(list []settingOn) {
		sort.SliceStable(list, func(a, b int) bool { return strings.ToLower(list[a].Name) < strings.ToLower(list[b].Name) })
	}
	checks := make([]settingCheck, 0, len(found))
	for _, c := range found {
		for _, list := range c.On {
			byName(list)
		}
		checks = append(checks, *c)
	}
	sortChecks(checks, model.ComplianceFailed)
	byName(totals.Silent)
	sort.SliceStable(devs, func(a, b int) bool {
		x, y := devs[a], devs[b]
		if x.Failed != y.Failed {
			return x.Failed > y.Failed
		}
		if x.NotChecked != y.NotChecked {
			return x.NotChecked > y.NotChecked
		}
		return strings.ToLower(x.Name) < strings.ToLower(y.Name)
	})
	totals.Devices, totals.Checks = len(devs), len(checks)
	return checks, devs, totals
}

// sortChecks orders checks by how many devices have one result, the most
// first, then by failures, then by what could not be checked, then by name.
func sortChecks(checks []settingCheck, first string) {
	sort.Slice(checks, func(a, b int) bool {
		x, y := checks[a], checks[b]
		for _, status := range []string{first, model.ComplianceFailed, model.ComplianceNotChecked} {
			if len(x.On[status]) != len(y.On[status]) {
				return len(x.On[status]) > len(y.On[status])
			}
		}
		if x.Title != y.Title {
			return strings.ToLower(x.Title) < strings.ToLower(y.Title)
		}
		return x.ID < y.ID
	})
}

// filterChecks keeps the checks that have a result somewhere, when one is
// chosen, and whose name, ID or group holds the words searched for.
func filterChecks(checks []settingCheck, result, q string) []settingCheck {
	var out []settingCheck
	for _, c := range checks {
		if result != "" && len(c.On[result]) == 0 {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(c.ID+"\n"+c.Title+"\n"+c.Group), q) {
			continue
		}
		out = append(out, c)
	}
	if result != "" {
		sortChecks(out, result)
	}
	return out
}

// filterResults keeps one device's results with the chosen result and the
// words searched for, what failed first.
func filterResults(results []model.ComplianceResult, result, q string) []model.ComplianceResult {
	var out []model.ComplianceResult
	for _, status := range settingOrder {
		if result != "" && result != status {
			continue
		}
		for _, r := range results {
			if r.Status != status {
				continue
			}
			if q != "" && !strings.Contains(strings.ToLower(strings.Join([]string{r.ID, r.Title, r.Group, r.Found, r.Fix, r.Reason}, "\n")), q) {
				continue
			}
			out = append(out, r)
		}
	}
	return out
}

// settingsHeading is the first line of the report of security settings.
var settingsHeading = []string{"device", "set of checks", "check", "group", "what it checks", "result", "found", "why it could not be checked or does not apply", "how to put it right", "why it matters", "related controls"}

// settingsReport is every result on every device, one line each.
func settingsReport(devices []Device) [][]string {
	rows := [][]string{settingsHeading}
	settingsLines(devices, "", "", "", func(line []string) { rows = append(rows, line) })
	return rows
}

// settingsLines gives each result on each device to emit, by device name.
// only keeps one device by its ID, result one of the four results, and q,
// in lower case, the results the page's search would keep: among all
// devices a check's name, title and group are searched, and for one device
// what was found and how to put it right as well. Any may be empty.
func settingsLines(devices []Device, only, result, q string, emit func([]string)) {
	_, devs, _ := settingsOf(devices)
	sort.SliceStable(devs, func(a, b int) bool { return strings.ToLower(devs[a].Name) < strings.ToLower(devs[b].Name) })
	for _, d := range devs {
		if only != "" && d.ID != only {
			continue
		}
		for _, r := range d.Results {
			if result != "" && r.Status != result {
				continue
			}
			if q != "" {
				in := []string{r.ID, r.Title, r.Group}
				if only != "" {
					in = append(in, r.Found, r.Fix, r.Reason)
				}
				if !strings.Contains(strings.ToLower(strings.Join(in, "\n")), q) {
					continue
				}
			}
			refs := make([]string, 0, len(r.Refs))
			for i, ref := range r.Refs {
				if i < 16 {
					refs = append(refs, text.Clip(ref, 64))
				}
			}
			emit([]string{plain(d.Name), plain(d.Catalog), plain(r.ID), plain(r.Group), plain(r.Title), settingWords(r.Status),
				plain(r.Found), plain(r.Reason), plain(r.Fix), plain(r.Why), plain(strings.Join(refs, "; "))})
		}
	}
}

// webSecuritySettings serves the Security settings page and its spreadsheet.
func (p *Portal) webSecuritySettings(mux *http.ServeMux) {
	mux.HandleFunc("GET /security-settings", p.signedIn(areaInventory, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
		result := r.URL.Query().Get("result")
		if result != "" && settingStatus(result) != result {
			result = ""
		}
		only := r.URL.Query().Get("device")
		checks, devs, totals := settingsOf(p.Devices())
		// The device is chosen from a list, or found by part of its name
		// when there are too many devices to list.
		choices := make([]pick, 0, len(devs))
		for _, d := range devs {
			choices = append(choices, pick{ID: d.ID, Label: d.Name})
		}
		find := finderOf(choices, only, strings.TrimSpace(text.Clip(r.URL.Query().Get("host"), 200)))
		// A device that reports no settings is not in the list, and is
		// still what the page was asked for.
		if only == "" {
			only = find.Chosen
		}
		type chip struct {
			Result, Words string
			Count         int
			On            bool
		}
		data := struct {
			view
			Totals                     settingTotals
			Devices                    []settingDevice
			Find                       finder
			Device                     *settingDevice
			Checks                     []settingCheck
			Results                    []model.ComplianceResult
			Chips                      []chip
			Query, Result, Only, Quiet string
			Found, Most                int
			// Sheet is the spreadsheet of the results the filters leave.
			Sheet string
			// Turn is where the page stands in the list.
			Turn turning
		}{view: p.view(r, "Security settings", "secsettings", s), Totals: totals, Devices: devs, Find: find, Query: q, Result: result, Only: only, Most: 300,
			Sheet: sheetLink("/security-settings.csv", "device", only, "result", result, "q", q)}
		counts := totals.settingCount
		if only != "" {
			for i := range devs {
				if devs[i].ID == only {
					data.Device = &devs[i]
				}
			}
			for _, on := range totals.Silent {
				if on.ID == only {
					data.Quiet = on.Name
				}
			}
			counts = settingCount{}
			if data.Device != nil {
				counts = data.Device.settingCount
				data.Results = filterResults(data.Device.Results, result, q)
				data.Found = len(data.Results)
			}
		} else {
			data.Checks = filterChecks(checks, result, q)
			data.Found = len(data.Checks)
		}
		for _, status := range settingOrder {
			if n := counts.of(status); n > 0 {
				data.Chips = append(data.Chips, chip{status, settingWords(status), n, result == status})
			}
		}
		// The sets of checks are a few dozen each, but a report says what
		// it likes, so what one page lists has an end.
		if len(data.Results) > 0 {
			data.Results, data.Turn = turn(data.Results, data.Most, r)
		} else {
			data.Checks, data.Turn = turn(data.Checks, data.Most, r)
		}
		render(w, "secsettings.html", data)
	}))
	mux.HandleFunc("GET /security-settings.csv", p.signedIn(areaInventory, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		result := r.URL.Query().Get("result")
		if result != "" && settingStatus(result) != result {
			result = ""
		}
		out := sheet(w, "security-settings", settingsHeading...)
		settingsLines(p.Devices(), r.URL.Query().Get("device"), result, strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q"))), func(line []string) { out.Write(line) })
		out.Flush()
	}))
}
