// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
)

// people is a site with an administrator, alex, and what a key of alex's
// that may change accounts and settings asks with.
func people(t *testing.T) (*site, func(method, path, body string, out any) (int, string)) {
	s := newSite(t)
	s.account("alex", "admin")
	return s, s.asker(s.key("alex", KeyScope{Grants: map[string]string{areaAccounts: levelWrite, areaSettings: levelWrite}, Devices: devicesAll}))
}

// A program lists the accounts, makes one, changes it, sets its password
// and deletes it, and nothing a sign-in is made of is ever in an answer.
func TestTheAPIManagesAccounts(t *testing.T) {
	s, ask := people(t)
	var all []apiAccount
	code, said := ask("GET", "/api/v2/accounts", "", &all)
	if code != 200 || len(all) != 1 || all[0].Name != "alex" || !all[0].Self || !all[0].Mine || all[0].Role != "admin" || all[0].Keys != 1 {
		t.Fatalf("the accounts: %d %s", code, said)
	}
	for _, secret := range []string{"hash", "salt", "rounds", "password", `"key"`} {
		if strings.Contains(said, secret) {
			t.Errorf("the list of accounts holds %s: %s", secret, said)
		}
	}
	var made apiAccount
	if code, said := ask("POST", "/api/v2/accounts", `{"name": "kim", "role": "viewer", "password": "kim-password-12345", "email": "Kim@Example.com"}`, &made); code != http.StatusCreated ||
		made.Name != "kim" || made.Role != "viewer" || made.Email != "kim@example.com" || made.Self || !made.Mine || made.Off {
		t.Fatalf("an account made: %d %s", code, said)
	}
	for body, why := range map[string]string{
		`{"name": "lee", "role": "viewer", "password": "short"}`:                "password",
		`{"name": "lee", "role": "nope", "password": "lee-password-12345"}`:     "there is no role called",
		`{"name": "kim", "role": "viewer", "password": "kim-password-12345"}`:   "there is already an account called kim",
		`{"name": "Lee Ann", "role": "viewer", "password": "a-password-12345"}`: "an account name is",
		`name=lee`: "send a JSON object",
	} {
		if code, said := ask("POST", "/api/v2/accounts", body, nil); code != http.StatusBadRequest || !strings.Contains(said, why) {
			t.Errorf("%s: %d %s, want 400 with %q", body, code, said, why)
		}
	}
	var after apiAccount
	if code, said := ask("POST", "/api/v2/accounts/kim/role", `{"value": "operator"}`, &after); code != 200 || after.Role != "operator" {
		t.Errorf("a role given: %d %s", code, said)
	}
	if code, said := ask("POST", "/api/v2/accounts/kim/email", `{"value": ""}`, &after); code != 200 || after.Email != "" {
		t.Errorf("an address removed: %d %s", code, said)
	}
	if code, said := ask("POST", "/api/v2/accounts/kim/disable", "", &after); code != 200 || !after.Off {
		t.Errorf("an account turned off: %d %s", code, said)
	}
	if code, said := ask("POST", "/api/v2/accounts/kim/enable", "", &after); code != 200 || after.Off {
		t.Errorf("an account turned on: %d %s", code, said)
	}
	for path, want := range map[string]int{
		"/api/v2/accounts/kim/frobnicate": http.StatusBadRequest,
		"/api/v2/accounts/kim/password":   http.StatusBadRequest, // set with PUT, and said so
		"/api/v2/accounts/nobody/disable": http.StatusNotFound,
		"/api/v2/accounts/kim/role":       http.StatusBadRequest, // no value
	} {
		if code, said := ask("POST", path, "", nil); code != want {
			t.Errorf("POST %s: %d %s, want %d", path, code, said, want)
		}
	}
	// One's own password and address are changed by the person, who gives the
	// current password: not by a key, and not on the page of all accounts.
	for _, r := range []struct{ method, path, body string }{
		{"PUT", "/api/v2/accounts/alex/password", `{"password": "taken-over-password"}`},
		{"POST", "/api/v2/accounts/alex/email", `{"value": "else@example.com"}`},
	} {
		if code, said := ask(r.method, r.path, r.body, nil); code != http.StatusBadRequest || !strings.Contains(said, "is changed on your account page") {
			t.Errorf("%s %s with a key of that account: %d %s", r.method, r.path, code, said)
		}
	}
	// Nobody takes their own account's rights away, a key of theirs neither.
	if code, said := ask("POST", "/api/v2/accounts/alex/disable", "", nil); code != http.StatusBadRequest || !strings.Contains(said, "the account you are signed in with") {
		t.Errorf("a key turns its own account off: %d %s", code, said)
	}
	if code, said := ask("DELETE", "/api/v2/accounts/alex", "", nil); code != http.StatusBadRequest {
		t.Errorf("a key deletes its own account: %d %s", code, said)
	}
	// A password set through the API is the one that signs in from then on.
	if code, said := ask("PUT", "/api/v2/accounts/kim/password", `{"password": "short"}`, nil); code != http.StatusBadRequest {
		t.Errorf("a password too short: %d %s", code, said)
	}
	if code, said := ask("PUT", "/api/v2/accounts/kim/password", `{"password": "another-password-1"}`, &after); code != 200 || after.Name != "kim" || strings.Contains(said, "another-password-1") {
		t.Errorf("a password set: %d %s", code, said)
	}
	s.signIn(url.Values{"name": {"kim"}, "token": {"another-password-1"}})
	var gone apiDeleted
	if code, said := ask("DELETE", "/api/v2/accounts/kim", "", &gone); code != 200 || gone.ID != "kim" {
		t.Errorf("an account deleted: %d %s", code, said)
	}
	if code, _ := ask("DELETE", "/api/v2/accounts/kim", "", nil); code != http.StatusNotFound {
		t.Errorf("deleted twice: %d", code)
	}
}

// A key is held to what its account could do on the page: no role above
// its own is given or made, and no account above its own is touched.
func TestAKeyGivesNoMoreThanItsAccountHolds(t *testing.T) {
	s, _ := people(t)
	if err := s.p.SaveRole(builtIn, true, "helpdesk", "", map[string]string{areaAccounts: levelWrite, areaDevices: levelRead, areaKeys: levelWrite}); err != nil {
		t.Fatal(err)
	}
	s.account("hal", "helpdesk")
	ask := s.asker(s.key("hal", KeyScope{Grants: map[string]string{areaAccounts: levelWrite}, Devices: devicesAll}))
	for _, r := range []struct{ method, path, body, why string }{
		{"POST", "/api/v2/accounts", `{"name": "eve", "role": "admin", "password": "eve-password-12345"}`, "a role that holds more than your own"},
		{"POST", "/api/v2/roles", `{"name": "super", "grants": {"settings": "write"}}`, "more than your own role holds"},
		{"POST", "/api/v2/accounts/alex/disable", "", "an account whose role holds more than your own"},
		{"PUT", "/api/v2/accounts/alex/password", `{"password": "taken-over-password"}`, "an account whose role holds more than your own"},
		{"POST", "/api/v2/accounts/alex/role", `{"value": "viewer"}`, "an account whose role holds more than your own"},
		{"DELETE", "/api/v2/accounts/alex", "", "an account whose role holds more than your own"},
		{"PUT", "/api/v2/roles/helpdesk", `{"grants": {"accounts": "write"}}`, "the role of the account you are signed in with"},
	} {
		if code, said := ask(r.method, r.path, r.body, nil); code != http.StatusBadRequest || !strings.Contains(said, r.why) {
			t.Errorf("%s %s: %d %s, want 400 with %q", r.method, r.path, code, said, r.why)
		}
	}
	// What its own role holds, it gives.
	var made apiAccount
	if code, said := ask("POST", "/api/v2/accounts", `{"name": "ivy", "role": "helpdesk", "password": "ivy-password-12345"}`, &made); code != http.StatusCreated || made.Role != "helpdesk" {
		t.Errorf("an account with one's own role: %d %s", code, said)
	}
	// And an account above it is shown as not its to change.
	var all []apiAccount
	ask("GET", "/api/v2/accounts", "", &all)
	if at := slices.IndexFunc(all, func(a apiAccount) bool { return a.Name == "alex" }); at < 0 || all[at].Mine {
		t.Errorf("an administrator is listed as the helpdesk's to change: %+v", all)
	}
}

// A program lists the roles, makes one, replaces it and deletes it, its
// accounts being given another in the same step.
func TestTheAPIManagesRoles(t *testing.T) {
	s, ask := people(t)
	var all []apiRole
	if code, said := ask("GET", "/api/v2/roles", "", &all); code != 200 || len(all) != 3 || !all[0].BuiltIn || all[2].Name != "admin" || all[2].Accounts != 1 || all[0].Grants[areaDevices] != levelRead {
		t.Fatalf("the roles: %d %s", code, said)
	}
	var made apiRole
	if code, said := ask("POST", "/api/v2/roles", `{"name": "auditor", "about": "reads everything", "grants": {"devices": "read", "activity": "read"}}`, &made); code != http.StatusCreated ||
		made.Name != "auditor" || made.BuiltIn || made.Grants[areaActivity] != levelRead || len(made.Grants) < 2 {
		t.Fatalf("a role made: %d %s", code, said)
	}
	for body, why := range map[string]string{
		`{"name": "auditor", "grants": {"devices": "read"}}`:    "there is already a role called auditor",
		`{"name": "viewer", "grants": {"devices": "read"}}`:     "built in",
		`{"name": "other", "grants": {"devices": "sometimes"}}`: "",
		`{"name": "other", "grants": {"no-such-area": "read"}}`: "",
	} {
		if code, said := ask("POST", "/api/v2/roles", body, nil); code != http.StatusBadRequest || !strings.Contains(said, why) {
			t.Errorf("%s: %d %s, want 400 with %q", body, code, said, why)
		}
	}
	if code, said := ask("PUT", "/api/v2/roles/auditor", `{"about": "reads", "grants": {"devices": "read", "inventory": "read"}}`, &made); code != 200 ||
		made.About != "reads" || made.Grants[areaInventory] != levelRead || made.Grants[areaActivity] != "" {
		t.Errorf("a role replaced: %d %s", code, said)
	}
	if code, said := ask("PUT", "/api/v2/roles/viewer", `{"grants": {"devices": "write"}}`, nil); code != http.StatusBadRequest || !strings.Contains(said, "built in") {
		t.Errorf("a built-in role changed: %d %s", code, said)
	}
	if code, _ := ask("PUT", "/api/v2/roles/nothing", `{"grants": {"devices": "read"}}`, nil); code != http.StatusNotFound {
		t.Errorf("a role that is not there: %d", code)
	}
	if err := s.p.AddAccount(builtIn, "ann", "auditor", "ann-password-12345", ""); err != nil {
		t.Fatal(err)
	}
	if code, said := ask("DELETE", "/api/v2/roles/auditor", "", nil); code != http.StatusBadRequest || !strings.Contains(said, "say which role") {
		t.Errorf("a role an account has, deleted with nothing said: %d %s", code, said)
	}
	var gone apiDeleted
	if code, said := ask("DELETE", "/api/v2/roles/auditor?move_to=viewer", "", &gone); code != 200 || gone.ID != "auditor" {
		t.Errorf("a role deleted: %d %s", code, said)
	}
	var accounts []apiAccount
	ask("GET", "/api/v2/accounts", "", &accounts)
	if at := slices.IndexFunc(accounts, func(a apiAccount) bool { return a.Name == "ann" }); at < 0 || accounts[at].Role != "viewer" {
		t.Errorf("the account of a deleted role was not given the other: %+v", accounts)
	}
	if code, _ := ask("DELETE", "/api/v2/roles/auditor", "", nil); code != http.StatusNotFound {
		t.Errorf("deleted twice: %d", code)
	}
}

// A program lists the sign-in providers, adds one of each kind, changes
// one and removes it. A secret is a file's name, never the secret.
func TestTheAPIManagesSignInProviders(t *testing.T) {
	_, ask := people(t)
	var all []apiProvider
	if code, said := ask("GET", "/api/v2/sign-in-providers", "", &all); code != 200 || len(all) != 0 {
		t.Fatalf("no providers yet: %d %s", code, said)
	}
	var made apiProvider
	if code, said := ask("POST", "/api/v2/sign-in-providers", `{"id": "okta", "name": "Okta", "kind": "oidc", "issuer": "https://login.example.com", "client": "0oa1", "secret": "okta"}`, &made); code != http.StatusCreated ||
		made.ID != "okta" || made.Kind != "oidc" || made.Secret != "okta" || made.Off {
		t.Fatalf("a provider added: %d %s", code, said)
	}
	if code, said := ask("POST", "/api/v2/sign-in-providers", `{"id": "corp", "name": "Corp", "kind": "saml", "metadata": "https://idp.example.com/metadata"}`, &made); code != http.StatusCreated || made.Kind != "saml" {
		t.Errorf("a SAML provider added: %d %s", code, said)
	}
	for body, why := range map[string]string{
		`{"id": "okta", "name": "Other", "kind": "oidc", "issuer": "https://other.example.com", "client": "x", "secret": "other"}`: "there is already a provider with the ID okta",
		`{"id": "x", "name": "X", "kind": "oidc"}`: "an ID is 2 to 24",
		`{"id": "plain", "name": "Plain", "kind": "oidc", "issuer": "http://plain.example.com", "client": "x", "secret": "s"}`: "beginning with https://",
		`{"id": "path", "name": "Path", "kind": "oidc", "issuer": "https://a.example.com", "client": "x", "secret": "../etc"}`: "name the file",
	} {
		if code, said := ask("POST", "/api/v2/sign-in-providers", body, nil); code != http.StatusBadRequest || !strings.Contains(said, why) {
			t.Errorf("%s: %d %s, want 400 with %q", body, code, said, why)
		}
	}
	if code, said := ask("PUT", "/api/v2/sign-in-providers/okta", `{"name": "Okta SSO", "issuer": "https://login.example.com", "client": "0oa1", "secret": "okta", "off": true}`, &made); code != 200 ||
		made.Name != "Okta SSO" || !made.Off || made.Kind != "oidc" {
		t.Errorf("a provider changed: %d %s", code, said)
	}
	if code, said := ask("PUT", "/api/v2/sign-in-providers/okta", `{"name": "Okta", "kind": "saml", "metadata": "https://idp.example.com/metadata"}`, nil); code != http.StatusBadRequest || !strings.Contains(said, "kind cannot be changed") {
		t.Errorf("a provider's kind changed: %d %s", code, said)
	}
	if code, _ := ask("PUT", "/api/v2/sign-in-providers/nothing", `{"name": "N"}`, nil); code != http.StatusNotFound {
		t.Errorf("a provider that is not there: %d", code)
	}
	var gone apiDeleted
	if code, said := ask("DELETE", "/api/v2/sign-in-providers/okta", "", &gone); code != 200 || gone.ID != "okta" {
		t.Errorf("a provider removed: %d %s", code, said)
	}
	if code, _ := ask("DELETE", "/api/v2/sign-in-providers/okta", "", nil); code != http.StatusNotFound {
		t.Errorf("removed twice: %d", code)
	}
	if code, said := ask("GET", "/api/v2/sign-in-providers", "", &all); code != 200 || len(all) != 1 || all[0].ID != "corp" {
		t.Errorf("the providers left: %d %s", code, said)
	}
}

// Who may: only an account whose role has accounts can have a key with it,
// a key that reads changes nothing, and a key for some devices is refused
// all of it.
func TestWhoMayReachAccountsRolesAndProviders(t *testing.T) {
	s, _ := people(t)
	s.account("sam", "operator")
	if _, err := s.p.NewAPIKey("sam", "a program", "", KeyScope{Grants: map[string]string{areaAccounts: levelRead}, Devices: devicesAll}); err == nil {
		t.Error("an operator has a key that reads the accounts")
	}
	all := map[string]string{areaAccounts: levelWrite, areaSettings: levelWrite}
	changes := []struct{ method, path, body string }{
		{"POST", "/api/v2/accounts", `{"name": "kim", "role": "viewer", "password": "kim-password-12345"}`},
		{"POST", "/api/v2/accounts/sam/disable", ""},
		{"PUT", "/api/v2/accounts/sam/password", `{"password": "another-password-1"}`},
		{"DELETE", "/api/v2/accounts/sam", ""},
		{"POST", "/api/v2/roles", `{"name": "auditor", "grants": {"devices": "read"}}`},
		{"PUT", "/api/v2/roles/auditor", `{"grants": {"devices": "read"}}`},
		{"DELETE", "/api/v2/roles/auditor", ""},
		{"POST", "/api/v2/sign-in-providers", `{"id": "corp", "name": "Corp", "kind": "saml", "metadata": "https://idp.example.com/metadata"}`},
		{"PUT", "/api/v2/sign-in-providers/corp", `{"name": "Corp"}`},
		{"DELETE", "/api/v2/sign-in-providers/corp", ""},
	}
	reads := []struct{ method, path, body string }{
		{"GET", "/api/v2/accounts", ""}, {"GET", "/api/v2/roles", ""}, {"GET", "/api/v2/sign-in-providers", ""},
	}
	looks := s.asker(s.key("alex", KeyScope{Grants: map[string]string{areaAccounts: levelRead, areaSettings: levelRead}, Devices: devicesAll}))
	for _, r := range reads {
		if code, said := looks(r.method, r.path, r.body, nil); code != 200 {
			t.Errorf("a key that reads: %s %s: %d %s", r.method, r.path, code, said)
		}
	}
	for _, r := range changes {
		if code, said := looks(r.method, r.path, r.body, nil); code != http.StatusForbidden || !strings.Contains(said, "this key needs the permission") {
			t.Errorf("a key that reads: %s %s: %d %s", r.method, r.path, code, said)
		}
	}
	for name, scope := range map[string]KeyScope{
		"tagged devices": {Grants: all, Devices: devicesTagged, Tags: []string{"web"}},
		"chosen devices": {Grants: all, Devices: devicesChosen, IDs: []string{s.device}},
	} {
		some := s.asker(s.key("alex", scope))
		for _, r := range append(changes, reads...) {
			if code, said := some(r.method, r.path, r.body, nil); code != http.StatusForbidden || !strings.Contains(said, "only, and this is kept for the whole portal") {
				t.Errorf("a key for %s: %s %s: %d %s", name, r.method, r.path, code, said)
			}
		}
	}
	// Nothing above changed anything.
	var accounts []apiAccount
	looks("GET", "/api/v2/accounts", "", &accounts)
	if len(accounts) != 2 || s.p.ProviderList() != nil && len(s.p.ProviderList()) != 0 {
		t.Errorf("a refused request changed something: %+v", accounts)
	}
}
