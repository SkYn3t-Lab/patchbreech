// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package logs

import (
	"bufio"
	"crypto/tls"
	"encoding/pem"
	"io"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// wellFormed is a message as RFC 5424 has it, with nothing for its
// structured data.
var wellFormed = regexp.MustCompile(`^<(\d{1,3})>1 (\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:Z|[+-]\d\d:\d\d)) ([!-~]{1,255}) ([!-~]{1,48}) ([!-~]{1,128}) ([!-~]{1,32}) - (.+)$`)

// heard reads one message as a server does: behind its length over TLS,
// up to the end of the line over TCP.
func heard(t *testing.T, r *bufio.Reader, counted bool) string {
	t.Helper()
	if !counted {
		s, err := r.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSuffix(s, "\n")
	}
	n, err := r.ReadString(' ')
	if err != nil {
		t.Fatal(err)
	}
	size, err := strconv.Atoi(strings.TrimSpace(n))
	if err != nil {
		t.Fatalf("a message with no length before it: %q", n)
	}
	b := make([]byte, size)
	if _, err := io.ReadFull(r, b); err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// until reads messages up to the first that holds some words.
func until(t *testing.T, r *bufio.Reader, counted bool, words string) string {
	t.Helper()
	for range 50 {
		if m := heard(t, r, counted); strings.Contains(m, words) {
			return m
		}
	}
	t.Fatalf("%q was not sent", words)
	return ""
}

func TestTheLogIsSentOnOverTLS(t *testing.T) {
	defer Reset()
	// A certificate for example.com and 127.0.0.1, which only this test trusts.
	made := httptest.NewTLSServer(nil)
	defer made.Close()
	cert := made.TLS.Certificates[0]
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]}), 0o600); err != nil {
		t.Fatal(err)
	}
	server, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	if err := Setup("portal", "info", "", 30); err != nil {
		t.Fatal(err)
	}
	if err := SendTo("tls://"+server.Addr().String(), ca); err != nil {
		t.Fatal(err)
	}
	Logf("info", "Signed in", "who", "alex")
	Logf("warn", "Request", "method", "GET", "path", "/é\n", "status", 401)
	Logf("error", "The disk is full")
	Logf("debug", "nobody asked for this")
	conn, err := server.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(20 * time.Second))
	r := bufio.NewReader(conn)
	for _, want := range []struct{ pri, kind, holds string }{
		{"30", "log", "The log is sent on to a log server"},
		{"110", "activity", `msg="Signed in" who=alex`},
		{"28", "request", "status=401"},
		{"27", "log", "The disk is full"},
	} {
		got := heard(t, r, true)
		m := wellFormed.FindStringSubmatch(got)
		if m == nil {
			t.Fatalf("no syslog message: %q", got)
		}
		if m[1] != want.pri || m[4] != "patchbreech-portal" || m[6] != want.kind || !strings.Contains(m[7], want.holds) {
			t.Errorf("%q, want the priority %s, the kind %s and %q", got, want.pri, want.kind, want.holds)
		}
	}
	SentOn(5 * time.Second)
	if n := sending.left; n != 0 {
		t.Errorf("%d lines are left", n)
	}
}

// A server nobody vouches for is told nothing.
func TestALogServerHasToProveItsName(t *testing.T) {
	defer Reset()
	made := httptest.NewTLSServer(nil)
	defer made.Close()
	s, err := newSender("tls://"+strings.TrimPrefix(made.URL, "https://"), "")
	if err != nil {
		t.Fatal(err)
	}
	if conn, err := s.dial(); err == nil {
		conn.Close()
		t.Error("a server with a certificate of nobody's was trusted")
	}
}

// Lines wait for a server that is away, and go to it when it is back.
func TestLinesWaitForTheLogServer(t *testing.T) {
	defer Reset()
	server, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	at := server.Addr().String()
	s, err := newSender("tcp://"+at, "")
	if err != nil {
		t.Fatal(err)
	}
	s.retry, s.part = 20*time.Millisecond, "portal"
	logMu.Lock()
	sending = s
	logMu.Unlock()
	go s.run()
	Logf("info", "before")
	conn, err := server.Accept()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetDeadline(time.Now().Add(20 * time.Second))
	until(t, bufio.NewReader(conn), false, "msg=\"before\"")
	conn.Close()
	server.Close()
	time.Sleep(200 * time.Millisecond) // the end of the connection arrives
	Logf("info", "while it was away")
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		s.mu.Lock()
		away := s.away
		s.mu.Unlock()
		if away {
			break
		}
		if time.Now().After(end) {
			t.Fatal("nobody noticed that the server is away")
		}
	}
	if server, err = net.Listen("tcp", at); err != nil {
		t.Skip("the port was taken by another program: " + err.Error())
	}
	defer server.Close()
	if conn, err = server.Accept(); err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(20 * time.Second))
	r := bufio.NewReader(conn)
	until(t, r, false, "while it was away")
	until(t, r, false, "The log server cannot be reached")
	until(t, r, false, "The log server can be reached again")
}

// Nothing waits for a full queue, and what found no room is counted.
func TestAFullQueueHoldsNobodyUp(t *testing.T) {
	s, err := newSender("tcp://192.0.2.1:514", "")
	if err != nil {
		t.Fatal(err)
	}
	for range serverKept + 7 {
		s.take("a line")
	}
	if s.lost != 7 || s.left != serverKept {
		t.Errorf("%d lost and %d left, want 7 and %d", s.lost, s.left, serverKept)
	}
}

func TestALogServersAddress(t *testing.T) {
	for address, want := range map[string]string{
		"tls://logs.example": "logs.example:6514", "tcp://logs.example": "logs.example:514", "udp://192.0.2.7:1514": "192.0.2.7:1514", "tls://[2001:db8::1]:6514": "[2001:db8::1]:6514",
	} {
		if s, err := newSender(address, ""); err != nil || s.at != want {
			t.Errorf("%s: %+v %v, want %s", address, s, err, want)
		}
	}
	for _, wrong := range []string{"", "logs.example", "logs.example:514", "https://logs.example", "tls://", "tls://alex:word@logs.example", "tcp://logs.example/path"} {
		if _, err := newSender(wrong, ""); err == nil {
			t.Errorf("%q was taken for an address", wrong)
		}
	}
	if _, err := newSender("tcp://logs.example", "ca.pem"); err == nil {
		t.Error("a certificate authority was taken for a connection without TLS")
	}
	s, _ := newSender("udp://logs.example", "")
	s.part = "portal"
	if m := s.framed(s.message(`time="2026-12-26T12:00:00Z" level=info msg="` + strings.Repeat("é", 9000) + `"`)); len(m) > serverMost || wellFormed.FindString(m) == "" {
		t.Errorf("a long line became %d bytes", len(m))
	}
}
