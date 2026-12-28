// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"errors"
	"math/big"
)

// The keys an OpenID Connect provider signs with (RFC 7517) and the three
// algorithms taken (RFC 7518, sections 3.3 and 3.4). Which algorithm a
// signature is checked with follows from the provider's key, never from the
// token's word alone: a token has to name the one its key is for (RFC 8725,
// section 3.1).

// jwk is one key of a provider's key set.
type jwk struct {
	Kty string `json:"kty"`
	Use string `json:"use"`
	Alg string `json:"alg"`
	Kid string `json:"kid"`
	N   string `json:"n"`
	E   string `json:"e"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

// public is the key, or nil when it is not one the portal checks
// signatures with: another kind or curve, one for encrypting, one that says
// it is for another algorithm, a short one, or a broken one.
func (j jwk) public() crypto.PublicKey {
	if j.Use != "" && j.Use != "sig" {
		return nil
	}
	read := base64.RawURLEncoding.DecodeString
	switch j.Kty {
	case "RSA":
		if j.Alg != "" && j.Alg != "RS256" {
			return nil
		}
		n, errN := read(j.N)
		e, errE := read(j.E)
		if errN != nil || errE != nil || len(e) == 0 || len(e) > 4 {
			return nil
		}
		key := &rsa.PublicKey{N: new(big.Int).SetBytes(n)}
		for _, b := range e {
			key.E = key.E<<8 | int(b)
		}
		// A key shorter than this is no protection.
		if key.N.BitLen() < 2048 || key.E < 3 {
			return nil
		}
		return key
	case "EC":
		curve, alg, size := elliptic.P256(), "ES256", 32
		switch j.Crv {
		case "P-256":
		case "P-384":
			curve, alg, size = elliptic.P384(), "ES384", 48
		default:
			return nil
		}
		// Each coordinate is of the curve's full length (RFC 7518,
		// section 6.2.1), and the two have to be a point on the curve.
		x, errX := read(j.X)
		y, errY := read(j.Y)
		if j.Alg != "" && j.Alg != alg || errX != nil || errY != nil || len(x) != size || len(y) != size {
			return nil
		}
		key, err := ecdsa.ParseUncompressedPublicKey(curve, append(append([]byte{4}, x...), y...))
		if err != nil {
			return nil
		}
		return key
	}
	return nil
}

// checkSignature holds a token's signature to a key and the algorithm the
// token names.
func checkSignature(alg string, key crypto.PublicKey, signed, signature []byte) error {
	no := errors.New("the ID token's signature is not the provider's")
	other := errors.New("the ID token names a way of signing that the provider's key is not for")
	switch k := key.(type) {
	case *rsa.PublicKey:
		if alg != "RS256" {
			return other
		}
		sum := sha256.Sum256(signed)
		if rsa.VerifyPKCS1v15(k, crypto.SHA256, sum[:], signature) != nil {
			return no
		}
		return nil
	case *ecdsa.PublicKey:
		var sum []byte
		size := 32
		switch {
		case alg == "ES256" && k.Curve == elliptic.P256():
			s := sha256.Sum256(signed)
			sum = s[:]
		case alg == "ES384" && k.Curve == elliptic.P384():
			s := sha512.Sum384(signed)
			sum, size = s[:], 48
		default:
			return other
		}
		// The two numbers one after the other, each of the curve's length
		// (RFC 7518, section 3.4).
		if len(signature) != 2*size || !ecdsa.Verify(k, sum, new(big.Int).SetBytes(signature[:size]), new(big.Int).SetBytes(signature[size:])) {
			return no
		}
		return nil
	}
	return no
}
