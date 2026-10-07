// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"net/http"
	"net/url"
	"strings"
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
		if _, ok := logLevels[level]; !ok || level == "fatal" {
			level = "info"
		}
		name = "portal"
		if id := q.Get("of"); id != "" {
			p.mu.Lock()
			d := p.devices[id]
			p.mu.Unlock()
			if d != nil {
				name, deviceID, deviceName = "device-"+id, id, d.Name
				if level == "info" && q.Get("level") == "" {
					level = "debug" // a device's log is read for its detail
				}
			}
		}
		days = logDaysOf(name)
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
		var lines []string
		if day == "now" {
			lines = logTail(0, level)
		} else if day != "" {
			lines = logRead(name, day, level, 5000)
		}
		// Newest first, like the activity page.
		for i, j := 0, len(lines)-1; i < j; i, j = i+1, j-1 {
			lines[i], lines[j] = lines[j], lines[i]
		}
		base := url.Values{}
		if deviceID != "" {
			base.Set("of", deviceID)
		}
		type device struct{ ID, Name string }
		var devices []device
		for _, d := range p.Devices() {
			if len(logDaysOf("device-"+d.ID)) > 0 {
				devices = append(devices, device{d.ID, d.Name})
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
		}{p.view(r, "Logs", "logs", s), deviceID, deviceName, base.Encode(), day, level, days, []string{"debug", "info", "warn", "error"}, lines, devices, logRingSize, p.Cfg().LogDays})
	}))
	mux.HandleFunc("GET /logs.txt", p.signedIn(areaLogs, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		name, _, _, day, _, _ := which(r)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		if day == "now" {
			w.Header().Set("Content-Disposition", `attachment; filename="patchbreech-portal-now.log"`)
			w.Write([]byte(strings.Join(logTail(0, "debug"), "\n") + "\n"))
			return
		}
		path := logPath(name, day)
		if path == "" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Disposition", `attachment; filename="patchbreech-`+name+"-"+day+`.log"`)
		http.ServeFile(w, r, path)
	}))
}
