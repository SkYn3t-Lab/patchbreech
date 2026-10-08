// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

// One connection to a PostgreSQL server: opening it from a postgres://
// address, signing in, running statements with their values kept apart from
// the SQL, and stopping a statement when its context ends.
//
// Written from the PostgreSQL 18 documentation alone:
//
//	54.2 Message Flow (start-up, simple and extended query, cancelling, TLS)
//	                         https://www.postgresql.org/docs/18/protocol-flow.html
//	32.1.1 Connection Strings and 32.1.2 Parameter Key Words (the address and its settings)
//	                         https://www.postgresql.org/docs/18/libpq-connect.html
//	32.19 SSL Support (what each sslmode promises)
//	                         https://www.postgresql.org/docs/18/libpq-ssl.html
//
// A connection is for one goroutine at a time. pgPool hands them out.

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var (
	// errPgConnLost is wrapped by every error that means the connection
	// itself failed, as when the server stops or the network drops. The
	// statement may or may not have run. The connection is closed; the next
	// one from the pool is new.
	errPgConnLost = errors.New("the connection to the database was lost")
	// errPgConnClosed answers any use of a connection that was closed.
	errPgConnClosed = errors.New("this connection to the database is closed")
	// errPgNoRows is what reading one row returns when there is none.
	errPgNoRows = errors.New("the query returned no row")
	// errPgCopy answers COPY to or from the client, which is not built.
	errPgCopy = errors.New("COPY between the database and this program is not supported: use INSERT and SELECT")
	// errPgAddress answers an address that cannot be read. The address is
	// never repeated in an error, because it may hold a password.
	errPgAddress = errors.New("the database address cannot be read. Its form is postgres://user:password@host:port/database?sslmode=verify-full, with any of the characters / : @ ? # % in the user or the password written as percent codes (%40 for @). The address is not shown here because it may hold a password")
)

// pgCancelGrace is how long a statement whose context has ended may take to
// stop on the server before the connection is given up, and the limit on
// anything else done for a caller that is no longer waiting.
var pgCancelGrace = 5 * time.Second

// pgConfig is where a database is and how to sign in to it.
type pgConfig struct {
	host           string
	port           string
	user           string
	password       string
	database       string
	sslMode        string // disable, require, verify-ca or verify-full
	sslRootCert    string // a file of certificate authorities; "" or "system" for the machine's own
	connectTimeout time.Duration
	appName        string
	// requireAuth is the address's require_auth: the ways of signing in the
	// server may ask for, separated by commas, of scram-sha-256 and none.
	// "" is scram-sha-256 when there is a password and either when there
	// is not.
	requireAuth string
	// channelBinding is the address's channel_binding: disable, prefer or
	// require. "" is prefer.
	channelBinding string
}

// allows says whether the server may sign this user in by method, which is
// "scram-sha-256" or "none". A server that asks for no password has not
// shown that it knows it, and anything can stand at an address and say
// "come in"; so when the address holds a password, only a sign-in that
// proves the server knows it will do, unless the address says otherwise.
func (cfg *pgConfig) allows(method string) bool {
	if cfg.requireAuth == "" {
		return method == "scram-sha-256" || cfg.password == ""
	}
	return pgContains(strings.Split(cfg.requireAuth, ","), method)
}

// pgParseAddress reads a postgres:// address (32.1.1.2, "Connection URIs").
//
//	postgres://user:password@host:5432/database?sslmode=verify-full&sslrootcert=/path/ca.pem
//
// sslmode is verify-full unless the address says otherwise: the connection
// is encrypted and the server has to show a certificate for the host named
// in the address. The other settings understood are connect_timeout (in
// seconds), application_name, and require_auth (32.1.2): the ways the
// server may sign the user in, scram-sha-256, none (it asks for nothing, as
// with the method trust in its pg_hba.conf) or both with a comma between.
// With a password in the address and no require_auth, only scram-sha-256
// will do. channel_binding (32.1.2) is prefer unless the address says
// otherwise: over TLS the password sign-in is bound to the server's
// certificate whenever the server offers that, which every PostgreSQL the
// project supports does. require refuses any sign-in that is not bound, and
// is what closes sslmode=require to a machine in the middle: with prefer,
// such a machine can still speak to the server without TLS, where the
// server takes this user that way, and tell the client that binding is not
// on offer. disable never binds. One host, reached over TCP.
func pgParseAddress(address string) (*pgConfig, error) {
	u, err := url.Parse(address)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Opaque != "" {
		return nil, errPgAddress
	}
	cfg := &pgConfig{
		host:           u.Hostname(),
		port:           u.Port(),
		user:           u.User.Username(),
		database:       strings.TrimPrefix(u.Path, "/"),
		sslMode:        "verify-full",
		connectTimeout: 10 * time.Second,
		appName:        "patchbreech",
	}
	cfg.password, _ = u.User.Password()
	if cfg.host == "" {
		return nil, errors.New("the database address names no host: its form is postgres://user:password@host:port/database")
	}
	if cfg.user == "" {
		return nil, errors.New("the database address names no user: its form is postgres://user:password@host:port/database")
	}
	if cfg.port == "" {
		cfg.port = "5432"
	}
	if cfg.database == "" {
		cfg.database = cfg.user // "The database to connect to. Defaults to the user name." (54.7)
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil, errPgAddress
	}
	for key, values := range query {
		v := values[len(values)-1]
		switch key {
		case "sslmode":
			switch v {
			case "disable", "require", "verify-ca", "verify-full":
				cfg.sslMode = v
			case "allow", "prefer":
				return nil, fmt.Errorf("the database address asks for sslmode=%s, which lets the server decide whether the connection is encrypted; this program wants that decided: use sslmode=verify-full, or sslmode=disable where the network between the two is trusted", v)
			default:
				return nil, errors.New("the sslmode in the database address is not one of disable, require, verify-ca and verify-full")
			}
		case "sslrootcert":
			cfg.sslRootCert = v
		case "connect_timeout":
			seconds, err := strconv.Atoi(v)
			if err != nil || seconds < 1 {
				return nil, errors.New("the connect_timeout in the database address is not a number of seconds of 1 or more")
			}
			cfg.connectTimeout = time.Duration(seconds) * time.Second
		case "application_name":
			cfg.appName = v
		case "channel_binding":
			if v != "disable" && v != "prefer" && v != "require" {
				return nil, errors.New("the channel_binding in the database address is not one of disable, prefer and require")
			}
			cfg.channelBinding = v
		case "require_auth":
			for _, method := range strings.Split(v, ",") {
				if method != "scram-sha-256" && method != "none" {
					return nil, errors.New("the require_auth in the database address is not scram-sha-256, none, or the two with a comma between")
				}
			}
			cfg.requireAuth = v
		default:
			return nil, fmt.Errorf("the database address carries the setting %q, which this program does not know: it knows sslmode, sslrootcert, connect_timeout, application_name, require_auth and channel_binding", key)
		}
	}
	if cfg.channelBinding == "require" && cfg.sslMode == "disable" {
		return nil, errors.New("the database address asks for channel_binding=require with sslmode=disable: a sign-in is bound to an encrypted connection, so use sslmode=require or stronger")
	}
	if cfg.sslRootCert != "" && (cfg.sslMode == "disable" || cfg.sslMode == "require") {
		return nil, fmt.Errorf("the database address gives an sslrootcert, but sslmode=%s does not check the server's certificate: use sslmode=verify-full", cfg.sslMode)
	}
	return cfg, nil
}

// String is the address without the password, for messages and logs.
func (cfg *pgConfig) String() string {
	u := url.URL{Scheme: "postgres", User: url.User(cfg.user), Host: net.JoinHostPort(cfg.host, cfg.port), Path: "/" + cfg.database}
	return u.String() + "?sslmode=" + cfg.sslMode
}

// GoString keeps the password out of a %#v as well.
func (cfg *pgConfig) GoString() string { return cfg.String() }

// tlsConfig is what each sslmode means (32.19.3, "Protection Provided in
// Different Modes"): require encrypts and checks nothing; verify-ca also
// checks that an authority it trusts signed the server's certificate;
// verify-full also checks that the certificate is for this host.
func (cfg *pgConfig) tlsConfig() (*tls.Config, error) {
	if cfg.sslMode == "disable" {
		return nil, nil
	}
	conf := &tls.Config{ServerName: cfg.host, MinVersion: tls.VersionTLS12}
	if cfg.sslMode == "require" {
		conf.InsecureSkipVerify = true
		return conf, nil
	}
	var roots *x509.CertPool // nil is the machine's own authorities
	if cfg.sslRootCert != "" && cfg.sslRootCert != "system" {
		pem, err := os.ReadFile(cfg.sslRootCert)
		if err != nil {
			return nil, fmt.Errorf("reading the certificate authorities named by sslrootcert: %w", err)
		}
		roots = x509.NewCertPool()
		if !roots.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("the file %s, named by sslrootcert, holds no certificate in PEM form", cfg.sslRootCert)
		}
	}
	if cfg.sslMode == "verify-full" {
		conf.RootCAs = roots
		return conf, nil
	}
	// verify-ca: the chain, and not the name. Go checks both or neither, so
	// its own check is turned off and the chain is checked here.
	conf.InsecureSkipVerify = true
	conf.VerifyConnection = func(state tls.ConnectionState) error {
		if len(state.PeerCertificates) == 0 {
			return errors.New("the server showed no certificate")
		}
		opts := x509.VerifyOptions{Roots: roots, Intermediates: x509.NewCertPool()}
		for _, c := range state.PeerCertificates[1:] {
			opts.Intermediates.AddCert(c)
		}
		_, err := state.PeerCertificates[0].Verify(opts)
		return err
	}
	return conf, nil
}

// pgSessionSettings are sent when a connection opens and hold for its life
// ("Such settings will be applied during backend start ... and will act as
// session defaults", 54.7). They fix the text form of everything pgtypes.go
// reads, whatever the server or the user's role is set to.
func (cfg *pgConfig) pgSessionSettings() [][2]string {
	return [][2]string{
		{"user", cfg.user},
		{"database", cfg.database},
		{"application_name", cfg.appName},
		{"client_encoding", "UTF8"},
		{"DateStyle", "ISO, YMD"},
		{"TimeZone", "UTC"},
		{"bytea_output", "hex"},
	}
}

// pgConn is one open connection.
type pgConn struct {
	cfg     *pgConfig
	tlsConf *tls.Config
	conn    net.Conn
	r       *bufio.Reader

	mu       sync.Mutex // held for the length of each statement
	closed   bool
	lost     bool  // closed because the connection failed, not because it was let go
	status   byte  // from the last ReadyForQuery: 'I' idle, 'T' in a transaction, 'E' in a failed one
	pid      int32 // with key, what a cancel request has to name
	key      []byte
	settings map[string]string // what the server reported, such as server_version
	lastUsed time.Time
}

// pgConnect opens a connection and signs in. It gives up when ctx ends or
// after the address's connect_timeout, whichever is first.
func pgConnect(ctx context.Context, cfg *pgConfig) (*pgConn, error) {
	c, err := pgConnectOnce(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connecting to %s: %w", cfg, err)
	}
	return c, nil
}

func pgConnectOnce(parent context.Context, cfg *pgConfig) (*pgConn, error) {
	tlsConf, err := cfg.tlsConfig()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(parent, cfg.connectTimeout)
	defer cancel()
	raw, err := pgDial(ctx, cfg)
	if err != nil {
		return nil, pgConnectError(parent, ctx, cfg, err)
	}
	// The end of ctx interrupts whatever the sign-in is waiting for.
	stop := context.AfterFunc(ctx, func() { raw.SetDeadline(time.Unix(1, 0)) })
	c := &pgConn{cfg: cfg, tlsConf: tlsConf, settings: map[string]string{}}
	c.conn, err = pgNegotiateTLS(raw, cfg, tlsConf)
	if err == nil {
		c.r = bufio.NewReader(c.conn)
		err = c.startup(ctx)
	}
	if !stop() && err == nil {
		err = ctx.Err()
	}
	if err != nil {
		raw.Close()
		var network *net.OpError
		if ctx.Err() == nil && (errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.As(err, &network)) {
			err = fmt.Errorf("the server took the connection and dropped it before the sign-in was done, as one that is starting or stopping does: %w", err)
		}
		return nil, pgConnectError(parent, ctx, cfg, err)
	}
	c.lastUsed = time.Now()
	return c, nil
}

func pgDial(ctx context.Context, cfg *pgConfig) (net.Conn, error) {
	d := net.Dialer{KeepAlive: 30 * time.Second}
	return d.DialContext(ctx, "tcp", net.JoinHostPort(cfg.host, cfg.port))
}

// pgConnectError says which clock ran out when one did.
func pgConnectError(parent, ctx context.Context, cfg *pgConfig, err error) error {
	if parent.Err() != nil {
		return parent.Err()
	}
	if ctx.Err() != nil {
		return fmt.Errorf("the server did not finish answering within %s (the connect_timeout): %w", cfg.connectTimeout, context.DeadlineExceeded)
	}
	return err
}

// pgNegotiateTLS asks for TLS before anything else is sent (54.2.10). "The
// server then responds with a single byte containing S or N". That byte is
// read alone, straight from the socket: "Frontends should be coded either to
// read exactly one byte from the socket before turning the socket over to
// their SSL library, or to treat it as a protocol violation if they find
// they have read additional bytes."
func pgNegotiateTLS(raw net.Conn, cfg *pgConfig, conf *tls.Config) (net.Conn, error) {
	if conf == nil {
		return raw, nil
	}
	if _, err := raw.Write(pgSSLRequest()); err != nil {
		return nil, err
	}
	var answer [1]byte
	if _, err := io.ReadFull(raw, answer[:]); err != nil {
		return nil, err
	}
	switch answer[0] {
	case 'S':
	case 'N':
		return nil, fmt.Errorf("the server does not offer an encrypted connection, and sslmode=%s needs one: turn ssl on in the server's postgresql.conf, or put sslmode=disable in the address where the network between the two is trusted", cfg.sslMode)
	default:
		// An ErrorResponse here is not shown: "The frontend should not
		// display this error message to the user/application, since the
		// server has not been authenticated".
		return nil, errors.New("the server answered the request for an encrypted connection with something other than yes or no: it is not a PostgreSQL server, or something stands between")
	}
	secure := tls.Client(raw, conf)
	if err := secure.Handshake(); err != nil {
		var unknown x509.UnknownAuthorityError
		var badName x509.HostnameError
		var invalid x509.CertificateInvalidError
		switch {
		case errors.As(err, &unknown):
			return nil, fmt.Errorf("the server's certificate is signed by an authority this machine does not trust (%v): name the authority's certificate file with sslrootcert= in the address", err)
		case errors.As(err, &badName):
			return nil, fmt.Errorf("the server's certificate is not for the host in the address (%v): use the name the certificate was made for, or sslmode=verify-ca to check the authority alone", err)
		case errors.As(err, &invalid):
			return nil, fmt.Errorf("the server's certificate is not acceptable: %v", err)
		}
		return nil, fmt.Errorf("setting up the encrypted connection: %w", err)
	}
	return secure, nil
}

// startup sends the startup message and signs in (54.2.1).
func (c *pgConn) startup(ctx context.Context) error {
	msg, err := pgStartupMessage(c.cfg.pgSessionSettings())
	if err != nil {
		return errors.New("the user, the database or the application name in the address contains a zero byte")
	}
	if _, err := c.conn.Write(msg); err != nil {
		return err
	}
	var scram *pgScram
	proven := false // the server showed it knows the password
	bound := false  // and the sign-in is bound to the TLS channel
	for signedIn := false; !signedIn; {
		kind, body, err := pgReadMessage(c.r)
		if err != nil {
			return err
		}
		switch kind {
		case 'E':
			return c.signInError(pgParseError(body))
		case 'N':
		case 'v':
			return fmt.Errorf("%w: it does not speak version 3.0 of the protocol", errPgProtocol)
		case 'R':
			in := pgIn{b: body}
			switch method := in.int32(); method {
			case 0: // AuthenticationOk
				if scram != nil && !proven {
					return errors.New("the server accepted the sign-in without proving that it knows the password: it may not be the server it claims to be")
				}
				if c.cfg.channelBinding == "require" && !bound {
					return errors.New("the server let this user in without a password sign-in, and channel_binding=require in the address needs one bound to the encrypted connection: it may not be the server it claims to be")
				}
				if scram == nil && !c.cfg.allows("none") {
					if c.cfg.requireAuth != "" {
						return errors.New("the server let this user in without asking for a password, and the require_auth in the address does not allow that: add none to it if this server is meant to (the method trust in its pg_hba.conf)")
					}
					return errors.New("the server let this user in without asking for the password in the address, so it has not shown that it knows it and may not be the server it claims to be. If this server is meant to take this user without a password (the method trust in its pg_hba.conf), take the password out of the address or add require_auth=none to it")
				}
				signedIn = true
			case 10: // AuthenticationSASL: "a list of SASL authentication mechanisms"
				var offered []string
				for {
					name := in.str()
					if name == "" || in.bad {
						break
					}
					offered = append(offered, name)
				}
				if !c.cfg.allows("scram-sha-256") {
					return fmt.Errorf("the server asks for a password sign-in, and the address says require_auth=%s: add scram-sha-256 to it", c.cfg.requireAuth)
				}
				mechanism, header, binding, err := c.scramBinding(offered)
				if err != nil {
					return err
				}
				if c.cfg.password == "" {
					return errors.New("the server asks for a password and the address holds none: its form is postgres://user:password@host:port/database")
				}
				// "the server will ignore the user name that the client
				// sends in the client-first-message" (54.3.1).
				if scram, err = newPgScram("", c.cfg.password, ""); err != nil {
					return err
				}
				scram.bind(header, binding)
				bound = mechanism == pgScramPlusMechanism
				if _, err := c.conn.Write(pgSASLInitialResponse(mechanism, scram.first())); err != nil {
					return err
				}
			case 11: // AuthenticationSASLContinue
				if scram == nil {
					return fmt.Errorf("%w: a sign-in challenge before any sign-in began", errPgProtocol)
				}
				final, err := scram.final(ctx, in.b)
				if err != nil {
					return err
				}
				if _, err := c.conn.Write(pgSASLResponse(final)); err != nil {
					return err
				}
			case 12: // AuthenticationSASLFinal
				if scram == nil {
					return fmt.Errorf("%w: the end of a sign-in before any began", errPgProtocol)
				}
				if err := scram.verify(in.b); err != nil {
					return err
				}
				proven = true
			case 3:
				return errors.New(`the server asks for the password in clear text (the method "password" in its pg_hba.conf), which this program never sends: change the method on that line to scram-sha-256 and reload the server`)
			case 5:
				return errors.New(`the server asks for an MD5 sign-in, which it does for a user whose password it stores as MD5; this program signs in with SCRAM-SHA-256 only: on the server, set password_encryption to scram-sha-256, set this user's password again, and use the method scram-sha-256 in pg_hba.conf`)
			case 2:
				return errors.New(`the server asks for a Kerberos 5 sign-in, which this program does not have: give this user the method scram-sha-256 in the server's pg_hba.conf`)
			case 7, 8:
				return errors.New(`the server asks for a GSSAPI sign-in (the method "gss" in its pg_hba.conf), which this program does not have: give this user the method scram-sha-256`)
			case 9:
				return errors.New(`the server asks for an SSPI sign-in (the method "sspi" in its pg_hba.conf), which this program does not have: give this user the method scram-sha-256`)
			default:
				return fmt.Errorf("the server asks for a sign-in method this program does not know (number %d in the protocol): give this user the method scram-sha-256 in the server's pg_hba.conf", method)
			}
		default:
			return fmt.Errorf("%w: a message of type %q during sign-in", errPgProtocol, kind)
		}
	}
	// "the backend will send some ParameterStatus messages, BackendKeyData,
	// and finally ReadyForQuery."
	for {
		kind, body, err := pgReadMessage(c.r)
		if err != nil {
			return err
		}
		switch kind {
		case 'E':
			return c.signInError(pgParseError(body))
		case 'N':
		case 'S':
			c.noteSetting(body)
		case 'K':
			in := pgIn{b: body}
			c.pid = in.int32()
			c.key = in.b
		case 'Z':
			if len(body) != 1 {
				return fmt.Errorf("%w: a ready message of %d bytes", errPgProtocol, len(body))
			}
			c.status = body[0]
			return nil
		default:
			return fmt.Errorf("%w: a message of type %q after sign-in", errPgProtocol, kind)
		}
	}
}

// scramBinding chooses between the password sign-in bound to the TLS
// channel and the one that is not, from what the server offers (54.3.1:
// "for better security it should choose the channel-binding variant if it
// can support it") and what the address's channel_binding says.
//
// Over TLS, when the server does not offer the bound one, the header says
// so ("y"): a real server that does offer it then knows something between
// the two took it off the list, and refuses (RFC 5802, section 6).
func (c *pgConn) scramBinding(offered []string) (mechanism, header string, binding []byte, err error) {
	mode := c.cfg.channelBinding
	plain := pgContains(offered, pgScramMechanism)
	why := "the connection is not encrypted"
	if secure, ok := c.conn.(*tls.Conn); ok && mode != "disable" {
		why = "the server does not offer it"
		certs := secure.ConnectionState().PeerCertificates
		hash, defined := []byte(nil), false
		if len(certs) > 0 {
			hash, defined = pgEndPointHash(certs[0])
		}
		switch {
		case !defined:
			why = "the server's certificate is signed in a way that has no channel binding defined for it (RFC 5929)"
		case pgContains(offered, pgScramPlusMechanism):
			return pgScramPlusMechanism, pgScramEndPoint, hash, nil
		case plain && mode != "require":
			return pgScramMechanism, pgScramBindingUnasked, nil, nil
		}
	}
	if mode == "require" {
		return "", "", nil, fmt.Errorf("channel_binding=require in the address needs a password sign-in bound to the encrypted connection, and %s: something may stand between this program and the server", why)
	}
	if !plain {
		return "", "", nil, fmt.Errorf("the server offers the sign-in methods %s and this program has only %s: give this user the method scram-sha-256 in the server's pg_hba.conf", strings.Join(offered, ", "), pgScramMechanism)
	}
	return pgScramMechanism, pgScramNoBinding, nil, nil
}

// signInError adds what the server cannot know to its refusal.
func (c *pgConn) signInError(e *pgError) error {
	if e.Code == "28P01" && !pgIsASCII(c.cfg.password) { // invalid_password
		return fmt.Errorf("%w. The password has characters outside ASCII: this program sends them as they are, without the Unicode preparation the server applied when it stored the password, so set a password of ASCII characters if this one is right", e)
	}
	return e
}

func pgIsASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func pgContains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func (c *pgConn) noteSetting(body []byte) {
	in := pgIn{b: body}
	name := in.str()
	c.settings[name] = in.str()
}

// serverVersion is the server's version as it reports it, such as "18.6".
func (c *pgConn) serverVersion() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.settings["server_version"]
}

// fail closes the connection after something went wrong on it. mu is held.
func (c *pgConn) fail(lost bool) {
	if c.closed {
		return
	}
	c.closed = true
	c.lost = lost
	c.conn.Close()
}

// close ends the connection: "the frontend sends a Terminate message and
// immediately closes the connection" (54.2.9).
func (c *pgConn) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	c.conn.SetDeadline(time.Now().Add(time.Second))
	c.conn.Write(pgTerminate())
	c.fail(false)
}

func (c *pgConn) isClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

// txStatus is 'I' outside a transaction, 'T' inside one and 'E' inside one
// that has failed.
func (c *pgConn) txStatus() byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.status
}

// cycle sends out and reads the answer through to ReadyForQuery, which the
// server sends once for every Sync or Query, "whether processing terminates
// successfully or with an error" (54.2.2). handle sees each message that
// is part of the answer. What the server may send at any time (54.2.7) is
// dealt with here. mu is held.
func (c *pgConn) cycle(out []byte, handle func(kind byte, body []byte) error) (serverErr *pgError, handleErr, connErr error) {
	if _, err := c.conn.Write(out); err != nil {
		return nil, nil, err
	}
	for {
		kind, body, err := pgReadMessage(c.r)
		if err != nil {
			return serverErr, handleErr, err
		}
		switch kind {
		case 'E':
			if serverErr == nil {
				serverErr = pgParseError(body)
			}
		case 'N', 'A': // a notice, and a notification nobody here listens for
		case 'S':
			c.noteSetting(body)
		case 'Z':
			if len(body) != 1 {
				return serverErr, handleErr, fmt.Errorf("%w: a ready message of %d bytes", errPgProtocol, len(body))
			}
			c.status = body[0]
			return serverErr, handleErr, nil
		default:
			err := handle(kind, body)
			if errors.Is(err, errPgProtocol) || errors.Is(err, errPgConnLost) {
				return serverErr, handleErr, err
			}
			if err != nil && handleErr == nil {
				handleErr = err
			}
		}
	}
}

// roundTrip runs one cycle for a caller, and stops it when ctx ends.
//
// A statement is stopped the way 54.2.8 gives: "the frontend opens a new
// connection to the server and sends a CancelRequest message", and then
// "must continue to wait for the backend to respond to the query". When the
// server answers that it stopped the statement, the connection is as good
// as before and the caller gets ctx's error. When the statement finished
// anyway, the caller gets its result, and the connection is closed, because
// the request to cancel may not have arrived yet and must not stop whatever
// would be sent on this connection next. When nothing comes back within
// pgCancelGrace the connection is closed.
func (c *pgConn) roundTrip(ctx context.Context, out []byte, handle func(kind byte, body []byte) error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if c.closed {
		return errPgConnClosed
	}
	var fired atomic.Bool
	stop := func() {}
	if ctx.Done() != nil {
		finished, exited := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(exited)
			select {
			case <-ctx.Done():
				fired.Store(true)
				c.conn.SetDeadline(time.Now().Add(pgCancelGrace))
				c.sendCancel()
			case <-finished:
			}
		}()
		stop = func() { close(finished); <-exited }
	}
	serverErr, handleErr, connErr := c.cycle(out, handle)
	stop()
	c.lastUsed = time.Now()

	if connErr != nil {
		c.fail(true)
		switch {
		case fired.Load():
			return fmt.Errorf("%w (the server did not confirm within %s that it stopped the statement, so the connection was closed)", ctx.Err(), pgCancelGrace)
		case serverErr != nil: // the server said why before it hung up
			return fmt.Errorf("%w: %w", errPgConnLost, serverErr)
		case errors.Is(connErr, errPgProtocol) || errors.Is(connErr, errPgConnLost):
			return connErr
		}
		return fmt.Errorf("%w: %v", errPgConnLost, connErr)
	}
	if fired.Load() {
		// 57014 is query_canceled: the request arrived and was used up.
		if serverErr != nil && serverErr.Code == "57014" && handleErr == nil {
			c.conn.SetDeadline(time.Time{})
			return fmt.Errorf("%w: %w", ctx.Err(), serverErr)
		}
		c.fail(false)
	}
	if handleErr != nil {
		return handleErr
	}
	if serverErr != nil {
		return serverErr
	}
	return nil
}

// sendCancel asks the server to stop what this connection is doing. "For
// security reasons, no direct reply is made", so it waits only for the
// server to close the connection the request went on, which it does once it
// has dealt with it.
func (c *pgConn) sendCancel() {
	if len(c.key) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), pgCancelGrace)
	defer cancel()
	raw, err := pgDial(ctx, c.cfg)
	if err != nil {
		return
	}
	defer raw.Close()
	raw.SetDeadline(time.Now().Add(pgCancelGrace))
	// "An initial SSLRequest can also be used in a connection that is being
	// opened to send a CancelRequest message" (54.2.10).
	conn, err := pgNegotiateTLS(raw, c.cfg, c.tlsConf)
	if err != nil {
		return
	}
	if _, err := conn.Write(pgCancelRequest(c.pid, c.key)); err != nil {
		return
	}
	io.Copy(io.Discard, conn)
}

// ping proves the connection still reaches a server that is ready, by a
// Sync, which the server answers with ReadyForQuery and nothing else. It
// waits for the answer no longer than timeout and no longer than ctx.
func (c *pgConn) ping(ctx context.Context, timeout time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return errPgConnClosed
	}
	var o pgOut
	o.pgSync()
	c.conn.SetDeadline(time.Now().Add(timeout))
	stop := context.AfterFunc(ctx, func() { c.conn.SetDeadline(time.Unix(1, 0)) })
	serverErr, _, connErr := c.cycle(o.b, func(kind byte, _ []byte) error {
		return fmt.Errorf("%w: a message of type %q in answer to a check", errPgProtocol, kind)
	})
	// When ctx ended, its deadline may be set on the connection at any
	// moment from now, so the connection is not kept.
	if !stop() || connErr != nil || serverErr != nil || c.status != 'I' {
		c.fail(true)
		return errPgConnLost
	}
	c.conn.SetDeadline(time.Time{})
	return nil
}

// pgResult is what a statement that returns no rows reports.
type pgResult struct {
	Tag  string // the command tag, such as "INSERT 0 3" or "CREATE TABLE"
	Rows int64  // rows inserted, updated, deleted or selected; 0 for commands that count none
}

// pgRows is the whole result of a query, already read from the server, so
// the connection is free again by the time the caller has it.
type pgRows struct {
	Columns []pgColumn
	pgResult
	data [][][]byte
	at   int
}

// next moves to the next row and says whether there is one.
func (r *pgRows) next() bool {
	if r.at >= len(r.data) {
		return false
	}
	r.at++
	return true
}

// count is the number of rows in the result.
func (r *pgRows) count() int { return len(r.data) }

// scan reads the current row, one destination for each column. What a
// destination may be is listed at pgScanValue.
func (r *pgRows) scan(dest ...any) error {
	if r.at == 0 || r.at > len(r.data) {
		return errors.New("no row to read: call next first, and only while it returns true")
	}
	if len(dest) != len(r.Columns) {
		return fmt.Errorf("the result has %d columns and %d places were given to read them into", len(r.Columns), len(dest))
	}
	for i, value := range r.data[r.at-1] {
		if err := pgScanValue(r.Columns[i], value, dest[i]); err != nil {
			return err
		}
	}
	return nil
}

// pgRow is the first row of a result, or the reason there is none.
type pgRow struct {
	rows *pgRows
	err  error
}

// scan reads the row. It returns errPgNoRows when the query found none.
func (r *pgRow) scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	if !r.rows.next() {
		return errPgNoRows
	}
	return r.rows.scan(dest...)
}

// pgQuerier is what a connection, a transaction and a pool all do, so code
// that reads and writes can be given any of the three.
type pgQuerier interface {
	exec(ctx context.Context, sql string, args ...any) (pgResult, error)
	query(ctx context.Context, sql string, args ...any) (*pgRows, error)
	queryRow(ctx context.Context, sql string, args ...any) *pgRow
}

// query runs one statement. Its values go as args and are named $1, $2, ...
// in the SQL; they are never made part of the SQL text, so nothing in a
// value can be read as SQL (54.2.3: "supplying data values as separate
// parameters instead of having to insert them directly into a query
// string").
func (c *pgConn) query(ctx context.Context, sql string, args ...any) (*pgRows, error) {
	params, err := pgEncodeParams(args)
	if err != nil {
		return nil, err
	}
	out, err := pgExtendedQuery(sql, params)
	if err != nil {
		return nil, err
	}
	rows := &pgRows{}
	err = c.roundTrip(ctx, out, func(kind byte, body []byte) error {
		switch kind {
		case '1', '2', 'n', '3', 's', 't', 'I':
			// ParseComplete, BindComplete, NoData, CloseComplete,
			// PortalSuspended, ParameterDescription, EmptyQueryResponse
		case 'T':
			cols, err := pgParseRowDescription(body)
			rows.Columns = cols
			return err
		case 'D':
			row, err := pgParseDataRow(body, len(rows.Columns))
			if err != nil {
				return err
			}
			rows.data = append(rows.data, row)
		case 'C':
			rows.Tag, rows.Rows = pgCommandTag(body)
		default:
			return c.refuseCopy(kind, true)
		}
		return nil
	})
	if err != nil {
		var pe *pgError
		if errors.As(err, &pe) {
			pe.guarded = true
		}
		return nil, err
	}
	return rows, nil
}

// exec runs one statement and returns what it reports, without its rows.
func (c *pgConn) exec(ctx context.Context, sql string, args ...any) (pgResult, error) {
	rows, err := c.query(ctx, sql, args...)
	if err != nil {
		return pgResult{}, err
	}
	return rows.pgResult, nil
}

// queryRow runs one statement for its first row.
func (c *pgConn) queryRow(ctx context.Context, sql string, args ...any) *pgRow {
	rows, err := c.query(ctx, sql, args...)
	return &pgRow{rows: rows, err: err}
}

// refuseCopy deals with the messages of COPY (54.2.6), the one thing a
// statement can start that needs the client to play along. A COPY from the
// client is refused with CopyFail; the data of a COPY to the client is let
// go by. Either way the statement ends, the caller is told COPY is not
// here, and the connection stays in step.
func (c *pgConn) refuseCopy(kind byte, extended bool) error {
	switch kind {
	case 'G': // CopyInResponse
		if _, err := c.conn.Write(pgCopyFail("COPY FROM STDIN is not supported by this client", extended)); err != nil {
			return fmt.Errorf("%w: %v", errPgConnLost, err)
		}
		return errPgCopy
	case 'H': // CopyOutResponse
		return errPgCopy
	case 'd', 'c': // CopyData, CopyDone
		return nil
	}
	return fmt.Errorf("%w: a message of type %q in answer to a statement", errPgProtocol, kind)
}

// execScript runs a file of statements, such as a migration: several
// statements separated by semicolons, with no values. name is only for the
// error message.
//
// The server runs them as one transaction: "those statements are executed
// as a single transaction, unless explicit transaction control commands are
// included" (54.2.2.1), so a file that fails part-way leaves nothing behind.
// A file that brings its own BEGIN has to bring its COMMIT too: one that
// ends inside a transaction is rolled back and reported.
func (c *pgConn) execScript(ctx context.Context, name, sql string) error {
	if status := c.txStatus(); status != 'I' {
		return fmt.Errorf("%s was not run: this connection is in the middle of a transaction", name)
	}
	out, err := pgSimpleQuery(sql)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	err = c.roundTrip(ctx, out, func(kind byte, body []byte) error {
		switch kind {
		case 'T', 'D', 'C', 'I':
			return nil
		}
		return c.refuseCopy(kind, false)
	})
	open := c.txStatus() != 'I'
	if open {
		c.rollback()
	}
	var pe *pgError
	if errors.As(err, &pe) && pe.Position > 0 {
		pe.Line = pgLineOf(sql, pe.Position)
	}
	switch {
	case err != nil:
		return fmt.Errorf("%s: %w", name, err)
	case open:
		return fmt.Errorf("%s begins a transaction and does not commit it, so everything it did was rolled back: add COMMIT at its end, or take BEGIN out", name)
	}
	return nil
}

// pgLineOf is the line a position falls on. "The first character has index
// 1, and positions are measured in characters not bytes" (54.8).
func pgLineOf(sql string, position int) int {
	line, at := 1, 1
	for _, r := range sql {
		if at >= position {
			break
		}
		if r == '\n' {
			line++
		}
		at++
	}
	return line
}

// errPgTxAborted is returned when a transaction could not be committed
// because a statement in it had failed.
var errPgTxAborted = errors.New("the transaction was rolled back, because a statement in it had failed")

// pgTx is a transaction in progress. It is valid inside the function it
// was given to and not after.
type pgTx struct {
	c    *pgConn
	done bool
}

func (t *pgTx) query(ctx context.Context, sql string, args ...any) (*pgRows, error) {
	if t.done {
		return nil, errors.New("this transaction has ended")
	}
	return t.c.query(ctx, sql, args...)
}

func (t *pgTx) exec(ctx context.Context, sql string, args ...any) (pgResult, error) {
	rows, err := t.query(ctx, sql, args...)
	if err != nil {
		return pgResult{}, err
	}
	return rows.pgResult, nil
}

func (t *pgTx) queryRow(ctx context.Context, sql string, args ...any) *pgRow {
	rows, err := t.query(ctx, sql, args...)
	return &pgRow{rows: rows, err: err}
}

// tx runs fn inside a transaction: committed when fn returns nil, rolled
// back when it returns an error or panics. It is also rolled back, and
// errPgTxAborted returned, when a statement failed and fn returned nil all
// the same: a transaction with a failed statement in it cannot be committed.
//
// When ctx ends while the COMMIT itself is on its way, the error does not
// say whether the transaction was committed. Nothing can: the answer was
// not waited for.
func (c *pgConn) tx(ctx context.Context, fn func(tx *pgTx) error) error {
	if c.txStatus() != 'I' {
		return errors.New("a transaction was asked for on a connection that is already in one")
	}
	if _, err := c.exec(ctx, "BEGIN"); err != nil {
		return err
	}
	t := &pgTx{c: c}
	committed := false
	defer func() {
		t.done = true
		if !committed {
			c.rollback()
		}
	}()
	if err := fn(t); err != nil {
		return err
	}
	res, err := c.exec(ctx, "COMMIT")
	if err != nil {
		// The server refusing the COMMIT is an answer: nothing was
		// committed. Anything else is the answer not arriving, and that
		// includes the server ending the connection, which it can do
		// after the commit and before it says so.
		if refused := (*pgError)(nil); errors.As(err, &refused) && refused.Severity == "ERROR" {
			return fmt.Errorf("committing the transaction: %w", err)
		}
		return &pgInDoubt{err}
	}
	committed = true
	// "COMMIT" answered with the tag ROLLBACK is the server saying the
	// transaction had already failed.
	if res.Tag != "COMMIT" {
		return errPgTxAborted
	}
	return nil
}

// pgInDoubt is the error of a COMMIT whose answer never came: the
// connection ended, or the caller stopped waiting. Nothing can say whether
// the transaction was committed, and whoever is told of the failure has to
// be told that too.
type pgInDoubt struct{ err error }

func (e *pgInDoubt) Error() string { return "committing the transaction: " + e.err.Error() }
func (e *pgInDoubt) Unwrap() error { return e.err }

// rollback leaves the connection outside any transaction, or closed. It
// does not use the caller's context, which may be the reason for the
// rollback.
func (c *pgConn) rollback() {
	if c.isClosed() || c.txStatus() == 'I' {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), pgCancelGrace)
	defer cancel()
	if _, err := c.exec(ctx, "ROLLBACK"); err != nil || c.txStatus() != 'I' {
		c.mu.Lock()
		c.fail(false)
		c.mu.Unlock()
	}
}
