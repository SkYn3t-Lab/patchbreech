// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package postgres

import (
	"crypto/tls"
	"net"
	"slices"
	"testing"
)

// TestTheDatabaseConnectionOffersThePostQuantumKeyExchange reads what the
// connection to the database offers, from the other end of a pipe.
func TestTheDatabaseConnectionOffersThePostQuantumKeyExchange(t *testing.T) {
	conf, err := (&Config{Host: "db.example.com", SSLMode: "verify-full"}).tlsConfig()
	if err != nil {
		t.Fatal(err)
	}
	ours, theirs := net.Pipe()
	defer ours.Close()
	offered := make(chan []tls.CurveID, 1)
	go func() {
		defer theirs.Close()
		tls.Server(theirs, &tls.Config{GetConfigForClient: func(h *tls.ClientHelloInfo) (*tls.Config, error) {
			offered <- h.SupportedCurves
			return nil, net.ErrClosed
		}}).Handshake()
	}()
	tls.Client(ours, conf).Handshake()
	if got := <-offered; !slices.Contains(got, tls.X25519MLKEM768) {
		t.Errorf("offered %v", got)
	}
}
