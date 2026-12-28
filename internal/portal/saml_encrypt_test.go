// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"crypto"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// encryption is how the stand-in provider encrypts an assertion.
type encryption struct {
	data, key    string
	digest, mask crypto.Hash
	digestName   string
	length       int
	spoil        func(sealed, wrapped []byte)
	plain        func(string) string
}

var usual = encryption{data: nsXEnc11 + "aes256-gcm", key: algOAEPMGF1, digest: crypto.SHA1, mask: crypto.SHA1, digestName: algSHA1, length: 32}

// encrypted puts the assertion of an answer under a key of the portal's.
func encrypted(t *testing.T, doc string, to *rsa.PublicKey, how encryption) string {
	t.Helper()
	from := strings.Index(doc, "<saml:Assertion ")
	until := strings.Index(doc, "</saml:Assertion>") + len("</saml:Assertion>")
	plain := doc[from:until]
	if how.plain != nil {
		plain = how.plain(plain)
	}
	secret, nonce := make([]byte, how.length), make([]byte, 12)
	rand.Read(secret)
	rand.Read(nonce)
	block, err := aes.NewCipher(secret)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plain), nil)
	wrapped, err := rsa.EncryptOAEPWithOptions(rand.Reader, to, secret, &rsa.OAEPOptions{Hash: how.digest, MGFHash: how.mask})
	if err != nil {
		t.Fatal(err)
	}
	if how.spoil != nil {
		how.spoil(sealed, wrapped)
	}
	value := func(b []byte) string {
		return `<xenc:CipherData><xenc:CipherValue>` + base64.StdEncoding.EncodeToString(b) + `</xenc:CipherValue></xenc:CipherData>`
	}
	return doc[:from] + `<saml:EncryptedAssertion><xenc:EncryptedData xmlns:xenc="` + nsXEnc + `"><xenc:EncryptionMethod Algorithm="` + how.data + `"/>` +
		`<ds:KeyInfo xmlns:ds="` + nsDSig + `"><xenc:EncryptedKey><xenc:EncryptionMethod Algorithm="` + how.key + `"><ds:DigestMethod Algorithm="` + how.digestName + `"/></xenc:EncryptionMethod>` +
		value(wrapped) + `</xenc:EncryptedKey></ds:KeyInfo>` + value(sealed) + `</xenc:EncryptedData></saml:EncryptedAssertion>` + doc[until:]
}

func TestSAMLEncryptedAssertions(t *testing.T) {
	key := fakeKey()
	mine, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	provider := &samlProvider{Entity: fakeIDPEntity, SignOn: "https://idp.example/sso", Keys: []*rsa.PublicKey{&key.PublicKey}}
	asked := samlAsked{Request: "id-request-1", Entity: fakeSPEntity, Consumer: fakeConsumer, Key: mine}
	now := time.Now()
	answer := fakeSAMLAnswer(fakeIDPEntity, fakeSPEntity, fakeConsumer, asked.Request, "subject-of-ann", now, nil)
	signed := signXML(t, answer, "_assertion", key, nil)

	with := func(change func(*encryption)) encryption {
		e := usual
		change(&e)
		return e
	}
	for name, doc := range map[string]string{
		"AES-256, the older RSA-OAEP": encrypted(t, signed, &mine.PublicKey, usual),
		"AES-128, RSA-OAEP with SHA-256": encrypted(t, signed, &mine.PublicKey, with(func(e *encryption) {
			e.data, e.length, e.key, e.digest, e.digestName = nsXEnc11+"aes128-gcm", 16, algOAEP, crypto.SHA256, algDigestSHA2
		})),
		"the response signed over what is encrypted": signXML(t, encrypted(t, answer, &mine.PublicKey, usual), "_response", key, nil),
	} {
		subject, assertion, err := samlRead([]byte(doc), provider, asked, now)
		if err != nil || subject != "subject-of-ann" || assertion == nil {
			t.Errorf("%s: %q %v", name, subject, err)
		}
	}

	for name, c := range map[string]struct{ doc, says string }{
		"nobody signed it":    {encrypted(t, answer, &mine.PublicKey, usual), "is not signed"},
		"another's signature": {encrypted(t, signXML(t, answer, "_assertion", fakeOtherKey(), nil), &mine.PublicKey, usual), "key the provider publishes"},
		"changed after signing": {encrypted(t, signed, &mine.PublicKey, with(func(e *encryption) {
			e.plain = func(s string) string { return strings.Replace(s, "subject-of-ann", "subject-of-bob", 1) }
		})), "something other than the element"},
		"AES-CBC":                  {encrypted(t, signed, &mine.PublicKey, with(func(e *encryption) { e.data = nsXEnc + "aes256-cbc" })), "AES-GCM"},
		"RSA 1.5":                  {encrypted(t, signed, &mine.PublicKey, with(func(e *encryption) { e.key = nsXEnc + "rsa-1_5" })), "RSA-OAEP"},
		"an unknown digest":        {encrypted(t, signed, &mine.PublicKey, with(func(e *encryption) { e.digestName = "urn:example:md5" })), "digest"},
		"data altered":             {encrypted(t, signed, &mine.PublicKey, with(func(e *encryption) { e.spoil = func(s, _ []byte) { s[20] ^= 1 } })), "could not be decrypted"},
		"the key altered":          {encrypted(t, signed, &mine.PublicKey, with(func(e *encryption) { e.spoil = func(_, w []byte) { w[20] ^= 1 } })), "could not be decrypted"},
		"for another key":          {encrypted(t, signed, &fakeOtherKey().PublicKey, usual), "could not be decrypted"},
		"a shorter key than named": {encrypted(t, signed, &mine.PublicKey, with(func(e *encryption) { e.length = 16 })), "could not be decrypted"},
		"something else inside": {encrypted(t, signed, &mine.PublicKey, with(func(e *encryption) {
			e.plain = func(string) string { return `<saml:Issuer>x</saml:Issuer>` }
		})), "not an assertion"},
		"beside a plain one": {strings.Replace(encrypted(t, signed, &mine.PublicKey, usual), "</samlp:Response>", `<saml:Assertion ID="_other"/></samlp:Response>`, 1), "not exactly one assertion"},
	} {
		subject, _, err := samlRead([]byte(c.doc), provider, asked, now)
		if err == nil || subject != "" || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %q %v, and it should say %q", name, subject, err, c.says)
		}
	}
	none := asked
	none.Key = nil
	if _, _, err := samlRead([]byte(encrypted(t, signed, &mine.PublicKey, usual)), provider, none, now); err == nil || !strings.Contains(err.Error(), "has no key") {
		t.Errorf("without a key: %v", err)
	}
}

func TestSAMLKeyPairIsReadFromTheFolderOfSecrets(t *testing.T) {
	s := newSite(t)
	p := s.p
	p.sso.folder = t.TempDir()
	if key, cert, err := p.samlDecryption(); key != nil || cert != nil || err != nil {
		t.Fatalf("with no files: %v", err)
	}
	write := func(name, kind string, der []byte) {
		if err := os.WriteFile(filepath.Join(p.sso.folder, name), pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der}), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	pkcs8, err := x509.MarshalPKCS8PrivateKey(fakeKey())
	if err != nil {
		t.Fatal(err)
	}
	certificate := func(k *rsa.PrivateKey) []byte {
		der, _ := base64.StdEncoding.DecodeString(fakeCertificate(t, k))
		return der
	}
	write(samlKeyFile, "PRIVATE KEY", pkcs8)
	if _, _, err := p.samlDecryption(); err == nil || !strings.Contains(err.Error(), "one is missing") {
		t.Errorf("a key alone: %v", err)
	}
	write(samlCertFile, "CERTIFICATE", certificate(fakeOtherKey()))
	if _, _, err := p.samlDecryption(); err == nil || !strings.Contains(err.Error(), "not the one of the key") {
		t.Errorf("another key's certificate: %v", err)
	}
	write(samlCertFile, "CERTIFICATE", certificate(fakeKey()))
	key, cert, err := p.samlDecryption()
	if key == nil || cert == nil || err != nil {
		t.Fatalf("a good pair: %v", err)
	}
	own, err := parseXML([]byte(samlOwnMetadata(fakeSPEntity, fakeConsumer, cert)))
	if err != nil || !strings.Contains(string(own.canonical(nil, nil)), `use="encryption"`) {
		t.Errorf("the metadata does not name the certificate: %v", err)
	}
}
