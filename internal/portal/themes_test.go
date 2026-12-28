// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// The color themes are checked from the stylesheet itself, so a color
// changed there later cannot quietly become unreadable. To see every figure:
//
//	go test -run TestThemeContrast -v ./internal/portal

// colorNames are the variables every palette sets, in a dark and a light version.
var colorNames = []string{"canvas", "surface", "raised", "border", "border-soft", "control", "text", "muted", "link",
	"primary", "primary-hover", "primary-text", "danger", "danger-bg", "danger-border", "warn", "warn-bg", "warn-border",
	"neutral-bg", "focus", "ok", "ok-bg", "ok-border"}

// The wordmark is a picture, so its two colors are written here: the pale
// one is shown on the dark version and the dark one on the light.
var wordmark = map[string]string{"d": "#efe3c8", "l": "#2e2218"}

type rgba struct{ r, g, b, a float64 }

var hexColor = regexp.MustCompile(`^#([0-9a-f]{6})$`)
var rgbaColor = regexp.MustCompile(`^rgba\((\d+), (\d+), (\d+), ([0-9.]+)\)$`)

func parseColor(s string) (rgba, error) {
	if m := hexColor.FindStringSubmatch(s); m != nil {
		n, _ := strconv.ParseUint(m[1], 16, 32)
		return rgba{float64(n >> 16), float64(n >> 8 & 255), float64(n & 255), 1}, nil
	}
	if m := rgbaColor.FindStringSubmatch(s); m != nil {
		var v [4]float64
		for i := range v {
			v[i], _ = strconv.ParseFloat(m[i+1], 64)
		}
		return rgba{v[0], v[1], v[2], v[3]}, nil
	}
	return rgba{}, fmt.Errorf("%q is neither #rrggbb nor rgba(r, g, b, a)", s)
}

// over lays a color that lets some of what is behind it through onto a solid one.
func (c rgba) over(ground rgba) rgba {
	mix := func(top, under float64) float64 { return math.Round(top*c.a + under*(1-c.a)) }
	return rgba{mix(c.r, ground.r), mix(c.g, ground.g), mix(c.b, ground.b), 1}
}

// luminance and contrast are the definitions in WCAG 2.
func (c rgba) luminance() float64 {
	part := func(v float64) float64 {
		v /= 255
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*part(c.r) + 0.7152*part(c.g) + 0.0722*part(c.b)
}

func contrast(a, b rgba) float64 {
	la, lb := a.luminance(), b.luminance()
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// hue is where a color sits on the wheel, in degrees, and how strong it is.
func (c rgba) hue() (degrees, saturation float64) {
	r, g, b := c.r/255, c.g/255, c.b/255
	hi, lo := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	if hi == lo {
		return 0, 0
	}
	d := hi - lo
	switch hi {
	case r:
		degrees = math.Mod((g-b)/d+6, 6)
	case g:
		degrees = (b-r)/d + 2
	default:
		degrees = (r-g)/d + 4
	}
	return degrees * 60, d / (1 - math.Abs(hi+lo-1))
}

var cssBlock = regexp.MustCompile(`([^{}]+)\{([^{}]*)\}`)
var cssSet = regexp.MustCompile(`--([a-z-]+):\s*([^;]+);`)

// readPalettes reads every palette's colors out of app.css: palette, then
// "d" or "l", then the variable's name.
func readPalettes(t *testing.T) (map[string]map[string]map[string]rgba, string) {
	t.Helper()
	b, err := webFS.ReadFile("web/static/app.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(b)
	out := map[string]map[string]map[string]rgba{}
	named := regexp.MustCompile(`\[data-palette="([a-z]+)"\]`)
	for _, block := range cssBlock.FindAllStringSubmatch(css, -1) {
		for _, sel := range strings.Split(block[1], ",") {
			m := named.FindStringSubmatch(sel)
			if m == nil || strings.TrimSpace(sel) != m[0] {
				continue
			}
			sets := map[string]map[string]rgba{"d": {}, "l": {}}
			for _, set := range cssSet.FindAllStringSubmatch(block[2], -1) {
				version, name, found := strings.Cut(set[1], "-")
				if !found || sets[version] == nil {
					t.Errorf("%s sets --%s, which is neither a dark (--d-) nor a light (--l-) color", m[1], set[1])
					continue
				}
				c, err := parseColor(strings.TrimSpace(set[2]))
				if err != nil {
					t.Errorf("%s --%s: %v", m[1], set[1], err)
				}
				sets[version][name] = c
			}
			if out[m[1]] != nil {
				t.Errorf("the palette %s is in app.css twice", m[1])
			}
			out[m[1]] = sets
		}
	}
	return out, css
}

// TestThemesComplete: the stylesheet and the program name the same ten
// palettes, each sets every color in both versions and nothing else, and
// every page is told which version to use for every color.
func TestThemesComplete(t *testing.T) {
	got, css := readPalettes(t)
	if len(palettes) != 10 {
		t.Errorf("there are %d palettes, not ten", len(palettes))
	}
	for _, p := range palettes {
		sets := got[p.Key]
		if sets == nil {
			t.Errorf("app.css has no palette named %s", p.Key)
			continue
		}
		for _, version := range []string{"d", "l"} {
			for _, name := range colorNames {
				if _, ok := sets[version][name]; !ok {
					t.Errorf("%s does not set --%s-%s", p.Key, version, name)
				}
			}
			if len(sets[version]) != len(colorNames) {
				t.Errorf("%s sets %d --%s- colors, and there are %d", p.Key, len(sets[version]), version, len(colorNames))
			}
		}
		delete(got, p.Key)
	}
	for key := range got {
		t.Errorf("app.css has a palette named %s that the program does not offer", key)
	}
	if !strings.Contains(css, `:root, [data-palette="`+palettes[0].Key+`"] {`) {
		t.Errorf("the first palette, %s, is not what a page without a choice is given", palettes[0].Key)
	}
	// The three places that say which version a page uses.
	for selector, version := range map[string]string{"\n:root {": "d", "\n:root[data-theme=\"light\"] {": "l", "\n  :root[data-theme=\"system\"] {": "l"} {
		at := strings.Index(css, selector)
		if at < 0 {
			t.Errorf("app.css has no block%s", selector)
			continue
		}
		block := css[at : at+strings.Index(css[at:], "}")]
		for _, name := range colorNames {
			if !strings.Contains(block, "--"+name+": var(--"+version+"-"+name+");") {
				t.Errorf("the block%s does not set --%s from --%s-%s", selector, name, version, name)
			}
		}
	}
	// A rule may only use a color that exists.
	known := map[string]bool{}
	for _, name := range colorNames {
		known[name], known["d-"+name], known["l-"+name] = true, true, true
	}
	for _, use := range regexp.MustCompile(`var\(--([a-z-]+)\)`).FindAllStringSubmatch(css, -1) {
		if !known[use[1]] {
			t.Errorf("app.css uses --%s, which no palette sets", use[1])
		}
	}
}

// TestThemeContrast measures every pair of colors that is used together,
// in every palette and both versions: 4.5 to 1 for words, 3 to 1 for the
// edge of a control and for the ring around what has the keyboard.
func TestThemeContrast(t *testing.T) {
	got, _ := readPalettes(t)
	type measured struct {
		ratio float64
		what  string
	}
	var all []measured
	for _, p := range palettes {
		for _, version := range []string{"d", "l"} {
			c := got[p.Key][version]
			if len(c) != len(colorNames) {
				continue // TestThemesComplete says what is missing
			}
			grounds := []string{"canvas", "surface", "raised"}
			check := func(want float64, front string, fg rgba, back string, bg rgba) {
				r := contrast(fg, bg)
				what := fmt.Sprintf("%s %s: %s on %s", p.Key, map[string]string{"d": "dark", "l": "light"}[version], front, back)
				all = append(all, measured{r, what})
				if r < want {
					t.Errorf("%s is %.2f to 1, and needs %.1f", what, r, want)
				}
			}
			for _, g := range grounds {
				ground := c[g]
				hovered := c["neutral-bg"].over(ground)
				// Words: the page's own, the quieter ones, and links, plain and
				// on a row or a menu entry the pointer is over.
				for _, words := range []string{"text", "muted", "link"} {
					check(4.5, words, c[words], g, ground)
					check(4.5, words, c[words], "neutral-bg over "+g, hovered)
				}
				// Each kind of label, tile and message: its color alone, its
				// color on its own tint, and ordinary words on that tint.
				for _, kind := range []string{"danger", "warn", "ok"} {
					tint := c[kind+"-bg"].over(ground)
					check(4.5, kind, c[kind], g, ground)
					check(4.5, kind, c[kind], kind+"-bg over "+g, tint)
					check(4.5, "text", c["text"], kind+"-bg over "+g, tint)
				}
				// Edges: a field's or a button's border, the keyboard's ring,
				// and the filled button, the ticked box and the marker of the
				// page one is on, all against what is around them.
				for _, edge := range []string{"control", "focus", "primary"} {
					check(3, edge, c[edge], g, ground)
				}
			}
			check(4.5, "primary-text", c["primary-text"], "primary", c["primary"])
			check(4.5, "primary-text", c["primary-text"], "primary-hover", c["primary-hover"])
			mark, _ := parseColor(wordmark[version])
			check(4.5, "the wordmark", mark, "surface", c["surface"])

			// A warning stays amber, danger red and success green.
			for kind, between := range map[string][2]float64{"danger": {345, 25}, "warn": {30, 55}, "ok": {65, 150}} {
				h, s := c[kind].hue()
				inside := h >= between[0] && h <= between[1]
				if between[0] > between[1] {
					inside = h >= between[0] || h <= between[1]
				}
				if !inside || s < 0.2 {
					t.Errorf("%s %s: --%s is at %.0f degrees with strength %.2f, outside %v", p.Key, version, kind, h, s, between)
				}
			}
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].ratio < all[j].ratio })
	if len(all) > 0 {
		t.Logf("%d pairs measured. The lowest: %.2f to 1, %s", len(all), all[0].ratio, all[0].what)
		for _, m := range all {
			t.Logf("%6.2f  %s", m.ratio, m.what)
		}
	}
}

// TestThemesDistinct: no two palettes look alike. Each differs from every
// other in its background or in its accent, in both versions.
func TestThemesDistinct(t *testing.T) {
	got, _ := readPalettes(t)
	apart := func(a, b rgba) float64 {
		return math.Sqrt((a.r-b.r)*(a.r-b.r) + (a.g-b.g)*(a.g-b.g) + (a.b-b.b)*(a.b-b.b))
	}
	for i, a := range palettes {
		for _, b := range palettes[i+1:] {
			for _, version := range []string{"d", "l"} {
				x, y := got[a.Key][version], got[b.Key][version]
				if x == nil || y == nil {
					continue
				}
				d := math.Max(apart(x["canvas"], y["canvas"]), apart(x["primary"], y["primary"]))
				if d < 24 {
					t.Errorf("%s and %s are too alike in their %s version: %.0f apart", a.Key, b.Key, version, d)
				}
			}
		}
	}
}

// browser is a person's browser for a test: it keeps cookies and follows a
// form's redirect.
type browser struct {
	t      *testing.T
	base   string
	client *http.Client
}

func newBrowser(t *testing.T, base string) *browser {
	jar, _ := cookiejar.New(nil)
	return &browser{t, base, &http.Client{Jar: jar}}
}

func (b *browser) get(path string) string {
	b.t.Helper()
	resp, err := b.client.Get(b.base + path)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return string(body)
}

func (b *browser) post(path string, form url.Values) (int, string) {
	b.t.Helper()
	resp, err := b.client.PostForm(b.base+path, form)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

var htmlTag = regexp.MustCompile(`<html[^>]*>`)
var csrfField = regexp.MustCompile(`name="csrf" value="([0-9a-f]+)"`)

// drawn is how a page says it is to be drawn: its palette and its version.
func drawn(page string) string {
	tag := htmlTag.FindString(page)
	palette := regexp.MustCompile(`data-palette="([^"]*)"`).FindStringSubmatch(tag)
	theme := regexp.MustCompile(`data-theme="([^"]*)"`).FindStringSubmatch(tag)
	out := "none"
	if palette != nil {
		out = palette[1]
	}
	if theme != nil {
		return out + " " + theme[1]
	}
	return out + " dark"
}

// TestPaletteKeptAndApplied: the choice is kept on the account, survives the
// portal being started again, and is on every page the server sends, while
// the sign-in page and the administrator token get the first palette.
func TestPaletteKeptAndApplied(t *testing.T) {
	defer logs.Reset()
	dir := t.TempDir()
	p, err := OpenPortal(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.AddAccount("administrator", "alex", "admin", "a-long-enough-password", ""); err != nil {
		t.Fatal(err)
	}
	// An account from before there were palettes: a theme and nothing else.
	if err := p.SetProfile("alex", "", "light"); err != nil {
		t.Fatal(err)
	}
	saved, _ := os.ReadFile(filepath.Join(dir, "accounts.json"))
	if strings.Contains(string(saved), "palette") {
		t.Error("an account that never chose colors has some written down")
	}
	serve := func(p *Portal) *httptest.Server {
		mux := http.NewServeMux()
		p.web(mux)
		p.web2(mux)
		p.webAccounts(mux)
		p.webDashboard(mux)
		return httptest.NewServer(mux)
	}
	srv := serve(p)
	defer srv.Close()

	me := newBrowser(t, srv.URL)
	if got := drawn(me.get("/login")); got != "fox dark" {
		t.Errorf("the sign-in page is drawn %q", got)
	}
	me.post("/login", url.Values{"name": {"alex"}, "token": {"a-long-enough-password"}})
	account := me.get("/account")
	if got := drawn(account); got != "fox light" {
		t.Errorf("an account saved before palettes is drawn %q, and had light", got)
	}
	if n := strings.Count(account, `name="palette"`); n != len(palettes) {
		t.Errorf("the account page offers %d palettes, not %d", n, len(palettes))
	}
	if !strings.Contains(account, `name="palette" value="fox" checked`) {
		t.Error("the account page does not show the first palette as the one in use")
	}
	csrf := csrfField.FindStringSubmatch(account)
	if csrf == nil {
		t.Fatal("the account page has no form")
	}

	// Choosing colors, and dark or light, in one form.
	if status, _ := me.post("/account/theme", url.Values{"csrf": {csrf[1]}, "palette": {"fern"}, "theme": {"dark"}}); status != http.StatusOK {
		t.Errorf("saving the appearance answered %d", status)
	}
	for _, path := range []string{"/", "/dashboard", "/patches", "/account"} {
		if got := drawn(me.get(path)); got != "fern dark" {
			t.Errorf("%s is drawn %q after choosing fern and dark", path, got)
		}
	}
	if !strings.Contains(me.get("/account"), `name="palette" value="fern" checked`) {
		t.Error("the account page does not show fern as the one in use")
	}
	// A form that sends no colors leaves them alone.
	me.post("/account/theme", url.Values{"csrf": {csrf[1]}, "theme": {"system"}})
	if got := drawn(me.get("/")); got != "fern system" {
		t.Errorf("changing only dark or light left the page drawn %q", got)
	}
	// Colors that do not exist are refused and change nothing.
	if status, _ := me.post("/account/theme", url.Values{"csrf": {csrf[1]}, "palette": {"neon"}, "theme": {"light"}}); status != http.StatusBadRequest {
		t.Errorf("colors that do not exist answered %d", status)
	}
	if got := drawn(me.get("/")); got != "fern system" {
		t.Errorf("a refused choice left the page drawn %q", got)
	}
	if err := p.SetPalette("alex", `"><script>`); err == nil {
		t.Error("a palette that does not exist was kept")
	}
	if err := p.SetPalette("nobody", "fern"); err == nil {
		t.Error("an account that does not exist was given colors")
	}

	// Signed out, the sign-in page is the first palette again: the colors
	// belong to the account, not to the browser.
	me.post("/logout", url.Values{"csrf": {csrf[1]}})
	if got := drawn(me.get("/login")); !strings.HasPrefix(got, "fox ") {
		t.Errorf("the sign-in page after signing out is drawn %q", got)
	}

	// The administrator token is not an account: the first palette, and no
	// colors offered or kept.
	token, err := os.ReadFile(filepath.Join(dir, "admin-token"))
	if err != nil {
		t.Fatal(err)
	}
	admin := newBrowser(t, srv.URL)
	admin.post("/login", url.Values{"with": {"token"}, "token": {strings.TrimSpace(string(token))}})
	page := admin.get("/account")
	if !strings.Contains(page, "administrator token") {
		t.Fatal("signing in with the administrator token did not work")
	}
	if strings.Contains(page, `name="palette"`) {
		t.Error("the administrator token is offered colors")
	}
	tokenCSRF := csrfField.FindStringSubmatch(page)
	admin.post("/account/theme", url.Values{"csrf": {tokenCSRF[1]}, "palette": {"stove"}, "theme": {"light"}})
	if got := drawn(admin.get("/")); got != "fox light" {
		t.Errorf("with the administrator token the page is drawn %q", got)
	}

	// Started again, the account still has what it chose.
	srv.Close()
	again, err := OpenPortal(dir)
	if err != nil {
		t.Fatal(err)
	}
	srv2 := serve(again)
	defer srv2.Close()
	back := newBrowser(t, srv2.URL)
	back.post("/login", url.Values{"name": {"alex"}, "token": {"a-long-enough-password"}})
	if got := drawn(back.get("/")); got != "fern system" {
		t.Errorf("after the portal was started again the page is drawn %q", got)
	}
	// A palette this program no longer has falls back to the first.
	again.mu.Lock()
	again.accounts["alex"].Palette = "gone"
	again.mu.Unlock()
	if got := drawn(back.get("/")); got != "fox system" {
		t.Errorf("a palette that no longer exists is drawn %q", got)
	}
}
