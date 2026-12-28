// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package mcp

import (
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/SkYn3t-Lab/patchbreech/internal/agent"
	"github.com/SkYn3t-Lab/patchbreech/internal/environ"
	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// Command serves a portal's API to an assistant on standard input and
// output, until the input ends. Standard output holds the protocol's
// messages and nothing else.
func Command() {
	logs.ToStandardError()
	portal := flag.String("portal", environ.Get("PORTAL", ""), "address of the portal, such as https://portal.example")
	keyFile := flag.String("api-key-file", environ.Get("API_KEY_FILE", ""), "a file that holds an API key of the portal")
	ca := flag.String("ca", environ.Get("CA", ""), "file of a certificate authority to trust for the portal, besides the system's")
	flag.Parse()
	fail := func(msg string) {
		fmt.Fprintln(os.Stderr, "patchbreech mcp: "+msg)
		os.Exit(1)
	}
	// Standard input carries the protocol, so it cannot carry the key.
	if *keyFile == "-" {
		fail("--api-key-file names a file: standard input is the assistant's")
	}
	key, given, err := hostos.SecretFrom("the API key", "--api-key-file", environ.Get("API_KEY", ""), *keyFile, nil)
	switch {
	case err != nil:
		fail(err.Error())
	case *portal == "" || key == "":
		fail("give --portal, and --api-key-file with a file that holds a key made on the portal's account page")
	case given:
		hostos.WarnSecretGiven("the API key", "--api-key-file")
	}
	address, err := agent.CheckPortalURL(*portal)
	if err != nil {
		fail(err.Error())
	}
	client, err := agent.PortalClient(*ca)
	if err != nil {
		fail("cannot set up the connection to the portal: " + err.Error())
	}
	if err := New(NewPortal(address, key, client)).Serve(context.Background(), os.Stdin, os.Stdout); err != nil {
		fail(err.Error())
	}
}
