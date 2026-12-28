// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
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
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// needsBefore is the rule the portal had before a role was a level in each
// area: the least of three roles a request called for, from its path. It is
// kept here, as it was, so that the built-in roles can be shown to be held
// to exactly what it held them to.
func needsBefore(r *http.Request) string {
	path := r.URL.Path
	switch {
	case strings.HasPrefix(path, "/accounts"), strings.HasPrefix(path, "/add"), strings.HasPrefix(path, "/logs"), strings.HasPrefix(path, "/settings"):
		return "admin"
	// What is new since: who is told of a job is for who makes jobs.
	case path == "/jobs/new", path == "/policies/new", strings.HasSuffix(path, "/people"), strings.HasPrefix(path, "/pick/") && strings.HasSuffix(path, "accounts"), path == "/pick/webhooks", path == "/tags/from-file":
		return "operator"
	case r.Method != http.MethodPost:
		return "viewer"
	case path == "/logout", path == "/account", strings.HasPrefix(path, "/account/"):
		return "viewer"
	case strings.HasPrefix(path, "/scripts"), strings.HasSuffix(path, "/revoke"):
		return "admin"
	}
	return "operator"
}

// areaNames and levelNames are the constants a page may be registered with.
var areaNames = map[string]string{
	"areaKey": areaKey, "areaDevices": areaDevices, "areaInstall": areaInstall, "areaRestart": areaRestart, "areaScripts": areaScripts,
	"areaScriptEditing": areaScriptEditing, "areaJobs": areaJobs, "areaInventory": areaInventory, "areaVulns": areaVulns, "areaTags": areaTags,
	"areaActivity": areaActivity, "areaOverview": areaOverview, "areaEnrollment": areaEnrollment, "areaLogs": areaLogs, "areaSettings": areaSettings,
	"areaAccounts": areaAccounts, "areaKeys": areaKeys, "areaReports": areaReports,
}
var levelNames = map[string]string{"levelRead": levelRead, "levelWrite": levelWrite}

// open are the only things the portal serves to somebody who is not signed
// in, or past a check of its own: the files of the pages, signing in, the
// theme of a browser nobody is signed in on, the agents' calls, which each
// check a device's secret, the answer for a part of the API that does not
// exist, whether the portal is well, and the program itself with the scripts
// that install it, which a machine with no agent yet has nobody to sign in
// for.
var open = map[string]bool{
	"GET /static/": true, "GET /login": true, "POST /login": true, "POST /theme": true,
	// Signing in through an identity provider, there and back.
	"GET /login/sso/{id}": true, "GET /login/sso/{id}/back": true, "POST /login/sso/{id}/acs": true, "GET /login/sso/{id}/metadata": true,
	"POST /api/v1/enroll": true, "POST /api/v1/enrol": true, "POST /api/v1/report": true, "POST /api/v1/poll": true, "POST /api/v1/result": true,
	"/api/v2/":  true,
	"POST /mcp": true, // takes the API's keys, and asks the API with them
	// A sign-in provider that makes accounts, with the token it was given.
	"GET /scim/v2/{provider}/{what...}": true, "POST /scim/v2/{provider}/{what...}": true, "PUT /scim/v2/{provider}/{what...}": true,
	"PATCH /scim/v2/{provider}/{what...}": true, "DELETE /scim/v2/{provider}/{what...}": true,
	"GET /health": true, "GET /download/{name}": true, "GET /install.sh": true, "GET /install.ps1": true,
}

type route struct{ Pattern, Area, Level, Where string }

// pageRoutes reads the portal's source for everything it registers, and
// fails for anything registered without naming its area and its level.
func pageRoutes(t *testing.T) []route {
	t.Helper()
	fset := token.NewFileSet()
	//lint:ignore SA1019 the package that replaces it is not in the standard library
	pkgs, err := parser.ParseDir(fset, ".", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []route
	for _, pkg := range pkgs {
		for name, file := range pkg.Files {
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "HandleFunc" && sel.Sel.Name != "Handle" || len(call.Args) != 2 {
					return true
				}
				if on, ok := sel.X.(*ast.Ident); !ok || on.Name != "mux" {
					return true
				}
				where := fset.Position(call.Pos()).String()
				lit, ok := call.Args[0].(*ast.BasicLit)
				if !ok {
					// The API's endpoints are registered by one function, which
					// has its own test in keys_test.go.
					if filepath.Base(name) != "api.go" {
						t.Errorf("%s: something is served under a path that is not written out", where)
					}
					return true
				}
				pattern, _ := strconv.Unquote(lit.Value)
				if open[pattern] {
					return true
				}
				r := route{Pattern: pattern, Where: where}
				if wrap, ok := call.Args[1].(*ast.CallExpr); ok && len(wrap.Args) >= 3 {
					fn := ""
					switch f := wrap.Fun.(type) {
					case *ast.Ident:
						fn = f.Name
					case *ast.SelectorExpr:
						fn = f.Sel.Name
					}
					area, isArea := wrap.Args[0].(*ast.Ident)
					level, isLevel := wrap.Args[1].(*ast.Ident)
					if (fn == "signedIn" || fn == "page" || fn == "act") && isArea && isLevel {
						r.Area, r.Level = areaNames[area.Name], levelNames[level.Name]
					}
				}
				if r.Area == "" || r.Level == "" {
					t.Errorf("%s: %q is served without naming its area and its level: register it with signedIn, page or act and the constants", where, pattern)
					return true
				}
				out = append(out, r)
				return true
			})
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Pattern < out[b].Pattern })
	return out
}

// Every page and every form names the area it belongs to and the level it
// needs. This reads the source, so that one added without fails here.
func TestEveryPageNamesItsAreaAndLevel(t *testing.T) {
	routes := pageRoutes(t)
	if len(routes) < 55 {
		t.Errorf("found %d pages and forms: this test no longer reads the portal's source", len(routes))
	}
	for _, r := range routes {
		if r.Area == areaKey && r.Level != levelRead {
			t.Errorf("%s: %q asks for what everyone has at a level nobody has", r.Where, r.Pattern)
		}
		if r.Area != areaKey && !areaOf(r.Area).has(r.Level) {
			t.Errorf("%s: %q asks for %s at %s, a level that area does not have", r.Where, r.Pattern, r.Area, r.Level)
		}
	}
	if len(areaNames) != len(areas)+1 {
		t.Errorf("this test knows %d areas, and there are %d and the one everyone has", len(areaNames), len(areas))
	}
	// Every level an area has is one something asks for: a page, a form, or
	// a job that does it. A level nothing asks for could be given and mean
	// nothing.
	asked := map[keyNeed]bool{{areaInstall, levelWrite}: true, {areaDevices, levelWrite}: true, {areaRestart, levelWrite}: true, {areaScripts, levelWrite}: true}
	for _, r := range routes {
		asked[keyNeed{r.Area, r.Level}] = true
	}
	for _, a := range areas {
		for _, l := range []string{levelRead, levelWrite} {
			if a.has(l) && !asked[keyNeed{a.ID, l}] {
				t.Errorf("the area %s has the level %s, and nothing asks for it", a.ID, l)
			}
		}
	}
	// No page asks about a role by its name or its rank, and no style hides
	// what a role may not do: a page asks May for the thing itself.
	may := regexp.MustCompile(`\.May "([^"]*)" "([^"]*)"`)
	pagesDir, _ := filepath.Glob("web/*.html")
	asks := 0
	for _, f := range pagesDir {
		b, _ := os.ReadFile(f)
		if regexp.MustCompile(`(eq|ne) \$?\.Role|role-\{\{`).Match(b) {
			t.Errorf("%s decides by the name of a role", f)
		}
		for _, m := range may.FindAllStringSubmatch(string(b), -1) {
			asks++
			if !areaOf(m[1]).has(m[2]) {
				t.Errorf("%s asks May %q %q, which is no area and level", f, m[1], m[2])
			}
		}
	}
	if asks < 40 {
		t.Errorf("the pages ask May %d times: this test no longer reads them", asks)
	}
	css, _ := os.ReadFile("web/static/app.css")
	if strings.Contains(string(css), ".role-") {
		t.Error("the stylesheet hides things by the name of a role")
	}
	src, _ := filepath.Glob("*.go")
	for _, f := range src {
		b, _ := os.ReadFile(f)
		if !strings.HasSuffix(f, "_test.go") && strings.Contains(string(b), "roleRank") {
			t.Errorf("%s compares roles by rank", f)
		}
	}
}

// site is a portal with something of everything, served for a test.
type site struct {
	t                                      *testing.T
	p                                      *Portal
	srv                                    *httptest.Server
	device, other, job, script, adminToken string
}

func newSite(t *testing.T) *site {
	t.Helper()
	dir := t.TempDir()
	p, err := OpenPortal(dir)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	p.routes(mux)
	s := &site{t: t, p: p, srv: httptest.NewServer(mux)}
	t.Cleanup(s.srv.Close)
	token, _ := os.ReadFile(filepath.Join(dir, "admin-token"))
	s.adminToken = strings.TrimSpace(string(token))
	enroll := func(name string) string {
		tok, _ := p.NewEnrollToken()
		id, secret, err := p.Enroll(tok, name)
		if err != nil {
			t.Fatal(err)
		}
		req, _ := http.NewRequest("POST", s.srv.URL+"/api/v1/report", strings.NewReader(`{"hostname":"`+name+`","os":"linux","arch":"amd64","agent":"0.34.0","interval":3600,"providers":["apt"],"updates":[{"provider":"apt","name":"curl","current":"8.5.0-1","target":"8.5.0-2","security":true,"cves":["CVE-2026-0002"],"severity":"high"}],"asset":{"maker":"Dell Inc.","serial":"ABC1234"},"software":[{"kind":"apt","name":"openssl","version":"3.0.13"}]}`))
		req.Header.Set("Authorization", "Bearer "+id+"."+secret)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("the report of %s: %v %v", name, resp, err)
		}
		resp.Body.Close()
		return id
	}
	s.device, s.other = enroll("web-01"), enroll("db-01")
	if s.script, err = p.SaveScript(builtIn, "", "tidy", "sh", "true"); err != nil {
		t.Fatal(err)
	}
	if err := p.SaveTag(builtIn, Tag{Name: "web"}); err != nil {
		t.Fatal(err)
	}
	job := &Job{Title: "Nightly", Devices: []string{s.device}, When: "recurring", Cron: "0 3 * * *", Reboot: "never", Enabled: true, Select: model.Selection{Mode: "none"}}
	if err := p.SaveJob(builtIn, job); err != nil {
		t.Fatal(err)
	}
	s.job = job.ID
	return s
}

// account makes an account with a role, and signs it in.
func (s *site) account(name, role string) *visitor {
	s.t.Helper()
	if err := s.p.AddAccount(builtIn, name, role, name+"-password-12345", ""); err != nil {
		s.t.Fatal(err)
	}
	return s.signIn(url.Values{"name": {name}, "token": {name + "-password-12345"}})
}

func (s *site) signIn(form url.Values) *visitor {
	s.t.Helper()
	jar, _ := cookiejar.New(nil)
	v := &visitor{t: s.t, base: s.srv.URL, client: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	if status, body := v.post("/login", form); status != http.StatusSeeOther {
		s.t.Fatalf("signing in with %v: %d %s", form["name"], status, body)
	}
	_, page := v.get("/account")
	m := csrfField.FindStringSubmatch(page)
	if m == nil {
		s.t.Fatalf("the account page of %v has no form: %s", form["name"], text.Clip(page, 200))
	}
	v.csrf = m[1]
	return v
}

// visitor is one signed-in browser, which does not follow where it is sent.
type visitor struct {
	t      *testing.T
	base   string
	client *http.Client
	csrf   string
}

func (v *visitor) get(path string) (int, string) {
	v.t.Helper()
	resp, err := v.client.Get(v.base + path)
	if err != nil {
		v.t.Fatal(err)
	}
	defer resp.Body.Close()
	return resp.StatusCode, v.whole(path, resp.Body)
}

func (v *visitor) post(path string, form url.Values) (int, string) {
	v.t.Helper()
	if form == nil {
		form = url.Values{}
	}
	if v.csrf != "" {
		form.Set("csrf", v.csrf)
	}
	resp, err := v.client.PostForm(v.base+path, form)
	if err != nil {
		v.t.Fatal(err)
	}
	defer resp.Body.Close()
	return resp.StatusCode, v.whole(path, resp.Body)
}

// whole reads a page, which may not hold the mark the template package puts
// in the place of a link or a style it does not trust.
func (v *visitor) whole(path string, body io.Reader) string {
	v.t.Helper()
	page, _ := io.ReadAll(body)
	if bytes.Contains(page, []byte("ZgotmplZ")) {
		v.t.Errorf("%s holds a value the template left out", path)
	}
	return string(page)
}

// refused reports whether an answer is the portal refusing a role.
func refused(status int, body string) bool {
	return status == http.StatusForbidden && strings.HasPrefix(body, "Your role is ")
}

// request is a request that reaches a registered pattern: its method, its
// path with something real in each place, and what a form would send.
func (s *site) requests(pattern string) (method string, paths []string, forms []url.Values) {
	method, path, _ := strings.Cut(pattern, " ")
	path = strings.ReplaceAll(path, "{$}", "")
	switch {
	case pattern == "POST /devices/{id}/revoke":
		// A device that does not exist: ending a real one's access would
		// change what the requests after it meet.
		path = "/devices/ffffffffffff/revoke"
	case strings.HasPrefix(path, "/devices/{id}"):
		path = strings.ReplaceAll(path, "{id}", s.device)
	case strings.HasPrefix(path, "/jobs/{id}"):
		path = strings.ReplaceAll(strings.ReplaceAll(path, "{id}", s.job), "{action}", "skip")
	}
	path = strings.NewReplacer("{id}", "ffffffffffff", "{name}", "nobody", "{change}", "enable", "{step}", "begin").Replace(path)
	if pattern == "POST /devices/{id}/act" {
		// Each button of a device's page is its own request.
		for _, do := range []string{"check", "all", "security", "selected", "script", "reboot"} {
			paths = append(paths, path)
			forms = append(forms, url.Values{"do": {do}, "item": {"apt|curl"}, "script": {s.script}})
		}
		return method, paths, forms
	}
	if pattern == "POST /patches/job" {
		for _, do := range []string{"now", "plan"} {
			paths = append(paths, path)
			forms = append(forms, url.Values{"do": {do}, "item": {"apt|curl"}})
		}
		return method, paths, forms
	}
	return method, []string{path}, []url.Values{{}}
}

// The three built-in roles are held to exactly what the three roles were
// held to before: every page, every form and every button, asked as each of
// them, is refused now if and only if it was refused then.
func TestBuiltInRolesAreHeldToTheSame(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	routes := pageRoutes(t)
	compared := 0
	for _, role := range []string{"viewer", "operator", "admin", "the administrator token"} {
		var v *visitor
		if role == "the administrator token" {
			v = s.signIn(url.Values{"with": {"token"}, "token": {s.adminToken}})
		} else {
			v = s.account("the-"+role, role)
		}
		for _, r := range routes {
			if r.Pattern == "POST /logout" || strings.Contains(r.Pattern, " /roles") {
				continue // signing out ends the visit; roles are new, and tested below
			}
			method, paths, forms := s.requests(r.Pattern)
			for i, path := range paths {
				req := httptest.NewRequest(method, path, nil)
				was := role != "the administrator token" && oldRank[role] < oldRank[needsBefore(req)]
				var status int
				var body string
				if method == "GET" {
					status, body = v.get(path)
				} else {
					status, body = v.post(path, forms[i])
				}
				compared++
				if now := refused(status, body); now != was {
					t.Errorf("%s %s %v as %s: refused then %v, now %v (%d %s)", method, path, forms[i], role, was, now, status, text.Clip(body, 120))
				}
				if status == http.StatusSeeOther && strings.Contains(body, "/login") {
					t.Fatalf("%s %s as %s ended the visit", method, path, role)
				}
			}
		}
		// The roles are for those who manage accounts, as the accounts are.
		for _, path := range []string{"GET /roles", "POST /roles", "POST /roles/nobody/delete"} {
			method, p, _ := strings.Cut(path, " ")
			var status int
			var body string
			if method == "GET" {
				status, body = v.get(p)
			} else {
				status, body = v.post(p, nil)
			}
			if want := role == "viewer" || role == "operator"; refused(status, body) != want {
				t.Errorf("%s as %s: refused %v, want %v (%d)", path, role, !want, want, status)
			}
		}
		if status, _ := v.get("/account"); status != http.StatusOK {
			t.Errorf("%s is no longer signed in after all that: %d", role, status)
		}
		if status, _ := v.post("/logout", nil); status != http.StatusSeeOther {
			t.Errorf("%s signs out: %d", role, status)
		}
	}
	if compared < 200 {
		t.Errorf("compared %d answers: the comparison no longer runs", compared)
	}
	// And what the table says of them, level by level, is what the API's
	// keys were held to: a viewer reads, an operator and an admin also write.
	for _, a := range keyAreas {
		for _, level := range []string{levelRead, levelWrite} {
			if !keyAreaOf(a.ID).has(level) {
				continue
			}
			// Adding and ending devices, writing scripts, the settings and
			// the logs were never a key's, and are an admin's alone among
			// the roles: there is no then to compare them with.
			if a.ID == areaEnrollment || a.ID == areaScriptEditing || a.ID == areaSettings || a.ID == areaLogs || a.ID == areaAccounts {
				continue
			}
			for role, rank := range oldRank {
				was := rank >= map[string]int{levelRead: 1, levelWrite: 2}[level]
				if now := covers(roleLevel(rol(role), a.ID), level); now != was {
					t.Errorf("a key of a %s, %s at %s: allowed then %v, now %v", role, a.ID, level, was, now)
				}
			}
		}
	}
}

var (
	postForm   = regexp.MustCompile(`<form[^>]*method="post"[^>]*>`)
	attrAction = regexp.MustCompile(`action="([^"]*)"`)
	attrID     = regexp.MustCompile(` id="([^"]*)"`)
	formButton = regexp.MustCompile(`<button[^>]*form="([^"]*)"[^>]*name="do" value="([^"]*)"`)
	link       = regexp.MustCompile(`href="(/[^"#]*)"`)
)

// offers is everything a page offers its reader to press or follow: each
// form with what its buttons send, and each link.
func offers(page string) (forms map[string][]url.Values, links []string) {
	forms = map[string][]url.Values{}
	byID := map[string]string{}
	for _, tag := range postForm.FindAllString(page, -1) {
		action := attrAction.FindStringSubmatch(tag)
		if action == nil {
			continue
		}
		if id := attrID.FindStringSubmatch(tag); id != nil {
			byID[id[1]] = action[1]
			continue // pressed through its buttons, which are elsewhere on the page
		}
		forms[action[1]] = append(forms[action[1]], url.Values{})
	}
	for _, b := range formButton.FindAllStringSubmatch(page, -1) {
		if action := byID[b[1]]; action != "" {
			forms[action] = append(forms[action], url.Values{"do": {b[2]}, "item": {"apt|curl"}})
		}
	}
	for _, l := range link.FindAllStringSubmatch(page, -1) {
		if !strings.HasPrefix(l[1], "/static/") && !strings.HasPrefix(l[1], "/avatars/") {
			links = append(links, strings.ReplaceAll(l[1], "&amp;", "&"))
		}
	}
	return forms, links
}

var (
	inputTag  = regexp.MustCompile(`<input[^>]*>`)
	selectTag = regexp.MustCompile(`(?s)<select[^>]*name="([^"]*)"[^>]*>(.*?)</select>`)
	optionTag = regexp.MustCompile(`<option[^>]*value="([^"]*)"([^>]*)>`)
	attr      = func(tag, name string) string {
		m := regexp.MustCompile(` ` + name + `="([^"]*)"`).FindStringSubmatch(tag)
		if m == nil {
			return ""
		}
		return m[1]
	}
)

// choices reads the form that posts to an action: what it sends as it
// stands, and every choice it offers beyond that, each as the one field
// and value choosing it would send.
func choices(page, action string) (stands url.Values, offered [][2]string) {
	start := strings.Index(page, `action="`+action+`"`)
	if start < 0 {
		return nil, nil
	}
	form := page[start:]
	if end := strings.Index(form, "</form>"); end >= 0 {
		form = form[:end]
	}
	stands = url.Values{}
	for _, tag := range inputTag.FindAllString(form, -1) {
		name, value, kind := attr(tag, "name"), attr(tag, "value"), attr(tag, "type")
		switch {
		case name == "" || name == "csrf":
		case kind == "radio" || kind == "checkbox":
			if value == "" {
				value = "on"
			}
			if strings.Contains(tag, " checked") {
				stands.Add(name, value)
			}
			offered = append(offered, [2]string{name, value})
		default:
			stands.Set(name, value)
		}
	}
	for _, sel := range selectTag.FindAllStringSubmatch(form, -1) {
		for i, o := range optionTag.FindAllStringSubmatch(sel[2], -1) {
			if i == 0 || strings.Contains(o[2], "selected") {
				stands.Set(sel[1], o[1])
			}
			offered = append(offered, [2]string{sel[1], o[1]})
		}
	}
	return stands, offered
}

// A page never offers its reader something they may not use. Every page a
// person of a role can open is read for its forms, buttons and links, and
// each is then pressed or followed as that person: none is refused for
// their role. A portal of its own is used for each, because pressing
// everything changes it.
func TestNoPageOffersWhatItsReaderMayNotUse(t *testing.T) {
	defer logs.Reset()
	made := map[string]map[string]string{
		"auditor":    {areaDevices: levelRead, areaJobs: levelRead, areaActivity: levelRead, areaLogs: levelRead, areaSettings: levelRead, areaAccounts: levelRead},
		"installer":  {areaDevices: levelRead, areaInstall: levelWrite},
		"checker":    {areaDevices: levelWrite, areaInventory: levelRead, areaVulns: levelRead},
		"planner":    {areaJobs: levelWrite, areaScripts: levelRead, areaTags: levelRead},
		"tagger":     {areaDevices: levelRead, areaTags: levelWrite, areaScripts: levelWrite},
		"restarter":  {areaDevices: levelRead, areaRestart: levelWrite, areaOverview: levelRead},
		"scribe":     {areaScripts: levelRead, areaScriptEditing: levelWrite, areaKeys: levelWrite},
		"doorman":    {areaDevices: levelRead, areaEnrollment: levelWrite, areaAccounts: levelWrite},
		"fitter":     {areaJobs: levelWrite, areaInstall: levelWrite, areaRestart: levelWrite},
		"runner":     {areaJobs: levelWrite, areaScripts: levelWrite, areaDevices: levelWrite},
		"nobody-yet": {},
	}
	pressed, chosen := map[string]int{}, map[string]int{}
	for _, role := range []string{"viewer", "operator", "admin", "auditor", "installer", "checker", "planner", "tagger", "restarter", "scribe", "doorman", "fitter", "runner", "nobody-yet"} {
		s := newSite(t)
		if grants, ok := made[role]; ok {
			if err := s.p.SaveRole(builtIn, true, role, "", grants); err != nil {
				t.Fatal(err)
			}
		}
		v := s.account("the-"+role, role)
		// Every page there is, with something real in each place.
		var pages []string
		for _, r := range pageRoutes(t) {
			if method, paths, _ := s.requests(r.Pattern); method == "GET" {
				pages = append(pages, paths...)
			}
		}
		pages = append(pages, "/roles?edit=auditor", "/scripts?edit="+s.script, "/jobs/new?device="+s.device)
		type press struct {
			from, action string
			form         url.Values
		}
		var presses []press
		follow := map[string]string{}
		opened := 0
		for _, path := range pages {
			status, body := v.get(path)
			if status != http.StatusOK {
				continue
			}
			opened++
			forms, links := offers(body)
			for action, sends := range forms {
				for _, form := range sends {
					presses = append(presses, press{path, action, form})
				}
			}
			for _, l := range links {
				follow[l] = path
			}
		}
		// The job form and the policy form: every choice either offers, made
		// alone on the form as it stands and then all of them together, is
		// taken from that person and not refused for their role.
		for _, path := range []string{"/jobs/new", "/policies/new"} {
			status, body := v.get(path)
			if status != http.StatusOK {
				continue
			}
			stands, offered := choices(body, "/jobs")
			if len(stands) < 4 {
				t.Errorf("as %s, %s has a form that sends %v: the form is no longer read", role, path, stands)
			}
			stands.Set("title", "x")
			send := func(what string, form url.Values) {
				chosen[role]++
				if status, body := v.post("/jobs", form); refused(status, body) || status == http.StatusForbidden {
					t.Errorf("as %s, %s offers %s, which is refused: %d %s", role, path, what, status, text.Clip(body, 160))
				}
			}
			send("the form as it stands", stands)
			every := url.Values{}
			for k, vs := range stands {
				every[k] = append([]string{}, vs...)
			}
			for _, o := range offered {
				one := url.Values{}
				for k, vs := range stands {
					one[k] = append([]string{}, vs...)
				}
				radioOrSelect := o[0] == "mode" || o[0] == "when" || o[0] == "reboot" || o[0] == "only" || o[0] == "rollout"
				if radioOrSelect {
					one.Set(o[0], o[1])
					every.Set(o[0], o[1])
				} else if !model.Has(one[o[0]], o[1]) {
					one.Add(o[0], o[1])
					every.Add(o[0], o[1])
				}
				send(o[0]+"="+o[1], one)
			}
			// Everything at once, with each way of choosing updates and of restarting.
			for _, o := range offered {
				if o[0] == "mode" || o[0] == "reboot" {
					all := url.Values{}
					for k, vs := range every {
						all[k] = append([]string{}, vs...)
					}
					all.Set(o[0], o[1])
					send("everything ticked, with "+o[0]+"="+o[1], all)
				}
			}
		}
		for l, from := range follow {
			if status, body := v.get(l); refused(status, body) {
				t.Errorf("as %s, %s offers a link to %s, which is refused: %s", role, from, l, text.Clip(body, 120))
			}
		}
		// Signing out is pressed last, and what would end the visit is not
		// pressed at all: changing one's own password signs one out.
		sort.Slice(presses, func(a, b int) bool { return presses[a].action < presses[b].action })
		for _, pr := range presses {
			if pr.action == "/logout" || pr.action == "/account" || pr.action == "/account/sessions" {
				continue
			}
			pressed[role]++
			if status, body := v.post(pr.action, pr.form); refused(status, body) {
				t.Errorf("as %s, %s offers %s %v, which is refused: %s", role, pr.from, pr.action, pr.form, text.Clip(body, 120))
			}
		}
		if opened < 3 && role != "nobody-yet" || len(follow) < 2 {
			t.Errorf("as %s, %d pages opened and %d links were found: the pages are no longer read", role, opened, len(follow))
		}
		// With nothing, a person still has their own account, and is sent to it.
		if role == "nobody-yet" {
			if status, _ := v.get("/"); status != http.StatusSeeOther {
				t.Errorf("a person whose role has nothing opens the first page: %d", status)
			}
			if _, body := v.get("/account"); strings.Contains(body, `action="/account/keys"`) || !strings.Contains(body, "may not have API keys") {
				t.Error("a person whose role may not have API keys is offered the form for one")
			}
		}
	}
	if chosen["admin"] < 60 || chosen["operator"] != chosen["admin"] || chosen["planner"] < 20 || chosen["planner"] >= chosen["operator"] || chosen["viewer"] != 0 {
		t.Errorf("choices of the job form and the policy form made: %v: the forms are no longer read", chosen)
	}
	if pressed["admin"] < 25 || pressed["operator"] < 12 || pressed["viewer"] >= pressed["operator"] || pressed["operator"] >= pressed["admin"] {
		t.Errorf("forms and buttons pressed: %v: the pages are no longer read", pressed)
	}
}

// What each role is shown on the pages that many can open: the thing itself
// is there for the one who may use it and absent for the one who may not.
func TestPagesShowWhatARoleMayUse(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	for role, grants := range map[string]map[string]string{
		"installer": {areaDevices: levelRead, areaInstall: levelWrite},
		"checker":   {areaDevices: levelWrite, areaInventory: levelRead},
		"tagger":    {areaDevices: levelRead, areaTags: levelWrite, areaLogs: levelRead},
		"planner":   {areaJobs: levelWrite},
		"fitter":    {areaJobs: levelWrite, areaInstall: levelWrite, areaRestart: levelWrite},
	} {
		if err := s.p.SaveRole(builtIn, true, role, "", grants); err != nil {
			t.Fatal(err)
		}
	}
	has := func(page string, things ...string) string {
		var out []string
		for _, thing := range things {
			if strings.Contains(page, thing) {
				out = append(out, thing)
			}
		}
		return strings.Join(out, " ")
	}
	things := []string{`value="selected"`, `value="check"`, `value="reboot"`, `value="script"`, "/revoke", "Hardware and system", "Save tags", `/jobs/new?device=`, "fixes 1 vulnerability"}
	for role, want := range map[string]string{
		"viewer":    `Hardware and system fixes 1 vulnerability`,
		"operator":  `value="selected" value="check" value="reboot" value="script" Hardware and system Save tags /jobs/new?device= fixes 1 vulnerability`,
		"admin":     `value="selected" value="check" value="reboot" value="script" /revoke Hardware and system Save tags /jobs/new?device= fixes 1 vulnerability`,
		"installer": `value="selected"`,
		"checker":   `value="check" Hardware and system`,
		"tagger":    `Save tags`,
		"planner":   "",
		"fitter":    "",
	} {
		v := s.account("the-"+role, role)
		status, page := v.get("/devices/" + s.device)
		if role == "planner" || role == "fitter" {
			// Neither reads the devices: what they are shown is the job form.
			if status != http.StatusForbidden {
				t.Errorf("a device's page, as %s: %d", role, status)
			}
		} else if got := has(page, things...); status != 200 || got != want {
			t.Errorf("a device's page, as %s (%d), shows: %s\nwant: %s", role, status, got, want)
		}
		// The job form offers what the role holds, and says what it leaves out.
		if status, form := v.get("/jobs/new"); status == http.StatusOK {
			got := has(form, `name="mode" value="security"`, `name="pre_refresh"`, `name="pre_script"`, `name="post_script"`, `id="reboot"`, `data-left-out="install"`, `data-left-out="devices"`, `data-left-out="scripts"`, `data-left-out="software"`, `data-left-out="restart"`)
			want := map[string]string{
				"operator": `name="mode" value="security" name="pre_refresh" name="pre_script" name="post_script" id="reboot"`,
				"admin":    `name="mode" value="security" name="pre_refresh" name="pre_script" name="post_script" id="reboot"`,
				"planner":  `data-left-out="install" data-left-out="devices" data-left-out="scripts" data-left-out="software" data-left-out="restart"`,
				"fitter":   `name="mode" value="security" id="reboot" data-left-out="devices" data-left-out="scripts"`,
			}[role]
			if got != want {
				t.Errorf("the job form, as %s, has: %s\nwant: %s", role, got, want)
			}
			if role == "planner" && !strings.Contains(form, `Left out: installing updates, so this job installs none. Your role, planner, does not have the permission "Installing updates".`) {
				t.Error("the job form does not say in a line what it leaves out, and why")
			}
		} else if role == "operator" || role == "admin" || role == "planner" || role == "fitter" {
			t.Errorf("the job form, as %s: %d", role, status)
		}
		_, nav := v.get("/account")
		var links []string
		for _, l := range []string{"/dashboard", "/patches", "/vulnerabilities", "/inventory", "/activity", "/jobs", "/policies", "/scripts", "/tags", "/logs", "/settings", "/accounts", "/roles"} {
			if strings.Contains(nav, `<a href="`+l+`"`) {
				links = append(links, l)
			}
		}
		wantNav := map[string]string{
			// An entry of the menu is a part of the work and leads to the
			// first of its pages the role may read: Admin leads a viewer
			// to the activity record and an admin to the settings.
			"viewer":    "/dashboard /patches /inventory /activity /jobs /tags",
			"operator":  "/dashboard /patches /inventory /activity /jobs /tags",
			"admin":     "/dashboard /patches /inventory /jobs /tags /settings",
			"installer": "/patches",
			"checker":   "/patches /inventory",
			"tagger":    "/patches /tags /logs",
			"planner":   "/jobs",
			"fitter":    "/jobs",
		}[role]
		if got := strings.Join(links, " "); got != wantNav {
			t.Errorf("the menu, as %s, has: %s\nwant: %s", role, got, wantNav)
		}
		// The pages of a part are tabs at the head of each of them, the
		// ones the role may read; a part with one page left has none.
		tabs := func(path string) string {
			_, page := v.get(path)
			_, strip, found := strings.Cut(page, `<nav class="tabs"`)
			if !found {
				return ""
			}
			strip, _, _ = strings.Cut(strip, "</nav>")
			var out []string
			for _, piece := range strings.Split(strip, `<a href="`)[1:] {
				link, rest, _ := strings.Cut(piece, `"`)
				if strings.HasPrefix(rest, ` aria-current="page"`) {
					link += "*"
				}
				out = append(out, link)
			}
			return strings.Join(out, " ")
		}
		for at, want := range map[string]map[string]string{
			"/jobs":               {"viewer": "/jobs* /policies /scripts /package-checks", "admin": "/jobs* /policies /scripts /package-checks", "planner": "/jobs* /policies"},
			"/policies":           {"admin": "/jobs /policies* /scripts /package-checks"},
			"/patches":            {"viewer": "/patches* /not-covered /held /vendor-releases /vulnerabilities /patching-times", "installer": "/patches* /not-covered /held"},
			"/inventory/software": {"admin": "/inventory /inventory/software* /containers /support /rules", "checker": "/inventory /inventory/software* /containers /support /rules"},
			"/inventory":          {"admin": "/inventory* /inventory/software /containers /support /rules"},
			"/roles":              {"admin": "/settings /settings/sign-in /settings/webhooks /accounts /roles* /activity /logs"},
			"/activity":           {"viewer": ""},
			"/logs":               {"tagger": ""},
			"/tags":               {"admin": ""},
		} {
			if w, ok := want[role]; ok {
				if got := tabs(at); got != w {
					t.Errorf("the tabs of %s, as %s: %q, want %q", at, role, got, w)
				}
			}
		}
	}
}

func TestRolesAreMadeChangedAndDeleted(t *testing.T) {
	defer logs.Reset()
	dir := t.TempDir()
	p, err := OpenPortal(dir)
	if err != nil {
		t.Fatal(err)
	}
	said := func() string {
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.events[len(p.events)-1].What
	}
	refusedWith := func(what string, err error, want string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want a refusal with %q", what, err, want)
		}
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	auditor := map[string]string{areaDevices: levelRead, areaJobs: levelRead, areaActivity: levelRead, areaInstall: "none"}
	must(p.SaveRole(builtIn, true, "Auditor ", " reads  what happened ", auditor))
	if got, want := said(), "Made the role auditor with devices: read; jobs: read; activity: read"; got != want {
		t.Errorf("the record says %q, want %q", got, want)
	}
	// What cannot be made.
	refusedWith("a role with a built-in name", p.SaveRole(builtIn, true, "admin", "", auditor), "built in")
	refusedWith("changing a built-in role", p.SaveRole(builtIn, false, "viewer", "", auditor), "built in")
	refusedWith("a role that exists", p.SaveRole(builtIn, true, "auditor", "", auditor), "already a role")
	refusedWith("changing a role that does not exist", p.SaveRole(builtIn, false, "nope", "", auditor), "no role called")
	refusedWith("a name that is not one", p.SaveRole(builtIn, true, "A B", "", auditor), "a role's name")
	refusedWith("the token's name", p.SaveRole(builtIn, true, builtIn, "", auditor), "a role's name")
	refusedWith("an area that does not exist", p.SaveRole(builtIn, true, "x1", "", map[string]string{"everything": levelWrite}), "no permission named")
	refusedWith("what everyone has, as a thing to give", p.SaveRole(builtIn, true, "x1", "", map[string]string{areaKey: levelRead}), "no permission named")
	refusedWith("a level that does not exist", p.SaveRole(builtIn, true, "x1", "", map[string]string{areaDevices: "admin"}), "has no level")
	refusedWith("writing where there is only reading", p.SaveRole(builtIn, true, "x1", "", map[string]string{areaLogs: levelWrite}), "has no level")
	refusedWith("reading where there is only doing", p.SaveRole(builtIn, true, "x1", "", map[string]string{areaInstall: levelRead}), "has no level")
	refusedWith("markup in a description", p.SaveRole(builtIn, true, "x1", "<b>", auditor), "description")
	refusedWith("deleting a built-in role", p.DeleteRole(builtIn, "operator", "viewer"), "built in")
	refusedWith("deleting a role that does not exist", p.DeleteRole(builtIn, "nope", ""), "no role called")
	if got := len(p.Roles()); got != 4 {
		t.Errorf("there are %d roles, want the three built in and the one made", got)
	}

	// Changing one: the record says what changed, and nothing when nothing did.
	must(p.SaveRole(builtIn, false, "auditor", "reads what happened", map[string]string{areaDevices: levelWrite, areaJobs: levelRead, areaLogs: levelRead}))
	if got, want := said(), "Changed the role auditor: devices from read to read and write; activity from read to no access; logs from no access to read"; got != want {
		t.Errorf("the record says %q, want %q", got, want)
	}
	must(p.SaveRole(builtIn, false, "auditor", "reads what happened", map[string]string{areaDevices: levelWrite, areaJobs: levelRead, areaLogs: levelRead}))
	if got := said(); !strings.HasPrefix(got, "Changed the role auditor: devices from read") {
		t.Errorf("a change that changed nothing is in the record: %q", got)
	}
	must(p.SaveRole(builtIn, false, "auditor", "for the auditors", map[string]string{areaDevices: levelWrite, areaJobs: levelRead, areaLogs: levelRead}))
	if got, want := said(), "Changed the role auditor: its description"; got != want {
		t.Errorf("the record says %q, want %q", got, want)
	}

	// Accounts, and who may give what.
	must(p.AddAccount(builtIn, "ada", "admin", "a-long-enough-password", ""))
	must(p.AddAccount(builtIn, "olly", "operator", "a-long-enough-password", ""))
	must(p.AddAccount(builtIn, "aud", "auditor", "a-long-enough-password", ""))
	refusedWith("an account with a role that does not exist", p.AddAccount(builtIn, "zed", "nope", "a-long-enough-password", ""), "no role called")
	// A role that manages accounts and little else: its holder gives no more than it has.
	must(p.SaveRole("ada", true, "doorman", "", map[string]string{areaAccounts: levelWrite, areaDevices: levelRead}))
	must(p.AddAccount("ada", "dora", "doorman", "a-long-enough-password", ""))
	refusedWith("giving a role that holds more than one's own", p.AddAccount("dora", "eve", "operator", "a-long-enough-password", ""), "holds more than your own")
	refusedWith("giving it to an account that exists", p.ChangeAccount("dora", "aud", "role", "admin"), "holds more than your own")
	refusedWith("making a role that holds more", p.SaveRole("dora", true, "more", "", map[string]string{areaDevices: levelWrite}), "more than your own role holds")
	refusedWith("making a role with an area one does not have", p.SaveRole("dora", true, "more", "", map[string]string{areaSettings: levelRead}), "more than your own role holds")
	refusedWith("changing a role that holds more", p.SaveRole("dora", false, "auditor", "", map[string]string{areaDevices: levelRead}), "holds more than your own")
	refusedWith("deleting a role that holds more", p.DeleteRole("dora", "auditor", "viewer"), "holds more than your own")
	refusedWith("setting the password of an account that holds more", p.ChangeAccount("dora", "ada", "password", "another-long-password"), "holds more than your own")
	refusedWith("setting its email address", p.ChangeAccount("dora", "ada", "email", "dora@example.org"), "holds more than your own")
	refusedWith("turning it off", p.ChangeAccount("dora", "olly", "disable", ""), "holds more than your own")
	refusedWith("deleting it", p.ChangeAccount("dora", "ada", "delete", ""), "holds more than your own")
	refusedWith("changing one's own role", p.SaveRole("dora", false, "doorman", "", map[string]string{areaAccounts: levelWrite}), "the account you are signed in with")
	refusedWith("deleting one's own role", p.DeleteRole("dora", "doorman", "viewer"), "holds more than your own")
	// What it has, it gives.
	must(p.SaveRole("dora", true, "looker", "", map[string]string{areaDevices: levelRead}))
	must(p.AddAccount("dora", "lou", "looker", "a-long-enough-password", ""))
	must(p.ChangeAccount("dora", "lou", "password", "another-long-password"))
	must(p.ChangeAccount("dora", "lou", "role", "doorman"))
	must(p.ChangeAccount("dora", "lou", "role", "looker"))

	// Deleting a role that accounts hold says where they go, in the same step.
	refusedWith("deleting a role in use without saying", p.DeleteRole("ada", "looker", ""), "say which role")
	refusedWith("moving them to the role being deleted", p.DeleteRole("ada", "looker", "looker"), "no other role called")
	refusedWith("moving them to a role that does not exist", p.DeleteRole("ada", "looker", "nope"), "no other role called")
	refusedWith("moving them to a role that holds more than one's own", p.DeleteRole("dora", "looker", "operator"), "holds more than your own")
	refusedWith("moving them to a role that holds more than one's own, however little", p.DeleteRole("dora", "looker", "viewer"), "holds more than your own")
	must(p.DeleteRole("dora", "looker", "doorman"))
	if got, want := said(), "Deleted the role looker, and gave the role doorman to lou"; got != want {
		t.Errorf("the record says %q, want %q", got, want)
	}
	p.mu.Lock()
	lou, left := p.accounts["lou"].Role, p.roles["looker"]
	p.mu.Unlock()
	if lou != "doorman" || left != nil {
		t.Errorf("after deleting its role an account has the role %q, and the role is %v", lou, left)
	}
	must(p.SaveRole("ada", true, "spare", "", map[string]string{areaDevices: levelRead}))
	must(p.DeleteRole("ada", "spare", ""))
	if got, want := said(), "Deleted the role spare"; got != want {
		t.Errorf("the record says %q, want %q", got, want)
	}

	// Somebody must be left who can manage accounts and roles. ada and dora
	// can: take dora's away through her role, and ada is the last.
	must(p.SaveRole("ada", false, "doorman", "", map[string]string{areaDevices: levelRead}))
	refusedWith("giving the last one who can a lesser role", p.ChangeAccount("dora", "ada", "role", "viewer"), "holds more than your own")
	refusedWith("giving the last one who can a lesser role, by the token", p.ChangeAccount(builtIn, "ada", "role", "operator"), "no account that can manage")
	refusedWith("turning the last one off", p.ChangeAccount(builtIn, "ada", "disable", ""), "no account that can manage")
	refusedWith("deleting the last one", p.ChangeAccount(builtIn, "ada", "delete", ""), "no account that can manage")
	// With a second, the first may go; and a role's change may not undo both.
	must(p.SaveRole(builtIn, true, "keeper", "", map[string]string{areaAccounts: levelWrite}))
	must(p.AddAccount(builtIn, "kay", "keeper", "a-long-enough-password", ""))
	must(p.ChangeAccount(builtIn, "ada", "role", "operator"))
	refusedWith("changing the role of the last who can", p.SaveRole(builtIn, false, "keeper", "", map[string]string{areaAccounts: levelRead}), "no account that can manage")
	refusedWith("deleting it, and moving them to less", p.DeleteRole(builtIn, "keeper", "viewer"), "no account that can manage")
	must(p.ChangeAccount(builtIn, "ada", "role", "admin"))
	must(p.DeleteRole(builtIn, "keeper", "viewer"))

	// A role is kept: the portal started again has it, and the accounts with it.
	again, err := OpenPortal(dir)
	if err != nil {
		t.Fatal(err)
	}
	again.mu.Lock()
	kept, gone, dora := again.roleLocked("auditor"), again.roleLocked("keeper"), again.holderLocked("dora")
	again.mu.Unlock()
	if kept.Words() != "devices: read and write; jobs: read; logs: read" || kept.About != "for the auditors" || kept.BuiltIn || gone.Name != "" {
		t.Errorf("started again, the role is %+v and the deleted one %+v", kept, gone)
	}
	if dora.Words() != "devices: read" {
		t.Errorf("started again, dora has %q", dora.Words())
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "roles", "viewer.json")); b != nil {
		t.Error("a built-in role was written to the store")
	}
}

// A change to a role is in force at each person's next request, and their
// keys narrow with it at once.
func TestARoleChangeTakesEffectAtOnce(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	if err := s.p.SaveRole(builtIn, true, "helper", "", map[string]string{areaDevices: levelWrite, areaInstall: levelWrite, areaJobs: levelRead, areaKeys: levelWrite}); err != nil {
		t.Fatal(err)
	}
	v := s.account("hal", "helper")
	key, err := s.p.NewAPIKey("hal", "script", "", KeyScope{Grants: map[string]string{areaDevices: levelWrite, areaInstall: levelWrite, areaJobs: levelRead}, Devices: devicesAll})
	if err != nil {
		t.Fatal(err)
	}
	api := func(method, path string) (int, string) {
		req, _ := http.NewRequest(method, s.srv.URL+"/api/v2"+path, strings.NewReader(`{"updates":"security"}`))
		req.Header.Set("Authorization", "Bearer "+key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, strings.TrimSpace(string(b))
	}
	state := func() string {
		a, _ := v.get("/devices/" + s.device)
		b, _ := v.post("/devices/"+s.device+"/act", url.Values{"do": {"security"}})
		c, _ := v.get("/jobs")
		d, _ := api("GET", "/devices")
		e, _ := api("POST", "/devices/"+s.device+"/install")
		f, _ := api("GET", "/jobs")
		return strings.Join([]string{strconv.Itoa(a), strconv.Itoa(b), strconv.Itoa(c), strconv.Itoa(d), strconv.Itoa(e), strconv.Itoa(f)}, " ")
	}
	if got := state(); got != "200 303 200 200 201 200" {
		t.Errorf("with its role whole: %s", got)
	}
	// The role loses installing and jobs: the same session and the same key, at the next request.
	if err := s.p.SaveRole(builtIn, false, "helper", "", map[string]string{areaDevices: levelRead, areaKeys: levelWrite}); err != nil {
		t.Fatal(err)
	}
	if got := state(); got != "200 403 403 200 403 403" {
		t.Errorf("after its role lost installing and jobs: %s", got)
	}
	if _, body := api("POST", "/devices/"+s.device+"/install"); body != `{"error":"this key's account has the role helper, which does not have the permission install at the level write"}` {
		t.Errorf("the key is told: %s", body)
	}
	if _, body := v.post("/devices/"+s.device+"/act", url.Values{"do": {"security"}}); !strings.HasPrefix(body, `Your role is helper, which does not have the permission "Installing updates" at the level write.`) {
		t.Errorf("the person is told: %s", body)
	}
	// The role loses API keys: the key stops, and says why.
	if err := s.p.SaveRole(builtIn, false, "helper", "", map[string]string{areaDevices: levelRead}); err != nil {
		t.Fatal(err)
	}
	if status, body := api("GET", "/devices"); status != 403 || body != `{"error":"this key's account has the role helper, which may not have API keys"}` {
		t.Errorf("a key of a role that may not have keys: %d %s", status, body)
	}
	if _, err := s.p.NewAPIKey("hal", "another", "", KeyScope{Grants: map[string]string{areaDevices: levelRead}, Devices: devicesAll}); err == nil {
		t.Error("a person whose role may not have API keys made one")
	}
	// Given back, all of it works again; and a key is never made with more than the role.
	if err := s.p.SaveRole(builtIn, false, "helper", "", map[string]string{areaDevices: levelWrite, areaInstall: levelWrite, areaJobs: levelRead, areaKeys: levelWrite}); err != nil {
		t.Fatal(err)
	}
	if got := state(); got != "200 303 200 200 201 200" {
		t.Errorf("with its role whole again: %s", got)
	}
	if _, err := s.p.NewAPIKey("hal", "too much", "", KeyScope{Grants: map[string]string{areaRestart: levelWrite}, Devices: devicesAll}); err == nil {
		t.Error("a key was made with a permission its owner's role does not have")
	}
	// A job that does more than the role has is not made on the pages either.
	if status, body := v.post("/devices/"+s.device+"/act", url.Values{"do": {"reboot"}}); !refused(status, body) {
		t.Errorf("a person without restarting restarts a device: %d %s", status, text.Clip(body, 100))
	}
	if status, body := v.post("/devices/"+s.device+"/act", url.Values{"do": {"script"}, "script": {s.script}}); !refused(status, body) {
		t.Errorf("a person without scripts runs one: %d %s", status, text.Clip(body, 100))
	}
	if err := s.p.SaveRole(builtIn, true, "planner", "", map[string]string{areaJobs: levelWrite, areaDevices: levelRead}); err != nil {
		t.Fatal(err)
	}
	pl := s.account("pat", "planner")
	job := func(more url.Values) int {
		form := url.Values{"title": {"x"}, "device": {s.device}, "mode": {"none"}, "when": {"now"}, "reboot": {"never"}}
		for k, vs := range more {
			form[k] = vs
		}
		status, _ := pl.post("/jobs", form)
		return status
	}
	if got := []int{job(nil), job(url.Values{"mode": {"all"}}), job(url.Values{"reboot": {"always"}}), job(url.Values{"pre_script": {s.script}}), job(url.Values{"pre_refresh": {"1"}})}; !equalInts(got, []int{303, 403, 403, 403, 403}) {
		t.Errorf("a person with jobs alone makes a job that does nothing, installs, restarts, runs a script, checks: %v", got)
	}
	// Setting a job going that does more than the role has, and what does not set it going.
	nightly := &Job{Title: "Installs", Devices: []string{s.device}, When: "recurring", Cron: "0 3 * * *", Reboot: "never", Enabled: true, Select: model.Selection{Mode: "all"}}
	if err := s.p.SaveJob(builtIn, nightly); err != nil {
		t.Fatal(err)
	}
	var got []int
	for _, action := range []string{"run", "clone", "disable", "enable", "delete"} {
		status, _ := pl.post("/jobs/"+nightly.ID+"/"+action, nil)
		got = append(got, status)
	}
	if !equalInts(got, []int{403, 403, 303, 403, 303}) {
		t.Errorf("a person with jobs alone runs, copies, disables, enables and deletes a job that installs: %v", got)
	}
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// The Roles page: made, changed and deleted through its forms, by somebody
// who may, with only what they hold on offer.
func TestTheRolesPage(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	admin := s.account("ada", "admin")
	if status, body := admin.post("/roles", url.Values{"name": {"auditor"}, "about": {"reads"}, "p_devices": {"read"}, "p_activity": {"read"}, "p_install": {"none"}}); status != http.StatusSeeOther {
		t.Fatalf("making a role: %d %s", status, text.Clip(body, 200))
	}
	_, page := admin.get("/roles")
	for _, want := range []string{`auditor<br><span class="meta">reads</span>`, `<summary>devices: read; activity: read</summary>`, `Built-in roles cannot be changed or deleted.`, `href="/roles?edit=auditor"`, `action="/roles/auditor/delete"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the Roles page lacks %s", want)
		}
	}
	for _, not := range []string{`href="/roles?edit=viewer"`, `action="/roles/admin/delete"`, `action="/roles/operator/delete"`} {
		if strings.Contains(page, not) {
			t.Errorf("the Roles page offers %s", not)
		}
	}
	if n := strings.Count(page, `data-permission=`); n != 4*len(areas) {
		t.Errorf("the Roles page lists %d permissions, want every one for each of four roles", n)
	}
	if n := strings.Count(page, `<select id="p_`); n != len(areas) {
		t.Errorf("an admin is offered %d permissions to give, want all %d", n, len(areas))
	}
	_, edit := admin.get("/roles?edit=auditor")
	if !strings.Contains(edit, `name="was" value="auditor"`) || !strings.Contains(edit, `<option value="read" selected>read</option>`) || strings.Count(edit, " selected>") != 2 {
		t.Errorf("the form to change a role does not show what it has")
	}
	if status, _ := admin.post("/roles", url.Values{"was": {"auditor"}, "about": {"reads"}, "p_devices": {"write"}, "p_accounts": {"write"}}); status != http.StatusSeeOther {
		t.Errorf("changing a role: %d", status)
	}
	for _, bad := range []url.Values{
		{"name": {"viewer"}, "p_devices": {"read"}},
		{"was": {"admin"}, "p_devices": {"read"}},
		{"name": {"x1"}, "p_nonsense": {"read"}},
		{"name": {"x1"}, "p_devices": {"read", "write"}},
		{"name": {"x1"}, "p_logs": {"write"}},
	} {
		if status, _ := admin.post("/roles", bad); status != http.StatusBadRequest {
			t.Errorf("a role sent as %v: %d", bad, status)
		}
	}
	// Somebody with the changed role: manages accounts, and is offered only what they hold.
	aud := s.account("aud", "auditor")
	_, page = aud.get("/roles")
	if n := strings.Count(page, `<select id="p_`); n != 2 || !strings.Contains(page, `id="p_devices"`) || !strings.Contains(page, `id="p_accounts"`) || strings.Contains(page, `href="/roles?edit=auditor"`) == false {
		t.Errorf("a person with two permissions is offered %d to give", n)
	}
	if status, _ := aud.post("/roles", url.Values{"name": {"more"}, "p_devices": {"write"}, "p_install": {"write"}}); status != http.StatusBadRequest {
		t.Errorf("a person makes a role with more than they hold: %d", status)
	}
	if status, _ := aud.post("/accounts", url.Values{"name": {"zed"}, "role": {"operator"}, "password": {"a-long-enough-password"}}); status != http.StatusBadRequest {
		t.Errorf("a person makes an account with a role that holds more than theirs: %d", status)
	}
	_, accounts := aud.get("/accounts")
	if strings.Contains(accounts, `action="/accounts/ada/`) || !strings.Contains(accounts, "its role has more than yours") || strings.Contains(accounts, `<option>operator</option>`) || strings.Contains(accounts, `<option selected>operator</option>`) {
		t.Error("the Accounts page offers a person a change to an account that holds more, or a role that does")
	}
	// Deleting one in use asks where its accounts go, in the same request.
	if status, body := admin.post("/roles/auditor/delete", nil); status != http.StatusBadRequest || !strings.Contains(body, "say which role") {
		t.Errorf("deleting a role in use without saying where its accounts go: %d", status)
	}
	if status, _ := admin.post("/roles/auditor/delete", url.Values{"move_to": {"viewer"}}); status != http.StatusSeeOther {
		t.Errorf("deleting a role in use: %d", status)
	}
	if status, body := aud.get("/roles"); !refused(status, body) {
		t.Errorf("after their role was deleted and they were made a viewer, a person opens Roles: %d", status)
	}
	if status, _ := aud.get("/"); status != http.StatusOK {
		t.Errorf("and the devices: %d", status)
	}
}

// The logo leads to the dashboard for whoever may see it, and to the devices
// for whoever may not.
func TestTheLogoLeadsToTheDashboard(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	if err := s.p.SaveRole(builtIn, true, "plain", "", map[string]string{areaDevices: levelRead}); err != nil {
		t.Fatal(err)
	}
	_, with := s.account("vera", "viewer").get("/")
	if !strings.Contains(with, `<a class="brand" href="/dashboard" aria-label="patchbreech, the dashboard">`) {
		t.Error("for a viewer the logo does not lead to the dashboard")
	}
	_, without := s.account("pat", "plain").get("/")
	if !strings.Contains(without, `<a class="brand" href="/" aria-label="patchbreech, all devices">`) || strings.Contains(without, `href="/dashboard"`) {
		t.Error("for somebody without the dashboard the logo does not lead to the devices")
	}
}
