// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

// Accounts made at a person's first sign-in, with a role taken from the
// groups the provider says the person is in. Off unless an administrator
// turns it on for a provider and fills in the table of groups and roles. A
// person in no group of the table gets no access, and a role that manages
// accounts is given only when the administrator said so separately.
//
// The groups come from the signed answer alone: a claim of the ID token
// (OpenID Connect) or an attribute of the assertion (SAML). Microsoft Entra
// sends no groups at all for a person in very many of them (its page on the
// ID token, "Groups overage claim"), which is refused as having none.
//
// The role of an account made this way follows the table at each sign-in. An
// account that a person connected by hand keeps its role.

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

const (
	// groupLinesMost is how many groups a table names, and groupsMost how
	// many of a person's are read.
	groupLinesMost = 100
	groupsMost     = 1000
)

// groupRole is one line of the table.
type groupRole struct{ Group, Role string }

// readGroupTable reads a table written as "group = role" lines. The last =
// of a line is the one that counts, since a group's own name may hold one.
func readGroupTable(table string) ([]groupRole, error) {
	var out []groupRole
	for i, line := range strings.Split(table, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		at := strings.LastIndex(line, "=")
		if at < 0 {
			return nil, fmt.Errorf("line %d of the groups is not \"group = role\"", i+1)
		}
		g := groupRole{strings.TrimSpace(line[:at]), strings.TrimSpace(line[at+1:])}
		switch {
		case g.Group == "" || g.Role == "":
			return nil, fmt.Errorf("line %d of the groups is not \"group = role\"", i+1)
		case len(g.Group) > 255:
			return nil, fmt.Errorf("line %d of the groups is too long a name", i+1)
		case slices.ContainsFunc(out, func(have groupRole) bool { return have.Group == g.Group }):
			return nil, fmt.Errorf("line %d names the group %s a second time", i+1, text.Clip(g.Group, 60))
		}
		out = append(out, g)
	}
	if len(out) > groupLinesMost {
		return nil, fmt.Errorf("at most %d groups can be listed", groupLinesMost)
	}
	return out, nil
}

// manages says whether a role can manage accounts and roles, which is what
// makes somebody an administrator.
func manages(r Role) bool { return covers(roleLevel(r, areaAccounts), levelWrite) }

// GroupSetup is what an administrator fills in for one provider.
type GroupSetup struct {
	// Create says an account is made at a person's first sign-in.
	Create bool
	// Claim is the claim or attribute that holds the groups; "groups" when
	// empty.
	Claim string
	Table []groupRole
	// Admins says a group may give a role that manages accounts.
	Admins bool
}

// SetGroupRoles sets it. who must hold every role the table gives.
func (p *Portal) SetGroupRoles(who, id string, set GroupSetup) error {
	set.Claim = strings.TrimSpace(set.Claim)
	if len(set.Claim) > 255 || strings.ContainsFunc(set.Claim, func(c rune) bool { return c < ' ' }) {
		return errors.New("the claim or attribute that holds the groups is at most 255 plain characters")
	}
	var lines []string
	for _, g := range set.Table {
		if strings.ContainsAny(g.Group+g.Role, "\r\n") {
			return errors.New("a group's name is one line")
		}
		lines = append(lines, g.Group+" = "+g.Role)
	}
	table := strings.Join(lines, "\n")
	read, err := readGroupTable(table)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.done()
	at := slices.IndexFunc(p.Providers, func(v SSOProvider) bool { return v.ID == id })
	if at < 0 {
		return errDenied
	}
	if set.Create {
		if _, has := p.provisionerLocked(id); has {
			return errors.New("this provider makes accounts already, by SCIM: stop that first, so that only one thing says who has which role")
		}
	}
	mine := p.holderLocked(who)
	for _, g := range read {
		role := p.roleLocked(g.Role)
		switch {
		case role.Name != g.Role:
			return errors.New("there is no role called " + strconv.Quote(text.Clip(g.Role, 40)))
		case !mine.holds(role):
			return errors.New("the role " + g.Role + " holds more than your own, so you cannot give it")
		case manages(role) && !set.Admins:
			return errors.New("the role " + g.Role + " can manage accounts, which makes the group's people administrators: tick that a group may give an administrator's role if that is meant")
		}
	}
	all := slices.Clone(p.Providers)
	all[at].Create, all[at].Claim, all[at].Table, all[at].Admins = set.Create, set.Claim, table, set.Admins
	p.Providers = all
	p.note(who, "Changed which groups of the sign-in provider "+all[at].Name+" give which roles")
	return p.save()
}

// usesGroups says whether a provider's sign-ins are asked for groups.
func (v SSOProvider) usesGroups() bool { return v.Create || v.Table != "" }

// claimName is where the groups are.
func (v SSOProvider) claimName() string {
	if v.Claim != "" {
		return v.Claim
	}
	return "groups"
}

// person is what a provider says of who signed in, beyond who it is.
type ssoPerson struct {
	Name, Email, Display string
	Groups               []string
}

// stringsOf reads a claim that is one text or a list of them.
func stringsOf(raw json.RawMessage) []string {
	var one string
	if json.Unmarshal(raw, &one) == nil {
		return []string{one}
	}
	var many []string
	if json.Unmarshal(raw, &many) != nil {
		return nil
	}
	return many[:min(len(many), groupsMost)]
}

// idTokenPerson reads an ID token that has been checked.
func idTokenPerson(token, claim string) ssoPerson {
	var out ssoPerson
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return out
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	claims := map[string]json.RawMessage{}
	if err != nil || json.Unmarshal(raw, &claims) != nil {
		return out
	}
	str := func(name string) string {
		var s string
		json.Unmarshal(claims[name], &s)
		return s
	}
	out.Name, out.Email, out.Display = str("preferred_username"), str("email"), str("name")
	out.Groups = stringsOf(claims[claim])
	return out
}

// samlPerson reads the attributes of an assertion that has been checked.
func samlPerson(answer []byte, claim string) ssoPerson {
	var out ssoPerson
	root, err := parseXML(answer)
	if err != nil {
		return out
	}
	assertion, err := root.only(nsSAML, "Assertion")
	if err != nil || assertion == nil {
		return out
	}
	for _, statement := range assertion.children(nsSAML, "AttributeStatement") {
		for _, a := range statement.children(nsSAML, "Attribute") {
			var values []string
			for _, v := range a.children(nsSAML, "AttributeValue") {
				if len(values) < groupsMost {
					values = append(values, v.text())
				}
			}
			if len(values) == 0 {
				continue
			}
			// The longer names are Microsoft Entra's (its page on SAML
			// tokens).
			switch name := a.attr("Name"); {
			case name == claim:
				out.Groups = append(out.Groups, values...)
			case name == "email" || name == "http://schemas.xmlsoap.org/ws/2005/05/identity/claims/emailaddress":
				out.Email = values[0]
			case name == "displayName" || name == "http://schemas.microsoft.com/identity/claims/displayname":
				out.Display = values[0]
			}
		}
	}
	return out
}

// roleFor is the role a person's groups give, by the first line of the table
// that names one of them; false when none does. Callers hold the lock.
func (p *Portal) roleFor(v SSOProvider, groups []string) (string, bool) {
	table, err := readGroupTable(v.Table)
	if err != nil {
		return "", false
	}
	for _, g := range table {
		role := p.roleLocked(g.Role)
		// A role that was widened since the table was filled in is not
		// given to make an administrator nobody chose.
		if slices.Contains(groups, g.Group) && role.Name == g.Role && (v.Admins || !manages(role)) {
			return g.Role, true
		}
	}
	return "", false
}

// groupSignIn gives the person who just signed in their account, by the
// groups: it makes one the first time, and keeps the role of one it made as
// the table has it. owner is the account the sign-in is connected to, empty
// for none. It returns the account and, when the person gets no access, why.
// Callers hold the lock.
func (p *Portal) groupSignIn(v SSOProvider, owner, issuer, subject string, who ssoPerson) (string, error) {
	a := p.accounts[owner]
	made := a != nil && slices.ContainsFunc(a.SSO, func(l SSOLink) bool { return l.Provider == v.ID && l.Made })
	if a != nil && !made || a == nil && !v.Create {
		return owner, nil
	}
	role, ok := p.roleFor(v, who.Groups)
	if !ok {
		if a != nil {
			p.endSessions(owner)
		}
		return "", errors.New(v.Name + " signed you in, and you are in no group that gives access here. Ask an administrator of this portal which group you need")
	}
	if a == nil {
		from := who.Name
		if from == "" {
			from = who.Email
		}
		name := p.accountNameFor(from)
		a = &Account{Name: name, Role: role, Display: text.Clip(who.Display, 80), SSO: []SSOLink{{Provider: v.ID, Issuer: issuer, Subject: subject, Made: true}}, Created: time.Now()}
		if email, err := checkEmail(who.Email); err == nil && email != "" && !p.emailTaken(email, "") {
			a.Email = email
		}
		p.accounts[name] = a
		p.note(name, "Made account "+name+" at a first sign-in through "+v.Name+", with the role "+role)
		return name, p.saveAccounts()
	}
	if a.Role == role {
		return owner, nil
	}
	if !p.leavesLocked(a, role, !a.Disabled) {
		p.note(owner, "Kept the role of "+owner+", the last who can manage accounts, although "+v.Name+" gives another")
		return owner, nil
	}
	a.Role = role
	p.note(owner, "Gave account "+owner+" the role "+role+", by its groups at "+v.Name)
	return owner, p.saveAccounts()
}

// webGroupRoles serves the form on the Sign-in providers page.
func (p *Portal) webGroupRoles(mux *http.ServeMux) {
	mux.HandleFunc("POST /settings/sign-in/{id}/groups", p.signedIn(areaAccounts, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		table, err := readGroupTable(r.PostFormValue("table"))
		if err == nil {
			err = p.SetGroupRoles(actor(r), r.PathValue("id"), GroupSetup{Create: r.PostFormValue("create") != "", Claim: r.PostFormValue("claim"), Table: table, Admins: r.PostFormValue("admins") != ""})
		}
		switch {
		case errors.Is(err, errDenied):
			http.NotFound(w, r)
		case err != nil:
			http.Error(w, capital(err.Error())+".", http.StatusBadRequest)
		default:
			http.Redirect(w, r, "/settings/sign-in?saved=changed", http.StatusSeeOther)
		}
	}))
}

// apiGroupRoles serves the same to the API.
func (p *Portal) apiGroupRoles(handle func(pattern, area, level string, h func(r *http.Request, v apiView) (any, int, error))) {
	handle("PUT /api/v2/sign-in-providers/{id}/group-roles", areaAccounts, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := v.fleetWide("this is kept for the whole fleet"); no != nil {
			return nil, 0, no
		}
		var in struct {
			Create bool   `json:"create"`
			Claim  string `json:"groups_claim"`
			Table  string `json:"group_roles"`
			Admins bool   `json:"group_administrators"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			return nil, 0, errors.New(`send a JSON object, such as {"create": true, "group_roles": "patching = operator"}`)
		}
		table, err := readGroupTable(in.Table)
		if err == nil {
			err = p.SetGroupRoles(actor(r), r.PathValue("id"), GroupSetup{in.Create, in.Claim, table, in.Admins})
		}
		if err != nil {
			if errors.Is(err, errDenied) {
				return nil, http.StatusNotFound, errors.New("there is no provider with that ID")
			}
			return nil, 0, err
		}
		return map[string]string{"provider": r.PathValue("id"), "did": "group-roles"}, 0, nil
	})
}
