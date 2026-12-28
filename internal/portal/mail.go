// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

// Mail the portal sends out.
//
// The portal sends mail through a mail server its owner names on the
// Settings page: the server, its port, how the connection is protected,
// the address the mail is from, and the name to sign in with. The password
// for that name is a secret, so it is given as every secret is, in a file
// named when the portal starts (--mail-password-file), and is not on any
// page or in the database.
//
// A connection that carries a password or a report's subject is protected
// or it is not made. "tls" is TLS from the first byte, which is what a
// mail server offers on port 465 and what RFC 8314 prefers; "starttls"
// asks for TLS on a connection that began in the clear, as on port 587,
// and gives up when the server does not offer it, because an attacker in
// the middle can take the offer out (RFC 3207, section 6); "none" is
// allowed only to this same machine. The server's certificate must be
// valid for its name.
//
// What is sent is small and plain: a text that says what was made and
// where in the portal it is. A report itself is attached only when its
// owner asks for that, because it may hold what only its owner may see, and
// mail is read by whoever handles it on the way; the link asks whoever
// follows it to sign in.

// mailSetup is everything needed to send: what the settings say and the
// password the portal was started with.
type mailSetup struct {
	Host     string
	Port     int
	Security string // "tls", "starttls" or "none"
	From     string
	User     string
	Password string
}

// mailTimeout is how long one message may take to hand over, start to
// finish. A mail server that does not answer must not hold up the portal.
const mailTimeout = time.Minute

// errNoMail answers when mail is not set up.
var errNoMail = errors.New("mail is not set up: the Settings page needs the mail server and the address mail is sent from")

// mailSetupOf puts the settings and the password together, and says what
// is missing or not allowed. Callers do not hold the lock.
func (p *Portal) mailSetupOf() (mailSetup, error) {
	cfg := p.Cfg()
	m := mailSetup{Host: cfg.MailHost, Port: cfg.MailPort, Security: cfg.MailSecurity, From: cfg.MailFrom, User: cfg.MailUser, Password: p.mailPassword}
	if m.Security == "" {
		m.Security = "tls"
	}
	if m.Host == "" || m.From == "" {
		return m, errNoMail
	}
	if m.Security == "none" && !isLoopbackHost(m.Host) {
		return m, errors.New("mail is set to be sent with no protection, which is allowed only to a mail server on this same machine: choose TLS or STARTTLS on the Settings page")
	}
	if m.User != "" && m.Password == "" {
		return m, errors.New("the Settings page names " + strconv.Quote(m.User) + " to sign in to the mail server with, and the portal was started without its password: start it with --mail-password-file")
	}
	return m, nil
}

// mailOff says, in words for a page, why no mail can be sent now, or
// nothing when it can. Callers do not hold the lock.
func (p *Portal) mailOff() string {
	if _, err := p.mailSetupOf(); err != nil {
		return capital(err.Error()) + "."
	}
	return ""
}

// emailOf is the email address of an account, or nothing. Callers do not
// hold the lock.
func (p *Portal) emailOf(account string) string {
	p.mu.Lock()
	defer p.done()
	if a := p.accounts[account]; a != nil {
		return a.Email
	}
	return ""
}

// isLoopbackHost says whether a host is this same machine.
func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

// letter is one message: to one address, with a subject and a plain text.
type letter struct {
	To, Subject, Text string
	// Attachment is a spreadsheet that goes with the text, called
	// AttachmentName; none when empty.
	Attachment     []byte
	AttachmentName string
}

// mailMessage is a letter as the bytes handed to a mail server: its
// headers and its text, in lines that end CR LF and are short enough for
// any server (RFC 5322). The subject and the text may hold any characters:
// the subject is written as RFC 2047 says and the text as quoted-printable
// (RFC 2045). A line break in a subject or an address would begin a header
// of the sender's choosing, so there is none in what is written.
func mailMessage(m mailSetup, l letter, now time.Time, id string) []byte {
	oneLine := func(s string) string {
		return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
			if r < ' ' || r == 0x7f {
				return ' '
			}
			return r
		}, s)), " ")
	}
	domain := "localhost"
	if at := strings.LastIndexByte(m.From, '@'); at >= 0 && at+1 < len(m.From) {
		domain = m.From[at+1:]
	}
	var b bytes.Buffer
	header := func(name, value string) { b.WriteString(name + ": " + value + "\r\n") }
	header("From", oneLine(m.From))
	header("To", oneLine(l.To))
	header("Subject", mime.QEncoding.Encode("utf-8", oneLine(l.Subject)))
	header("Date", now.Format(time.RFC1123Z))
	header("Message-ID", "<"+id+"@"+oneLine(domain)+">")
	header("MIME-Version", "1.0")
	// Nobody reads a reply, and no machine should send one (RFC 3834).
	header("Auto-Submitted", "auto-generated")
	text := func() {
		header("Content-Type", "text/plain; charset=utf-8")
		header("Content-Transfer-Encoding", "quoted-printable")
		b.WriteString("\r\n")
		body := quotedprintable.NewWriter(&b)
		body.Write([]byte(strings.ReplaceAll(strings.ReplaceAll(l.Text, "\r\n", "\n"), "\n", "\r\n")))
		body.Close()
		b.WriteString("\r\n")
	}
	if len(l.Attachment) == 0 {
		text()
		return b.Bytes()
	}
	// Two parts (RFC 2046, section 5.1.3). The boundary holds the message's
	// own random ID, so that nothing in a part can be taken for it.
	boundary := "pb-" + id
	header("Content-Type", `multipart/mixed; boundary="`+boundary+`"`)
	b.WriteString("\r\n--" + boundary + "\r\n")
	text()
	b.WriteString("--" + boundary + "\r\n")
	name := oneLine(strings.ReplaceAll(l.AttachmentName, `"`, ""))
	header("Content-Type", `text/csv; charset=utf-8; name="`+name+`"`)
	header("Content-Disposition", `attachment; filename="`+name+`"`)
	header("Content-Transfer-Encoding", "base64")
	b.WriteString("\r\n")
	// Base64 in lines of 76 characters (RFC 2045, section 6.8).
	coded := base64.StdEncoding.EncodeToString(l.Attachment)
	for len(coded) > 76 {
		b.WriteString(coded[:76] + "\r\n")
		coded = coded[76:]
	}
	b.WriteString(coded + "\r\n--" + boundary + "--\r\n")
	return b.Bytes()
}

// mailDial is how a connection to a mail server is made. A test puts its
// own in its place.
var mailDial = func(ctx context.Context, addr string) (net.Conn, error) {
	return (&net.Dialer{Timeout: 15 * time.Second}).DialContext(ctx, "tcp", addr)
}

// mailTLS is what a mail server's certificate is held to: valid for the
// server's name, from an authority this machine trusts. A test puts its
// own in its place.
var mailTLS = func(host string) *tls.Config {
	return &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
}

// sendMail hands one letter to the mail server, or says why it could not.
// It never sends a password, or anything else, over a connection that is
// not protected, unless the server is this same machine.
func sendMail(ctx context.Context, m mailSetup, l letter) error {
	to, err := checkEmail(l.To)
	if err != nil || to == "" {
		return fmt.Errorf("%q is not an address mail can be sent to", l.To)
	}
	l.To = to
	host := strings.Trim(m.Host, "[]")
	if m.Security == "none" && !isLoopbackHost(host) {
		return errors.New("nothing is sent with no protection to a mail server that is not this same machine")
	}
	ctx, cancel := context.WithTimeout(ctx, mailTimeout)
	defer cancel()
	addr := net.JoinHostPort(host, strconv.Itoa(m.Port))
	conn, err := mailDial(ctx, addr)
	if err != nil {
		return fmt.Errorf("the mail server %s could not be reached: %w", addr, err)
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		conn.SetDeadline(deadline)
	}
	if m.Security == "tls" {
		secure := tls.Client(conn, mailTLS(host))
		if err := secure.HandshakeContext(ctx); err != nil {
			return fmt.Errorf("the mail server %s did not prove who it is over TLS: %w", addr, err)
		}
		conn = secure
	}
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return fmt.Errorf("the mail server %s did not greet as a mail server does: %w", addr, err)
	}
	defer c.Close()
	if m.Security == "starttls" {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return fmt.Errorf("the mail server %s does not offer STARTTLS, and nothing is sent to it in the clear", addr)
		}
		if err := c.StartTLS(mailTLS(host)); err != nil {
			return fmt.Errorf("the mail server %s did not prove who it is over TLS: %w", addr, err)
		}
	}
	if m.User != "" {
		if err := c.Auth(smtp.PlainAuth("", m.User, m.Password, host)); err != nil {
			return fmt.Errorf("the mail server %s did not accept the name and password: %w", addr, err)
		}
	}
	if err := c.Mail(m.From); err != nil {
		return fmt.Errorf("the mail server %s did not accept mail from %s: %w", addr, m.From, err)
	}
	if err := c.Rcpt(l.To); err != nil {
		return fmt.Errorf("the mail server %s did not accept mail to %s: %w", addr, l.To, err)
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("the mail server %s did not take the message: %w", addr, err)
	}
	if _, err := w.Write(mailMessage(m, l, time.Now(), newSecret(16))); err != nil {
		return fmt.Errorf("the message could not be handed to the mail server %s: %w", addr, err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("the mail server %s did not take the message: %w", addr, err)
	}
	// The message is the server's now; how the goodbye goes changes nothing.
	c.Quit()
	return nil
}
