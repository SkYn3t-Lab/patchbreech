// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package portal

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// The portal's side of the inventory. Each device's asset stays in its
// record, which is small. Its list of software, which is not, is kept apart
// and read when a page asks for it, so that thousands of packages on every
// device cost nothing until somebody looks.

// keepInventory bounds what a report says about the machine and moves its
// software out of the report into the store. A report without
// an inventory, from an agent too old to send one, leaves the last one
// alone. Callers hold the lock.
func (p *Portal) keepInventory(d *Device, r *model.Report) {
	boundReadings(r)
	if len(r.Guests) > 1000 {
		r.Guests = r.Guests[:1000]
	}
	for i := range r.Guests {
		g := &r.Guests[i]
		if g.Name = text.Clip(g.Name, 255); len(g.MACs) > 10 {
			g.MACs = g.MACs[:10]
		}
		for k := range g.MACs {
			g.MACs[k] = text.Clip(g.MACs[k], 32)
		}
	}
	if a := r.Asset; a != nil {
		a.Maker, a.Model, a.Serial, a.Firmware = text.Clip(a.Maker, 120), text.Clip(a.Model, 120), text.Clip(a.Serial, 120), text.Clip(a.Firmware, 120)
		a.Virtual, a.System, a.SystemID, a.Version = text.Clip(a.Virtual, 64), text.Clip(a.System, 120), text.Clip(a.SystemID, 32), text.Clip(a.Version, 64)
		a.Kernel, a.CPU = text.Clip(a.Kernel, 120), text.Clip(a.CPU, 120)
		if len(a.Disks) > 64 {
			a.Disks = a.Disks[:64]
		}
		if len(a.Nets) > 64 {
			a.Nets = a.Nets[:64]
		}
		for i := range a.Disks {
			a.Disks[i].Name = text.Clip(a.Disks[i].Name, 64)
		}
		for i := range a.Nets {
			n := &a.Nets[i]
			n.Name, n.MAC = text.Clip(n.Name, 64), text.Clip(n.MAC, 32)
			if len(n.Addrs) > 16 {
				n.Addrs = n.Addrs[:16]
			}
			for k := range n.Addrs {
				n.Addrs[k] = text.Clip(n.Addrs[k], 64)
			}
		}
	} else if d.Report != nil {
		r.Asset = d.Report.Asset
	}
	software := r.Software
	r.Software = nil
	if software == nil {
		return
	}
	if len(software) > 20000 {
		software = software[:20000]
	}
	// Each version of a package once: a list that names one twice says
	// nothing more by it, and the count of devices that have it relies on
	// a device being counted once.
	software = distinctSoftware(software)
	for i := range software {
		s := &software[i]
		s.Kind, s.Name, s.Version = text.Clip(s.Kind, 32), text.Clip(s.Name, 255), text.Clip(s.Version, 255)
	}
	d.Packages = len(software)
	p.store.saveSoftware(d.ID, software)
	p.checkPackages(d, software, "", time.Now())
}

// The most a report may say about security settings. The agent's own table
// of checks is far shorter; the room is for tables to come.
const (
	keepMaxResults = 500 // results of checks in one report
	keepMaxRefs    = 16  // controls one result names
)

// boundReadings bounds what a report says about the machine's security
// settings and about the inside of its containers, which stay in the
// device's record. A report is data from another machine: the portal keeps
// no more of it than an agent of its own would send, at no length of the
// sender's choosing, and no status or state it does not know. What a limit
// cuts from a container's packages is counted as left out, as the agent
// counts it.
func boundReadings(r *model.Report) {
	if c := r.Compliance; c != nil {
		c.Catalog = text.Clip(c.Catalog, 64)
		if len(c.Results) > keepMaxResults {
			c.Results = c.Results[:keepMaxResults]
		}
		for i := range c.Results {
			x := &c.Results[i]
			x.ID, x.Group, x.Title, x.Why = text.Clip(x.ID, 120), text.Clip(x.Group, 64), text.Clip(x.Title, 300), text.Clip(x.Why, 600)
			x.Found, x.Fix, x.Reason = text.Clip(x.Found, 600), text.Clip(x.Fix, 600), text.Clip(x.Reason, 600)
			x.Status = settingStatus(x.Status)
			if len(x.Refs) > keepMaxRefs {
				x.Refs = x.Refs[:keepMaxRefs]
			}
			for k := range x.Refs {
				x.Refs[k] = text.Clip(x.Refs[k], 64)
			}
		}
	}
	in := r.Inside
	if in == nil {
		return
	}
	in.Note = text.Clip(in.Note, 1000)
	if len(in.Containers) > updates.InsideMaxContainers {
		in.Containers = in.Containers[:updates.InsideMaxContainers]
	}
	room := updates.InsideMaxPackages
	for i := range in.Containers {
		c := &in.Containers[i]
		c.Name, c.Image, c.ID, c.ImageID = text.Clip(c.Name, 255), text.Clip(c.Image, 255), text.Clip(c.ID, 128), text.Clip(c.ImageID, 128)
		c.System, c.SystemID, c.Version = text.Clip(c.System, 120), text.Clip(c.SystemID, 32), text.Clip(c.Version, 64)
		c.Note = text.Clip(c.Note, 1000)
		switch c.State {
		case model.InsideRead, model.InsideNoShell, model.InsideNoPackages, model.InsideNotRead:
		default:
			c.State = model.InsideNotRead
		}
		if c.LeftOut < 0 {
			c.LeftOut = 0
		}
		most := updates.InsideMaxEach
		if room < most {
			most = room
		}
		if n := len(c.Packages); n > most {
			c.LeftOut += n - most
			c.Packages = c.Packages[:most]
		}
		room -= len(c.Packages)
		c.LateNote = text.Clip(c.LateNote, 1000)
		if len(c.Late) > updates.InsideMaxLate {
			c.Late = c.Late[:updates.InsideMaxLate]
		}
		for k := range c.Late {
			u := &c.Late[k]
			u.Provider, u.Name, u.Current, u.Target = text.Clip(u.Provider, 32), text.Clip(u.Name, 255), text.Clip(u.Current, 255), text.Clip(u.Target, 255)
			u.CVEs, u.Severity, u.Blocked, u.Restart, u.Unfinished = updates.TidyCVEs(u.CVEs), updates.SeverityOf(u.Severity), "", "", false
		}
		for k := range c.Packages {
			s := &c.Packages[k]
			s.Kind, s.Name, s.Version = text.Clip(s.Kind, 32), text.Clip(s.Name, 255), text.Clip(s.Version, 255)
		}
	}
}

// softwareOf reads the list of software a device last reported.
func (p *Portal) softwareOf(id string) []model.Package {
	if !validID(id) {
		return nil
	}
	return p.store.software(id)
}

// validID says whether a string could be a device's ID: it names what a
// store keeps, so nothing else may pass.
func validID(id string) bool {
	if len(id) < 8 || len(id) > 64 {
		return false
	}
	for _, c := range id {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// assetRow is one device on the Assets page.
type assetRow struct {
	Device
	Asset                    model.Asset
	Disk, Memory, Addresses  string
	FirstSeen, LastSeenShort string
}

func gb(n int) string {
	if n >= 1024 {
		return fmt.Sprintf("%.1f TB", float64(n)/1024)
	}
	return fmt.Sprintf("%d GB", n)
}

func describeAsset(d Device) assetRow {
	row := assetRow{Device: d, FirstSeen: d.Enrolled.Format("2 Jan 2006"), LastSeenShort: when(d.LastSeen)}
	if d.Report == nil || d.Report.Asset == nil {
		return row
	}
	a := *d.Report.Asset
	row.Asset = a
	total := 0
	for _, disk := range a.Disks {
		total += disk.GB
	}
	if total > 0 {
		row.Disk = gb(total)
		if len(a.Disks) > 1 {
			row.Disk += fmt.Sprintf(" on %d disks", len(a.Disks))
		}
	}
	if a.MemoryMB > 0 {
		row.Memory = fmt.Sprintf("%.0f GB", float64(a.MemoryMB)/1024+0.4)
		if a.MemoryMB < 1024 {
			row.Memory = fmt.Sprintf("%d MB", a.MemoryMB)
		}
	}
	var addrs []string
	for _, n := range a.Nets {
		for _, addr := range n.Addrs {
			ip, _, _ := strings.Cut(addr, "/")
			addrs = append(addrs, ip)
		}
	}
	row.Addresses = strings.Join(addrs, ", ")
	return row
}

// softwareRow is one piece of software across every device that has it.
type softwareRow struct {
	Kind, Name string
	// Versions are the versions in use, the first few of them, and
	// VersionsMore how many there are beyond those.
	Versions     []string
	VersionsMore int
	// On is how many devices have it; the count leads to them on the
	// Devices page (portal_devices_of.go).
	On int
	// Pending are the updates that wait for it, on the one device whose
	// list this is: none when none does, and always none on the fleet's
	// list. There is more than one where the name stands for several
	// things that are updated apart, as two branches of a flatpak are.
	Pending []softwarePending
	// PendingMore is how many more wait than Pending names: a row names
	// the first few, and the rest are on the device's own page.
	PendingMore int
	// Behind is, on the fleet's list, the devices that have an update
	// waiting for it and the names those updates go by; nil when none has.
	Behind *softwareBehind
}

// VersionCount is how many versions of the package are in use.
func (r softwareRow) VersionCount() int { return len(r.Versions) + r.VersionsMore }

// webInventory serves the Inventory pages: the assets, and the software.
func (p *Portal) webInventory(mux *http.ServeMux) {
	live := func() []Device {
		var out []Device
		for _, d := range p.Devices() {
			if !d.Revoked {
				out = append(out, d)
			}
		}
		sort.Slice(out, func(a, b int) bool { return strings.ToLower(out[a].Name) < strings.ToLower(out[b].Name) })
		return out
	}
	match := func(q string, fields ...string) bool {
		if q == "" {
			return true
		}
		for _, f := range fields {
			if strings.Contains(strings.ToLower(f), q) {
				return true
			}
		}
		return false
	}
	assets := func(q string) []assetRow {
		var rows []assetRow
		for _, d := range live() {
			row := describeAsset(d)
			a := row.Asset
			if match(q, d.Name, a.Maker, a.Model, a.Serial, a.System, a.Version, a.CPU, a.Kernel, a.Firmware, a.Virtual, row.Addresses) {
				rows = append(rows, row)
			}
		}
		return rows
	}
	mux.HandleFunc("GET /inventory", p.signedIn(areaInventory, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
		rows := assets("")
		total := len(rows)
		if q != "" {
			rows = assets(q)
		}
		found := len(rows)
		rows, turned := turn(rows, listMost, r)
		render(w, "inventory.html", struct {
			view
			Rows               []assetRow
			Query              string
			Total, Found, Most int
			// Sheet is the spreadsheet of the devices the search leaves.
			Sheet string
			// Turn is where the page stands in the list.
			Turn turning
		}{p.view(r, "Inventory", "inventory", s), rows, q, total, found, listMost, sheetLink("/inventory.csv", "q", q), turned})
	}))
	mux.HandleFunc("GET /inventory.csv", p.signedIn(areaInventory, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="patchbreech-assets-`+time.Now().UTC().Format("2006-01-02")+`.csv"`)
		out := csv.NewWriter(w)
		out.Write([]string{"device", "maker", "model", "serial", "virtual", "system", "version", "kernel", "firmware", "processor", "cores", "memory MB", "disks", "addresses", "hardware addresses", "first seen", "last report", "software packages"})
		for _, row := range assets(strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))) {
			a := row.Asset
			var disks, macs []string
			for _, d := range a.Disks {
				disks = append(disks, fmt.Sprintf("%s %s", d.Name, gb(d.GB)))
			}
			for _, n := range a.Nets {
				if n.MAC != "" {
					macs = append(macs, n.Name+" "+n.MAC)
				}
			}
			out.Write([]string{plain(row.Name), plain(a.Maker), plain(a.Model), plain(a.Serial), plain(a.Virtual), plain(a.System), plain(a.Version), plain(a.Kernel), plain(a.Firmware), plain(a.CPU),
				fmt.Sprint(a.Cores), fmt.Sprint(a.MemoryMB), plain(strings.Join(disks, "; ")), plain(row.Addresses), plain(strings.Join(macs, "; ")),
				row.Enrolled.UTC().Format(time.RFC3339), row.LastSeen.UTC().Format(time.RFC3339), fmt.Sprint(row.Packages)})
		}
		out.Flush()
	}))

	// softwareOfOne is one device's software as the Software page shows
	// it: a row for each name, the kinds counted, everything counted.
	softwareOfOne := func(d Device, q, kind string) softwareFound {
		out := softwareFound{Kinds: map[string]int{}}
		found := map[string]*softwareRow{}
		var order []string
		for _, pkg := range distinctSoftware(p.softwareOf(d.ID)) {
			out.Total++
			out.Kinds[pkg.Kind]++
			if kind != "" && pkg.Kind != kind || !match(q, pkg.Name) {
				continue
			}
			key := pkg.Kind + "\x00" + pkg.Name
			row := found[key]
			if row == nil {
				row = &softwareRow{Kind: pkg.Kind, Name: pkg.Name, On: 1}
				found[key] = row
				order = append(order, key)
			}
			row.Versions = append(row.Versions, pkg.Version)
		}
		for _, key := range order {
			sort.Strings(found[key].Versions)
			out.Rows = append(out.Rows, *found[key])
		}
		sort.SliceStable(out.Rows, func(a, b int) bool {
			if x, y := strings.ToLower(out.Rows[a].Name), strings.ToLower(out.Rows[b].Name); x != y {
				return x < y
			}
			return out.Rows[a].Kind < out.Rows[b].Kind
		})
		out.Found = len(out.Rows)
		return out
	}
	// A page of everything would be tens of thousands of rows.
	const most = 500
	mux.HandleFunc("GET /inventory/software", p.signedIn(areaInventory, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
		kind := r.URL.Query().Get("kind")
		only := r.URL.Query().Get("device")
		var found softwareFound
		var turned turning
		deviceName := ""
		// For one device: how many of its packages have an update waiting,
		// how many of its updates are for nothing in this list, whether
		// only those with an update are shown, and whether it takes work.
		waiting, apart, onlyWaiting, takesWork := 0, 0, r.URL.Query().Get("pending") != "", false
		// Whether the devices each update waits on were read, which only
		// the fleet's list asks for.
		behindKnown := true
		if only != "" {
			// One device's list is read whole: it is one device's.
			found.Kinds = map[string]int{}
			for _, d := range live() {
				if d.ID != only {
					continue
				}
				found, deviceName, takesWork = softwareOfOne(d, q, kind), d.Name, !d.Revoked
				if d.Report == nil {
					continue
				}
				// Matched against all it has installed, not only against
				// what the search and the kind leave on the page.
				installed := map[string]bool{}
				for _, pkg := range p.softwareOf(d.ID) {
					installed[softwareKey(pkg.Kind, pkg.Name)] = true
				}
				var pending map[string][]softwarePending
				pending, apart = pendingFor(p.listed(&d).pending(), installed)
				waiting = len(pending)
				kept := found.Rows[:0]
				for _, row := range found.Rows {
					row.Pending = pending[softwareKey(row.Kind, row.Name)]
					if len(row.Pending) > severalShown {
						row.Pending, row.PendingMore = row.Pending[:severalShown], len(row.Pending)-severalShown
					}
					if len(row.Pending) > 0 || !onlyWaiting {
						kept = append(kept, row)
					}
				}
				found.Rows = kept
				found.Found = len(kept)
			}
			found.Rows, turned = turn(found.Rows, most, r)
		} else {
			// The names are read a page at a time from where they are
			// kept. A page asked for beyond the end is the first.
			var err error
			ask := softwareAsk{Query: q, Kind: kind, Limit: most, From: turnFrom(r)}
			found, err = p.store.softwareNames(ask)
			if err == nil && ask.From >= found.Found && ask.From > 0 {
				ask.From = 0
				found, err = p.store.softwareNames(ask)
			}
			if err != nil {
				logs.Logf("error", "The fleet's software could not be read", "why", err.Error())
				http.Error(w, "The list of software could not be read just now. Nothing was changed; try again in a moment.", http.StatusServiceUnavailable)
				return
			}
			_, turned = turnOf(found.Found, most, r)
			var behind map[string]*softwareBehind
			behind, behindKnown = p.behindOn(found.Rows)
			for i := range found.Rows {
				found.Rows[i].Behind = behind[softwareKey(found.Rows[i].Kind, found.Rows[i].Name)]
			}
		}
		var names []string
		for k := range found.Kinds {
			names = append(names, k)
		}
		sort.Strings(names)
		type chipRow struct {
			Kind  string
			Count int
			On    bool
		}
		var chips []chipRow
		for _, k := range names {
			chips = append(chips, chipRow{k, found.Kinds[k], k == kind})
		}
		render(w, "software.html", struct {
			view
			Rows                      []softwareRow
			Chips                     []chipRow
			Query, Kind, Only, OnName string
			Found, Total, Most        int
			// Sheet is the spreadsheet of what the filters leave.
			Sheet string
			// Turn is where the page stands in the list.
			Turn turning
			// Waiting, Apart, OnlyWaiting and TakesWork are about the one
			// device whose list this is: see where they are counted.
			Waiting, Apart         int
			OnlyWaiting, TakesWork bool
			// BehindUnknown says the fleet's list is shown without the
			// devices each update waits on, because they could not be
			// read in time.
			BehindUnknown bool
		}{p.view(r, "Software", "inventory", s), found.Rows, chips, q, kind, only, deviceName, found.Found, found.Total, most, sheetLink("/inventory/software.csv", "q", q, "kind", kind, "device", only), turned,
			waiting, apart, onlyWaiting, takesWork, !behindKnown})
	}))
	mux.HandleFunc("GET /inventory/software.csv", p.signedIn(areaInventory, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		// The page's own filters: a name that holds the search, one kind,
		// one device.
		q, kind, only := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q"))), r.URL.Query().Get("kind"), r.URL.Query().Get("device")
		out := sheet(w, "software", "device", "kind", "name", "version")
		if only != "" {
			for _, d := range live() {
				if d.ID != only {
					continue
				}
				for _, pkg := range distinctSoftware(p.softwareOf(d.ID)) {
					if kind == "" || pkg.Kind == kind {
						if match(q, pkg.Name) {
							out.Write([]string{plain(d.Name), plain(pkg.Kind), plain(pkg.Name), plain(pkg.Version)})
						}
					}
				}
			}
			out.Flush()
			return
		}
		// Every device's, read a few thousand lines at a time in the order
		// of name, kind and device, so that a fleet's whole list costs the
		// portal no more memory than one such piece.
		ask, after := softwareAsk{Query: q, Kind: kind, Limit: 5000}, ""
		for {
			lines, err := p.store.softwareLines(ask, after)
			if err != nil {
				logs.Logf("error", "The fleet's software could not be read for a spreadsheet, which ends short", "why", err.Error())
				break
			}
			for _, l := range lines {
				out.Write([]string{plain(l.Device), plain(l.Kind), plain(l.Name), plain(l.Version)})
			}
			out.Flush()
			if len(lines) < ask.Limit {
				break
			}
			after = softwareCursor(lines[len(lines)-1])
		}
	}))
}
