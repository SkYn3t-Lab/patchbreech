// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// The Containers page: the running containers each device last reported,
// what the agent read inside each one, and what the system it is built on
// has a newer version of. It shows both as they stand in the device's last
// report.

// containerRow is one running container on one device.
type containerRow struct {
	DeviceID, Device string
	model.InsideContainer
	// Count is how many packages are inside, those a limit kept out of the
	// report included.
	Count int
	// Has are the packages a search found inside, the first few of them,
	// and More is how many others it found.
	Has  []model.Package
	More int
	// Remedy says what brings the container up to date.
	Remedy string
}

// Asked says whether it is known what is out of date inside.
func (c containerRow) Asked() bool {
	return !c.LateAt.IsZero() && (c.LateNote == "" || len(c.Late) > 0)
}

// Fixes counts the updates inside that are for security.
func (c containerRow) Fixes() int {
	n := 0
	for _, u := range c.Late {
		if u.Security || len(u.CVEs) > 0 {
			n++
		}
	}
	return n
}

// OpenCVEs are the known vulnerabilities inside that have a published fix:
// those the newer packages fix, each once. Publishers that do not say what
// their updates fix add none.
func (c containerRow) OpenCVEs() []string {
	var ids []string
	for _, u := range c.Late {
		ids = append(ids, u.CVEs...)
	}
	return updates.TidyCVEs(ids)
}

// PatchedAgo and PatchLostAgo say how long ago its packages were updated in
// place, of a container that still is as that left it and of one that is not.
func (c containerRow) PatchedAgo() string   { return when(c.PatchedAt) }
func (c containerRow) PatchLostAgo() string { return when(c.PatchLostAt) }

// AskedAgo says how long ago that was asked.
func (c containerRow) AskedAgo() string { return when(c.LateAt) }

// remedyFor says what brings a container up to date that has something out
// of date inside: its own pending update, when its image has a newer one.
func remedyFor(c model.InsideContainer, pending []model.Update) string {
	if len(c.Late) == 0 {
		return ""
	}
	for _, u := range pending {
		if u.Provider != "container" || u.Name != c.Name {
			continue
		}
		if u.Blocked != "" {
			return "Its own update is held back: " + u.Blocked + "."
		}
		if slices.ContainsFunc(c.Late, func(u model.Update) bool { return len(u.CVEs) > 0 }) {
			// A registry lists no packages, and the newer image has not been
			// read, so nothing is claimed about what it fixes.
			return "A newer image is there: this container's own update brings it. Which of these vulnerabilities the newer image fixes is not known before the update, because its packages have not been read. The device's report after the update shows what is left."
		}
		return "A newer image is there: this container's own update brings it."
	}
	return "Its image is the newest there is under its name, so these wait for whoever makes the image. An image you build yourself has them once it is built again without the builder's cache."
}

// Unread says whether the container's packages are not listed, whatever
// the reason.
func (c containerRow) Unread() bool { return c.State != model.InsideRead }

// StateLabel is how the outcome of a reading reads on a page.
func (c containerRow) StateLabel() string { return insideStateLabel(c.State) }

func insideStateLabel(state string) string {
	switch state {
	case model.InsideRead:
		return "read"
	case model.InsideNoShell:
		return "no shell"
	case model.InsideNoPackages:
		return "no package list"
	case model.InsideNotRead, "":
		return "not read"
	}
	return state
}

// SystemLabel is what the container is built on, or that nothing said.
func (c containerRow) SystemLabel() string {
	if c.System == "" {
		return "not known"
	}
	return c.System
}

// ShortID is the container's ID as the engine's own tools print it.
func (c containerRow) ShortID() string { return text.Clip(c.ID, 12) }

// ShortImageID is the image's ID without its "sha256:" and cut the same way.
func (c containerRow) ShortImageID() string {
	return text.Clip(strings.TrimPrefix(c.ImageID, "sha256:"), 12)
}

// ReadAgo says how long ago the container was last read.
func (c containerRow) ReadAgo() string { return when(c.ReadAt) }

// containerDevice is one device that reports its containers, with what its
// report says about the whole list.
type containerDevice struct {
	ID, Name   string
	Containers int
	// Note is what the agent said about the list itself: that it could not
	// be had, or that a limit cut it.
	Note string
}

// containerTotals is the whole picture in a few numbers.
type containerTotals struct {
	// Containers are all of them, Unread those whose packages are not
	// listed, and Packages the packages inside those that are.
	Containers, Unread, Packages int
	// Hosts is how many devices have a container running.
	Hosts int
	// Late are the containers with something out of date inside.
	Late     int
	BySystem map[string]int
}

// notedOf is the devices whose reading of their containers says something.
func notedOf(hosts []containerDevice) []containerDevice {
	var out []containerDevice
	for _, h := range hosts {
		if h.Note != "" {
			out = append(out, h)
		}
	}
	return out
}

// containersOf turns the devices' latest reports into their containers, by
// device and then by container, with the devices that report containers at
// all. A device whose access was ended is left out, and so is one whose
// report says nothing about containers: no engine was found on it, its
// agent is older than the reading, or the reading is switched off there.
func containersOf(devices []Device) ([]containerRow, []containerDevice, containerTotals) {
	rows := []containerRow{}
	hosts := []containerDevice{}
	totals := containerTotals{BySystem: map[string]int{}}
	for _, d := range devices {
		if d.Revoked || d.Report == nil || d.Report.Inside == nil {
			continue
		}
		in := d.Report.Inside
		hosts = append(hosts, containerDevice{d.ID, d.Name, len(in.Containers), text.Clip(in.Note, 1000)})
		if len(in.Containers) > 0 {
			totals.Hosts++
		}
		for _, c := range in.Containers {
			// A report is data from another machine: nothing in it is
			// shown at a length of its choosing.
			c.Name, c.Image, c.ID, c.ImageID = text.Clip(c.Name, 255), text.Clip(c.Image, 255), text.Clip(c.ID, 128), text.Clip(c.ImageID, 128)
			c.System, c.SystemID, c.Version = text.Clip(c.System, 120), text.Clip(c.SystemID, 32), text.Clip(c.Version, 64)
			c.State, c.Note = text.Clip(c.State, 32), text.Clip(c.Note, 1000)
			if c.LeftOut < 0 {
				c.LeftOut = 0
			}
			row := containerRow{DeviceID: d.ID, Device: d.Name, InsideContainer: c}
			totals.Containers++
			if row.Unread() {
				totals.Unread++
				row.Packages, row.LeftOut = nil, 0
			} else {
				row.Count = len(c.Packages) + c.LeftOut
				totals.Packages += row.Count
			}
			if len(c.Late) > 0 {
				totals.Late++
				row.Remedy = remedyFor(c, d.Report.Updates)
			}
			totals.BySystem[row.SystemLabel()]++
			rows = append(rows, row)
		}
	}
	lower := strings.ToLower
	sort.SliceStable(rows, func(a, b int) bool {
		x, y := rows[a], rows[b]
		switch {
		case lower(x.Device) != lower(y.Device):
			return lower(x.Device) < lower(y.Device)
		case x.DeviceID != y.DeviceID:
			return x.DeviceID < y.DeviceID
		case lower(x.Name) != lower(y.Name):
			return lower(x.Name) < lower(y.Name)
		}
		return x.ID < y.ID
	})
	sort.SliceStable(hosts, func(a, b int) bool {
		if lower(hosts[a].Name) != lower(hosts[b].Name) {
			return lower(hosts[a].Name) < lower(hosts[b].Name)
		}
		return hosts[a].ID < hosts[b].ID
	})
	return rows, hosts, totals
}

// containerFilter is what a reader narrowed the list to.
type containerFilter struct {
	// Device is a device's ID, System what a container is built on as the
	// page words it, Show "unread" for those whose packages are not listed
	// or "late" for those with something out of date inside, and Query a piece of text in lower case.
	Device, System, Show, Query string
}

// containerFilterOf reads a filter from a request's address, for the page
// and for its spreadsheet alike.
func containerFilterOf(r *http.Request) containerFilter {
	ask := r.URL.Query()
	f := containerFilter{Device: ask.Get("device"), System: ask.Get("system"), Show: ask.Get("show"), Query: strings.ToLower(strings.TrimSpace(ask.Get("q")))}
	if f.Show != "unread" && f.Show != "late" {
		f.Show = ""
	}
	return f
}

// query is the filter as the page's address carries it.
func (f containerFilter) query() url.Values {
	v := url.Values{}
	for name, value := range map[string]string{"device": f.Device, "system": f.System, "show": f.Show, "q": f.Query} {
		if value != "" {
			v.Set(name, value)
		}
	}
	return v
}

// keep returns the rows a filter leaves. A piece of text is looked for in
// the container's name, its image, what it is built on and its device, and
// then among the names of the packages inside, which the row then names.
func (f containerFilter) keep(rows []containerRow) []containerRow {
	out := []containerRow{}
	for _, row := range rows {
		if f.Device != "" && row.DeviceID != f.Device || f.System != "" && row.SystemLabel() != f.System || f.Show == "unread" && !row.Unread() || f.Show == "late" && len(row.Late) == 0 {
			continue
		}
		if f.Query != "" {
			for _, pkg := range row.Packages {
				if strings.Contains(strings.ToLower(pkg.Name), f.Query) {
					if len(row.Has) < 3 {
						row.Has = append(row.Has, pkg)
					} else {
						row.More++
					}
				}
			}
			about := strings.ToLower(strings.Join([]string{row.Name, row.Image, row.System, row.Version, row.Device, row.ID, row.ImageID}, "\n"))
			if len(row.Has) == 0 && !strings.Contains(about, f.Query) {
				continue
			}
		}
		out = append(out, row)
	}
	return out
}

// webContainers serves the Containers page, the page of one container and
// the spreadsheet.
func (p *Portal) webContainers(mux *http.ServeMux) {
	mux.HandleFunc("GET /containers", p.signedIn(areaInventory, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		f := containerFilterOf(r)
		all, hosts, totals := containersOf(p.Devices())
		// The device is chosen from a list, or found by part of its name
		// when there are too many devices to list.
		choices := make([]pick, 0, len(hosts))
		for _, h := range hosts {
			choices = append(choices, pick{ID: h.ID, Label: h.Name, Note: strconv.Itoa(h.Containers)})
		}
		find := finderOf(choices, f.Device, strings.TrimSpace(text.Clip(r.URL.Query().Get("host"), 200)))
		f.Device = find.Chosen
		rows := f.keep(all)
		type chip struct {
			Label, URL string
			Count      int
			On         bool
		}
		to := func(change func(*containerFilter)) string {
			g := f
			change(&g)
			if q := g.query().Encode(); q != "" {
				// A space as %20: a page writes a plus sign as a character
				// reference, which reads badly in an address.
				return "/containers?" + strings.ReplaceAll(q, "+", "%20")
			}
			return "/containers"
		}
		chips := []chip{{"every system", to(func(g *containerFilter) { g.System = "" }), totals.Containers, f.System == ""}}
		var systems []string
		for name := range totals.BySystem {
			systems = append(systems, name)
		}
		sort.Slice(systems, func(a, b int) bool {
			// What nothing is known about comes last.
			if (systems[a] == "not known") != (systems[b] == "not known") {
				return systems[b] == "not known"
			}
			return strings.ToLower(systems[a]) < strings.ToLower(systems[b])
		})
		for _, name := range systems {
			chips = append(chips, chip{name, to(func(g *containerFilter) { g.System = name }), totals.BySystem[name], f.System == name})
		}
		var on *containerDevice
		for i := range hosts {
			if hosts[i].ID == f.Device {
				on = &hosts[i]
			}
		}
		// Hundreds of containers on every device would make a page nobody reads.
		const most = 300
		shown, turned := turn(rows, most, r)
		render(w, "containers.html", struct {
			view
			Rows  []containerRow
			Hosts []containerDevice
			// Noted are the devices whose reading says something, such
			// as why it could not be made.
			Noted             []containerDevice
			Find              finder
			On                *containerDevice
			Chips             []chip
			Totals            containerTotals
			Filter            containerFilter
			AllURL, UnreadURL string
			LateURL           string
			Found, Most       int
			// Sheet is the spreadsheet of the containers the filters leave.
			Sheet string
			// Turn is where the page stands in the list.
			Turn turning
		}{p.view(r, "Containers", "containers", s), shown, hosts, notedOf(hosts), find, on, chips, totals, f,
			to(func(g *containerFilter) { g.Show = "" }), to(func(g *containerFilter) { g.Show = "unread" }), to(func(g *containerFilter) { g.Show = "late" }), len(rows), most,
			sheetLink("/containers.csv", "device", f.Device, "system", f.System, "show", f.Show, "q", f.Query), turned})
	}))

	// one finds a container by its device and its own ID, among what the
	// devices last reported.
	one := func(device, id string) (containerRow, bool) {
		if device == "" || id == "" {
			return containerRow{}, false
		}
		rows, _, _ := containersOf(p.Devices())
		for _, row := range rows {
			if row.DeviceID == device && row.ID == id {
				return row, true
			}
		}
		return containerRow{}, false
	}
	mux.HandleFunc("GET /containers/{id}/{container}", p.signedIn(areaInventory, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		row, ok := one(r.PathValue("id"), r.PathValue("container"))
		if !ok {
			http.Error(w, "No device reports a running container by that ID. A container that stopped, or was made again from a newer image, is gone from its device's next report.", http.StatusNotFound)
			return
		}
		q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
		pkgs := []model.Package{}
		for _, pkg := range row.Packages {
			if q == "" || strings.Contains(strings.ToLower(pkg.Name), q) {
				pkgs = append(pkgs, pkg)
			}
		}
		sort.SliceStable(pkgs, func(a, b int) bool { return strings.ToLower(pkgs[a].Name) < strings.ToLower(pkgs[b].Name) })
		const most = 500
		shown := pkgs
		if len(shown) > most {
			shown = shown[:most]
		}
		sheet := url.Values{"device": {row.DeviceID}, "container": {row.ID}}
		render(w, "container.html", struct {
			view
			Row         containerRow
			Packages    []model.Package
			Query, CSV  string
			Found, Most int
			ReadOn      string
		}{p.view(r, row.Name, "containers", s), row, shown, q, "/containers.csv?" + sheet.Encode(), len(pkgs), most, row.ReadAt.UTC().Format("2 Jan 2006 15:04 MST")})
	}))
	mux.HandleFunc("GET /containers.csv", p.signedIn(areaInventory, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		// The page's own filters, and one container when its page asks.
		container := r.URL.Query().Get("container")
		out := sheet(w, "containers", "device", "container", "container id", "image", "image id", "system", "system version", "reading", "note", "read at", "packages", "kind", "package", "package version", "newer version", "security", "fixes")
		// What an update fixes is for whoever may read vulnerabilities.
		fixes := func(u model.Update) []string {
			if can(r, areaVulns, levelRead) {
				return u.CVEs
			}
			return nil
		}
		all, _, _ := containersOf(p.Devices())
		for _, row := range containerFilterOf(r).keep(all) {
			if container != "" && row.ID != container {
				continue
			}
			about := []string{plain(row.Device), plain(row.Name), plain(row.ID), plain(row.Image), plain(row.ImageID), plain(row.System), plain(row.Version),
				plain(row.StateLabel()), plain(row.Note), row.ReadAt.UTC().Format(time.RFC3339), fmt.Sprint(row.Count)}
			if len(row.Packages) == 0 {
				// A container with nothing listed still has its line.
				out.Write(append(about, "", "", "", "", "", ""))
				continue
			}
			late := map[string]model.Update{}
			for _, u := range row.Late {
				late[u.Name] = u
			}
			for _, pkg := range row.Packages {
				u, security := late[pkg.Name], ""
				if u.Security || len(u.CVEs) > 0 {
					security = "yes"
				}
				out.Write(append(about[:len(about):len(about)], plain(pkg.Kind), plain(pkg.Name), plain(pkg.Version), plain(u.Target), security, plain(strings.Join(fixes(u), " "))))
			}
		}
		out.Flush()
	}))
}
