// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
)

// scimShown is a token on the one page that shows it.
type scimShown struct{ Name, Address, Token string }

// provisions says whether a provider is let make accounts.
func (p *Portal) provisions(id string) bool {
	p.mu.Lock()
	defer p.done()
	_, ok := p.provisionerLocked(id)
	return ok
}

// madeByLocked counts the accounts a provider made or keeps. Callers hold
// the lock.
func (p *Portal) madeByLocked(id string) int {
	n := 0
	for _, a := range p.accounts {
		if a.Given != nil && a.Given.Provider == id {
			n++
		}
	}
	return n
}

// idTokenObject is the object identifier of a token idTokenSubject has
// checked, when it is Microsoft Entra's: the one that is the same in every
// application of a tenant, which "sub" is not, and which Entra gives as a
// person's externalId. Another provider's "oid" is its own affair and is not
// read.
func idTokenObject(token, issuer string) string {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return ""
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	var claims struct{ Oid, Tid string }
	if err != nil || json.Unmarshal(raw, &claims) != nil || claims.Tid == "" || !strings.Contains(issuer, "/"+claims.Tid+"/") {
		return ""
	}
	return claims.Oid
}

// webProvisioning serves the two forms of the Sign-in providers page that
// let a provider make accounts. show draws the page with the token on it.
func (p *Portal) webProvisioning(mux *http.ServeMux, show func(w http.ResponseWriter, r *http.Request, s *session, fresh *scimShown, problem string, status int)) {
	mux.HandleFunc("POST /settings/sign-in/{id}/accounts", p.signedIn(areaAccounts, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		id := r.PathValue("id")
		v, ok := p.provider(id)
		if !ok {
			http.NotFound(w, r)
			return
		}
		token, err := p.SetProvisioning(actor(r), id, r.PostFormValue("role"), r.PostFormValue("says_role") != "", r.PostFormValue("fresh") != "")
		switch {
		case err != nil:
			show(w, r, s, nil, capital(err.Error())+".", http.StatusBadRequest)
		case token != "":
			show(w, r, s, &scimShown{v.Name, p.address(r) + scimPath(id), token}, "", http.StatusOK)
		default:
			http.Redirect(w, r, "/settings/sign-in?saved=accounts", http.StatusSeeOther)
		}
	}))
	mux.HandleFunc("POST /settings/sign-in/{id}/accounts/stop", p.signedIn(areaAccounts, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		if err := p.EndProvisioning(actor(r), r.PathValue("id")); err != nil {
			http.NotFound(w, r)
			return
		}
		http.Redirect(w, r, "/settings/sign-in?saved=accounts-off", http.StatusSeeOther)
	}))
}

// apiProvisioning is a provider's leave to make accounts, as the API gives
// it. The token is in the one answer that made it.
type apiProvisioning struct {
	ID       string    `json:"id"`
	Address  string    `json:"address"`
	Role     string    `json:"role"`
	SaysRole bool      `json:"says_role"`
	Accounts int       `json:"accounts"`
	By       string    `json:"by"`
	Made     time.Time `json:"made"`
	Token    string    `json:"token,omitempty"`
}

type apiProvisioningIn struct {
	Role     string `json:"role"`
	SaysRole bool   `json:"says_role"`
	NewToken bool   `json:"new_token"`
}

// apiProvision registers the requests for accounts from a provider.
func (p *Portal) apiProvision(handle func(pattern, area, level string, h func(r *http.Request, v apiView) (any, int, error))) {
	whole := func(v apiView) *refusal { return v.fleetWide("this is kept for the whole portal") }
	stands := func(r *http.Request, id string) (apiProvisioning, bool) {
		p.mu.Lock()
		defer p.done()
		v, ok := p.provisionerLocked(id)
		return apiProvisioning{ID: id, Address: p.address(r) + scimPath(id), Role: v.Role, SaysRole: v.SaysRole, Accounts: p.madeByLocked(id), By: v.By, Made: v.Made.UTC()}, ok
	}
	known := func(id string) bool {
		return slices.ContainsFunc(p.ProviderList(), func(v SSOProvider) bool { return v.ID == id })
	}
	handle("GET /api/v2/sign-in-providers/{id}/accounts", areaAccounts, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		out, ok := stands(r, r.PathValue("id"))
		if !ok {
			return nil, http.StatusNotFound, errNoSuchThing
		}
		return out, 0, nil
	})
	handle("PUT /api/v2/sign-in-providers/{id}/accounts", areaAccounts, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		id := r.PathValue("id")
		if !known(id) {
			return nil, http.StatusNotFound, errNoSuchThing
		}
		var in apiProvisioningIn
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			return nil, 0, errors.New(`send a JSON object, such as {"role": "viewer", "says_role": false}`)
		}
		token, err := p.SetProvisioning(actor(r), id, in.Role, in.SaysRole, in.NewToken)
		if err != nil {
			return nil, 0, err
		}
		out, _ := stands(r, id)
		out.Token = token
		return out, 0, nil
	})
	handle("DELETE /api/v2/sign-in-providers/{id}/accounts", areaAccounts, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		id := r.PathValue("id")
		if p.EndProvisioning(actor(r), id) != nil {
			return nil, http.StatusNotFound, errNoSuchThing
		}
		return apiDeleted{ID: id, Did: "makes accounts no more; those it made stay"}, 0, nil
	})
}
