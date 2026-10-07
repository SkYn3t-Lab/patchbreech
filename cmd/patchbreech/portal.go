// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Device is one thing the portal knows about: a machine with an agent on it.
type Device struct {
	ID         string    `json:"id"`
	SecretHash string    `json:"secret_hash"`
	Name       string    `json:"name"`
	Enrolled   time.Time `json:"enrolled"`
	LastSeen   time.Time `json:"last_seen"`
	Revoked    bool      `json:"revoked,omitempty"`
	Report     *Report   `json:"report,omitempty"`
	// ManualTags are the tags put on the device by hand. Tags is the full
	// list, with the dynamic tags that currently match, worked out on read.
	ManualTags []string  `json:"tags,omitempty"`
	Tags       []string  `json:"-"`
	Caps       Caps      `json:"caps"`
	LastPoll   time.Time `json:"last_poll,omitempty"`
	// Parent is the device whose agent looks after this one, for a device
	// that runs no agent of its own. Such a device has no secret: it cannot
	// speak to the portal, only be spoken for.
	Parent string `json:"parent,omitempty"`
	// Seen is when each pending update was first reported, which is what a
	// policy that waits before installing counts from.
	Seen map[string]time.Time `json:"seen,omitempty"`
	// Packages is how many pieces of software the device last reported.
	// The list itself is kept in a file of its own, beside the device's.
	Packages int `json:"packages,omitempty"`
}

type enrolToken struct {
	Hash    string    `json:"hash"`
	Expires time.Time `json:"expires"`
}

// Portal holds every device and what is pending on it. Its state lives as
// files in one directory; secrets are stored only as hashes.
type Portal struct {
	mu      sync.Mutex
	dir     string
	secure  bool // cookies are marked Secure
	proxied bool // a reverse proxy in front names the real client

	Admin  string       `json:"admin_hash"`
	Tokens []enrolToken `json:"enrol_tokens"`
	Seeded bool         `json:"seeded"` // the default tags have been made
	// SeededTags names every default tag this portal has been given, so
	// that a default added by a later version arrives once and one the
	// operator deleted stays deleted.
	SeededTags []string `json:"seeded_tags,omitempty"`
	// Settings is what the owner has changed on the Settings page.
	Settings Settings `json:"settings"`

	startLevel string // the log level the portal was started with
	pruned     string // the day the activity record was last pruned

	scripts map[string]*Script
	jobs    map[string]*Job
	tasks   map[string]*Task
	tags    map[string]*Tag
	events  []Event

	devices  map[string]*Device
	accounts map[string]*Account
	sessions map[string]*session
	failures []time.Time // recent failed sign-ins and enrolments
}

// session is one signed-in browser. It is stored under the hash of its
// cookie, so the file that keeps sessions across a restart cannot be used
// to sign in.
type session struct {
	CSRF    string    `json:"csrf"`
	Expires time.Time `json:"expires"`
	// User is the account that signed in. It is empty for a session opened
	// with the administrator token.
	User string `json:"user,omitempty"`
}

// saveSessions keeps the unexpired sessions, so that restarting the portal
// does not sign everybody out. Callers hold the lock.
func (p *Portal) saveSessions() {
	for k, s := range p.sessions {
		if time.Now().After(s.Expires) {
			delete(p.sessions, k)
		}
	}
	writeJSON(filepath.Join(p.dir, "sessions.json"), p.sessions)
}

// newSecret returns n random bytes as hex. Secrets this long need no slow
// password hash: a plain SHA-256 of 256 random bits cannot be guessed.
func newSecret(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func hashOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func sameHash(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// writeJSON replaces a file in one step, readable by its owner alone.
func writeJSON(path string, v any) error {
	err := func() error {
		b, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return err
		}
		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, b, 0o600); err != nil {
			return err
		}
		return os.Rename(tmp, path)
	}()
	if err != nil {
		logf("error", "Could not save the portal's state: what changed is in memory only and will be lost on a restart", "file", path, "why", err.Error())
	}
	return err
}

// OpenPortal loads the data directory, creating it on first use. On first
// use it also writes the administrator token to a file for the operator to
// read once and remove.
func OpenPortal(dir string) (*Portal, error) {
	p := &Portal{dir: dir, devices: map[string]*Device{}, sessions: map[string]*session{}}
	if err := os.MkdirAll(filepath.Join(dir, "devices"), 0o700); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(dir, "software"), 0o700); err != nil {
		return nil, err
	}
	b, err := os.ReadFile(filepath.Join(dir, "portal.json"))
	switch {
	case errors.Is(err, os.ErrNotExist):
		token := newSecret(32)
		p.Admin = hashOf(token)
		tokenFile := filepath.Join(dir, "admin-token")
		if err := os.WriteFile(tokenFile, []byte(token+"\n"), 0o600); err != nil {
			return nil, err
		}
		if err := p.save(); err != nil {
			return nil, err
		}
		logf("info", "First start: the administrator token is in "+tokenFile+"; read it, keep it somewhere safe and delete the file")
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(b, p); err != nil {
			return nil, fmt.Errorf("portal.json: %w", err)
		}
	}
	p.loadWork()
	p.loadEvents()
	p.loadAccounts()
	if b, err := os.ReadFile(filepath.Join(dir, "sessions.json")); err == nil {
		json.Unmarshal(b, &p.sessions)
		if p.sessions == nil {
			p.sessions = map[string]*session{}
		}
	}
	given := map[string]bool{}
	for _, name := range p.SeededTags {
		given[name] = true
	}
	added := false
	for _, t := range defaultTags() {
		if given[t.Name] {
			continue
		}
		if p.tags[t.Name] == nil {
			tag := t
			p.tags[t.Name] = &tag
			p.put("tags", t.Name, &tag)
		}
		p.SeededTags = append(p.SeededTags, t.Name)
		added = true
	}
	if added || !p.Seeded {
		p.Seeded = true
		if err := p.save(); err != nil {
			return nil, err
		}
	}
	files, _ := filepath.Glob(filepath.Join(dir, "devices", "*.json"))
	for _, f := range files {
		var d Device
		if b, err := os.ReadFile(f); err == nil && json.Unmarshal(b, &d) == nil && d.ID != "" {
			p.devices[d.ID] = &d
		}
	}
	return p, nil
}

func (p *Portal) save() error { return writeJSON(filepath.Join(p.dir, "portal.json"), p) }

func (p *Portal) saveDevice(d *Device) error {
	return writeJSON(filepath.Join(p.dir, "devices", d.ID+".json"), d)
}

// throttled reports whether too many sign-ins or enrolments have failed in
// the last minute, which slows guessing to a crawl.
func (p *Portal) throttled() bool {
	cut := time.Now().Add(-time.Minute)
	kept := p.failures[:0]
	for _, t := range p.failures {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	p.failures = kept
	return len(p.failures) >= p.cfg().SignInFailures
}

// NewEnrolToken makes a one-time token that lets one agent join, for as
// long as the settings say, a day unless changed.
func (p *Portal) NewEnrolToken() (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	token := newSecret(16)
	p.Tokens = append(p.Tokens, enrolToken{hashOf(token), time.Now().Add(time.Duration(p.cfg().EnrolHours) * time.Hour)})
	return token, p.save()
}

// Enrol trades a one-time token for a device identity and its secret.
func (p *Portal) Enrol(token, name string) (id, secret string, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.throttled() {
		return "", "", errThrottled
	}
	want, found := hashOf(token), -1
	for i, t := range p.Tokens {
		if sameHash(t.Hash, want) && time.Now().Before(t.Expires) {
			found = i
		}
	}
	if found < 0 {
		p.failures = append(p.failures, time.Now())
		return "", "", errDenied
	}
	p.Tokens = append(p.Tokens[:found], p.Tokens[found+1:]...)
	id, secret = newSecret(6), newSecret(32)
	d := &Device{ID: id, SecretHash: hashOf(secret), Name: clip(name, 255), Enrolled: time.Now()}
	p.devices[id] = d
	if err := p.saveDevice(d); err != nil {
		return "", "", err
	}
	return id, secret, p.save()
}

var (
	errDenied    = errors.New("not recognised")
	errThrottled = errors.New("too many failed attempts; wait a minute")
)

// Accept stores a device's report after checking the device's secret.
func (p *Portal) Accept(id, secret string, r *Report) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	d := p.devices[id]
	if d == nil || d.Revoked || !sameHash(d.SecretHash, hashOf(secret)) {
		return errDenied
	}
	// The agent's own log lines go to that device's daily files, not into
	// its record, which is rewritten with every report.
	lines := r.Log
	r.Log = nil
	if len(lines) > 2000 {
		lines = lines[len(lines)-2000:]
	}
	for i := range lines {
		lines[i] = redact(clip(strings.ReplaceAll(lines[i], "\n", " "), 2000))
	}
	logAppend("device-"+id, lines)
	// A report is data from another machine: bound everything it can grow.
	r.Hostname, r.OS, r.Arch, r.Agent = clip(r.Hostname, 255), clip(r.OS, 32), clip(r.Arch, 32), clip(r.Agent, 32)
	if len(r.Updates) > 20000 {
		r.Updates = r.Updates[:20000]
	}
	for i := range r.Updates {
		u := &r.Updates[i]
		u.Provider, u.Name, u.Current, u.Target, u.Blocked = clip(u.Provider, 32), clip(u.Name, 255), clip(u.Current, 255), clip(u.Target, 255), clip(u.Blocked, 255)
	}
	if r.Hostname != "" {
		d.Name = r.Hostname
	}
	// The devices this agent looks after arrive inside its report.
	targets := r.Targets
	r.Targets = nil
	if len(targets) > 200 {
		targets = targets[:200]
	}
	for i := range targets {
		t := &targets[i]
		name := clip(t.Name, 255)
		if name == "" {
			continue
		}
		cid := hashOf(id + "/" + name)[:12]
		c := p.devices[cid]
		if c == nil {
			c = &Device{ID: cid, Name: name, Parent: id, Enrolled: time.Now()}
			p.devices[cid] = c
			p.note(d.Name, "Began looking after "+name)
		}
		if c.Parent != id || c.Revoked {
			continue
		}
		tr := t.Report
		tr.Targets = nil
		tr.Hostname, tr.OS, tr.Arch, tr.Agent = name, clip(tr.OS, 32), clip(tr.Arch, 32), clip(tr.Agent, 32)
		if len(tr.Updates) > 20000 {
			tr.Updates = tr.Updates[:20000]
		}
		for k := range tr.Updates {
			u := &tr.Updates[k]
			u.Provider, u.Name, u.Current, u.Target, u.Blocked = clip(u.Provider, 32), clip(u.Name, 255), clip(u.Current, 255), clip(u.Target, 255), clip(u.Blocked, 255)
		}
		p.keepInventory(c, &tr)
		c.Report, c.LastSeen, c.Caps, c.LastPoll = &tr, time.Now(), t.Caps, d.LastPoll
		c.remember(c.LastSeen)
		p.saveDevice(c)
	}
	p.keepInventory(d, r)
	d.Report, d.LastSeen = r, time.Now()
	d.remember(d.LastSeen)
	return p.saveDevice(d)
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// Devices returns a copy of every device, by name.
func (p *Portal) Devices() []Device {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]Device, 0, len(p.devices))
	for _, d := range p.devices {
		c := *d
		p.effective(&c)
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Revoke ends a device's access. Its record stays, for the history.
func (p *Portal) Revoke(who, id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	d := p.devices[id]
	if d == nil {
		return errDenied
	}
	d.Revoked = true
	p.note(who, "Ended access for device "+d.Name)
	return p.saveDevice(d)
}

// readBody decodes a JSON request of bounded size.
func readBody(w http.ResponseWriter, r *http.Request, limit int64, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return false
	}
	return true
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func deny(w http.ResponseWriter, err error) {
	if errors.Is(err, errThrottled) {
		http.Error(w, err.Error(), http.StatusTooManyRequests)
		return
	}
	http.Error(w, "not authorised", http.StatusUnauthorized)
}

// api serves the two calls an agent makes.
func (p *Portal) api(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/enrol", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Token, Hostname string }
		if !readBody(w, r, 64<<10, &in) {
			return
		}
		id, secret, err := p.Enrol(in.Token, in.Hostname)
		if err != nil {
			deny(w, err)
			return
		}
		logf("info", "Enrolled device", "device", id, "name", in.Hostname, "from", p.remote(r))
		reply(w, map[string]string{"id": id, "secret": secret})
	})
	mux.HandleFunc("POST /api/v1/report", func(w http.ResponseWriter, r *http.Request) {
		id, secret, _ := strings.Cut(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), ".")
		var in Report
		if !readBody(w, r, 8<<20, &in) {
			return
		}
		if err := p.Accept(id, secret, &in); err != nil {
			deny(w, err)
			return
		}
		reply(w, map[string]any{"ok": true})
	})
	bearer := func(r *http.Request) (string, string) {
		id, secret, _ := strings.Cut(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), ".")
		return id, secret
	}
	mux.HandleFunc("POST /api/v1/poll", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Caps Caps }
		if !readBody(w, r, 64<<10, &in) {
			return
		}
		id, secret := bearer(r)
		tasks, err := p.Poll(id, secret, in.Caps)
		if err != nil {
			deny(w, err)
			return
		}
		// The agent takes its log settings and its scan interval from here.
		c := p.Cfg()
		reply(w, map[string]any{"tasks": tasks, "log_days": c.LogDays, "log_level": c.AgentLogLevel, "scan_seconds": c.AgentScanMinutes * 60})
	})
	mux.HandleFunc("POST /api/v1/result", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID, State string
			Results   []StepResult
		}
		if !readBody(w, r, 8<<20, &in) {
			return
		}
		id, secret := bearer(r)
		if err := p.Finish(id, secret, in.ID, in.State, in.Results); err != nil {
			deny(w, err)
			return
		}
		reply(w, map[string]any{"ok": true})
	})
}

// portalCmd runs the portal.
func portalCmd() {
	listen := flag.String("listen", env("LISTEN", "127.0.0.1:8480"), "address to listen on")
	dir := flag.String("data", env("DATA", "./patchbreech-data"), "directory for the portal's state")
	cert := flag.String("tls-cert", env("TLS_CERT", ""), "TLS certificate file; with --tls-key, serve HTTPS directly")
	key := flag.String("tls-key", env("TLS_KEY", ""), "TLS private key file")
	proxied := flag.Bool("behind-proxy", envBool("BEHIND_PROXY"), "a reverse proxy in front terminates TLS; mark cookies Secure")
	logReady := logFlags("portal")
	flag.Parse()
	logReady(filepath.Join(*dir, "logs"))

	p, err := OpenPortal(*dir)
	if err != nil {
		logf("fatal", "Cannot open the data directory: "+err.Error())
		os.Exit(1)
	}
	p.secure = *cert != "" || *proxied
	// From here on the Settings page decides how long logs are kept and,
	// unless it says "what it was started with", how much is written out.
	p.mu.Lock()
	p.startLevel = flag.Lookup("log-level").Value.String()
	p.applySettings()
	p.mu.Unlock()
	p.proxied = *proxied

	mux := http.NewServeMux()
	p.api(mux)
	p.web(mux)
	p.web2(mux)
	p.webAccounts(mux)
	p.webOverview(mux)
	p.webSecondFactor(mux)
	p.webReport(mux)
	p.webLogs(mux)
	p.webSettings(mux)
	p.webInventory(mux)
	p.webVulns(mux)
	p.webAPI(mux)
	srv := &http.Server{
		Addr:              *listen,
		Handler:           accessLog(secureHeaders(mux), p.remote, portalRoutine),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go p.runScheduler(ctx)
	go func() {
		<-ctx.Done()
		shut, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		srv.Shutdown(shut)
	}()
	logf("info", "patchbreech "+version+" portal listening on "+*listen)
	if *cert != "" {
		err = srv.ListenAndServeTLS(*cert, *key)
	} else {
		err = srv.ListenAndServe()
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		logf("fatal", err.Error())
		os.Exit(1)
	}
}

// remote is the address a request came from. Behind a reverse proxy that is
// what the proxy says, because the connection itself comes from the proxy.
func (p *Portal) remote(r *http.Request) string {
	if p.proxied {
		if first, _, _ := strings.Cut(r.Header.Get("X-Forwarded-For"), ","); strings.TrimSpace(first) != "" {
			return strings.TrimSpace(first)
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// portalRoutine says how loudly to log a request that went well. Pages
// being read and agents checking in are routine; a person changing
// something is worth a line.
func portalRoutine(r *http.Request) string {
	// Agents check in all day; a program that changes something through the
	// API is logged as a person would be.
	if r.Method == http.MethodGet || r.Method == http.MethodHead || strings.HasPrefix(r.URL.Path, "/api/v1/") {
		return "debug"
	}
	return "info"
}

// secureHeaders tells the browser to load nothing from anywhere else, run no
// inline script, and never show the portal inside another page.
func secureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}
