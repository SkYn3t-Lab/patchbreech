// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"bytes"
	"compress/flate"
	"crypto/rsa"
	"encoding/base64"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// samlRoutes makes the stand-in provider speak SAML as well: its metadata,
// and a sign-on address that answers a request with a page whose form
// posts a signed answer back, as a provider's page does.
func (f *fakeProvider) samlRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /saml/metadata", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/samlmetadata+xml")
		io.WriteString(w, fakeSAMLMetadata(nil, f.issuer+"/saml", f.issuer+"/saml/sso", fakeKey()))
	})
	mux.HandleFunc("GET /saml/sso", func(w http.ResponseWriter, r *http.Request) {
		packed, err := base64.StdEncoding.DecodeString(r.URL.Query().Get("SAMLRequest"))
		doc, _ := io.ReadAll(flate.NewReader(bytes.NewReader(packed)))
		root, perr := parseXML(doc)
		if err != nil || perr != nil || !root.is(nsSAMLP, "AuthnRequest") || root.attr("Destination") != f.issuer+"/saml/sso" {
			http.Error(w, "the provider was sent a request it does not understand", 400)
			return
		}
		issuer, _ := root.only(nsSAML, "Issuer")
		consumer := root.attr("AssertionConsumerServiceURL")
		f.mu.Lock()
		change, key, subject := f.samlChange, f.samlKey, f.subject
		f.mu.Unlock()
		if key == nil {
			key = fakeKey()
		}
		answer, err := signXMLDoc(fakeSAMLAnswer(f.issuer+"/saml", textOf(issuer), consumer, root.attr("ID"), subject, time.Now(), change), "_assertion", key, nil)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, `<!doctype html><title>Stand-in provider</title><form method="post" action="`+html.EscapeString(consumer)+`">`+
			`<input type="hidden" name="SAMLResponse" value="`+base64.StdEncoding.EncodeToString([]byte(answer))+`">`+
			`<input type="hidden" name="RelayState" value="`+html.EscapeString(r.URL.Query().Get("RelayState"))+`">`+
			`<button id="go">Sign in as `+html.EscapeString(subject)+`</button></form>`)
	})
}

var formField = regexp.MustCompile(`name="(SAMLResponse|RelayState)" value="([^"]*)"`)
var formAction = regexp.MustCompile(`<form method="post" action="([^"]*)"`)

// throughSAML follows a browser from the page that sends it to the SAML
// provider, through the provider's page and its form, to the portal's
// answer once the browser has come back for what the form brought.
func throughSAML(t *testing.T, b *caller, to string, f *fakeProvider) (status int, body, next string, form url.Values, action string) {
	t.Helper()
	if !strings.HasPrefix(to, f.issuer+"/saml/sso?") {
		t.Fatalf("the portal sends the browser to %s, which is not the provider's sign-on address", to)
	}
	status, page, _ := b.get(to)
	if status != 200 {
		t.Fatalf("the provider answered %d %s", status, page)
	}
	form = url.Values{}
	for _, m := range formField.FindAllStringSubmatch(page, -1) {
		form.Set(m[1], html.UnescapeString(m[2]))
	}
	action = html.UnescapeString(formAction.FindStringSubmatch(page)[1])
	status, body, next = sendForm(t, b, action, form)
	if status != 200 || !strings.Contains(next, "/back?parked=") {
		return status, body, next, form, action
	}
	status, body, next = b.get(strings.TrimSuffix(action, "/acs") + strings.TrimPrefix(next, strings.TrimSuffix(urlPath(action), "/acs")))
	return status, body, next, form, action
}

func urlPath(address string) string {
	u, _ := url.Parse(address)
	return u.Path
}

// sendForm sends a form as a browser would and says what came back.
func sendForm(t *testing.T, b *caller, address string, form url.Values) (int, string, string) {
	t.Helper()
	resp, err := b.client.PostForm(address, form)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	next := resp.Header.Get("Location")
	if _, to, ok := strings.Cut(resp.Header.Get("Refresh"), "url="); ok {
		next = to
	}
	return resp.StatusCode, string(body), next
}

func TestSingleSignOnThroughSAML(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	f, err := startFakeProvider("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.srv.Close() })
	base := s.srv.URL
	if err := s.p.SaveProvider(builtIn, SSOProvider{ID: "corp", Name: "Corp", Kind: kindSAML, Metadata: f.issuer + "/saml/metadata"}, true); err != nil {
		t.Fatal(err)
	}
	// A SAML provider needs no secret, so it is offered at once.
	if _, page, _ := newCaller(t).get(base + "/login"); !strings.Contains(page, `href="/login/sso/corp">Sign in with Corp</a>`) {
		t.Fatalf("the sign-in page does not offer the SAML provider: %s", page)
	}
	// The portal's own metadata names the address the provider posts to.
	if status, own, _ := newCaller(t).get(base + "/login/sso/corp/metadata"); status != 200 || !strings.Contains(own, `Location="`+base+`/login/sso/corp/acs"`) || !strings.Contains(own, `entityID="`+base+`/login/sso/corp/metadata"`) {
		t.Errorf("the portal's own metadata: %d %s", status, own)
	}

	// Somebody no account is connected to is not signed in.
	stranger := newCaller(t)
	_, _, to := stranger.get(base + "/login/sso/corp")
	if status, body, _, _, _ := throughSAML(t, stranger, to, f); status != http.StatusUnauthorized || !strings.Contains(body, "no account here that may sign in is connected") {
		t.Fatalf("a person with no connected account: %d %s", status, body)
	}

	// Ann connects, and from then on a browser that has never been here
	// signs in as her.
	ann := s.account("ann", "viewer")
	resp, err := ann.client.PostForm(base+"/account/sso/corp/connect", url.Values{"csrf": {ann.csrf}, "current": {"ann-password-12345"}})
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("starting to connect: %v %v", resp, err)
	}
	resp.Body.Close()
	_, to, _ = strings.Cut(resp.Header.Get("Refresh"), "url=")
	if status, body, next, _, _ := throughSAML(t, &caller{t, ann.client}, to, f); status != 200 || next != "/account?saved=sso" {
		t.Fatalf("connecting: %d, then to %q: %s", status, next, body)
	}
	if !connected(s, "ann", "corp") {
		t.Fatal("ann is not connected")
	}
	fresh := newCaller(t)
	_, _, to = fresh.get(base + "/login/sso/corp")
	status, body, next, form, action := throughSAML(t, fresh, to, f)
	if status != 200 || next != "/" {
		t.Fatalf("signing in: %d, then to %q: %s", status, next, body)
	}
	if status, page, _ := fresh.get(base + "/account"); status != 200 || !strings.Contains(page, "ann") {
		t.Fatalf("the account page of whoever signed in: %d", status)
	}

	// The same answer posted again is the answer to no sign-in under way.
	if status, _, _ := sendForm(t, fresh, action, form); status != http.StatusBadRequest {
		t.Errorf("an answer posted a second time: %d", status)
	}
	// An answer nobody asked for is not taken.
	if status, _, _ := sendForm(t, newCaller(t), action, url.Values{"SAMLResponse": form["SAMLResponse"]}); status != http.StatusBadRequest {
		t.Errorf("an answer with no sign-in behind it: %d", status)
	}
	// An answer is taken only from the browser that asked: another browser
	// that posts it is sent to come back for it, and is then refused.
	asker, thief := newCaller(t), newCaller(t)
	_, _, to = asker.get(base + "/login/sso/corp")
	_, page, _ := asker.get(to)
	stolen := url.Values{}
	for _, m := range formField.FindAllStringSubmatch(page, -1) {
		stolen.Set(m[1], html.UnescapeString(m[2]))
	}
	status, _, next = sendForm(t, thief, action, stolen)
	if status != 200 || !strings.Contains(next, "/back?parked=") {
		t.Fatalf("posting a stolen answer: %d %s", status, next)
	}
	if status, _, _ := thief.get(base + next); status != http.StatusBadRequest {
		t.Errorf("an answer brought by another browser: %d", status)
	}
	if status, _, _ := sendForm(t, asker, action, stolen); status != http.StatusBadRequest {
		t.Errorf("an answer another browser already brought: %d", status)
	}

	// What the provider can get wrong is said, each in its own words.
	other := fakeOtherKey()
	for name, c := range map[string]struct {
		change func(string) string
		key    *rsa.PrivateKey
		says   string
	}{
		"a name that can change hands": {func(doc string) string {
			return strings.Replace(doc, samlPersistent, "urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress", 1)
		}, nil, "takes a persistent name alone"},
		"signed by somebody else": {nil, other, "not made with a key the provider publishes"},
		"for another audience": {func(doc string) string {
			return strings.Replace(doc, `<saml:Audience>`+base, `<saml:Audience>https://other.example`, 1)
		}, nil, "made for another application"},
	} {
		f.mu.Lock()
		f.samlChange, f.samlKey = c.change, c.key
		f.mu.Unlock()
		b := newCaller(t)
		_, _, to := b.get(base + "/login/sso/corp")
		status, body, _, _, _ := throughSAML(t, b, to, f)
		if status != http.StatusUnauthorized || !strings.Contains(body, c.says) {
			t.Errorf("%s: %d, and the page does not say %q: %s", name, status, c.says, body)
		}
		if _, _, to := b.get(base + "/account"); to != "/login" {
			t.Errorf("%s: the browser is signed in", name)
		}
	}
	f.mu.Lock()
	f.samlChange, f.samlKey = nil, nil
	f.mu.Unlock()

	// An OpenID Connect answer is not taken at a SAML provider's address,
	// nor a SAML answer where none was parked.
	if status, _, _ := newCaller(t).get(base + "/login/sso/corp/back?code=x&state=y"); status != http.StatusBadRequest {
		t.Errorf("a code brought to a SAML provider: %d", status)
	}
	// Metadata that is not a provider's is said to be that.
	bad, _ := s.p.provider("corp")
	bad.Metadata = f.issuer + "/.well-known/openid-configuration"
	if err := s.p.SaveProvider(builtIn, bad, false); err != nil {
		t.Fatal(err)
	}
	if connected(s, "ann", "corp") {
		t.Error("ann is still connected to a provider that now points elsewhere")
	}
	if status, body, _ := newCaller(t).get(base + "/login/sso/corp"); status != http.StatusBadGateway || !strings.Contains(body, "metadata: the document is not well-formed XML") {
		t.Errorf("metadata that is something else: %d %s", status, body)
	}
}
