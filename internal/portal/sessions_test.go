// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// unused makes every session look as if nobody had used it for a while.
func (s *site) unused(d time.Duration) {
	s.p.mu.Lock()
	defer s.p.done()
	for _, one := range s.p.sessions {
		one.seen = one.seen.Add(-d)
	}
}

func (s *site) set(key, value string) {
	s.t.Helper()
	if bad, err := s.p.ChangeSettings(builtIn, map[string]string{key: value}); err != nil || len(bad) != 0 {
		s.t.Fatal(bad, err)
	}
}

// A browser nobody used for longer than the setting has to sign in again;
// one that was used has not, and without the setting time alone ends none.
func TestABrowserNobodyUsesIsSignedOut(t *testing.T) {
	s := newSite(t)
	ann := s.account("ann", "viewer")
	s.unused(5 * time.Hour)
	if code, _ := ann.get("/account"); code != 200 {
		t.Fatalf("with no setting, a browser unused for five hours: %d", code)
	}
	s.set("idle_minutes", "30")
	for range 3 {
		s.unused(20 * time.Minute)
		if code, _ := ann.get("/account"); code != 200 {
			t.Fatalf("a browser used every twenty minutes: %d", code)
		}
	}
	s.unused(31 * time.Minute)
	if n := s.p.sessionsOf("ann"); n != 0 {
		t.Errorf("a browser that is signed out is still counted: %d", n)
	}
	if code, _ := ann.get("/account"); code != http.StatusSeeOther {
		t.Errorf("a browser unused for longer than the setting: %d", code)
	}
}

// A job's page that renews itself is no use of the browser. A person who
// opens that page is, and so is every other page.
func TestAPageThatRenewsItselfIsNoUse(t *testing.T) {
	s := newSite(t)
	ann := s.account("ann", "operator")
	s.set("idle_minutes", "30")
	open := func(path, user string) int {
		req, _ := http.NewRequest("GET", s.srv.URL+path, nil)
		req.Header.Set("Sec-Fetch-Mode", "navigate")
		if user != "" {
			req.Header.Set("Sec-Fetch-User", user)
		}
		resp, err := ann.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	job := "/jobs/" + s.job
	for _, path := range []string{job, "/account"} {
		user := "?1"
		if path == "/account" {
			user = "" // as a browser that never says whether a person asked
		}
		s.unused(20 * time.Minute)
		if code := open(path, user); code != 200 {
			t.Fatalf("%s: %d", path, code)
		}
	}
	s.unused(20 * time.Minute)
	if code := open(job, ""); code != 200 {
		t.Fatalf("the page renewing itself within the time: %d", code)
	}
	s.unused(20 * time.Minute)
	if code := open(job, ""); code != http.StatusSeeOther {
		t.Errorf("forty minutes in which only the page renewed itself: %d", code)
	}
}

// What decides who can sign in as a person is changed only by somebody who
// knows the password, and guessing at it there is held as at the sign-in.
func TestThePasswordIsAskedAgain(t *testing.T) {
	s := newSite(t)
	ann := s.account("ann", "viewer")
	const right = "ann-password-12345"
	for _, r := range []struct {
		path string
		form url.Values
	}{
		{"/account/profile", url.Values{"email": {"ann@example.com"}}},
		{"/account/second-factor/start", nil},
		{"/account/sessions", nil},
	} {
		for _, typed := range []string{"", "not-the-password"} {
			form := url.Values{"current": {typed}}
			for k, v := range r.form {
				form[k] = v
			}
			if code, page := ann.post(r.path, form); code != http.StatusForbidden || !strings.Contains(page, "that is not your current password") && !strings.Contains(page, "That is not your current password") {
				t.Errorf("%s with the password %q: %d", r.path, typed, code)
			}
		}
	}
	if a := s.p.accounts["ann"]; a.Email != "" || a.Key != "" {
		t.Errorf("something was changed without the password: %+v", a)
	}
	// The name one is shown by needs none, nor does an address left as it is.
	if code, _ := ann.post("/account/profile", url.Values{"display": {"Ann"}, "email": {""}}); code != http.StatusSeeOther {
		t.Errorf("a name to be shown by: %d", code)
	}
	if code, _ := ann.post("/account/profile", url.Values{"display": {"Ann"}, "email": {"Ann@Example.com"}, "current": {right}}); code != http.StatusSeeOther || s.p.accounts["ann"].Email != "ann@example.com" {
		t.Errorf("an address with the password: %d", code)
	}
	if code, _ := ann.post("/account/profile", url.Values{"display": {"Ann B."}, "email": {"ann@example.com"}}); code != http.StatusSeeOther {
		t.Errorf("an address left as it is: %d", code)
	}
	if code, page := ann.post("/account/second-factor/start", url.Values{"current": {right}}); code != 200 || !strings.Contains(page, `href="otpauth://totp/patchbreech:ann?secret=`) {
		t.Errorf("a second factor with the password: %d", code)
	}
	// Six were wrong; four more pause the account, for the right one too.
	for range 4 {
		ann.post("/account/sessions", url.Values{"current": {"another-guess"}})
	}
	if code, page := ann.post("/account/sessions", url.Values{"current": {right}}); code != http.StatusForbidden || !strings.Contains(page, "too many failed attempts") {
		t.Errorf("after ten wrong ones: %d", code)
	}
}

// A browser that signs in again does not leave its earlier session behind.
func TestSigningInAgainEndsTheEarlierSession(t *testing.T) {
	s := newSite(t)
	ann := s.account("ann", "viewer")
	if code, _ := ann.post("/login", url.Values{"name": {"ann"}, "token": {"ann-password-12345"}}); code != http.StatusSeeOther {
		t.Fatalf("signing in again: %d", code)
	}
	if n := s.p.sessionsOf("ann"); n != 1 {
		t.Errorf("one browser that signed in twice holds %d sessions", n)
	}
	// A sign-in that fails ends nothing.
	if code, _ := ann.post("/login", url.Values{"name": {"ann"}, "token": {"wrong"}}); code != http.StatusUnauthorized {
		t.Fatalf("a wrong password: %d", code)
	}
	if code, _ := ann.get("/account"); code != 200 {
		t.Errorf("a failed sign-in signed the browser out: %d", code)
	}
}

// A person sees each browser they are signed in on and signs out the ones
// they tick, never the one they are at and never somebody else's.
func TestAPersonSeesWhereTheyAreSignedIn(t *testing.T) {
	s := newSite(t)
	const right = "ann-password-12345"
	ann, bob := s.account("ann", "viewer"), s.account("bob", "viewer")
	phone := s.signIn(url.Values{"name": {"ann"}, "token": {right}})
	desk := s.signIn(url.Values{"name": {"ann"}, "token": {right}})
	in := func(v *visitor) bool {
		code, _ := v.get("/account")
		return code == 200
	}
	list := s.p.signIns("ann", nil)
	if len(list) != 3 {
		t.Fatalf("signed in three times: %+v", list)
	}
	for _, one := range list {
		if one.Opened.IsZero() || one.From != "127.0.0.1" || one.Browser != "another program" || one.Through != "" {
			t.Errorf("what is kept of a sign-in: %+v", one)
		}
	}
	if code, page := ann.get("/account"); code != 200 || strings.Count(page, `name="session"`) != 2 || strings.Count(page, "this one</span>") != 1 {
		t.Errorf("the page lists the others with a box each: %d, %d boxes", code, strings.Count(page, `name="session"`))
	}
	if code, page := ann.post("/account/sessions", url.Values{"current": {right}, "which": {"ticked"}}); code != http.StatusBadRequest || !strings.Contains(page, "Tick the browsers") || !in(phone) || !in(desk) {
		t.Errorf("nothing ticked signs nobody out: %d", code)
	}
	// The newest is the desk's. Bob's, ticked by ann, stays.
	bobs := s.p.signIns("bob", nil)
	if code, _ := ann.post("/account/sessions", url.Values{"current": {right}, "which": {"ticked"}, "session": {list[0].ID, bobs[0].ID}}); code != http.StatusSeeOther {
		t.Fatalf("one ticked: %d", code)
	}
	if in(desk) || !in(phone) || !in(ann) || !in(bob) {
		t.Errorf("after one was ticked: desk %v, phone %v, ann %v, bob %v", in(desk), in(phone), in(ann), in(bob))
	}
	if code, _ := ann.post("/account/sessions", url.Values{"current": {right}, "which": {"all"}}); code != http.StatusSeeOther || in(phone) || !in(ann) {
		t.Errorf("all but this one: %d", code)
	}
}

func TestABrowserIsNamed(t *testing.T) {
	for agent, want := range map[string]string{
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36 Edg/143.0.0.0": "Edge on Windows",
		"Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36":                         "Chrome on Linux",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 19_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/19.0 Safari/604.1":     "Safari on an iPhone",
		"Mozilla/5.0 (Linux; Android 16; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Mobile Safari/537.36":               "Chrome on Android",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:145.0) Gecko/20100101 Firefox/145.0":                                          "Firefox on macOS",
		"curl/8.5.0": "another program", "": "another program", "<b>Firefox/1</b>": "Firefox",
	} {
		if got := browserOf(agent); got != want {
			t.Errorf("%q is called %q, want %q", agent, got, want)
		}
	}
}

// Where a second factor is required, an account without one that signed in
// with its password opens the page that sets one up and no other, and every
// page once it has one. Keys, a provider's sign-ins and the token go on.
func TestASecondFactorIsRequired(t *testing.T) {
	s := newSite(t)
	const right = "ann-password-12345"
	ann := s.account("ann", "operator")
	ask := s.asker(s.key("ann", KeyScope{Grants: map[string]string{areaDevices: levelRead}, Devices: devicesAll}))
	bob := s.account("bob", "viewer")
	s.set("second_factor", factorRequired)
	for _, path := range []string{"/", "/account", "/dashboard"} {
		if code, _ := ann.get(path); code != http.StatusSeeOther {
			t.Errorf("%s before the second factor: %d", path, code)
		}
	}
	if code, _ := ann.post("/account/theme", url.Values{"theme": {"light"}}); code != http.StatusSeeOther || s.p.accounts["ann"].Theme == "light" {
		t.Errorf("a form before the second factor: %d", code)
	}
	if code, page := ann.get("/account/second-factor"); code != 200 || !strings.Contains(page, `id="required"`) {
		t.Errorf("the page that sets one up: %d", code)
	}
	if code, body := ask("GET", "/api/v2/devices", "", nil); code != 200 {
		t.Errorf("a key of the account: %d %s", code, body)
	}
	if code, _ := s.signIn(url.Values{"token": {s.adminToken}}).get("/"); code != 200 {
		t.Errorf("the administrator token: %d", code)
	}
	if code, _ := ann.post("/account/second-factor/start", url.Values{"current": {right}}); code != 200 {
		t.Fatalf("starting: %d", code)
	}
	key, err := keyText.DecodeString(s.p.accounts["ann"].Key)
	if err != nil {
		t.Fatal(err)
	}
	if code, _ := ann.post("/account/second-factor/confirm", url.Values{"code": {codeAt(key, uint64(time.Now().Unix()/30))}}); code != http.StatusSeeOther {
		t.Fatalf("confirming: %d", code)
	}
	if code, _ := ann.get("/"); code != 200 {
		t.Errorf("a page with the second factor on: %d", code)
	}
	// Somebody a sign-in provider vouched for is asked for factors there.
	s.p.mu.Lock()
	for _, one := range s.p.sessions {
		if one.User == "bob" {
			one.Through = "Okta"
		}
	}
	s.p.done()
	if code, _ := bob.get("/account"); code != 200 {
		t.Errorf("signed in through a provider: %d", code)
	}
}

// An administrator signs one person out, or everybody; somebody whose role
// has less signs out nobody above them.
func TestAnAdministratorSignsPeopleOut(t *testing.T) {
	s := newSite(t)
	if err := s.p.SaveRole(builtIn, true, "helpdesk", "", map[string]string{areaAccounts: levelWrite, areaDevices: levelRead}); err != nil {
		t.Fatal(err)
	}
	if err := s.p.SaveRole(builtIn, true, "watcher", "", map[string]string{areaDevices: levelRead}); err != nil {
		t.Fatal(err)
	}
	alex, hal, vic := s.account("alex", "admin"), s.account("hal", "helpdesk"), s.account("vic", "watcher")
	in := func(v *visitor) bool {
		code, _ := v.get("/account")
		return code == 200
	}
	if code, page := hal.post("/accounts/alex/sign-out", nil); code != http.StatusBadRequest || !strings.Contains(page, "an account whose role holds more than your own") || !in(alex) {
		t.Errorf("the helpdesk signs an administrator out: %d", code)
	}
	if code, page := hal.post("/accounts/hal/sign-out", nil); code != http.StatusBadRequest || !strings.Contains(page, "on your account page") || !in(hal) {
		t.Errorf("one's own browsers from the Accounts page: %d", code)
	}
	if code, _ := hal.post("/accounts/vic/sign-out", nil); code != http.StatusSeeOther || in(vic) {
		t.Errorf("one person signed out: %d", code)
	}
	vic = s.signIn(url.Values{"name": {"vic"}, "token": {"vic-password-12345"}})
	if code, _ := hal.post("/accounts/sign-out", nil); code != http.StatusSeeOther || in(vic) || !in(alex) || !in(hal) {
		t.Errorf("everybody the helpdesk may sign out: %d, vic %v, alex %v, hal %v", code, in(vic), in(alex), in(hal))
	}
	if code, _ := alex.post("/accounts/sign-out", nil); code != http.StatusSeeOther || in(hal) || !in(alex) {
		t.Errorf("everybody but the administrator who asked: %d, hal %v, alex %v", code, in(hal), in(alex))
	}

	// A key has no browser of its own to spare, so its owner's go as well.
	hal = s.signIn(url.Values{"name": {"hal"}, "token": {"hal-password-12345"}})
	var said apiSignedOut
	ask := s.asker(s.key("alex", KeyScope{Grants: map[string]string{areaAccounts: levelWrite}, Devices: devicesAll}))
	if code, body := ask("POST", "/api/v2/accounts/sign-out", "", &said); code != 200 || said.Browsers != 2 || in(hal) || in(alex) {
		t.Errorf("everybody, by a key: %d %s", code, body)
	}
	var one apiAccount
	if code, body := ask("POST", "/api/v2/accounts/hal/sign-out", "", &one); code != 200 || one.Name != "hal" || one.Off {
		t.Errorf("one account, by a key: %d %s", code, body)
	}
}
