// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"bytes"
	"compress/flate"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"io"
	"math/big"
	"net/url"
	"strings"
	"testing"
	"time"
)

const (
	fakeIDPEntity = "https://idp.example/saml"
	fakeSPEntity  = "https://portal.example/login/sso/acme/metadata"
	fakeConsumer  = "https://portal.example/login/sso/acme/acs"
)

// fakeCertificate carries a key the way a provider's metadata does.
func fakeCertificate(t testing.TB, key *rsa.PrivateKey) string {
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "idp.example"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		panic(err)
	}
	return base64.StdEncoding.EncodeToString(der)
}

// fakeSAMLMetadata is the metadata of a provider that signs with a key.
func fakeSAMLMetadata(t testing.TB, entity, signOn string, keys ...*rsa.PrivateKey) string {
	doc := `<?xml version="1.0" encoding="UTF-8"?><md:EntityDescriptor xmlns:md="` + nsSAMLMetadata + `" entityID="` + entity + `"><md:IDPSSODescriptor protocolSupportEnumeration="` + nsSAMLP + `">`
	for _, k := range keys {
		doc += `<md:KeyDescriptor use="signing"><ds:KeyInfo xmlns:ds="` + nsDSig + `"><ds:X509Data><ds:X509Certificate>` + fakeCertificate(t, k) + `</ds:X509Certificate></ds:X509Data></ds:KeyInfo></md:KeyDescriptor>`
	}
	return doc + `<md:NameIDFormat>` + samlPersistent + `</md:NameIDFormat>` +
		`<md:SingleSignOnService Binding="` + samlPost + `" Location="` + signOn + `/post"/>` +
		`<md:SingleSignOnService Binding="` + samlRedirect + `" Location="` + signOn + `"/></md:IDPSSODescriptor></md:EntityDescriptor>`
}

// fakeSAMLAnswer is what a provider answers a request with: a response
// that holds one assertion about a person, with a place for the signature
// of each. change alters the document before anything is signed.
func fakeSAMLAnswer(entity, sp, consumer, request, subject string, now time.Time, change func(string) string) string {
	at := func(d time.Duration) string { return now.Add(d).UTC().Format("2006-01-02T15:04:05Z") }
	doc := `<samlp:Response xmlns:samlp="` + nsSAMLP + `" xmlns:saml="` + nsSAML + `" ID="_response" Version="2.0" IssueInstant="` + at(0) + `" Destination="` + consumer + `" InResponseTo="` + request + `">` +
		`<saml:Issuer>` + entity + `</saml:Issuer><!--sign _response--><samlp:Status><samlp:StatusCode Value="` + samlSuccess + `"/></samlp:Status>` +
		`<saml:Assertion ID="_assertion" Version="2.0" IssueInstant="` + at(0) + `"><saml:Issuer>` + entity + `</saml:Issuer><!--sign _assertion-->` +
		`<saml:Subject><saml:NameID Format="` + samlPersistent + `">` + subject + `</saml:NameID>` +
		`<saml:SubjectConfirmation Method="` + samlBearer + `"><saml:SubjectConfirmationData InResponseTo="` + request + `" NotOnOrAfter="` + at(5*time.Minute) + `" Recipient="` + consumer + `"/></saml:SubjectConfirmation></saml:Subject>` +
		`<saml:Conditions NotBefore="` + at(-5*time.Minute) + `" NotOnOrAfter="` + at(time.Hour) + `"><saml:AudienceRestriction><saml:Audience>` + sp + `</saml:Audience></saml:AudienceRestriction></saml:Conditions>` +
		`<saml:AuthnStatement AuthnInstant="` + at(0) + `"><saml:AuthnContext><saml:AuthnContextClassRef>urn:oasis:names:tc:SAML:2.0:ac:classes:Password</saml:AuthnContextClassRef></saml:AuthnContext></saml:AuthnStatement>` +
		`</saml:Assertion></samlp:Response>`
	if change != nil {
		doc = change(doc)
	}
	return doc
}

func TestSAMLMetadataIsRead(t *testing.T) {
	key, next := fakeKey(), fakeOtherKey()
	p, err := samlMetadata([]byte(fakeSAMLMetadata(t, fakeIDPEntity, "https://idp.example/sso", key, next)))
	if err != nil || p.Entity != fakeIDPEntity || p.SignOn != "https://idp.example/sso" || len(p.Keys) != 2 || p.Keys[0].N.Cmp(key.N) != 0 {
		t.Fatalf("metadata: %+v %v", p, err)
	}
	for name, doc := range map[string]string{
		"no sign-on address by redirect": strings.Replace(fakeSAMLMetadata(t, fakeIDPEntity, "https://idp.example/sso", key), samlRedirect, "urn:other", 1),
		"a sign-on address in the clear": fakeSAMLMetadata(t, fakeIDPEntity, "http://idp.example/sso", key),
		"no key":                         fakeSAMLMetadata(t, fakeIDPEntity, "https://idp.example/sso"),
		"no name":                        fakeSAMLMetadata(t, "", "https://idp.example/sso", key),
		"a service provider's metadata":  samlOwnMetadata(fakeSPEntity, fakeConsumer, nil),
		"not metadata":                   `<html><body>Sign in</body></html>`,
	} {
		if _, err := samlMetadata([]byte(doc)); err == nil {
			t.Errorf("%s was taken as a provider's metadata", name)
		}
	}
	// The portal's own metadata is a document another program can read.
	own, err := parseXML([]byte(samlOwnMetadata(fakeSPEntity, fakeConsumer, nil)))
	if err != nil || own.attr("entityID") != fakeSPEntity {
		t.Errorf("the portal's own metadata: %v", err)
	}
}

func TestSAMLRequestIsWhatAProviderReads(t *testing.T) {
	provider := &samlProvider{Entity: fakeIDPEntity, SignOn: "https://idp.example/sso?tenant=one"}
	now := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	to, err := samlRequest(provider, "id0123", fakeSPEntity, fakeConsumer, "the state", now)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(to)
	q := u.Query()
	if u.Host != "idp.example" || q.Get("tenant") != "one" || q.Get("RelayState") != "the state" {
		t.Fatalf("the address: %s", to)
	}
	packed, err := base64.StdEncoding.DecodeString(q.Get("SAMLRequest"))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := io.ReadAll(flate.NewReader(bytes.NewReader(packed)))
	if err != nil {
		t.Fatal(err)
	}
	root, err := parseXML(doc)
	if err != nil || !root.is(nsSAMLP, "AuthnRequest") {
		t.Fatalf("the request: %v %s", err, doc)
	}
	issuer, _ := root.only(nsSAML, "Issuer")
	policy, _ := root.only(nsSAMLP, "NameIDPolicy")
	for what, pair := range map[string][2]string{
		"ID": {root.attr("ID"), "id0123"}, "Version": {root.attr("Version"), "2.0"}, "IssueInstant": {root.attr("IssueInstant"), "2026-03-04T05:06:07Z"},
		"Destination": {root.attr("Destination"), provider.SignOn}, "ProtocolBinding": {root.attr("ProtocolBinding"), samlPost},
		"AssertionConsumerServiceURL": {root.attr("AssertionConsumerServiceURL"), fakeConsumer}, "Issuer": {textOf(issuer), fakeSPEntity},
		"NameIDPolicy Format": {policy.attr("Format"), samlPersistent},
	} {
		if pair[0] != pair[1] {
			t.Errorf("the request's %s is %q, want %q", what, pair[0], pair[1])
		}
	}
}

func TestSAMLAnswerIsChecked(t *testing.T) {
	key, other := fakeKey(), fakeOtherKey()
	provider := &samlProvider{Entity: fakeIDPEntity, SignOn: "https://idp.example/sso", Keys: []*rsa.PublicKey{&key.PublicKey}}
	asked := samlAsked{Request: "id-request-1", Entity: fakeSPEntity, Consumer: fakeConsumer}
	now := time.Now()
	answer := func(change func(string) string) string {
		return fakeSAMLAnswer(fakeIDPEntity, fakeSPEntity, fakeConsumer, asked.Request, "subject-of-ann", now, change)
	}
	swap := func(old, new string) func(string) string {
		return func(doc string) string {
			if !strings.Contains(doc, old) {
				t.Fatalf("the answer does not hold %q to change", old)
			}
			return strings.Replace(doc, old, new, 1)
		}
	}
	at := func(d time.Duration) string { return now.Add(d).UTC().Format("2006-01-02T15:04:05Z") }

	// Signed either way, it says who signed in.
	for name, doc := range map[string]string{
		"the assertion signed":   signXML(t, answer(nil), "_assertion", key, nil),
		"the response signed":    signXML(t, answer(nil), "_response", key, nil),
		"both signed":            signXML(t, signXML(t, answer(nil), "_assertion", key, nil), "_response", key, nil),
		"with another condition": signXML(t, answer(swap(`</saml:Conditions>`, `<saml:OneTimeUse/></saml:Conditions>`)), "_assertion", key, nil),
	} {
		if subject, err := samlSubject([]byte(doc), provider, asked, now); err != nil || subject != "subject-of-ann" {
			t.Errorf("%s: %q %v", name, subject, err)
		}
	}

	for name, c := range map[string]struct {
		change func(string) string
		says   string
	}{
		"not signed at all":            {nil, ""},
		"another provider":             {swap(`<saml:Assertion ID="_assertion" Version="2.0" IssueInstant="`+at(0)+`"><saml:Issuer>`+fakeIDPEntity, `<saml:Assertion ID="_assertion" Version="2.0" IssueInstant="`+at(0)+`"><saml:Issuer>https://other.example`), "not from the provider"},
		"another audience":             {swap(`<saml:Audience>`+fakeSPEntity, `<saml:Audience>https://other.example`), "made for another application"},
		"no audience":                  {swap(`<saml:AudienceRestriction><saml:Audience>`+fakeSPEntity+`</saml:Audience></saml:AudienceRestriction>`, ``), "does not say whom it is for"},
		"another recipient":            {swap(`Recipient="`+fakeConsumer, `Recipient="https://other.example/acs`), "not one for this portal to take now"},
		"an answer to another request": {swap(`<saml:SubjectConfirmationData InResponseTo="`+asked.Request, `<saml:SubjectConfirmationData InResponseTo="id-another`), "not one for this portal to take now"},
		"too old to deliver":           {swap(`NotOnOrAfter="`+at(5*time.Minute)+`" Recipient`, `NotOnOrAfter="`+at(-5*time.Minute)+`" Recipient`), "not one for this portal to take now"},
		"expired":                      {swap(`NotOnOrAfter="`+at(time.Hour)+`"><saml:AudienceRestriction>`, `NotOnOrAfter="`+at(-time.Hour)+`"><saml:AudienceRestriction>`), "has expired"},
		"not good yet":                 {swap(`<saml:Conditions NotBefore="`+at(-5*time.Minute), `<saml:Conditions NotBefore="`+at(time.Hour)), "not good yet"},
		"a name that can change hands": {swap(`<saml:NameID Format="`+samlPersistent, `<saml:NameID Format="urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress`), "takes a persistent name alone"},
		"no name":                      {swap(`>subject-of-ann</saml:NameID>`, `></saml:NameID>`), "does not say who signed in"},
		"a condition nobody knows":     {swap(`</saml:Conditions>`, `<saml:Unknown/></saml:Conditions>`), "a condition the portal does not know"},
		"no sign-in said":              {swap(`<saml:AuthnStatement `, `<saml:Statement `), ""},
		"an encrypted assertion":       {swap(`<samlp:Status>`, `<saml:EncryptedAssertion/><samlp:Status>`), "encrypts its assertion"},
		"SAML 1.1":                     {swap(`<saml:Assertion ID="_assertion" Version="2.0"`, `<saml:Assertion ID="_assertion" Version="1.1"`), "not SAML 2.0"},
	} {
		doc := answer(c.change)
		switch name {
		case "not signed at all":
			c.says = "is not signed"
		case "no sign-in said":
			doc = strings.Replace(doc, "</saml:AuthnStatement>", "</saml:Statement>", 1)
			c.says = "does not say the person signed in"
			doc = signXML(t, doc, "_assertion", key, nil)
		default:
			doc = signXML(t, doc, "_assertion", key, nil)
		}
		subject, err := samlSubject([]byte(doc), provider, asked, now)
		if err == nil || subject != "" || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %q %v, and it should say %q", name, subject, err, c.says)
		}
	}

	good := signXML(t, answer(nil), "_assertion", key, nil)
	for name, c := range map[string]struct {
		doc  string
		says string
	}{
		"signed by somebody else":        {signXML(t, answer(nil), "_assertion", other, nil), "not made with a key the provider publishes"},
		"the name changed after signing": {strings.Replace(good, "subject-of-ann", "subject-of-bob", 1), "something other than the element"},
		// The signed assertion is kept, where a reader that looks for the
		// signed ID finds it, and a forged one is put where a reader that
		// takes the first assertion finds that.
		"a forged assertion beside the signed one": {strings.Replace(good, `<saml:Assertion ID="_assertion"`,
			`<saml:Assertion ID="_forged" Version="2.0"><saml:Issuer>`+fakeIDPEntity+`</saml:Issuer><saml:Subject><saml:NameID Format="`+samlPersistent+`">subject-of-bob</saml:NameID></saml:Subject></saml:Assertion><saml:Assertion ID="_assertion"`, 1),
			"not exactly one assertion"},
		"the signed assertion moved inside a forged one": {strings.Replace(strings.Replace(good, `<saml:Assertion ID="_assertion"`,
			`<saml:Assertion ID="_forged" Version="2.0"><saml:Issuer>`+fakeIDPEntity+`</saml:Issuer><saml:Subject><saml:NameID Format="`+samlPersistent+`">subject-of-bob</saml:NameID></saml:Subject><saml:Advice><saml:Assertion ID="_assertion"`, 1),
			`</saml:Assertion></samlp:Response>`, `</saml:Assertion></saml:Advice></saml:Assertion></samlp:Response>`, 1), "is not signed"},
		"a comment in the name, added after signing": {strings.Replace(good, "subject-of-ann", "subject-of-<!-- -->ann", 1), ""},
		"a failure":            {strings.Replace(good, samlSuccess, "urn:oasis:names:tc:SAML:2.0:status:Responder", 1), "did not sign you in"},
		"for another address":  {strings.Replace(good, `Destination="`+fakeConsumer, `Destination="https://other.example/acs`, 1), "meant for another address"},
		"to another request":   {strings.Replace(good, `InResponseTo="`+asked.Request+`"><saml:Issuer>`, `InResponseTo="id-another"><saml:Issuer>`, 1), "does not answer this sign-in"},
		"nobody asked for":     {strings.Replace(good, ` InResponseTo="`+asked.Request+`"><saml:Issuer>`, `><saml:Issuer>`, 1), "does not answer this sign-in"},
		"not XML":              {"SAMLResponse", "not well-formed"},
		"a request sent back":  {`<samlp:AuthnRequest xmlns:samlp="` + nsSAMLP + `"/>`, "not a SAML response"},
		"with a DOCTYPE in it": {`<!DOCTYPE x [<!ENTITY e "subject-of-bob">]>` + good, "DOCTYPE"},
	} {
		subject, err := samlSubject([]byte(c.doc), provider, asked, now)
		if name == "a comment in the name, added after signing" {
			// A comment changes neither the canonical form nor what is
			// read: the whole name, and never the half before the comment.
			if err != nil || subject != "subject-of-ann" {
				t.Errorf("%s: %q %v", name, subject, err)
			}
			continue
		}
		if err == nil || subject != "" || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %q %v, and it should say %q", name, subject, err, c.says)
		}
	}
	// An answer is not good an hour later.
	if _, err := samlSubject([]byte(good), provider, asked, now.Add(time.Hour)); err == nil {
		t.Error("an answer an hour old was taken")
	}
}
