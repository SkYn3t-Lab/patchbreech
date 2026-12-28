// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"context"
	"crypto"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// Single sign-on: a person signs in to the portal by signing in to their
// organization's identity provider. A portal may have several providers,
// each of one of two kinds:
//
//   - OpenID Connect, by the authorization code flow (OpenID Connect Core
//     1.0, section 3.1) with a proof key (RFC 7636); the rest of this file.
//   - SAML 2.0, by the Web Browser profile; saml.go.
//
// A provider is a row an administrator makes on the Sign-in providers page.
// A secret is never in a row: the row names a file in the folder of secrets
// the portal is started with (--sso-secrets).
//
// An account is known by the provider's own identifier for the person: the
// "sub" of an ID token, the persistent name of a SAML assertion. It is
// never known by an email address: a provider does not promise that an
// address is the person's own, or that it stays theirs. So a person
// connects their account once, from their account page, while signed in.

const (
	kindOIDC = "oidc"
	kindSAML = "saml"
	// ssoWait is how long a person has to sign in at the provider.
	ssoWait = 10 * time.Minute
	// ssoMostWaiting is how many sign-ins may be under way at once. Anybody
	// can start one, so there has to be an end to what is kept for them.
	ssoMostWaiting = 2000
	// ssoMostParked is how many answers of a SAML provider may be waiting
	// for the browser that brought them to come back for them.
	ssoMostParked = 500
	// ssoSkew is how far the provider's clock and the portal's may differ.
	ssoSkew = time.Minute
	// providersMost is how many providers a portal may have.
	providersMost = 20
)

// SSOProvider is one identity provider people may sign in through.
type SSOProvider struct {
	// ID is a short name that never changes: it is in the address the
	// provider sends a browser back to.
	ID string `json:"id"`
	// Name is what the button says after "Sign in with".
	Name string `json:"name"`
	// Kind is kindOIDC or kindSAML.
	Kind string `json:"kind"`
	// Off keeps a provider and its connections while nobody may use it.
	Off bool `json:"off,omitempty"`
	// Issuer and Client are an OpenID Connect provider's issuer address and
	// the portal's client ID there. Secret is the name of the file, in the
	// folder of secrets, that holds the client secret.
	Issuer string `json:"issuer,omitempty"`
	Client string `json:"client,omitempty"`
	Secret string `json:"secret,omitempty"`
	// Metadata is the address of a SAML provider's metadata.
	Metadata string `json:"metadata,omitempty"`
	// SignOut says that signing out of the portal signs out at an OpenID
	// Connect provider too (sso_signout.go).
	SignOut bool `json:"sign_out,omitempty"`
	// Create, Claim, Table and Admins make accounts at a first sign-in and
	// take their roles from the provider's groups (ssogroups.go). Table is
	// "group = role" lines, so that two providers can still be compared.
	Create bool   `json:"create,omitempty"`
	Claim  string `json:"groups_claim,omitempty"`
	Table  string `json:"group_roles,omitempty"`
	Admins bool   `json:"group_administrators,omitempty"`
}

// KindName is a provider's kind as a person would say it.
func (v SSOProvider) KindName() string {
	if v.Kind == kindSAML {
		return "SAML 2.0"
	}
	return "OpenID Connect"
}

// SSOLink is an account's connection to one provider: who its owner is
// there. Issuer is the provider's own name for itself when the connection
// was made: an issuer address, or a SAML entity ID.
type SSOLink struct {
	Provider string `json:"provider"`
	Issuer   string `json:"issuer"`
	Subject  string `json:"subject"`
	// Made says the account was made at a sign-in through this provider,
	// so its role follows the provider's groups.
	Made bool `json:"made,omitempty"`
}

var (
	providerIDForm = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,23}$`)
	secretNameForm = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
)

// ssoWaiting is one sign-in that has gone to a provider and not come back.
type ssoWaiting struct {
	// Provider is the provider it went to, as that one was then: a change
	// to the provider's row ends the sign-in.
	Provider SSOProvider
	// Binder is the hash of a cookie given to the browser that started, so
	// that an answer is taken only from that browser.
	Binder string
	// Redirect is where the provider was asked to send the browser back.
	Redirect string
	// Nonce and Verifier belong to an OpenID Connect sign-in.
	Nonce, Verifier string
	// Request and Entity belong to a SAML sign-in: the ID of the request,
	// and the portal's own name in it.
	Request, Entity string
	// Account is the account that is being connected. It is empty for a
	// sign-in.
	Account string
	// Earlier is the hash of the session the browser had when it left for
	// the provider, which ends with the new sign-in. The browser comes back
	// from another site and does not bring that cookie.
	Earlier string
	Expires time.Time
}

// ssoParked is a SAML provider's answer, kept for the moment between the
// provider's page posting it and the browser coming back for it.
type ssoParked struct {
	State   string
	Answer  []byte
	Expires time.Time
}

// oidcProvider is what an OpenID Connect provider says about itself.
type oidcProvider struct {
	Issuer    string
	Authorize string
	Token     string
	Keys      string
	// EndSession is where a browser is sent to sign out, empty for a
	// provider that offers no such thing.
	EndSession string
	// Basic says the portal gives its secret in the request's header, which
	// is what a provider expects unless it says otherwise.
	Basic bool
	// Groups says the provider offers a scope called groups.
	Groups  bool
	fetched time.Time
}

type oidcKeys struct {
	keys map[string]crypto.PublicKey
	of   string
	at   time.Time
}

type samlKnown struct {
	provider *samlProvider
	of       string
	at       time.Time
}

// ssoState is what the portal keeps for single sign-on while it runs. None
// of it outlives a restart: a sign-in under way is started again.
type ssoState struct {
	mu sync.Mutex
	// folder is the folder of secrets the portal was started with.
	folder  string
	waiting map[string]*ssoWaiting
	parked  map[string]*ssoParked
	oidc    map[string]*oidcProvider
	keys    map[string]*oidcKeys
	saml    map[string]*samlKnown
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

// ssoAddress checks an address the portal is to speak to a provider at, or
// send a browser to: it is protected by TLS, unless the provider is on
// this same machine.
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

// checkProvider returns a provider as it is kept, or says what is wrong
// with what was typed.
func checkProvider(v SSOProvider) (SSOProvider, error) {
	trim := strings.TrimSpace
	v.ID, v.Name, v.Issuer, v.Client, v.Secret, v.Metadata = trim(v.ID), trim(v.Name), trim(v.Issuer), trim(v.Client), trim(v.Secret), trim(v.Metadata)
	plain := func(s string, most int) bool {
		for _, r := range s {
			if r < ' ' || r == 0x7f {
				return false
			}
		}
		return len(s) <= most
	}
	switch {
	case !providerIDForm.MatchString(v.ID) || v.ID == "back":
		return v, errors.New("an ID is 2 to 24 lower-case letters, digits or dashes, such as okta: it is part of the address you give the provider, and cannot be changed afterward")
	case v.Name == "" || !plain(v.Name, 40):
		return v, errors.New("give the provider a name of at most 40 characters, such as Okta: the button says \"Sign in with\" and this name")
	}
	switch v.Kind {
	case kindOIDC:
		v.Metadata = ""
		if u, err := ssoAddress(v.Issuer); err != nil || u.RawQuery != "" || len(v.Issuer) > 255 {
			return v, errors.New("give the provider's issuer address as the provider shows it, beginning with https://, such as https://example.okta.com")
		}
		if v.Client == "" || !plain(v.Client, 255) || strings.ContainsAny(v.Client, " \t") {
			return v, errors.New("give the client ID the provider gave this portal: it holds no space")
		}
		if !secretNameForm.MatchString(v.Secret) {
			return v, errors.New("name the file that holds the client secret: a file's name alone, such as okta-secret, in the folder the portal was started with (--sso-secrets). The secret itself is never typed here")
		}
	case kindSAML:
		v.Issuer, v.Client, v.Secret, v.SignOut = "", "", "", false
		if _, err := ssoAddress(v.Metadata); err != nil || len(v.Metadata) > 1024 {
			return v, errors.New("give the address of the provider's metadata, beginning with https://: the provider shows it as its metadata URL or federation metadata URL")
		}
	default:
		return v, errors.New("choose OpenID Connect or SAML 2.0")
	}
	return v, nil
}

// SaveProvider adds a provider, or changes the one with its ID. Changing
// which provider a row points at (its issuer address or its metadata
// address) ends every account's connection to it: who a person is at one
// provider says nothing of who they are at another.
func (p *Portal) SaveProvider(actor string, v SSOProvider, adding bool) error {
	v, err := checkProvider(v)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.done()
	at := -1
	for i, have := range p.Providers {
		if have.ID == v.ID {
			at = i
		} else if strings.EqualFold(have.Name, v.Name) {
			return errors.New("another provider is already called " + v.Name)
		}
	}
	switch {
	case adding && at >= 0:
		return errors.New("there is already a provider with the ID " + v.ID)
	case adding && len(p.Providers) >= providersMost:
		return fmt.Errorf("a portal has at most %d providers", providersMost)
	case !adding && at < 0:
		return errors.New("there is no provider with the ID " + text.Clip(v.ID, 40))
	}
	// The groups and their roles are set by their own form, which asks for
	// the permission over accounts.
	v.Create, v.Claim, v.Table, v.Admins = false, "", "", false
	if !adding {
		was := p.Providers[at]
		v.Create, v.Claim, v.Table, v.Admins = was.Create, was.Claim, was.Table, was.Admins
		if was.Issuer != v.Issuer || was.Metadata != v.Metadata {
			v.Create, v.Claim, v.Table, v.Admins = false, "", "", false
		}
	}
	if adding {
		p.Providers = append(p.Providers[:len(p.Providers):len(p.Providers)], v)
		p.note(actor, "Added the sign-in provider "+v.Name+" ("+v.KindName()+")")
		return p.save()
	}
	was := p.Providers[at]
	if was == v {
		return nil
	}
	if was.Kind != v.Kind {
		return errors.New("a provider's kind cannot be changed: add another provider and remove this one")
	}
	after := slices.Clone(p.Providers)
	after[at] = v
	// A provider that points elsewhere loses every connection to it.
	if was.Issuer != v.Issuer || was.Metadata != v.Metadata {
		after = slices.Delete(after, at, at+1)
	}
	if err := p.locksOutLocked(actor, after); err != nil {
		return err
	}
	p.Providers = append([]SSOProvider(nil), p.Providers...)
	p.Providers[at] = v
	p.note(actor, "Changed the sign-in provider "+v.Name)
	if was.Issuer != v.Issuer || was.Metadata != v.Metadata {
		if p.endProvisioningLocked(v.ID) {
			p.note(actor, "The sign-in provider "+v.Name+" makes accounts no more, since it now points at another provider")
		}
		if n := p.dropLinks(v.ID); n > 0 {
			p.note(actor, fmt.Sprintf("Ended the connection of %d account(s) to %s, which now points at another provider", n, v.Name))
			if err := p.saveAccounts(); err != nil {
				return err
			}
		}
	}
	return p.save()
}

// DeleteProvider removes a provider and every account's connection to it.
func (p *Portal) DeleteProvider(actor, id string) error {
	p.mu.Lock()
	defer p.done()
	for i, have := range p.Providers {
		if have.ID != id {
			continue
		}
		after := slices.Delete(slices.Clone(p.Providers), i, i+1)
		if err := p.locksOutLocked(actor, after); err != nil {
			return err
		}
		p.Providers = after
		p.endProvisioningLocked(id)
		n := p.dropLinks(id)
		p.note(actor, fmt.Sprintf("Removed the sign-in provider %s, which %d account(s) were connected to", have.Name, n))
		if n > 0 {
			if err := p.saveAccounts(); err != nil {
				return err
			}
		}
		return p.save()
	}
	return errors.New("there is no provider with the ID " + text.Clip(id, 40))
}

// dropLinks ends every account's connection to a provider, and what the
// provider kept of the accounts it made, and says how many accounts there
// were. Callers hold the lock.
func (p *Portal) dropLinks(id string) int {
	n := 0
	for _, a := range p.accounts {
		had, kept := false, a.SSO[:0:0]
		for _, l := range a.SSO {
			if l.Provider == id {
				had = true
			} else {
				kept = append(kept, l)
			}
		}
		a.SSO = kept
		if a.Given != nil && a.Given.Provider == id {
			had, a.Given = true, nil
		}
		if had {
			n++
		}
	}
	return n
}

// provider is the provider with an ID.
func (p *Portal) provider(id string) (SSOProvider, bool) {
	p.mu.Lock()
	defer p.done()
	for _, v := range p.Providers {
		if v.ID == id {
			return v, true
		}
	}
	return SSOProvider{}, false
}

// ProviderList is every provider, in the order they were added.
func (p *Portal) ProviderList() []SSOProvider {
	p.mu.Lock()
	defer p.done()
	return append([]SSOProvider(nil), p.Providers...)
}

// ssoSecret reads a provider's client secret from its file. It is read
// each time it is needed, so a new secret takes no restart.
func (p *Portal) ssoSecret(v SSOProvider) (string, error) {
	p.sso.mu.Lock()
	folder := p.sso.folder
	p.sso.mu.Unlock()
	if folder == "" {
		return "", errors.New("the portal was started without a folder of secrets: start it with --sso-secrets")
	}
	if !secretNameForm.MatchString(v.Secret) {
		return "", errors.New("the provider names no file for its client secret")
	}
	f, err := os.Open(filepath.Join(folder, v.Secret))
	if err != nil {
		return "", fmt.Errorf("the file %s is not in the folder of secrets, or cannot be read", v.Secret)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, hostos.SecretMost))
	if secret := strings.TrimSpace(string(b)); err == nil && secret != "" {
		return secret, nil
	}
	return "", fmt.Errorf("the file %s in the folder of secrets is empty or cannot be read", v.Secret)
}

// providerLacks says why nobody can sign in through a provider now, or
// nothing when they can. It reads no network: whether the provider answers
// is found out when somebody signs in.
func (p *Portal) providerLacks(v SSOProvider) string {
	if v.Off {
		return "It is turned off."
	}
	if v.Kind == kindOIDC {
		if _, err := p.ssoSecret(v); err != nil {
			return capital(err.Error()) + "."
		}
	}
	return ""
}

// ssoButtons are the providers the sign-in page offers.
func (p *Portal) ssoButtons() []SSOProvider {
	var out []SSOProvider
	for _, v := range p.ProviderList() {
		if p.providerLacks(v) == "" {
			out = append(out, v)
		}
	}
	return out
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

// oidcDiscover is what the provider at an address says about itself
// (OpenID Connect Discovery 1.0, section 4), kept for an hour.
func (p *Portal) oidcDiscover(ctx context.Context, v SSOProvider) (*oidcProvider, error) {
	p.sso.mu.Lock()
	known := p.sso.oidc[v.ID]
	p.sso.mu.Unlock()
	if known != nil && known.Issuer == v.Issuer && time.Since(known.fetched) < time.Hour {
		return known, nil
	}
	at := strings.TrimSuffix(v.Issuer, "/") + "/.well-known/openid-configuration"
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
		End       string   `json:"end_session_endpoint"`
		Methods   []string `json:"token_endpoint_auth_methods_supported"`
		Scopes    []string `json:"scopes_supported"`
	}
	status, err := ssoFetch(ctx, req, &doc)
	switch {
	case err != nil:
		return nil, fmt.Errorf("the provider's own description could not be read from %s: %w", at, err)
	case status != http.StatusOK:
		return nil, fmt.Errorf("the provider's own description was asked for at %s, which answered %d: check the provider's issuer address on the Sign-in providers page", at, status)
	case doc.Issuer != v.Issuer:
		// The two are identical, or nothing the document says is used.
		return nil, fmt.Errorf("the provider at %s says its issuer address is %q: put exactly that on the Sign-in providers page", at, text.Clip(doc.Issuer, 255))
	}
	found := &oidcProvider{EndSession: doc.End, Issuer: v.Issuer, Authorize: doc.Authorize, Token: doc.Token, Keys: doc.Keys, Basic: len(doc.Methods) == 0, Groups: slices.Contains(doc.Scopes, "groups"), fetched: time.Now()}
	for _, m := range doc.Methods {
		found.Basic = found.Basic || m == "client_secret_basic"
	}
	for what, address := range map[string]string{"sign-in": doc.Authorize, "token": doc.Token, "keys": doc.Keys} {
		if _, err := ssoAddress(address); err != nil {
			return nil, fmt.Errorf("the provider's %s address %s", what, err.Error())
		}
	}
	p.sso.mu.Lock()
	if p.sso.oidc == nil {
		p.sso.oidc = map[string]*oidcProvider{}
	}
	p.sso.oidc[v.ID] = found
	p.sso.mu.Unlock()
	return found, nil
}

// oidcKey is the provider's key with an ID, which an ID token names as the
// one that signed it. The keys are read again when a token names one that
// is not among them, because a provider changes its keys, and no more
// often than once a minute.
func (p *Portal) oidcKey(ctx context.Context, id string, provider *oidcProvider, kid string) (crypto.PublicKey, error) {
	pick := func() (crypto.PublicKey, bool) {
		have := p.sso.keys[id]
		if have == nil || have.of != provider.Keys {
			return nil, false
		}
		if k, ok := have.keys[kid]; ok {
			return k, true
		}
		if kid == "" && len(have.keys) == 1 {
			for _, k := range have.keys {
				return k, true
			}
		}
		return nil, false
	}
	p.sso.mu.Lock()
	k, ok := pick()
	have := p.sso.keys[id]
	fresh := have != nil && have.of == provider.Keys && time.Since(have.at) < time.Minute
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
		Keys []jwk `json:"keys"`
	}
	if status, err := ssoFetch(ctx, req, &doc); err != nil || status != http.StatusOK {
		return nil, fmt.Errorf("the provider's keys could not be read (answer %d): %v", status, err)
	}
	keys := map[string]crypto.PublicKey{}
	for _, j := range doc.Keys {
		if key := j.public(); key != nil {
			keys[j.Kid] = key
		}
	}
	p.sso.mu.Lock()
	defer p.sso.mu.Unlock()
	if p.sso.keys == nil {
		p.sso.keys = map[string]*oidcKeys{}
	}
	p.sso.keys[id] = &oidcKeys{keys, provider.Keys, time.Now()}
	if k, ok := pick(); ok {
		return k, nil
	}
	return nil, errors.New("the ID token is signed with a key the provider does not list")
}

// idTokenSubject checks an ID token as OpenID Connect Core 1.0 section
// 3.1.3.7 says a client must, and returns who it is about: the "sub".
func idTokenSubject(token, issuer, client, nonce string, key func(kid string) (crypto.PublicKey, error), now time.Time) (string, error) {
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
	// Three ways of signing are taken. A token that names another, "none"
	// and the ones made with a shared secret among them, is refused before
	// any key is looked for.
	if head.Alg != "RS256" && head.Alg != "ES256" && head.Alg != "ES384" {
		return "", fmt.Errorf("the ID token is signed with %q, and the portal takes RS256, ES256 and ES384", text.Clip(head.Alg, 20))
	}
	k, err := key(head.Kid)
	if err != nil {
		return "", err
	}
	if err := checkSignature(head.Alg, k, []byte(parts[0]+"."+parts[1]), raw[2]); err != nil {
		return "", err
	}
	if claims.Iss != issuer {
		return "", fmt.Errorf("the ID token is from %q and not from the provider's issuer address", text.Clip(claims.Iss, 255))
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
	case nonce == "" || !sameHash(hostos.HashOf(claims.Nonce), hostos.HashOf(nonce)):
		return "", errors.New("the ID token does not answer this sign-in")
	case claims.Sub == "" || len(claims.Sub) > 255:
		return "", errors.New("the ID token does not say who signed in")
	}
	return claims.Sub, nil
}

// oidcExchange hands the provider the code a browser came back with and
// returns the ID token it gives for it.
func (p *Portal) oidcExchange(ctx context.Context, provider *oidcProvider, wait *ssoWaiting, code string) (string, error) {
	secret, err := p.ssoSecret(wait.Provider)
	if err != nil {
		return "", err
	}
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {wait.Redirect}, "code_verifier": {wait.Verifier}}
	if !provider.Basic {
		form.Set("client_id", wait.Provider.Client)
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
		req.SetBasicAuth(url.QueryEscape(wait.Provider.Client), url.QueryEscape(secret))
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
		said := text.Clip(strings.TrimSpace(answer.Error+" "+answer.About), 300)
		if answer.Error == "invalid_client" {
			said += " (the client ID on the Sign-in providers page or the secret in its file is not what the provider has)"
		}
		return "", fmt.Errorf("the provider refused to give an ID token, answering %d: %s", status, said)
	}
	return answer.IDToken, nil
}

// samlKnownFor is a SAML provider as its metadata describes it, read from
// the metadata address and kept for an hour. again reads it now, which is
// asked for when an answer is signed with a key that is not among those
// kept, and granted no more often than once a minute.
func (p *Portal) samlKnownFor(ctx context.Context, v SSOProvider, again bool) (*samlProvider, error) {
	p.sso.mu.Lock()
	known := p.sso.saml[v.ID]
	p.sso.mu.Unlock()
	if known != nil && known.of == v.Metadata {
		if age := time.Since(known.at); age < time.Minute || !again && age < time.Hour {
			return known.provider, nil
		}
	}
	if _, err := ssoAddress(v.Metadata); err != nil {
		return nil, errors.New("the provider's metadata address " + err.Error())
	}
	req, err := http.NewRequest(http.MethodGet, v.Metadata, nil)
	if err != nil {
		return nil, err
	}
	res, err := ssoClient.Do(req.WithContext(ctx))
	if err != nil {
		return nil, fmt.Errorf("the provider's metadata could not be read from %s: %w", v.Metadata, err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, xmlMostBytes+1))
	if err != nil || res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the provider's metadata was asked for at %s, which answered %d: check the metadata address on the Sign-in providers page", v.Metadata, res.StatusCode)
	}
	found, err := samlMetadata(body)
	if err != nil {
		return nil, fmt.Errorf("what %s answered is not a provider's metadata: %w", v.Metadata, err)
	}
	p.sso.mu.Lock()
	if p.sso.saml == nil {
		p.sso.saml = map[string]*samlKnown{}
	}
	p.sso.saml[v.ID] = &samlKnown{found, v.Metadata, time.Now()}
	p.sso.mu.Unlock()
	return found, nil
}

// ssoPath is where a provider's part of the portal is.
func ssoPath(id string) string { return "/login/sso/" + id }

// ssoBegin sends a browser to a provider, to sign in or, when account
// names one, to connect that account.
func (p *Portal) ssoBegin(w http.ResponseWriter, r *http.Request, v SSOProvider, account string) {
	if lacks := p.providerLacks(v); lacks != "" {
		p.ssoSaid(w, r, http.StatusNotFound, "Nobody can sign in through "+v.Name+" now. "+lacks, account != "")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	state, binder := newSecret(32), newSecret(32)
	wait := &ssoWaiting{Provider: v, Binder: hostos.HashOf(binder), Account: account, Expires: time.Now().Add(ssoWait)}
	if c, err := p.cookieOf(r, "pb_session"); err == nil {
		wait.Earlier = hostos.HashOf(c.Value)
	}
	var to string
	fail := func(err error) {
		logs.Logf("error", "Single sign-on could not start", "through", v.Name, "why", err.Error())
		p.ssoSaid(w, r, http.StatusBadGateway, capital(err.Error())+".", account != "")
	}
	if v.Kind == kindSAML {
		provider, err := p.samlKnownFor(ctx, v, false)
		if err != nil {
			fail(err)
			return
		}
		wait.Request, wait.Entity, wait.Redirect = "id"+newSecret(16), p.address(r)+ssoPath(v.ID)+"/metadata", p.address(r)+ssoPath(v.ID)+"/acs"
		if to, err = samlRequest(provider, wait.Request, wait.Entity, wait.Redirect, state, time.Now()); err != nil {
			fail(err)
			return
		}
	} else {
		provider, err := p.oidcDiscover(ctx, v)
		if err != nil {
			fail(err)
			return
		}
		wait.Nonce, wait.Verifier, wait.Redirect = newSecret(32), newSecret(32), p.address(r)+ssoPath(v.ID)+"/back"
		challenge := sha256.Sum256([]byte(wait.Verifier))
		at, _ := url.Parse(provider.Authorize)
		// Microsoft Entra names the person as its provisioning knows them
		// only to who asks for the profile.
		scope := "openid"
		switch {
		case v.usesGroups():
			// A name and an address for the account, and the groups where
			// the provider offers a scope for them.
			scope = "openid profile email"
			if provider.Groups {
				scope += " groups"
			}
		case p.provisions(v.ID):
			scope = "openid profile"
		}
		q := at.Query()
		for k, val := range map[string]string{"response_type": "code", "client_id": v.Client, "redirect_uri": wait.Redirect, "scope": scope, "state": state,
			"nonce": wait.Nonce, "code_challenge": base64.RawURLEncoding.EncodeToString(challenge[:]), "code_challenge_method": "S256"} {
			q.Set(k, val)
		}
		at.RawQuery = q.Encode()
		to = at.String()
	}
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
		p.sso.waiting[hostos.HashOf(state)] = wait
	}
	p.sso.mu.Unlock()
	if full {
		p.ssoSaid(w, r, http.StatusServiceUnavailable, "Too many sign-ins are under way. Wait a few minutes and try again.", account != "")
		return
	}
	// The browser comes back from another site, and a cookie that is kept
	// to this site alone would not come with it: this one may.
	c := p.cookie("pb_sso", binder, int(ssoWait.Seconds()), true)
	c.Path, c.SameSite = "/login/sso", http.SameSiteLaxMode
	http.SetCookie(w, c)
	p.ssoOnward(w, r, to, "Taking you to "+v.Name+" to sign in.", "Go to "+v.Name)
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

// ssoPark takes the answer a SAML provider's page posts. The browser that
// brings it comes from another site and so without any cookie of this one:
// nothing is decided here. The answer is put aside under a name only this
// browser is told, and the browser is sent, by a page of the portal's own,
// to come back for it with its cookies.
func (p *Portal) ssoPark(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	answer, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(r.PostFormValue("SAMLResponse")), ""))
	state := r.PostFormValue("RelayState")
	p.sso.mu.Lock()
	wait := p.sso.waiting[hostos.HashOf(state)]
	known := wait != nil && wait.Provider.ID == r.PathValue("id") && wait.Provider.Kind == kindSAML && time.Now().Before(wait.Expires)
	token := ""
	if known && err == nil && len(answer) > 0 && len(answer) <= xmlMostBytes {
		for k, old := range p.sso.parked {
			if time.Now().After(old.Expires) || old.State == state {
				delete(p.sso.parked, k)
			}
		}
		if len(p.sso.parked) < ssoMostParked {
			if p.sso.parked == nil {
				p.sso.parked = map[string]*ssoParked{}
			}
			token = newSecret(32)
			p.sso.parked[hostos.HashOf(token)] = &ssoParked{State: state, Answer: answer, Expires: time.Now().Add(2 * time.Minute)}
		}
	}
	p.sso.mu.Unlock()
	if token == "" {
		p.ssoSaid(w, r, http.StatusBadRequest, "This is not the answer to a sign-in started from this portal in the last ten minutes. Start again from the sign-in page: a sign-in that is started at the provider is not taken.", false)
		return
	}
	p.ssoOnward(w, r, ssoPath(r.PathValue("id"))+"/back?parked="+token, "Signing you in.", "Go on")
}

// ssoBack takes a browser a provider sent back, and signs its person in
// or connects their account.
func (p *Portal) ssoBack(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	state := q.Get("state")
	var answer []byte
	p.sso.mu.Lock()
	if token := q.Get("parked"); token != "" {
		if parked := p.sso.parked[hostos.HashOf(token)]; parked != nil {
			delete(p.sso.parked, hostos.HashOf(token))
			if time.Now().Before(parked.Expires) {
				state, answer = parked.State, parked.Answer
			}
		}
	}
	var wait *ssoWaiting
	// An answer is taken once, and only from the browser that asked. One
	// that another browser brings ends the sign-in it answers: whoever
	// brought it has seen what only the browser that asked should have.
	if found := p.sso.waiting[hostos.HashOf(state)]; found != nil {
		delete(p.sso.waiting, hostos.HashOf(state))
		if c, err := p.cookieOf(r, "pb_sso"); err == nil && sameHash(found.Binder, hostos.HashOf(c.Value)) {
			wait = found
		}
	}
	p.sso.mu.Unlock()
	gone := p.cookie("pb_sso", "", -1, true)
	gone.Path, gone.SameSite = "/login/sso", http.SameSiteLaxMode
	http.SetCookie(w, gone)
	v, have := p.provider(r.PathValue("id"))
	if wait == nil || time.Now().After(wait.Expires) || !have || wait.Provider != v || p.providerLacks(v) != "" || (v.Kind == kindSAML) != (answer != nil) {
		p.ssoSaid(w, r, http.StatusBadRequest, "This sign-in was not started from this browser in the last ten minutes, or was already used. Start again.", false)
		return
	}
	connecting := wait.Account != ""
	refuse := func(status int, why string) {
		logs.Logf("warn", "Sign-in refused", "through", v.Name, "from", p.remote(r), "why", why)
		p.ssoSaid(w, r, status, capital(why)+".", connecting)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	var issuer, subject, object string
	var who ssoPerson
	// hint is the ID token, kept for signing out at the provider.
	hint := ""
	if v.Kind == kindSAML {
		asked := samlAsked{Request: wait.Request, Entity: wait.Entity, Consumer: wait.Redirect}
		asked.Key, _, asked.KeyProblem = p.samlDecryption()
		var assertion *xmlNode
		provider, err := p.samlKnownFor(ctx, v, false)
		if err == nil {
			subject, assertion, err = samlRead(answer, provider, asked, time.Now())
			if err != nil && strings.Contains(err.Error(), "not made with a key the provider publishes") {
				// The provider may have moved to a new key since its
				// metadata was read.
				if provider, err = p.samlKnownFor(ctx, v, true); err == nil {
					subject, assertion, err = samlRead(answer, provider, asked, time.Now())
				}
			}
		}
		if err != nil {
			refuse(http.StatusUnauthorized, err.Error())
			return
		}
		issuer, who = provider.Entity, samlPerson(assertion, v.claimName())
	} else {
		if q.Get("error") != "" || q.Get("code") == "" {
			refuse(http.StatusUnauthorized, v.Name+" did not sign you in: "+text.Clip(strings.TrimSpace(q.Get("error")+" "+q.Get("error_description")), 300))
			return
		}
		provider, err := p.oidcDiscover(ctx, v)
		if err != nil {
			refuse(http.StatusBadGateway, err.Error())
			return
		}
		token, err := p.oidcExchange(ctx, provider, wait, q.Get("code"))
		if err != nil {
			refuse(http.StatusBadGateway, err.Error())
			return
		}
		subject, err = idTokenSubject(token, v.Issuer, v.Client, wait.Nonce, func(kid string) (crypto.PublicKey, error) { return p.oidcKey(ctx, v.ID, provider, kid) }, time.Now())
		if err != nil {
			refuse(http.StatusUnauthorized, err.Error())
			return
		}
		issuer, object, who = v.Issuer, idTokenObject(token, v.Issuer), idTokenPerson(token, v.claimName())
		if v.SignOut {
			hint = token
		}
	}

	p.mu.Lock()
	owner := ""
	for n, a := range p.accounts {
		for _, l := range a.SSO {
			if l.Provider == v.ID && l.Issuer == issuer && l.Subject == subject {
				owner = n
			}
		}
	}
	// Somebody whose account the provider made signs in for the first time.
	first := false
	if owner == "" {
		owner = p.scimOwner(v.ID, subject, object)
		first = owner != ""
	}
	if connecting {
		a := p.accounts[wait.Account]
		problem := ""
		switch {
		case a == nil || a.Disabled:
			problem = "the account that was being connected is no longer one that may sign in"
		case owner != "" && owner != wait.Account:
			problem = "the person you signed in to " + v.Name + " as is already connected to another account here, and one person at " + v.Name + " signs in to one account"
		}
		var err error
		if problem == "" {
			kept := a.SSO[:0:0]
			for _, l := range a.SSO {
				if l.Provider != v.ID {
					kept = append(kept, l)
				}
			}
			a.SSO = append(kept, SSOLink{Provider: v.ID, Issuer: issuer, Subject: subject})
			p.note(wait.Account, "Connected the account to "+v.Name+" for signing in")
			err = p.saveAccounts()
		}
		p.done()
		switch {
		case problem != "":
			refuse(http.StatusConflict, problem)
		case err != nil:
			http.Error(w, "Your account is connected but that could not be saved: "+err.Error(), http.StatusInternalServerError)
		default:
			p.ssoOnward(w, r, "/account?saved=sso", "Your account is connected to "+v.Name+".", "Back to your account")
		}
		return
	}
	// An account the portal makes, and the role of one it made, come from
	// the provider's groups.
	owner, no := p.groupSignIn(v, owner, issuer, subject, who)
	if no != nil {
		p.done()
		refuse(http.StatusForbidden, no.Error())
		return
	}
	a := p.accounts[owner]
	if a == nil || a.Disabled {
		p.done()
		refuse(http.StatusUnauthorized, v.Name+" signed you in, and no account here that may sign in is connected to that sign-in. Sign in with your name and password, then connect your account to "+v.Name+" on your account page")
		return
	}
	if first {
		a.SSO = append(a.SSO[:len(a.SSO):len(a.SSO)], SSOLink{Provider: v.ID, Issuer: issuer, Subject: subject})
		p.note(owner, "Connected the account to "+v.Name+", which made it, at the first sign-in")
		p.saveAccounts()
	}
	id := newSecret(32)
	life := time.Duration(p.cfg().SessionHours) * time.Hour
	delete(p.sessions, wait.Earlier)
	p.sessions[hostos.HashOf(id)] = p.newSession(r, owner, v.Name, life)
	p.keepHintLocked(hostos.HashOf(id), hint)
	p.note(owner, "Signed in through "+v.Name)
	p.saveSessions()
	p.done()
	http.SetCookie(w, p.cookie("pb_session", id, int(life.Seconds()), true))
	p.ssoOnward(w, r, "/", "You are signed in.", "Go on to the portal")
}

// errOnlyWayIn is said of an account without a password.
var errOnlyWayIn = errors.New("this account could not sign in any more without that provider, since it has no password or this portal takes none")

// DisconnectSSO ends an account's connection to one provider: it signs in
// there with its password again until its owner connects it once more. An
// account a provider made has no password and stays connected.
func (p *Portal) DisconnectSSO(name, provider string) error {
	p.mu.Lock()
	defer p.done()
	a := p.accounts[name]
	if a == nil {
		return errors.New("there is no account called " + text.Clip(name, 40))
	}
	kept := a.SSO[:0:0]
	for _, l := range a.SSO {
		if l.Provider != provider {
			kept = append(kept, l)
		}
	}
	if len(kept) == len(a.SSO) {
		return nil
	}
	if a.Hash == "" || p.noPasswordsLocked() && !p.linkedLocked(&Account{SSO: kept}, p.Providers) {
		return errOnlyWayIn
	}
	a.SSO = kept
	p.note(name, "Ended the account's connection to a sign-in provider")
	return p.saveAccounts()
}

// ssoConnection is one provider as an account's page shows it.
type ssoConnection struct {
	SSOProvider
	Connected bool
}

// ssoConnections are the providers an account can use or is connected to.
func (p *Portal) ssoConnections(name string) []ssoConnection {
	usable := map[string]bool{}
	for _, v := range p.ssoButtons() {
		usable[v.ID] = true
	}
	p.mu.Lock()
	defer p.done()
	a := p.accounts[name]
	var out []ssoConnection
	for _, v := range p.Providers {
		connected := false
		if a != nil {
			for _, l := range a.SSO {
				connected = connected || l.Provider == v.ID
			}
		}
		if usable[v.ID] || connected {
			out = append(out, ssoConnection{v, connected})
		}
	}
	return out
}

func (p *Portal) webSSO(mux *http.ServeMux) {
	find := func(w http.ResponseWriter, r *http.Request) (SSOProvider, bool) {
		v, ok := p.provider(r.PathValue("id"))
		if !ok {
			p.ssoSaid(w, r, http.StatusNotFound, "This portal has no sign-in provider at that address.", false)
		}
		return v, ok
	}
	// Starting a sign-in is a link and changes nothing but what the portal
	// keeps for ten minutes for the browser that followed it.
	mux.HandleFunc("GET /login/sso/{id}", func(w http.ResponseWriter, r *http.Request) {
		if v, ok := find(w, r); ok {
			p.ssoBegin(w, r, v, "")
		}
	})
	mux.HandleFunc("GET /login/sso/{id}/back", p.ssoBack)
	mux.HandleFunc("POST /login/sso/{id}/acs", p.ssoPark)
	// The portal's own metadata, for a SAML provider that reads one.
	mux.HandleFunc("GET /login/sso/{id}/metadata", func(w http.ResponseWriter, r *http.Request) {
		v, ok := p.provider(r.PathValue("id"))
		if !ok || v.Kind != kindSAML {
			http.NotFound(w, r)
			return
		}
		_, certificate, err := p.samlDecryption()
		if err != nil {
			// Metadata that left the certificate out would have the
			// provider stop encrypting, or go on with the old one.
			logs.Logf("error", "The portal's SAML metadata could not be made", "why", err.Error())
			http.Error(w, capital(err.Error())+".", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/samlmetadata+xml")
		io.WriteString(w, samlOwnMetadata(p.address(r)+ssoPath(v.ID)+"/metadata", p.address(r)+ssoPath(v.ID)+"/acs", certificate))
	})
	mux.HandleFunc("POST /account/sso/{id}/{step}", p.signedIn(areaKey, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		v, ok := p.provider(r.PathValue("id"))
		switch {
		case s.User == "":
			http.Error(w, "The administrator token is not an account, so there is nothing to connect. Make yourself an account first.", http.StatusBadRequest)
		case !ok:
			http.NotFound(w, r)
		case r.PathValue("step") == "connect":
			// Whoever is connected can sign in from then on, so the person
			// says who they are first.
			if err := p.passwordAgain(r, s.User, r.PostFormValue("current")); err != nil {
				p.ssoSaid(w, r, http.StatusForbidden, capital(err.Error())+".", true)
				return
			}
			p.ssoBegin(w, r, v, s.User)
		case r.PathValue("step") == "disconnect":
			if err := p.DisconnectSSO(s.User, v.ID); errors.Is(err, errOnlyWayIn) {
				p.ssoSaid(w, r, http.StatusConflict, capital(err.Error())+".", true)
				return
			} else if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			http.Redirect(w, r, "/account?saved=sso-off", http.StatusSeeOther)
		default:
			http.NotFound(w, r)
		}
	}))

	// The Sign-in providers page.
	type row struct {
		SSOProvider
		Lacks     string
		Connected int
		Redirect  string
		// Makes is the provider's leave to make accounts, when it has one,
		// Kept how many it keeps, and Accounts where its requests go.
		Makes    *Provisioner
		Kept     int
		Accounts string
	}
	show := func(w http.ResponseWriter, r *http.Request, s *session, typed SSOProvider, fresh *scimShown, problem string, status int) {
		var rows []row
		for _, v := range p.ProviderList() {
			at := p.address(r) + ssoPath(v.ID)
			one := row{SSOProvider: v, Lacks: p.providerLacks(v), Redirect: at + "/back"}
			if v.Kind == kindSAML {
				one.Redirect = at + "/acs"
			}
			rows = append(rows, one)
		}
		p.mu.Lock()
		for i := range rows {
			for _, a := range p.accounts {
				for _, l := range a.SSO {
					if l.Provider == rows[i].ID {
						rows[i].Connected++
					}
				}
			}
			rows[i].Kept, rows[i].Accounts = p.madeByLocked(rows[i].ID), p.address(r)+scimPath(rows[i].ID)
			if v, ok := p.provisionerLocked(rows[i].ID); ok {
				rows[i].Makes = &v
			}
		}
		p.done()
		var roles []string
		for _, role := range p.Roles() {
			if roleOf(r).holds(role) {
				roles = append(roles, role.Name)
			}
		}
		p.sso.mu.Lock()
		folder := p.sso.folder != ""
		p.sso.mu.Unlock()
		if typed.Kind == "" {
			typed.Kind = kindOIDC
		}
		if status != http.StatusOK {
			w.WriteHeader(status)
		}
		render(w, "providers.html", struct {
			view
			Rows          []row
			Typed         SSOProvider
			Error, Saved  string
			Folder        bool
			Address, Most string
			Fresh         *scimShown
			Roles         []string
		}{p.view(r, "Sign-in providers", "providers", s), rows, typed, problem,
			map[string]string{"added": "The provider is added. Give the provider the address shown beside it, then connect an account to try it.", "changed": "The provider is changed.", "removed": "The provider is removed.", "accounts": "What the provider may do with accounts is changed.", "accounts-off": "The provider makes accounts no more. Those it made stay, and still sign in through it."}[r.URL.Query().Get("saved")],
			folder, p.address(r), fmt.Sprint(providersMost), fresh, roles})
	}
	p.webProvisioning(mux, func(w http.ResponseWriter, r *http.Request, s *session, fresh *scimShown, problem string, status int) {
		show(w, r, s, SSOProvider{}, fresh, problem, status)
	})
	mux.HandleFunc("GET /settings/sign-in", p.signedIn(areaSettings, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		show(w, r, s, SSOProvider{}, nil, "", http.StatusOK)
	}))
	mux.HandleFunc("POST /settings/sign-in", p.signedIn(areaSettings, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		v := SSOProvider{ID: r.PostFormValue("id"), Name: r.PostFormValue("name"), Kind: r.PostFormValue("kind"), Off: r.PostFormValue("off") != "",
			Issuer: r.PostFormValue("issuer"), Client: r.PostFormValue("client"), Secret: r.PostFormValue("secret"), Metadata: r.PostFormValue("metadata"), SignOut: r.PostFormValue("sign_out") != ""}
		adding := r.PostFormValue("change") == ""
		if err := p.SaveProvider(actor(r), v, adding); err != nil {
			if !adding {
				http.Error(w, capital(err.Error())+".", http.StatusBadRequest)
				return
			}
			show(w, r, s, v, nil, capital(err.Error())+".", http.StatusBadRequest)
			return
		}
		saved := "changed"
		if adding {
			saved = "added"
		}
		http.Redirect(w, r, "/settings/sign-in?saved="+saved, http.StatusSeeOther)
	}))
	mux.HandleFunc("POST /settings/sign-in/{id}/delete", p.signedIn(areaSettings, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		if err := p.DeleteProvider(actor(r), r.PathValue("id")); err != nil {
			http.Error(w, capital(err.Error())+".", http.StatusNotFound)
			return
		}
		http.Redirect(w, r, "/settings/sign-in?saved=removed", http.StatusSeeOther)
	}))
}
