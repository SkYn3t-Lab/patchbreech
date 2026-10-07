package main

// A second reader's tests of the PostgreSQL client against a real server:
// what pg_live_test.go does not ask, and a soak. tests/postgres.sh runs
// them with the rest; see pg_live_test.go for what they need. The soak also
// reads:
//
//	PATCHBREECH_PG_TEST_SOAK   how long it runs, as Go writes a duration
//	                           ("4m"); 20 seconds without it
//	PATCHBREECH_PG_TEST_CRASH  a shell command that kills the server without
//	                           warning and starts it again
//
// and the test of a server that stops answering:
//
//	PATCHBREECH_PG_TEST_FREEZE a shell command that stops the server's
//	                           processes where they are, its sockets open
//	PATCHBREECH_PG_TEST_THAW   a shell command that lets them go on

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	mrand "math/rand"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPgLiveReview(t *testing.T) {
	admin := pgLiveConfig(t)
	t.Run("values", func(t *testing.T) { pgReviewValues(t, admin) })
	t.Run("times", func(t *testing.T) { pgReviewTimes(t, admin) })
	t.Run("error text", func(t *testing.T) { pgReviewErrorText(t, admin) })
	t.Run("transactions", func(t *testing.T) { pgReviewTransactions(t, admin) })
	t.Run("giving up again and again", func(t *testing.T) { pgReviewGivingUp(t, admin) })
	t.Run("a file that changes its session", func(t *testing.T) { pgReviewScriptSession(t, admin) })
	t.Run("proof that the server knows the password", func(t *testing.T) { pgReviewProof(t, admin) })
	t.Run("a machine in the middle", func(t *testing.T) { pgReviewInTheMiddle(t, admin) })
}

// pgReviewMiddle is a machine in the middle. It answers the client's
// request for TLS with a certificate of its own, which sslmode=require
// does not check, and then does one of three things: passes everything on
// to the server over TLS of its own ("TLS onward"), passes it on without
// TLS ("no TLS onward"), or answers "come in" itself ("answers itself").
// It returns the address of the middle, for a client with sslmode=require.
func pgReviewMiddle(t *testing.T, server *pgConfig, how string) *pgConfig {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "in the middle"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	conf := &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	serve := func(raw net.Conn) {
		defer raw.Close()
		raw.SetDeadline(time.Now().Add(30 * time.Second))
		var head [8]byte
		if _, err := io.ReadFull(raw, head[:]); err != nil || binary.BigEndian.Uint32(head[4:]) != pgSSLRequestCode {
			return
		}
		raw.Write([]byte("S"))
		client := tls.Server(raw, conf)
		if client.Handshake() != nil {
			return
		}
		if how == "answers itself" {
			var size [4]byte
			io.ReadFull(client, size[:])
			io.CopyN(io.Discard, client, int64(binary.BigEndian.Uint32(size[:]))-4)
			client.Write([]byte{'R', 0, 0, 0, 8, 0, 0, 0, 0, 'Z', 0, 0, 0, 5, 'I'})
			io.Copy(io.Discard, client)
			return
		}
		up, err := net.Dial("tcp", net.JoinHostPort(server.host, server.port))
		if err != nil {
			return
		}
		defer up.Close()
		up.SetDeadline(time.Now().Add(30 * time.Second))
		onward := up
		if how == "TLS onward" {
			var yes [1]byte
			up.Write(pgSSLRequest())
			if _, err := io.ReadFull(up, yes[:]); err != nil || yes[0] != 'S' {
				return
			}
			secure := tls.Client(up, &tls.Config{InsecureSkipVerify: true})
			if secure.Handshake() != nil {
				return
			}
			onward = secure
		}
		go func() {
			io.Copy(onward, client)
			up.Close()
		}()
		io.Copy(client, onward)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go serve(c)
		}
	}()
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	return pgLiveAs(server, func(c *pgConfig) { c.host, c.port, c.sslMode, c.sslRootCert = host, port, "require", "" })
}

// With sslmode=require the client checks no certificate, so a machine in
// the middle can take the connection. The password sign-in bound to the
// channel is what stops it from being the server to the client.
func pgReviewInTheMiddle(t *testing.T, admin *pgConfig) {
	ctx := pgLiveContext(t)
	user := pgLiveAs(admin, func(c *pgConfig) { c.user, c.password, c.sslMode = "pbscram", pgLivePassword, "require" })
	bind := func(cfg *pgConfig, mode string) *pgConfig {
		return pgLiveAs(cfg, func(c *pgConfig) { c.channelBinding = mode })
	}
	reaches := func(cfg *pgConfig) error {
		c, err := pgConnect(ctx, cfg)
		if err != nil {
			return err
		}
		defer c.close()
		var who string
		if err := c.queryRow(ctx, "SELECT current_user").scan(&who); err != nil || who != cfg.user {
			return fmt.Errorf("the server says the user is %q: %v", who, err)
		}
		return nil
	}

	// Nothing in the middle: bound or not, the sign-in works.
	for _, mode := range []string{"", "prefer", "require", "disable"} {
		if err := reaches(bind(user, mode)); err != nil {
			t.Errorf("straight to the server with channel_binding=%q: %v", mode, err)
		}
	}
	full := pgLiveAs(bind(user, "require"), func(c *pgConfig) { c.sslMode, c.sslRootCert = "verify-full", os.Getenv("PATCHBREECH_PG_TEST_CA") })
	if err := reaches(full); err != nil {
		t.Errorf("straight to the server with verify-full and channel_binding=require: %v", err)
	}
	plain := pgLiveAs(bind(user, "require"), func(c *pgConfig) { c.sslMode = "disable" })
	if err := reaches(plain); err == nil || !strings.Contains(err.Error(), "not encrypted") {
		t.Errorf("channel_binding=require without TLS: %v", err)
	}

	// A middle that passes everything on over TLS of its own. The client
	// binds to the middle's certificate and the server to its own, so the
	// server refuses, whatever the address says short of disable.
	middle := pgReviewMiddle(t, user, "TLS onward")
	for _, mode := range []string{"", "prefer", "require"} {
		err := reaches(bind(middle, mode))
		if err == nil {
			t.Errorf("through a machine in the middle with channel_binding=%q: the connection was made", mode)
		} else if mode == "" {
			t.Logf("through a machine in the middle: %v", err)
		}
	}
	// With binding off, the same middle is believed. This is what the
	// client did before it had channel binding.
	if err := reaches(bind(middle, "disable")); err != nil {
		t.Errorf("the machine in the middle does not work, so it proves nothing: %v", err)
	}

	// A middle that goes on to the server without TLS, where the server
	// does not offer the bound sign-in. channel_binding=require refuses
	// it. prefer cannot: it is told, truthfully as far as it can see, that
	// binding is not on offer; a server that takes the user over TLS only
	// refuses the middle itself.
	middle = pgReviewMiddle(t, user, "no TLS onward")
	if err := reaches(bind(middle, "require")); err == nil || !strings.Contains(err.Error(), "does not offer") {
		t.Errorf("through a middle without TLS onward, with channel_binding=require: %v", err)
	}
	if err := reaches(bind(middle, "prefer")); err != nil {
		t.Errorf("through a middle without TLS onward, with channel_binding=prefer, of a server that takes this user without TLS: %v", err)
	}
	tlsOnly := pgLiveAs(middle, func(c *pgConfig) { c.user = "pbtlsonly" })
	if err := reaches(tlsOnly); pgErrorCode(err) != "28000" {
		t.Errorf("through a middle without TLS onward, as a user the server takes over TLS only: %v", err)
	}

	// A middle that answers "come in" itself.
	middle = pgReviewMiddle(t, user, "answers itself")
	for _, mode := range []string{"", "require"} {
		if err := reaches(bind(middle, mode)); err == nil || !strings.Contains(err.Error(), "may not be the server") {
			t.Errorf("a middle that answers for the server, with channel_binding=%q: %v", mode, err)
		}
	}
}

// pbtrust is a user the server lets in without a password, which is what
// a pretender at the server's address would do for anybody.
func pgReviewProof(t *testing.T, admin *pgConfig) {
	ctx := pgLiveContext(t)
	as := func(user, password, requireAuth string) *pgConfig {
		return pgLiveAs(admin, func(c *pgConfig) { c.user, c.password, c.requireAuth = user, password, requireAuth })
	}
	for name, cfg := range map[string]*pgConfig{
		"a password, of a server that asks for one":                         as("pbscram", pgLivePassword, ""),
		"a password and require_auth=scram-sha-256":                         as("pbscram", pgLivePassword, "scram-sha-256"),
		"no password, of a server that asks for none":                       as("pbtrust", "", ""),
		"a password and require_auth=none, of a server that asks for none":  as("pbtrust", pgLivePassword, "none"),
		"a password and require_auth of both, of a server that asks for it": as("pbscram", pgLivePassword, "none,scram-sha-256"),
	} {
		c, err := pgConnect(ctx, cfg)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		c.close()
	}
	for name, s := range map[string]struct {
		cfg *pgConfig
		say string
	}{
		"a password, of a server that asks for none":                 {as("pbtrust", pgLivePassword, ""), "require_auth=none"},
		"require_auth=scram-sha-256, of a server that asks for none": {as("pbtrust", "", "scram-sha-256"), "add none"},
		"require_auth=none, of a server that asks for a password":    {as("pbscram", pgLivePassword, "none"), "add scram-sha-256"},
	} {
		c, err := pgConnect(ctx, s.cfg)
		if err == nil {
			c.close()
			t.Errorf("%s: the connection was made", name)
		} else if !strings.Contains(err.Error(), s.say) || strings.Contains(err.Error(), pgLivePassword) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A file of statements that leaves its session changed does not change it
// for the next request on a pool of one connection.
func pgReviewScriptSession(t *testing.T, admin *pgConfig) {
	ctx := pgLiveContext(t)
	p := newPgPool(admin, 1)
	defer p.close()
	if err := p.execScript(ctx, "a file", "CREATE TABLE IF NOT EXISTS pbr_here (n int); SET search_path = ''; SET DateStyle = 'German'; SET bytea_output = 'escape';"); err != nil {
		t.Fatal(err)
	}
	var n int
	var at time.Time
	var raw []byte
	if err := p.queryRow(ctx, "SELECT count(*), now(), '\\x00ff'::bytea FROM pbr_here").scan(&n, &at, &raw); err != nil || len(raw) != 2 {
		t.Errorf("the request after a file that changed its session: %d bytes, %v", len(raw), err)
	}
}

func pgReviewValues(t *testing.T, admin *pgConfig) {
	ctx := pgLiveContext(t)
	c := pgLiveConnect(t, admin)

	// Bytes where the statement wants a number or a time are refused, not
	// read as one.
	// (Written out as a cast, $1::int4, PostgreSQL 18 turns a bytea into
	// an integer on purpose, so that is not what is asked here.)
	var n int
	if err := c.queryRow(ctx, "SELECT $1 + 1", []byte{0, 0, 0, 5}).scan(&n); err == nil {
		t.Errorf("four bytes were read as an integer: with one added, %d", n)
	}
	if _, err := c.exec(ctx, "CREATE TEMP TABLE pbr_n (n int4, at timestamptz, raw bytea)"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.exec(ctx, "INSERT INTO pbr_n (n) VALUES ($1)", []byte("1234")); err == nil {
		t.Error("four bytes were stored in an integer column")
	}
	if _, err := c.exec(ctx, "INSERT INTO pbr_n (at) VALUES ($1)", make([]byte, 8)); err == nil {
		t.Error("eight bytes were stored in a timestamp column")
	}
	if err := c.queryRow(ctx, "SELECT count(*) FROM pbr_n").scan(&n); err != nil || n != 0 {
		t.Errorf("%d rows were stored from bytes in the wrong place (%v)", n, err)
	}
	if err := c.queryRow(ctx, "SELECT octet_length($1)", []byte{0, 0, 0, 5}).scan(&n); err != nil || n != 4 {
		t.Errorf("bytes where bytes are wanted: length %d, %v", n, err)
	}

	// NULL in each place of a row in turn, in none, and in all.
	const row = "SELECT $1::text, $2::int8, $3::bool, $4::timestamptz, $5::bytea, $6::jsonb, $7::float8"
	full := []any{"", int64(0), false, time.Unix(0, 0), []byte{}, json.RawMessage("null"), 0.0}
	for hole := -1; hole <= len(full); hole++ {
		args := append([]any{}, full...)
		for i := range args {
			if i == hole || hole == len(full) {
				args[i] = nil
			}
		}
		var (
			s   *string
			i8  *int64
			b   *bool
			at  *time.Time
			raw []byte
			doc json.RawMessage
			f   *float64
		)
		if err := c.queryRow(ctx, row, args...).scan(&s, &i8, &b, &at, &raw, &doc, &f); err != nil {
			t.Fatalf("NULL in place %d: %v", hole, err)
		}
		for i, null := range []bool{s == nil, i8 == nil, b == nil, at == nil, raw == nil, doc == nil, f == nil} {
			if want := i == hole || hole == len(full); null != want {
				t.Errorf("NULL in place %d: place %d came back NULL=%v", hole, i, null)
			}
		}
		if (s != nil && *s != "") || (i8 != nil && *i8 != 0) || (b != nil && *b) || (at != nil && !at.Equal(time.Unix(0, 0))) || len(raw) != 0 || (doc != nil && string(doc) != "null") || (f != nil && *f != 0) {
			t.Errorf("NULL in place %d: a value beside it changed", hole)
		}
		var anys [7]any
		if err := c.queryRow(ctx, row, args...).scan(&anys[0], &anys[1], &anys[2], &anys[3], &anys[4], &anys[5], &anys[6]); err != nil {
			t.Fatalf("NULL in place %d, read into any: %v", hole, err)
		}
		for i, v := range anys {
			if want := i == hole || hole == len(full); (v == nil) != want {
				t.Errorf("NULL in place %d, read into any: place %d is %#v", hole, i, v)
			}
		}
	}
	var plain string
	if err := c.queryRow(ctx, "SELECT $1::text", nil).scan(&plain); err == nil || !strings.Contains(err.Error(), "NULL") {
		t.Errorf("NULL read into a string: %v", err)
	}

	// Numbers at their ends.
	for _, want := range []int64{math.MinInt64, -1, 0, 1, math.MaxInt64} {
		var got int64
		if err := c.queryRow(ctx, "SELECT $1::int8", want).scan(&got); err != nil || got != want {
			t.Errorf("the integer %d came back as %d (%v)", want, got, err)
		}
	}
	var small int16
	if err := c.queryRow(ctx, "SELECT $1::int8", int64(40000)).scan(&small); err == nil {
		t.Errorf("40000 was read into an int16 as %d", small)
	}
	if _, err := c.exec(ctx, "SELECT $1::int8", uint64(math.MaxUint64)); err == nil {
		t.Error("the largest uint64 was taken as a bigint")
	}
	var text string
	if err := c.queryRow(ctx, "SELECT $1::numeric", uint64(math.MaxUint64)).scan(&text); err != nil || text != "18446744073709551615" {
		t.Errorf("the largest uint64 as a numeric: %q %v", text, err)
	}
	for _, want := range []float64{0, math.Copysign(0, -1), math.SmallestNonzeroFloat64, math.MaxFloat64, -math.MaxFloat64, 0.1, 1e21, math.Inf(1), math.Inf(-1), math.NaN()} {
		var got float64
		if err := c.queryRow(ctx, "SELECT $1::float8", want).scan(&got); err != nil || math.Float64bits(got) != math.Float64bits(want) && !(math.IsNaN(got) && math.IsNaN(want)) {
			t.Errorf("the number %v came back as %v (%v)", want, got, err)
		}
	}
	for _, want := range []float32{math.SmallestNonzeroFloat32, math.MaxFloat32, 0.1, 16777217} {
		var got float32
		if err := c.queryRow(ctx, "SELECT $1::float4", want).scan(&got); err != nil || got != want {
			t.Errorf("the float32 %v came back as %v (%v)", want, got, err)
		}
	}

	// Text that is not UTF-8, and a zero byte, are refused by the server
	// and the connection goes on.
	for _, bad := range []string{"\xff\xfe", "a\x00b", "\xc3"} {
		if _, err := c.exec(ctx, "SELECT $1::text", bad); !strings.HasPrefix(pgErrorCode(err), "22") {
			t.Errorf("the text %q: %v", bad, err)
		} else if strings.Contains(err.Error(), bad) {
			t.Errorf("the text %q is repeated in its error", bad)
		}
	}
	// Text of every kind of character, and empty against NULL.
	for _, want := range []string{"", " ", "'; DROP TABLE pbr_n; --", `\x41 "quoted" $1 \N`, "ü✓𝄞\u200b\ufeff", "line\nline\r\n\ttab", strings.Repeat("é", 100000)} {
		var got string
		var same bool
		if err := c.queryRow(ctx, "SELECT $1::text, $1::text IS NOT NULL", want).scan(&got, &same); err != nil || got != want || !same {
			t.Errorf("the text %.40q came back as %.40q, not NULL=%v (%v)", want, got, same, err)
		}
	}
	if err := c.queryRow(ctx, "SELECT count(*) FROM pbr_n").scan(&n); err != nil {
		t.Errorf("the table a value tried to drop: %v", err)
	}

	// Sixteen megabytes each way, as text and as bytes.
	big := make([]byte, 16<<20)
	mrand.New(mrand.NewSource(3)).Read(big)
	var bigBack []byte
	if err := c.queryRow(ctx, "SELECT $1::bytea", big).scan(&bigBack); err != nil || !bytes.Equal(big, bigBack) {
		t.Errorf("16 MB of bytes came back as %d bytes (%v)", len(bigBack), err)
	}
	long := hex.EncodeToString(big)
	var longBack string
	if err := c.queryRow(ctx, "SELECT $1::text", long).scan(&longBack); err != nil || long != longBack {
		t.Errorf("32 MB of text came back as %d bytes (%v)", len(longBack), err)
	}

	// JSON, as it was given for json and with its meaning for jsonb.
	const doc = `{"a":[1,2,{"b":null}],"ü":"✓","n":1e400,"s":"\u0000 is not allowed in jsonb"}`
	var asJSON, asJSONB json.RawMessage
	if err := c.queryRow(ctx, "SELECT $1::json", json.RawMessage(doc)).scan(&asJSON); err != nil || string(asJSON) != doc {
		t.Errorf("json came back as %s (%v)", asJSON, err)
	}
	if err := c.queryRow(ctx, "SELECT $1::jsonb", json.RawMessage(doc)).scan(&asJSONB); pgErrorCode(err) != "22P05" {
		t.Errorf("a zero character in jsonb: %s %v", asJSONB, err)
	}
	if err := c.queryRow(ctx, "SELECT $1::jsonb", json.RawMessage(`{"b":1,"a":[true,null,"x"]}`)).scan(&asJSONB); err != nil || string(asJSONB) != `{"a": [true, null, "x"], "b": 1}` {
		t.Errorf("jsonb came back as %s (%v)", asJSONB, err)
	}

	// Types the client does not know come as their text.
	for sql, want := range map[string]string{
		"SELECT '00000000-0000-4000-8000-000000000001'::uuid": "00000000-0000-4000-8000-000000000001",
		"SELECT ARRAY[1,2,NULL]":                              "{1,2,NULL}",
		"SELECT '2001:db8::1/64'::inet":                       "2001:db8::1/64",
		"SELECT '1 day 02:03:04'::interval":                   "1 day 02:03:04",
		"SELECT 1.50::numeric":                                "1.50",
		"SELECT '12:34:56'::time":                             "12:34:56",
	} {
		var asText string
		var asAny any
		if err := c.queryRow(ctx, sql).scan(&asText); err != nil || asText != want {
			t.Errorf("%s: %q %v", sql, asText, err)
		}
		if err := c.queryRow(ctx, sql).scan(&asAny); err != nil || asAny != want {
			t.Errorf("%s read into any: %#v %v", sql, asAny, err)
		}
		var when time.Time
		if err := c.queryRow(ctx, sql).scan(&when); err == nil {
			t.Errorf("%s was read as the time %v", sql, when)
		}
	}
}

func pgReviewTimes(t *testing.T, admin *pgConfig) {
	ctx := pgLiveContext(t)
	c := pgLiveConnect(t, admin)

	// The ends of what a Go time and a PostgreSQL time both hold.
	for _, want := range []time.Time{
		time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(1582, 10, 10, 12, 0, 0, 0, time.UTC),
		time.Date(1969, 12, 31, 23, 59, 59, 999999000, time.UTC),
		time.Date(9999, 12, 31, 23, 59, 59, 999999000, time.UTC),
		time.Date(2026, 3, 29, 1, 30, 0, 0, time.FixedZone("", 5*3600+1800)),
		time.Date(2026, 10, 25, 2, 30, 0, 1000, time.FixedZone("", -11*3600)),
	} {
		var got time.Time
		for _, kind := range []string{"timestamptz", "timestamp"} {
			if err := c.queryRow(ctx, "SELECT $1::"+kind, want).scan(&got); err != nil || !got.Equal(want) {
				t.Errorf("the time %v as a %s came back as %v (%v)", want, kind, got, err)
			}
		}
	}
	// Finer than a microsecond is cut, not rounded up into the next year.
	var got time.Time
	fine := time.Date(9999, 12, 31, 23, 59, 59, 999999999, time.UTC)
	if err := c.queryRow(ctx, "SELECT $1::timestamptz", fine).scan(&got); err != nil || !got.Equal(fine.Truncate(time.Microsecond)) {
		t.Errorf("the last nanosecond of 9999 came back as %v (%v)", got, err)
	}
	// What a Go time cannot hold is an error for a time and its text for a
	// string, never a wrong time.
	for _, sql := range []string{
		"SELECT 'infinity'::timestamptz", "SELECT '-infinity'::timestamptz", "SELECT 'infinity'::date", "SELECT '-infinity'::timestamp",
		"SELECT '0044-03-15 12:00:00+00 BC'::timestamptz", "SELECT '0044-03-15 BC'::date", "SELECT '0001-12-31 BC'::timestamp",
		"SELECT '20000-01-01 00:00:00+00'::timestamptz", "SELECT '294276-12-31'::date",
	} {
		var asText string
		var asAny any
		if err := c.queryRow(ctx, sql).scan(&got); err == nil {
			t.Errorf("%s was read as the time %v", sql, got)
		}
		if err := c.queryRow(ctx, sql).scan(&asText); err != nil || asText == "" {
			t.Errorf("%s as text: %q %v", sql, asText, err)
		}
		if err := c.queryRow(ctx, sql).scan(&asAny); err == nil {
			t.Errorf("%s was read into any as %#v", sql, asAny)
		}
	}
	for _, year := range []int{0, -44, 10000} {
		if _, err := c.exec(ctx, "SELECT $1::timestamptz", time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)); err == nil {
			t.Errorf("a time in the year %d was sent", year)
		}
	}

	// A session whose time zone was changed after it opened still reads
	// and writes the same moments, whatever offset the server writes them
	// with: hours, minutes, and seconds for a zone's old local time.
	moment := time.Date(2026, 10, 7, 19, 29, 13, 123456000, time.UTC)
	old := time.Date(1890, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, zone := range []string{"Asia/Kolkata", "America/St_Johns", "Europe/Amsterdam", "Pacific/Kiritimati", "UTC"} {
		if _, err := c.exec(ctx, "SELECT set_config('TimeZone', $1, false)", zone); err != nil {
			t.Fatal(err)
		}
		for _, want := range []time.Time{moment, old} {
			var asText string
			if err := c.queryRow(ctx, "SELECT $1::timestamptz, $1::timestamptz::text", want).scan(&got, &asText); err != nil || !got.Equal(want) {
				t.Errorf("in the zone %s the moment %v came back as %v, from the text %q (%v)", zone, want, got, asText, err)
			}
		}
	}
	// A session whose date style was changed gives an error, not a date
	// with its day and month the wrong way round.
	if _, err := c.exec(ctx, "SET DateStyle = 'SQL, DMY'"); err != nil {
		t.Fatal(err)
	}
	if err := c.queryRow(ctx, "SELECT '2026-03-04 00:00:00+00'::timestamptz").scan(&got); err == nil {
		t.Errorf("with another date style, the fourth of March was read as %v", got)
	}
	if err := c.queryRow(ctx, "SELECT '2026-03-04'::date").scan(&got); err == nil {
		t.Errorf("with another date style, the date of the fourth of March was read as %v", got)
	}
}

func pgReviewErrorText(t *testing.T, admin *pgConfig) {
	ctx := pgLiveContext(t)
	c := pgLiveConnect(t, admin)
	if _, err := c.exec(ctx, "CREATE TEMP TABLE pbr_secret (token text PRIMARY KEY, owner text NOT NULL, n int CHECK (n > 0))"); err != nil {
		t.Fatal(err)
	}
	const secret = "s3cr3t-session-token"
	if _, err := c.exec(ctx, "INSERT INTO pbr_secret (token, owner) VALUES ($1, 'x')", secret); err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]struct {
		sql  string
		code string
	}{
		"a duplicate":   {"INSERT INTO pbr_secret (token, owner) VALUES ($1, 'x')", "23505"},
		"a NULL":        {"INSERT INTO pbr_secret (token) VALUES ($1 || '2')", "23502"},
		"a broken rule": {"INSERT INTO pbr_secret (token, owner, n) VALUES ($1 || '3', 'x', 0)", "23514"},
		"not a number":  {"INSERT INTO pbr_secret (token, owner, n) VALUES ('t', 'x', $1::text::int)", "22P02"},
		"too long":      {"SELECT $1::varchar(3)::int", "22P02"},
		"not a time":    {"SELECT $1::text::timestamptz", "22007"},
	} {
		_, err := c.exec(ctx, s.sql, secret)
		var pe *pgError
		if !errors.As(err, &pe) || pe.Code != s.code {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if strings.Contains(err.Error(), "s3c") {
			t.Errorf("%s: the error's text repeats the value: %v", name, err)
		}
		if !strings.Contains(err.Error(), s.code) {
			t.Errorf("%s: the error's text has lost its code: %v", name, err)
		}
	}
	// A file of statements has no values apart from its text, and its
	// errors read in full.
	err := c.execScript(ctx, "a file", "INSERT INTO pbr_secret (token, owner) VALUES ('dup', 'x');\nINSERT INTO pbr_secret (token, owner) VALUES ('dup', 'x');")
	if err == nil || !strings.Contains(err.Error(), "(dup)") {
		t.Errorf("a duplicate in a file of statements: %v", err)
	}
}

func pgReviewTransactions(t *testing.T, admin *pgConfig) {
	ctx := pgLiveContext(t)
	p := newPgPool(admin, 1)
	defer p.close()
	if err := p.execScript(ctx, "the test's table", "DROP TABLE IF EXISTS pbr_tx; CREATE TABLE pbr_tx (id int PRIMARY KEY, v text UNIQUE DEFERRABLE INITIALLY DEFERRED);"); err != nil {
		t.Fatal(err)
	}
	const insert = "INSERT INTO pbr_tx (id, v) VALUES ($1, $2)"
	count := func() int {
		t.Helper()
		var n int
		if err := p.queryRow(ctx, "SELECT count(*) FROM pbr_tx").scan(&n); err != nil {
			t.Fatalf("the pool after a transaction: %v", err)
		}
		return n
	}

	// A statement fails and the function carries on regardless: every
	// later statement is refused, and nothing is stored.
	var later error
	err := p.tx(ctx, func(tx *pgTx) error {
		tx.exec(ctx, insert, 1, "a")
		tx.exec(ctx, "SELECT 1/0")
		_, later = tx.exec(ctx, insert, 2, "b")
		return nil
	})
	if !errors.Is(err, errPgTxAborted) || pgErrorCode(later) != "25P02" || count() != 0 {
		t.Errorf("a transaction with a failed statement: %v, the statement after it %v, %d rows", err, later, count())
	}

	// The COMMIT itself fails, on a rule that is checked only then.
	if _, err := p.exec(ctx, insert, 1, "same"); err != nil {
		t.Fatal(err)
	}
	err = p.tx(ctx, func(tx *pgTx) error {
		_, err := tx.exec(ctx, insert, 2, "same")
		return err
	})
	if pgErrorCode(err) != "23505" || count() != 1 {
		t.Errorf("a transaction whose COMMIT fails: %v, %d rows", err, count())
	}

	// The caller gives up in the middle, thirty times: each time nothing
	// is stored and the next request finds the connection outside any
	// transaction.
	for i := range 30 {
		short, cancel := context.WithTimeout(ctx, time.Duration(20+i*3)*time.Millisecond)
		err := p.tx(short, func(tx *pgTx) error {
			if _, err := tx.exec(short, insert, 100+i, fmt.Sprint("gone", i)); err != nil {
				return err
			}
			_, err := tx.exec(short, "SELECT pg_sleep(5)")
			return err
		})
		cancel()
		if err == nil {
			t.Errorf("round %d: a transaction that was given up on reported success", i)
		}
		if n := count(); n != 1 {
			t.Fatalf("round %d: %d rows after a transaction that was given up on", i, n)
		}
	}
	// It gives up after the last statement and before the COMMIT.
	short, cancel := context.WithCancel(ctx)
	err = p.tx(short, func(tx *pgTx) error {
		_, err := tx.exec(short, insert, 200, "late")
		cancel()
		return err
	})
	if !errors.Is(err, context.Canceled) || count() != 1 {
		t.Errorf("a transaction given up on before its COMMIT: %v, %d rows", err, count())
	}
	// The function panics.
	func() {
		defer func() { recover() }()
		p.tx(ctx, func(tx *pgTx) error {
			tx.exec(ctx, insert, 300, "panic")
			panic("oops")
		})
	}()
	if count() != 1 {
		t.Errorf("%d rows after a transaction that panicked", count())
	}
	// The pool is asked from inside a transaction that holds its only
	// connection: that waits as long as the caller does and no longer.
	short, cancel = context.WithTimeout(ctx, 300*time.Millisecond)
	start := time.Now()
	err = p.tx(short, func(tx *pgTx) error {
		_, err := p.exec(short, "SELECT 1")
		return err
	})
	cancel()
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 5*time.Second || count() != 1 {
		t.Errorf("the pool asked from inside its only transaction: %v after %s", err, time.Since(start))
	}
}

func pgReviewGivingUp(t *testing.T, admin *pgConfig) {
	ctx, done := context.WithTimeout(context.Background(), 5*time.Minute)
	defer done()
	p := newPgPool(admin, 2)
	defer p.close()
	// A request to stop a statement that lands late would stop the next
	// one on that connection: the next one always succeeds.
	for i := range 150 {
		short, cancel := context.WithTimeout(ctx, time.Duration(1+i%40)*time.Millisecond)
		start := time.Now()
		_, err := p.exec(short, "SELECT pg_sleep(10)")
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 4*time.Second {
			t.Errorf("round %d: a statement given up on: %v after %s", i, err, time.Since(start))
		}
		var got int
		if err := p.queryRow(ctx, "SELECT $1::int", i).scan(&got); err != nil || got != i {
			t.Fatalf("round %d: the statement after one that was given up on: %d %v", i, got, err)
		}
	}
	// Given up on while the rows are on their way: all of them or an
	// error, and the next answer is the next question's.
	whole := 0
	for i := range 60 {
		short, cancel := context.WithTimeout(ctx, time.Duration(1+i*2)*time.Millisecond)
		rows, err := p.query(short, "SELECT repeat('x', 500) FROM generate_series(1, 60000)")
		cancel()
		if err == nil {
			whole++
			if rows.count() != 60000 {
				t.Fatalf("round %d: %d of 60000 rows were handed over as the whole result", i, rows.count())
			}
		}
		var got int
		if err := p.queryRow(ctx, "SELECT $1::int", i).scan(&got); err != nil || got != i {
			t.Fatalf("round %d: the statement after a result that was given up on: %d %v", i, got, err)
		}
	}
	t.Logf("%d of 60 large results arrived whole before their caller gave up", whole)
}

// TestPgLiveSoak is many goroutines doing mixed work on a small pool while
// connections are ended and statements stopped from another session and
// the server is restarted and killed. At its end every row is accounted
// for: what the client was told was stored is there, what it was told
// failed is not, a transaction is there whole or not at all, and no answer
// ever went to the wrong question.
func TestPgLiveSoak(t *testing.T) {
	admin := pgLiveConfig(t)
	length := 20 * time.Second
	if v := os.Getenv("PATCHBREECH_PG_TEST_SOAK"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			t.Fatalf("PATCHBREECH_PG_TEST_SOAK: %v", err)
		}
		length = d
	}
	restart, crash := os.Getenv("PATCHBREECH_PG_TEST_RESTART"), os.Getenv("PATCHBREECH_PG_TEST_CRASH")
	if restart == "" {
		t.Skip("CANNOT RUN: no command to restart the server with. Run tests/postgres.sh, or set PATCHBREECH_PG_TEST_RESTART")
	}
	// Once with every connection checked before each use, once with a
	// connection trusted for a while after its last use.
	for _, rest := range []time.Duration{0, 3 * time.Second} {
		t.Run(fmt.Sprint("connections checked after a rest of ", rest), func(t *testing.T) {
			pgSoak(t, admin, length/2, rest, restart, crash)
		})
	}
}

const (
	pgSoakStored = iota + 1
	pgSoakNotStored
	pgSoakUnknown
)

// pgSoakAdmin waits for the server and returns a connection to it.
func pgSoakAdmin(t *testing.T, admin *pgConfig) *pgConn {
	t.Helper()
	var err error
	for deadline := time.Now().Add(90 * time.Second); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		var c *pgConn
		c, err = pgConnect(ctx, admin)
		cancel()
		if err == nil {
			return c
		}
	}
	t.Fatalf("the server did not come back: %v", err)
	return nil
}

func pgSoak(t *testing.T, admin *pgConfig, length, rest time.Duration, restart, crash string) {
	const workers, max = 24, 6
	run := fmt.Sprintf("r%d", time.Now().UnixNano())
	cfg := pgLiveAs(admin, func(c *pgConfig) { c.appName, c.connectTimeout = "pbr-soak-"+run, 5*time.Second })
	bg := context.Background()

	a := pgSoakAdmin(t, admin)
	if err := a.execScript(bg, "the soak's tables", `
CREATE TABLE IF NOT EXISTS pbr_soak (id text PRIMARY KEY, run text NOT NULL, worker int NOT NULL, batch text NOT NULL, payload bytea NOT NULL, doc jsonb NOT NULL, at timestamptz NOT NULL);
CREATE TABLE IF NOT EXISTS pbr_ledger (run text, worker int, total int8 NOT NULL, PRIMARY KEY (run, worker));`); err != nil {
		t.Fatal(err)
	}
	for w := range workers {
		if _, err := a.exec(bg, "INSERT INTO pbr_ledger (run, worker, total) VALUES ($1, $2, 0)", run, w); err != nil {
			t.Fatal(err)
		}
	}
	a.close()
	routines := runtime.NumGoroutine()

	p := newPgPool(cfg, max)
	p.checkAfter = rest
	var (
		mu      sync.Mutex
		fates   = map[string]int{}      // a row's id to what the client was told
		batches = map[string][]string{} // a transaction's rows
		told    [4]atomic.Int64
		echoes  atomic.Int64
		events  []string
	)
	fate := func(err error) int {
		switch {
		case err == nil:
			return pgSoakStored
		case errors.Is(err, errPgConnLost), errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
			return pgSoakUnknown
		}
		return pgSoakNotStored
	}
	note := func(f int, ids ...string) {
		mu.Lock()
		defer mu.Unlock()
		for _, id := range ids {
			fates[id] = f
		}
		if len(ids) > 1 {
			batches[ids[0]] = ids
		}
		told[f].Add(int64(len(ids)))
	}
	const insert = "INSERT INTO pbr_soak (id, run, worker, batch, payload, doc, at) VALUES ($1, $2, $3, $4, $5, $6, $7)"
	blob := func(rnd *mrand.Rand, usual, rare int) ([]byte, json.RawMessage) {
		size := rnd.Intn(usual)
		if rnd.Intn(40) == 0 {
			size = rare
		}
		b := make([]byte, size)
		rnd.Read(b)
		sum := sha256.Sum256(b)
		return b, json.RawMessage(`{"sum":"` + hex.EncodeToString(sum[:]) + `"}`)
	}

	end := time.Now().Add(length)
	var wg sync.WaitGroup
	for w := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rnd := mrand.New(mrand.NewSource(int64(w) + 1))
			for seq := 0; time.Now().Before(end); seq++ {
				ctx, cancel := context.WithTimeout(bg, 8*time.Second)
				id := fmt.Sprintf("%s-w%d-s%d", run, w, seq)
				var err error
				switch rnd.Intn(10) {
				case 0, 1, 2: // one row
					payload, doc := blob(rnd, 3000, 1<<20)
					_, err = p.exec(ctx, insert, id, run, w, "", payload, doc, time.Now())
					note(fate(err), id)
				case 3, 4: // three rows and the ledger, together or not at all
					ids := []string{id, id + "-b", id + "-c"}
					reached := false
					err = p.tx(ctx, func(tx *pgTx) error {
						for _, row := range ids {
							payload, doc := blob(rnd, 500, 100000)
							if _, err := tx.exec(ctx, insert, row, run, w, id, payload, doc, time.Now()); err != nil {
								return err
							}
						}
						if _, err := tx.exec(ctx, "UPDATE pbr_ledger SET total = total + $1 WHERE run = $2 AND worker = $3", len(ids), run, w); err != nil {
							return err
						}
						reached = true
						return nil
					})
					f := fate(err)
					if !reached { // it never came to the COMMIT
						f = pgSoakNotStored
					}
					note(f, ids...)
				case 5, 6, 7: // an answer that has to be this question's
					n := rnd.Int63()
					payload, _ := blob(rnd, 4000, 2<<20)
					var gotID string
					var gotN int64
					var gotPayload []byte
					err = p.queryRow(ctx, "SELECT $1::text, $2::int8, $3::bytea", id, n, payload).scan(&gotID, &gotN, &gotPayload)
					if err == nil {
						echoes.Add(1)
						if gotID != id || gotN != n || !bytes.Equal(gotPayload, payload) {
							t.Errorf("the question %s was answered with %s, %d and %d bytes", id, gotID, gotN, len(gotPayload))
						}
					}
				case 8: // a caller that gives up
					short, stop := context.WithTimeout(ctx, time.Duration(1+rnd.Intn(60))*time.Millisecond)
					var got string
					err = p.queryRow(short, "SELECT $1::text FROM pg_sleep(0.2)", id).scan(&got)
					stop()
					if err == nil && got != id {
						t.Errorf("the question %s was answered with %s", id, got)
					}
				case 9: // one of this worker's own rows
					var worker int
					err = p.queryRow(ctx, "SELECT worker FROM pbr_soak WHERE run = $1 AND worker = $2 LIMIT 1", run, w).scan(&worker)
					if err == nil && worker != w {
						t.Errorf("worker %d was given a row of worker %d", w, worker)
					}
				}
				cancel()
				if err != nil {
					time.Sleep(20 * time.Millisecond)
				}
			}
		}()
	}

	// The trouble, from outside the pool.
	quiet := make(chan struct{})
	troubleDone := make(chan struct{})
	go func() {
		defer close(troubleDone)
		rnd := mrand.New(mrand.NewSource(99))
		shell := func(what, command string) {
			out, err := exec.Command("sh", "-c", command).CombinedOutput()
			if err != nil {
				t.Errorf("%s: %v: %s", what, err, out)
			}
			events = append(events, what)
		}
		for i := 0; ; i++ {
			select {
			case <-quiet:
				return
			case <-time.After(time.Duration(1200+rnd.Intn(1500)) * time.Millisecond):
			}
			switch {
			case i%9 == 4:
				shell("restart", restart)
			case i%9 == 8 && crash != "":
				shell("kill", crash)
			default:
				ctx, cancel := context.WithTimeout(bg, 5*time.Second)
				if c, err := pgConnect(ctx, admin); err == nil {
					function := "pg_terminate_backend"
					if i%3 == 0 {
						function = "pg_cancel_backend"
					}
					var hit, open int
					if err := c.queryRow(ctx, "SELECT count("+function+"(pid)) FROM (SELECT pid FROM pg_stat_activity WHERE application_name = $1 ORDER BY random() LIMIT $2) AS picked", cfg.appName, 1+rnd.Intn(max)).scan(&hit); err != nil {
						t.Errorf("%s: %v", function, err)
					}
					if err := c.queryRow(ctx, "SELECT count(*) FROM pg_stat_activity WHERE application_name = $1", cfg.appName).scan(&open); err != nil {
						t.Errorf("counting the pool's connections: %v", err)
					}
					if open > 2*max {
						t.Errorf("%d connections are open to the server from a pool of %d", open, max)
					}
					events = append(events, fmt.Sprint(function, " ", hit))
					c.close()
				}
				cancel()
			}
		}
	}()

	wg.Wait()
	close(quiet)
	<-troubleDone

	// The pool works again by itself once the server is back.
	a = pgSoakAdmin(t, admin)
	defer a.close()
	var one int
	var err error
	for deadline := time.Now().Add(60 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		ctx, cancel := context.WithTimeout(bg, 5*time.Second)
		err = p.queryRow(ctx, "SELECT 1").scan(&one)
		cancel()
		if err == nil {
			break
		}
	}
	if err != nil {
		t.Errorf("the pool after the soak: %v", err)
	}
	if len(p.slots) != 0 {
		t.Errorf("%d places in the pool were never given back", len(p.slots))
	}
	open := max + 1
	for deadline := time.Now().Add(10 * time.Second); open > max && time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		err = a.queryRow(bg, "SELECT count(*) FROM pg_stat_activity WHERE application_name = $1", cfg.appName).scan(&open)
	}
	if err != nil || open > max {
		t.Errorf("%d connections are open to the server from a pool of %d (%v)", open, max, err)
	}

	// Every row accounted for.
	rows, err := a.query(bg, "SELECT id, worker, batch <> '', encode(sha256(payload), 'hex') = doc->>'sum' FROM pbr_soak WHERE run = $1", run)
	if err != nil {
		t.Fatal(err)
	}
	present := map[string]bool{}
	inBatches := map[int]int64{}
	for rows.next() {
		var id string
		var worker int
		var batched, intact bool
		if err := rows.scan(&id, &worker, &batched, &intact); err != nil {
			t.Fatal(err)
		}
		present[id] = true
		if batched {
			inBatches[worker]++
		}
		if !intact {
			t.Errorf("the row %s does not hold the bytes it was given", id)
		}
		if fates[id] == 0 {
			t.Errorf("the row %s is in the table and nobody stored it", id)
		}
	}
	unknownThere := 0
	for id, f := range fates {
		switch {
		case f == pgSoakStored && !present[id]:
			t.Errorf("the row %s is missing, and the client was told it was stored", id)
		case f == pgSoakNotStored && present[id]:
			t.Errorf("the row %s is there, and the client was told it had failed", id)
		case f == pgSoakUnknown && present[id]:
			unknownThere++
		}
	}
	for batch, ids := range batches {
		there := 0
		for _, id := range ids {
			if present[id] {
				there++
			}
		}
		if there != 0 && there != len(ids) {
			t.Errorf("the transaction %s is there in part: %d of its %d rows", batch, there, len(ids))
		}
	}
	ledger, err := a.query(bg, "SELECT worker, total FROM pbr_ledger WHERE run = $1", run)
	if err != nil {
		t.Fatal(err)
	}
	for ledger.next() {
		var worker int
		var total int64
		if err := ledger.scan(&worker, &total); err != nil {
			t.Fatal(err)
		}
		if total != inBatches[worker] {
			t.Errorf("worker %d's ledger says %d rows and %d are there", worker, total, inBatches[worker])
		}
	}
	if ledger.count() != workers {
		t.Errorf("%d ledger rows, want %d", ledger.count(), workers)
	}

	p.close()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		a.queryRow(bg, "SELECT count(*) FROM pg_stat_activity WHERE application_name = $1", cfg.appName).scan(&open)
		if open == 0 && runtime.NumGoroutine() <= routines {
			break
		}
	}
	if open != 0 || runtime.NumGoroutine() > routines {
		t.Errorf("after the pool was closed %d connections are open and %d goroutines run where %d did before", open, runtime.NumGoroutine(), routines)
	}
	if told[pgSoakStored].Load() == 0 || echoes.Load() == 0 || len(events) == 0 {
		t.Errorf("the soak did too little to prove anything: %d rows stored, %d answers, %d events", told[pgSoakStored].Load(), echoes.Load(), len(events))
	}
	t.Logf("%s: %d rows stored, %d refused, %d unknown of which %d were stored; %d answers matched their questions; %s",
		length, told[pgSoakStored].Load(), told[pgSoakNotStored].Load(), told[pgSoakUnknown].Load(), unknownThere, echoes.Load(), strings.Join(events, ", "))
}

// TestPgLiveStall freezes the server, which is what a network that has
// stopped carrying anything looks like from here: nothing is refused and
// nothing is answered. Whoever asks with a deadline is let go close to it,
// and the pool serves again once the server thaws.
func TestPgLiveStall(t *testing.T) {
	admin := pgLiveConfig(t)
	freeze, thaw := os.Getenv("PATCHBREECH_PG_TEST_FREEZE"), os.Getenv("PATCHBREECH_PG_TEST_THAW")
	if freeze == "" || thaw == "" {
		t.Skip("CANNOT RUN: no commands to freeze and thaw the server with. Run tests/postgres.sh, or set PATCHBREECH_PG_TEST_FREEZE and PATCHBREECH_PG_TEST_THAW")
	}
	shell := func(command string) {
		t.Helper()
		if out, err := exec.Command("sh", "-c", command).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v: %s", command, err, out)
		}
	}
	bg := context.Background()
	cfg := pgLiveAs(admin, func(c *pgConfig) { c.connectTimeout = 2 * time.Second })
	p := newPgPool(cfg, 4)
	defer p.close()
	var held []*pgConn
	for range 4 {
		c, err := p.acquire(bg)
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, c)
	}
	for _, c := range held[1:] {
		p.release(c)
	}

	// A statement is on its way when the server freezes.
	running := make(chan error, 1)
	started := time.Now()
	go func() {
		ctx, cancel := context.WithTimeout(bg, 2*time.Second)
		defer cancel()
		_, err := held[0].exec(ctx, "SELECT pg_sleep(1)")
		running <- err
	}()
	time.Sleep(200 * time.Millisecond)
	shell(freeze)
	thawed := false
	defer func() {
		if !thawed {
			exec.Command("sh", "-c", thaw).Run()
		}
	}()

	// A request with a short deadline, with three connections resting that
	// will never answer their check.
	ctx, cancel := context.WithTimeout(bg, 300*time.Millisecond)
	start := time.Now()
	_, err := p.exec(ctx, "SELECT 1")
	cancel()
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 2*time.Second {
		t.Errorf("a request with 300ms to wait, of a frozen server: %v after %s", err, time.Since(start).Round(time.Millisecond))
	}
	// A request that can wait a minute is refused once the check of one
	// resting connection has gone unanswered for the grace period, which
	// closes the other, and a new connection for the connect timeout.
	ctx, cancel = context.WithTimeout(bg, time.Minute)
	start = time.Now()
	_, err = p.exec(ctx, "SELECT 1")
	cancel()
	if err == nil || time.Since(start) > pgCancelGrace+cfg.connectTimeout+2*time.Second {
		t.Errorf("a request with a minute to wait, of a frozen server: %v after %s", err, time.Since(start).Round(time.Millisecond))
	}
	// The statement that was running: let go at its deadline and the grace
	// period after it, with its connection closed.
	err = <-running
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(started) > 2*time.Second+pgCancelGrace+3*time.Second || !held[0].isClosed() {
		t.Errorf("the statement that was running when the server froze: %v after %s, closed=%v", err, time.Since(started).Round(time.Millisecond), held[0].isClosed())
	}
	p.release(held[0])

	shell(thaw)
	thawed = true
	var one int
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		ctx, cancel := context.WithTimeout(bg, 3*time.Second)
		err = p.queryRow(ctx, "SELECT 1").scan(&one)
		cancel()
		if err == nil {
			break
		}
	}
	if err != nil || len(p.slots) != 0 {
		t.Errorf("the pool after the server thawed: %v, %d places still taken", err, len(p.slots))
	}
}
