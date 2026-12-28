// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// Accounts from the identity provider: SCIM 2.0 (RFC 7643 and RFC 7644).
//
// The provider people sign in through makes, turns off and removes their
// accounts here by itself. An account it made has no password: its person
// signs in through that provider and no other way.
//
// The provider sees the accounts it made and those a person connected to it,
// and no other. An account of the portal's own is neither shown to it nor
// taken over by it, so whoever holds its token cannot get at the
// administrator's account by naming it.

// Provisioner is a sign-in provider that is let make accounts.
type Provisioner struct {
	Provider string `json:"provider"`
	// Hash is of the token the provider is given, which is shown once.
	Hash string `json:"hash"`
	// Role is what an account it makes gets. SaysRole lets the provider say
	// another, which holds no more than the role Most: that of whoever let
	// the provider in.
	Role     string    `json:"role"`
	Most     string    `json:"most"`
	SaysRole bool      `json:"says_role,omitempty"`
	By       string    `json:"by"`
	Made     time.Time `json:"made"`
}

// Given is what a provider keeps of an account through SCIM.
type Given struct {
	Provider string `json:"provider"`
	// ID is the account's name for the provider's requests, External the
	// provider's own identifier for the person, and UserName what it calls
	// them, as it was sent.
	ID       string    `json:"id"`
	External string    `json:"external,omitempty"`
	UserName string    `json:"user_name"`
	Changed  time.Time `json:"changed"`
}

const (
	scimUserSchema  = "urn:ietf:params:scim:schemas:core:2.0:User"
	scimListSchema  = "urn:ietf:params:scim:api:messages:2.0:ListResponse"
	scimErrorSchema = "urn:ietf:params:scim:api:messages:2.0:Error"
	// scimPage is how many accounts an answer holds unless fewer are asked
	// for, and at most.
	scimPage = 200
	// scimMost is how large a request may be.
	scimMost = 1 << 20
	// scimActors begins the name the activity record has a provider under. No
	// account's name can hold a colon.
	scimActors = "scim:"
	// scimLinked begins the ID of an account a person connected themselves.
	scimLinked = "connected-"
)

// scimPath is where a provider's requests go.
func scimPath(id string) string { return "/scim/v2/" + id }

// scimError is a request refused, as RFC 7644 section 3.12 has it.
type scimError struct {
	status       int
	kind, detail string
}

func (e scimError) Error() string { return e.detail }

func scimBad(kind, format string, a ...any) error {
	return scimError{http.StatusBadRequest, kind, fmt.Sprintf(format, a...)}
}

func scimTaken(format string, a ...any) error {
	return scimError{http.StatusConflict, "uniqueness", fmt.Sprintf(format, a...)}
}

func scimAnswer(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/scim+json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func scimFail(w http.ResponseWriter, err error) {
	e := scimError{http.StatusBadRequest, "", err.Error()}
	errors.As(err, &e)
	out := map[string]any{"schemas": []string{scimErrorSchema}, "status": strconv.Itoa(e.status), "detail": capital(e.detail) + "."}
	if e.kind != "" {
		out["scimType"] = e.kind
	}
	scimAnswer(w, e.status, out)
}

// SetProvisioning lets a provider make accounts, or changes what it may do.
// It returns the token when it made one, which is when there was none or a new
// one is asked for: the one before stops working.
func (p *Portal) SetProvisioning(who, id, role string, saysRole, fresh bool) (token string, err error) {
	p.mu.Lock()
	defer p.done()
	at := slices.IndexFunc(p.Providers, func(v SSOProvider) bool { return v.ID == id })
	if at < 0 {
		return "", errDenied
	}
	if at >= 0 && p.Providers[at].Create {
		return "", errors.New("this provider's accounts are made at a first sign-in, by its groups: turn that off first, so that only one thing says who has which role")
	}
	switch given := p.roleLocked(role); {
	case given.Name == "":
		return "", errors.New("there is no role called " + strconv.Quote(text.Clip(role, 40)))
	case !p.holderLocked(who).holds(given):
		return "", errors.New("you cannot give a role that holds more than your own")
	}
	most := "admin"
	if a := p.accounts[who]; a != nil {
		most = a.Role
	}
	all := slices.Clone(p.Provisioners)
	have := slices.IndexFunc(all, func(v Provisioner) bool { return v.Provider == id })
	one := Provisioner{Provider: id, By: who, Made: time.Now()}
	if have >= 0 {
		one = all[have]
	}
	one.Role, one.Most, one.SaysRole = role, most, saysRole
	if one.Hash == "" || fresh {
		token = "pbscim_" + newSecret(32)
		one.Hash = hostos.HashOf(token)
	}
	name := strconv.Quote(p.Providers[at].Name)
	if have < 0 {
		all = append(all, one)
		p.note(who, "Let the sign-in provider "+name+" make accounts, with the role "+role)
	} else {
		all[have] = one
		p.note(who, "Changed how the sign-in provider "+name+" makes accounts"+map[bool]string{true: ", with a new token"}[token != ""])
	}
	p.Provisioners = all
	return token, p.save()
}

// EndProvisioning stops a provider's making accounts. Those it made stay and
// go on signing in through it.
func (p *Portal) EndProvisioning(who, id string) error {
	p.mu.Lock()
	defer p.done()
	if !p.endProvisioningLocked(id) {
		return errDenied
	}
	p.note(who, "The sign-in provider "+strconv.Quote(id)+" makes accounts no more")
	return p.save()
}

func (p *Portal) endProvisioningLocked(id string) bool {
	n := len(p.Provisioners)
	p.Provisioners = slices.DeleteFunc(slices.Clone(p.Provisioners), func(v Provisioner) bool { return v.Provider == id })
	return len(p.Provisioners) != n
}

// provisionerLocked is a provider's leave to make accounts. Callers hold the lock.
func (p *Portal) provisionerLocked(id string) (Provisioner, bool) {
	for _, v := range p.Provisioners {
		if v.Provider == id {
			return v, true
		}
	}
	return Provisioner{}, false
}

// scimPerson is an account as SCIM has it.
type scimPerson struct {
	ID, UserName, External, Display, Email, Role string
	Active                                       bool
	Created, Changed                             time.Time
}

// scimSees says whether a provider sees an account, and as whom.
func scimSees(a *Account, provider string) (scimPerson, bool) {
	is := scimPerson{Display: a.Display, Email: a.Email, Role: a.Role, Active: !a.Disabled, Created: a.Created, Changed: a.Created}
	if g := a.Given; g != nil && g.Provider == provider {
		is.ID, is.UserName, is.External, is.Changed = g.ID, g.UserName, g.External, g.Changed
		return is, true
	}
	for _, l := range a.SSO {
		if l.Provider == provider && a.Given == nil {
			is.ID, is.UserName, is.External = scimLinked+a.Name, a.Email, l.Subject
			if is.UserName == "" {
				is.UserName = a.Name
			}
			return is, true
		}
	}
	return is, false
}

// out is a person as an answer has them.
func (s scimPerson) out(base string) map[string]any {
	stamp := func(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }
	v := map[string]any{"schemas": []string{scimUserSchema}, "id": s.ID, "userName": s.UserName, "active": s.Active,
		"roles": []any{map[string]any{"value": s.Role, "primary": true}},
		"meta":  map[string]string{"resourceType": "User", "created": stamp(s.Created), "lastModified": stamp(s.Changed), "location": base + "/Users/" + s.ID}}
	if s.External != "" {
		v["externalId"] = s.External
	}
	if s.Display != "" {
		v["displayName"], v["name"] = s.Display, map[string]string{"formatted": s.Display}
	}
	if s.Email != "" {
		v["emails"] = []any{map[string]any{"value": s.Email, "type": "work", "primary": true}}
	}
	return v
}

// scimFlag is a true or false that may come as text: Entra sends "False".
type scimFlag bool

func (b *scimFlag) UnmarshalJSON(raw []byte) error {
	switch strings.ToLower(strings.Trim(string(raw), `"`)) {
	case "true":
		*b = true
	case "false":
		*b = false
	default:
		return errors.New("true or false was expected")
	}
	return nil
}

// scimValue is one of an attribute that has several.
type scimValue struct {
	Value   string   `json:"value"`
	Type    string   `json:"type"`
	Primary scimFlag `json:"primary"`
}

// chosen is the one of several the portal keeps: of the type asked for, or
// the primary one, or the first.
func chosen(all []scimValue, of string) string {
	for _, fits := range []func(v scimValue) bool{
		func(v scimValue) bool { return of != "" && strings.EqualFold(v.Type, of) },
		func(v scimValue) bool { return bool(v.Primary) },
		func(scimValue) bool { return true },
	} {
		if at := slices.IndexFunc(all, fits); at >= 0 {
			return strings.TrimSpace(all[at].Value)
		}
	}
	return ""
}

var (
	// scimPathForm is a path of a PATCH: an attribute, perhaps with a filter
	// on its values, perhaps with a part of it (RFC 7644, figure 7).
	scimPathForm = regexp.MustCompile(`^(?:urn:[A-Za-z0-9:._-]+:)?([A-Za-z$][A-Za-z0-9$_-]*)(\[[^\]]+\])?(?:\.([A-Za-z$][A-Za-z0-9$_-]*))?$`)
	// scimClause is one comparison of a filter, the only one providers use.
	scimClause = regexp.MustCompile(`(?i)^\s*((?:urn:[a-z0-9:._-]+:)?[a-z][a-z0-9]*(?:\[type\s+eq\s+"work"\])?(?:\.[a-z]+)?)\s+eq\s+("(?:[^"\\]|\\.)*"|true|false)\s*`)
	scimAnd    = regexp.MustCompile(`(?i)^and\s+`)
	scimType   = regexp.MustCompile(`(?i)^\[\s*type\s+eq\s+"([^"]*)"\s*\]$`)
)

// set gives a person one attribute's value. Attributes the portal has no use
// for are taken and not kept.
func (s *scimPerson) set(path, op string, raw json.RawMessage) error {
	m := scimPathForm.FindStringSubmatch(path)
	if m == nil {
		return scimBad("invalidPath", "%q is no attribute's path", text.Clip(path, 80))
	}
	if strings.HasPrefix(strings.ToLower(path), "urn:") && !strings.HasPrefix(strings.ToLower(path), strings.ToLower(scimUserSchema)+":") {
		return nil // an extension's
	}
	attribute, part := strings.ToLower(m[1]), strings.ToLower(m[3])
	word := func(into *string, needed bool) error {
		v := ""
		if op != "remove" {
			if err := json.Unmarshal(raw, &v); err != nil && string(raw) != "null" {
				return scimBad("invalidValue", "%s is text", m[1])
			}
		}
		if v = strings.TrimSpace(v); v == "" && needed {
			return scimBad("invalidValue", "%s cannot be empty", m[1])
		}
		if len(v) > 255 {
			return scimBad("invalidValue", "%s is longer than 255 characters", m[1])
		}
		*into = v
		return nil
	}
	// several reads an attribute that has several values, sent whole, as one
	// of them, or as the text of one.
	several := func(into *string, of string) error {
		if op == "remove" {
			*into = ""
			return nil
		}
		if m[2] != "" && part != "" && part != "value" {
			return nil // the type or the label of a value
		}
		if kind := scimType.FindStringSubmatch(m[2]); of != "" && kind != nil && !strings.EqualFold(kind[1], of) {
			return nil // one of another type, such as a private address
		}
		var all []scimValue
		var one scimValue
		var v string
		switch {
		case json.Unmarshal(raw, &all) == nil:
			*into = chosen(all, of)
		case json.Unmarshal(raw, &v) == nil:
			*into = strings.TrimSpace(v)
		case json.Unmarshal(raw, &one) == nil:
			*into = strings.TrimSpace(one.Value)
		default:
			return scimBad("invalidValue", "%s is a list of objects with a value", m[1])
		}
		return nil
	}
	switch attribute {
	case "active":
		var on scimFlag
		if op == "remove" || json.Unmarshal(raw, &on) != nil {
			return scimBad("invalidValue", "active is true or false")
		}
		s.Active = bool(on)
	case "username":
		return word(&s.UserName, true)
	case "externalid":
		return word(&s.External, false)
	case "displayname":
		return word(&s.Display, false)
	case "emails":
		return several(&s.Email, "work")
	case "roles":
		return several(&s.Role, "")
	case "schemas", "id", "meta", "name", "password", "groups":
		// The portal's own, made of displayName, or never kept.
	}
	return nil
}

// take gives a person everything an object says, whole. The name's parts
// stand in for a displayName that is not there.
func (s *scimPerson) take(raw []byte) error {
	var body map[string]json.RawMessage
	if err := json.Unmarshal(raw, &body); err != nil || body == nil {
		return scimBad("invalidSyntax", "the body is no JSON object")
	}
	shown := false
	for _, key := range slices.Sorted(maps.Keys(body)) {
		if strings.HasPrefix(strings.ToLower(key), "urn:") && scimPathForm.FindStringSubmatch(key) == nil {
			continue // a whole extension
		}
		if err := s.set(key, "replace", body[key]); err != nil {
			return err
		}
		shown = shown || strings.EqualFold(key, "displayName")
	}
	if !shown && s.Display == "" {
		var in struct {
			Name struct{ Formatted, GivenName, FamilyName string }
		}
		json.Unmarshal(raw, &in)
		s.Display = strings.TrimSpace(in.Name.Formatted)
		if s.Display == "" {
			s.Display = strings.TrimSpace(in.Name.GivenName + " " + in.Name.FamilyName)
		}
	}
	return nil
}

// patch does the operations of a PATCH in their order.
func (s *scimPerson) patch(raw []byte) error {
	var in struct {
		Operations []struct {
			Op    string
			Path  string
			Value json.RawMessage
		}
	}
	if err := json.Unmarshal(raw, &in); err != nil || len(in.Operations) == 0 {
		return scimBad("invalidSyntax", `the body names no "Operations"`)
	}
	for _, o := range in.Operations {
		op := strings.ToLower(o.Op)
		switch {
		case op != "add" && op != "replace" && op != "remove":
			return scimBad("invalidSyntax", "an operation is add, replace or remove, not %q", text.Clip(o.Op, 20))
		case o.Path != "":
			if err := s.set(o.Path, op, o.Value); err != nil {
				return err
			}
		case op == "remove":
			return scimBad("noTarget", "a remove needs a path")
		default:
			var body map[string]json.RawMessage
			if err := json.Unmarshal(o.Value, &body); err != nil {
				return scimBad("invalidValue", "without a path the value is an object")
			}
			for _, key := range slices.Sorted(maps.Keys(body)) {
				if err := s.set(key, op, body[key]); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// scimFilter reads a filter: comparisons with eq, joined by and.
func scimFilter(filter string) (func(s scimPerson) bool, error) {
	var all []func(s scimPerson) bool
	for rest := filter; strings.TrimSpace(rest) != ""; {
		m := scimClause.FindStringSubmatch(rest)
		if m == nil {
			return nil, scimBad("invalidFilter", `a filter is such as userName eq "kim@example.com", with "and" between two`)
		}
		var want string
		if json.Unmarshal([]byte(m[2]), &want) != nil {
			want = strings.ToLower(m[2])
		}
		attribute := strings.ToLower(m[1])
		attribute = strings.TrimPrefix(attribute, strings.ToLower(scimUserSchema)+":")
		if at := strings.IndexByte(attribute, '['); at >= 0 {
			attribute = attribute[:at] + ".value"
		}
		switch attribute {
		case "username":
			all = append(all, func(s scimPerson) bool { return strings.EqualFold(s.UserName, want) })
		case "externalid":
			all = append(all, func(s scimPerson) bool { return s.External != "" && s.External == want })
		case "id":
			all = append(all, func(s scimPerson) bool { return s.ID == want })
		case "displayname":
			all = append(all, func(s scimPerson) bool { return strings.EqualFold(s.Display, want) })
		case "emails", "emails.value":
			all = append(all, func(s scimPerson) bool { return s.Email != "" && strings.EqualFold(s.Email, want) })
		case "active":
			all = append(all, func(s scimPerson) bool { return strconv.FormatBool(s.Active) == strings.ToLower(want) })
		default:
			return nil, scimBad("invalidFilter", "accounts cannot be looked for by %s", text.Clip(m[1], 60))
		}
		rest = rest[len(m[0]):]
		if strings.TrimSpace(rest) == "" {
			break
		}
		and := scimAnd.FindString(rest)
		if and == "" || strings.TrimSpace(rest[len(and):]) == "" {
			return nil, scimBad("invalidFilter", `two comparisons are joined by "and"`)
		}
		rest = rest[len(and):]
	}
	return func(s scimPerson) bool {
		return !slices.ContainsFunc(all, func(fits func(scimPerson) bool) bool { return !fits(s) })
	}, nil
}

// peopleLocked is whom a provider sees, always in the same order. Callers
// hold the lock.
func (p *Portal) peopleLocked(provider string) (accounts []*Account, people []scimPerson) {
	for _, a := range p.accounts {
		if _, ok := scimSees(a, provider); ok {
			accounts = append(accounts, a)
		}
	}
	slices.SortFunc(accounts, func(a, b *Account) int {
		if n := a.Created.Compare(b.Created); n != 0 {
			return n
		}
		return strings.Compare(a.Name, b.Name)
	})
	for _, a := range accounts {
		s, _ := scimSees(a, provider)
		people = append(people, s)
	}
	return accounts, people
}

// accountNameFor makes an account's name of what a provider calls a person:
// what stands before the @, in the letters a name can have, with a number
// behind it when it is taken. Callers hold the lock.
func (p *Portal) accountNameFor(userName string) string {
	local, _, _ := strings.Cut(strings.ToLower(userName), "@")
	name := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, local)
	name = strings.TrimRight(strings.TrimLeft(name, ".-_"), "-")
	if len(name) > 26 {
		name = name[:26]
	}
	if len(name) < 2 {
		name = "person" + name
	}
	for n := 1; ; n++ {
		try := name
		if n > 1 {
			try = name + "-" + strconv.Itoa(n)
		}
		if p.accounts[try] == nil && try != builtIn && accountName.MatchString(try) {
			return try
		}
	}
}

// scimKeep looks a person over and keeps them, as a new account when a is
// nil: all of it or nothing. Callers hold the lock.
func (p *Portal) scimKeep(v Provisioner, a *Account, was, is scimPerson) (scimPerson, error) {
	who := scimActors + v.Provider
	if is.UserName == "" {
		return is, scimBad("invalidValue", "userName is missing")
	}
	email, err := checkEmail(is.Email)
	if err != nil {
		return is, scimBad("invalidValue", "%s", err.Error())
	}
	is.Email, is.Display = email, text.Clip(is.Display, 60)
	if !v.SaysRole {
		is.Role = v.Role
		if a != nil {
			is.Role = a.Role // an administrator's to change here
		}
	} else if is.Role == "" {
		is.Role = v.Role
	}
	if given := p.roleLocked(is.Role); given.Name == "" {
		return is, scimBad("invalidValue", "there is no role called %q here", text.Clip(is.Role, 40))
	} else if (a == nil || a.Role != is.Role) && !p.roleLocked(v.Most).holds(given) {
		return is, scimBad("invalidValue", "the role %s holds more than this provider may give", is.Role)
	}
	accounts, people := p.peopleLocked(v.Provider)
	for i, other := range people {
		if accounts[i] == a {
			continue
		}
		if strings.EqualFold(other.UserName, is.UserName) || is.External != "" && other.External == is.External {
			return is, scimTaken("there is an account with that userName or externalId already")
		}
	}
	name := ""
	if a != nil {
		name = a.Name
	}
	if p.emailTaken(is.Email, name) {
		return is, scimTaken("another account here has that email address. When it is the same person's, have them connect it to this provider on their account page")
	}

	is.Changed = time.Now()
	if a == nil {
		name = p.accountNameFor(is.UserName)
		is.ID, is.Created = newSecret(12), is.Changed
		a = &Account{Name: name, Role: is.Role, Email: is.Email, Display: is.Display, Disabled: !is.Active, Created: is.Created}
		p.accounts[name] = a
		p.note(who, "Made account "+name+" for "+text.Clip(is.UserName, 120)+" with the role "+is.Role)
	} else {
		if err := p.mayChangeLocked(who, a); err != nil {
			return is, scimError{http.StatusForbidden, "", "the account's role holds more than this provider may give, so it does not change it"}
		}
		if (is.Role != a.Role || !is.Active) && !p.leavesLocked(a, is.Role, is.Active) {
			return is, scimError{http.StatusForbidden, "", errNoAdministrator.Error()}
		}
		if is.Active == a.Disabled {
			a.Disabled = !is.Active
			if a.Disabled {
				p.endSessions(name)
			}
			p.note(who, map[bool]string{true: "Turned on account ", false: "Turned off account "}[is.Active]+name)
		}
		if is.Role != a.Role {
			p.note(who, "Gave account "+name+" the role "+is.Role)
		}
		if is.Email != was.Email || is.Display != was.Display || is.UserName != was.UserName {
			p.note(who, "Changed the name or the address of account "+name)
		}
		a.Role, a.Email, a.Display = is.Role, is.Email, is.Display
	}
	a.Given = &Given{Provider: v.Provider, ID: is.ID, External: is.External, UserName: is.UserName, Changed: is.Changed}
	return is, p.saveAccounts()
}

// scimOwner is the account a provider made for whoever just signed in there
// for the first time: the one it gave the identifier it now signs them in
// with. Never by a name or an address, which can be another person's later.
// Callers hold the lock.
func (p *Portal) scimOwner(provider string, identifiers ...string) string {
	found := ""
	for name, a := range p.accounts {
		if a.Given == nil || a.Given.Provider != provider || a.Given.External == "" || !slices.Contains(identifiers, a.Given.External) {
			continue
		}
		if slices.ContainsFunc(a.SSO, func(l SSOLink) bool { return l.Provider == provider }) || found != "" {
			return ""
		}
		found = name
	}
	return found
}

func (p *Portal) webSCIM(mux *http.ServeMux) {
	answer := func(w http.ResponseWriter, r *http.Request) {
		id, from := r.PathValue("provider"), p.remote(r)
		token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		p.mu.Lock()
		v, ok := p.provisionerLocked(id)
		paused := p.throttled(from, "")
		allowed, wait := ok && bearer && sameHash(v.Hash, hostos.HashOf(token)), 0
		switch {
		case paused:
		case !allowed:
			p.sawFailure(from, "")
		default:
			wait = p.keyBusy(scimActors+id, time.Now())
		}
		p.done()
		switch {
		case paused || wait > 0:
			w.Header().Set("Retry-After", strconv.Itoa(max(wait, 60)))
			scimFail(w, scimError{http.StatusTooManyRequests, "", "too many requests or failed attempts: wait a minute"})
			return
		case !allowed:
			w.Header().Set("WWW-Authenticate", `Bearer realm="patchbreech"`)
			scimFail(w, scimError{http.StatusUnauthorized, "", "the token is not the one this portal gave this provider"})
			return
		}
		base := p.address(r) + scimPath(id)
		kind, one, _ := strings.Cut(strings.Trim(r.PathValue("what"), "/"), "/")
		status, out, err := p.scimDo(v, base, strings.ToLower(kind), one, r)
		switch {
		case err != nil:
			scimFail(w, err)
		case out == nil:
			w.WriteHeader(status)
		default:
			if status == http.StatusCreated {
				if user, ok := out.(map[string]any); ok {
					w.Header().Set("Location", base+"/Users/"+fmt.Sprint(user["id"]))
				}
			}
			scimAnswer(w, status, out)
		}
	}
	mux.HandleFunc("GET /scim/v2/{provider}/{what...}", answer)
	mux.HandleFunc("POST /scim/v2/{provider}/{what...}", answer)
	mux.HandleFunc("PUT /scim/v2/{provider}/{what...}", answer)
	mux.HandleFunc("PATCH /scim/v2/{provider}/{what...}", answer)
	mux.HandleFunc("DELETE /scim/v2/{provider}/{what...}", answer)
}

// scimDo answers one request of a provider that showed its token.
func (p *Portal) scimDo(v Provisioner, base, kind, id string, r *http.Request) (int, any, error) {
	nothing := scimError{http.StatusNotFound, "", "there is nothing here by that name"}
	unable := scimError{http.StatusNotImplemented, "", "this portal does not do that"}
	switch kind {
	case "users":
	case "groups":
		// Roles come with the person, and there are no groups.
		if r.Method == http.MethodGet && id == "" {
			return 200, scimList(nil, 1, 0), nil
		}
		if r.Method == http.MethodGet {
			return 0, nil, nothing
		}
		return 0, nil, scimError{http.StatusNotImplemented, "", "this portal keeps no groups: a person's role comes from their roles attribute, or is the one new accounts get"}
	case "serviceproviderconfig", "resourcetypes", "schemas":
		if r.Method != http.MethodGet {
			return 0, nil, unable
		}
		return scimAbout(base, kind, id)
	default:
		return 0, nil, nothing
	}

	var body []byte
	if r.Method != http.MethodGet && r.Method != http.MethodDelete {
		var err error
		if body, err = io.ReadAll(io.LimitReader(r.Body, scimMost+1)); err != nil || len(body) > scimMost {
			return 0, nil, scimBad("invalidSyntax", "the body could not be read, or is larger than a megabyte")
		}
	}
	if id == "" {
		switch r.Method {
		case http.MethodGet:
			return p.scimLook(v, base, r)
		case http.MethodPost:
			is := scimPerson{Active: true}
			if err := is.take(body); err != nil {
				return 0, nil, err
			}
			p.mu.Lock()
			defer p.done()
			is, err := p.scimKeep(v, nil, scimPerson{}, is)
			if err != nil {
				return 0, nil, err
			}
			return http.StatusCreated, is.out(base), nil
		}
		return 0, nil, unable
	}

	p.mu.Lock()
	accounts, people := p.peopleLocked(v.Provider)
	at := slices.IndexFunc(people, func(s scimPerson) bool { return s.ID == id })
	if at < 0 {
		p.done()
		return 0, nil, nothing
	}
	a, was := accounts[at], people[at]
	if r.Method == http.MethodDelete {
		p.done()
		if err := p.ChangeAccount(scimActors+v.Provider, a.Name, "delete", ""); err != nil {
			return 0, nil, scimError{http.StatusForbidden, "", err.Error()}
		}
		return http.StatusNoContent, nil, nil
	}
	defer p.done()
	is := was
	var err error
	switch r.Method {
	case http.MethodGet:
		return http.StatusOK, was.out(base), nil
	case http.MethodPut:
		// What is not sent is cleared, but for who the person is and whether
		// they may sign in.
		is.Display, is.Email, is.Role = "", "", ""
		err = is.take(body)
	case http.MethodPatch:
		err = is.patch(body)
	default:
		err = unable
	}
	if err != nil {
		return 0, nil, err
	}
	if is, err = p.scimKeep(v, a, was, is); err != nil {
		return 0, nil, err
	}
	return http.StatusOK, is.out(base), nil
}

func scimList(rows []any, start, total int) map[string]any {
	if rows == nil {
		rows = []any{}
	}
	return map[string]any{"schemas": []string{scimListSchema}, "totalResults": total, "startIndex": start, "itemsPerPage": len(rows), "Resources": rows}
}

// scimLook answers a list of accounts, narrowed by a filter and a page at a
// time (RFC 7644, section 3.4.2).
func (p *Portal) scimLook(v Provisioner, base string, r *http.Request) (int, any, error) {
	q := r.URL.Query()
	fits, err := scimFilter(q.Get("filter"))
	if err != nil {
		return 0, nil, err
	}
	number := func(name string, unsaid int) (int, error) {
		if q.Get(name) == "" {
			return unsaid, nil
		}
		n, err := strconv.Atoi(q.Get(name))
		if err != nil {
			return 0, scimBad("invalidValue", "%s is a whole number", name)
		}
		return n, nil
	}
	start, err := number("startIndex", 1)
	if err != nil {
		return 0, nil, err
	}
	count, err := number("count", scimPage)
	if err != nil {
		return 0, nil, err
	}
	start, count = max(start, 1), min(max(count, 0), scimPage)
	p.mu.Lock()
	_, people := p.peopleLocked(v.Provider)
	p.done()
	var rows []any
	total := 0
	for _, s := range people {
		if !fits(s) {
			continue
		}
		if total++; total >= start && len(rows) < count {
			rows = append(rows, s.out(base))
		}
	}
	return http.StatusOK, scimList(rows, start, total), nil
}

// scimAbout is what the portal says it can do (RFC 7643, sections 5 to 7).
func scimAbout(base, kind, id string) (int, any, error) {
	not := map[string]bool{"supported": false}
	resource := map[string]any{"schemas": []string{"urn:ietf:params:scim:schemas:core:2.0:ResourceType"}, "id": "User", "name": "User", "endpoint": "/Users",
		"description": "Account", "schema": scimUserSchema, "meta": map[string]string{"resourceType": "ResourceType", "location": base + "/ResourceTypes/User"}}
	attribute := func(name, kind, about string, more map[string]any) map[string]any {
		a := map[string]any{"name": name, "type": kind, "description": about, "multiValued": false, "required": false, "caseExact": false, "mutability": "readWrite", "returned": "default", "uniqueness": "none"}
		for k, v := range more {
			a[k] = v
		}
		return a
	}
	value := attribute("value", "string", "The value.", nil)
	schema := map[string]any{"id": scimUserSchema, "name": "User", "description": "An account of the portal",
		"meta": map[string]string{"resourceType": "Schema", "location": base + "/Schemas/" + scimUserSchema},
		"attributes": []any{
			attribute("userName", "string", "What the provider calls the person.", map[string]any{"required": true, "uniqueness": "server"}),
			attribute("externalId", "string", "The provider's identifier for the person: the one it signs them in with.", map[string]any{"caseExact": true}),
			attribute("displayName", "string", "The name the portal shows.", nil),
			attribute("active", "boolean", "Whether the person may sign in.", nil),
			attribute("emails", "complex", "Where mail for the person goes. One is kept: the work one, or the primary, or the first.", map[string]any{"multiValued": true, "subAttributes": []any{value}}),
			attribute("roles", "complex", "The name of the person's role here, where the provider may say it.", map[string]any{"multiValued": true, "subAttributes": []any{value}}),
		}}
	switch kind {
	case "serviceproviderconfig":
		return http.StatusOK, map[string]any{"schemas": []string{"urn:ietf:params:scim:schemas:core:2.0:ServiceProviderConfig"},
			"patch": map[string]bool{"supported": true}, "bulk": map[string]any{"supported": false, "maxOperations": 0, "maxPayloadSize": 0},
			"filter": map[string]any{"supported": true, "maxResults": scimPage}, "changePassword": not, "sort": not, "etag": not,
			"authenticationSchemes": []any{map[string]any{"type": "oauthbearertoken", "name": "Bearer token", "description": "The token the portal showed when the provider was let make accounts.", "primary": true}},
			"meta":                  map[string]string{"resourceType": "ServiceProviderConfig", "location": base + "/ServiceProviderConfig"}}, nil
	case "resourcetypes":
		switch id {
		case "":
			return http.StatusOK, scimList([]any{resource}, 1, 1), nil
		case "User":
			return http.StatusOK, resource, nil
		}
	case "schemas":
		switch id {
		case "":
			return http.StatusOK, scimList([]any{schema}, 1, 1), nil
		case scimUserSchema:
			return http.StatusOK, schema, nil
		}
	}
	return 0, nil, scimError{http.StatusNotFound, "", "there is nothing here by that name"}
}
