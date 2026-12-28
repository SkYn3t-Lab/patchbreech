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
	_ "crypto/sha1" // for the hashes an encrypted key names
	_ "crypto/sha256"
	_ "crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Encrypted assertions (SAML Core 2.0, section 2.3.4; XML Encryption 1.1).
// Only what is sound is taken: RSA-OAEP for the key that encrypts and
// AES-GCM for the data. RSA 1.5 lets an attacker who can tell a well
// padded key from a bad one recover it (XML Encryption 1.1, section
// 6.1.2), and AES-CBC carries no proof that the data is what was encrypted,
// so it can be read by altering it (sections 6.1.1 and 6.9). Taking either
// beside the sound ones would open the same key to them (section 6.1.3).
//
// Encryption says nothing about who wrote the data: anybody can encrypt to
// the portal. What is decrypted is held to the signature rules like any
// other assertion.

const (
	nsXEnc   = "http://www.w3.org/2001/04/xmlenc#"
	nsXEnc11 = "http://www.w3.org/2009/xmlenc11#"

	algOAEPMGF1 = nsXEnc + "rsa-oaep-mgf1p"
	algOAEP     = nsXEnc11 + "rsa-oaep"
	algSHA1     = nsDSig + "sha1"

	// The portal's key pair for this, by these names in the folder of
	// secrets.
	samlKeyFile  = "saml.key"
	samlCertFile = "saml.crt"
)

var gcmKeys = map[string]int{nsXEnc11 + "aes128-gcm": 16, nsXEnc11 + "aes192-gcm": 24, nsXEnc11 + "aes256-gcm": 32}

// samlDecryption reads the portal's key pair for encrypted assertions from
// the folder of secrets, each time it is needed, so a new pair takes no
// restart. Neither file there is not a fault: the portal then has no pair.
func (p *Portal) samlDecryption() (*rsa.PrivateKey, []byte, error) {
	p.sso.mu.Lock()
	folder := p.sso.folder
	p.sso.mu.Unlock()
	if folder == "" {
		return nil, nil, nil
	}
	read := func(name string) (*pem.Block, error) {
		f, err := os.Open(filepath.Join(folder, name))
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("the file %s in the folder of secrets cannot be read: check its permissions", name)
		}
		defer f.Close()
		b, err := io.ReadAll(io.LimitReader(f, 64<<10))
		if err != nil {
			return nil, fmt.Errorf("the file %s in the folder of secrets cannot be read", name)
		}
		block, _ := pem.Decode(b)
		if block == nil {
			return nil, fmt.Errorf("the file %s in the folder of secrets is not in PEM form, which begins with -----BEGIN", name)
		}
		return block, nil
	}
	keyBlock, err := read(samlKeyFile)
	if err != nil {
		return nil, nil, err
	}
	certBlock, err := read(samlCertFile)
	if err != nil {
		return nil, nil, err
	}
	switch {
	case keyBlock == nil && certBlock == nil:
		return nil, nil, nil
	case keyBlock == nil || certBlock == nil:
		return nil, nil, fmt.Errorf("encrypted assertions need both %s and %s in the folder of secrets, and one is missing", samlKeyFile, samlCertFile)
	}
	var parsed any
	if keyBlock.Type == "RSA PRIVATE KEY" {
		parsed, err = x509.ParsePKCS1PrivateKey(keyBlock.Bytes)
	} else {
		parsed, err = x509.ParsePKCS8PrivateKey(keyBlock.Bytes)
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if err != nil || !ok || key.N.BitLen() < 2048 {
		return nil, nil, fmt.Errorf("the file %s has to hold an RSA private key of 2048 bits or more, without a passphrase", samlKeyFile)
	}
	cert, err := x509.ParseCertificate(certBlock.Bytes)
	if err != nil {
		return nil, nil, fmt.Errorf("the file %s is not a certificate", samlCertFile)
	}
	if !key.PublicKey.Equal(cert.PublicKey) {
		return nil, nil, fmt.Errorf("the certificate in %s is not the one of the key in %s", samlCertFile, samlKeyFile)
	}
	return key, cert.Raw, nil
}

// errNotDecrypted is all that is said of an assertion that does not come
// open: which step failed would help whoever is guessing (XML Encryption
// 1.1, section 6.7).
var errNotDecrypted = errors.New("the assertion could not be decrypted with the portal's key: check that the provider has the certificate that the portal's metadata names now")

// samlDecrypt opens an EncryptedAssertion and puts the assertion in the
// place of what was encrypted, so that it is read in the namespaces of the
// document around it and its ID is counted with the others. Whatever
// signature covers the response has to have been checked before.
func samlDecrypt(box *xmlNode, key *rsa.PrivateKey) (*xmlNode, error) {
	whole := errors.New("the encrypted assertion is not whole")
	data, err := box.only(nsXEnc, "EncryptedData")
	if err != nil || data == nil {
		return nil, whole
	}
	// child is the one element of a name, or nil when there is not one.
	child := func(of *xmlNode, space, local string) *xmlNode {
		if of == nil {
			return nil
		}
		found, err := of.only(space, local)
		if err != nil {
			return nil
		}
		return found
	}
	method := child(data, nsXEnc, "EncryptionMethod")
	if method == nil {
		return nil, whole
	}
	length, ok := gcmKeys[method.attr("Algorithm")]
	if !ok {
		return nil, errors.New("the provider encrypts the assertion with a method the portal does not take, because it lets the data be read by altering it (AES-CBC among them): set the provider's data encryption to AES-GCM, such as AES256-GCM")
	}
	keys := box.children(nsXEnc, "EncryptedKey")
	if info := child(data, nsDSig, "KeyInfo"); info != nil {
		keys = append(keys, info.children(nsXEnc, "EncryptedKey")...)
	}
	if len(keys) != 1 {
		return nil, errors.New("the encrypted assertion does not hold exactly one encrypted key: set the provider to encrypt for this portal alone")
	}
	how := child(keys[0], nsXEnc, "EncryptionMethod")
	if how == nil {
		return nil, whole
	}
	if a := how.attr("Algorithm"); a != algOAEP && a != algOAEPMGF1 {
		return nil, errors.New("the provider encrypts the assertion's key with a method the portal does not take, because it lets the key be worked out (RSA 1.5 among them): set the provider's key encryption to RSA-OAEP")
	}
	hashes := map[string]crypto.Hash{"": crypto.SHA1, algSHA1: crypto.SHA1, algDigestSHA2: crypto.SHA256, nsXEnc + "sha512": crypto.SHA512}
	digest := ""
	if d := child(how, nsDSig, "DigestMethod"); d != nil {
		digest = d.attr("Algorithm")
	}
	// The older name always masks with SHA-1; the newer says with what.
	mask := crypto.SHA1
	if m := child(how, nsXEnc11, "MGF"); m != nil && how.attr("Algorithm") == algOAEP {
		mask, ok = map[string]crypto.Hash{nsXEnc11 + "mgf1sha1": crypto.SHA1, nsXEnc11 + "mgf1sha256": crypto.SHA256, nsXEnc11 + "mgf1sha512": crypto.SHA512}[m.attr("Algorithm")]
		if !ok {
			return nil, errors.New("the provider encrypts the assertion's key with a mask the portal does not know")
		}
	}
	hash, ok := hashes[digest]
	if !ok {
		return nil, errors.New("the provider encrypts the assertion's key with a digest the portal does not know")
	}
	value := func(of *xmlNode) []byte {
		b, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(textOf(child(child(of, nsXEnc, "CipherData"), nsXEnc, "CipherValue"))), ""))
		if err != nil {
			return nil
		}
		return b
	}
	var label []byte
	if l := child(how, nsXEnc, "OAEPparams"); l != nil {
		if label, err = base64.StdEncoding.DecodeString(strings.TrimSpace(l.text())); err != nil {
			return nil, whole
		}
	}
	wrapped, sealed := value(keys[0]), value(data)
	// A 96 bit starting value, then the data, then a 128 bit tag (XML
	// Encryption 1.1, section 5.2.4).
	if len(wrapped) == 0 || len(sealed) < 12+16 {
		return nil, whole
	}
	secret, err := key.Decrypt(rand.Reader, wrapped, &rsa.OAEPOptions{Hash: hash, MGFHash: mask, Label: label})
	if err != nil || len(secret) != length {
		return nil, errNotDecrypted
	}
	block, err := aes.NewCipher(secret)
	if err != nil {
		return nil, errNotDecrypted
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, errNotDecrypted
	}
	plain, err := gcm.Open(nil, sealed[:12], sealed[12:], nil)
	if err != nil {
		return nil, errNotDecrypted
	}
	assertion, err := parseXMLIn(plain, box)
	if err != nil {
		return nil, err
	}
	if !assertion.is(nsSAML, "Assertion") {
		return nil, errors.New("what the provider encrypted is not an assertion")
	}
	box.Kids = []any{assertion}
	return assertion, nil
}
