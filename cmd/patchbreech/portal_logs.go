package main

import (
	"net/http"
	"strings"
)

// webLogs serves the portal's own recent log, for an admin: the last few
// hundred lines at every level, whatever level is being written out, so
// that the detail is there when something has just gone wrong.
func (p *Portal) webLogs(mux *http.ServeMux) {
	level := func(r *http.Request) string {
		l := r.URL.Query().Get("level")
		if _, ok := logLevels[l]; !ok || l == "fatal" {
			return "info"
		}
		return l
	}
	mux.HandleFunc("GET /logs", p.signedIn(func(w http.ResponseWriter, r *http.Request, s *session) {
		lines := logTail(0, level(r))
		// Newest first, like the activity page.
		for i, j := 0, len(lines)-1; i < j; i, j = i+1, j-1 {
			lines[i], lines[j] = lines[j], lines[i]
		}
		render(w, "logs.html", struct {
			view
			Level  string
			Levels []string
			Lines  []string
			Kept   int
		}{p.view(r, "Logs", "logs", s), level(r), []string{"debug", "info", "warn", "error"}, lines, logRingSize})
	}))
	mux.HandleFunc("GET /logs.txt", p.signedIn(func(w http.ResponseWriter, r *http.Request, s *session) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="patchbreech-portal.log"`)
		w.Write([]byte(strings.Join(logTail(0, "debug"), "\n") + "\n"))
	}))
}
