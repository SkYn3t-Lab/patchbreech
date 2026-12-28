// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"slices"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

func TestAGroupTableIsReadLineByLine(t *testing.T) {
	got, err := readGroupTable("\n patching = operator \nCN=Admins,DC=example=admin\n")
	if err != nil || len(got) != 2 || got[0] != (groupRole{"patching", "operator"}) || got[1] != (groupRole{"CN=Admins,DC=example", "admin"}) {
		t.Errorf("%v %v", got, err)
	}
	for _, bad := range []string{"patching", "= operator", "a =", "a = viewer\na = admin"} {
		if _, err := readGroupTable(bad); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
}

func TestOnlyAnExplicitChoiceGivesAGroupAnAdministrator(t *testing.T) {
	s, _ := setUpSSO(t)
	table := []groupRole{{"it", "admin"}}
	if err := s.p.SetGroupRoles(builtIn, "acme", GroupSetup{Create: true, Table: table}); err == nil || !strings.Contains(err.Error(), "administrators") {
		t.Errorf("an administrator role from a group: %v", err)
	}
	if err := s.p.SetGroupRoles(builtIn, "acme", GroupSetup{Create: true, Table: table, Admins: true}); err != nil {
		t.Error(err)
	}
	if err := s.p.SetGroupRoles(builtIn, "acme", GroupSetup{Table: []groupRole{{"it", "nobody"}}}); err == nil {
		t.Error("a role that does not exist was taken")
	}
}

func TestAnAccountIsMadeAtAFirstSignInAndFollowsTheGroups(t *testing.T) {
	defer logs.Reset()
	s, f := setUpSSO(t)
	base := s.srv.URL
	groups := []string{}
	f.mu.Lock()
	f.subject, f.scope = "u-1", "openid profile email"
	f.change = func(c map[string]any) {
		c["groups"], c["preferred_username"], c["email"], c["name"] = slices.Clone(groups), "cy@example.com", "cy@example.com", "Cy Young"
	}
	f.mu.Unlock()
	if err := s.p.SetGroupRoles(builtIn, "acme", GroupSetup{Create: true, Table: []groupRole{{"ops", "operator"}, {"all", "viewer"}}}); err != nil {
		t.Fatal(err)
	}
	in := func() (int, string) {
		t.Helper()
		b := newCaller(t)
		_, _, to := b.get(base + "/login/sso/acme")
		status, body, _, _ := throughProvider(t, b, to, f)
		return status, body
	}
	role := func() string {
		s.p.mu.Lock()
		defer s.p.done()
		if a := s.p.accounts["cy"]; a != nil {
			return a.Role
		}
		return ""
	}

	groups = []string{"strangers"}
	if status, body := in(); status != 403 || !strings.Contains(body, "no group that gives access") || role() != "" {
		t.Fatalf("a group that maps to nothing: %d, role %q: %s", status, role(), body)
	}
	groups = []string{"all", "ops"}
	if status, body := in(); status != 200 || role() != "operator" {
		t.Fatalf("the first sign-in: %d, role %q: %s", status, role(), body)
	}
	if a := s.kept("cy"); a.Email != "cy@example.com" || a.Display != "Cy Young" || a.Hash != "" || len(a.SSO) != 1 || !a.SSO[0].Made {
		t.Errorf("the account is %+v", a)
	}
	groups = []string{"all"}
	if status, _ := in(); status != 200 || role() != "viewer" {
		t.Errorf("with other groups: %d, role %q", status, role())
	}
	groups = nil
	if status, _ := in(); status != 403 {
		t.Errorf("in no group any more: %d", status)
	}
}

func TestNoAccountIsMadeUnlessTheProviderIsAllowedTo(t *testing.T) {
	defer logs.Reset()
	s, f := setUpSSO(t)
	f.mu.Lock()
	f.subject = "u-9"
	f.mu.Unlock()
	before := len(s.p.accounts)
	b := newCaller(t)
	_, _, to := b.get(s.srv.URL + "/login/sso/acme")
	if status, _, _, _ := throughProvider(t, b, to, f); status != 401 || len(s.p.accounts) != before {
		t.Errorf("%d, %d accounts", status, len(s.p.accounts))
	}
}

func TestSAMLAttributesSayWhoAndWhichGroups(t *testing.T) {
	doc := `<samlp:Response xmlns:samlp="urn:oasis:names:tc:SAML:2.0:protocol" xmlns:saml="urn:oasis:names:tc:SAML:2.0:assertion"><saml:Assertion><saml:AttributeStatement>` +
		`<saml:Attribute Name="groups"><saml:AttributeValue>ops</saml:AttributeValue><saml:AttributeValue>all</saml:AttributeValue></saml:Attribute>` +
		`<saml:Attribute Name="http://schemas.xmlsoap.org/ws/2005/05/identity/claims/emailaddress"><saml:AttributeValue>cy@example.com</saml:AttributeValue></saml:Attribute>` +
		`</saml:AttributeStatement></saml:Assertion></samlp:Response>`
	root, err := parseXML([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	got := samlPerson(root.children(nsSAML, "Assertion")[0], "groups")
	if !slices.Equal(got.Groups, []string{"ops", "all"}) || got.Email != "cy@example.com" {
		t.Errorf("%+v", got)
	}
}
