// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// webLogs serves the Logs page, for an admin: the portal's own log, and
// the log each device's agent has sent, a day at a time for as long as logs
// are kept. For the portal there is also "now": the newest lines, held in
// memory at every level whatever level is being written to the files.
func (p *Portal) webLogs(mux *http.ServeMux) {
	// which works out whose log and which day a request is for. An unknown
	// device or a day there is no file for falls back to what there is.
	which := func(r *http.Request) (name, deviceID, deviceName, day, level string, days []string) {
		q := r.URL.Query()
		level = q.Get("level")
		if _, ok := logs.Levels[level]; !ok || level == "fatal" {
			level = "info"
		}
		name = "portal"
		if id := q.Get("of"); id != "" {
			p.mu.Lock()
			d := p.devices[id]
			p.done()
			if d != nil {
				name, deviceID, deviceName = "device-"+id, id, d.Name
				if level == "info" && q.Get("level") == "" {
					level = "debug" // a device's log is read for its detail
				}
			}
		}
		days = logs.DaysOf(name)
		day = q.Get("day")
		known := false
		for _, d := range days {
			known = known || d == day
		}
		if !known {
			day = "now"
			if deviceID != "" {
				day = ""
				if len(days) > 0 {
					day = days[0]
				}
			}
		}
		return
	}
	mux.HandleFunc("GET /logs", p.signedIn(areaLogs, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		name, deviceID, deviceName, day, level, days := which(r)
		// A search reads the whole of a day's file; without one the page
		// shows its newest lines.
		const most = 5000
		find := strings.TrimSpace(text.Clip(r.URL.Query().Get("q"), 200))
		var lines []string
		found := -1
		switch {
		case day == "now":
			lines = logs.Tail(0, level)
			if find != "" {
				kept := lines[:0:0]
				for _, l := range lines {
					if strings.Contains(strings.ToLower(l), strings.ToLower(find)) {
						kept = append(kept, l)
					}
				}
				lines, found = kept, len(kept)
			}
		case day != "" && find != "":
			lines, found = logs.Find(name, day, level, find, most)
		case day != "":
			lines = logs.Read(name, day, level, most)
		}
		// Newest first, like the activity page.
		for i, j := 0, len(lines)-1; i < j; i, j = i+1, j-1 {
			lines[i], lines[j] = lines[j], lines[i]
		}
		base := url.Values{}
		if deviceID != "" {
			base.Set("of", deviceID)
		}
		// The devices whose log can be opened from here: those whose name
		// holds what was asked for, the first few of them. Whether each has
		// a log is looked up on disk, so only those few are looked at,
		// however many devices there are.
		type device struct{ ID, Name string }
		const offered = 30
		var devices []device
		want := strings.ToLower(strings.TrimSpace(text.Clip(r.URL.Query().Get("device"), 200)))
		more := false
		if deviceID == "" {
			all := p.Devices()
			sort.Slice(all, func(a, b int) bool { return strings.ToLower(all[a].Name) < strings.ToLower(all[b].Name) })
			looked := 0
			for _, d := range all {
				if want != "" && !strings.Contains(strings.ToLower(d.Name), want) {
					continue
				}
				if looked == offered {
					more = true
					break
				}
				looked++
				if len(logs.DaysOf("device-"+d.ID)) > 0 {
					devices = append(devices, device{d.ID, d.Name})
				}
			}
		}
		render(w, "logs.html", struct {
			view
			DeviceID, DeviceName string
			Base                 string
			Day, Level           string
			Days, Levels         []string
			Lines                []string
			Devices              []device
			Kept, KeptDays       int
			// Find is the text searched for and Found how many lines hold
			// it, or -1 when nothing was searched for; Most is how many
			// lines a page shows. Want is the device name asked for, and
			// More says more devices matched than are offered.
			Find, Want  string
			Found, Most int
			More        bool
		}{p.view(r, "Logs", "logs", s), deviceID, deviceName, base.Encode(), day, level, days, []string{"debug", "info", "warn", "error"}, lines, devices, logs.RingSize, p.Cfg().LogDays,
			find, want, found, most, more})
	}))
	mux.HandleFunc("GET /logs.txt", p.signedIn(areaLogs, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		name, _, _, day, _, _ := which(r)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		if day == "now" {
			w.Header().Set("Content-Disposition", `attachment; filename="patchbreech-portal-now.log"`)
			w.Write([]byte(strings.Join(logs.Tail(0, "debug"), "\n") + "\n"))
			return
		}
		path := logs.Path(name, day)
		if path == "" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Disposition", `attachment; filename="patchbreech-`+name+"-"+day+`.log"`)
		http.ServeFile(w, r, path)
	}))
}
