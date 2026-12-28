// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"io"
	"math/big"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// fakeMail is a mail server for the tests: enough of SMTP to take a
// message, with TLS from the first byte, STARTTLS or neither, and a name
// and password it knows. It keeps what it was given and what it saw.
type fakeMail struct {
	t        *testing.T
	ln       net.Listener
	cert     tls.Certificate
	roots    *x509.CertPool
	implicit bool // TLS from the first byte
	startTLS bool // offers STARTTLS
	user     string
	password string

	mu       sync.Mutex
	messages []string // each message as it was handed over
	said     []string // every command, in order
	authTLS  []bool   // for each AUTH, whether the connection was protected
}

func newFakeMail(t *testing.T, implicit, startTLS bool) *fakeMail {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "mail.test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IsCA: true, BasicConstraintsValid: true, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, DNSNames: []string{"localhost"}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(der)
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeMail{t: t, ln: ln, cert: tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, roots: roots,
		implicit: implicit, startTLS: startTLS, user: "portal", password: "s3cret-mail-password"}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go f.serve(conn)
		}
	}()
	return f
}

func (f *fakeMail) port() int { return f.ln.Addr().(*net.TCPAddr).Port }

func (f *fakeMail) serve(conn net.Conn) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(20 * time.Second))
	secure := false
	if f.implicit {
		tc := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{f.cert}})
		if tc.Handshake() != nil {
			return
		}
		conn, secure = tc, true
	}
	r := bufio.NewReader(conn)
	say := func(s string) { io.WriteString(conn, s+"\r\n") }
	say("220 mail.test ready")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		verb := strings.ToUpper(strings.SplitN(line, " ", 2)[0])
		f.mu.Lock()
		f.said = append(f.said, verb)
		f.mu.Unlock()
		switch verb {
		case "EHLO", "HELO":
			say("250-mail.test")
			if f.startTLS && !secure {
				say("250-STARTTLS")
			}
			say("250 AUTH PLAIN")
		case "STARTTLS":
			if !f.startTLS {
				say("502 not offered")
				continue
			}
			say("220 go ahead")
			tc := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{f.cert}})
			if tc.Handshake() != nil {
				return
			}
			conn, secure = tc, true
			r = bufio.NewReader(conn)
		case "AUTH":
			f.mu.Lock()
			f.authTLS = append(f.authTLS, secure)
			f.mu.Unlock()
			parts := strings.Fields(line)
			got := ""
			if len(parts) == 3 {
				b, _ := base64.StdEncoding.DecodeString(parts[2])
				got = string(b)
			}
			if got == "\x00"+f.user+"\x00"+f.password {
				say("235 welcome")
			} else {
				say("535 the name or the password is wrong")
			}
		case "MAIL", "RCPT":
			say("250 ok")
		case "DATA":
			say("354 go on")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				b.WriteString(strings.TrimPrefix(l, "."))
			}
			f.mu.Lock()
			f.messages = append(f.messages, b.String())
			f.mu.Unlock()
			say("250 taken")
		case "QUIT":
			say("221 bye")
			return
		default:
			say("500 what")
		}
	}
}

func (f *fakeMail) got() (messages, said []string, authTLS []bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.messages...), append([]string(nil), f.said...), append([]bool(nil), f.authTLS...)
}

// trust has the portal hold the fake server's certificate to the fake
// server's own authority, for the length of a test.
func (f *fakeMail) trust(t *testing.T) {
	was := mailTLS
	mailTLS = func(host string) *tls.Config {
		return &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12, RootCAs: f.roots}
	}
	t.Cleanup(func() { mailTLS = was })
}

// A letter reaches a mail server over each kind of protection, signed in,
// whole: its headers, a subject and a text of any characters, a line that
// begins with a full stop, and no header of the sender's choosing.
func TestMailIsHandedOverWhole(t *testing.T) {
	text := "First line.\n.A line that begins with a full stop.\nGrüße, 日本語, and a line that is long enough to have to be broken somewhere before the end of it is reached, as a mail server asks of every line.\n"
	for _, c := range []struct {
		what, security     string
		implicit, startTLS bool
	}{
		{"TLS from the first byte", "tls", true, false},
		{"STARTTLS", "starttls", false, true},
	} {
		f := newFakeMail(t, c.implicit, c.startTLS)
		f.trust(t)
		m := mailSetup{Host: "127.0.0.1", Port: f.port(), Security: c.security, From: "portal@example.org", User: f.user, Password: f.password}
		subject := "Report made: Wöchentlich\r\nBcc: someone@example.net"
		if err := sendMail(context.Background(), m, letter{To: "ann@example.com", Subject: subject, Text: text}); err != nil {
			t.Fatalf("%s: %v", c.what, err)
		}
		messages, _, authTLS := f.got()
		if len(messages) != 1 || len(authTLS) != 1 || !authTLS[0] {
			t.Fatalf("%s: %d messages, signed in over a protected connection: %v", c.what, len(messages), authTLS)
		}
		msg, err := mail.ReadMessage(strings.NewReader(messages[0]))
		if err != nil {
			t.Fatalf("%s: what arrived is not a message: %v", c.what, err)
		}
		got, _ := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
		if got != "Report made: Wöchentlich Bcc: someone@example.net" || msg.Header.Get("Bcc") != "" {
			t.Errorf("%s: the subject arrived as %q, and a Bcc header as %q", c.what, got, msg.Header.Get("Bcc"))
		}
		for name, want := range map[string]string{"From": "portal@example.org", "To": "ann@example.com", "Mime-Version": "1.0", "Auto-Submitted": "auto-generated",
			"Content-Type": "text/plain; charset=utf-8", "Content-Transfer-Encoding": "quoted-printable"} {
			if msg.Header.Get(name) != want {
				t.Errorf("%s: the header %s is %q, want %q", c.what, name, msg.Header.Get(name), want)
			}
		}
		if _, err := msg.Header.Date(); err != nil || !strings.HasSuffix(msg.Header.Get("Message-Id"), "@example.org>") {
			t.Errorf("%s: the date (%v) or the message's own name (%q) is not as a message's should be", c.what, err, msg.Header.Get("Message-Id"))
		}
		body, _ := io.ReadAll(quotedprintable.NewReader(msg.Body))
		if strings.TrimRight(strings.ReplaceAll(string(body), "\r\n", "\n"), "\n") != strings.TrimRight(text, "\n") {
			t.Errorf("%s: the text arrived as %q", c.what, body)
		}
		for _, line := range strings.Split(messages[0], "\r\n") {
			if len(line) > 78 {
				t.Errorf("%s: a line of %d characters was sent: %q", c.what, len(line), line)
			}
		}
		if strings.Contains(strings.ReplaceAll(messages[0], "\r\n", ""), "\n") {
			t.Errorf("%s: a line was sent that does not end as mail's lines do", c.what)
		}
	}
}

// Nothing is sent in the clear: not when the server offers no STARTTLS,
// not when its certificate is not one this machine trusts, not to another
// machine with no protection; and what is wrong is said without the
// password in it.
func TestMailIsNotSentUnprotected(t *testing.T) {
	plain := newFakeMail(t, false, false)
	m := mailSetup{Host: "127.0.0.1", Port: plain.port(), Security: "starttls", From: "portal@example.org", User: plain.user, Password: plain.password}
	err := sendMail(context.Background(), m, letter{To: "ann@example.com", Subject: "s", Text: "t"})
	if err == nil || !strings.Contains(err.Error(), "does not offer STARTTLS") {
		t.Errorf("to a server that offers no STARTTLS: %v", err)
	}
	if messages, said, auth := plain.got(); len(messages) != 0 || len(auth) != 0 || strings.Contains(strings.Join(said, " "), "MAIL") {
		t.Errorf("to a server that offers no STARTTLS, the portal still said %v", said)
	}

	// A certificate from an authority nobody here trusts.
	untrusted := newFakeMail(t, true, false)
	m = mailSetup{Host: "127.0.0.1", Port: untrusted.port(), Security: "tls", From: "portal@example.org", User: untrusted.user, Password: untrusted.password}
	if err := sendMail(context.Background(), m, letter{To: "ann@example.com", Subject: "s", Text: "t"}); err == nil || !strings.Contains(err.Error(), "did not prove who it is") {
		t.Errorf("to a server whose certificate is not trusted: %v", err)
	}
	if messages, _, auth := untrusted.got(); len(messages) != 0 || len(auth) != 0 {
		t.Errorf("a server whose certificate is not trusted was given %d messages and %d sign-ins", len(messages), len(auth))
	}

	// With no protection, to this same machine only, and without signing in.
	local := newFakeMail(t, false, false)
	m = mailSetup{Host: "127.0.0.1", Port: local.port(), Security: "none", From: "portal@example.org"}
	if err := sendMail(context.Background(), m, letter{To: "ann@example.com", Subject: "s", Text: "t"}); err != nil {
		t.Errorf("with no protection to this same machine: %v", err)
	}
	if messages, _, _ := local.got(); len(messages) != 1 {
		t.Errorf("this same machine took %d messages", len(messages))
	}
	m.Host = "192.0.2.1" // an address set aside for examples: nothing answers
	if err := sendMail(context.Background(), m, letter{To: "ann@example.com", Subject: "s", Text: "t"}); err == nil {
		t.Errorf("mail was sent with no protection to another machine")
	}

	// A wrong password is said to be so, and is not repeated.
	f := newFakeMail(t, true, false)
	f.trust(t)
	m = mailSetup{Host: "127.0.0.1", Port: f.port(), Security: "tls", From: "portal@example.org", User: f.user, Password: "not-the-s3cret"}
	err = sendMail(context.Background(), m, letter{To: "ann@example.com", Subject: "s", Text: "t"})
	if err == nil || !strings.Contains(err.Error(), "did not accept the name and password") || strings.Contains(err.Error(), "s3cret") {
		t.Errorf("with a wrong password: %v", err)
	}
	// An address that is not one.
	if err := sendMail(context.Background(), m, letter{To: "not an address", Subject: "s", Text: "t"}); err == nil {
		t.Errorf("mail was sent to something that is not an address")
	}
}

// The settings of mail are checked as they are typed, say what is missing,
// and a report that asked for mail is mailed to its owner when it is made:
// when it is, the page says when; when it cannot be, the report is still
// made and kept, and the page says why.
func TestAReportIsMailedToItsOwner(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	f := newFakeMail(t, true, false)
	f.trust(t)

	if _, err := s.p.mailSetupOf(); err != errNoMail {
		t.Fatalf("with nothing set, mail is said to be: %v", err)
	}
	bad, _ := s.p.ChangeSettings("administrator", map[string]string{"mail_host": "smtp://mail.example.org/", "mail_from": "not an address", "mail_user": "a\nb", "mail_port": "70000"})
	if len(bad) != 4 {
		t.Errorf("four things that are not acceptable were taken as: %v", bad)
	}
	set := func(values map[string]string) {
		t.Helper()
		if bad, err := s.p.ChangeSettings("administrator", values); err != nil || len(bad) != 0 {
			t.Fatalf("saving %v: %v %v", values, bad, err)
		}
	}
	set(map[string]string{"mail_host": "192.0.2.1", "mail_from": "portal@example.org", "mail_security": "none"})
	if _, err := s.p.mailSetupOf(); err == nil || !strings.Contains(err.Error(), "only to a mail server on this same machine") {
		t.Errorf("no protection to another machine is said to be: %v", err)
	}
	set(map[string]string{"mail_host": "127.0.0.1", "mail_port": strconv.Itoa(f.port()), "mail_security": "", "mail_user": f.user})
	if _, err := s.p.mailSetupOf(); err == nil || !strings.Contains(err.Error(), "--mail-password-file") {
		t.Errorf("a name to sign in with and no password is said to be: %v", err)
	}
	s.p.mailPassword = f.password
	if m, err := s.p.mailSetupOf(); err != nil || m.Security != "tls" || m.Port != f.port() {
		t.Fatalf("set up, mail is %+v %v", m, err)
	}

	// An account with an address sets up a report with mail.
	if err := s.p.AddAccount("administrator", "ann", "viewer", "a long enough password 1", "ann@example.com"); err != nil {
		t.Fatal(err)
	}
	s.p.mu.Lock()
	s.p.accounts["ann"].Email = "ann@example.com"
	s.p.saveAccounts()
	s.p.done()
	id, err := s.p.SaveReport("ann", Scheduled{Name: "Devices, weekly", Page: "/", Every: "week", Weekday: 1, Hour: 6, Keep: 5, Mail: true, Base: "https://portal.example"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if !s.p.runReport("ann", id, now) {
		t.Fatal("the report was not made")
	}
	messages, _, _ := f.got()
	if len(messages) != 1 {
		t.Fatalf("%d messages arrived for one report", len(messages))
	}
	msg, _ := mail.ReadMessage(strings.NewReader(messages[0]))
	body, _ := io.ReadAll(quotedprintable.NewReader(msg.Body))
	if msg.Header.Get("To") != "ann@example.com" || !strings.HasPrefix(msg.Header.Get("Subject"), "Report made: Devices, weekly (") ||
		!strings.Contains(string(body), "https://portal.example/reports") || !strings.Contains(string(body), `The report "Devices, weekly" was made on `) {
		t.Errorf("the mail about the report: to %q, subject %q, text %q", msg.Header.Get("To"), msg.Header.Get("Subject"), body)
	}
	r, _, _ := s.p.reportOf(id)
	if r.Mailed.IsZero() || r.MailProblem != "" {
		t.Errorf("after the mail was sent the report says: mailed %v, problem %q", r.Mailed, r.MailProblem)
	}

	// The mail server is gone: the report is made and kept all the same,
	// and says why no mail was sent.
	f.ln.Close()
	results := func() int {
		got, _ := s.p.store.reportResults([]string{id})
		return len(got[id])
	}
	before := results()
	if !s.p.runReport("ann", id, now.Add(time.Hour)) {
		t.Fatal("with the mail server gone the report was not made")
	}
	r, _, _ = s.p.reportOf(id)
	if results() != before+1 || !strings.Contains(r.MailProblem, "could not be reached") || r.Problem != "" {
		t.Errorf("with the mail server gone: %d results where there were %d, the report says %q about mail and %q about itself", results(), before, r.MailProblem, r.Problem)
	}
	// A report that did not ask for mail sends none.
	quiet, err := s.p.SaveReport("ann", Scheduled{Name: "Quiet", Page: "/", Every: "day", Hour: 6, Keep: 5})
	if err != nil {
		t.Fatal(err)
	}
	s.p.runReport("ann", quiet, now)
	if r, _, _ := s.p.reportOf(quiet); r.MailProblem != "" || !r.Mailed.IsZero() {
		t.Errorf("a report that asked for no mail says %q, mailed %v", r.MailProblem, r.Mailed)
	}
}
