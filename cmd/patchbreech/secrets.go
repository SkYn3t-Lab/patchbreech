// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// How a secret is given to this program.
//
// Every secret a person hands to patchbreech as it starts is handed over
// the same way: in a file, named by a flag that ends in -file or by the
// variable of the same name. The database's address, which holds a
// password, is --database-file; an agent's one-time enrolment token is
// --enrol-file. A file is what a container's secrets and a service's
// credentials are, it is read by this program alone, and it is in nobody's
// list of running programs.
//
// Each can still be given as it is, on the command line or in the
// environment, because that is how they were given before there was a
// rule. A command line can be read by every user of the machine, and the
// environment is handed down to every program this one starts, so a secret
// given so is used and a warning says, once, how to give it instead.
//
// What this program writes that is a secret, it writes for its owner alone
// (mode 0600): the administrator token of a first start, and an agent's
// identity. What it keeps to check a secret against is a hash. No secret
// is logged or repeated in a message.

// secretMost is more than any secret given this way holds.
const secretMost = 16 << 10

// secretFrom is the secret that was given as it is, or the one in a file,
// or the one on standard input when the file is "-". what names the secret
// in words, for a message, and flag the flag that takes the file. given
// says it was handed over as it is, which the caller warns about.
func secretFrom(what, flag, direct, file string, stdin io.Reader) (secret string, given bool, err error) {
	switch {
	case direct != "" && file != "":
		return "", false, fmt.Errorf("%s was given twice, as it is and in a file: give it one way", what)
	case direct != "":
		return direct, true, nil
	case file == "":
		return "", false, nil
	}
	var b []byte
	if file == "-" {
		// One line: what follows it is not this program's to read.
		line, readErr := bufio.NewReader(io.LimitReader(stdin, secretMost)).ReadString('\n')
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return "", false, fmt.Errorf("%s could not be read from standard input: %w", what, readErr)
		}
		b = []byte(line)
	} else {
		f, openErr := os.Open(file)
		if openErr != nil {
			return "", false, fmt.Errorf("the file that holds %s cannot be read: %w", what, openErr)
		}
		defer f.Close()
		if b, err = io.ReadAll(io.LimitReader(f, secretMost)); err != nil {
			return "", false, fmt.Errorf("the file that holds %s cannot be read: %w", what, err)
		}
	}
	secret = strings.TrimSpace(string(b))
	if secret == "" {
		if file == "-" {
			return "", false, fmt.Errorf("%s was to come on standard input, and nothing came", what)
		}
		return "", false, fmt.Errorf("the file %s, which should hold %s, is empty", file, what)
	}
	return secret, false, nil
}

// warnSecretGiven says, once at a start, that a secret was handed over
// where others can read it, and how to hand it over instead.
func warnSecretGiven(what, flag string) {
	logf("warn", "A secret was given on the command line or in the environment, where other users and programs of this machine can read it. It was used. Give it in a file instead", "secret", what, "with", flag)
}
