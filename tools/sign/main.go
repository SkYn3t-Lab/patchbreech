// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

// Command sign makes and checks the signed lists of a release's files. The
// secret of the key, in hexadecimal, is read from standard input, so that it
// is in no argument and in no file.
//
//	sign key                                 prints the public key of the secret
//	sign list <version> <sums> <signed list> signs what sha256sum wrote
//	sign check <signed list> <folder>        needs no secret
//
// A secret is any 64 random bytes: openssl rand -hex 64
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/SkYn3t-Lab/patchbreech/internal/signed"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "sign:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	switch {
	case len(args) == 1 && args[0] == "key":
		s, err := secret()
		if err == nil {
			fmt.Println(s.Key)
		}
		return err
	case len(args) == 4 && args[0] == "list":
		s, err := secret()
		if err != nil {
			return err
		}
		sums, err := os.ReadFile(args[2])
		if err != nil {
			return err
		}
		text, err := s.Sign(args[1], string(sums))
		if err != nil {
			return err
		}
		// It is read back before anybody else has to.
		if _, err := signed.Check(text, []signed.Key{s.Key}); err != nil {
			return err
		}
		return os.WriteFile(args[3], text, 0o644)
	case len(args) == 3 && args[0] == "check":
		return check(args[1], args[2])
	}
	return fmt.Errorf("sign key | sign list <version> <sums> <signed list> | sign check <signed list> <folder>")
}

func secret() (*signed.Signer, error) {
	in, err := io.ReadAll(io.LimitReader(os.Stdin, 4096))
	if err != nil {
		return nil, err
	}
	raw, err := hex.DecodeString(string(bytes.TrimSpace(in)))
	if err != nil {
		return nil, fmt.Errorf("the secret on standard input is not in hexadecimal")
	}
	return signed.NewSigner(raw)
}

// check holds a signed list to the keys in the program, and the files of a
// folder to the list.
func check(list, folder string) error {
	text, err := os.ReadFile(list)
	if err != nil {
		return err
	}
	l, err := signed.Check(text, signed.Makers())
	if err != nil {
		return err
	}
	for name, sum := range l.Sums {
		b, err := os.ReadFile(filepath.Join(folder, name))
		if err != nil {
			return err
		}
		if have := sha256.Sum256(b); hex.EncodeToString(have[:]) != sum {
			return fmt.Errorf("%s is not the file that was signed", name)
		}
	}
	fmt.Printf("patchbreech %s, %d files, signed with the key %s\n", l.Version, len(l.Sums), l.Key)
	return nil
}
