// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package hostos

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// How a secret is given to this program.
//
// Every secret a person hands to patchbreech as it starts is handed over
// the same way: in a file, named by a flag that ends in -file or by the
// variable of the same name. The database's address, which holds a
// password, is --database-file; an agent's one-time enrollment token is
// --enroll-file. A file is what a container's secrets and a service's
// credentials are, it is read by this program alone, and it is in nobody's
// list of running programs.
//
// A secret typed into the command that starts this program is refused,
// and nothing is done with it: a command line can be read by every user
// of the machine for as long as the program runs, and it stays in the
// history of the shell it was typed in. That is --database with an
// address that has a password in it, and --enroll.
//
// Each can still be given as it is in the environment, because that is
// how they were given before there was a rule. The environment is handed
// down to every program this one starts, so a secret given so is used and
// a warning says, once, how to give it instead.
//
// What this program writes that is a secret, it writes for its owner alone
// (mode 0600): the administrator token of a first start, and an agent's
// identity. What it keeps to check a secret against is a hash. No secret
// is logged or repeated in a message.

// SecretMost is more than any secret given this way holds.
const SecretMost = 16 << 10

// SecretFrom is the secret that was given as it is, or the one in a file,
// or the one on standard input when the file is "-". what names the secret
// in words, for a message, and flag the flag that takes the file. given
// says it was handed over as it is, which the caller warns about.
func SecretFrom(what, flag, direct, file string, stdin io.Reader) (secret string, given bool, err error) {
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
		line, readErr := bufio.NewReader(io.LimitReader(stdin, SecretMost)).ReadString('\n')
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
		if b, err = io.ReadAll(io.LimitReader(f, SecretMost)); err != nil {
			return "", false, fmt.Errorf("the file that holds %s cannot be read: %w", what, err)
		}
	}
	secret = strings.TrimSpace(string(text.OfFile(b)))
	if secret == "" {
		if file == "-" {
			return "", false, fmt.Errorf("%s was to come on standard input, and nothing came", what)
		}
		return "", false, fmt.Errorf("the file %s, which should hold %s, is empty", file, what)
	}
	return secret, false, nil
}

// WarnSecretGiven says, once at a start, that a secret was handed over
// where others can read it, and how to hand it over instead.
func WarnSecretGiven(what, flag string) {
	logs.Logf("warn", "A secret was given in the environment, where every program this one starts can read it. It was used. Give it in a file instead", "secret", what, "with", flag)
}

// TypedSecret answers a start in which a secret was typed into the
// command. what names the secret, typed is the flag it came with and file
// the flag to give it with instead. The secret is not in the answer.
func TypedSecret(what, typed, file string) error {
	return fmt.Errorf("%s was typed into the command with %s, where every user of this machine can read it for as long as the program runs. Nothing was done with it. Put it in a file and name the file with %s", what, typed, file)
}

// WasTyped says the flag of that name was on the command line of this
// start, which a value that came from the environment was not.
func WasTyped(name string) bool {
	found := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == name {
			found = true
		}
	})
	return found
}

// HoldsPassword says a database's address has a password in it. An
// address that cannot be read is taken to have one.
func HoldsPassword(address string) bool {
	u, err := url.Parse(address)
	if err != nil {
		return true
	}
	if _, has := u.User.Password(); has {
		return true
	}
	return strings.Contains(address, "password=")
}
