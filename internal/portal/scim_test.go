// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// provisioning is a provider's program that makes accounts, in a test.
type provisioning struct {
	t           *testing.T
	base, token string
}

// ask sends a request and returns the status and the answer.
func (c *provisioning) ask(method, path, body string) (int, map[string]any) {
	c.t.Helper()
	req, err := http.NewRequest(method, c.base+path, strings.NewReader(body))
	if err != nil {
		c.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/scim+json; charset=utf-8")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if len(raw) == 0 {
		return res.StatusCode, nil
	}
	if kind := res.Header.Get("Content-Type"); !strings.HasPrefix(kind, "application/scim+json") {
		c.t.Errorf("%s %s answers as %q", method, path, kind)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		c.t.Fatalf("%s %s: %v: %s", method, path, err, raw)
	}
	return res.StatusCode, out
}

func (c *provisioning) want(status int, method, path, body string) map[string]any {
	c.t.Helper()
	got, out := c.ask(method, path, body)
	if got != status {
		c.t.Fatalf("%s %s answered %d, not %d: %v", method, path, got, status, out)
	}
	return out
}

func (c *provisioning) found(filter string) []any {
	c.t.Helper()
	out := c.want(200, "GET", "/Users?filter="+url.QueryEscape(filter), "")
	return out["Resources"].([]any)
}

func setUpSCIM(t *testing.T, role string, says bool) (*site, *fakeProvider, *provisioning) {
	t.Helper()
	s, f := setUpSSO(t)
	token, err := s.p.SetProvisioning(builtIn, "acme", role, says, false)
	if err != nil || !strings.HasPrefix(token, "pbscim_") {
		t.Fatalf("letting the provider make accounts: %q %v", token, err)
	}
	return s, f, &provisioning{t, s.srv.URL + "/scim/v2/acme", token}
}

// kept is an account as the portal has it, or an empty one.
func (s *site) kept(name string) Account {
	s.p.mu.Lock()
	defer s.p.done()
	if a := s.p.accounts[name]; a != nil {
		return *a
	}
	return Account{}
}

// The requests are those Microsoft's page prints for its provisioning
// service, with made-up people.
func TestAccountsFromEntra(t *testing.T) {
	defer logs.Reset()
	s, _, c := setUpSCIM(t, "viewer", false)

	if got := c.found(`userName eq "Test_User_ab6490ee-1e48-479e-a20b-2d77186b5dd1"`); len(got) != 0 {
		t.Fatalf("somebody is there already: %v", got)
	}
	made := c.want(201, "POST", "/Users", `{
	    "schemas": ["urn:ietf:params:scim:schemas:core:2.0:User", "urn:ietf:params:scim:schemas:extension:enterprise:2.0:User"],
	    "externalId": "0a21f0f2-8d2a-4f8e-bf98-7363c4aed4ef",
	    "userName": "Kim.Doe@example.com",
	    "active": true,
	    "emails": [{"primary": true, "type": "work", "value": "Kim.Doe@example.com"}],
	    "meta": {"resourceType": "User"},
	    "name": {"formatted": "Kim Doe", "familyName": "Doe", "givenName": "Kim"},
	    "urn:ietf:params:scim:schemas:extension:enterprise:2.0:User": {"department": "Operations"},
	    "roles": []}`)
	id := made["id"].(string)
	if made["userName"] != "Kim.Doe@example.com" || made["active"] != true || made["externalId"] != "0a21f0f2-8d2a-4f8e-bf98-7363c4aed4ef" || made["displayName"] != "Kim Doe" {
		t.Errorf("the account made: %v", made)
	}
	if meta := made["meta"].(map[string]any); meta["location"] != c.base+"/Users/"+id || meta["resourceType"] != "User" {
		t.Errorf("its meta: %v", meta)
	}
	a := s.kept("kim.doe")
	if a.Role != "viewer" || a.Email != "kim.doe@example.com" || a.Display != "Kim Doe" || a.Hash != "" || a.Given == nil {
		t.Fatalf("the account kept: %+v", a)
	}
	if s.p.checkPassword("kim.doe", "") {
		t.Error("an account the provider made can be signed in to with no password")
	}
	s.p.mu.Lock()
	s.p.accounts["kim.doe"].SSO = []SSOLink{{Provider: "acme", Issuer: "x", Subject: "kim-there"}}
	s.p.done()
	if err := s.p.DisconnectSSO("kim.doe", "acme"); !errors.Is(err, errOnlyWayIn) || len(s.kept("kim.doe").SSO) != 1 {
		t.Errorf("an account with no password was cut off from its one way in: %v", err)
	}

	if got := c.found(`userName eq "kim.doe@EXAMPLE.com"`); len(got) != 1 {
		t.Errorf("found by its userName, in other letters: %v", got)
	}
	if got := c.found(`externalId eq "0a21f0f2-8d2a-4f8e-bf98-7363c4aed4ef" and active eq true`); len(got) != 1 {
		t.Errorf("found by two comparisons: %v", got)
	}
	if got := c.found(`emails[type eq "work"].value eq "kim.doe@example.com"`); len(got) != 1 {
		t.Errorf("found by its address: %v", got)
	}
	if one := c.want(200, "GET", "/Users/"+id, ""); one["id"] != id {
		t.Errorf("read by its ID: %v", one)
	}
	gone := c.want(404, "GET", "/Users/5171a35d82074e068ce2", "")
	if gone["status"] != "404" || gone["schemas"].([]any)[0] != scimErrorSchema {
		t.Errorf("the refusal's form: %v", gone)
	}

	c.want(200, "PATCH", "/Users/"+id, `{"schemas": ["urn:ietf:params:scim:api:messages:2.0:PatchOp"], "Operations": [
	    {"op": "Replace", "path": "emails[type eq \"work\"].value", "value": "kim@example.com"},
	    {"op": "Add", "path": "emails[type eq \"other\"].value", "value": "private@example.net"},
	    {"op": "Replace", "path": "name.familyName", "value": "Roe"},
	    {"op": "Add", "path": "urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:manager", "value": "x"},
	    {"op": "Replace", "path": "displayName", "value": "Kim Roe"}]}`)
	if a = s.kept("kim.doe"); a.Email != "kim@example.com" || a.Display != "Kim Roe" {
		t.Errorf("after the change: %+v", a)
	}
	// Without its later flag the service says false as text.
	if off := c.want(200, "PATCH", "/Users/"+id, `{"Operations": [{"op": "Replace", "path": "active", "value": "False"}]}`); off["active"] != false || !s.kept("kim.doe").Disabled {
		t.Errorf("turned off: %v", off)
	}
	if on := c.want(200, "PATCH", "/Users/"+id, `{"Operations": [{"op": "Add", "value": {"active": true, "displayName": "Kim"}}]}`); on["active"] != true || s.kept("kim.doe").Disabled {
		t.Errorf("turned on by a change with no path: %v", on)
	}
	c.want(204, "DELETE", "/Users/"+id, "")
	if s.kept("kim.doe").Name != "" {
		t.Error("deleted there, it is still here")
	}
	c.want(404, "DELETE", "/Users/"+id, "")

	if groups := c.want(200, "GET", "/Groups?excludedAttributes=members&filter=displayName%20eq%20%22x%22", ""); groups["totalResults"] != float64(0) {
		t.Errorf("groups: %v", groups)
	}
	c.want(501, "POST", "/Groups", `{"displayName": "x"}`)
}

// Okta changes a person by sending the whole of them, and turns one off
// where Entra deletes.
func TestAccountsFromOkta(t *testing.T) {
	defer logs.Reset()
	s, _, c := setUpSCIM(t, "viewer", true)
	person := `{"schemas": ["urn:ietf:params:scim:schemas:core:2.0:User"], "userName": "sam@example.com", "name": {"givenName": "Sam", "familyName": "Poe"},
	    "emails": [{"primary": true, "value": "sam@example.com", "type": "work"}], "displayName": "Sam Poe", "locale": "en-US", "externalId": "00ujl29u0le5T6Aj10h7",
	    "groups": [], "password": "1mz050nq", "active": %, "roles": [{"value": "operator"}]}`
	made := c.want(201, "POST", "/Users", strings.Replace(person, "%", "true", 1))
	id := made["id"].(string)
	if a := s.kept("sam"); a.Role != "operator" || a.Hash != "" {
		t.Fatalf("the account: %+v", a)
	}
	again := c.want(409, "POST", "/Users", strings.Replace(person, "%", "true", 1))
	if again["scimType"] != "uniqueness" {
		t.Errorf("made twice: %v", again)
	}
	c.want(200, "PUT", "/Users/"+id, strings.Replace(strings.Replace(person, "%", "false", 1), "Sam Poe", "Sam P.", 1))
	if a := s.kept("sam"); !a.Disabled || a.Display != "Sam P." {
		t.Errorf("after the whole was sent: %+v", a)
	}
	list := c.want(200, "GET", "/Users?startIndex=1&count=1", "")
	if list["totalResults"] != float64(1) || list["itemsPerPage"] != float64(1) || list["startIndex"] != float64(1) {
		t.Errorf("the list: %v", list)
	}
	if none := c.want(200, "GET", "/Users?startIndex=2&count=100", ""); none["totalResults"] != float64(1) || none["itemsPerPage"] != float64(0) {
		t.Errorf("past the end: %v", none)
	}
	for _, about := range []string{"/ServiceProviderConfig", "/ResourceTypes", "/ResourceTypes/User", "/Schemas", "/Schemas/" + scimUserSchema} {
		c.want(200, "GET", about, "")
	}
}

// What a provider may not do, whoever holds its token.
func TestAProviderKeepsToItsAccounts(t *testing.T) {
	defer logs.Reset()
	s, _, c := setUpSCIM(t, "viewer", true)
	for name, role := range map[string]string{"root": "admin", "olga": "operator"} {
		if err := s.p.AddAccount(builtIn, name, role, name+"-password-12345", name+"@example.com"); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.p.SaveRole(builtIn, true, "keeper", "", map[string]string{areaAccounts: levelWrite, areaSettings: levelWrite, areaDevices: levelRead}); err != nil {
		t.Fatal(err)
	}
	if err := s.p.AddAccount(builtIn, "kay", "keeper", "kay-password-12345", ""); err != nil {
		t.Fatal(err)
	}

	// An account of the portal's own is not shown, and not taken over.
	if got := c.found(`userName eq "root@example.com"`); len(got) != 0 {
		t.Errorf("the provider is shown an account it did not make: %v", got)
	}
	refused := c.want(409, "POST", "/Users", `{"userName": "root@example.com", "emails": [{"value": "root@example.com"}]}`)
	if refused["scimType"] != "uniqueness" || !strings.Contains(refused["detail"].(string), "connect it") {
		t.Errorf("an address that is taken: %v", refused)
	}
	made := c.want(201, "POST", "/Users", `{"userName": "root@example.net"}`)
	if a := s.kept("root-2"); a.Role != "viewer" || a.Given == nil || a.Given.ID != made["id"] {
		t.Errorf("a name that is taken gets a number: %+v", a)
	}

	// Whoever let the provider in cannot give more than they hold, and
	// neither can the provider.
	if _, err := s.p.SetProvisioning("kay", "acme", "admin", false, false); err == nil {
		t.Error("a role above one's own was given to every new account")
	}
	fresh, err := s.p.SetProvisioning("kay", "acme", "keeper", true, true)
	if err != nil || fresh == "" {
		t.Fatalf("a new token: %q %v", fresh, err)
	}
	if status, _ := c.ask("GET", "/Users", ""); status != 401 {
		t.Errorf("the token before still opens it: %d", status)
	}
	c.token = fresh
	c.want(400, "POST", "/Users", `{"userName": "eve@example.com", "roles": [{"value": "admin"}]}`)
	c.want(400, "POST", "/Users", `{"userName": "eve@example.com", "roles": [{"value": "nobody"}]}`)
	if s.kept("eve").Name != "" {
		t.Error("a refused request left an account")
	}

	// One a person connected themselves is shown; one whose role holds more
	// than the provider's is left alone.
	s.p.mu.Lock()
	s.p.accounts["olga"].SSO = []SSOLink{{Provider: "acme", Issuer: "x", Subject: "olga-there"}}
	s.p.accounts["root"].SSO = []SSOLink{{Provider: "acme", Issuer: "x", Subject: "root-there"}}
	s.p.done()
	seen := c.found(`userName eq "root@example.com"`)
	if len(seen) != 1 {
		t.Fatalf("a connected account is not shown: %v", seen)
	}
	c.want(403, "PATCH", "/Users/connected-root", `{"Operations": [{"op": "replace", "path": "active", "value": false}]}`)
	c.want(403, "DELETE", "/Users/connected-root", "")
	if a := s.kept("root"); a.Name == "" || a.Disabled {
		t.Errorf("the administrator's account: %+v", a)
	}

	// Nothing of a refused change is kept.
	id := made["id"].(string)
	c.want(400, "PATCH", "/Users/"+id, `{"Operations": [{"op": "replace", "path": "displayName", "value": "Changed"}, {"op": "replace", "path": "active", "value": "maybe"}]}`)
	if a := s.kept("root-2"); a.Display != "" {
		t.Errorf("half a change was kept: %+v", a)
	}
	for _, bad := range []string{`userName sw "a"`, `userName eq "a" or userName eq "b"`, `password eq "a"`, `userName eq "a" and`} {
		if status, out := c.ask("GET", "/Users?filter="+url.QueryEscape(bad), ""); status != 400 || out["scimType"] != "invalidFilter" {
			t.Errorf("the filter %s: %d %v", bad, status, out)
		}
	}

	// The token opens this and nothing else, and no other key opens it.
	req, _ := http.NewRequest("GET", s.srv.URL+"/api/v2/accounts", nil)
	req.Header.Set("Authorization", "Bearer "+fresh)
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != 401 {
		t.Errorf("the API takes the provider's token: %v %v", res, err)
	}
	if err := s.p.EndProvisioning(builtIn, "acme"); err != nil {
		t.Fatal(err)
	}
	c.want(401, "GET", "/Users", "")
	if s.kept("root-2").Name == "" {
		t.Error("the accounts it made went with it")
	}
}

// An account the provider made is signed in to through it, at the first
// time by the identifier the provider gave it and by nothing else.
func TestTheFirstSignInOfAMadeAccount(t *testing.T) {
	defer logs.Reset()
	s, f, c := setUpSCIM(t, "viewer", false)
	f.mu.Lock()
	f.scope, f.subject = "openid profile", "subject-of-kim"
	f.mu.Unlock()
	made := c.want(201, "POST", "/Users", `{"userName": "kim@example.com", "externalId": "subject-of-somebody-else", "active": true}`)
	path := "/Users/" + made["id"].(string)
	through := func() (int, string) {
		t.Helper()
		b := newCaller(t)
		_, _, to := b.get(s.srv.URL + "/login/sso/acme")
		status, _, next, _ := throughProvider(t, b, to, f)
		return status, next
	}
	if status, _ := through(); status != 401 {
		t.Fatalf("somebody else's sign-in opened the account: %d", status)
	}
	c.want(200, "PATCH", path, `{"Operations": [{"op": "replace", "path": "externalId", "value": "subject-of-kim"}]}`)
	if status, next := through(); status != 200 || next != "/" || !connected(s, "kim", "acme") {
		t.Fatalf("the first sign-in: %d, then %q", status, next)
	}
	if status, _ := through(); status != 200 {
		t.Errorf("the second sign-in: %d", status)
	}
	c.want(200, "PATCH", path, `{"Operations": [{"op": "replace", "path": "active", "value": false}]}`)
	if status, _ := through(); status != 401 {
		t.Errorf("turned off at the provider, it still signs in: %d", status)
	}
	s.p.mu.Lock()
	for _, one := range s.p.sessions {
		if one.User == "kim" {
			t.Error("turned off at the provider, a browser is still signed in")
		}
	}
	s.p.done()

	// Pointed at another provider, it makes accounts no more, and who
	// somebody was there says nothing here.
	if err := s.p.SaveProvider(builtIn, SSOProvider{ID: "acme", Name: "Acme", Kind: kindOIDC, Issuer: "https://other.example.com", Client: f.client, Secret: "acme-secret"}, false); err != nil {
		t.Fatal(err)
	}
	if a := s.kept("kim"); a.Given != nil || len(a.SSO) != 0 {
		t.Errorf("after the provider was pointed elsewhere: %+v", a)
	}
	c.want(401, "GET", "/Users", "")
}

func TestTheObjectOfAToken(t *testing.T) {
	const tenant = "aaaabbbb-0000-cccc-1111-dddd2222eeee"
	token := "x." + b64([]byte(`{"sub": "s", "oid": "the-object", "tid": "`+tenant+`"}`)) + ".x"
	if got := idTokenObject(token, "https://login.microsoftonline.com/"+tenant+"/v2.0"); got != "the-object" {
		t.Errorf("Entra's: %q", got)
	}
	if got := idTokenObject(token, "https://idp.example.com"); got != "" {
		t.Errorf("another provider's is taken: %q", got)
	}
}

// Failures with the token pause the address like any other.
func TestGuessingTheProvidersToken(t *testing.T) {
	defer logs.Reset()
	s, _, c := setUpSCIM(t, "viewer", false)
	right := c.token
	c.token = "pbscim_wrong"
	for range s.p.cfg().SignInFailures {
		c.want(401, "GET", "/Users", "")
	}
	c.token = right
	c.want(429, "GET", "/Users", "")
	// Twice at most, for a minute that ends between the two lines.
	status := 0
	for try := 0; try < 2 && status != 429; try++ {
		s.p.mu.Lock()
		s.p.failures = nil
		s.p.keyCalls = map[string]keyCount{scimActors + "acme": {minute: time.Now().Unix() / 60, n: keyCallsAMinute}}
		s.p.done()
		status, _ = c.ask("GET", "/Users", "")
	}
	if status != 429 {
		t.Errorf("past its share of a minute: %d", status)
	}
}
