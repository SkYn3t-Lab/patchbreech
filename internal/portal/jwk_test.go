// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"testing"
)

// ecKey makes a key and gives it as a provider lists it, and a signer of
// the form RFC 7518 section 3.4 gives.
func ecKey(t *testing.T, curve elliptic.Curve, crv string) (jwk, func([]byte) []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(curve, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	point, err := key.PublicKey.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	size := (len(point) - 1) / 2
	return jwk{Kty: "EC", Crv: crv, X: b64(point[1 : 1+size]), Y: b64(point[1+size:])}, func(signed []byte) []byte {
		var sum []byte
		if size == 32 {
			s := sha256.Sum256(signed)
			sum = s[:]
		} else {
			s := sha512.Sum384(signed)
			sum = s[:]
		}
		r, s, err := ecdsa.Sign(rand.Reader, key, sum)
		if err != nil {
			t.Fatal(err)
		}
		return append(r.FillBytes(make([]byte, size)), s.FillBytes(make([]byte, size))...)
	}
}

func TestASignatureIsCheckedWithTheAlgorithmOfItsKey(t *testing.T) {
	signed := []byte("header.claims")
	small, signSmall := ecKey(t, elliptic.P256(), "P-256")
	large, signLarge := ecKey(t, elliptic.P384(), "P-384")
	es256, es384 := small.public(), large.public()
	if es256 == nil || es384 == nil {
		t.Fatal("a good key was not read")
	}
	rsaKey := crypto.PublicKey(&fakeKey().PublicKey)
	for _, c := range []struct {
		name, alg string
		key       crypto.PublicKey
		signature []byte
		good      bool
	}{
		{"ES256", "ES256", es256, signSmall(signed), true},
		{"ES384", "ES384", es384, signLarge(signed), true},
		{"a P-256 key named ES384", "ES384", es256, signSmall(signed), false},
		{"a P-384 key named ES256", "ES256", es384, signLarge(signed), false},
		{"an EC key named RS256", "RS256", es256, signSmall(signed), false},
		{"an RSA key named ES256", "ES256", rsaKey, signSmall(signed), false},
		{"another key's signature", "ES256", es256, func() []byte { _, sign := ecKey(t, elliptic.P256(), "P-256"); return sign(signed) }(), false},
		{"a short signature", "ES256", es256, signSmall(signed)[:63], false},
		{"a longer one", "ES256", es256, append(signSmall(signed), 0), false},
		{"zeros", "ES256", es256, make([]byte, 64), false},
	} {
		if err := checkSignature(c.alg, c.key, signed, c.signature); (err == nil) != c.good {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func TestAProvidersKeyThatIsNotOneIsLeftOut(t *testing.T) {
	good, _ := ecKey(t, elliptic.P256(), "P-256")
	for name, change := range map[string]func(*jwk){
		"for encrypting":        func(k *jwk) { k.Use = "enc" },
		"for another algorithm": func(k *jwk) { k.Alg = "ES384" },
		"another curve":         func(k *jwk) { k.Crv = "P-521" },
		"the wrong curve":       func(k *jwk) { k.Crv = "P-384" },
		"a short coordinate":    func(k *jwk) { k.X = k.X[:20] },
		"not on the curve":      func(k *jwk) { k.Y = k.X },
		"a shared secret":       func(k *jwk) { k.Kty = "oct" },
	} {
		j := good
		change(&j)
		if j.public() != nil {
			t.Errorf("a key %s was taken", name)
		}
	}
}
