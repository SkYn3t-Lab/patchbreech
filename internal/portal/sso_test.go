// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"html"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// fakeProvider is an identity provider that speaks as much OpenID Connect
// as the portal uses, and checks what the portal sends it as a real one
// does: the client's secret, the address to come back to, the proof key.
type fakeProvider struct {
	mu             sync.Mutex
	key            *rsa.PublicKey
	sign           func(claims map[string]any) string
	issuer         string
	client, secret string
	// subject is who the provider says has signed in.
	subject string
	// scope is what the portal has to ask for, "openid" when empty.
	scope string
	// change, when set, alters what an ID token says before it is signed.
	change func(claims map[string]any)
	// asks makes the provider show a page with a link back in place of
	// sending the browser back at once: what a person meets who has to
	// sign in there. A browser then arrives at the portal from the
	// provider's page, which is another site.
	asks bool
	// samlChange alters a SAML answer before it is signed, and samlKey
	// signs it with another key than the provider's own.
	samlChange func(string) string
	samlKey    *rsa.PrivateKey
	// says is the issuer the provider's own description names, when that
	// is to differ from where it is.
	says  string
	codes map[string]map[string]string
	srv   *http.Server
}

var fakeKey = sync.OnceValue(func() *rsa.PrivateKey {
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	return k
})

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// signedWith is a token of three parts, signed with a key under a name.
func signedWith(k *rsa.PrivateKey, kid, alg string, claims map[string]any) string {
	head, _ := json.Marshal(map[string]string{"alg": alg, "kid": kid, "typ": "JWT"})
	body, _ := json.Marshal(claims)
	text := b64(head) + "." + b64(body)
	sum := sha256.Sum256([]byte(text))
	sig, err := rsa.SignPKCS1v15(rand.Reader, k, crypto.SHA256, sum[:])
	if err != nil {
		panic(err)
	}
	return text + "." + b64(sig)
}

// startFakeProvider serves a provider on a port of this machine: any free
// one when port is empty.
func startFakeProvider(port string) (*fakeProvider, error) {
	l, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		return nil, err
	}
	k := fakeKey()
	f := &fakeProvider{key: &k.PublicKey, issuer: "http://" + l.Addr().String(), client: "portal-client", secret: "a secret & its signs: +/=", subject: "subject-of-ann", codes: map[string]map[string]string{}}
	f.sign = func(claims map[string]any) string { return signedWith(k, "key-1", "RS256", claims) }
	mux := http.NewServeMux()
	answer := func(w http.ResponseWriter, status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		says := f.says
		f.mu.Unlock()
		if says == "" {
			says = f.issuer
		}
		answer(w, 200, map[string]any{"issuer": says, "authorization_endpoint": f.issuer + "/authorize", "token_endpoint": f.issuer + "/token", "jwks_uri": f.issuer + "/keys", "end_session_endpoint": f.issuer + "/logout?keep=1"})
	})
	mux.HandleFunc("GET /keys", func(w http.ResponseWriter, r *http.Request) {
		answer(w, 200, map[string]any{"keys": []map[string]string{{"kty": "RSA", "use": "sig", "kid": "key-1", "n": b64(f.key.N.Bytes()), "e": "AQAB"}}})
	})
	mux.HandleFunc("GET /authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		back, err := url.Parse(q.Get("redirect_uri"))
		f.mu.Lock()
		scope := f.scope
		f.mu.Unlock()
		if scope == "" {
			scope = "openid"
		}
		if q.Get("client_id") != f.client || q.Get("response_type") != "code" || q.Get("scope") != scope || q.Get("code_challenge_method") != "S256" ||
			len(q.Get("code_challenge")) != 43 || q.Get("state") == "" || q.Get("nonce") == "" || err != nil || !strings.HasPrefix(back.Path, "/login/sso/") || !strings.HasSuffix(back.Path, "/back") {
			http.Error(w, "the provider was asked for a sign-in it does not understand: "+r.URL.RawQuery, 400)
			return
		}
		code := newSecret(16)
		f.mu.Lock()
		f.codes[code] = map[string]string{"nonce": q.Get("nonce"), "challenge": q.Get("code_challenge"), "redirect": q.Get("redirect_uri"), "subject": f.subject}
		f.mu.Unlock()
		back.RawQuery = url.Values{"code": {code}, "state": {q.Get("state")}}.Encode()
		if f.asks {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, `<!doctype html><title>Stand-in provider</title><p><a id="go" href="`+html.EscapeString(back.String())+`">Sign in as `+html.EscapeString(f.subject)+`</a>`)
			return
		}
		http.Redirect(w, r, back.String(), http.StatusFound)
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		id, secret, _ := r.BasicAuth()
		id, _ = url.QueryUnescape(id)
		secret, _ = url.QueryUnescape(secret)
		if id != f.client || secret != f.secret {
			answer(w, 401, map[string]string{"error": "invalid_client", "error_description": "that is not the client's secret"})
			return
		}
		f.mu.Lock()
		was := f.codes[r.PostFormValue("code")]
		delete(f.codes, r.PostFormValue("code"))
		change := f.change
		f.mu.Unlock()
		proof := sha256.Sum256([]byte(r.PostFormValue("code_verifier")))
		if was == nil || r.PostFormValue("grant_type") != "authorization_code" || was["redirect"] != r.PostFormValue("redirect_uri") || was["challenge"] != b64(proof[:]) {
			answer(w, 400, map[string]string{"error": "invalid_grant", "error_description": "the code, its proof or the address does not fit"})
			return
		}
		now := time.Now().Unix()
		claims := map[string]any{"iss": f.issuer, "sub": was["subject"], "aud": f.client, "exp": now + 300, "iat": now, "nonce": was["nonce"]}
		if change != nil {
			change(claims)
		}
		answer(w, 200, map[string]any{"token_type": "Bearer", "access_token": "not used", "id_token": f.sign(claims)})
	})
	f.samlRoutes(mux)
	f.srv = &http.Server{Handler: mux}
	go f.srv.Serve(l)
	return f, nil
}

// TestSSOStandIn serves the provider for the test that uses a browser,
// until it is interrupted. It does nothing unless that test started it.
func TestSSOStandIn(t *testing.T) {
	port := os.Getenv("PB_SSO_STANDIN_PORT")
	if port == "" {
		t.Skip("only for tests/browser/sso.py")
	}
	f, err := startFakeProvider(port)
	if err != nil {
		t.Fatal(err)
	}
	f.asks = true
	// The secret goes into the folder of secrets the portal is started
	// with, under the name the browser test gives the provider's row.
	os.WriteFile(os.Getenv("PB_SSO_STANDIN_SECRET"), []byte(f.secret+"\n"), 0o600)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	<-stop
	f.srv.Close()
}

// caller is one browser, which goes where it is sent only when told to.
type caller struct {
	t      *testing.T
	client *http.Client
}

func newCaller(t *testing.T) *caller {
	jar, _ := cookiejar.New(nil)
	return &caller{t, &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// get reads a page and returns its status, its text and where it sends
// the browser next: by a redirect, or by itself after it is shown.
func (b *caller) get(address string) (int, string, string) {
	b.t.Helper()
	resp, err := b.client.Get(address)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	next := resp.Header.Get("Location")
	if _, to, ok := strings.Cut(resp.Header.Get("Refresh"), "url="); ok {
		next = to
	}
	return resp.StatusCode, string(body), next
}

func setUpSSO(t *testing.T) (*site, *fakeProvider) {
	t.Helper()
	s := newSite(t)
	f, err := startFakeProvider("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.srv.Close() })
	s.p.sso.folder = t.TempDir()
	if err := os.WriteFile(filepath.Join(s.p.sso.folder, "acme-secret"), []byte(f.secret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.p.SaveProvider(builtIn, SSOProvider{ID: "acme", Name: "Acme", Kind: kindOIDC, Issuer: f.issuer, Client: f.client, Secret: "acme-secret"}, true); err != nil {
		t.Fatalf("adding the provider: %v", err)
	}
	return s, f
}

// connected says whether an account is connected to a provider.
func connected(s *site, account, provider string) bool {
	s.p.mu.Lock()
	defer s.p.done()
	for _, l := range s.p.accounts[account].SSO {
		if l.Provider == provider {
			return true
		}
	}
	return false
}

// throughProvider follows a browser from the page that sends it to the
// provider, through the provider, back to the portal, and returns what
// the portal answered and the address the provider sent the browser to.
func throughProvider(t *testing.T, b *caller, to string, f *fakeProvider) (status int, body, next, back string) {
	t.Helper()
	if !strings.HasPrefix(to, f.issuer+"/authorize?") {
		t.Fatalf("the portal sends the browser to %s, which is not the provider's sign-in address", to)
	}
	status, body, back = b.get(to)
	if status != http.StatusFound {
		t.Fatalf("the provider answered %d %s", status, body)
	}
	status, body, next = b.get(back)
	return status, body, next, back
}

func TestSingleSignOn(t *testing.T) {
	defer logs.Reset()
	s, f := setUpSSO(t)
	base := s.srv.URL

	// The sign-in page offers it, by the name the settings give.
	stranger := newCaller(t)
	if _, page, _ := stranger.get(base + "/login"); !strings.Contains(page, `href="/login/sso/acme">Sign in with Acme</a>`) {
		t.Fatalf("the sign-in page does not offer single sign-on: %s", page)
	}

	// Somebody the provider knows and no account is connected to is not
	// signed in.
	_, _, to := stranger.get(base + "/login/sso/acme")
	status, body, _, _ := throughProvider(t, stranger, to, f)
	if status != http.StatusUnauthorized || !strings.Contains(body, "no account here that may sign in is connected") {
		t.Fatalf("a person with no connected account: %d %s", status, body)
	}

	// Ann connects her account from her account page.
	ann := s.account("ann", "viewer")
	if _, page := ann.get("/account"); !strings.Contains(page, "not connected") || !strings.Contains(page, `action="/account/sso/acme/connect"`) {
		t.Fatalf("the account page does not offer to connect: %s", page)
	}
	annBrowser := &caller{t, ann.client}
	req := url.Values{"csrf": {ann.csrf}}
	resp, err := ann.client.PostForm(base+"/account/sso/acme/connect", req)
	if err != nil || resp.StatusCode != http.StatusForbidden || resp.Header.Get("Refresh") != "" {
		t.Fatalf("connecting without the password: %v %v", resp, err)
	}
	resp.Body.Close()
	req.Set("current", "ann-password-12345")
	resp, err = ann.client.PostForm(base+"/account/sso/acme/connect", req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("starting to connect: %v %v", resp, err)
	}
	resp.Body.Close()
	_, to, _ = strings.Cut(resp.Header.Get("Refresh"), "url=")
	status, body, next, _ := throughProvider(t, annBrowser, to, f)
	if status != 200 || next != "/account?saved=sso" {
		t.Fatalf("connecting: %d, then to %q: %s", status, next, body)
	}
	if _, page := ann.get("/account?saved=sso"); !strings.Contains(page, `<span class="label ok">connected</span>`) || !strings.Contains(page, "Your account is connected.") {
		t.Fatalf("the account page after connecting: %s", page)
	}
	if !connected(s, "ann", "acme") {
		t.Fatal("ann is not connected")
	}

	// From then on a browser that has never been here signs in as ann.
	fresh := newCaller(t)
	_, _, to = fresh.get(base + "/login/sso/acme")
	status, body, next, back := throughProvider(t, fresh, to, f)
	if status != 200 || next != "/" {
		t.Fatalf("signing in: %d, then to %q: %s", status, next, body)
	}
	if status, page, _ := fresh.get(base + "/account"); status != 200 || !strings.Contains(page, "ann") {
		t.Fatalf("the account page of whoever signed in: %d", status)
	}
	found := false
	s.p.mu.Lock()
	events := append([]Event(nil), s.p.events...)
	s.p.done()
	for _, e := range events {
		found = found || e.Who == "ann" && e.What == "Signed in through Acme"
	}
	if !found {
		t.Error("the activity record does not say ann signed in through the provider")
	}

	// An answer is taken once.
	if status, body, _ := fresh.get(back); status != http.StatusBadRequest || !strings.Contains(body, "already used") {
		t.Errorf("the same answer a second time: %d %s", status, body)
	}
	// And only from the browser that asked.
	asker, thief := newCaller(t), newCaller(t)
	_, _, to = asker.get(base + "/login/sso/acme")
	_, _, back = asker.get(to)
	if status, _, _ := thief.get(back); status != http.StatusBadRequest {
		t.Errorf("an answer brought by another browser: %d", status)
	}
	if status, _, _ := asker.get(back); status != http.StatusBadRequest {
		t.Errorf("an answer another browser already brought: %d", status)
	}

	// One person at the provider is one account here.
	bob := s.account("bob", "viewer")
	resp, _ = bob.client.PostForm(base+"/account/sso/acme/connect", url.Values{"csrf": {bob.csrf}, "current": {"bob-password-12345"}})
	resp.Body.Close()
	_, to, _ = strings.Cut(resp.Header.Get("Refresh"), "url=")
	if status, body, _, _ := throughProvider(t, &caller{t, bob.client}, to, f); status != http.StatusConflict || !strings.Contains(body, "already connected to another account") {
		t.Errorf("a second account for the same person: %d %s", status, body)
	}
	if connected(s, "bob", "acme") {
		t.Error("bob is connected to ann's person")
	}

	// An account that is turned off does not sign in this way either.
	if err := s.p.ChangeAccount(builtIn, "ann", "disable", ""); err != nil {
		t.Fatal(err)
	}
	off := newCaller(t)
	_, _, to = off.get(base + "/login/sso/acme")
	if status, _, _, _ := throughProvider(t, off, to, f); status != http.StatusUnauthorized {
		t.Errorf("an account that is turned off signed in: %d", status)
	}
	s.p.ChangeAccount(builtIn, "ann", "enable", "")

	// Whoever manages accounts can end a connection, and so can its owner.
	if err := s.p.ChangeAccount(builtIn, "ann", "sso-off", ""); err != nil || connected(s, "ann", "acme") {
		t.Fatalf("ending ann's connection: %v", err)
	}
	gone := newCaller(t)
	_, _, to = gone.get(base + "/login/sso/acme")
	if status, _, _, _ := throughProvider(t, gone, to, f); status != http.StatusUnauthorized {
		t.Errorf("an account that is no longer connected signed in: %d", status)
	}

	// A provider that is not who the settings say is not used.
	f.mu.Lock()
	f.says = "https://other.example"
	f.mu.Unlock()
	s.p.sso.oidc = nil
	if status, body, _ := newCaller(t).get(base + "/login/sso/acme"); status != http.StatusBadGateway || !strings.Contains(body, "says its issuer address is") {
		t.Errorf("a provider that names another issuer: %d %s", status, body)
	}

	// Without the secret's file there is no button and no way in, and the
	// page of providers says which file is missing.
	os.Remove(filepath.Join(s.p.sso.folder, "acme-secret"))
	if _, page, _ := newCaller(t).get(base + "/login"); strings.Contains(page, "/login/sso") {
		t.Error("the sign-in page offers single sign-on with no secret")
	}
	if status, _, _ := newCaller(t).get(base + "/login/sso/acme"); status != http.StatusNotFound {
		t.Errorf("single sign-on with no secret: %d", status)
	}
	acme, _ := s.p.provider("acme")
	if said := s.p.providerLacks(acme); !strings.Contains(said, "acme-secret is not in the folder of secrets") {
		t.Errorf("a provider whose secret is missing is said to lack: %s", said)
	}
	s.p.sso.folder = ""
	if said := s.p.providerLacks(acme); !strings.Contains(said, "--sso-secrets") {
		t.Errorf("a provider of a portal with no folder of secrets is said to lack: %s", said)
	}
	// A provider nobody made has no page.
	if status, _, _ := newCaller(t).get(base + "/login/sso/nobody"); status != http.StatusNotFound {
		t.Errorf("a provider that is not there: %d", status)
	}
}

// A token the provider's key did not sign, or that is for somebody else,
// or old, or an answer to another sign-in, is refused.
func TestSSORefusesATokenThatIsNotRight(t *testing.T) {
	defer logs.Reset()
	s, f := setUpSSO(t)
	if err := s.p.AddAccount(builtIn, "ann", "viewer", "ann-password-12345", ""); err != nil {
		t.Fatal(err)
	}
	s.p.mu.Lock()
	s.p.accounts["ann"].SSO = []SSOLink{{Provider: "acme", Issuer: f.issuer, Subject: f.subject}}
	s.p.done()
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	good := f.sign
	for name, c := range map[string]struct {
		change func(map[string]any)
		sign   func(map[string]any) string
		says   string
	}{
		"as it should be":       {nil, nil, ""},
		"another issuer":        {func(c map[string]any) { c["iss"] = "https://other.example" }, nil, "not from the provider"},
		"another audience":      {func(c map[string]any) { c["aud"] = "another-client" }, nil, "made for another application"},
		"two audiences":         {func(c map[string]any) { c["aud"] = []string{f.client, "another-client"} }, nil, "made for another application"},
		"another party":         {func(c map[string]any) { c["azp"] = "another-client" }, nil, "made for another application"},
		"expired":               {func(c map[string]any) { c["exp"] = time.Now().Unix() - 3600 }, nil, "has expired"},
		"not good yet":          {func(c map[string]any) { c["nbf"] = time.Now().Unix() + 3600 }, nil, "not good yet"},
		"another nonce":         {func(c map[string]any) { c["nonce"] = "from another sign-in" }, nil, "does not answer this sign-in"},
		"no subject":            {func(c map[string]any) { delete(c, "sub") }, nil, "does not say who signed in"},
		"signed by another key": {nil, func(c map[string]any) string { return signedWith(other, "key-1", "RS256", c) }, "signature is not the provider"},
		"a key nobody lists":    {nil, func(c map[string]any) string { return signedWith(other, "key-9", "RS256", c) }, "a key the provider does not list"},
		"not signed":            {nil, func(c map[string]any) string { return signedWith(other, "key-1", "none", c) }, "takes RS256, ES256 and ES384"},
		"signed with a secret":  {nil, func(c map[string]any) string { return signedWith(other, "key-1", "HS256", c) }, "takes RS256, ES256 and ES384"},
	} {
		f.mu.Lock()
		f.change, f.sign = c.change, good
		if c.sign != nil {
			f.sign = c.sign
		}
		f.mu.Unlock()
		b := newCaller(t)
		_, _, to := b.get(s.srv.URL + "/login/sso/acme")
		status, body, next, _ := throughProvider(t, b, to, f)
		if c.says == "" {
			if status != 200 || next != "/" {
				t.Errorf("%s: %d %s", name, status, body)
			}
			continue
		}
		if status != http.StatusUnauthorized || !strings.Contains(body, c.says) {
			t.Errorf("%s: %d, and the page does not say %q: %s", name, status, c.says, body)
		}
		if _, _, to := b.get(s.srv.URL + "/account"); to != "/login" {
			t.Errorf("%s: the browser is signed in", name)
		}
	}
	f.mu.Lock()
	f.change, f.sign = nil, good
	f.mu.Unlock()

	// A wrong secret is said to be that, by the provider and then the page.
	os.WriteFile(filepath.Join(s.p.sso.folder, "acme-secret"), []byte("not the secret\n"), 0o600)
	b := newCaller(t)
	_, _, to := b.get(s.srv.URL + "/login/sso/acme")
	if status, body, _, _ := throughProvider(t, b, to, f); status != http.StatusBadGateway || !strings.Contains(body, "is not what the provider has") {
		t.Errorf("a wrong secret: %d %s", status, body)
	}
}

func TestAProviderIsChecked(t *testing.T) {
	good := SSOProvider{ID: "acme", Name: "Acme", Kind: kindOIDC, Issuer: "https://example.okta.com", Client: "0oa1b2c3", Secret: "acme-secret"}
	if _, err := checkProvider(good); err != nil {
		t.Fatalf("a good provider: %v", err)
	}
	for issuer, fine := range map[string]bool{
		"https://example.okta.com":                          true,
		"https://login.example.com/00000000-0000-0000/v2.0": true,
		"http://127.0.0.1:8080":                             true,
		"http://localhost:8080/realms/a":                    true,
		"http://example.com":                                false,
		"example.com":                                       false,
		"https://example.com/?a=b":                          false,
		"https://example.com/#a":                            false,
		"https://user:pass@example.com":                     false,
		"ftp://example.com":                                 false,
	} {
		v := good
		v.Issuer = issuer
		if _, err := checkProvider(v); (err == nil) != fine {
			t.Errorf("the issuer address %q: %v", issuer, err)
		}
	}
	for name, change := range map[string]func(*SSOProvider){
		"an ID with a capital":                      func(v *SSOProvider) { v.ID = "Acme" },
		"an ID of one letter":                       func(v *SSOProvider) { v.ID = "a" },
		"an ID with a slash":                        func(v *SSOProvider) { v.ID = "a/b" },
		"no name":                                   func(v *SSOProvider) { v.Name = "" },
		"a name of 41 characters":                   func(v *SSOProvider) { v.Name = strings.Repeat("a", 41) },
		"a client ID with a space":                  func(v *SSOProvider) { v.Client = "a client" },
		"no client ID":                              func(v *SSOProvider) { v.Client = "" },
		"a secret typed where its file's name goes": func(v *SSOProvider) { v.Secret = "a secret & its signs: +/=" },
		"a file in another folder":                  func(v *SSOProvider) { v.Secret = "../other/secret" },
		"a hidden file":                             func(v *SSOProvider) { v.Secret = ".secret" },
		"no kind":                                   func(v *SSOProvider) { v.Kind = "" },
		"SAML with metadata in the clear":           func(v *SSOProvider) { v.Kind, v.Metadata = kindSAML, "http://idp.example/metadata" },
		"SAML with no metadata":                     func(v *SSOProvider) { v.Kind = kindSAML },
	} {
		v := good
		change(&v)
		if _, err := checkProvider(v); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
	// A SAML provider keeps nothing of OpenID Connect, and the other way.
	v, err := checkProvider(SSOProvider{ID: "idp", Name: "IdP", Kind: kindSAML, Metadata: "https://idp.example/metadata", Issuer: "https://x.example", Client: "c", Secret: "s"})
	if err != nil || v.Issuer != "" || v.Client != "" || v.Secret != "" {
		t.Errorf("a SAML provider: %+v %v", v, err)
	}
}

// Providers are rows: several at once, each with its own button, and what
// happens to accounts' connections when one changes or goes.
func TestSeveralProviders(t *testing.T) {
	defer logs.Reset()
	s, f := setUpSSO(t)
	second, err := startFakeProvider("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { second.srv.Close() })
	second.subject = "ann-at-the-second"
	os.WriteFile(filepath.Join(s.p.sso.folder, "second-secret"), []byte(second.secret+"\n"), 0o600)
	add := func(v SSOProvider) error { return s.p.SaveProvider(builtIn, v, true) }
	if err := add(SSOProvider{ID: "second", Name: "Second", Kind: kindOIDC, Issuer: second.issuer, Client: second.client, Secret: "second-secret"}); err != nil {
		t.Fatal(err)
	}
	if err := add(SSOProvider{ID: "second", Name: "Third", Kind: kindOIDC, Issuer: second.issuer, Client: second.client, Secret: "second-secret"}); err == nil {
		t.Error("a second provider with the same ID was added")
	}
	if err := add(SSOProvider{ID: "third", Name: "acme", Kind: kindOIDC, Issuer: second.issuer, Client: second.client, Secret: "second-secret"}); err == nil {
		t.Error("a second provider with the same name was added")
	}
	_, page, _ := newCaller(t).get(s.srv.URL + "/login")
	if !strings.Contains(page, `href="/login/sso/acme">Sign in with Acme</a>`) || !strings.Contains(page, `href="/login/sso/second">Sign in with Second</a>`) {
		t.Fatalf("the sign-in page with two providers: %s", page)
	}

	// Ann connects to both, and each button signs her in.
	ann := s.account("ann", "viewer")
	for id, provider := range map[string]*fakeProvider{"acme": f, "second": second} {
		resp, err := ann.client.PostForm(s.srv.URL+"/account/sso/"+id+"/connect", url.Values{"csrf": {ann.csrf}, "current": {"ann-password-12345"}})
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("starting to connect to %s: %v %v", id, resp, err)
		}
		resp.Body.Close()
		_, to, _ := strings.Cut(resp.Header.Get("Refresh"), "url=")
		if status, body, next, _ := throughProvider(t, &caller{t, ann.client}, to, provider); status != 200 || next != "/account?saved=sso" {
			t.Fatalf("connecting to %s: %d %s", id, status, body)
		}
		fresh := newCaller(t)
		_, _, to = fresh.get(s.srv.URL + "/login/sso/" + id)
		if status, body, next, _ := throughProvider(t, fresh, to, provider); status != 200 || next != "/" {
			t.Errorf("signing in through %s: %d %s", id, status, body)
		}
	}
	// An answer for one provider is not taken at another's address.
	cross := newCaller(t)
	_, _, to := cross.get(s.srv.URL + "/login/sso/acme")
	_, _, back := cross.get(to)
	if status, _, _ := cross.get(strings.Replace(back, "/login/sso/acme/back", "/login/sso/second/back", 1)); status != http.StatusBadRequest {
		t.Errorf("an answer brought to another provider's address: %d", status)
	}

	// Turned off, a provider has no button and takes nobody, and keeps its
	// connections.
	acme, _ := s.p.provider("acme")
	acme.Off = true
	if err := s.p.SaveProvider(builtIn, acme, false); err != nil {
		t.Fatal(err)
	}
	if _, page, _ := newCaller(t).get(s.srv.URL + "/login"); strings.Contains(page, "/login/sso/acme") || !connected(s, "ann", "acme") {
		t.Error("a provider that is turned off is offered, or lost its connections")
	}
	// Pointed at another issuer, its connections end: who a person is at
	// one provider says nothing of who they are at another.
	acme.Off, acme.Issuer = false, second.issuer
	if err := s.p.SaveProvider(builtIn, acme, false); err != nil || connected(s, "ann", "acme") || !connected(s, "ann", "second") {
		t.Errorf("pointing a provider at another issuer: %v", err)
	}
	// Its kind cannot change.
	acme.Kind, acme.Metadata = kindSAML, "https://idp.example/metadata"
	if err := s.p.SaveProvider(builtIn, acme, false); err == nil {
		t.Error("a provider's kind was changed")
	}
	// Removed, a provider takes its connections with it.
	if err := s.p.DeleteProvider(builtIn, "second"); err != nil || connected(s, "ann", "second") {
		t.Errorf("removing a provider: %v", err)
	}
	if err := s.p.DeleteProvider(builtIn, "second"); err == nil {
		t.Error("a provider that is gone was removed again")
	}
}
