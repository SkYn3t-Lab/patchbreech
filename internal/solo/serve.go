// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

// Package solo is the HTTP interface of the container updater when it runs
// alone on a machine: start a run, see what is waiting, read how the last ones
// went. A portal is not involved.
package solo

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

const (
	runsKept  = 500              // how many past runs are remembered
	refusals  = 10               // wrong tokens a minute, before all are refused for the rest of it
	askMost   = 8 << 10          // the most a request may carry
	runLimit  = 30 * time.Minute // for a run that was asked for here
	eventWait = 25 * time.Second // between two signs of life on the event stream
)

// Container is one container as the interface tells of it.
type Container struct {
	Name    string `json:"name"`
	Image   string `json:"image"`
	ImageID string `json:"image_id"`
	Running bool   `json:"running"`
	// What the last run or look found.
	State  string `json:"state,omitempty"`
	Update bool   `json:"update_available"`
	Newer  string `json:"latest,omitempty"`
	Error  string `json:"error,omitempty"`
}

// Run is one run or look, and how it went.
type Run struct {
	Began      time.Time
	Took       time.Duration
	Look       bool // nothing was to be changed
	Result     updates.Result
	Containers []Container
}

// Ask is what a request wants a run to be about. Nil lets everything through.
type Ask struct {
	Only func(name, image string) bool
	Look bool
}

// Server answers the requests. Do carries a run out and List tells of every
// container this updater looks after; both are given before it is started.
type Server struct {
	Do     func(ctx context.Context, a Ask) Run
	List   func(ctx context.Context) ([]Container, error)
	Alive  func() error // nil while the schedule is kept
	Config map[string]any

	key    [32]byte
	turn   chan struct{} // held by the run under way
	mu     sync.Mutex
	runs   []Run // the oldest first
	total  int
	passed int // runs of the schedule left out, because one was under way
	wrong  []time.Time
	ears   map[chan string]bool
}

// New makes one that answers to a token.
func New(token string) (*Server, error) {
	if len(token) < 16 {
		return nil, errors.New("the token has fewer than 16 characters, which is too easy to guess")
	}
	return &Server{key: sha256.Sum256([]byte(token)), turn: make(chan struct{}, 1), ears: map[chan string]bool{}}, nil
}

// errBusy is a run asked for while another is under way.
var errBusy = errors.New("another run is already under way")

// Run carries one out when none is under way, and otherwise waits for its
// turn or, with now, gives up at once.
func (s *Server) Run(ctx context.Context, a Ask, now bool) (Run, error) {
	select {
	case s.turn <- struct{}{}:
	default:
		if now {
			return Run{}, errBusy
		}
		select {
		case s.turn <- struct{}{}:
		case <-ctx.Done():
			return Run{}, ctx.Err()
		}
	}
	defer func() { <-s.turn }()
	s.say("scan_started", map[string]any{"look": a.Look})
	r := s.Do(ctx, a)
	s.mu.Lock()
	s.total++
	s.runs = append(s.runs, r)
	if len(s.runs) > runsKept {
		s.runs = s.runs[1:]
	}
	s.mu.Unlock()
	for _, c := range r.Containers {
		if c.State == "updated" || c.State == "failed" {
			s.say("container_"+c.State, c)
		}
	}
	s.say("scan_completed", counts(r))
	return r, nil
}

// Scheduled is a run of the schedule, which is left out while one that was
// asked for is still under way.
func (s *Server) Scheduled(ctx context.Context) (Run, bool) {
	r, err := s.Run(ctx, Ask{}, true)
	if err != nil {
		s.mu.Lock()
		s.passed++
		s.mu.Unlock()
		logs.Logf("info", "This run of the schedule is left out: "+err.Error())
	}
	return r, err == nil
}

func counts(r Run) map[string]any {
	return map[string]any{"scanned": r.Result.Scanned, "updated": r.Result.Updated, "failed": r.Result.Failed, "skipped": r.Result.Skipped, "available": r.Result.Available}
}

// say tells whoever listens to the event stream.
func (s *Server) say(kind string, data any) {
	b, err := json.Marshal(map[string]any{"type": kind, "timestamp": time.Now().UTC().Format(time.RFC3339), "data": data})
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for ear := range s.ears {
		select {
		case ear <- "event: " + kind + "\ndata: " + string(b) + "\n\n":
		default: // one that does not keep up misses it
		}
	}
}

// allowed holds the token to the right one, in a time that says nothing about
// it, and slows down whoever guesses.
func (s *Server) allowed(r *http.Request) (int, string) {
	given, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	sum := sha256.Sum256([]byte(given))
	right := ok && subtle.ConstantTimeCompare(sum[:], s.key[:]) == 1
	s.mu.Lock()
	defer s.mu.Unlock()
	since := time.Now().Add(-time.Minute)
	for len(s.wrong) > 0 && s.wrong[0].Before(since) {
		s.wrong = s.wrong[1:]
	}
	if len(s.wrong) >= refusals {
		return http.StatusTooManyRequests, "too many requests with a wrong token; wait a minute"
	}
	if !right {
		s.wrong = append(s.wrong, time.Now())
		return http.StatusUnauthorized, "this needs the token of this updater, in the header Authorization: Bearer <token>"
	}
	return 0, ""
}

func answer(w http.ResponseWriter, status int, v map[string]any) {
	v["api_version"], v["timestamp"] = "v1", time.Now().UTC().Format(time.RFC3339)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func refuse(w http.ResponseWriter, status int, why string) {
	if status == http.StatusTooManyRequests {
		w.Header().Set("Retry-After", "60")
	}
	answer(w, status, map[string]any{"error": why})
}

// Handler is every address of the interface.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	// Whether it is well is no secret, and whatever watches it has no token.
	mux.HandleFunc("GET /v1/health", func(w http.ResponseWriter, r *http.Request) {
		if s.Alive != nil {
			if err := s.Alive(); err != nil {
				refuse(w, http.StatusServiceUnavailable, err.Error())
				return
			}
		}
		answer(w, http.StatusOK, map[string]any{"status": "ok"})
	})
	on := func(at string, f http.HandlerFunc) {
		mux.HandleFunc(at, func(w http.ResponseWriter, r *http.Request) {
			if status, why := s.allowed(r); status != 0 {
				refuse(w, status, why)
				return
			}
			f(w, r)
		})
	}
	on("POST /v1/update", func(w http.ResponseWriter, r *http.Request) { s.start(w, r, false) })
	on("POST /v1/check", func(w http.ResponseWriter, r *http.Request) { s.start(w, r, true) })
	on("GET /v1/containers", s.containers)
	on("GET /v1/images", s.images)
	on("GET /v1/status", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if len(s.runs) == 0 {
			answer(w, http.StatusOK, map[string]any{"summary": nil})
			return
		}
		last := s.runs[len(s.runs)-1]
		answer(w, http.StatusOK, map[string]any{"summary": counts(last), "began": last.Began.UTC().Format(time.RFC3339), "containers": some(last.Containers)})
	})
	on("GET /v1/history", s.history)
	on("GET /v1/config", func(w http.ResponseWriter, r *http.Request) {
		answer(w, http.StatusOK, map[string]any{"config": s.Config})
	})
	on("GET /v1/metrics", s.metrics)
	on("GET /v1/events", s.events)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		refuse(w, http.StatusNotFound, "there is nothing at this address; the manual lists what there is (docs/CONTAINERS.md)")
	})
	return http.MaxBytesHandler(mux, askMost)
}

func some(list []Container) []Container {
	if list == nil {
		return []Container{}
	}
	return list
}

// start has a run made, for the containers or images a request names.
func (s *Server) start(w http.ResponseWriter, r *http.Request, look bool) {
	q := r.URL.Query()
	only, err := narrowed(q["container"], q["image"])
	if err != nil {
		refuse(w, http.StatusBadRequest, err.Error())
		return
	}
	limit := runLimit
	if v := q.Get("timeout"); v != "" {
		asked, err := time.ParseDuration(v)
		if err != nil || asked <= 0 {
			refuse(w, http.StatusBadRequest, "timeout is a time such as 90s or 10m")
			return
		}
		limit = min(limit, asked)
	}
	a := Ask{Only: only, Look: look}
	if q.Get("async") == "true" {
		if len(s.turn) > 0 && only == nil {
			refuse(w, http.StatusTooManyRequests, errBusy.Error())
			return
		}
		go func() {
			// Whoever asked is gone by then, and the run is carried out.
			ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), limit)
			defer cancel()
			if _, err := s.Run(ctx, a, false); err != nil {
				logs.Logf("warn", "A run that was asked for was not made: "+err.Error())
			}
		}()
		answer(w, http.StatusAccepted, map[string]any{"message": "the run has begun"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), limit)
	defer cancel()
	http.NewResponseController(w).SetWriteDeadline(time.Now().Add(limit + time.Minute))
	run, err := s.Run(ctx, a, only == nil)
	switch {
	case errors.Is(err, errBusy):
		refuse(w, http.StatusTooManyRequests, err.Error())
	case err != nil:
		refuse(w, http.StatusServiceUnavailable, "its turn did not come in time: another run is still under way")
	default:
		answer(w, http.StatusOK, map[string]any{"summary": counts(run), "containers": some(run.Containers),
			"timing": map[string]any{"duration_ms": run.Took.Milliseconds(), "duration": run.Took.Round(time.Millisecond).String()}})
	}
}

// narrowed makes one test out of the containers and the images a request
// names. A container can be a pattern; an image without a tag is that image
// with any.
func narrowed(containers, images []string) (func(name, image string) bool, error) {
	names, err := updates.Patterns(containers...)
	if err != nil {
		return nil, err
	}
	var refs []*regexp.Regexp
	for _, list := range images {
		for _, image := range updates.Labels(list) {
			end := "$"
			if !strings.ContainsAny(image[strings.LastIndex(image, "/")+1:], ":@") {
				end = "(?:[:@].*)?$"
			}
			refs = append(refs, regexp.MustCompile("^"+regexp.QuoteMeta(image)+end))
		}
	}
	if len(names)+len(refs) == 0 {
		return nil, nil
	}
	has := func(list []*regexp.Regexp, s string) bool {
		for _, re := range list {
			if re.MatchString(s) {
				return true
			}
		}
		return len(list) == 0
	}
	return func(name, image string) bool { return has(names, name) && has(refs, image) }, nil
}

// listed is every container, with what the last run or look found of each.
func (s *Server) listed(w http.ResponseWriter, r *http.Request) ([]Container, bool) {
	list, err := s.List(r.Context())
	if err != nil {
		refuse(w, http.StatusBadGateway, "the container engine did not say which containers there are: "+err.Error())
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	found := map[string]Container{}
	for _, run := range s.runs {
		for _, c := range run.Containers {
			found[c.Name] = c
		}
	}
	for i := range list {
		if was, ok := found[list[i].Name]; ok {
			list[i].State, list[i].Update, list[i].Newer, list[i].Error = was.State, was.Update, was.Newer, was.Error
		}
	}
	return some(list), true
}

func (s *Server) containers(w http.ResponseWriter, r *http.Request) {
	if list, ok := s.listed(w, r); ok {
		answer(w, http.StatusOK, map[string]any{"containers": list, "count": len(list)})
	}
}

func (s *Server) images(w http.ResponseWriter, r *http.Request) {
	list, ok := s.listed(w, r)
	if !ok {
		return
	}
	type image struct {
		Name       string `json:"name"`
		ID         string `json:"image_id"`
		Containers int    `json:"containers"`
	}
	out, at := []image{}, map[string]int{}
	for _, c := range list {
		i, known := at[c.Image+" "+c.ImageID]
		if !known {
			i = len(out)
			at[c.Image+" "+c.ImageID] = i
			out = append(out, image{c.Image, c.ImageID, 0})
		}
		out[i].Containers++
	}
	answer(w, http.StatusOK, map[string]any{"images": out, "count": len(out)})
}

func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var since, until time.Time
	for name, to := range map[string]*time.Time{"since": &since, "until": &until} {
		if v := q.Get(name); v != "" {
			t, err := time.Parse(time.RFC3339, v)
			if err != nil {
				refuse(w, http.StatusBadRequest, name+" is a time such as 2026-12-28T05:00:00Z")
				return
			}
			*to = t
		}
	}
	limit := runsKept
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			refuse(w, http.StatusBadRequest, "limit is a number of runs, from 1")
			return
		}
		limit = n
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []map[string]any{}
	for i := len(s.runs) - 1; i >= 0 && len(out) < limit; i-- {
		run := s.runs[i]
		if !since.IsZero() && run.Began.Before(since) || !until.IsZero() && run.Began.After(until) {
			continue
		}
		e := counts(run)
		e["timestamp"], e["look"], e["containers"] = run.Began.UTC().Format(time.RFC3339), run.Look, some(run.Containers)
		out = append(out, e)
	}
	answer(w, http.StatusOK, map[string]any{"entries": out, "count": len(out)})
}

// metrics is the last run in numbers, in the text format of Prometheus.
func (s *Server) metrics(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var last Run
	if len(s.runs) > 0 {
		last = s.runs[len(s.runs)-1]
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	for _, m := range []struct {
		name, kind, help string
		value            int
	}{
		{"containers_scanned", "gauge", "Containers looked at in the last run.", last.Result.Scanned},
		{"containers_updated", "gauge", "Containers updated in the last run.", last.Result.Updated},
		{"containers_failed", "gauge", "Containers whose update failed in the last run.", last.Result.Failed},
		{"containers_skipped", "gauge", "Containers left alone in the last run, each for a reason in the log.", last.Result.Skipped},
		{"containers_available", "gauge", "Containers with an update that was only reported in the last run.", last.Result.Available},
		{"scans_total", "counter", "Runs since the start.", s.total},
		{"scans_skipped_total", "counter", "Runs of the schedule left out because another was under way.", s.passed},
	} {
		fmt.Fprintf(w, "# HELP patchbreech_%s %s\n# TYPE patchbreech_%s %s\npatchbreech_%s %d\n", m.name, m.help, m.name, m.kind, m.name, m.value)
	}
}

// events is a stream of what happens, for as long as somebody listens.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	ear := make(chan string, 32)
	s.mu.Lock()
	if len(s.ears) >= 20 {
		s.mu.Unlock()
		refuse(w, http.StatusTooManyRequests, "twenty listen already")
		return
	}
	s.ears[ear] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.ears, ear)
		s.mu.Unlock()
	}()
	out := http.NewResponseController(w)
	out.SetWriteDeadline(time.Time{})
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	out.Flush()
	beat := time.NewTicker(eventWait)
	defer beat.Stop()
	for {
		line := ": still here\n\n"
		select {
		case <-r.Context().Done():
			return
		case line = <-ear:
		case <-beat.C:
		}
		if _, err := w.Write([]byte(line)); err != nil {
			return
		}
		out.Flush()
	}
}
