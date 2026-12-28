// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sort"
	"time"
)

// What the Accounts, Roles and Sign-in providers pages do, for a program.
// Each asks for the permission its page asks for and is held to what the
// account the key is of could do on the page: nobody gives a role that
// holds more than their own, changes an account above their own, or takes
// the last administrator away. None of it is one device's, so a key that
// is for some devices only is refused all of it.

// apiAccount is an account as the API gives it. Nothing a sign-in is made
// of is in it: no password, no hash, no second factor's key, no API key.
type apiAccount struct {
	Name    string `json:"name"`
	Role    string `json:"role"`
	Email   string `json:"email,omitempty"`
	Display string `json:"display,omitempty"`
	// Off says it may not sign in. SecondFactor says a code is asked for as
	// well as the password, and SignsInThrough names the sign-in providers
	// it is connected to, by their IDs.
	Off            bool     `json:"off"`
	SecondFactor   bool     `json:"second_factor"`
	SignsInThrough []string `json:"signs_in_through"`
	// KeptBy is the ID of the sign-in provider that made the account or
	// keeps it, when one does.
	KeptBy  string    `json:"kept_by,omitempty"`
	Keys    int       `json:"keys"`
	Created time.Time `json:"created"`
	// Self says it is the account this key is of, and Mine that the key's
	// account may change it: its role holds no more than that account's.
	Self bool `json:"self"`
	Mine bool `json:"mine"`
}

// apiAccountIn is an account to make.
type apiAccountIn struct {
	Name     string `json:"name"`
	Role     string `json:"role"`
	Password string `json:"password"`
	Email    string `json:"email"`
}

// apiValueIn is the one value a change takes: a role's name or an address.
type apiValueIn struct {
	Value string `json:"value"`
}

// apiSignedOut says how many browsers have to sign in again.
type apiSignedOut struct {
	Browsers int `json:"browsers"`
}

// apiPasswordIn is a new password.
type apiPasswordIn struct {
	Password string `json:"password"`
}

// apiRole is a role as the API gives it: what it holds, whether it is part
// of the program, and how many accounts have it.
type apiRole struct {
	Name     string            `json:"name"`
	About    string            `json:"about,omitempty"`
	Grants   map[string]string `json:"grants"`
	BuiltIn  bool              `json:"built_in"`
	Accounts int               `json:"accounts"`
}

// apiRoleIn is a role to make or to replace.
type apiRoleIn struct {
	Name   string            `json:"name"`
	About  string            `json:"about"`
	Grants map[string]string `json:"grants"`
}

// apiProvider is a sign-in provider. secret is the NAME of the file, in
// the portal's folder of secrets, that holds an OpenID Connect client
// secret: the secret itself is never sent to the portal or by it.
type apiProvider struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Off      bool   `json:"off"`
	Issuer   string `json:"issuer,omitempty"`
	Client   string `json:"client,omitempty"`
	Secret   string `json:"secret,omitempty"`
	Metadata string `json:"metadata,omitempty"`
	SignOut  bool   `json:"sign_out,omitempty"`
	// These four are set by their own request (ssogroups.go) and ignored
	// here.
	Create bool   `json:"create,omitempty"`
	Claim  string `json:"groups_claim,omitempty"`
	Table  string `json:"group_roles,omitempty"`
	Admins bool   `json:"group_administrators,omitempty"`
}

// accountChanges are the changes of an account that take one value or none.
var accountChanges = []string{"role", "email", "disable", "enable", "sign-out", "second-factor-off", "sso-off"}

// apiPeople registers those requests.
func (p *Portal) apiPeople(handle func(pattern, area, level string, h func(r *http.Request, v apiView) (any, int, error))) {
	whole := func(v apiView) *refusal { return v.fleetWide("this is kept for the whole portal") }

	account := func(a *Account, me string, mine Role) apiAccount {
		out := apiAccount{Name: a.Name, Role: a.Role, Email: a.Email, Display: a.Display, Off: a.Disabled, SecondFactor: a.SecondFactor,
			SignsInThrough: []string{}, Keys: len(a.Keys), Created: a.Created, Self: a.Name == me, Mine: mine.holds(p.roleLocked(a.Role))}
		for _, link := range a.SSO {
			out.SignsInThrough = append(out.SignsInThrough, link.Provider)
		}
		if a.Given != nil {
			out.KeptBy = a.Given.Provider
		}
		return out
	}
	accounts := func(me string) []apiAccount {
		p.mu.Lock()
		defer p.done()
		mine := p.holderLocked(me)
		out := make([]apiAccount, 0, len(p.accounts))
		for _, a := range p.accounts {
			out = append(out, account(a, me, mine))
		}
		sort.Slice(out, func(a, b int) bool { return out[a].Name < out[b].Name })
		return out
	}
	one := func(me, name string) (apiAccount, bool) {
		all := accounts(me)
		at := slices.IndexFunc(all, func(a apiAccount) bool { return a.Name == name })
		if at < 0 {
			return apiAccount{}, false
		}
		return all[at], true
	}

	handle("GET /api/v2/accounts", areaAccounts, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		return paged(r, accounts(actor(r)))
	})
	handle("POST /api/v2/accounts", areaAccounts, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		var in apiAccountIn
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			return nil, 0, errors.New(`send a JSON object, such as {"name": "kim", "role": "viewer", "password": "...", "email": "kim@example.com"}`)
		}
		if err := p.AddAccount(actor(r), in.Name, in.Role, in.Password, in.Email); err != nil {
			return nil, 0, err
		}
		made, _ := one(actor(r), in.Name)
		return made, http.StatusCreated, nil
	})
	handle("POST /api/v2/accounts/{name}/{change}", areaAccounts, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		name, change := r.PathValue("name"), r.PathValue("change")
		if !slices.Contains(accountChanges, change) {
			return nil, 0, errors.New("an account's change is one of: role, email, disable, enable, sign-out, second-factor-off, sso-off. Its password is set with PUT /api/v2/accounts/{name}/password")
		}
		if _, ok := one(actor(r), name); !ok {
			return nil, http.StatusNotFound, errNoSuchThing
		}
		var in apiValueIn
		if change == "role" || change == "email" {
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil || change == "role" && in.Value == "" {
				return nil, 0, errors.New(`send the ` + change + ` as text in a JSON object, such as {"value": "..."}`)
			}
		}
		if err := ownElsewhere(actor(r), name, change); err != nil {
			return nil, 0, err
		}
		if err := p.ChangeAccount(actor(r), name, change, in.Value); err != nil {
			return nil, 0, err
		}
		after, _ := one(actor(r), name)
		return after, 0, nil
	})
	handle("POST /api/v2/accounts/sign-out", areaAccounts, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		return apiSignedOut{p.SignOutEverybody(actor(r), nil)}, 0, nil
	})
	handle("PUT /api/v2/accounts/{name}/password", areaAccounts, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		name := r.PathValue("name")
		if _, ok := one(actor(r), name); !ok {
			return nil, http.StatusNotFound, errNoSuchThing
		}
		var in apiPasswordIn
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			return nil, 0, errors.New(`send the password in a JSON object, such as {"password": "..."}`)
		}
		if err := ownElsewhere(actor(r), name, "password"); err != nil {
			return nil, 0, err
		}
		// Every session of the account ends with its old password.
		if err := p.ChangeAccount(actor(r), name, "password", in.Password); err != nil {
			return nil, 0, err
		}
		after, _ := one(actor(r), name)
		return after, 0, nil
	})
	handle("DELETE /api/v2/accounts/{name}", areaAccounts, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		name := r.PathValue("name")
		if _, ok := one(actor(r), name); !ok {
			return nil, http.StatusNotFound, errNoSuchThing
		}
		if err := p.ChangeAccount(actor(r), name, "delete", ""); err != nil {
			return nil, 0, err
		}
		return apiDeleted{ID: name, Did: "deleted, with its keys, its views and its reports"}, 0, nil
	})

	roles := func() []apiRole {
		all := p.Roles()
		have := map[string]int{}
		p.mu.Lock()
		for _, a := range p.accounts {
			have[a.Role]++
		}
		p.done()
		out := make([]apiRole, 0, len(all))
		for _, role := range all {
			grants := map[string]string{}
			for _, a := range areas {
				if l := roleLevel(role, a.ID); l != "" {
					grants[a.ID] = l
				}
			}
			out = append(out, apiRole{Name: role.Name, About: role.About, Grants: grants, BuiltIn: role.BuiltIn, Accounts: have[role.Name]})
		}
		return out
	}
	role := func(name string) (apiRole, bool) {
		all := roles()
		at := slices.IndexFunc(all, func(r apiRole) bool { return r.Name == name })
		if at < 0 {
			return apiRole{}, false
		}
		return all[at], true
	}
	handle("GET /api/v2/roles", areaAccounts, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		return roles(), 0, nil
	})
	handle("POST /api/v2/roles", areaAccounts, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		var in apiRoleIn
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			return nil, 0, errors.New(`send a JSON object, such as {"name": "auditor", "about": "reads everything", "grants": {"devices": "read", "activity": "read"}}`)
		}
		if err := p.SaveRole(actor(r), true, in.Name, in.About, in.Grants); err != nil {
			return nil, 0, err
		}
		made, _ := role(in.Name)
		return made, http.StatusCreated, nil
	})
	handle("PUT /api/v2/roles/{name}", areaAccounts, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		name := r.PathValue("name")
		if _, ok := role(name); !ok {
			return nil, http.StatusNotFound, errNoSuchThing
		}
		var in apiRoleIn
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			return nil, 0, errors.New(`send the whole role as a JSON object, such as {"about": "reads everything", "grants": {"devices": "read"}}`)
		}
		if err := p.SaveRole(actor(r), false, name, in.About, in.Grants); err != nil {
			return nil, 0, err
		}
		after, _ := role(name)
		return after, 0, nil
	})
	// The accounts that have a role are given another in the same step,
	// which move_to names.
	handle("DELETE /api/v2/roles/{name}", areaAccounts, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		name := r.PathValue("name")
		if _, ok := role(name); !ok {
			return nil, http.StatusNotFound, errNoSuchThing
		}
		if err := p.DeleteRole(actor(r), name, r.URL.Query().Get("move_to")); err != nil {
			return nil, 0, err
		}
		return apiDeleted{ID: name, Did: "deleted"}, 0, nil
	})

	providers := func() []apiProvider {
		all := p.ProviderList()
		out := make([]apiProvider, 0, len(all))
		for _, v := range all {
			out = append(out, apiProvider(v))
		}
		return out
	}
	provider := func(id string) (apiProvider, bool) {
		all := providers()
		at := slices.IndexFunc(all, func(v apiProvider) bool { return v.ID == id })
		if at < 0 {
			return apiProvider{}, false
		}
		return all[at], true
	}
	const providerExample = `{"id": "okta", "name": "Okta", "kind": "oidc", "issuer": "https://login.example.com", "client": "0oa...", "secret": "okta"}`
	handle("GET /api/v2/sign-in-providers", areaSettings, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		return providers(), 0, nil
	})
	handle("POST /api/v2/sign-in-providers", areaSettings, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		var in apiProvider
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			return nil, 0, errors.New("send a JSON object, such as " + providerExample)
		}
		if err := p.SaveProvider(actor(r), SSOProvider(in), true); err != nil {
			return nil, 0, err
		}
		made, _ := provider(in.ID)
		return made, http.StatusCreated, nil
	})
	handle("PUT /api/v2/sign-in-providers/{id}", areaSettings, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		was, ok := provider(r.PathValue("id"))
		if !ok {
			return nil, http.StatusNotFound, errNoSuchThing
		}
		var in apiProvider
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			return nil, 0, errors.New("send the whole provider as a JSON object, such as " + providerExample)
		}
		// Its ID is in the address, and its kind never changes.
		in.ID = was.ID
		if in.Kind == "" {
			in.Kind = was.Kind
		}
		if err := p.SaveProvider(actor(r), SSOProvider(in), false); err != nil {
			return nil, 0, err
		}
		after, _ := provider(was.ID)
		return after, 0, nil
	})
	handle("DELETE /api/v2/sign-in-providers/{id}", areaSettings, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		id := r.PathValue("id")
		if _, ok := provider(id); !ok {
			return nil, http.StatusNotFound, errNoSuchThing
		}
		if err := p.DeleteProvider(actor(r), id); err != nil {
			return nil, 0, err
		}
		return apiDeleted{ID: id, Did: "removed, with every account's connection to it"}, 0, nil
	})
}
