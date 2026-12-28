// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package logs

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/environ"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// Every line that is written out can also be sent on to a log server or a
// SIEM, as it is made. A line is a syslog message (RFC 5424) whose text is
// the line as it stands in the file, so what is known here is known there.
//
// It is set by whoever starts the program and not on a page: a record that
// the people it is about can switch off proves nothing about them.
//
// A program never waits for the server. While it is away the lines wait in
// memory; past serverKept of them the newer ones are not sent, and the
// server is told how many when it is back. They are in the files here all
// the same.

const (
	serverKept  = 10_000
	serverMost  = 8192 // bytes of a message, the size RFC 5425 asks a receiver to take
	serverWrite = 10 * time.Second
	serverRetry = time.Minute // the longest wait between two tries
)

// sender sends lines to one server.
type sender struct {
	scheme, at string // tls, tcp or udp, and the host with its port
	tls        *tls.Config
	host, part string
	retry      time.Duration // the first wait after a failure

	lines chan string
	mu    sync.Mutex
	lost  int  // lines that found no room
	left  int  // lines not sent yet
	away  bool // the server was told of as away
}

// sending is where lines go besides the files; logMu guards it.
var sending *sender

// ServerFlags adds the two options that name a log server. Call what it
// returns after the flags were parsed and the log was set up.
func ServerFlags() func() {
	address := flag.String("log-server", environ.Get("LOG_SERVER", ""), "a log server or SIEM that every line of the log is sent on to as syslog, as tls://logs.example:6514, tcp://logs.example:514 or udp://logs.example:514")
	ca := flag.String("log-server-ca", environ.Get("LOG_SERVER_CA", ""), "file of a certificate authority to trust for the log server, besides the system's")
	return func() {
		if *address == "" {
			return
		}
		if err := SendTo(*address, *ca); err != nil {
			Logf("fatal", "The program did not start: --log-server: "+err.Error())
			os.Exit(1)
		}
	}
}

// SendTo has every line from here on sent to a server as well.
func SendTo(address, caFile string) error {
	s, err := newSender(address, caFile)
	if err != nil {
		return err
	}
	logMu.Lock()
	s.part = logName
	sending = s
	logMu.Unlock()
	go s.run()
	Logf("info", "The log is sent on to a log server", "server", s.scheme+"://"+s.at)
	if ip := net.ParseIP(hostOf(s.at)); s.scheme != "tls" && !(ip != nil && ip.IsLoopback()) {
		Logf("warn", "The log travels to the log server unencrypted: use tls:// where the server takes it", "server", s.scheme+"://"+s.at)
	}
	return nil
}

func hostOf(at string) string { h, _, _ := net.SplitHostPort(at); return h }

func newSender(address, caFile string) (*sender, error) {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" || u.User != nil || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("give the server as tls://logs.example:6514")
	}
	ports := map[string]string{"tls": "6514", "tcp": "514", "udp": "514"}
	port, known := ports[u.Scheme]
	if !known {
		return nil, fmt.Errorf("%q is not one of tls, tcp and udp", u.Scheme)
	}
	if u.Port() != "" {
		port = u.Port()
	}
	s := &sender{scheme: u.Scheme, at: net.JoinHostPort(u.Hostname(), port), retry: time.Second, lines: make(chan string, serverKept)}
	if caFile != "" && s.scheme != "tls" {
		return nil, errors.New("a certificate authority is of use with tls:// alone")
	}
	if s.scheme == "tls" {
		s.tls = &tls.Config{ServerName: u.Hostname(), MinVersion: tls.VersionTLS12}
		if caFile != "" {
			pem, err := os.ReadFile(caFile)
			if err != nil {
				return nil, err
			}
			pool, err := x509.SystemCertPool()
			if err != nil || pool == nil {
				pool = x509.NewCertPool()
			}
			if !pool.AppendCertsFromPEM(pem) {
				return nil, errors.New(caFile + " holds no certificate")
			}
			s.tls.RootCAs = pool
		}
	}
	name, _ := os.Hostname()
	s.host = printable(name, 255)
	return s, nil
}

// printable is a value as the head of a message may hold it: visible ASCII,
// or a dash for nothing.
func printable(v string, most int) string {
	v = strings.Map(func(r rune) rune {
		if r > 32 && r < 127 {
			return r
		}
		return -1
	}, v)
	if v == "" {
		return "-"
	}
	return v[:min(len(v), most)]
}

// take puts a line in the queue, and never waits.
func (s *sender) take(line string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	select {
	case s.lines <- line:
		s.left++
	default:
		s.lost++
	}
}

// severities are the log's levels as syslog numbers them.
var severities = map[string]int{"debug": 7, "info": 6, "warn": 4, "error": 3, "fatal": 2}

// message is a line as a syslog message. What a person or a program did is
// of the facility for an audit (13), everything else of the one for services
// (3), so that a server can tell the record from the rest.
func (s *sender) message(line string) string {
	facility, kind := 3, "log"
	switch {
	case strings.Contains(line, ` msg="Request" `) || strings.Contains(line, " msg=Request "):
		kind = "request"
	case strings.Contains(line, " who="):
		facility, kind = 13, "activity"
	}
	at := "-"
	if rest, ok := strings.CutPrefix(line, `time="`); ok {
		if stamp, _, ok := strings.Cut(rest, `"`); ok {
			at = stamp
		}
	}
	head := fmt.Sprintf("<%d>1 %s %s %s %d %s - ", facility*8+severities[lineLevel(line)], at, s.host, printable("patchbreech-"+s.part, 48), os.Getpid(), kind)
	return head + text.ClipWords(line, serverMost-len(head)-8)
}

// framed is a message as it travels: over TLS behind its length (RFC 5425),
// over plain TCP ended by a new line, which every server takes, and over UDP
// by itself (RFC 5426).
func (s *sender) framed(message string) string {
	switch s.scheme {
	case "tls":
		return strconv.Itoa(len(message)) + " " + message
	case "tcp":
		return message + "\n"
	}
	return message
}

func (s *sender) dial() (net.Conn, error) {
	d := &net.Dialer{Timeout: serverWrite, KeepAlive: 30 * time.Second}
	if s.scheme == "udp" {
		return d.Dial("udp", s.at)
	}
	var conn net.Conn
	var err error
	if s.scheme == "tls" {
		conn, err = tls.DialWithDialer(d, "tcp", s.at, s.tls)
	} else {
		conn, err = d.Dial("tcp", s.at)
	}
	if err != nil {
		return nil, err
	}
	// A server says nothing, so an end of what can be read is a server that
	// went away: the connection is closed at once, and the next line opens
	// another one in place of going into this one.
	go func() {
		io.Copy(io.Discard, conn)
		conn.Close()
	}()
	return conn, nil
}

// run sends the lines in order, each until it was handed over.
func (s *sender) run() {
	var conn net.Conn
	for line := range s.lines {
		wait := s.retry
		for {
			err := error(nil)
			if conn == nil {
				conn, err = s.dial()
			}
			if err == nil {
				s.back()
				conn.SetWriteDeadline(time.Now().Add(serverWrite))
				if _, err = io.WriteString(conn, s.framed(s.message(line))); err == nil {
					break
				}
				conn.Close()
			}
			conn = nil
			s.gone(err)
			time.Sleep(wait)
			wait = min(2*wait, serverRetry)
		}
		s.mu.Lock()
		s.left--
		lost := 0
		if s.lost > 0 && len(s.lines) < serverKept/2 { // there is room to say so
			lost, s.lost = s.lost, 0
		}
		s.mu.Unlock()
		if lost > 0 {
			Logf("warn", "Lines were not sent on to the log server, because more were made than wait for it. They are in this program's own log", "lines_not_sent", lost)
		}
	}
}

// gone says once that the server cannot be reached.
func (s *sender) gone(err error) {
	s.mu.Lock()
	said := s.away
	s.away = true
	s.mu.Unlock()
	if !said {
		Logf("warn", "The log server cannot be reached. Lines wait for it, and are in this program's own log meanwhile", "server", s.scheme+"://"+s.at, "waits_for", serverKept, "error", err.Error())
	}
}

// back says once that it can again.
func (s *sender) back() {
	s.mu.Lock()
	was := s.away
	s.away = false
	s.mu.Unlock()
	if was {
		Logf("info", "The log server can be reached again", "server", s.scheme+"://"+s.at)
	}
}

// SentOn waits until every line was sent on, or for as long as it is given.
// A program calls it as the last thing it does.
func SentOn(most time.Duration) {
	logMu.Lock()
	s := sending
	logMu.Unlock()
	if s == nil {
		return
	}
	for end := time.Now().Add(most); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		s.mu.Lock()
		left := s.left
		s.mu.Unlock()
		if left == 0 {
			return
		}
	}
}
