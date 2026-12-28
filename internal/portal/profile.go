// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// A person's own settings: the name they are shown by, their email address,
// a picture, and how the portal looks to them. They live with the account
// and follow it to every browser. All of it is on one page, reached by
// clicking one's name.

const (
	avatarSide  = 160     // the picture is kept as a square this many pixels wide
	avatarLimit = 2 << 20 // the largest file that may be sent
	avatarMost  = 6000    // the widest or tallest picture that will be opened
)

var themes = map[string]string{"dark": "Dark", "light": "Light", "system": "The same as this device"}

// A palette is one of the color themes. Each is a dark and a light set of
// colors under its key in app.css, drawn from the banner: which of the two
// sets a page uses is the theme above, chosen separately.
type palette struct{ Key, Name string }

// palettes are the color themes a person may choose, the first the one
// everybody starts with.
var palettes = []palette{
	{"fox", "Fox"}, {"parchment", "Parchment"}, {"lantern", "Lantern"}, {"maple", "Maple"}, {"fern", "Fern"},
	{"mist", "Mist"}, {"stove", "Stove"}, {"patch", "Patch"}, {"ink", "Ink"}, {"pumpkin", "Pumpkin"},
}

func knownPalette(key string) bool {
	for _, p := range palettes {
		if p.Key == key {
			return true
		}
	}
	return false
}

// SetPalette changes the colors an account sees the portal in.
func (p *Portal) SetPalette(name, key string) error {
	if !knownPalette(key) {
		return errors.New("there are no colors by that name")
	}
	p.mu.Lock()
	defer p.done()
	a := p.accounts[name]
	if a == nil {
		return errors.New("there is no such account")
	}
	a.Palette = key
	return p.saveAccounts()
}

// initials are the one or two letters shown where an account has no picture.
func initials(name string) string {
	var out []rune
	start := true
	for _, c := range name {
		if unicode.IsLetter(c) || unicode.IsDigit(c) {
			if start {
				out = append(out, unicode.ToUpper(c))
			}
			start = false
		} else {
			start = true
		}
	}
	if len(out) > 2 {
		out = []rune{out[0], out[len(out)-1]}
	}
	if len(out) == 0 {
		return "?"
	}
	return string(out)
}

// tint picks one of eight colors for a name, always the same one.
func tint(name string) int {
	n := 0
	for _, c := range name {
		n = (n*31 + int(c)) % 8
	}
	return n
}

// shrinkAvatar turns whatever picture was sent into a square PNG of a fixed
// size. Decoding it and writing it out again is also what makes it safe to
// serve: nothing of the file that was sent is kept, only its pixels.
func shrinkAvatar(data []byte) ([]byte, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("that is not a PNG, JPEG or GIF picture")
	}
	if cfg.Width < 16 || cfg.Height < 16 || cfg.Width > avatarMost || cfg.Height > avatarMost {
		return nil, errors.New("a picture is between 16 and 6000 pixels on each side")
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("that picture could not be read")
	}
	// The largest square from the middle, averaged down block by block.
	b := src.Bounds()
	side := b.Dx()
	if b.Dy() < side {
		side = b.Dy()
	}
	x0, y0 := b.Min.X+(b.Dx()-side)/2, b.Min.Y+(b.Dy()-side)/2
	out := image.NewNRGBA(image.Rect(0, 0, avatarSide, avatarSide))
	for y := 0; y < avatarSide; y++ {
		for x := 0; x < avatarSide; x++ {
			ax, bx := x0+x*side/avatarSide, x0+(x+1)*side/avatarSide
			ay, by := y0+y*side/avatarSide, y0+(y+1)*side/avatarSide
			if bx <= ax {
				bx = ax + 1
			}
			if by <= ay {
				by = ay + 1
			}
			var r, g, bl, a, n uint64
			// At most sixteen samples a block: enough to be smooth, and a
			// bound on the work a huge picture can ask for.
			sx, sy := (bx-ax+3)/4, (by-ay+3)/4
			for py := ay; py < by; py += sy {
				for px := ax; px < bx; px += sx {
					cr, cg, cb, ca := src.At(px, py).RGBA()
					r, g, bl, a, n = r+uint64(cr), g+uint64(cg), bl+uint64(cb), a+uint64(ca), n+1
				}
			}
			if a == 0 {
				continue
			}
			// RGBA gives color already multiplied by its opacity.
			out.SetNRGBA(x, y, color.NRGBA{uint8(r * 255 / a), uint8(g * 255 / a), uint8(bl * 255 / a), uint8(a / n >> 8)})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, out); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// SetAvatar stores a picture for an account, or removes it when data is nil.
func (p *Portal) SetAvatar(name string, data []byte) error {
	if !accountName.MatchString(name) {
		return errors.New("there is no such account")
	}
	var small []byte
	if data != nil {
		var err error
		if small, err = shrinkAvatar(data); err != nil {
			return err
		}
	}
	p.mu.Lock()
	defer p.done()
	a := p.accounts[name]
	if a == nil {
		return errors.New("there is no such account")
	}
	if data == nil {
		p.store.saveAvatar(name, nil)
		a.Avatar = time.Time{}
		p.note(name, "Removed their picture")
		return p.saveAccounts()
	}
	if err := p.store.saveAvatar(name, small); err != nil {
		return err
	}
	a.Avatar = time.Now()
	p.note(name, "Changed their picture")
	return p.saveAccounts()
}

// SetProfile changes the name an account is shown by, and its theme.
func (p *Portal) SetProfile(name, display, theme string) error {
	display = strings.Join(strings.Fields(display), " ")
	if len([]rune(display)) > 60 {
		return errors.New("a name to be shown by is at most 60 characters")
	}
	for _, c := range display {
		if c < ' ' || c == '<' || c == '>' {
			return errors.New("a name to be shown by is plain text")
		}
	}
	if theme != "" && themes[theme] == "" {
		return errors.New("the theme is dark, light or the same as this device")
	}
	p.mu.Lock()
	defer p.done()
	a := p.accounts[name]
	if a == nil {
		return errors.New("there is no such account")
	}
	if theme != "" {
		a.Theme = theme
	}
	if a.Display != display {
		a.Display = display
		p.note(name, "Changed the name they are shown by")
	}
	return p.saveAccounts()
}

// sessionsOf counts the browsers an account is signed in on.
func (p *Portal) sessionsOf(name string) int {
	p.mu.Lock()
	defer p.done()
	n := 0
	for _, s := range p.sessions {
		if s.User == name && !p.goneLocked(s, time.Now()) {
			n++
		}
	}
	return n
}

// SignOutOthers ends every session of an account but the one given.
func (p *Portal) SignOutOthers(name string, keep *session) int {
	p.mu.Lock()
	defer p.done()
	n := 0
	for k, s := range p.sessions {
		if s.User == name && s != keep {
			delete(p.sessions, k)
			n++
		}
	}
	if n > 0 {
		p.saveSessions()
		p.note(name, "Signed out of "+text.Plural(n, "other browser"))
	}
	return n
}

// webProfile serves what the account page posts to, and the pictures.
func (p *Portal) webProfile(mux *http.ServeMux, own func(w http.ResponseWriter, r *http.Request, s *session, problem, done string, status int)) {
	mine := func(w http.ResponseWriter, r *http.Request, s *session) (string, bool) {
		if s.User == "" {
			own(w, r, s, "The administrator token is not an account. Make yourself one under Accounts.", "", http.StatusBadRequest)
			return "", false
		}
		return s.User, true
	}
	mux.HandleFunc("POST /account/profile", p.signedIn(areaKey, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		name, ok := mine(w, r, s)
		if !ok {
			return
		}
		// The address is a name to sign in with, so a new one is taken only
		// with the password; the name one is shown by needs none.
		p.mu.Lock()
		was := ""
		if a := p.accounts[name]; a != nil {
			was = a.Email
		}
		p.done()
		if strings.ToLower(strings.TrimSpace(r.PostFormValue("email"))) != was {
			if err := p.passwordAgain(r, name, r.PostFormValue("current")); err != nil {
				own(w, r, s, "Your address is not changed: "+err.Error()+".", "", http.StatusForbidden)
				return
			}
		}
		if err := p.SetProfile(name, r.PostFormValue("display"), ""); err != nil {
			own(w, r, s, err.Error(), "", http.StatusBadRequest)
			return
		}
		if err := p.ChangeAccount(name, name, "email", r.PostFormValue("email")); err != nil {
			own(w, r, s, err.Error(), "", http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/account?saved=profile", http.StatusSeeOther)
	}))
	// Being told by mail when updating stops somewhere.
	mux.HandleFunc("POST /account/alerts", p.signedIn(areaKey, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		name, ok := mine(w, r, s)
		if !ok {
			return
		}
		// Where the links in the mail lead: this portal, as the browser
		// that asks knows it.
		base := "http://" + r.Host
		if p.secure {
			base = "https://" + r.Host
		}
		if err := p.SetAlerts(name, r.PostFormValue("alerts") != "", base); err != nil {
			own(w, r, s, capital(err.Error())+".", "", http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/account?saved=alerts", http.StatusSeeOther)
	}))
	// The theme is the one setting the administrator token has too: for it
	// the choice is kept in the browser alone.
	mux.HandleFunc("POST /account/theme", p.signedIn(areaKey, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		theme := r.PostFormValue("theme")
		if themes[theme] == "" {
			own(w, r, s, "The theme is dark, light or the same as this device.", "", http.StatusBadRequest)
			return
		}
		// The colors are an account's alone. A form that does not send
		// them leaves them as they were.
		colors := r.PostFormValue("palette")
		if colors != "" && !knownPalette(colors) {
			own(w, r, s, "There are no colors by that name.", "", http.StatusBadRequest)
			return
		}
		if s.User != "" {
			if err := p.SetProfile(s.User, p.displayOf(s.User), theme); err != nil {
				own(w, r, s, err.Error(), "", http.StatusBadRequest)
				return
			}
			if colors != "" {
				if err := p.SetPalette(s.User, colors); err != nil {
					own(w, r, s, err.Error(), "", http.StatusBadRequest)
					return
				}
			}
		}
		// The browser keeps it too, so the sign-in page looks the same.
		http.SetCookie(w, p.cookie("pb_theme", theme, 365*24*3600, true))
		http.Redirect(w, r, "/account?saved=theme", http.StatusSeeOther)
	}))
	mux.HandleFunc("POST /account/avatar", p.signedIn(areaKey, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		name, ok := mine(w, r, s)
		if !ok {
			return
		}
		if r.PostFormValue("remove") != "" {
			p.SetAvatar(name, nil)
			http.Redirect(w, r, "/account?saved=picture", http.StatusSeeOther)
			return
		}
		f, _, err := r.FormFile("picture")
		if err != nil {
			own(w, r, s, "Choose a picture first.", "", http.StatusBadRequest)
			return
		}
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, avatarLimit+1))
		if err != nil || len(data) > avatarLimit {
			own(w, r, s, "A picture is at most 2 MB.", "", http.StatusBadRequest)
			return
		}
		if err := p.SetAvatar(name, data); err != nil {
			own(w, r, s, err.Error(), "", http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/account?saved=picture", http.StatusSeeOther)
	}))
	mux.HandleFunc("POST /account/sessions", p.signedIn(areaKey, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		name, ok := mine(w, r, s)
		if !ok {
			return
		}
		if err := p.passwordAgain(r, name, r.PostFormValue("current")); err != nil {
			own(w, r, s, "The other browsers are still signed in: "+err.Error()+".", "", http.StatusForbidden)
			return
		}
		// The form's two buttons: the ones that are ticked, or all of them.
		if r.PostFormValue("which") == "ticked" {
			ids := r.PostForm["session"]
			if len(ids) == 0 {
				own(w, r, s, "Tick the browsers to sign out first.", "", http.StatusBadRequest)
				return
			}
			p.SignOutOf(name, s, ids)
			http.Redirect(w, r, "/account?saved=sessions-ticked", http.StatusSeeOther)
			return
		}
		p.SignOutOthers(name, s)
		http.Redirect(w, r, "/account?saved=sessions", http.StatusSeeOther)
	}))
	// A picture is shown only to somebody who is signed in.
	mux.HandleFunc("GET /avatars/{name}", p.signedIn(areaKey, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		name := r.PathValue("name")
		if !accountName.MatchString(name) {
			http.NotFound(w, r)
			return
		}
		b, err := p.store.avatar(name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "private, max-age=86400")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Write(b)
	}))
}

// displayOf is the name an account is shown by: the one it chose, or its
// own name.
func (p *Portal) displayOf(name string) string {
	p.mu.Lock()
	defer p.done()
	if a := p.accounts[name]; a != nil && a.Display != "" {
		return a.Display
	}
	return ""
}
