// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// Signing out at the provider too (OpenID Connect RP-Initiated Logout 1.0),
// for a provider whose row asks for it. The portal's own session ends
// first, whatever the provider then does.
//
// The provider is handed the ID token it gave, as a hint of whose session
// is meant: without it the provider must not send the browser back
// (section 3). The token is kept in memory alone, so after a restart of the
// portal the provider asks the person and shows a page of its own.
//
// SAML single logout is not built: a logout request has to be signed (SAML
// Profiles 2.0, section 4.4), for which the portal has no signing key, and
// a provider's own logout requests would have to be taken as well.

// idTokenMost is the longest ID token kept: it goes back to the provider in
// an address, which has a limit.
const idTokenMost = 8 << 10

// keepHintLocked keeps the ID token of a new session, and forgets those of
// sessions that are over. Callers hold the lock.
func (p *Portal) keepHintLocked(session, idToken string) {
	for k := range p.hints {
		if p.sessions[k] == nil {
			delete(p.hints, k)
		}
	}
	if idToken == "" || len(idToken) > idTokenMost {
		return
	}
	if p.hints == nil {
		p.hints = map[string]string{}
	}
	p.hints[session] = idToken
}

// signOutAt is the provider a session is to be signed out of as well, when
// its row asks for it.
func (p *Portal) signOutAt(through string) (SSOProvider, bool) {
	for _, v := range p.ProviderList() {
		if through != "" && v.Name == through && v.Kind == kindOIDC && v.SignOut {
			return v, true
		}
	}
	return SSOProvider{}, false
}

// signOutAddress is where the browser goes to end its session at the
// provider, which sends it back to the sign-in page.
func (p *Portal) signOutAddress(r *http.Request, v SSOProvider, hint string) (string, error) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	provider, err := p.oidcDiscover(ctx, v)
	if err != nil {
		return "", err
	}
	if provider.EndSession == "" {
		return "", errors.New("the provider offers no address to sign out at")
	}
	at, err := ssoAddress(provider.EndSession)
	if err != nil {
		return "", errors.New("the provider's sign-out address " + err.Error())
	}
	q := at.Query()
	q.Set("client_id", v.Client)
	q.Set("post_logout_redirect_uri", p.address(r)+"/login")
	if hint != "" {
		q.Set("id_token_hint", hint)
	}
	at.RawQuery = q.Encode()
	return at.String(), nil
}

// signedOut answers a browser whose session the portal has just ended: on
// to the sign-in page, by way of the provider when it asks for that.
func (p *Portal) signedOut(w http.ResponseWriter, r *http.Request, through, hint string) {
	v, ok := p.signOutAt(through)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	to, err := p.signOutAddress(r, v, hint)
	if err != nil {
		logs.Logf("error", "Could not sign out at the provider", "through", v.Name, "why", err.Error())
		p.ssoSaid(w, r, http.StatusBadGateway, "You are signed out of this portal, but not of "+v.Name+": "+err.Error()+". Sign out at "+v.Name+" itself.", false)
		return
	}
	p.ssoOnward(w, r, to, "You are signed out of this portal. Now signing you out of "+v.Name+".", "Sign out of "+v.Name)
}
