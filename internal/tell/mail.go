// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package tell

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"html"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

func init() {
	makers["smtp"] = maker{options: []string{"fromaddress", "from", "fromname", "toaddresses", "to", "subject", "title", "auth", "encryption", "usestarttls", "starttls", "requirestarttls", "usehtml", "skiptlsverify", "timeout", "clienthost"}, make: smtpMaker}
}

// smtpConfig is how a mail server is spoken to over TLS: its certificate is
// checked against the system's roots. Tests put their own here.
var smtpConfig = func(host string, insecure bool) *tls.Config {
	return &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12, InsecureSkipVerify: insecure}
}

// The portal has its own sending of mail, which is stricter than these
// addresses can be: it never sends without protection to another machine.
// An address may name a relay that offers none, so this is its own.

// smtpMaker is smtp://[user[:password]@]host[:port]/?fromaddress=&toaddresses=.
func smtpMaker(u *url.URL, q url.Values) (func(context.Context, message) error, error) {
	// A "+" in an address is part of it, and reads as a space in a query.
	address := func(v string) string {
		v = strings.TrimSpace(v)
		if !strings.Contains(v, "<") {
			v = strings.ReplaceAll(v, " ", "+")
		}
		return v
	}
	first := func(keys ...string) string {
		for _, k := range keys {
			if v := q.Get(k); v != "" {
				return v
			}
		}
		return ""
	}
	from, err := mail.ParseAddress(address(first("fromaddress", "from")))
	if err != nil {
		return nil, errors.New("fromaddress is needed, a complete e-mail address")
	}
	if name := q.Get("fromname"); name != "" {
		from.Name = name
	}
	var to []*mail.Address
	for _, v := range strings.Split(first("toaddresses", "to"), ",") {
		if strings.TrimSpace(v) == "" {
			continue
		}
		a, err := mail.ParseAddress(address(v))
		if err != nil {
			return nil, errors.New("one of toaddresses is not a complete e-mail address")
		}
		to = append(to, a)
	}
	if u.Hostname() == "" || len(to) == 0 {
		return nil, errors.New("it is smtp://host:port/?fromaddress=ADDRESS&toaddresses=ADDRESS")
	}
	host, port := u.Hostname(), u.Port()
	if port == "" {
		port = "25"
	}
	encryption := strings.ToLower(q.Get("encryption"))
	implicit := encryption == "implicittls" || (encryption == "" || encryption == "auto") && port == "465"
	switch encryption {
	case "", "auto", "implicittls", "explicittls", "none":
	default:
		return nil, errors.New("encryption is Auto, ImplicitTLS, ExplicitTLS or None")
	}
	starttls := yes(q, "usestarttls", yes(q, "starttls", true)) && !implicit
	require := yes(q, "requirestarttls", false) || encryption == "explicittls"
	insecure := yes(q, "skiptlsverify", false)
	user, password := "", ""
	if u.User != nil {
		user = u.User.Username()
		password, _ = u.User.Password()
	}
	auth := strings.ToLower(q.Get("auth"))
	switch auth {
	case "", "unknown", "none", "plain", "login", "crammd5":
	default:
		return nil, errors.New("auth is None, Plain, Login or CRAMMD5; OAuth2 is not supported")
	}
	timeout := callTimeout
	if v := q.Get("timeout"); v != "" {
		d, err := duration(v)
		if err != nil {
			return nil, errors.New("timeout is a time such as 30s")
		}
		timeout = min(d, 5*time.Minute)
	}
	asHTML := yes(q, "usehtml", false)
	return func(ctx context.Context, m message) error {
		subject := titled(m, q)
		if subject == "" {
			subject = q.Get("subject")
		}
		body := m.body
		if asHTML {
			body = "<pre>" + html.EscapeString(body) + "</pre>"
		}
		text := letter(from, to, subject, body, asHTML)
		return again(ctx, func() error {
			ctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(host, port))
			if err != nil {
				return network(err)
			}
			defer conn.Close()
			deadline, _ := ctx.Deadline()
			conn.SetDeadline(deadline)
			if implicit {
				conn = tls.Client(conn, smtpConfig(host, insecure))
			}
			c, err := smtp.NewClient(conn, host)
			if err != nil {
				return mailError("the greeting", err)
			}
			defer c.Close()
			client := q.Get("clienthost")
			if client == "auto" {
				client, _ = os.Hostname()
			}
			if client != "" {
				if err := c.Hello(client); err != nil {
					return mailError("the greeting", err)
				}
			}
			protected := implicit
			if starttls {
				if ok, _ := c.Extension("STARTTLS"); ok {
					if err := c.StartTLS(smtpConfig(host, insecure)); err != nil {
						return mailError("STARTTLS", err)
					}
					protected = true
				} else if require {
					return errors.New("the mail server does not offer STARTTLS, and the address requires it")
				}
			}
			if !protected {
				logs.Logf("warn", "A notification is sent by mail without TLS", "service", "smtp")
			}
			if user != "" && auth != "none" {
				// A password never crosses a network in the clear.
				if !protected && !loopback(host) {
					return errors.New("the mail server offers no TLS, and a password is not sent without it")
				}
				if err := c.Auth(authFor(c, auth, user, password)); err != nil {
					return mailError("the sign-in", err)
				}
			}
			if err := c.Mail(from.Address); err != nil {
				return mailError("the sender's address", err)
			}
			for _, a := range to {
				if err := c.Rcpt(a.Address); err != nil {
					return mailError("a recipient", err)
				}
			}
			w, err := c.Data()
			if err != nil {
				return mailError("the message", err)
			}
			if _, err := w.Write(text); err != nil {
				return mailError("the message", err)
			}
			if err := w.Close(); err != nil {
				return mailError("the message", err)
			}
			c.Quit()
			return nil
		})
	}, nil
}

// mailError says at which step mail failed and with what code. A server's
// words can repeat what it was sent, so they are left out. A code of 4xx
// says to try again (RFC 5321, 4.2.1).
func mailError(step string, err error) error {
	var said *textproto.Error
	if errors.As(err, &said) {
		e := fmt.Errorf("the mail server refused %s with code %d", step, said.Code)
		if said.Code/100 == 4 {
			return later{err: e}
		}
		return e
	}
	if errors.Is(err, io.EOF) {
		return later{err: errors.New("the mail server closed the connection")}
	}
	return network(err)
}

func loopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

// passwordAuth signs in with PLAIN or LOGIN, where the caller has already seen to it
// that the connection is protected or goes nowhere but this machine.
type passwordAuth struct{ mechanism, user, password string }

func (a passwordAuth) Start(*smtp.ServerInfo) (string, []byte, error) {
	if a.mechanism == "PLAIN" {
		return "PLAIN", []byte("\x00" + a.user + "\x00" + a.password), nil
	}
	return "LOGIN", nil, nil
}

func (a passwordAuth) Next(from []byte, more bool) ([]byte, error) {
	switch {
	case !more:
		return nil, nil
	case bytes.HasPrefix(bytes.ToLower(from), []byte("user")):
		return []byte(a.user), nil
	case bytes.HasPrefix(bytes.ToLower(from), []byte("pass")):
		return []byte(a.password), nil
	}
	return nil, errors.New("the mail server asked for something unknown")
}

func authFor(c *smtp.Client, auth, user, password string) smtp.Auth {
	_, offered := c.Extension("AUTH")
	has := func(m string) bool {
		for _, o := range strings.Fields(offered) {
			if o == m {
				return true
			}
		}
		return false
	}
	switch {
	case auth == "crammd5":
		return smtp.CRAMMD5Auth(user, password)
	case auth == "login" || auth != "plain" && !has("PLAIN") && has("LOGIN"):
		return passwordAuth{"LOGIN", user, password}
	}
	return passwordAuth{"PLAIN", user, password}
}

// letter is the message as it is handed over (RFC 5322).
func letter(from *mail.Address, to []*mail.Address, subject, body string, isHTML bool) []byte {
	var b bytes.Buffer
	var all []string
	for _, a := range to {
		all = append(all, a.String())
	}
	kind := "text/plain"
	if isHTML {
		kind = "text/html"
	}
	fmt.Fprintf(&b, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMIME-Version: 1.0\r\nContent-Type: %s; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\nAuto-Submitted: auto-generated\r\n\r\n",
		from.String(), strings.Join(all, ", "), mime.QEncoding.Encode("utf-8", strings.Join(strings.Fields(subject), " ")), time.Now().Format(time.RFC1123Z), kind)
	w := quotedprintable.NewWriter(&b)
	io.WriteString(w, strings.ReplaceAll(body, "\n", "\r\n"))
	w.Close()
	return b.Bytes()
}
