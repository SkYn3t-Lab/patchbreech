// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"bytes"
	"compress/flate"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// Single sign-on through SAML 2.0: the Web Browser profile (SAML Profiles
// 2.0, section 4.1) as a service provider, begun here and nowhere else.
// The portal sends the browser to the provider with a request (HTTP
// Redirect binding) and the provider sends it back with a signed answer
// (HTTP POST binding).
//
// An assertion may be encrypted to the portal (saml_encrypt.go).
//
// Not taken: an answer nobody asked for, the artifact binding, and signing
// out at the provider.

const (
	nsSAMLP        = "urn:oasis:names:tc:SAML:2.0:protocol"
	nsSAML         = "urn:oasis:names:tc:SAML:2.0:assertion"
	nsSAMLMetadata = "urn:oasis:names:tc:SAML:2.0:metadata"
	samlRedirect   = "urn:oasis:names:tc:SAML:2.0:bindings:HTTP-Redirect"
	samlPost       = "urn:oasis:names:tc:SAML:2.0:bindings:HTTP-POST"
	samlSuccess    = "urn:oasis:names:tc:SAML:2.0:status:Success"
	samlBearer     = "urn:oasis:names:tc:SAML:2.0:cm:bearer"
	// samlPersistent is the kind of name the portal asks for and takes: one
	// the provider makes for this portal and this person, that stays theirs.
	// A name that is an email address or a user name can change hands.
	samlPersistent = "urn:oasis:names:tc:SAML:2.0:nameid-format:persistent"
)

// samlProvider is what a provider's metadata says of it.
type samlProvider struct {
	// Entity is the provider's own name, which every answer must carry.
	Entity string
	// SignOn is where a browser is sent with a request.
	SignOn string
	// Keys are the keys it signs with: more than one while it moves from
	// one to the next.
	Keys []*rsa.PublicKey
}

// samlMetadata reads a provider's metadata (SAML Metadata 2.0).
func samlMetadata(doc []byte) (*samlProvider, error) {
	root, err := parseXML(doc)
	if err != nil {
		return nil, err
	}
	if !root.is(nsSAMLMetadata, "EntityDescriptor") {
		return nil, errors.New("it is not the metadata of one provider (an EntityDescriptor)")
	}
	idp, err := root.only(nsSAMLMetadata, "IDPSSODescriptor")
	if err != nil || idp == nil {
		return nil, errors.New("it does not describe an identity provider (it has no IDPSSODescriptor)")
	}
	found := &samlProvider{Entity: root.attr("entityID")}
	if found.Entity == "" || len(found.Entity) > 1024 {
		return nil, errors.New("it does not name the provider (it has no entityID)")
	}
	for _, s := range idp.children(nsSAMLMetadata, "SingleSignOnService") {
		if s.attr("Binding") == samlRedirect && found.SignOn == "" {
			found.SignOn = s.attr("Location")
		}
	}
	if _, err := ssoAddress(found.SignOn); err != nil {
		return nil, errors.New("it gives no sign-on address for the HTTP-Redirect binding that begins with https://")
	}
	for _, k := range idp.children(nsSAMLMetadata, "KeyDescriptor") {
		if k.attr("use") == "encryption" {
			continue
		}
		k.walk(func(n *xmlNode) {
			if !n.is(nsDSig, "X509Certificate") {
				return
			}
			der, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(n.text()), ""))
			if err != nil {
				return
			}
			// The certificate is only how the key is carried: the provider
			// is trusted because its metadata was read from its own
			// address over TLS, so nobody's signature on the certificate,
			// and no date in it, is asked about.
			cert, err := x509.ParseCertificate(der)
			if err != nil {
				return
			}
			if key, ok := cert.PublicKey.(*rsa.PublicKey); ok && key.N.BitLen() >= 2048 {
				found.Keys = append(found.Keys, key)
			}
		})
	}
	if len(found.Keys) == 0 {
		return nil, errors.New("it holds no RSA signing key of 2048 bits or more")
	}
	return found, nil
}

// samlRequest is the address a browser is sent to with a request to sign
// a person in: the request, deflated and encoded as the HTTP Redirect
// binding has it (SAML Bindings 2.0, section 3.4.4.1), and the state to
// hand back with the answer.
func samlRequest(provider *samlProvider, id, entity, consumer, state string, now time.Time) (string, error) {
	esc := xmlAttrEscape.Replace
	doc := `<samlp:AuthnRequest xmlns:samlp="` + nsSAMLP + `" xmlns:saml="` + nsSAML + `" ID="` + esc(id) + `" Version="2.0" IssueInstant="` + now.UTC().Format("2006-01-02T15:04:05Z") +
		`" Destination="` + esc(provider.SignOn) + `" ProtocolBinding="` + samlPost + `" AssertionConsumerServiceURL="` + esc(consumer) + `">` +
		`<saml:Issuer>` + xmlTextEscape.Replace(entity) + `</saml:Issuer><samlp:NameIDPolicy Format="` + samlPersistent + `" AllowCreate="true"></samlp:NameIDPolicy></samlp:AuthnRequest>`
	var packed bytes.Buffer
	w, err := flate.NewWriter(&packed, flate.BestCompression)
	if err != nil {
		return "", err
	}
	w.Write([]byte(doc))
	if err := w.Close(); err != nil {
		return "", err
	}
	to, err := url.Parse(provider.SignOn)
	if err != nil {
		return "", err
	}
	q := to.Query()
	q.Set("SAMLRequest", base64.StdEncoding.EncodeToString(packed.Bytes()))
	q.Set("RelayState", state)
	to.RawQuery = q.Encode()
	return to.String(), nil
}

// samlAsked is what the portal asked, which an answer is held to.
type samlAsked struct {
	// Request is the ID of the request this browser was sent with.
	Request string
	// Entity is the portal's own name at the provider, and Consumer the
	// address the provider was to send the answer to.
	Entity, Consumer string
	// Key opens an encrypted assertion, when the portal has one;
	// KeyProblem says what is wrong with the one it was given.
	Key        *rsa.PrivateKey
	KeyProblem error
}

// samlTime reads a time as SAML writes one.
func samlTime(s string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339Nano, s)
	return t, err == nil
}

// samlSubject checks a provider's answer as the Web Browser profile says a
// service provider must (SAML Profiles 2.0, sections 4.1.4.2, 4.1.4.3 and
// 4.1.4.5) and returns who it is about: the persistent name the provider
// gives the person for this portal.
func samlSubject(answer []byte, provider *samlProvider, asked samlAsked, now time.Time) (string, error) {
	name, _, err := samlRead(answer, provider, asked, now)
	return name, err
}

// samlRead is samlSubject that also hands back the assertion it checked,
// decrypted when it was encrypted, for what else is read of it.
func samlRead(answer []byte, provider *samlProvider, asked samlAsked, now time.Time) (string, *xmlNode, error) {
	root, err := parseXML(answer)
	if err != nil {
		return "", nil, err
	}
	if !root.is(nsSAMLP, "Response") {
		return "", nil, errors.New("the provider's answer is not a SAML response")
	}
	status, err := root.only(nsSAMLP, "Status")
	if err != nil || status == nil {
		return "", nil, errors.New("the provider's answer does not say how the sign-in went")
	}
	code, _ := status.only(nsSAMLP, "StatusCode")
	if code == nil || code.attr("Value") != samlSuccess {
		said := ""
		if code != nil {
			said = code.attr("Value")
			if deeper, _ := code.only(nsSAMLP, "StatusCode"); deeper != nil {
				said += " " + deeper.attr("Value")
			}
		}
		if message, _ := status.only(nsSAMLP, "StatusMessage"); message != nil {
			said += " " + message.text()
		}
		return "", nil, errors.New("the provider did not sign you in: " + text.Clip(strings.TrimSpace(said), 300))
	}
	if to := root.attr("Destination"); to != "" && to != asked.Consumer {
		return "", nil, errors.New("the provider's answer was meant for another address than this portal's")
	}
	if asked.Request == "" || root.attr("InResponseTo") != asked.Request {
		return "", nil, errors.New("the provider's answer does not answer this sign-in")
	}
	if issuer, _ := root.only(nsSAML, "Issuer"); issuer != nil && issuer.text() != provider.Entity {
		return "", nil, fmt.Errorf("the answer is from %q and not from the provider whose metadata this portal was given", text.Clip(issuer.text(), 255))
	}
	encrypted := root.children(nsSAML, "EncryptedAssertion")
	if len(encrypted) > 0 {
		switch {
		case asked.KeyProblem != nil:
			return "", nil, asked.KeyProblem
		case asked.Key == nil:
			return "", nil, errors.New("the provider encrypts its assertion, and this portal has no key to open it: put saml.key and saml.crt into the folder of secrets (--sso-secrets), or turn assertion encryption off at the provider")
		case len(encrypted) != 1 || len(root.children(nsSAML, "Assertion")) != 0:
			return "", nil, errors.New("the provider's answer holds not exactly one assertion")
		}
	}
	// The response's signature is checked on the answer as it came, before
	// anything in it is decrypted.
	whole, err := root.signedBy(root, provider.Keys)
	if err != nil {
		return "", nil, err
	}
	var assertion *xmlNode
	if len(encrypted) == 1 {
		if assertion, err = samlDecrypt(encrypted[0], asked.Key); err != nil {
			return "", nil, err
		}
	} else if assertion, err = root.only(nsSAML, "Assertion"); err != nil || assertion == nil {
		return "", nil, errors.New("the provider's answer holds not exactly one assertion")
	}
	// Signed itself, or held in a response that is signed: either way every
	// byte of the assertion is under the provider's signature.
	own, err := assertion.signedBy(root, provider.Keys)
	if err != nil {
		return "", nil, err
	}
	if !whole && !own {
		return "", nil, errors.New("the provider's answer is not signed: have the provider sign the assertion")
	}
	if assertion.attr("Version") != "2.0" {
		return "", nil, errors.New("the assertion is not SAML 2.0")
	}
	if issuer, _ := assertion.only(nsSAML, "Issuer"); issuer == nil || issuer.text() != provider.Entity {
		return "", nil, fmt.Errorf("the assertion is from %q and not from the provider whose metadata this portal was given", text.Clip(textOf(issuer), 255))
	}
	past := func(t time.Time) bool { return !now.Before(t.Add(ssoSkew)) }
	early := func(t time.Time) bool { return now.Before(t.Add(-ssoSkew)) }

	subject, err := assertion.only(nsSAML, "Subject")
	if err != nil || subject == nil {
		return "", nil, errors.New("the assertion does not say who signed in")
	}
	if len(subject.children(nsSAML, "EncryptedID")) > 0 {
		return "", nil, errors.New("the provider encrypts the person's name, which the portal does not take")
	}
	name, err := subject.only(nsSAML, "NameID")
	if err != nil || name == nil || name.text() == "" || len(name.text()) > 255 {
		return "", nil, errors.New("the assertion does not say who signed in")
	}
	if name.attr("Format") != samlPersistent {
		return "", nil, fmt.Errorf("the provider names the person in the format %q, and the portal takes a persistent name alone: set the name ID format to Persistent at the provider, with a value that never changes for a person", text.Clip(name.attr("Format"), 120))
	}
	confirmed := false
	for _, c := range subject.children(nsSAML, "SubjectConfirmation") {
		data, _ := c.only(nsSAML, "SubjectConfirmationData")
		if c.attr("Method") != samlBearer || data == nil {
			continue
		}
		until, ok := samlTime(data.attr("NotOnOrAfter"))
		if data.attr("Recipient") == asked.Consumer && data.attr("InResponseTo") == asked.Request && ok && !past(until) && data.attr("NotBefore") == "" {
			confirmed = true
		}
	}
	if !confirmed {
		return "", nil, errors.New("the assertion is not one for this portal to take now: it is for another address, answers another sign-in, or is too old (check that this machine's clock is right)")
	}

	conditions, err := assertion.only(nsSAML, "Conditions")
	if err != nil || conditions == nil {
		return "", nil, errors.New("the assertion does not say whom it is for")
	}
	if s := conditions.attr("NotBefore"); s != "" {
		if t, ok := samlTime(s); !ok || early(t) {
			return "", nil, errors.New("the assertion is not good yet: check that this machine's clock is right")
		}
	}
	if s := conditions.attr("NotOnOrAfter"); s != "" {
		if t, ok := samlTime(s); !ok || past(t) {
			return "", nil, errors.New("the assertion has expired: check that this machine's clock is right")
		}
	}
	audiences := 0
	for _, k := range conditions.Kids {
		c, ok := k.(*xmlNode)
		if !ok {
			continue
		}
		switch {
		case c.is(nsSAML, "AudienceRestriction"):
			audiences++
			mine := false
			for _, a := range c.children(nsSAML, "Audience") {
				mine = mine || a.text() == asked.Entity
			}
			if !mine {
				return "", nil, errors.New("the assertion was made for another application than this portal: the audience at the provider must be " + asked.Entity)
			}
		case c.is(nsSAML, "OneTimeUse"), c.is(nsSAML, "ProxyRestriction"):
		default:
			// A condition that is not understood makes the assertion one
			// that cannot be relied on (SAML Core 2.0, section 2.5.1.1).
			return "", nil, errors.New("the assertion carries a condition the portal does not know")
		}
	}
	if audiences == 0 {
		return "", nil, errors.New("the assertion does not say whom it is for")
	}
	if len(assertion.children(nsSAML, "AuthnStatement")) == 0 {
		return "", nil, errors.New("the assertion does not say the person signed in")
	}
	return name.text(), assertion, nil
}

// samlOwnMetadata is this portal's metadata as a service provider, for a
// provider that takes its settings from one.
func samlOwnMetadata(entity, consumer string, certificate []byte) string {
	esc := xmlAttrEscape.Replace
	encryption := ""
	if certificate != nil {
		encryption = `<md:KeyDescriptor use="encryption"><ds:KeyInfo xmlns:ds="` + nsDSig + `"><ds:X509Data><ds:X509Certificate>` + base64.StdEncoding.EncodeToString(certificate) + `</ds:X509Certificate></ds:X509Data></ds:KeyInfo>` +
			`<md:EncryptionMethod Algorithm="` + nsXEnc11 + `aes256-gcm"></md:EncryptionMethod><md:EncryptionMethod Algorithm="` + nsXEnc11 + `aes128-gcm"></md:EncryptionMethod>` +
			`<md:EncryptionMethod Algorithm="` + algOAEPMGF1 + `"></md:EncryptionMethod><md:EncryptionMethod Algorithm="` + algOAEP + `"></md:EncryptionMethod></md:KeyDescriptor>`
	}
	return `<?xml version="1.0" encoding="UTF-8"?>` + "\n" +
		`<md:EntityDescriptor xmlns:md="` + nsSAMLMetadata + `" entityID="` + esc(entity) + `">` +
		`<md:SPSSODescriptor AuthnRequestsSigned="false" WantAssertionsSigned="true" protocolSupportEnumeration="` + nsSAMLP + `">` +
		encryption +
		`<md:NameIDFormat>` + samlPersistent + `</md:NameIDFormat>` +
		`<md:AssertionConsumerService Binding="` + samlPost + `" Location="` + esc(consumer) + `" index="0" isDefault="true"></md:AssertionConsumerService>` +
		`</md:SPSSODescriptor></md:EntityDescriptor>` + "\n"
}
