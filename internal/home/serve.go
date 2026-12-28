// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package home

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/support"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/version"
	"github.com/SkYn3t-Lab/patchbreech/internal/window"
)

// The page is for this computer alone, and the service behind it may do
// anything on it, so what may talk to it is narrow:
//
//   - It listens on the loopback address.
//   - It answers to its own two names only, so that a page of somebody
//     else's, whose name was made to lead here, is refused.
//   - Whoever opens it sees what is installed, which every account of a
//     computer can see anyway. Only a browser that came in with a code may
//     change something. "patchbreech home open" gets that code with the key
//     in a file that the account which installed this can read.
//   - A change is taken from the page itself and from no other one.

//go:embed web
var web embed.FS

// Name is what the page is called in the address. Browsers lead every name
// under localhost to the computer itself, and a name of its own keeps the
// cookie away from anything else that listens here.
const Name = "patchbreech.localhost"

const (
	cookie    = "patchbreech_home"
	stays     = 90 * 24 * time.Hour
	codeLives = time.Minute
	mostBody  = 1 << 20
	pageLines = 200
)

// Page serves the page and what it asks for.
type Page struct {
	home *Home
	ctx  context.Context // of the service: what a click began outlives the click
	key  []byte
	port string

	mu    sync.Mutex
	codes map[string]time.Time
}

// NewPage makes the page of a computer. key is a secret of 32 bytes or more.
func NewPage(ctx context.Context, h *Home, key []byte, port int) *Page {
	return &Page{home: h, ctx: ctx, key: key, port: strconv.Itoa(port), codes: map[string]time.Time{}}
}

// Handler answers the browser.
func (p *Page) Handler() http.Handler {
	files, err := fs.Sub(web, "web")
	if err != nil {
		panic(err) // the folder is part of the program
	}
	m := http.NewServeMux()
	// A page that reloads asks for its files again and never keeps old ones.
	pages := http.FileServerFS(files)
	m.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		pages.ServeHTTP(w, r)
	})
	m.HandleFunc("GET /in", p.in)
	m.HandleFunc("POST /api/code", p.code)
	m.HandleFunc("GET /api/state", func(w http.ResponseWriter, r *http.Request) {
		s := p.home.State()
		s.May = p.may(r)
		if !s.May {
			s.Left = []Left{} // the folders are other people's as well
		}
		answer(w, s)
	})
	m.HandleFunc("GET /api/programs", func(w http.ResponseWriter, _ *http.Request) { answer(w, p.home.Programs()) })
	m.HandleFunc("GET /api/history", func(w http.ResponseWriter, r *http.Request) {
		from, _ := strconv.Atoi(r.URL.Query().Get("from"))
		lines, all := p.home.History(from, pageLines)
		answer(w, map[string]any{"entries": lines, "all": all})
	})
	give := func(path string, do func(ctx context.Context, b asked) (any, error)) {
		m.HandleFunc("POST /api/"+path, func(w http.ResponseWriter, r *http.Request) {
			if !p.may(r) {
				refuse(w, http.StatusForbidden, "Open patchbreech from its icon or with \"patchbreech home open\" to change anything here.")
				return
			}
			if kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || kind != "application/json" {
				refuse(w, http.StatusUnsupportedMediaType, "A request here is JSON: send it with Content-Type: application/json.")
				return
			}
			var b asked
			d := json.NewDecoder(http.MaxBytesReader(w, r.Body, mostBody))
			d.DisallowUnknownFields()
			if err := d.Decode(&b); err != nil {
				refuse(w, http.StatusBadRequest, "The request could not be read.")
				return
			}
			said, err := do(r.Context(), b)
			if err != nil {
				refuse(w, http.StatusConflict, err.Error())
				return
			}
			answer(w, said)
		})
	}
	change := func(path string, do func(b asked) error) {
		give(path, func(_ context.Context, b asked) (any, error) { return map[string]bool{"ok": true}, do(b) })
	}
	give("source", func(ctx context.Context, b asked) (any, error) { return p.home.FindSource(ctx, b.Key, b.Address) })
	change("source/keep", func(b asked) error { return p.home.KeepSource(p.ctx, b.Key, b.Address) })
	change("source/drop", func(b asked) error { return p.home.DropSource(p.ctx, b.Key) })
	change("check", func(asked) error { go p.home.Look(p.ctx); return nil })
	change("install", func(b asked) error { return p.home.Begin(p.ctx, b.Keys) })
	change("stop", func(asked) error { p.home.Stop(); return nil })
	change("policy", func(b asked) error { return p.home.SetPolicy(b.Key, b.Way) })
	change("skip", func(b asked) error { return p.home.Skip(b.Key) })
	change("skip/back", func(b asked) error { return p.home.Unskip(b.Key) })
	change("schedule", func(b asked) error {
		if b.Schedule == nil {
			return errors.New("There is no schedule in the request.")
		}
		return p.home.SetSchedule(*b.Schedule)
	})
	// A time with updates sets an installation for then; no time takes it back.
	change("once", func(b asked) error {
		if b.At == nil {
			return p.home.ClearOnce()
		}
		return p.home.SetOnce(*b.At, b.Keys)
	})
	change("tell", func(b asked) error { return p.home.SetTell(b.Tell) })
	change("engaged", func(b asked) error { return p.home.SetEngaged(b.Reasons) })
	change("setup", func(asked) error { return p.home.SetUp() })
	change("uninstall", func(b asked) error { return p.home.Uninstall(p.ctx, b.Key) })
	change("uninstall/cancel", func(asked) error { return p.home.CancelRemoval() })
	change("left/delete", func(b asked) error { return p.home.DeleteLeft(b.Key, b.Keys) })
	change("left/keep", func(b asked) error { p.home.KeepLeft(b.Key); return nil })
	change("reinstall", func(b asked) error { return p.home.Reinstall(p.ctx, b.Key) })
	change("rollback", func(b asked) error { return p.home.Rollback(p.ctx, b.Key) })
	change("restart", func(asked) error { return p.home.Restart(p.ctx) })
	return p.guard(m)
}

// asked is what a request may carry.
type asked struct {
	Keys     []string   `json:"keys"`
	Key      string     `json:"key"`
	Way      string     `json:"way"`
	Schedule *Schedule  `json:"schedule"`
	At       *time.Time `json:"at"`
	Tell     string     `json:"tell"`
	Reasons  []string   `json:"reasons"`
	Address  string     `json:"address"`
}

func answer(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func refuse(w http.ResponseWriter, status int, why string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": why})
}

// guard refuses what is not this page's own, and says to the browser what
// the page may load.
func (p *Page) guard(next http.Handler) http.Handler {
	mine := []string{Name + ":" + p.port, "127.0.0.1:" + p.port}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; font-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		if !slices.Contains(mine, strings.ToLower(r.Host)) {
			refuse(w, http.StatusMisdirectedRequest, "This is not the address of this page.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// sum signs words with the key.
func (p *Page) sum(words string) string {
	m := hmac.New(sha256.New, p.key)
	m.Write([]byte(words))
	return hex.EncodeToString(m.Sum(nil))
}

// may says whether a request comes from a browser that was let in and, when
// it changes something, from this page.
func (p *Page) may(r *http.Request) bool {
	// A program that holds the key asks with it. No page can: a page of
	// another site does not know the key, and a browser asks this service
	// first before it sends such a header from one, which is not answered.
	if given, with := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); with {
		return subtle.ConstantTimeCompare([]byte(given), []byte(hex.EncodeToString(p.key))) == 1
	}
	if r.Method != http.MethodGet && r.Header.Get("Origin") != "http://"+r.Host {
		return false
	}
	c, err := r.Cookie(cookie)
	if err != nil {
		return false
	}
	until, sum, ok := strings.Cut(c.Value, ".")
	if !ok || subtle.ConstantTimeCompare([]byte(sum), []byte(p.sum("in until "+until))) != 1 {
		return false
	}
	end, err := strconv.ParseInt(until, 10, 64)
	return err == nil && p.home.now().Unix() < end
}

// code gives a code that lets one browser in, once and soon, to whoever
// has the key.
func (p *Page) code(w http.ResponseWriter, r *http.Request) {
	given, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if subtle.ConstantTimeCompare([]byte(given), []byte(hex.EncodeToString(p.key))) != 1 {
		refuse(w, http.StatusForbidden, "That is not this computer's key.")
		return
	}
	code := rand.Text()
	now := p.home.now()
	p.mu.Lock()
	for old, made := range p.codes {
		if now.Sub(made) > codeLives {
			delete(p.codes, old)
		}
	}
	p.codes[code] = now
	p.mu.Unlock()
	answer(w, map[string]string{"code": code})
}

// in lets a browser in with a code.
func (p *Page) in(w http.ResponseWriter, r *http.Request) {
	code, now := r.URL.Query().Get("code"), p.home.now()
	p.mu.Lock()
	made, known := p.codes[code]
	delete(p.codes, code)
	p.mu.Unlock()
	if known && now.Sub(made) <= codeLives {
		until := strconv.FormatInt(now.Add(stays).Unix(), 10)
		http.SetCookie(w, &http.Cookie{Name: cookie, Value: until + "." + p.sum("in until "+until), Path: "/", MaxAge: int(stays.Seconds()), HttpOnly: true, SameSite: http.SameSiteStrictMode})
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// Waiting is an update as the page shows it.
type Waiting struct {
	Key      string   `json:"key"`
	Provider string   `json:"provider"`
	Name     string   `json:"name"`
	Title    string   `json:"title"` // the name as a person says it
	From     string   `json:"from"`
	To       string   `json:"to"`
	Grade    int      `json:"grade"`
	Security bool     `json:"security"`
	Severity string   `json:"severity"`
	CVEs     []string `json:"cves"`
	// Exploited are those of them that attackers are known to use.
	Exploited []string `json:"exploited"`
	// Likelihood is the highest of their EPSS scores, from 0 to 1.
	Likelihood float32 `json:"likelihood"`
	Restart    string  `json:"restart"`
	Blocked    string  `json:"blocked"`
	Way        string  `json:"way"`
	Skipped    bool    `json:"skipped"`
}

// supportSoon is how many days before its end a system's support counts as
// ending, the same as on the portal.
const supportSoon = 180

// State is all the page shows but the software and the history.
type State struct {
	Host     string            `json:"host"`
	System   string            `json:"system"`
	Version  string            `json:"version"`
	Build    string            `json:"build"`
	May      bool              `json:"may"`
	SetUp    bool              `json:"set_up"`
	Looked   time.Time         `json:"looked,omitzero"`
	Looking  bool              `json:"looking"`
	Updates  []Waiting         `json:"updates"`
	Errors   map[string]string `json:"errors"`
	Restart  bool              `json:"restart"`
	Schedule Schedule          `json:"schedule"`
	Next     time.Time         `json:"next,omitzero"`
	Once     *Once             `json:"once"`
	// Support is until when the publisher supports this system, as the
	// table patchbreech carries has it.
	Support *support.Verdict `json:"support,omitempty"`
	// Tell is when a notification is shown: "action", "all" or "off", and
	// nothing where the system has no icon to show one by.
	Tell string `json:"tell"`
	Work *Work  `json:"work"`
	// Removing is the program that is being uninstalled or installed anew.
	Removing string   `json:"removing"`
	Removal  *Removal `json:"removal"`
	// Left is what programs that were uninstalled from here left behind.
	Left []Left `json:"left"`
	// Waits is what a run that is due waits for the end of.
	Waits string `json:"waits"`
	// Moments says that this system can wait and wake as the schedule says.
	Moments bool `json:"moments"`
}

// State says how the computer is.
func (h *Home) State() State {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := State{Version: version.Version, Build: Build(), SetUp: h.kept.SetUp, Looked: h.looked, Looking: h.looking, Schedule: h.kept.Schedule, Updates: []Waiting{}, Removing: h.removing, Tell: told(h.kept), Waits: h.waits, Moments: window.Moments, Left: append([]Left{}, h.kept.Left...)}
	if h.removal != nil {
		r := *h.removal
		s.Removal = &r
	}
	if o := h.kept.Once; o != nil {
		s.Once = &Once{At: o.At, Keys: slices.Clone(o.Keys)}
	}
	if next, ok := h.kept.Schedule.Next(h.now()); ok {
		s.Next = next
	}
	if h.work != nil {
		w := Work{Keys: slices.Clone(h.work.Keys), Of: slices.Clone(h.work.Of), State: map[string]string{}, Why: maps.Clone(h.work.Why), Done: h.work.Done, Ended: h.work.Ended}
		for k, v := range h.work.State {
			w.State[k] = v
		}
		s.Work = &w
	}
	r := h.report
	if r == nil {
		return s
	}
	s.Host, s.Errors, s.Restart = r.Hostname, r.Errors, r.RebootRequired
	if r.Asset != nil {
		s.System = r.Asset.System
		v := support.Judge(r.Asset, h.now(), supportSoon)
		s.Support = &v
	}
	s.Updates = h.waiting()
	return s
}

// waiting is every update found, the worst first and of equals the likeliest
// to be attacked. The caller holds mu.
func (h *Home) waiting() []Waiting {
	out := []Waiting{}
	if h.report == nil {
		return out
	}
	of := map[string]Program{}
	for _, p := range h.programs(h.report) {
		for _, key := range p.Updates {
			of[key] = p
		}
	}
	for _, u := range h.report.Updates {
		key := keyOf(u)
		out = append(out, Waiting{Key: key, Provider: u.Provider, Name: u.Name, Title: of[key].title(u), From: u.Current, To: u.Target, Grade: Grade(u), Security: u.Security, Severity: u.Severity, CVEs: append([]string{}, u.CVEs...), Exploited: append([]string{}, u.Exploited...), Likelihood: u.Likelihood, Restart: u.Restart, Blocked: u.Blocked, Way: h.policy(u.Provider, u.Name), Skipped: h.kept.Skipped[key] == u.Target && u.Target != ""})
	}
	slices.SortStableFunc(out, func(a, b Waiting) int {
		return cmp.Or(b.Grade-a.Grade, cmp.Compare(b.Likelihood, a.Likelihood))
	})
	return out
}

// History is the lines from one on, the newest first, and how many there are.
func (h *Home) History(from, most int) ([]Entry, int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	out, all := []Entry{}, len(h.kept.History)
	for i := all - 1 - max(from, 0); i >= 0 && len(out) < most; i-- {
		out = append(out, h.kept.History[i])
	}
	return out, all
}

// Begin starts installing what somebody asked for, and returns at once.
func (h *Home) Begin(ctx context.Context, keys []string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.busy(); err != nil {
		return err
	}
	if !slices.ContainsFunc(h.pending(), func(u model.Update) bool { return slices.Contains(keys, keyOf(u)) }) {
		return errors.New("None of these updates is waiting any more.")
	}
	h.begun = true
	go func() {
		h.Install(ctx, keys, "asked")
		h.mu.Lock()
		h.begun = false
		h.mu.Unlock()
	}()
	return nil
}

// SetUp says that somebody went through the first steps. Until then nothing
// is installed unattended.
func (h *Home) SetUp() error {
	now := h.now()
	return h.change(func(k *kept) error {
		if !k.SetUp {
			k.SetUp, k.Ran, k.RanSafe = true, now, now
		}
		return nil
	})
}

// Restart restarts the computer in a minute.
func (h *Home) Restart(ctx context.Context) error {
	if !h.one.TryLock() {
		return errors.New("Updates are being looked for or installed. Restart when that is done.")
	}
	defer h.one.Unlock()
	_, steps := h.machine.Run(ctx, model.Task{ID: "restart", JobTitle: "Restart", Steps: []model.Step{{Kind: "reboot"}}})
	for _, s := range steps {
		if s.Status != "ok" {
			return errors.New("The computer does not restart: " + s.Output)
		}
	}
	return nil
}
