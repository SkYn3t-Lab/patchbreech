// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Single sign-on: a person signs in to the portal by signing in to their
// organization's identity provider, through OpenID Connect's authorization
// code flow (OpenID Connect Core 1.0, section 3.1) with a proof key
// (RFC 7636).
//
// The provider's address, the portal's client ID there and the name on the
// button are settings. The client secret is not: it is given in a file when
// the portal starts (--sso-secret-file).
//
// An account is known by the provider's own identifier for the person, the
// "sub" of the ID token, which the provider never gives to anybody else.
// It is never known by an email address: a provider does not promise that
// an address is the person's own, or that it stays theirs. So a person
// connects their account once, from their account page, while signed in.

// ssoWait is how long a person has to sign in at the provider.
const ssoWait = 10 * time.Minute

// ssoMostWaiting is how many sign-ins may be under way at once. Anybody can
// start one, so there has to be an end to what the portal keeps for them.
const ssoMostWaiting = 2000

// ssoSkew is how far the provider's clock and the portal's may differ.
const ssoSkew = time.Minute

// ssoWaiting is one sign-in that has gone to the provider and not come back.
type ssoWaiting struct {
	// Binder is the hash of a cookie given to the browser that started, so
	// that an answer is taken only from that browser.
	Binder          string
	Nonce, Verifier string
	// Redirect is where the provider was asked to send the browser back.
	Redirect string
	// Issuer and Client are the provider and the portal's name there when
	// the sign-in started. A change of either ends it.
	Issuer, Client string
	// Account is the account that is being connected. It is empty for a
	// sign-in.
	Account string
	Expires time.Time
}

// ssoProvider is what a provider says about itself.
type ssoProvider struct {
	Issuer    string
	Authorize string
	Token     string
	Keys      string
	// Basic says the portal gives its secret in the request's header, which
	// is what a provider expects unless it says otherwise.
	Basic   bool
	fetched time.Time
}

// ssoState is what the portal keeps for single sign-on while it runs. None
// of it outlives a restart: a sign-in under way is started again.
type ssoState struct {
	mu       sync.Mutex
	secret   string
	waiting  map[string]*ssoWaiting
	provider *ssoProvider
	keys     map[string]*rsa.PublicKey
	keysOf   string
	keysAt   time.Time
}

var ssoClient = &http.Client{
	Timeout: 15 * time.Second,
	// A provider's answer is taken from where it was asked for, and from
	// nowhere it points to.
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// loopback says whether a host is this same machine.
func loopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// ssoAddress checks an address the portal is to speak to a provider at: it
// is protected by TLS, unless the provider is on this same machine.
func ssoAddress(s string) (*url.URL, error) {
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" {
		return nil, errors.New("is not an address")
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && loopback(u.Hostname())) {
		return nil, errors.New("does not begin with https://")
	}
	return u, nil
}

// checkSSOIssuer is a provider's address as it is kept: exactly as the
// provider gives it, because the two are compared letter for letter.
func checkSSOIssuer(s string) (string, error) {
	u, err := ssoAddress(s)
	if err != nil || u.RawQuery != "" || len(s) > 255 {
		return "", fmt.Errorf("Give the provider's issuer address as the provider shows it, beginning with https://, such as https://example.okta.com.")
	}
	return s, nil
}

// checkSSOClient is the portal's client ID at the provider as it is kept.
func checkSSOClient(s string) (string, error) {
	if len(s) > 255 {
		return "", fmt.Errorf("That is longer than any client ID.")
	}
	for _, r := range s {
		if r <= ' ' || r == 0x7f {
			return "", fmt.Errorf("A client ID holds no space, line break or control character.")
		}
	}
	return s, nil
}

// checkSSOName is the name on the sign-in button as it is kept.
func checkSSOName(s string) (string, error) {
	if len(s) > 40 {
		return "", fmt.Errorf("Give a name of at most 40 characters, such as Okta.")
	}
	for _, r := range s {
		if r < ' ' || r == 0x7f {
			return "", fmt.Errorf("A name holds no line break or control character.")
		}
	}
	return s, nil
}

// ssoSetup is single sign-on as it is set up: the provider, the portal's
// client ID there and the name on the button. on says a person can use it,
// which takes all of the provider's address, the client ID and the secret.
func (p *Portal) ssoSetup() (issuer, client, name string, on bool) {
	cfg := p.Cfg()
	name = cfg.SSOName
	if name == "" {
		name = "single sign-on"
	}
	p.sso.mu.Lock()
	secret := p.sso.secret
	p.sso.mu.Unlock()
	return cfg.SSOIssuer, cfg.SSOClient, name, cfg.SSOIssuer != "" && cfg.SSOClient != "" && secret != ""
}

// ssoButton is the name on the sign-in page's button, or nothing when
// single sign-on is not on.
func (p *Portal) ssoButton() string {
	if _, _, name, on := p.ssoSetup(); on {
		return name
	}
	return ""
}

// ssoMissing says what single sign-on still lacks, for the Settings page,
// or nothing when it is on or was never begun.
func (p *Portal) ssoMissing() string {
	issuer, client, _, on := p.ssoSetup()
	p.sso.mu.Lock()
	secret := p.sso.secret
	p.sso.mu.Unlock()
	switch {
	case on:
		return "Single sign-on is on: the sign-in page offers it, and each person connects their account to it on their own account page. At the provider, the portal's sign-in redirect address is this portal's own address followed by /login/sso/back."
	case issuer == "" && client == "" && secret == "":
		return ""
	case secret == "":
		return "Single sign-on is off: the portal was started without the client secret. Start it with --sso-secret-file."
	case issuer == "":
		return "Single sign-on is off: the provider's address is not set."
	}
	return "Single sign-on is off: the client ID is not set."
}

// ssoFetch asks a provider for a document and reads it.
func ssoFetch(ctx context.Context, req *http.Request, into any) (int, error) {
	req.Header.Set("Accept", "application/json")
	res, err := ssoClient.Do(req.WithContext(ctx))
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return res.StatusCode, err
	}
	if err := json.Unmarshal(body, into); err != nil {
		return res.StatusCode, fmt.Errorf("it answered %d with what is not a JSON document", res.StatusCode)
	}
	return res.StatusCode, nil
}

// ssoDiscover is what the provider at an address says about itself
// (OpenID Connect Discovery 1.0, section 4), kept for an hour.
func (p *Portal) ssoDiscover(ctx context.Context, issuer string) (*ssoProvider, error) {
	p.sso.mu.Lock()
	known := p.sso.provider
	p.sso.mu.Unlock()
	if known != nil && known.Issuer == issuer && time.Since(known.fetched) < time.Hour {
		return known, nil
	}
	at := strings.TrimSuffix(issuer, "/") + "/.well-known/openid-configuration"
	if _, err := ssoAddress(at); err != nil {
		return nil, errors.New("the provider's address " + err.Error())
	}
	req, err := http.NewRequest(http.MethodGet, at, nil)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Issuer    string   `json:"issuer"`
		Authorize string   `json:"authorization_endpoint"`
		Token     string   `json:"token_endpoint"`
		Keys      string   `json:"jwks_uri"`
		Methods   []string `json:"token_endpoint_auth_methods_supported"`
	}
	status, err := ssoFetch(ctx, req, &doc)
	switch {
	case err != nil:
		return nil, fmt.Errorf("the provider's own description could not be read from %s: %w", at, err)
	case status != http.StatusOK:
		return nil, fmt.Errorf("the provider's own description was asked for at %s, which answered %d: check the provider's address on the Settings page", at, status)
	case doc.Issuer != issuer:
		// The two are identical, or nothing the document says is used.
		return nil, fmt.Errorf("the provider at %s says its issuer address is %q: put exactly that on the Settings page", at, clip(doc.Issuer, 255))
	}
	found := &ssoProvider{Issuer: issuer, Authorize: doc.Authorize, Token: doc.Token, Keys: doc.Keys, Basic: len(doc.Methods) == 0, fetched: time.Now()}
	for _, m := range doc.Methods {
		found.Basic = found.Basic || m == "client_secret_basic"
	}
	for what, address := range map[string]string{"sign-in": doc.Authorize, "token": doc.Token, "keys": doc.Keys} {
		if _, err := ssoAddress(address); err != nil {
			return nil, fmt.Errorf("the provider's %s address %s", what, err.Error())
		}
	}
	p.sso.mu.Lock()
	p.sso.provider = found
	p.sso.mu.Unlock()
	return found, nil
}

// ssoKey is the provider's key with an ID, which an ID token names as the
// one that signed it. The keys are read again when a token names one that
// is not among them, because a provider changes its keys, and no more
// often than once a minute.
func (p *Portal) ssoKey(ctx context.Context, provider *ssoProvider, kid string) (*rsa.PublicKey, error) {
	pick := func() (*rsa.PublicKey, bool) {
		if p.sso.keysOf != provider.Keys {
			return nil, false
		}
		if k := p.sso.keys[kid]; k != nil {
			return k, true
		}
		if kid == "" && len(p.sso.keys) == 1 {
			for _, k := range p.sso.keys {
				return k, true
			}
		}
		return nil, false
	}
	p.sso.mu.Lock()
	k, ok := pick()
	fresh := p.sso.keysOf == provider.Keys && time.Since(p.sso.keysAt) < time.Minute
	p.sso.mu.Unlock()
	if ok {
		return k, nil
	}
	if fresh {
		return nil, errors.New("the ID token is signed with a key the provider does not list")
	}
	req, err := http.NewRequest(http.MethodGet, provider.Keys, nil)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Keys []struct {
			Kty string `json:"kty"`
			Use string `json:"use"`
			Kid string `json:"kid"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if status, err := ssoFetch(ctx, req, &doc); err != nil || status != http.StatusOK {
		return nil, fmt.Errorf("the provider's keys could not be read (answer %d): %v", status, err)
	}
	keys := map[string]*rsa.PublicKey{}
	for _, j := range doc.Keys {
		if j.Kty != "RSA" || j.Use != "" && j.Use != "sig" {
			continue
		}
		n, errN := base64.RawURLEncoding.DecodeString(j.N)
		e, errE := base64.RawURLEncoding.DecodeString(j.E)
		if errN != nil || errE != nil || len(e) == 0 || len(e) > 4 {
			continue
		}
		key := &rsa.PublicKey{N: new(big.Int).SetBytes(n)}
		for _, b := range e {
			key.E = key.E<<8 | int(b)
		}
		// A key shorter than this is no protection.
		if key.N.BitLen() < 2048 || key.E < 3 {
			continue
		}
		keys[j.Kid] = key
	}
	p.sso.mu.Lock()
	defer p.sso.mu.Unlock()
	p.sso.keys, p.sso.keysOf, p.sso.keysAt = keys, provider.Keys, time.Now()
	if k, ok := pick(); ok {
		return k, nil
	}
	return nil, errors.New("the ID token is signed with a key the provider does not list")
}

// idTokenSubject checks an ID token as OpenID Connect Core 1.0 section
// 3.1.3.7 says a client must, and returns who it is about: the "sub".
func idTokenSubject(token, issuer, client, nonce string, key func(kid string) (*rsa.PublicKey, error), now time.Time) (string, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return "", errors.New("the ID token is not a signed token")
	}
	var head struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	var claims struct {
		Iss   string          `json:"iss"`
		Sub   string          `json:"sub"`
		Aud   json.RawMessage `json:"aud"`
		Azp   string          `json:"azp"`
		Exp   float64         `json:"exp"`
		Nbf   float64         `json:"nbf"`
		Nonce string          `json:"nonce"`
	}
	raw := make([][]byte, 3)
	for i, part := range parts {
		b, err := base64.RawURLEncoding.DecodeString(part)
		if err != nil {
			return "", errors.New("the ID token is not a signed token")
		}
		raw[i] = b
	}
	if json.Unmarshal(raw[0], &head) != nil || json.Unmarshal(raw[1], &claims) != nil {
		return "", errors.New("the ID token is not a signed token")
	}
	// One way of signing is taken, the one every provider offers. A token
	// that names another, "none" among them, is refused before any key is
	// looked for.
	if head.Alg != "RS256" {
		return "", fmt.Errorf("the ID token is signed with %q, and the portal takes RS256 alone", clip(head.Alg, 20))
	}
	k, err := key(head.Kid)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if rsa.VerifyPKCS1v15(k, crypto.SHA256, sum[:], raw[2]) != nil {
		return "", errors.New("the ID token's signature is not the provider's")
	}
	if claims.Iss != issuer {
		return "", fmt.Errorf("the ID token is from %q and not from the provider on the Settings page", clip(claims.Iss, 255))
	}
	var one string
	var many []string
	if json.Unmarshal(claims.Aud, &one) == nil {
		many = []string{one}
	} else if json.Unmarshal(claims.Aud, &many) != nil {
		return "", errors.New("the ID token does not say whom it is for")
	}
	// It is for this portal, and for nobody the portal does not know.
	if len(many) != 1 || many[0] != client || claims.Azp != "" && claims.Azp != client {
		return "", errors.New("the ID token was made for another application than this portal's client ID")
	}
	switch at := float64(now.Unix()); {
	case claims.Exp == 0 || at >= claims.Exp+ssoSkew.Seconds():
		return "", errors.New("the ID token has expired: check that this machine's clock is right")
	case claims.Nbf != 0 && at < claims.Nbf-ssoSkew.Seconds():
		return "", errors.New("the ID token is not good yet: check that this machine's clock is right")
	case nonce == "" || !sameHash(hashOf(claims.Nonce), hashOf(nonce)):
		return "", errors.New("the ID token does not answer this sign-in")
	case claims.Sub == "" || len(claims.Sub) > 255:
		return "", errors.New("the ID token does not say who signed in")
	}
	return claims.Sub, nil
}

// ssoExchange hands the provider the code a browser came back with and
// returns the ID token it gives for it.
func (p *Portal) ssoExchange(ctx context.Context, provider *ssoProvider, wait *ssoWaiting, code string) (string, error) {
	p.sso.mu.Lock()
	secret := p.sso.secret
	p.sso.mu.Unlock()
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {wait.Redirect}, "code_verifier": {wait.Verifier}}
	if !provider.Basic {
		form.Set("client_id", wait.Client)
		form.Set("client_secret", secret)
	}
	req, err := http.NewRequest(http.MethodPost, provider.Token, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if provider.Basic {
		// Each is encoded as a form's value is before the two are joined
		// (RFC 6749, section 2.3.1).
		req.SetBasicAuth(url.QueryEscape(wait.Client), url.QueryEscape(secret))
	}
	var answer struct {
		IDToken string `json:"id_token"`
		Error   string `json:"error"`
		About   string `json:"error_description"`
	}
	status, err := ssoFetch(ctx, req, &answer)
	switch {
	case err != nil:
		return "", fmt.Errorf("the provider could not be asked for the ID token: %w", err)
	case status != http.StatusOK || answer.IDToken == "":
		said := clip(strings.TrimSpace(answer.Error+" "+answer.About), 300)
		if answer.Error == "invalid_client" {
			said += " (the client ID on the Settings page or the secret in the file the portal was started with is not what the provider has)"
		}
		return "", fmt.Errorf("the provider refused to give an ID token, answering %d: %s", status, said)
	}
	return answer.IDToken, nil
}

// ssoBegin sends a browser to the provider, to sign in or, when account
// names one, to connect that account.
func (p *Portal) ssoBegin(w http.ResponseWriter, r *http.Request, account string) {
	issuer, client, name, on := p.ssoSetup()
	if !on {
		p.ssoSaid(w, r, http.StatusNotFound, "Single sign-on is not set up on this portal.", account != "")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	provider, err := p.ssoDiscover(ctx, issuer)
	if err != nil {
		logf("error", "Single sign-on could not start", "why", err.Error())
		p.ssoSaid(w, r, http.StatusBadGateway, capital(err.Error())+".", account != "")
		return
	}
	state, binder := newSecret(32), newSecret(32)
	wait := &ssoWaiting{Binder: hashOf(binder), Nonce: newSecret(32), Verifier: newSecret(32), Redirect: p.address(r) + "/login/sso/back",
		Issuer: issuer, Client: client, Account: account, Expires: time.Now().Add(ssoWait)}
	p.sso.mu.Lock()
	for k, old := range p.sso.waiting {
		if time.Now().After(old.Expires) {
			delete(p.sso.waiting, k)
		}
	}
	full := len(p.sso.waiting) >= ssoMostWaiting
	if !full {
		if p.sso.waiting == nil {
			p.sso.waiting = map[string]*ssoWaiting{}
		}
		p.sso.waiting[hashOf(state)] = wait
	}
	p.sso.mu.Unlock()
	if full {
		p.ssoSaid(w, r, http.StatusServiceUnavailable, "Too many sign-ins are under way. Wait a few minutes and try again.", account != "")
		return
	}
	challenge := sha256.Sum256([]byte(wait.Verifier))
	to, _ := url.Parse(provider.Authorize)
	q := to.Query()
	for k, v := range map[string]string{"response_type": "code", "client_id": client, "redirect_uri": wait.Redirect, "scope": "openid", "state": state,
		"nonce": wait.Nonce, "code_challenge": base64.RawURLEncoding.EncodeToString(challenge[:]), "code_challenge_method": "S256"} {
		q.Set(k, v)
	}
	to.RawQuery = q.Encode()
	// The browser comes back from another site, and a cookie that is kept
	// to this site alone would not come with it: this one may.
	c := p.cookie("pb_sso", binder, int(ssoWait.Seconds()), true)
	c.Path, c.SameSite = "/login/sso", http.SameSiteLaxMode
	http.SetCookie(w, c)
	p.ssoOnward(w, r, to.String(), "Taking you to "+name+" to sign in.", "Go to "+name)
}

// ssoOnward shows a page that takes the browser somewhere by itself. It is
// a page and not a redirect for two reasons: a form that is answered with a
// redirect to another site is stopped by the portal's own content policy,
// and a browser arriving from another site does not bring the session's
// cookie along a redirect, while it does from a page of the portal's own.
func (p *Portal) ssoOnward(w http.ResponseWriter, r *http.Request, to, said, label string) {
	w.Header().Set("Refresh", "0; url="+to)
	render(w, "sso.html", struct {
		view
		Said, To, Label string
		Bad             bool
	}{p.view(r, "Sign in", "", nil), said, to, label, false})
}

// ssoSaid tells a person why single sign-on did not go through, with the
// way back to where they began.
func (p *Portal) ssoSaid(w http.ResponseWriter, r *http.Request, status int, said string, connecting bool) {
	to, label := "/login", "Back to the sign-in page"
	if connecting {
		to, label = "/account", "Back to your account"
	}
	w.WriteHeader(status)
	render(w, "sso.html", struct {
		view
		Said, To, Label string
		Bad             bool
	}{p.view(r, "Sign in", "", nil), said, to, label, true})
}

// ssoBack takes a browser the provider sent back, and signs its person in
// or connects their account.
func (p *Portal) ssoBack(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var wait *ssoWaiting
	// An answer is taken once, and only from the browser that asked. One
	// that another browser brings ends the sign-in it answers: whoever
	// brought it has seen what only the browser that asked should have.
	p.sso.mu.Lock()
	if found := p.sso.waiting[hashOf(q.Get("state"))]; found != nil {
		delete(p.sso.waiting, hashOf(q.Get("state")))
		if c, err := r.Cookie("pb_sso"); err == nil && sameHash(found.Binder, hashOf(c.Value)) {
			wait = found
		}
	}
	p.sso.mu.Unlock()
	gone := p.cookie("pb_sso", "", -1, true)
	gone.Path, gone.SameSite = "/login/sso", http.SameSiteLaxMode
	http.SetCookie(w, gone)
	issuer, client, name, on := p.ssoSetup()
	if wait == nil || time.Now().After(wait.Expires) || !on || wait.Issuer != issuer || wait.Client != client {
		p.ssoSaid(w, r, http.StatusBadRequest, "This sign-in was not started from this browser in the last ten minutes, or was already used. Start again.", false)
		return
	}
	connecting := wait.Account != ""
	refuse := func(status int, why string) {
		logf("warn", "Sign-in refused", "through", name, "from", p.remote(r), "why", why)
		p.ssoSaid(w, r, status, capital(why)+".", connecting)
	}
	if q.Get("error") != "" || q.Get("code") == "" {
		refuse(http.StatusUnauthorized, name+" did not sign you in: "+clip(strings.TrimSpace(q.Get("error")+" "+q.Get("error_description")), 300))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	provider, err := p.ssoDiscover(ctx, issuer)
	if err != nil {
		refuse(http.StatusBadGateway, err.Error())
		return
	}
	token, err := p.ssoExchange(ctx, provider, wait, q.Get("code"))
	if err != nil {
		refuse(http.StatusBadGateway, err.Error())
		return
	}
	subject, err := idTokenSubject(token, issuer, client, wait.Nonce, func(kid string) (*rsa.PublicKey, error) { return p.ssoKey(ctx, provider, kid) }, time.Now())
	if err != nil {
		refuse(http.StatusUnauthorized, err.Error())
		return
	}

	p.mu.Lock()
	owner := ""
	for n, a := range p.accounts {
		if a.SSOIssuer == issuer && a.SSOSubject == subject {
			owner = n
		}
	}
	if connecting {
		a := p.accounts[wait.Account]
		problem := ""
		switch {
		case a == nil || a.Disabled:
			problem = "the account that was being connected is no longer one that may sign in"
		case owner != "" && owner != wait.Account:
			problem = "the person you signed in to " + name + " as is already connected to another account here, and one person at " + name + " signs in to one account"
		}
		if problem == "" {
			a.SSOIssuer, a.SSOSubject = issuer, subject
			p.note(wait.Account, "Connected the account to "+name+" for signing in")
			err = p.saveAccounts()
		}
		p.done()
		switch {
		case problem != "":
			refuse(http.StatusConflict, problem)
		case err != nil:
			http.Error(w, "Your account is connected but that could not be saved: "+err.Error(), http.StatusInternalServerError)
		default:
			p.ssoOnward(w, r, "/account?saved=sso", "Your account is connected to "+name+".", "Back to your account")
		}
		return
	}
	a := p.accounts[owner]
	if a == nil || a.Disabled {
		p.done()
		refuse(http.StatusUnauthorized, name+" signed you in, and no account here that may sign in is connected to that sign-in. Sign in with your name and password, then connect your account to "+name+" on your account page")
		return
	}
	id := newSecret(32)
	life := time.Duration(p.cfg().SessionHours) * time.Hour
	p.sessions[hashOf(id)] = &session{CSRF: newSecret(16), Expires: time.Now().Add(life), User: owner}
	p.note(owner, "Signed in through "+name)
	p.saveSessions()
	p.done()
	http.SetCookie(w, p.cookie("pb_session", id, int(life.Seconds()), true))
	p.ssoOnward(w, r, "/", "You are signed in.", "Go on to the portal")
}

// DisconnectSSO ends an account's connection to the provider: it signs in
// with its password again until its owner connects it once more. An account
// may end its own, and whoever manages accounts anybody's.
func (p *Portal) DisconnectSSO(actor, name string) error {
	p.mu.Lock()
	defer p.done()
	a := p.accounts[name]
	if a == nil {
		return errors.New("there is no account called " + clip(name, 40))
	}
	if a.SSOSubject == "" {
		return nil
	}
	a.SSOIssuer, a.SSOSubject = "", ""
	if actor == name {
		p.note(actor, "Ended the account's connection to single sign-on")
	} else {
		p.note(actor, "Ended the connection of account "+name+" to single sign-on")
	}
	return p.saveAccounts()
}

// ssoConnected says whether an account is connected to the provider that
// is set up now. A connection to a provider the portal no longer uses is
// none.
func (p *Portal) ssoConnected(name string) bool {
	issuer, _, _, _ := p.ssoSetup()
	p.mu.Lock()
	defer p.done()
	a := p.accounts[name]
	return a != nil && a.SSOSubject != "" && a.SSOIssuer == issuer
}

func (p *Portal) webSSO(mux *http.ServeMux) {
	// Starting a sign-in is a link and changes nothing but what the portal
	// keeps for ten minutes for the browser that followed it.
	mux.HandleFunc("GET /login/sso", func(w http.ResponseWriter, r *http.Request) {
		p.ssoBegin(w, r, "")
	})
	mux.HandleFunc("GET /login/sso/back", p.ssoBack)
	mux.HandleFunc("POST /account/sso/{step}", p.signedIn(areaKey, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		switch {
		case s.User == "":
			http.Error(w, "The administrator token is not an account, so there is nothing to connect. Make yourself an account first.", http.StatusBadRequest)
		case r.PathValue("step") == "connect":
			p.ssoBegin(w, r, s.User)
		case r.PathValue("step") == "disconnect":
			if err := p.DisconnectSSO(s.User, s.User); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			http.Redirect(w, r, "/account?saved=sso-off", http.StatusSeeOther)
		default:
			http.NotFound(w, r)
		}
	}))
}
