// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	_ "embed"
	"encoding/asn1"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// Signatures of Sigstore, which name who signed and no key.
//
// A maker's build proves to Sigstore's certificate authority who it is, by
// GitHub's word for one of its workflows for example, and gets a certificate
// for ten minutes. It signs, and the signature is entered into a public log.
// The bundle beside the file (.sigstore.json) holds all of that. It is good
// when
//
//   - the signature over the file is made with the key in the certificate,
//   - Sigstore's authority issued the certificate, for signing code, and it
//     was valid at the time of the log's entry,
//   - the certificate is in the public log of certificates,
//   - the log promises, with its own key, that it has an entry for exactly
//     this file, signature and certificate, and
//   - the certificate names who the definition says.
//
// The authority's certificates and the logs' keys are Sigstore's published
// list (trusted_root.json of sigstore/root-signing), which is part of this
// program. A newer list comes with a newer patchbreech; a signature by an
// authority that is not on it is refused.

//go:embed keys/sigstore-trusted-root.json
var sigstoreRoot []byte

// sigstoreWho is a definition's key when it names a signer: the word
// sigstore, who it is, and who vouches for that. Who it is may end with a
// star, since the name of a workflow ends with the tag it ran for.
type sigstoreWho struct{ name, issuer string }

// githubWorkflows vouches for the workflows of GitHub.
const githubWorkflows = "https://token.actions.githubusercontent.com"

func sigstoreKey(key string) (who sigstoreWho, ok bool) {
	f := strings.Fields(key)
	if len(f) < 2 || len(f) > 3 || f[0] != "sigstore" {
		return who, false
	}
	who.name = f[1]
	stem, starred := strings.CutSuffix(who.name, "*")
	// A star may stand for the end of a workflow's name, and never for whose
	// it is.
	if strings.Contains(stem, "*") || starred && !(strings.HasPrefix(stem, "https://github.com/") && strings.Count(stem, "/") >= 6) {
		return who, false
	}
	switch {
	case len(f) == 3:
		who.issuer = f[2]
	case strings.HasPrefix(who.name, "https://github.com/"):
		who.issuer = githubWorkflows
	default:
		return who, false
	}
	return who, true
}

func (w sigstoreWho) is(name, issuer string) bool {
	if stem, starred := strings.CutSuffix(w.name, "*"); starred {
		return issuer == w.issuer && strings.HasPrefix(name, stem)
	}
	return issuer == w.issuer && name == w.name
}

type sigstoreValid struct{ Start, End time.Time }

func (v sigstoreValid) at(t time.Time) bool {
	return !t.Before(v.Start) && (v.End.IsZero() || t.Before(v.End))
}

type sigstoreLog struct {
	PublicKey struct {
		RawBytes []byte
		ValidFor sigstoreValid
	}
	LogID struct{ KeyID []byte }
}

type sigstoreTrust struct {
	Tlogs, Ctlogs          []sigstoreLog
	CertificateAuthorities []struct {
		CertChain struct {
			Certificates []struct{ RawBytes []byte }
		}
		ValidFor sigstoreValid
	}
}

// keyOf is the key of the log with that number, when it was in use then.
func keyOf(logs []sigstoreLog, id []byte, when time.Time) crypto.PublicKey {
	for _, l := range logs {
		if bytes.Equal(l.LogID.KeyID, id) && l.PublicKey.ValidFor.at(when) {
			key, _ := x509.ParsePKIXPublicKey(l.PublicKey.RawBytes)
			return key
		}
	}
	return nil
}

// signedWithKey holds a message to a signature by a key of the two kinds
// Sigstore uses.
func signedWithKey(key crypto.PublicKey, message, sig []byte) bool {
	switch k := key.(type) {
	case *ecdsa.PublicKey:
		sum := sha256.Sum256(message)
		return ecdsa.VerifyASN1(k, sum[:], sig)
	case ed25519.PublicKey:
		return ed25519.Verify(k, message, sig)
	}
	return false
}

type sigstoreBundle struct {
	VerificationMaterial struct {
		Certificate          struct{ RawBytes []byte }
		X509CertificateChain struct {
			Certificates []struct{ RawBytes []byte }
		}
		TlogEntries []struct {
			LogIndex         int64 `json:"logIndex,string"`
			LogID            struct{ KeyID []byte }
			KindVersion      struct{ Kind, Version string }
			IntegratedTime   int64 `json:"integratedTime,string"`
			InclusionPromise struct{ SignedEntryTimestamp []byte }
			Body             []byte `json:"canonicalizedBody"`
		}
	}
	MessageSignature struct{ Signature []byte }
}

var (
	oidSCT         = asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 11129, 2, 4, 2}
	oidIssuer      = asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 57264, 1, 8}
	oidIssuerOlder = asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 57264, 1, 1}
)

// sigstoreSigned holds a file to a bundle and to who shall have signed it.
func sigstoreSigned(who sigstoreWho, bundle []byte, file string) error {
	no := func(why string) error { return errors.New("the signature " + why + ", so nothing was installed") }
	var trust sigstoreTrust
	if err := json.Unmarshal(sigstoreRoot, &trust); err != nil {
		return err
	}
	var b sigstoreBundle
	if err := json.Unmarshal(bundle, &b); err != nil {
		return no("is not a bundle of Sigstore")
	}
	raw := b.VerificationMaterial.Certificate.RawBytes
	if chain := b.VerificationMaterial.X509CertificateChain.Certificates; len(raw) == 0 && len(chain) > 0 {
		raw = chain[0].RawBytes
	}
	if len(b.MessageSignature.Signature) == 0 || len(raw) == 0 {
		return no("is a bundle without a signature over the file, or without a certificate")
	}
	leaf, err := x509.ParseCertificate(raw)
	if err != nil {
		return no("has a certificate that cannot be read")
	}

	// The file.
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	sum := h.Sum(nil)
	key, is := leaf.PublicKey.(*ecdsa.PublicKey)
	if !is {
		return no("is made with a key of a kind that is not known here")
	}
	if !ecdsa.VerifyASN1(key, sum, b.MessageSignature.Signature) {
		return errNotSigned
	}

	// The log's entry, and with it the time.
	var when time.Time
	for _, e := range b.VerificationMaterial.TlogEntries {
		at := time.Unix(e.IntegratedTime, 0)
		promise, err := json.Marshal(struct {
			Body           []byte `json:"body"`
			IntegratedTime int64  `json:"integratedTime"`
			LogID          string `json:"logID"`
			LogIndex       int64  `json:"logIndex"`
		}{e.Body, e.IntegratedTime, hex.EncodeToString(e.LogID.KeyID), e.LogIndex})
		if err != nil || !signedWithKey(keyOf(trust.Tlogs, e.LogID.KeyID, at), promise, e.InclusionPromise.SignedEntryTimestamp) {
			continue
		}
		if e.KindVersion.Kind == "hashedrekord" && loggedAs(e.Body, sum, b.MessageSignature.Signature, leaf) {
			when = at
			break
		}
	}
	if when.IsZero() {
		return no("is not in the public log of signatures, as far as its bundle says")
	}

	// The certificate.
	var issuer *x509.Certificate
	for _, ca := range trust.CertificateAuthorities {
		if !ca.ValidFor.at(when) {
			continue
		}
		roots, between := x509.NewCertPool(), x509.NewCertPool()
		for i, c := range ca.CertChain.Certificates {
			one, err := x509.ParseCertificate(c.RawBytes)
			if err != nil {
				return err
			}
			if i == len(ca.CertChain.Certificates)-1 {
				roots.AddCert(one)
			} else {
				between.AddCert(one)
			}
		}
		if chains, err := leaf.Verify(x509.VerifyOptions{Roots: roots, Intermediates: between, CurrentTime: when, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageCodeSigning}}); err == nil {
			issuer = chains[0][1]
			break
		}
	}
	if issuer == nil {
		return no("has a certificate that Sigstore's authority did not issue for that time")
	}
	if !certificateLogged(leaf, issuer, trust.Ctlogs) {
		return no("has a certificate that is not in the public log of certificates")
	}

	// Who it is.
	name, vouched := sigstoreName(leaf)
	if !who.is(name, vouched) {
		return no("was made by " + text.ClipWords(name, 200) + " (" + text.ClipWords(vouched, 100) + ") and not by who the definition names")
	}
	return nil
}

// loggedAs reports whether an entry of the log is for this file, signature
// and certificate.
func loggedAs(body, sum, sig []byte, leaf *x509.Certificate) bool {
	var e struct {
		Kind string
		Spec struct {
			Data struct {
				Hash struct{ Algorithm, Value string }
			}
			Signature struct {
				Content   []byte
				PublicKey struct{ Content []byte }
			}
		}
	}
	if err := json.Unmarshal(body, &e); err != nil {
		return false
	}
	block, _ := pem.Decode(e.Spec.Signature.PublicKey.Content)
	return e.Kind == "hashedrekord" && e.Spec.Data.Hash.Algorithm == "sha256" && e.Spec.Data.Hash.Value == hex.EncodeToString(sum) &&
		bytes.Equal(e.Spec.Signature.Content, sig) && block != nil && bytes.Equal(block.Bytes, leaf.Raw)
}

// sigstoreName is who a certificate is for, and who vouched for that.
func sigstoreName(leaf *x509.Certificate) (name, issuer string) {
	switch {
	case len(leaf.URIs) == 1 && len(leaf.EmailAddresses) == 0:
		name = leaf.URIs[0].String()
	case len(leaf.EmailAddresses) == 1 && len(leaf.URIs) == 0:
		name = leaf.EmailAddresses[0]
	}
	for _, e := range leaf.Extensions {
		switch {
		case e.Id.Equal(oidIssuer):
			if _, err := asn1.Unmarshal(e.Value, &issuer); err == nil {
				return name, issuer
			}
		case e.Id.Equal(oidIssuerOlder):
			issuer = string(e.Value)
		}
	}
	return name, issuer
}

// certificateLogged reports whether one of the logs of certificates signed
// that it has this one (RFC 6962). What it signed is the certificate without
// the extension that holds this very signature.
func certificateLogged(leaf, issuer *x509.Certificate, logs []sigstoreLog) bool {
	var list []byte
	for _, e := range leaf.Extensions {
		if e.Id.Equal(oidSCT) {
			if _, err := asn1.Unmarshal(e.Value, &list); err != nil {
				return false
			}
		}
	}
	bare, err := withoutExtension(leaf.RawTBSCertificate, oidSCT)
	if err != nil || len(list) < 2 {
		return false
	}
	by := sha256.Sum256(issuer.RawSubjectPublicKeyInfo)
	// Each entry: its length, version 0, the log's number, the time in
	// milliseconds, the extensions with their length, two bytes for how it is
	// signed, and the signature with its length.
	for list = list[2:]; len(list) >= 2; {
		n := int(binary.BigEndian.Uint16(list))
		if len(list) < 2+n || n < 1+32+8+2 {
			return false
		}
		sct := list[2 : 2+n]
		list = list[2+n:]
		stamp, more := sct[33:41], int(binary.BigEndian.Uint16(sct[41:]))
		rest := sct[43:]
		if sct[0] != 0 || len(rest) < more+4 {
			continue
		}
		extensions, sig := rest[:more], rest[more+4:]
		message := slices.Concat([]byte{0, 0}, stamp, []byte{0, 1}, by[:], []byte{byte(len(bare) >> 16), byte(len(bare) >> 8), byte(len(bare))}, bare,
			sct[41:43], extensions)
		at := time.UnixMilli(int64(binary.BigEndian.Uint64(stamp)))
		if signedWithKey(keyOf(logs, sct[1:33], at), message, sig) {
			return true
		}
	}
	return false
}

// withoutExtension writes the signed part of a certificate again without
// one of its extensions.
func withoutExtension(tbs []byte, oid asn1.ObjectIdentifier) ([]byte, error) {
	var whole asn1.RawValue
	if _, err := asn1.Unmarshal(tbs, &whole); err != nil {
		return nil, err
	}
	var out []byte
	for rest := whole.Bytes; len(rest) > 0; {
		var part asn1.RawValue
		var err error
		if rest, err = asn1.Unmarshal(rest, &part); err != nil {
			return nil, err
		}
		if part.Class != asn1.ClassContextSpecific || part.Tag != 3 {
			out = append(out, part.FullBytes...)
			continue
		}
		var list asn1.RawValue
		if _, err := asn1.Unmarshal(part.Bytes, &list); err != nil {
			return nil, err
		}
		var kept []byte
		for in := list.Bytes; len(in) > 0; {
			var one asn1.RawValue
			if in, err = asn1.Unmarshal(in, &one); err != nil {
				return nil, err
			}
			var id asn1.ObjectIdentifier
			if _, err := asn1.Unmarshal(one.Bytes, &id); err != nil {
				return nil, err
			}
			if !id.Equal(oid) {
				kept = append(kept, one.FullBytes...)
			}
		}
		inner, err := asn1.Marshal(asn1.RawValue{Tag: asn1.TagSequence, IsCompound: true, Bytes: kept})
		if err != nil {
			return nil, err
		}
		again, err := asn1.Marshal(asn1.RawValue{Class: asn1.ClassContextSpecific, Tag: 3, IsCompound: true, Bytes: inner})
		if err != nil {
			return nil, err
		}
		out = append(out, again...)
	}
	return asn1.Marshal(asn1.RawValue{Tag: asn1.TagSequence, IsCompound: true, Bytes: out})
}

// sigstoreText is a bundle as it is, or in base64 as some keep it.
func sigstoreText(sig []byte) []byte {
	if trimmed := bytes.TrimSpace(sig); !bytes.HasPrefix(trimmed, []byte("{")) {
		if plain, err := base64.StdEncoding.DecodeString(string(trimmed)); err == nil {
			return plain
		}
	}
	return sig
}
