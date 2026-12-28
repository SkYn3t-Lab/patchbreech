// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

// A record of what travels today may be kept until a quantum computer can
// read it. The hybrid key exchange X25519MLKEM768 is what guards against
// that, and Go offers it unless somebody narrows the choice.

// TestThePortalAgreesOnThePostQuantumKeyExchange connects to the server as
// the portal builds it with a client that will take nothing else.
func TestThePortalAgreesOnThePostQuantumKeyExchange(t *testing.T) {
	stand := httptest.NewTLSServer(http.NotFoundHandler())
	defer stand.Close()
	srv := portalServer("", http.NotFoundHandler())
	conf := srv.TLSConfig.Clone()
	if conf == nil {
		conf = &tls.Config{}
	}
	conf.Certificates = stand.TLS.Certificates
	srv.TLSConfig = conf
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go srv.ServeTLS(ln, "", "")
	defer srv.Close()

	client := stand.Client()
	client.Transport.(*http.Transport).TLSClientConfig.CurvePreferences = []tls.CurveID{tls.X25519MLKEM768}
	resp, err := client.Get("https://" + ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.TLS.CurveID != tls.X25519MLKEM768 {
		t.Errorf("the key exchange was %v", resp.TLS.CurveID)
	}
}

// TestMailOffersThePostQuantumKeyExchange reads what the portal's connection
// to a mail server offers, from the other end of a pipe.
func TestMailOffersThePostQuantumKeyExchange(t *testing.T) {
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
	tls.Client(ours, mailTLS("mail.example.com")).Handshake()
	if got := <-offered; !slices.Contains(got, tls.X25519MLKEM768) {
		t.Errorf("offered %v", got)
	}
}
