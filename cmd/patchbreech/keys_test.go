// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestKeyRefuses(t *testing.T) {
	now := time.Date(2026, 10, 7, 12, 0, 0, 0, time.Local)
	web := &Device{ID: "a", Name: "web-01", Tags: []string{"linux", "web"}}
	db := &Device{ID: "b", Name: "db-01", Tags: []string{"linux", "db"}}
	old := APIKey{Label: "old"}
	reads := APIKey{Label: "reads", Scoped: true}
	installs := APIKey{Label: "installs", Scoped: true, May: []string{needInstall}}
	webOnly := APIKey{Label: "web", Scoped: true, May: []string{needCheck}, Tags: []string{"web", "gone"}}
	ended := APIKey{Label: "ended", Scoped: true, May: []string{needInstall}, Until: "2026-10-06"}
	today := APIKey{Label: "today", Scoped: true, Until: "2026-10-07"}
	for _, c := range []struct {
		name   string
		key    APIKey
		role   string
		need   string
		d      *Device
		want   string // "" for allowed
		hidden bool
	}{
		{"a key from before scopes does all an operator may", old, "operator", needInstall, db, "", false},
		{"and restarts", old, "admin", needRestart, nil, "", false},
		{"but only reads for a viewer", old, "viewer", needJobs, nil, "this key's account has the role viewer, and this needs the role operator", false},
		{"a viewer's key reads", old, "viewer", needRead, web, "", false},
		{"a key made to read reads", reads, "admin", needRead, db, "", false},
		{"and does nothing else", reads, "admin", needCheck, nil, "this key may not check devices for updates", false},
		{"not installing", reads, "admin", needInstall, nil, "this key may not install updates", false},
		{"not restarting", reads, "admin", needRestart, nil, "this key may not restart devices", false},
		{"not jobs", reads, "admin", needJobs, nil, "this key may not make, change and run jobs and policies", false},
		{"a key made to install installs", installs, "operator", needInstall, web, "", false},
		{"and does not restart", installs, "operator", needRestart, web, "this key may not restart devices", false},
		{"its owner made a viewer, it only reads", installs, "viewer", needInstall, web, "this key's account has the role viewer, and this needs the role operator", false},
		{"and still reads", installs, "viewer", needRead, web, "", false},
		{"a key for some tags sees a device with one", webOnly, "operator", needRead, web, "", false},
		{"and acts on it", webOnly, "operator", needCheck, web, "", false},
		{"another device does not exist for it", webOnly, "operator", needRead, db, "there is nothing with that ID", true},
		{"nor to act on", webOnly, "operator", needCheck, db, "there is nothing with that ID", true},
		{"what it may not do is said before any device is looked at", webOnly, "operator", needInstall, db, "this key may not install updates", false},
		{"a key that has ended does nothing", ended, "admin", needInstall, web, "this key ended on 2026-10-06", false},
		{"not even reading", ended, "admin", needRead, nil, "this key ended on 2026-10-06", false},
		{"a key works on its last day", today, "admin", needRead, nil, "", false},
		{"what is not a known need is refused", old, "admin", "everything", nil, "this part of the API does not say what it needs, so no key may use it", false},
		{"so is no need at all", old, "admin", "", nil, "this part of the API does not say what it needs, so no key may use it", false},
		{"an account with no role reads nothing", old, "", needRead, nil, "this key's account has no role", false},
	} {
		no := apiGrant{Owner: "alex", Role: c.role, Key: c.key}.refuses(c.need, c.d, now)
		got, hidden := "", false
		if no != nil {
			got, hidden = no.why, no.hidden
		}
		if got != c.want || hidden != c.hidden {
			t.Errorf("%s: got %q (hidden %v), want %q (hidden %v)", c.name, got, hidden, c.want, c.hidden)
		}
	}
	if no := (apiGrant{Role: "admin", Key: today}).refuses(needRead, nil, now.Add(24*time.Hour)); no == nil || no.why != "this key ended on 2026-10-07" {
		t.Errorf("the day after its last day: got %v", no)
	}
}

func TestKeyAndJobs(t *testing.T) {
	now := time.Now()
	devices := []Device{
		{ID: "a", Name: "web-01", Tags: []string{"linux", "web"}},
		{ID: "b", Name: "db-01", Tags: []string{"linux", "db"}},
	}
	g := func(may []string, tags ...string) apiGrant {
		return apiGrant{Owner: "alex", Role: "operator", Key: APIKey{Scoped: true, May: may, Tags: tags}}
	}
	install := &Job{Devices: []string{"a"}, Select: Selection{Mode: "security"}, Reboot: "never", Pre: []Action{{Kind: "refresh"}}}
	restarts := &Job{Devices: []string{"a"}, Select: Selection{Mode: "all"}, Reboot: "if-required"}
	check := &Job{Devices: []string{"a"}, Select: Selection{Mode: "none"}, Reboot: "never", Pre: []Action{{Kind: "refresh"}}}
	linux := &Job{Tags: []string{"linux"}, Select: Selection{Mode: "none"}, Reboot: "never"}
	for _, c := range []struct {
		name string
		g    apiGrant
		j    *Job
		want string
	}{
		{"jobs alone does not install", g([]string{needJobs}), install, "this key may not install updates"},
		{"jobs and install does", g([]string{needJobs, needInstall}), install, ""},
		{"but a restart is its own thing", g([]string{needJobs, needInstall}), restarts, "this key may not restart devices"},
		{"an install that refreshes first is an install", g([]string{needInstall}), install, ""},
		{"a job that only refreshes is a check", g([]string{needJobs}), check, "this key may not check devices for updates"},
		{"a job with a script step needs scripts", g([]string{needJobs, needInstall, needRestart, needCheck}), &Job{Devices: []string{"a"}, Reboot: "never", Pre: []Action{{Kind: "script", Script: "s1"}}}, "this key may not run saved scripts on devices"},
		{"and runs with it", g([]string{needJobs, needScripts}), &Job{Devices: []string{"a"}, Reboot: "never", Post: []Action{{Kind: "script", Script: "s1"}}}, ""},
		{"a restart that is a step is a restart", g([]string{needJobs}), &Job{Devices: []string{"a"}, Reboot: "never", Post: []Action{{Kind: "reboot"}}}, "this key may not restart devices"},
		{"a step of an unknown kind needs everything", g([]string{needJobs, needCheck}), &Job{Devices: []string{"a"}, Reboot: "never", Pre: []Action{{Kind: "something-new"}}}, "this key may not install updates"},
		{"a job within the key's devices", g(nil, "web"), &Job{Devices: []string{"a"}, Reboot: "never"}, ""},
		{"a job on a tag that reaches another device", g(nil, "web"), linux, "this key is for devices tagged web only, and this job would reach others"},
		{"a key for every device may reach them all", g(nil), linux, ""},
	} {
		got := ""
		if no := c.g.refusesJob(c.j, devices, now); no != nil {
			got = no.why
		}
		if got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
	// A job held within some tags never touches a device without one,
	// whatever else it says.
	held := &Job{Tags: []string{"linux"}, Devices: []string{"b"}, Within: []string{"web"}}
	if got := held.targets(devices); len(got) != 1 || got[0].ID != "a" {
		t.Errorf("a job held within web touches %v", got)
	}
	web := g(nil, "web")
	if !web.seesJob(held, devices, now) {
		t.Error("a key does not see a job held to its own devices")
	}
	if web.seesJob(linux, devices, now) {
		t.Error("a key for web sees a job that reaches db-01")
	}
	if web.seesJob(&Job{Tags: []string{"nothing-has-this"}}, devices, now) {
		t.Error("a key for some devices sees a job that touches none and is held to nothing")
	}
	if !g(nil).seesJob(linux, devices, now) {
		t.Error("a key for every device does not see a job")
	}
}

func TestCheckScope(t *testing.T) {
	now := time.Date(2026, 10, 7, 12, 0, 0, 0, time.Local)
	tags := map[string]*Tag{"web": {Name: "web"}, "db": {Name: "db"}}
	for _, c := range []struct {
		name  string
		scope KeyScope
		role  string
		ok    bool
	}{
		{"read only, everywhere, no end", KeyScope{}, "viewer", true},
		{"a viewer's key cannot be made to do", KeyScope{May: []string{needCheck}}, "viewer", false},
		{"an operator's can", KeyScope{May: []string{needCheck, needJobs}}, "operator", true},
		{"an action that does not exist", KeyScope{May: []string{"delete"}}, "admin", false},
		{"reading is not an action to choose", KeyScope{May: []string{needRead}}, "admin", false},
		{"a tag that does not exist", KeyScope{Tags: []string{"web", "nope"}}, "admin", false},
		{"tags that do", KeyScope{Tags: []string{"web", "db", "web"}}, "admin", true},
		{"a last day in the past", KeyScope{Until: "2026-10-06"}, "admin", false},
		{"today", KeyScope{Until: "2026-10-07"}, "admin", true},
		{"what is not a date", KeyScope{Until: "tomorrow"}, "admin", false},
	} {
		out, err := checkScope(c.scope, c.role, tags, now)
		if (err == nil) != c.ok {
			t.Errorf("%s: got %v", c.name, err)
		}
		if c.name == "tags that do" && strings.Join(out.Tags, ",") != "db,web" {
			t.Errorf("%s: kept %v", c.name, out.Tags)
		}
	}
}

func TestKeysMadeBeforeScopesStillWork(t *testing.T) {
	p, err := OpenPortal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := p.AddAccount("administrator", "alex", "operator", "a-long-password-1", ""); err != nil {
		t.Fatal(err)
	}
	key, err := p.NewAPIKey("alex", "scoped", KeyScope{May: []string{needInstall}, Until: time.Now().Format("2006-01-02")})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(key, "pb_") {
		t.Fatalf("not a key: %q", key)
	}
	p.mu.Lock()
	k := p.accounts["alex"].Keys[0]
	// As a key was kept before this: no scope at all.
	p.accounts["alex"].Keys = append(p.accounts["alex"].Keys, APIKey{ID: "000000000000", Hash: hashOf("x"), Label: "old"})
	old := p.accounts["alex"].Keys[1]
	var said string
	for _, e := range p.events {
		if strings.Contains(e.What, "Made an API key") {
			said = e.What
		}
	}
	p.mu.Unlock()
	if !k.Scoped || len(k.May) != 1 || k.Ended() {
		t.Errorf("the new key was kept as %+v", k)
	}
	if want := `Made an API key for "scoped": it may read; install updates, on every device, until ` + k.Until; said != want {
		t.Errorf("the record says %q, want %q", said, want)
	}
	if old.MayWords() != "everything you may do" || old.WhereWords() != "every device" || old.UntilWords() != "no end" {
		t.Errorf("an old key is described as %q, %q, %q", old.MayWords(), old.WhereWords(), old.UntilWords())
	}
	if _, err := p.NewAPIKey("alex", "bad", KeyScope{Tags: []string{"no-such-tag"}}); err == nil {
		t.Error("a key for a tag that does not exist was made")
	}
}

// Every endpoint of the API must say what it needs, and must read the
// portal only as its key may see it. This reads the source, so that an
// endpoint added without either fails here and not in front of somebody.
func TestEveryEndpointSaysWhatItNeeds(t *testing.T) {
	needs := map[string]bool{"needRead": true, "needCheck": true, "needInstall": true, "needRestart": true, "needScripts": true, "needJobs": true}
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	endpoints := 0
	for _, pkg := range pkgs {
		for name, file := range pkg.Files {
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			ast.Inspect(file, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.CallExpr:
					lit := ""
					if len(x.Args) > 0 {
						if b, ok := x.Args[0].(*ast.BasicLit); ok && b.Kind == token.STRING {
							lit, _ = strconv.Unquote(b.Value)
						}
					}
					if !strings.Contains(lit, "/api/v2") {
						return true
					}
					where := fset.Position(x.Pos()).String()
					switch fn := x.Fun.(type) {
					case *ast.Ident:
						if fn.Name != "handle" {
							return true
						}
						endpoints++
						id, ok := x.Args[1].(*ast.Ident)
						if len(x.Args) != 3 || !ok || !needs[id.Name] {
							t.Errorf("%s: the endpoint %q does not say what it needs with one of the need constants", where, lit)
						}
					case *ast.SelectorExpr:
						// Registered past handle, where nothing is decided: only
						// the answer for what does not exist may be.
						if (fn.Sel.Name == "HandleFunc" || fn.Sel.Name == "Handle") && lit != "/api/v2/" {
							t.Errorf("%s: %q is served without saying what it needs: register it with handle", where, lit)
						}
					}
				case *ast.SelectorExpr:
					// The endpoints live in portal_api.go, below the keys.
					if name != "portal_api.go" {
						return true
					}
					if id, ok := x.X.(*ast.Ident); ok && id.Name == "p" {
						switch x.Sel.Name {
						case "Devices", "snapshot", "softwareOf", "JobAction", "JobActionIf", "devices", "jobs", "tasks", "tags", "events":
							if fset.Position(x.Pos()).Line > apiEndpointsFrom(t, fset, file) {
								t.Errorf("%s: an endpoint reads p.%s itself: read through its apiView, which shows a key its own devices only", fset.Position(x.Pos()), x.Sel.Name)
							}
						}
					}
				}
				return true
			})
		}
	}
	if endpoints < 15 {
		t.Errorf("found %d endpoints: this test no longer reads the API's source", endpoints)
	}
}

// apiEndpointsFrom is the line webAPI starts on.
func apiEndpointsFrom(t *testing.T, fset *token.FileSet, file *ast.File) int {
	for _, d := range file.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Name.Name == "webAPI" {
			return fset.Position(fn.Pos()).Line
		}
	}
	t.Fatal("portal_api.go has no webAPI")
	return 0
}
