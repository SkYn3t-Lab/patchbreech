// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package gateway

import (
	"crypto/tls"
	"net"
	"strings"
	"testing"
	"time"
)

func TestServerName(t *testing.T) {
	// A real client hello, made by this language's own TLS client.
	client, server := net.Pipe()
	go tls.Client(client, &tls.Config{ServerName: "portal.example"}).Handshake()
	server.SetReadDeadline(time.Now().Add(5 * time.Second))
	raw, name := clientHello(server)
	client.Close()
	server.Close()
	if name != "portal.example" || len(raw) < 50 {
		t.Errorf("clientHello named %q from %d bytes, want portal.example", name, len(raw))
	}
	if _, name := clientHello(strings.NewReader("GET / HTTP/1.1\r\nHost: x\r\n\r\n")); name != "" {
		t.Errorf("a plain request was read as a client hello for %q", name)
	}
	for cut := 1; cut < len(raw)-5; cut += 7 {
		serverName(raw[5 : 5+cut]) // must not panic on a short message
	}
}
