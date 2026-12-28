// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

// Package signed reads and makes signed lists of a release's files.
//
// An agent runs with the rights of an administrator and takes its next
// version from its portal. A sum the portal gives beside the file says that
// the file arrived whole, and nothing of where it is from: whoever took over
// a portal could hand every machine a program of their own. So the makers of
// a release sign a list of its files, with the version it is, and an agent
// holds that list to the keys in the program it already runs.
//
// Each list is signed twice, with ML-DSA-65 (FIPS 204), which a quantum
// computer is not known to break, and with Ed25519, which has been looked at
// for far longer. Both have to hold, so a weakness found in one of them does
// not open the way.
//
// The list is a text:
//
//	patchbreech 26.12.11
//	<sha256>  patchbreech-linux-amd64
//	...
//	signed <key> <Ed25519 signature> <ML-DSA-65 signature>
//
// What is signed is everything before the line that begins with "signed ".
package signed

import (
	"bytes"
	"crypto/ed25519"
	"crypto/mldsa"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// File is what the signed list of the programs is called beside them.
const File = "programs.signed"

// purpose is signed along, so that a signature made for something else is
// not one of a release.
const purpose = "patchbreech release files 1"

// Key is one maker's pair of public keys.
type Key struct {
	ID      string
	classic ed25519.PublicKey
	quantum *mldsa.PublicKey
}

// SecretSize is how many bytes the secret of a key is.
const SecretSize = ed25519.SeedSize + mldsa.PrivateKeySize

//go:embed keys.txt
var makers string

// Makers are the keys releases of patchbreech are signed with: the one in
// use, and one in reserve for the day that one is lost or given away.
func Makers() []Key {
	keys, err := ParseKeys(makers)
	if err != nil {
		panic("the keys in this program cannot be read: " + err.Error())
	}
	return keys
}

// ParseKeys reads public keys, one a line: "key <id> <Ed25519> <ML-DSA-65>".
// An empty line and one that begins with "#" say nothing.
func ParseKeys(text string) (keys []Key, err error) {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		w := strings.Fields(line)
		if len(w) != 4 || w[0] != "key" {
			return nil, errors.New("a line that is no key")
		}
		classic, err1 := base64.StdEncoding.DecodeString(w[2])
		raw, err2 := base64.StdEncoding.DecodeString(w[3])
		if err1 != nil || err2 != nil || len(classic) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("the key %q is not whole", w[1])
		}
		quantum, err := mldsa.NewPublicKey(mldsa.MLDSA65(), raw)
		if err != nil {
			return nil, fmt.Errorf("the key %q: %w", w[1], err)
		}
		k := Key{classic: classic, quantum: quantum}
		if k.ID = k.name(); k.ID != w[1] {
			return nil, fmt.Errorf("the key called %q is %s", w[1], k.ID)
		}
		keys = append(keys, k)
	}
	return keys, nil
}

// name is the start of the sum of both keys, so a key cannot pass for
// another by its name.
func (k Key) name() string {
	sum := sha256.Sum256(append(bytes.Clone(k.classic), k.quantum.Bytes()...))
	return hex.EncodeToString(sum[:8])
}

// String is the key as ParseKeys reads it.
func (k Key) String() string {
	return "key " + k.ID + " " + base64.StdEncoding.EncodeToString(k.classic) + " " + base64.StdEncoding.EncodeToString(k.quantum.Bytes())
}

// List is what a signed list says.
type List struct {
	Version string
	Key     string            // the key it was signed with
	Sums    map[string]string // the SHA-256 of each file, by its name
}

var (
	headLine = regexp.MustCompile(`^patchbreech (\d+(?:\.\d+){1,3})$`)
	fileLine = regexp.MustCompile(`^([0-9a-f]{64})  ([A-Za-z0-9][A-Za-z0-9._+~-]{0,199})$`)
)

// Check reads a signed list and holds it to the keys. Nothing of a list
// that is not signed by one of them is given back.
func Check(text []byte, keys []Key) (*List, error) {
	body, line, found := bytes.Cut(text, []byte("\nsigned "))
	if !found {
		return nil, errors.New("the list of files is not signed")
	}
	body = append(body[:len(body):len(body)], '\n')
	w := strings.Fields(string(line))
	if len(w) != 3 || bytes.Count(bytes.TrimRight(line, "\n"), []byte("\n")) != 0 {
		return nil, errors.New("the signature under the list of files cannot be read")
	}
	classic, err1 := base64.StdEncoding.DecodeString(w[1])
	quantum, err2 := base64.StdEncoding.DecodeString(w[2])
	if err1 != nil || err2 != nil {
		return nil, errors.New("the signature under the list of files cannot be read")
	}
	var key *Key
	for i := range keys {
		if keys[i].ID == w[0] {
			key = &keys[i]
		}
	}
	if key == nil {
		return nil, fmt.Errorf("the list of files is signed with the key %.16q, which this program does not know", w[0])
	}
	if ed25519.VerifyWithOptions(key.classic, body, classic, &ed25519.Options{Context: purpose}) != nil {
		return nil, errors.New("the Ed25519 signature under the list of files is wrong")
	}
	if mldsa.Verify(key.quantum, body, quantum, &mldsa.Options{Context: purpose}) != nil {
		return nil, errors.New("the ML-DSA signature under the list of files is wrong")
	}
	l, err := read(string(body))
	if err == nil {
		l.Key = key.ID
	}
	return l, err
}

func read(body string) (*List, error) {
	lines := strings.Split(strings.TrimSuffix(body, "\n"), "\n")
	head := headLine.FindStringSubmatch(lines[0])
	if head == nil {
		return nil, errors.New("the list of files does not say which version it is of")
	}
	l := &List{Version: head[1], Sums: map[string]string{}}
	for _, line := range lines[1:] {
		m := fileLine.FindStringSubmatch(line)
		if m == nil || l.Sums[m[2]] != "" {
			return nil, errors.New("the list of files has a line that is not a file with its sum, or one file twice")
		}
		l.Sums[m[2]] = m[1]
	}
	if len(l.Sums) == 0 {
		return nil, errors.New("the list of files names none")
	}
	return l, nil
}

// Signer holds the secret of a key.
type Signer struct {
	Key
	classic ed25519.PrivateKey
	quantum *mldsa.PrivateKey
}

// NewSigner makes both keys of one secret of random bytes.
func NewSigner(secret []byte) (*Signer, error) {
	if len(secret) != SecretSize {
		return nil, fmt.Errorf("the secret of a key is %d bytes, and this one %d", SecretSize, len(secret))
	}
	quantum, err := mldsa.NewPrivateKey(mldsa.MLDSA65(), secret[ed25519.SeedSize:])
	if err != nil {
		return nil, err
	}
	s := &Signer{classic: ed25519.NewKeyFromSeed(secret[:ed25519.SeedSize]), quantum: quantum}
	s.Key = Key{classic: s.classic.Public().(ed25519.PublicKey), quantum: quantum.PublicKey()}
	s.ID = s.name()
	return s, nil
}

// Sign makes the signed list of a version's files out of their sums, which
// are lines as sha256sum writes them.
func (s *Signer) Sign(version, sums string) ([]byte, error) {
	body := "patchbreech " + version + "\n" + strings.TrimSpace(sums) + "\n"
	if _, err := read(body); err != nil {
		return nil, err
	}
	classic, err := s.classic.Sign(nil, []byte(body), &ed25519.Options{Context: purpose})
	if err != nil {
		return nil, err
	}
	quantum, err := s.quantum.SignDeterministic([]byte(body), &mldsa.Options{Context: purpose})
	if err != nil {
		return nil, err
	}
	b := base64.StdEncoding
	return []byte(body + "signed " + s.ID + " " + b.EncodeToString(classic) + " " + b.EncodeToString(quantum) + "\n"), nil
}
