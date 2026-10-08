package main

// Tests written by a second reader of the PostgreSQL client, each one for
// something the client did wrong or might have: a pretend server does what
// a real one will not do on demand.

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	mrand "math/rand"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A length is four bytes anyone can send. The memory for a message is taken
// as its bytes arrive, not all at once on the word of its first five.
func TestPgReviewLengthClaim(t *testing.T) {
	claim := []byte{'D', 0x20, 0, 0, 4, 1, 2, 3} // 512 MB claimed, three bytes sent
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, _, err := pgReadMessage(bufio.NewReader(bytes.NewReader(claim)))
	runtime.ReadMemStats(&after)
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("a message cut short: %v", err)
	}
	if took := after.TotalAlloc - before.TotalAlloc; took > 8<<20 {
		t.Errorf("%d MB were taken for a message of which three bytes arrived", took>>20)
	}

	// A large message that does arrive is read whole and unchanged.
	body := make([]byte, 5<<20+7)
	mrand.New(mrand.NewSource(1)).Read(body)
	msg := append(binary.BigEndian.AppendUint32([]byte{'D'}, uint32(len(body)+4)), body...)
	kind, got, err := pgReadMessage(bufio.NewReader(bytes.NewReader(msg)))
	if err != nil || kind != 'D' || !bytes.Equal(got, body) {
		t.Errorf("a message of %d bytes came back as %d bytes of type %q: %v", len(body), len(got), kind, err)
	}
}

// The server's own words about a statement that had values can repeat the
// values: the key that was a duplicate, the whole row that broke a rule, the
// text that was not a number. An error's text goes to logs, so they stay
// out of it, and stay in the error's fields for code that asks for them.
func TestPgReviewErrorTextKeepsValuesOut(t *testing.T) {
	const secret = "s3cr3t-session-token"
	answers := map[string]string{
		"duplicate":    "SERROR\x00VERROR\x00C23505\x00Mduplicate key value violates unique constraint \"sessions_pkey\"\x00DKey (token)=(" + secret + ") already exists.\x00nsessions_pkey\x00\x00",
		"not null":     "SERROR\x00VERROR\x00C23502\x00Mnull value in column \"owner\" violates not-null constraint\x00DFailing row contains (" + secret + ", null).\x00\x00",
		"not a number": "SERROR\x00VERROR\x00C22P02\x00Minvalid input syntax for type integer: \"" + secret + "\"\x00\x00",
	}
	cfg := fakePg(t, func(f *fakePgConn, _ int) {
		f.first()
		f.welcome(1)
		for {
			sql, err := f.statement()
			if err != nil {
				return
			}
			f.send('E', answers[sql])
			f.ready()
		}
	})
	c, err := pgConnect(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer c.close()
	for sql := range answers {
		_, err := c.exec(context.Background(), sql, secret)
		var pe *pgError
		if !errors.As(err, &pe) {
			t.Fatalf("%s: %v", sql, err)
		}
		if strings.Contains(err.Error(), secret) {
			t.Errorf("%s: the error's text repeats a value of the statement: %v", sql, err)
		}
		if !strings.Contains(err.Error(), pe.Code) {
			t.Errorf("%s: the error's text lost its code: %v", sql, err)
		}
		if !strings.Contains(pe.Message+pe.Detail, secret) {
			t.Errorf("%s: the server's words were not kept in the error's fields: %+v", sql, pe)
		}
	}
	if _, err := c.exec(context.Background(), "duplicate", secret); !strings.Contains(err.Error(), "sessions_pkey") {
		t.Errorf("the error's text lost the name of the constraint: %v", err)
	}
}

// A []byte is sent in binary form. Unless the statement says it is a bytea,
// the server reads those bytes as whatever type stands there: four bytes as
// an integer, eight as a timestamp.
func TestPgReviewBytesAreDeclaredBytea(t *testing.T) {
	params, err := pgEncodeParams([]any{"text", []byte{0, 0, 0, 5}, nil, 7})
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgExtendedQuery("SELECT 1", params)
	if err != nil {
		t.Fatal(err)
	}
	kind, body, err := pgReadMessage(bufio.NewReader(bytes.NewReader(out)))
	if err != nil || kind != 'P' {
		t.Fatalf("the first message is %q: %v", kind, err)
	}
	in := pgIn{b: body}
	in.str()
	in.str()
	if n := in.int16(); n != 2 {
		t.Fatalf("Parse names the types of %d values, want 2: up to the last that is bytes", n)
	}
	for i, want := range []int32{0, pgOIDBytea} {
		if got := in.int32(); got != want {
			t.Errorf("value $%d is declared as type %d, want %d", i+1, got, want)
		}
	}
	if in.bad || len(in.b) != 0 {
		t.Errorf("Parse is malformed: %d bytes left, bad=%v", len(in.b), in.bad)
	}
}

// A statement given one value too many is refused for that, in the words
// about the number of values, whether or not types are named.
func TestPgReviewNoTypesNamedWithoutBytes(t *testing.T) {
	params, _ := pgEncodeParams([]any{1, 2})
	out, err := pgExtendedQuery("SELECT $1::int", params)
	if err != nil {
		t.Fatal(err)
	}
	_, body, _ := pgReadMessage(bufio.NewReader(bytes.NewReader(out)))
	in := pgIn{b: body}
	in.str()
	in.str()
	if n := in.int16(); n != 0 || in.bad {
		t.Errorf("Parse names the types of %d values where none is bytes", n)
	}
}

// Resting connections to a server that has stopped answering, without
// closing anything: taking one from the pool waits no longer than the
// caller does, and not one grace period for each.
func TestPgReviewAcquireDoesNotOutwaitItsCaller(t *testing.T) {
	old := pgCancelGrace
	pgCancelGrace = 500 * time.Millisecond
	defer func() { pgCancelGrace = old }()
	var opened, stalled atomic.Int32 // connections up to number stalled no longer answer
	cfg := fakePg(t, func(f *fakePgConn, n int) {
		f.first()
		opened.Store(int32(n))
		f.welcome(int32(n))
		for {
			sql, err := f.statement()
			if err != nil {
				return
			}
			if int32(n) <= stalled.Load() {
				continue
			}
			if sql == "" {
				f.ready()
				continue
			}
			f.one(sql)
		}
	})
	fill := func() *pgPool {
		p := newPgPool(cfg, 4)
		var held []*pgConn
		for range 4 {
			c, err := p.acquire(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			held = append(held, c)
		}
		for _, c := range held {
			p.release(c)
		}
		stalled.Store(opened.Load())
		return p
	}

	p := fill()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	start := time.Now()
	c, err := p.acquire(ctx)
	cancel()
	if err == nil {
		p.release(c)
	}
	if took := time.Since(start); took > 400*time.Millisecond {
		t.Errorf("a caller with 100ms to wait was held for %s (%v)", took.Round(time.Millisecond), err)
	}
	if len(p.slots) != 0 {
		t.Errorf("%d places in the pool are still taken", len(p.slots))
	}
	p.close()

	// A caller with all the time in the world waits for one of them, not
	// for each, and is then served on a new connection.
	p = fill()
	defer p.close()
	start = time.Now()
	c, err = p.acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 2*pgCancelGrace {
		t.Errorf("a caller was held for %s by four resting connections that had stopped answering", took.Round(time.Millisecond))
	}
	var got string
	if err := c.queryRow(context.Background(), "after").scan(&got); err != nil || got != "after" {
		t.Errorf("the connection it was given: %q %v", got, err)
	}
	p.release(c)
}

// A caller that gives up during the check costs the pool the connection
// that was being checked and not the others, which nothing is known
// against.
func TestPgReviewImpatientCallerKeepsThePool(t *testing.T) {
	cfg := fakePg(t, func(f *fakePgConn, n int) {
		f.first()
		f.welcome(int32(n))
		for {
			sql, err := f.statement()
			if err != nil {
				return
			}
			if sql == "" {
				time.Sleep(80 * time.Millisecond)
				f.ready()
				continue
			}
			f.one(sql)
		}
	})
	p := newPgPool(cfg, 3)
	defer p.close()
	var held []*pgConn
	for range 3 {
		c, err := p.acquire(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, c)
	}
	for _, c := range held {
		p.release(c)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	_, err := p.acquire(ctx)
	cancel()
	p.mu.Lock()
	resting := len(p.idle)
	p.mu.Unlock()
	if !errors.Is(err, context.DeadlineExceeded) || resting != 2 || len(p.slots) != 0 {
		t.Errorf("a caller that gave up during the check: %v, %d of 3 connections still rest, %d places taken", err, resting, len(p.slots))
	}
}

// The number of columns in the description of a result is a claim as well:
// two bytes do not make room for sixty-five thousand columns.
func TestPgReviewColumnCountClaim(t *testing.T) {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, err := pgParseRowDescription([]byte{0xff, 0xff, 'a', 0})
	runtime.ReadMemStats(&after)
	if !errors.Is(err, errPgProtocol) {
		t.Errorf("a description cut short: %v", err)
	}
	if took := after.TotalAlloc - before.TotalAlloc; took > 64<<10 {
		t.Errorf("%d KB were taken for a description of four bytes", took>>10)
	}
}

// A file of statements can leave the session changed: a search_path, a
// role, a date style, as a file written by pg_dump does in its first
// lines. The connection it ran on is not handed to the next request.
func TestPgReviewScriptConnectionIsNotReused(t *testing.T) {
	var opened atomic.Int32
	cfg := fakePg(t, func(f *fakePgConn, n int) {
		f.first()
		opened.Add(1)
		f.welcome(int32(n))
		for {
			kind, body, err := pgReadMessage(f.r)
			if err != nil {
				return
			}
			switch kind {
			case 'Q':
				f.send('C', "SET\x00")
				f.ready()
			case 'P':
				in := pgIn{b: body}
				in.str()
				sql := in.str()
				f.statementRest()
				f.one(fmt.Sprint(sql, " on connection ", n))
			case 'S':
				f.ready()
			}
		}
	})
	p := newPgPool(cfg, 2)
	defer p.close()
	ctx := context.Background()
	var got string
	if err := p.queryRow(ctx, "first").scan(&got); err != nil || got != "first on connection 1" {
		t.Fatalf("%q %v", got, err)
	}
	if err := p.execScript(ctx, "a file", "SET search_path = ''"); err != nil {
		t.Fatal(err)
	}
	if err := p.queryRow(ctx, "second").scan(&got); err != nil || got != "second on connection 2" {
		t.Errorf("after a file of statements the next request got %q (%v), want a new connection", got, err)
	}
	if len(p.slots) != 0 {
		t.Errorf("%d places in the pool are still taken", len(p.slots))
	}
}

// statementRest reads the rest of a statement whose Parse has been read.
func (f *fakePgConn) statementRest() {
	for {
		kind, _, err := pgReadMessage(f.r)
		if err != nil || kind == 'S' {
			return
		}
	}
}

// Whatever a server sends, the client neither panics nor waits for ever:
// it answers, or it closes the connection.
func TestPgReviewGarbage(t *testing.T) {
	old := pgCancelGrace
	pgCancelGrace = 60 * time.Millisecond
	defer func() { pgCancelGrace = old }()
	const kinds = "TDCEZSNAK12n3stIGHdcWvR~\x00"
	var seed atomic.Int64
	cfg := fakePg(t, func(f *fakePgConn, n int) {
		code, _, err := f.first()
		if err != nil || code == pgCancelRequestCode {
			return
		}
		f.welcome(int32(n))
		if _, err := f.statement(); err != nil {
			return
		}
		rnd := mrand.New(mrand.NewSource(seed.Load()))
		for range 1 + rnd.Intn(12) {
			body := make([]byte, rnd.Intn(24))
			rnd.Read(body)
			if rnd.Intn(3) == 0 { // something nearly right
				body = []byte{0, byte(rnd.Intn(3)), 'a', 0, 0, 0, 0, byte(rnd.Intn(2)), 0, 1, 0, 0, 0, 25, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0, 0}[:rnd.Intn(23)]
			}
			f.send(kinds[rnd.Intn(len(kinds))], string(body))
		}
		go io.Copy(io.Discard, f)
		time.Sleep(20 * time.Millisecond)
	})
	for i := int64(1); i <= 300; i++ {
		seed.Store(i)
		c, err := pgConnect(context.Background(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
		start := time.Now()
		rows, err := c.query(ctx, "x", 1)
		cancel()
		if took := time.Since(start); took > 2*time.Second {
			t.Errorf("seed %d: the answer took %s", i, took)
		}
		if err == nil {
			var dest []any
			for range rows.Columns {
				dest = append(dest, new(any))
			}
			for rows.next() {
				rows.scan(dest...)
			}
		}
		c.close()
	}

	// And the parts that read what a server sent, with no server.
	rnd := mrand.New(mrand.NewSource(7))
	for range 20000 {
		b := make([]byte, rnd.Intn(40))
		rnd.Read(b)
		pgParseError(b)
		pgParseRowDescription(b)
		pgParseDataRow(b, rnd.Intn(3))
		pgCommandTag(b)
		s, _ := newPgScram("", "pw", "nonce")
		s.final(context.Background(), b)
		s.verify(b)
		for _, oid := range []uint32{pgOIDBool, pgOIDBytea, pgOIDInt8, pgOIDFloat8, pgOIDDate, pgOIDTimestamp, pgOIDTimestampTZ, pgOIDJSON, 25} {
			var v any
			var when time.Time
			var raw []byte
			pgScanValue(pgColumn{OID: oid}, b, &v)
			pgScanValue(pgColumn{OID: oid}, b, &when)
			pgScanValue(pgColumn{OID: oid}, b, &raw)
		}
	}
	for _, text := range []string{"", "+", "-", "2026-10-07 19:29:13+", "2026-10-07 19:29:13-:", "2026-10-07 19:29:13+00:00:00:00", "0000-00-00 00:00:00+00", "2026-10-07 19:29:13+00 BC", "infinity", "-infinity", "294276-12-31 23:59:59.999999+00"} {
		for _, oid := range []uint32{pgOIDDate, pgOIDTimestamp, pgOIDTimestampTZ} {
			if _, err := pgParseTime(oid, text); err == nil {
				t.Errorf("%q was read as a time of type %d", text, oid)
			}
		}
	}
}

// Many goroutines on one pool, some of them giving up half-way, against a
// server that answers each statement with the statement itself: every
// answer belongs to its question, and every place in the pool comes back.
func TestPgReviewPoolAnswersBelongToQuestions(t *testing.T) {
	old := pgCancelGrace
	pgCancelGrace = 300 * time.Millisecond
	defer func() { pgCancelGrace = old }()
	var calm atomic.Bool
	cfg := fakePg(t, func(f *fakePgConn, n int) {
		code, _, err := f.first()
		if err != nil || code == pgCancelRequestCode {
			return
		}
		f.welcome(int32(n))
		rnd := mrand.New(mrand.NewSource(int64(n)))
		for {
			sql, err := f.statement()
			if err != nil {
				return
			}
			if sql == "" {
				f.ready()
				continue
			}
			// The trouble ends when the test says so: the question asked
			// after it is there to show the pool is whole, and must not be
			// one the server drops on purpose.
			trouble := rnd.Intn(20)
			if calm.Load() {
				trouble = -1
			}
			switch trouble {
			case 0: // the server goes away in the middle of an answer
				f.send('1', "")
				f.send('T', "\x00\x01v\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x19\xff\xff\xff\xff\xff\xff\x00\x00")
				return
			case 1:
				time.Sleep(30 * time.Millisecond)
			}
			f.one(sql)
		}
	})
	p := newPgPool(cfg, 5)
	defer p.close()
	var wg sync.WaitGroup
	var wrong, answered atomic.Int32
	for g := range 24 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 60 {
				want := "g" + string(rune('a'+g)) + "-" + strings.Repeat("x", i)
				ctx, cancel := context.WithTimeout(context.Background(), time.Duration(5+(g*7+i)%40)*time.Millisecond)
				var got string
				err := p.queryRow(ctx, want).scan(&got)
				cancel()
				if err == nil {
					answered.Add(1)
					if got != want {
						wrong.Add(1)
						t.Errorf("the question %q was answered with %q", want, got)
					}
				}
			}
		}()
	}
	wg.Wait()
	if answered.Load() == 0 {
		t.Error("no question was answered at all")
	}
	if len(p.slots) != 0 {
		t.Errorf("%d places in the pool were never given back", len(p.slots))
	}
	calm.Store(true)
	var got string
	if err := p.queryRow(context.Background(), "last").scan(&got); err != nil || got != "last" {
		t.Errorf("the pool afterwards: %q %v", got, err)
	}
}

// A server that lets the user in without asking for the password in the
// address has not shown that it knows it. Anything can stand at an address
// and say "come in", so that is refused unless the address allows it.
func TestPgReviewPasswordDemandsProof(t *testing.T) {
	bg := context.Background()
	open := fakePg(t, func(f *fakePgConn, _ int) {
		f.first()
		f.welcome(1)
		io.Copy(io.Discard, f)
	})
	open.requireAuth = ""
	c, err := pgConnect(bg, open)
	if err == nil {
		c.close()
		t.Fatal("a server that asked for nothing was given a connection made with a password")
	}
	if !strings.Contains(err.Error(), "require_auth=none") || strings.Contains(err.Error(), "hunter2secret") {
		t.Errorf("the refusal does not name the setting, or repeats the password: %v", err)
	}
	for name, change := range map[string]func(c *pgConfig){
		"require_auth=none":               func(c *pgConfig) { c.requireAuth = "none" },
		"require_auth=scram-sha-256,none": func(c *pgConfig) { c.requireAuth = "scram-sha-256,none" },
		"no password in the address":      func(c *pgConfig) { c.password = "" },
	} {
		cfg := *open
		change(&cfg)
		c, err := pgConnect(bg, &cfg)
		if err != nil {
			t.Errorf("%s, and a server that asks for nothing: %v", name, err)
			continue
		}
		c.close()
	}
	strict := *open
	strict.requireAuth = "scram-sha-256"
	if _, err := pgConnect(bg, &strict); err == nil || !strings.Contains(err.Error(), "add none") {
		t.Errorf("require_auth=scram-sha-256 and a server that asks for nothing: %v", err)
	}

	// The other way round: the address says the server asks for nothing,
	// and it asks for a password.
	asks := fakePg(t, func(f *fakePgConn, _ int) {
		f.first()
		f.send('R', "\x00\x00\x00\x0aSCRAM-SHA-256\x00\x00")
		io.Copy(io.Discard, f)
	})
	asks.requireAuth = "none"
	if _, err := pgConnect(bg, asks); err == nil || !strings.Contains(err.Error(), "require_auth=none") {
		t.Errorf("require_auth=none and a server that asks for a password: %v", err)
	}

	for _, good := range []string{"scram-sha-256", "none", "scram-sha-256,none", "none,scram-sha-256"} {
		cfg, err := pgParseAddress("postgres://bo:hunter2secret@db/x?require_auth=" + good)
		if err != nil || cfg.requireAuth != good {
			t.Errorf("require_auth=%s: %v", good, err)
		}
	}
	for _, bad := range []string{"", "md5", "password", "!none", "scram-sha-256,", "hunter2secret"} {
		_, err := pgParseAddress("postgres://bo:hunter2secret@db/x?require_auth=" + bad)
		if err == nil || strings.Contains(err.Error(), "hunter2secret") {
			t.Errorf("require_auth=%q: %v", bad, err)
		}
	}
}

// The password sign-in bound to its TLS channel: what goes into the two
// messages (RFC 5802, section 7), which hash of the certificate binds it
// (RFC 5929, 4.1), and what the address may say about it.
func TestPgReviewChannelBinding(t *testing.T) {
	bg := context.Background()
	const serverFirst = "r=rOprNGfwEbeRWgbNEkqO%hvYDpWUa2RaTCAfuxFIlj)hNlF$k0,s=W22ZaJ0SNY7soEsUEjb6gQ==,i=4096"
	proofs := map[string]bool{}
	for header, binding := range map[string][]byte{pgScramEndPoint: {1, 2, 3}, pgScramBindingUnasked: nil, pgScramNoBinding: nil} {
		s, _ := newPgScram("", "pencil", "rOprNGfwEbeRWgbNEkqO")
		s.bind(header, binding)
		if got, want := string(s.first()), header+"n=,r=rOprNGfwEbeRWgbNEkqO"; got != want {
			t.Errorf("the first message is %q, want %q", got, want)
		}
		final, err := s.final(bg, []byte(serverFirst))
		if err != nil {
			t.Fatal(err)
		}
		want := "c=" + base64.StdEncoding.EncodeToString(append([]byte(header), binding...)) + ",r=rOprNGfwEbeRWgbNEkqO%hvYDpWUa2RaTCAfuxFIlj)hNlF$k0,p="
		if !strings.HasPrefix(string(final), want) {
			t.Errorf("the last message is %q, want it to begin %q", final, want)
		}
		proofs[string(final[len(want):])] = true
	}
	if len(proofs) != 3 {
		t.Errorf("the binding does not go into what is signed: %d different proofs from 3 bindings", len(proofs))
	}

	raw := []byte("a certificate, octet for octet")
	sum256, sum384, sum512 := sha256.Sum256(raw), sha512.Sum384(raw), sha512.Sum512(raw)
	for alg, want := range map[x509.SignatureAlgorithm][]byte{
		x509.MD5WithRSA: sum256[:], x509.SHA1WithRSA: sum256[:], x509.ECDSAWithSHA1: sum256[:], x509.DSAWithSHA1: sum256[:],
		x509.SHA256WithRSA: sum256[:], x509.ECDSAWithSHA256: sum256[:], x509.SHA256WithRSAPSS: sum256[:], x509.DSAWithSHA256: sum256[:],
		x509.SHA384WithRSA: sum384[:], x509.ECDSAWithSHA384: sum384[:], x509.SHA384WithRSAPSS: sum384[:],
		x509.SHA512WithRSA: sum512[:], x509.ECDSAWithSHA512: sum512[:], x509.SHA512WithRSAPSS: sum512[:],
		x509.PureEd25519: nil, x509.UnknownSignatureAlgorithm: nil,
	} {
		got, ok := pgEndPointHash(&x509.Certificate{SignatureAlgorithm: alg, Raw: raw})
		if !bytes.Equal(got, want) || ok != (want != nil) {
			t.Errorf("a certificate signed with %v binds with % x (%v), want % x", alg, got, ok, want)
		}
	}

	for _, good := range []string{"disable", "prefer", "require"} {
		cfg, err := pgParseAddress("postgres://bo:hunter2secret@db/x?channel_binding=" + good)
		if err != nil || cfg.channelBinding != good {
			t.Errorf("channel_binding=%s: %v", good, err)
		}
	}
	for _, bad := range []string{"channel_binding=", "channel_binding=yes", "channel_binding=hunter2secret", "channel_binding=require&sslmode=disable"} {
		_, err := pgParseAddress("postgres://bo:hunter2secret@db/x?" + bad)
		if err == nil || strings.Contains(err.Error(), "hunter2secret") {
			t.Errorf("%s: %v", bad, err)
		}
	}

	// channel_binding=require and a connection without TLS, to a server
	// that asks for a password and to one that asks for nothing.
	for name, answer := range map[string]func(f *fakePgConn){
		"a password sign-in": func(f *fakePgConn) { f.send('R', "\x00\x00\x00\x0aSCRAM-SHA-256\x00\x00") },
		"nothing":            func(f *fakePgConn) { f.welcome(1) },
	} {
		cfg := fakePg(t, func(f *fakePgConn, _ int) {
			f.first()
			answer(f)
			io.Copy(io.Discard, f)
		})
		cfg.channelBinding = "require"
		c, err := pgConnect(bg, cfg)
		if err == nil {
			c.close()
			t.Errorf("channel_binding=require, without TLS, of a server that asks for %s: the connection was made", name)
		} else if !strings.Contains(err.Error(), "channel_binding=require") {
			t.Errorf("channel_binding=require, without TLS, of a server that asks for %s: %v", name, err)
		}
	}
}
