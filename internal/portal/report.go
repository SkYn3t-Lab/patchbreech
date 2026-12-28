// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"encoding/csv"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// plain makes a value safe to open in a spreadsheet. A cell that begins
// with one of these characters is read there as a formula, and the names
// in a report come from the devices, so such a cell is given a leading
// apostrophe, which a spreadsheet shows as text.
func plain(cell string) string {
	if cell != "" && strings.ContainsRune("=+-@\t\r", rune(cell[0])) {
		return "'" + cell
	}
	return cell
}

// sheet begins a spreadsheet: a file to keep, named for what it holds and
// the day, never kept by a browser or a proxy, with its first line. The
// lines that follow are written as they are made, so a long one costs the
// portal no more memory than a short one.
func sheet(w http.ResponseWriter, what string, heading ...string) *csv.Writer {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="patchbreech-`+what+`-`+time.Now().UTC().Format("2006-01-02")+`.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	out := csv.NewWriter(steady{w, http.NewResponseController(w)})
	out.Write(heading)
	return out
}

// sheetStall is how long a spreadsheet may go without a piece of it being
// taken before its connection is given up.
const sheetStall = 60 * time.Second

// steady writes a long answer. The server gives every answer one time by
// which all of it has to be written, which is right for a page and wrong
// for a spreadsheet of a large fleet: ten thousand devices' software is
// half a gigabyte and takes longer than that time to make, and was cut off
// in the middle. Each piece written moves the time on, so a download that
// is still going is left to finish, and one whose reader has stopped
// reading is still given up.
type steady struct {
	w  http.ResponseWriter
	rc *http.ResponseController
}

func (s steady) Write(p []byte) (int, error) {
	// A connection that cannot have its time moved keeps the server's.
	s.rc.SetWriteDeadline(time.Now().Add(sheetStall))
	return s.w.Write(p)
}

// sheetLink is the address of a spreadsheet with the filters a page has,
// given as names and values; an empty value is left out.
func sheetLink(path string, pairs ...string) string {
	q := url.Values{}
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i+1] != "" {
			q.Set(pairs[i], pairs[i+1])
		}
	}
	if len(q) == 0 {
		return path
	}
	return path + "?" + q.Encode()
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// pendingHeading is the first line of the report of what is pending.
var pendingHeading = []string{"device", "system", "last report", "kind", "name", "installed", "available", "security fix", "cannot be applied because", "installing takes", "why"}

// pendingReport is every pending update on every device, one line each.
func pendingReport(devices []Device) [][]string {
	rows := [][]string{pendingHeading}
	pendingLines(devices, "", "", func(line []string) { rows = append(rows, line) })
	return rows
}

// pendingLines gives each pending update on each device to emit, by device
// name. q, in lower case, keeps the updates whose name holds it, and class
// those whose installing takes that, as the Patches page's search and
// filter do; either may be empty.
func pendingLines(devices []Device, q, class string, emit func([]string)) {
	pendingLinesIn(devices, eachAsHeld, q, class, emit)
}

// pendingLinesIn is pendingLines with the way to go through the devices.
func pendingLinesIn(devices []Device, each eachDevice, q, class string, emit func([]string)) {
	sort.Slice(devices, func(a, b int) bool { return devices[a].Name < devices[b].Name })
	each(devices, func(d *Device) {
		if d.Revoked || d.Report == nil {
			return
		}
		for _, u := range d.pending() {
			if q != "" && !strings.Contains(strings.ToLower(u.Name), q) {
				continue
			}
			security := ""
			if u.Security {
				security = "yes"
			}
			takes, why, is := "", "", ""
			if u.Target != "" && u.Blocked == "" {
				imp := model.ImpactOf(u)
				takes, why, is = imp.Label(), imp.Reason(), imp.Class()
			}
			if class != "" && is != class {
				continue
			}
			emit([]string{
				plain(d.Name), plain(d.Report.OS + " " + d.Report.Arch), d.LastSeen.UTC().Format(time.RFC3339),
				plain(u.Provider), plain(u.Name), plain(u.Current), plain(u.Target), security, plain(u.Blocked), takes, plain(why),
			})
		}
	})
}

// webReport serves the report of what is pending, as a file a spreadsheet
// opens.
func (p *Portal) webReport(mux *http.ServeMux) {
	mux.HandleFunc("GET /patches.csv", p.signedIn(areaDevices, levelRead, func(w http.ResponseWriter, r *http.Request, _ *session) {
		class := r.URL.Query().Get("impact")
		if !model.Has(model.ImpactClasses, class) {
			class = ""
		}
		out := sheet(w, "pending", pendingHeading...)
		pendingLinesIn(p.Devices(), p.each, strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q"))), class, func(line []string) { out.Write(line) })
		out.Flush()
	}))
}
