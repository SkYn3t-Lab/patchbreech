// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
	"github.com/SkYn3t-Lab/patchbreech/internal/version"
)

//go:embed web
var webFS embed.FS

var pages = template.Must(template.New("").Funcs(template.FuncMap{
	"kinds":     func() []updates.UpdateKind { return updates.UpdateKinds },
	"installed": updates.InstalledKinds,
	"gone":      updates.GoneKinds,
	// has reports whether a list of names holds one.
	// impact is what installing an update takes, and why.
	"impact": model.ImpactOf,
	// div is one whole number divided by another, for hours said as days.
	"div": func(a, b int) int {
		if b == 0 {
			return 0
		}
		return a / b
	},
	"join": strings.Join,
	"has": func(list []string, want string) bool {
		for _, item := range list {
			if item == want {
				return true
			}
		}
		return false
	},
	// devicelog is the newest lines of the log a device's agent sent.
	"devicelog": func(id string) []string {
		days := logs.DaysOf("device-" + id)
		if len(days) == 0 {
			return nil
		}
		return logs.Read("device-"+id, days[0], "debug", 150)
	},
	// stateClass picks the color of a status label.
	"stateClass": func(state string) string {
		switch state {
		case "done", "ok", "installed", "removed":
			return "ok"
		case "failed", "refused":
			return "danger"
		case "queued", "skipped", "held", "canceled":
			return ""
		}
		return "warn"
	},
}).ParseFS(webFS, "web/*.html"))

// styleVersion changes whenever the stylesheet does. Pages put it in the
// stylesheet's address, so a browser never shows new pages with old styles.
var styleVersion = func() string {
	b, _ := webFS.ReadFile("web/static/app.css")
	return hostos.HashOf(string(b))[:10]
}()

// view is what every page is given.
type view struct {
	Title, Nav, Theme, CSRF, Path, Version, Style string
	// PasswordsOff says the portal takes no passwords, so no page asks for
	// one.
	PasswordsOff bool
	// Palette is the colors the page is drawn in: the account's own, and
	// the first for everybody else.
	Palette string
	// User and Role are the account the page is shown to. Shown is the name
	// it chose to be shown by, Initials and Tint what stands in for a
	// picture, and AvatarAt when its picture was last set.
	User, Role      string
	Shown, Initials string
	Tint            int
	HasAvatar       bool
	AvatarAt        int64
	// Refresh, when not zero, makes the page reload itself after that many
	// seconds. Pages that show work in progress set it.
	Refresh int
	// role is what the reader holds: a page asks May before it shows
	// anything the reader could not use.
	role Role
	// exploited is what Exploited looks in.
	exploited map[string]bool
	// likely is what Likely looks in.
	likely *updates.Likelihoods
	// Views are the saved views of the page: the reader's own and the ones
	// others share. ViewPage is the page when a view of it can be saved,
	// ViewQuery what it is being asked when that is anything, and ViewOwn
	// says the reader is an account, which is what keeps views. MyViews is
	// every view the reader keeps, for the account page.
	Views               []savedView
	ViewPage, ViewQuery string
	ViewOwn             bool
	MyViews             []View
}

// May reports whether the page's reader has a level in an area. A page
// shows a link, a button or a form only where this says so.
func (v view) May(area, level string) bool {
	if areaOf(area) == nil || level != levelRead && level != levelWrite {
		panic("a page asks for " + area + " at " + level + ", which is no area and level")
	}
	return covers(roleLevel(v.role, area), level)
}

// Exploited is those of an update's vulnerabilities that attackers are known
// to use, for a reader who may see vulnerabilities at all.
func (v view) Exploited(ids []string) []string {
	if !v.May(areaVulns, levelRead) {
		return nil
	}
	return exploitedOf(v.exploited, ids)
}

// Palettes are the colors the account page offers.
func (view) Palettes() []palette { return palettes }

func (p *Portal) view(r *http.Request, title, nav string, s *session) view {
	v := view{Title: title, Nav: nav, Theme: "dark", Palette: palettes[0].Key, Path: r.URL.Path, Version: version.Version, Style: styleVersion, exploited: p.known(), likely: p.likelihoods()}
	v.PasswordsOff = p.noPasswords()
	// Before anybody is signed in, and for the administrator token, the
	// browser remembers the theme. An account's own choice outranks it.
	if c, err := p.cookieOf(r, "pb_theme"); err == nil && themes[c.Value] != "" {
		v.Theme = c.Value
	}
	if s != nil {
		v.CSRF = s.CSRF
		v.User, v.role, _ = p.who(s)
		v.Role = v.role.Name
		v.Shown = v.User
		if s.User != "" {
			p.mu.Lock()
			if a := p.accounts[s.User]; a != nil {
				if a.Display != "" {
					v.Shown = a.Display
				}
				if themes[a.Theme] != "" {
					v.Theme = a.Theme
				}
				if knownPalette(a.Palette) {
					v.Palette = a.Palette
				}
				v.HasAvatar, v.AvatarAt = !a.Avatar.IsZero(), a.Avatar.Unix()
			}
			p.done()
		}
		v.Initials, v.Tint = initials(v.Shown), tint(v.User)
		if r.Method == http.MethodGet && viewPages[r.URL.Path] != "" {
			v.ViewPage, v.ViewQuery, v.ViewOwn = r.URL.Path, viewQuery(r.URL.Path, r.URL.Query()), s.User != ""
			v.Views = p.viewsFor(s.User, r.URL.Path, r.URL.Query())
		}
		if r.URL.Path == "/account" && s.User != "" {
			v.MyViews = p.viewsOf(s.User)
		}
	}
	return v
}

func render(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := pages.ExecuteTemplate(w, name, data); err != nil {
		logs.Logf("error", "Page "+name+": "+err.Error())
	}
}

func (p *Portal) cookie(name, value string, maxAge int, httpOnly bool) *http.Cookie {
	return &http.Cookie{Name: p.cookieName(name), Value: value, Path: "/", MaxAge: maxAge, HttpOnly: httpOnly, Secure: p.secure, SameSite: http.SameSiteStrictMode}
}

// cookieName is a cookie's name as the browser holds it. Over TLS it carries
// the __Host- prefix: a browser then takes the cookie only from this host
// itself, over TLS and for every path, so that neither a neighboring name
// nor a page fetched without TLS can plant one. Without TLS a browser
// refuses the prefix, and the plain name is used.
func (p *Portal) cookieName(name string) string {
	if p.secure {
		return "__Host-" + name
	}
	return name
}

// cookieOf reads a cookie under the name it is set under, and under no other.
func (p *Portal) cookieOf(r *http.Request, name string) (*http.Cookie, error) {
	return r.Cookie(p.cookieName(name))
}

// current returns the signed-in session, if the request carries one.
func (p *Portal) current(r *http.Request) *session {
	// A request the portal makes of its own pages, to make a report,
	// carries the account it is made for. Nothing from outside can.
	if s, ok := r.Context().Value(inwardKey{}).(*session); ok {
		return s
	}
	c, err := p.cookieOf(r, "pb_session")
	if err != nil {
		return nil
	}
	p.mu.Lock()
	defer p.done()
	s, now := p.sessions[hostos.HashOf(c.Value)], time.Now()
	if s == nil {
		return nil
	}
	if p.goneLocked(s, now) {
		// Put out of the database as well, or a restart, which begins the
		// time without use anew, would bring it back.
		p.saveSessions()
		return nil
	}
	if s.seen.IsZero() || !renewedItself(r) {
		s.seen = now
	}
	return s
}

// renewedItself says whether a browser asked for a page with nobody asking
// it to: a job's page renews itself while the job runs. A browser says so by
// naming a navigation and no person behind it (Sec-Fetch-User, W3C Fetch
// Metadata). One that never sends that is asked about this page alone.
func renewedItself(r *http.Request) bool {
	return r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/jobs/") &&
		r.Header.Get("Sec-Fetch-Mode") == "navigate" && r.Header.Get("Sec-Fetch-User") == ""
}

// signedIn wraps a page so that it needs a session, and a form post so that
// it also needs the session's own form token.
//
// Every page and every form names the area it belongs to and the level it
// needs there, and is refused to a person whose role has less. areaKey at
// levelRead is what everyone who is signed in has: their own account.
func (p *Portal) signedIn(area, level string, h func(http.ResponseWriter, *http.Request, *session)) http.HandlerFunc {
	if !(area == areaKey && level == levelRead) && !areaOf(area).has(level) {
		panic("a page is registered with " + area + " at " + level + ", which is no area and level")
	}
	return func(w http.ResponseWriter, r *http.Request) {
		s := p.current(r)
		if s == nil {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		name, role, ok := p.who(s)
		if !ok {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		if !covers(roleLevel(role, area), level) {
			http.Error(w, lacking(role, area, level), http.StatusForbidden)
			return
		}
		if !factorPage(r.URL.Path) && p.owesFactor(r, s) {
			http.Redirect(w, r, "/account/second-factor", http.StatusSeeOther)
			return
		}
		r = withRole(withActor(r, name), role)
		if r.Method == http.MethodPost {
			// Every form is small but the one that carries a picture.
			limit := int64(64 << 10)
			if r.URL.Path == "/account/avatar" {
				limit = avatarLimit + 64<<10
			}
			// A list of devices comes as a file, and back again with the
			// button that applies it, each byte as up to three.
			if r.URL.Path == "/tags/from-file" {
				limit = 3*listMostBytes + 64<<10
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
			if !sameHash(r.PostFormValue("csrf"), s.CSRF) {
				http.Error(w, "This form has expired. Go back, reload the page and try again.", http.StatusForbidden)
				return
			}
			// What a form sends is kept as text, and text in the database
			// cannot hold the character with code zero or bytes that are
			// no text: they go here, so that what the portal holds is what
			// it reads back after a restart.
			for _, values := range []map[string][]string{r.PostForm, r.Form} {
				for _, list := range values {
					for i := range list {
						list[i] = pgText(list[i])
					}
				}
			}
		}
		h(w, r, s)
	}
}

// web serves the pages an operator uses.
func (p *Portal) web(mux *http.ServeMux) {
	static, _ := fs.Sub(webFS, "web/static")
	files := http.FileServerFS(static)
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A file by its name, never the list of them that a folder's
		// address would be answered with.
		if r.URL.Path == "" || strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=3600")
		files.ServeHTTP(w, r)
	})))

	mux.HandleFunc("GET /login", func(w http.ResponseWriter, r *http.Request) {
		render(w, "login.html", struct {
			view
			Error     string
			WithToken bool
			SSO       []SSOProvider
		}{p.view(r, "Sign in", "", nil), "", r.URL.Query().Get("with") == "token", p.ssoButtons()})
	})
	mux.HandleFunc("POST /login", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		token := strings.TrimSpace(r.PostFormValue("token"))
		user := strings.ToLower(strings.TrimSpace(r.PostFormValue("name")))
		withToken := r.PostFormValue("with") == "token"
		if withToken {
			user = "" // the token form has no name, whatever was sent
		}
		// An email address stands for the account that carries it. One that
		// no account carries is left as it is, and fails like a wrong name.
		if strings.Contains(user, "@") {
			if name := p.accountByEmail(user); name != "" {
				user = name
			}
		}
		// Failures are counted against the address and against the name
		// that was typed, cut to a length no account's name exceeds.
		from, who := p.remote(r), user
		if len(who) > 64 {
			who = who[:64]
		}
		p.mu.Lock()
		blocked := p.throttled(from, who)
		p.done()
		// A password takes a while to check, so it is checked before the
		// lock is taken again, and not at all while sign-ins are blocked.
		off := p.noPasswords()
		good := !blocked && !off && user != "" && p.checkPassword(user, r.PostFormValue("token"))
		// The second factor is looked at only once the password is right, so
		// that a wrong password and a wrong code are told apart by nobody.
		good = good && p.checkCode(user, r.PostFormValue("code"))
		p.mu.Lock()
		problem := ""
		switch {
		case blocked:
			problem = "Too many failed attempts. Wait a minute and try again."
		case user != "" && off:
			// Said alike for every name, and no password was looked at.
			problem = capital(noPasswords) + "."
		case user != "" && !good:
			p.sawFailure(from, who)
			problem = "That name, password and code do not match an account that may sign in."
		case user == "" && !sameHash(p.Admin, hostos.HashOf(token)):
			p.sawFailure(from, "")
			problem = "That is not the administrator token."
		}
		var id string
		// How long the sign-in lasts: the session length, or the longer time
		// for a person who ticked "remember me". The administrator token is
		// never remembered: it is the way in when nothing else works, and is
		// worth typing each time.
		life := time.Duration(p.cfg().SessionHours) * time.Hour
		if user != "" && r.PostFormValue("remember") != "" {
			life = time.Duration(p.cfg().RememberDays) * 24 * time.Hour
		}
		if problem == "" {
			// The session this browser had ends with the new sign-in.
			if c, err := p.cookieOf(r, "pb_session"); err == nil {
				delete(p.sessions, hostos.HashOf(c.Value))
			}
			id = newSecret(32)
			p.sessions[hostos.HashOf(id)] = p.newSession(r, user, "", life)
			if user == "" {
				p.note(builtIn, "Signed in with the administrator token")
			} else {
				p.note(user, "Signed in")
			}
			p.saveSessions()
		}
		p.done()
		if problem != "" {
			who := user
			if who == "" {
				who = "(administrator token)"
			}
			logs.Logf("warn", "Sign-in refused", "name", who, "from", p.remote(r), "why", problem)
			w.WriteHeader(http.StatusUnauthorized)
			render(w, "login.html", struct {
				view
				Error     string
				WithToken bool
				SSO       []SSOProvider
			}{p.view(r, "Sign in", "", nil), problem, withToken, p.ssoButtons()})
			return
		}
		http.SetCookie(w, p.cookie("pb_session", id, int(life.Seconds()), true))
		http.Redirect(w, r, "/", http.StatusSeeOther)
	})
	mux.HandleFunc("POST /logout", p.signedIn(areaKey, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		hint := ""
		if c, err := p.cookieOf(r, "pb_session"); err == nil {
			p.mu.Lock()
			key := hostos.HashOf(c.Value)
			hint = p.hints[key]
			delete(p.hints, key)
			delete(p.sessions, key)
			p.saveSessions()
			p.done()
		}
		http.SetCookie(w, p.cookie("pb_session", "", -1, true))
		p.signedOut(w, r, s.Through, hint)
	}))
	// The theme is a preference, not a secret, so it needs no session.
	// The sign-in page's switch: nobody is signed in there, so the browser
	// keeps the choice. A signed-in person chooses on their account page.
	mux.HandleFunc("POST /theme", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
		theme := "light"
		if c, err := p.cookieOf(r, "pb_theme"); err == nil && c.Value == "light" {
			theme = "dark"
		}
		http.SetCookie(w, p.cookie("pb_theme", theme, 365*24*3600, true))
		next := r.PostFormValue("next")
		if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.Contains(next, "\\") {
			next = "/"
		}
		http.Redirect(w, r, next, http.StatusSeeOther)
	})

	// The first page is the devices. A person who may not see them is sent
	// to the first page they may see, and to their own account when there
	// is none.
	mux.HandleFunc("GET /{$}", p.signedIn(areaKey, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		if !can(r, areaDevices, levelRead) {
			next := "/account"
			for _, page := range []struct{ area, path string }{{areaOverview, "/dashboard"}, {areaVulns, "/vulnerabilities"}, {areaInventory, "/inventory"},
				{areaActivity, "/activity"}, {areaJobs, "/jobs"}, {areaScripts, "/scripts"}, {areaTags, "/tags"}, {areaLogs, "/logs"}, {areaSettings, "/settings"}, {areaAccounts, "/accounts"}} {
				if can(r, page.area, levelRead) {
					next = page.path
					break
				}
			}
			http.Redirect(w, r, next, http.StatusSeeOther)
			return
		}
		rows, summary := deviceRows(p.Devices(), time.Now())
		markStuck(rows, p.Cfg().StuckDays)
		total := len(rows)
		// The sentence above the list is about every device; the list is
		// the devices that match, and of those the first few hundred.
		q, tag := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q"))), r.URL.Query().Get("tag")
		rows = devicesMatching(rows, q, tag)
		// The devices a count on another page stands for.
		of, ofWords := text.Clip(r.URL.Query().Get("of"), 400), ""
		if ids, words, ok := p.devicesOf(of); ok {
			rows, ofWords = devicesAmong(rows, ids), words
		} else {
			of = ""
		}
		order := r.URL.Query().Get("sort")
		rows, order = devicesSorted(rows, order)
		found := len(rows)
		rows, turned := turn(rows, listMost, r)
		// The tags a button can put on the ticked devices or take off
		// them: chosen from a list while there are few, typed beyond that.
		_, _, _, tags, _ := p.snapshot()
		manual := manualPicks(tags)
		var listed []pick
		if len(manual) <= pickAll {
			listed = manual
		}
		tick := r.URL.Query().Get("tick") == "all"
		// Ticking stays on the page of the list it was pressed on.
		from := ""
		if !turned.First() {
			from = strconv.Itoa(turned.Start - 1)
		}
		render(w, "devices.html", struct {
			view
			Rows       []deviceRow
			Summary    string
			Query, Tag string
			// Of is the filter that names the devices a count on another
			// page stands for, and OfWords what the page says of them.
			Of, OfWords        string
			Found, Total, Most int
			// Sheet is the spreadsheet of the devices that match.
			Sheet string
			// Tick says every device shown is ticked, TickAll and TickNone
			// are the page with them ticked and not; ManualTags is how
			// many tags a person can put on a device, and TagList those
			// tags when they are few enough to list; Bulk is how many
			// devices the buttons work on at a time.
			Tick              bool
			TickAll, TickNone string
			ManualTags, Bulk  int
			TagList           []pick
			// Turn is where the page stands in the list.
			Turn turning
			// Sort is the order the list is in, nothing for by name, and
			// ByName, BySeen, ByPending and BySecurity the page in each.
			Sort                                  string
			ByName, BySeen, ByPending, BySecurity string
		}{p.view(r, "Devices", "devices", s), rows, summary, q, tag, of, ofWords, found, total, listMost, sheetLink("/devices.csv", "q", q, "tag", tag, "of", of),
			tick, sheetLink("/", "q", q, "tag", tag, "of", of, "sort", order, "from", from, "tick", "all"), sheetLink("/", "q", q, "tag", tag, "of", of, "sort", order, "from", from), len(manual), bulkMost, listed, turned,
			order, sheetLink("/", "q", q, "tag", tag, "of", of), sheetLink("/", "q", q, "tag", tag, "of", of, "sort", "seen"), sheetLink("/", "q", q, "tag", tag, "of", of, "sort", "pending"), sheetLink("/", "q", q, "tag", tag, "of", of, "sort", "security")})
	}))
	// The spreadsheet holds every device the page's search and tag leave,
	// not only the lines the page shows.
	mux.HandleFunc("GET /devices.csv", p.signedIn(areaDevices, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		rows, _ := deviceRows(p.Devices(), time.Now())
		rows = devicesMatching(rows, strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q"))), r.URL.Query().Get("tag"))
		if ids, _, ok := p.devicesOf(text.Clip(r.URL.Query().Get("of"), 400)); ok {
			rows = devicesAmong(rows, ids)
		}
		out := sheet(w, "devices", "device", "id", "system", "last report", "state", "updates pending", "security fixes pending", "updates held back", "packages not finished installing", "restart needed", "tags")
		for _, row := range rows {
			at := ""
			if row.Reported {
				at = row.At.UTC().Format(time.RFC3339)
			}
			out.Write([]string{plain(row.Name), row.ID, plain(row.Platform), at, row.State, strconv.Itoa(row.Pending), strconv.Itoa(row.Security), strconv.Itoa(row.Blocked), strconv.Itoa(row.Unfinished),
				yesNo(row.Reboot), plain(strings.Join(row.Tags, " "))})
		}
		out.Flush()
	}))
	mux.HandleFunc("GET /devices/{id}", p.signedIn(areaDevices, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		for _, d := range p.Devices() {
			if d.ID != r.PathValue("id") {
				continue
			}
			rows, _ := deviceRows([]Device{d}, time.Now())
			row := rows[0]
			data := struct {
				view
				Device                                    Device
				Summary, Platform, Agent, Providers, Seen string
				Joined, Polled                            string
				// PickTags chooses the device's manual tags.
				PickTags                        picker
				Scripts                         []model.Script
				Tasks                           []taskRow
				Active                          *taskRow
				Updates                         []model.Update
				Chips                           []chip
				Query, Show, TickURL, UntickURL string
				Tick                            bool
				Total, Found, Most              int
				Errors                          map[string]string
				// NoOne says, of each pending update that no policy will
				// install, why not, by seenKey.
				NoOne map[string]string
				// NotWhole is the first few packages whose installation
				// did not finish, and NotWholeAll how many there are.
				NotWhole    []unfinishedLine
				NotWholeAll int
				// RunsOn is the device this one is a virtual machine on,
				// and Guests those that are virtual machines on it.
				RunsOn string
				Guests []string
				// RemoveDays is the rule that removes a device some days
				// after its access was ended, zero when it is switched off;
				// EndedOn and RemovedOn are what it means for this device.
				RemoveDays         int
				EndedOn, RemovedOn string
				// Open is its vulnerabilities with no published fix.
				Open openShown
			}{view: p.view(r, d.Name, "devices", s), Device: d, Platform: row.Platform, Seen: row.Seen, Joined: d.Enrolled.Format("2 January 2006")}
			data.RemoveDays = p.Cfg().EndedRemoveDays
			data.EndedOn, data.RemovedOn = removalOf(d, data.RemoveDays)

			_, tasks, scripts, tags, _ := p.snapshot()
			data.Scripts = scripts
			for _, t := range tasks {
				if t.DeviceID != d.ID {
					continue
				}
				row := taskRowOf(t, map[string]string{d.ID: d.Name})
				if t.State == "running" || t.State == "queued" && data.Active == nil {
					active := row
					data.Active = &active
				}
				if len(data.Tasks) < 10 {
					data.Tasks = append(data.Tasks, row)
				}
			}
			// The picker shows the tags the device has, or, while a
			// search in it is being answered, the ones ticked in the form
			// that asked: nothing is saved by a search.
			on, find := d.ManualTags, ""
			if q := r.URL.Query(); q.Get("picking") != "" {
				on, find = q["tag"], q.Get("find_tag")
			}
			data.PickTags = pickerOf("manual-tags", "tag", "manual tag", manualPicks(tags), on, find)
			if !d.LastPoll.IsZero() {
				data.Polled = text.Ago(time.Since(d.LastPoll))
			}
			data.Summary = "This device has not sent a report yet."
			if d.Report != nil {
				data.Agent = "patchbreech " + d.Report.Agent
				data.Providers = strings.Join(d.Report.Providers, ", ")
				data.Errors = d.Report.Errors
				data.Updates = append([]model.Update{}, p.listed(&d).pending()...)
				data.NoOne = map[string]string{}
				_, covers := p.gaps(time.Now())
				for _, g := range gapsOfDevice(p.listed(&d), covers) {
					if g.Reason != gapCannot {
						data.NoOne[seenKey(g.Update)] = strings.Join(g.Why, " ")
					}
				}
				sort.SliceStable(data.Updates, func(i, j int) bool {
					a, b := data.Updates[i], data.Updates[j]
					if a.Security != b.Security {
						return a.Security
					}
					if a.Provider != b.Provider {
						return a.Provider < b.Provider
					}
					return a.Name < b.Name
				})
				data.Summary = pendingSentence(row.Pending, row.Security, row.Blocked, row.Unfinished, row.Reboot)
				if n := row.Unchecked; n > 0 {
					data.Summary += " " + text.Plural(n, "kind") + " of update could not be checked, so there may be more."
				}
				// The packages whose installation did not finish are said
				// at the top of the page and are not in the list of updates
				// below: the first few by name, and how many in all.
				for i, u := range p.listed(&d).unfinished() {
					if i == 10 {
						break
					}
					line := unfinishedLine{Name: u.Name, Version: u.Current, Said: u.Blocked}
					line.Who, line.State, line.Command, _ = updates.UnfinishedParts(u.Blocked)
					data.NotWhole = append(data.NotWhole, line)
				}
				data.NotWholeAll = row.Unfinished
				q := r.URL.Query()
				data.Query, data.Show, data.Tick = strings.TrimSpace(q.Get("q")), q.Get("show"), q.Get("tick") == "all"
				data.Total = len(data.Updates)
				data.Chips, data.Updates = filterUpdates(data.Updates, "/devices/"+d.ID, data.Show, data.Query)
				if data.Found, data.Most = len(data.Updates), listMost; data.Found > listMost {
					data.Updates = data.Updates[:listMost]
				}
				link := func(tick string) string {
					v := url.Values{}
					for k, val := range map[string]string{"show": data.Show, "q": data.Query, "tick": tick} {
						if val != "" {
							v.Set(k, val)
						}
					}
					if len(v) == 0 {
						return "/devices/" + d.ID
					}
					return "/devices/" + d.ID + "?" + v.Encode()
				}
				data.TickURL, data.UntickURL = link("all"), link("")
			}
			data.RunsOn, data.Guests = p.hostAndGuests(d.ID)
			if data.May(areaVulns, levelRead) && !d.Revoked {
				data.Open = p.openPage(r, data.view, d.ID, "", "")
			}
			render(w, "device.html", data)
			return
		}
		http.NotFound(w, r)
	}))
	mux.HandleFunc("POST /devices/{id}/revoke", p.signedIn(areaEnrollment, levelWrite, func(w http.ResponseWriter, r *http.Request, _ *session) {
		if err := p.Revoke(actor(r), r.PathValue("id")); err != nil {
			http.NotFound(w, r)
			return
		}
		logs.Logf("info", "Ended access for device "+r.PathValue("id"))
		http.Redirect(w, r, "/devices/"+r.PathValue("id"), http.StatusSeeOther)
	}))

	add := func(w http.ResponseWriter, r *http.Request, s *session) {
		_, _, _, tags, _ := p.snapshot()
		data := struct {
			view
			Token, Portal string
			// Handout says the portal hands out its own program, so one
			// line installs an agent.
			Handout bool
			// Uses and Days are what the token just made is good for, and
			// Given the tags it gives.
			Uses, Hours int
			Given       []string
			// Tokens are the tokens in force, PickTags the tags one can
			// give, and Problem why one could not be made.
			Tokens   []tokenRow
			PickTags picker
			Problem  string
			Label    string
			MostUses int
			DayHours int
		}{view: p.view(r, "Add a device", "add", s), MostUses: enrollMostUses, DayHours: p.cfg().EnrollHours}
		chosen := r.PostForm["tag"]
		if r.Method == http.MethodPost && !finding(r, "tag") {
			var token string
			var err error
			uses, hours := 1, p.cfg().EnrollHours
			if r.PostFormValue("many") != "" {
				uses, _ = strconv.Atoi(strings.TrimSpace(r.PostFormValue("uses")))
				days, _ := strconv.Atoi(r.PostFormValue("days"))
				hours = days * 24
				data.Label = text.Clip(r.PostFormValue("label"), 200)
				token, err = p.NewEnrollTokenFor(actor(r), data.Label, uses, hours, chosen)
			} else {
				token, err = p.NewEnrollToken()
				if err == nil {
					p.mu.Lock()
					p.note(actor(r), "Made a token for adding a device")
					p.done()
				}
			}
			if err != nil {
				data.Problem = "No token was made: " + err.Error() + "."
			} else {
				scheme := "http"
				if p.secure {
					scheme = "https"
				}
				data.Token, data.Portal, data.Uses, data.Hours, data.Given = token, scheme+"://"+r.Host, uses, hours, chosen
			}
		}
		data.Tokens, data.Handout = p.EnrollTokens(), p.programs != nil
		data.PickTags = pickerOf("tags", "tag", "tag", manualPicks(tags), chosen, r.PostFormValue("find_tag"))
		if data.Problem != "" {
			w.WriteHeader(http.StatusBadRequest)
		}
		render(w, "add.html", data)
	}
	mux.HandleFunc("POST /add/tokens/{id}/withdraw", p.signedIn(areaEnrollment, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		if err := p.WithdrawEnrollToken(actor(r), r.PathValue("id")); err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		http.Redirect(w, r, "/add", http.StatusSeeOther)
	}))
	mux.HandleFunc("GET /add", p.signedIn(areaEnrollment, levelWrite, add))
	mux.HandleFunc("POST /add", p.signedIn(areaEnrollment, levelWrite, add))
}

// listMost is how many lines a page shows of a list that can be as long as
// the fleet is large. A page that has more says so, and its search, its
// filters and its spreadsheet reach the rest.
const listMost = 500

// chip is one quick filter above a list: its name, how many rows it would
// show, where it leads, and whether it is the one in force.
type chip struct {
	Label, URL string
	Count      int
	On         bool
}

// filterUpdates narrows a device's updates to one quick filter and a name
// search, and returns the filters to offer with their counts.
func filterUpdates(all []model.Update, base, show, query string) ([]chip, []model.Update) {
	match := func(u model.Update, show string) bool {
		switch {
		case show == "":
			return true
		case show == "security":
			return u.Security
		case show == "attention":
			return u.Blocked != "" || u.Target == ""
		case show == "ready":
			return u.Blocked == "" && u.Target != ""
		case strings.HasPrefix(show, "impact:"):
			return u.Blocked == "" && u.Target != "" && model.ImpactOf(u).Class() == strings.TrimPrefix(show, "impact:")
		}
		return u.Provider == strings.TrimPrefix(show, "kind:")
	}
	named := func(u model.Update) bool {
		return query == "" || strings.Contains(strings.ToLower(u.Name), strings.ToLower(query))
	}
	kinds := map[string]bool{}
	for _, u := range all {
		kinds[u.Provider] = true
	}
	options := [][2]string{{"", "All"}, {"ready", "Can install"}, {"security", "Security fixes"}, {"attention", "Needs attention"}}
	for _, class := range model.ImpactClasses {
		options = append(options, [2]string{"impact:" + class, model.ImpactLabel(class)})
	}
	var names []string
	for k := range kinds {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		options = append(options, [2]string{"kind:" + k, k})
	}
	var chips []chip
	for _, o := range options {
		c := chip{Label: o[1], On: o[0] == show}
		for _, u := range all {
			if match(u, o[0]) && named(u) {
				c.Count++
			}
		}
		v := url.Values{}
		if o[0] != "" {
			v.Set("show", o[0])
		}
		if query != "" {
			v.Set("q", query)
		}
		c.URL = base
		if len(v) > 0 {
			c.URL += "?" + v.Encode()
		}
		if c.Count > 0 || o[0] == "" || c.On {
			chips = append(chips, c)
		}
	}
	var shown []model.Update
	for _, u := range all {
		if match(u, show) && named(u) {
			shown = append(shown, u)
		}
	}
	return chips, shown
}

// deviceRow is one line of the device ledger.
// unfinishedLine is what the page of a device says of one package whose
// installation did not finish: which program has it in what state and the
// command to run, or, when the reason reported is not in words this portal
// can take apart, that reason as it came.
type unfinishedLine struct {
	Name, Version, Who, State, Command, Said string
}

type deviceRow struct {
	ID, Name, Platform, Seen, State string
	// At is when the device last reported, for a device that has.
	At                         time.Time
	Tags                       []string
	Pending, Security, Blocked int
	// Unfinished is how many packages on it did not finish installing.
	Unfinished int
	// Unchecked is how many kinds of update its last scan could not check.
	Unchecked int
	// Waited is for how many whole days the update that has waited longest
	// on it has waited, and Stuck that this is too long: see markStuck.
	Waited int
	Stuck  bool
	// ChecksBroken is how many checks tied to a package do not hold.
	ChecksBroken              int
	Reported, Reboot, Revoked bool
}

// current says whether a device that reports is up to date: nothing is
// pending or half installed, no restart is owed, and every kind of update
// on it was checked. What could not be checked is not known to be up to
// date, and is never counted as if it were.
func (row deviceRow) current() bool {
	return row.Pending == 0 && row.Unfinished == 0 && !row.Reboot && row.Unchecked == 0
}

// secure says whether no security fix is known to be pending on it and
// every kind of update was checked for one.
func (row deviceRow) secure() bool { return row.Security == 0 && row.Unchecked == 0 }

// devicesSorted puts the devices in the order asked for, and says which
// order that is: "pending" is the most updates pending first, "security"
// the most security fixes pending first, and "seen" the one silent longest
// first, with those that never reported before all others. Anything else
// is the order they came in, which is by name, and is said as nothing.
// Among equals the order they came in is kept.
func devicesSorted(rows []deviceRow, by string) ([]deviceRow, string) {
	var before func(a, b *deviceRow) bool
	switch by {
	case "pending":
		before = func(a, b *deviceRow) bool { return a.Pending > b.Pending }
	case "security":
		before = func(a, b *deviceRow) bool { return a.Security > b.Security }
	case "seen":
		before = func(a, b *deviceRow) bool {
			if a.Reported != b.Reported {
				return !a.Reported
			}
			return a.Reported && a.At.Before(b.At)
		}
	default:
		return rows, ""
	}
	sorted := append([]deviceRow(nil), rows...)
	sort.SliceStable(sorted, func(a, b int) bool { return before(&sorted[a], &sorted[b]) })
	return sorted, by
}

// devicesMatching is the devices a search and a tag leave, in the order
// they came. The search is lower case already; either may be empty.
func devicesMatching(rows []deviceRow, q, tag string) []deviceRow {
	if q == "" && tag == "" {
		return rows
	}
	kept := make([]deviceRow, 0, len(rows))
	for _, row := range rows {
		if tag != "" && !model.Has(row.Tags, tag) {
			continue
		}
		if q == "" || strings.Contains(strings.ToLower(row.Name), q) || strings.Contains(strings.ToLower(row.Platform), q) || strings.Contains(strings.ToLower(strings.Join(row.Tags, " ")), q) {
			kept = append(kept, row)
		}
	}
	return kept
}

// deviceRows turns devices into ledger lines and one sentence that says
// what an operator most needs to know.
func deviceRows(devices []Device, now time.Time) ([]deviceRow, string) {
	rows := make([]deviceRow, 0, len(devices))
	var pending, security, silent, unchecked int
	// The names of the devices that look after others, found once and not
	// by going through every device for every device.
	var names map[string]string
	for i := range devices {
		d := &devices[i]
		row := deviceRow{ID: d.ID, Name: d.Name, Revoked: d.Revoked, Seen: "never", Platform: "waiting for its first report", Tags: d.Tags}
		if r := d.Report; r != nil {
			row.Reported = true
			row.Platform = r.OS + ", " + r.Arch
			if d.Parent != "" {
				if names == nil {
					names = map[string]string{}
					for k := range devices {
						names[devices[k].ID] = devices[k].Name
					}
				}
				if name, ok := names[d.Parent]; ok {
					row.Platform += ", looked after by " + name
				}
			}
			row.Seen, row.At = text.Ago(now.Sub(d.LastSeen)), d.LastSeen
			row.Reboot, row.Unchecked = r.RebootRequired, len(r.Errors)
			if !d.Oldest.IsZero() {
				row.Waited = int(now.Sub(d.Oldest) / (24 * time.Hour))
			}
			sum := r.Summed()
			row.ChecksBroken = d.checksBroken()
			row.Blocked, row.Pending, row.Security, row.Unfinished = sum.Blocked, sum.Unblocked, sum.Security, sum.Unfinished
			// Silent means two scans missed, with a few minutes of grace.
			every := time.Duration(r.Interval) * time.Second
			if every <= 0 {
				every = time.Hour
			}
			if !d.Revoked && now.Sub(d.LastSeen) > 2*every+5*time.Minute {
				row.State = "not reporting"
				silent++
			}
		}
		if d.Revoked {
			row.State = "access ended"
		} else {
			pending += row.Pending
			security += row.Security
			if row.Unchecked > 0 && row.State == "" {
				unchecked++
			}
		}
		rows = append(rows, row)
	}
	summary := text.Plural(len(devices), "device") + ". " + pendingSentence(pending, security, 0, 0, false)
	if unchecked > 0 {
		summary += " On " + text.Plural(unchecked, "device") + " some kind of update could not be checked."
	}
	if silent > 0 {
		summary += " " + text.Plural(silent, "device") + " " + map[bool]string{true: "has", false: "have"}[silent == 1] + " stopped reporting."
	}
	return rows, summary
}

func pendingSentence(pending, security, blocked, unfinished int, reboot bool) string {
	s := "Nothing is pending."
	if pending == 0 && unfinished > 0 {
		s = "No update is pending."
	}
	if pending > 0 {
		s = text.Plural(pending, "update") + " pending"
		if security > 0 {
			s += ", " + fmt.Sprint(security) + " of them security fixes"
		}
		s += "."
	}
	if blocked > 0 {
		s += " " + text.Plural(blocked, "item") + " cannot be updated automatically."
	}
	if unfinished == 1 {
		s += " The installation of 1 package did not finish."
	} else if unfinished > 1 {
		s += fmt.Sprintf(" The installation of %d packages did not finish.", unfinished)
	}
	if reboot {
		s += " A restart is needed to finish earlier updates."
	}
	return s
}
