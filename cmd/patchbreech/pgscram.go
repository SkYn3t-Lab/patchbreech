// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

// Signing in to PostgreSQL with a password, by SCRAM-SHA-256: the password
// never leaves this machine, and the server has to prove it knows it too.
//
// Written from the specifications alone:
//
//	PostgreSQL 18 documentation, 54.3 "SASL Authentication"
//	    https://www.postgresql.org/docs/18/sasl-authentication.html
//	RFC 5802, "Salted Challenge Response Authentication Mechanism (SCRAM)"
//	RFC 7677, "SCRAM-SHA-256 and SCRAM-SHA-256-PLUS"
//
// The variant bound to the TLS channel (SCRAM-SHA-256-PLUS) is not here.
//
// RFC 5802 has the password prepared with SASLprep before use. That needs
// tables of Unicode this program does not carry, so the password is used as
// its bytes. For a password of ASCII characters the two are the same thing.
// For any other, the server does what 54.3.1 describes: it stored the
// password prepared, so a password whose prepared form differs from its
// bytes (one with a decomposed accent, say) will be refused as wrong.

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const pgScramMechanism = "SCRAM-SHA-256"

// pgScram is one sign-in, from the client's side.
type pgScram struct {
	password        string
	nonce           string
	firstBare       string // client-first-message-bare
	serverSignature []byte // what the server's last message has to carry
}

// newPgScram starts a sign-in. nonce is "" except in tests, which need the
// one from the RFC's example.
func newPgScram(user, password, nonce string) (*pgScram, error) {
	if nonce == "" {
		raw := make([]byte, 18)
		if _, err := rand.Read(raw); err != nil {
			return nil, err
		}
		// Base64 has no comma, which is all RFC 5802 asks of a nonce.
		nonce = base64.StdEncoding.EncodeToString(raw)
	}
	// RFC 5802, 5.1: in a name "," is written "=2C" and "=" is "=3D".
	user = strings.NewReplacer("=", "=3D", ",", "=2C").Replace(user)
	return &pgScram{password: password, nonce: nonce, firstBare: "n=" + user + ",r=" + nonce}, nil
}

// first is the client-first-message. "n,," says no channel binding and no
// other identity (RFC 5802, section 7).
func (s *pgScram) first() []byte { return []byte("n,," + s.firstBare) }

// final answers the server's first message with the proof that the client
// knows the password (RFC 5802, section 3).
func (s *pgScram) final(ctx context.Context, serverFirst []byte) ([]byte, error) {
	// server-first-message = [reserved-mext ","] nonce "," salt "," iteration-count ["," extensions]
	parts := strings.Split(string(serverFirst), ",")
	if len(parts) < 3 || !strings.HasPrefix(parts[0], "r=") || !strings.HasPrefix(parts[1], "s=") || !strings.HasPrefix(parts[2], "i=") {
		return nil, errors.New("the server's first message of the password sign-in is not in the form RFC 5802 gives")
	}
	nonce := parts[0][2:]
	// "the client MUST verify that the initial part of the nonce used in
	// subsequent messages is the same as the nonce it initially specified"
	if !strings.HasPrefix(nonce, s.nonce) || len(nonce) == len(s.nonce) {
		return nil, errors.New("the server's first message of the password sign-in does not continue this sign-in: it may not be the server it claims to be")
	}
	salt, err := base64.StdEncoding.DecodeString(parts[1][2:])
	if err != nil || len(salt) == 0 {
		return nil, errors.New("the server's first message of the password sign-in carries a salt that cannot be read")
	}
	iterations, err := strconv.Atoi(parts[2][2:])
	if err != nil || iterations < 1 {
		return nil, errors.New("the server's first message of the password sign-in carries an iteration count that cannot be read")
	}

	salted, err := pgScramHi(ctx, []byte(s.password), salt, iterations)
	if err != nil {
		return nil, err
	}
	clientKey := pgHMAC(salted, []byte("Client Key"))
	storedKey := sha256.Sum256(clientKey)
	// "c=biws" is the base64 of "n,,": the same header as in the first message.
	finalWithoutProof := "c=biws,r=" + nonce
	authMessage := []byte(s.firstBare + "," + string(serverFirst) + "," + finalWithoutProof)
	clientSignature := pgHMAC(storedKey[:], authMessage)
	proof := make([]byte, len(clientKey))
	for i := range proof {
		proof[i] = clientKey[i] ^ clientSignature[i]
	}
	s.serverSignature = pgHMAC(pgHMAC(salted, []byte("Server Key")), authMessage)
	return []byte(finalWithoutProof + ",p=" + base64.StdEncoding.EncodeToString(proof)), nil
}

// verify checks the server's last message: only a server that holds the
// password's verifier can produce the signature in it.
func (s *pgScram) verify(serverFinal []byte) error {
	if s.serverSignature == nil {
		return errors.New("the server ended the password sign-in before it began")
	}
	msg := string(serverFinal)
	if strings.HasPrefix(msg, "e=") {
		return fmt.Errorf("the server refused the password sign-in: %s", strings.SplitN(msg[2:], ",", 2)[0])
	}
	if !strings.HasPrefix(msg, "v=") {
		return errors.New("the server's last message of the password sign-in is not in the form RFC 5802 gives")
	}
	got, err := base64.StdEncoding.DecodeString(strings.SplitN(msg[2:], ",", 2)[0])
	if err != nil || !hmac.Equal(got, s.serverSignature) {
		return errors.New("the server could not prove that it knows the password: it may not be the server it claims to be")
	}
	return nil
}

func pgHMAC(key, data []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write(data)
	return m.Sum(nil)
}

// pgScramHi is Hi() of RFC 5802, section 2.2: PBKDF2 with HMAC-SHA-256 and
// an output of one block. The server names the number of rounds, so the
// work is given up when ctx ends.
func pgScramHi(ctx context.Context, password, salt []byte, iterations int) ([]byte, error) {
	m := hmac.New(sha256.New, password)
	m.Write(salt)
	m.Write([]byte{0, 0, 0, 1})
	u := m.Sum(nil)
	out := bytes.Clone(u)
	for i := 1; i < iterations; i++ {
		if i%4096 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		m.Reset()
		m.Write(u)
		u = m.Sum(u[:0])
		for j := range out {
			out[j] ^= u[j]
		}
	}
	return out, nil
}
