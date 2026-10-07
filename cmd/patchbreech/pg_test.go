// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

// Tests of the PostgreSQL client that need no PostgreSQL: the bytes of each
// message, the sign-in arithmetic against the example in RFC 7677, the
// conversion of values, and how a connection behaves towards a pretend
// server on a loopback port that says exactly what each test needs said.
// What only a real server can prove is in pg_live_test.go.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"time"
)

func TestPgMessagesSent(t *testing.T) {
	if got, want := pgSSLRequest(), []byte{0, 0, 0, 8, 0x04, 0xd2, 0x16, 0x2f}; !bytes.Equal(got, want) {
		t.Errorf("SSLRequest = % x, want % x", got, want)
	}
	if got, want := pgCancelRequest(0x01020304, []byte{5, 6, 7, 8}), []byte{0, 0, 0, 16, 0x04, 0xd2, 0x16, 0x2e, 1, 2, 3, 4, 5, 6, 7, 8}; !bytes.Equal(got, want) {
		t.Errorf("CancelRequest = % x, want % x", got, want)
	}
	got, err := pgStartupMessage([][2]string{{"user", "bo"}})
	want := append([]byte{0, 0, 0, 17, 0, 3, 0, 0}, "user\x00bo\x00\x00"...)
	if err != nil || !bytes.Equal(got, want) {
		t.Errorf("StartupMessage = % x (%v), want % x", got, err, want)
	}
	if got, want := pgTerminate(), []byte{'X', 0, 0, 0, 4}; !bytes.Equal(got, want) {
		t.Errorf("Terminate = % x, want % x", got, want)
	}
	if got, want := pgSASLInitialResponse("M", []byte("ab")), append([]byte{'p', 0, 0, 0, 12}, "M\x00\x00\x00\x00\x02ab"...); !bytes.Equal(got, want) {
		t.Errorf("SASLInitialResponse = % x, want % x", got, want)
	}
	if got, want := pgCopyFail("no", true), append([]byte{'f', 0, 0, 0, 7}, "no\x00S\x00\x00\x00\x04"...); !bytes.Equal(got, want) {
		t.Errorf("CopyFail and Sync = % x, want % x", got, want)
	}

	got, err = pgExtendedQuery("SELECT $1", []pgParam{{data: []byte("a")}, {null: true}, {data: []byte{0, 1}, binary: true}})
	if err != nil {
		t.Fatal(err)
	}
	want = nil
	want = append(want, 'P', 0, 0, 0, 29, 0)
	want = append(want, "SELECT $1\x00"...)
	want = append(want, 0, 3, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 17) // three types: the server's choice twice, then bytea
	want = append(want, 'B', 0, 0, 0, 33, 0, 0)
	want = append(want, 0, 3, 0, 0, 0, 0, 0, 1) // three format codes: text, text, binary
	want = append(want, 0, 3)                   // three values
	want = append(want, 0, 0, 0, 1, 'a')
	want = append(want, 0xff, 0xff, 0xff, 0xff) // NULL
	want = append(want, 0, 0, 0, 2, 0, 1)
	want = append(want, 0, 0) // results in text
	want = append(want, 'D', 0, 0, 0, 6, 'P', 0)
	want = append(want, 'E', 0, 0, 0, 9, 0, 0, 0, 0, 0)
	want = append(want, 'S', 0, 0, 0, 4)
	if !bytes.Equal(got, want) {
		t.Errorf("extended query =\n% x, want\n% x", got, want)
	}

	if _, err := pgExtendedQuery("SELECT 1\x00; DROP TABLE x", nil); err == nil {
		t.Error("a statement with a zero byte in it was accepted")
	}
	if _, err := pgSimpleQuery("SELECT 1\x00"); err == nil {
		t.Error("a file of statements with a zero byte in it was accepted")
	}
	if _, err := pgExtendedQuery("SELECT 1", make([]pgParam, 65536)); err == nil {
		t.Error("65536 values were accepted")
	}
}

func TestPgMessagesRead(t *testing.T) {
	stream := []byte{'Z', 0, 0, 0, 5, 'I', 'C', 0, 0, 0, 13}
	stream = append(stream, "SELECT 1\x00"...)
	stream = append(stream, '1', 0, 0, 0, 4)
	// One byte at a time: a message must not depend on arriving whole.
	r := bufio.NewReader(iotest.OneByteReader(bytes.NewReader(stream)))
	for i, want := range []struct {
		kind byte
		body string
	}{{'Z', "I"}, {'C', "SELECT 1\x00"}, {'1', ""}} {
		kind, body, err := pgReadMessage(r)
		if err != nil || kind != want.kind || string(body) != want.body {
			t.Errorf("message %d = %q %q (%v), want %q %q", i, kind, body, err, want.kind, want.body)
		}
	}
	if _, _, err := pgReadMessage(r); err != io.EOF {
		t.Errorf("at the end of the stream: %v, want io.EOF", err)
	}
	for name, in := range map[string][]byte{
		"a length below four":      {'Z', 0, 0, 0, 3},
		"a length over a gigabyte": {'D', 0x40, 0, 0, 5},
	} {
		if _, _, err := pgReadMessage(bufio.NewReader(bytes.NewReader(in))); !errors.Is(err, errPgProtocol) {
			t.Errorf("%s: %v, want errPgProtocol", name, err)
		}
	}
	if _, _, err := pgReadMessage(bufio.NewReader(bytes.NewReader([]byte{'D', 0, 0, 0, 9, 1, 2}))); err != io.ErrUnexpectedEOF {
		t.Errorf("a message cut short: %v, want io.ErrUnexpectedEOF", err)
	}

	e := pgParseError([]byte("SFEHLER\x00VERROR\x00C23505\x00Mduplicate key\x00DKey (id)=(1) already exists.\x00P17\x00nthings_pkey\x00tthings\x00?future\x00\x00"))
	if e.Severity != "ERROR" || e.Code != "23505" || e.Message != "duplicate key" || e.Detail != "Key (id)=(1) already exists." || e.Position != 17 || e.Constraint != "things_pkey" || e.Table != "things" {
		t.Errorf("error fields read as %+v", e)
	}
	if got, want := e.Error(), "duplicate key. Key (id)=(1) already exists. [PostgreSQL error 23505]"; got != want {
		t.Errorf("error text %q, want %q", got, want)
	}
	if pgErrorCode(fmt.Errorf("wrapped: %w", e)) != "23505" || pgErrorCode(io.EOF) != "" {
		t.Error("pgErrorCode does not find the SQLSTATE through a wrapped error, or finds one where there is none")
	}

	desc := []byte{0, 2}
	desc = append(desc, "id\x00"...)
	desc = append(desc, 0, 0, 0, 0, 0, 0, 0, 0, 0, 23, 0, 4, 0xff, 0xff, 0xff, 0xff, 0, 0)
	desc = append(desc, "name\x00"...)
	desc = append(desc, 0, 0, 0, 0, 0, 0, 0, 0, 0, 25, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0, 0)
	cols, err := pgParseRowDescription(desc)
	if err != nil || len(cols) != 2 || cols[0] != (pgColumn{"id", 23}) || cols[1] != (pgColumn{"name", 25}) {
		t.Errorf("row description read as %+v (%v)", cols, err)
	}
	if _, err := pgParseRowDescription(desc[:len(desc)-3]); !errors.Is(err, errPgProtocol) {
		t.Errorf("a row description cut short: %v", err)
	}

	row, err := pgParseDataRow([]byte{0, 3, 0, 0, 0, 2, 'h', 'i', 0xff, 0xff, 0xff, 0xff, 0, 0, 0, 0}, 3)
	if err != nil || string(row[0]) != "hi" || row[1] != nil || row[2] == nil || len(row[2]) != 0 {
		t.Errorf("row read as %q (%v): want a value, NULL, and an empty value that is not NULL", row, err)
	}
	if _, err := pgParseDataRow([]byte{0, 1, 0, 0, 0, 9, 'x'}, 1); !errors.Is(err, errPgProtocol) {
		t.Errorf("a row cut short: %v", err)
	}
	if _, err := pgParseDataRow([]byte{0, 1, 0, 0, 0, 0}, 2); !errors.Is(err, errPgProtocol) {
		t.Errorf("a row of the wrong width: %v", err)
	}

	for tag, want := range map[string]int64{"INSERT 0 3": 3, "UPDATE 12": 12, "SELECT 0": 0, "CREATE TABLE": 0, "BEGIN": 0} {
		if got, n := pgCommandTag([]byte(tag + "\x00")); got != tag || n != want {
			t.Errorf("command tag %q read as %q with %d rows, want %d", tag, got, n, want)
		}
	}
	if pgLineOf("a\nb\nc", 5) != 3 || pgLineOf("a\nb\nc", 1) != 1 || pgLineOf("é\nb", 3) != 2 {
		t.Error("pgLineOf does not count lines by characters")
	}
}

// The example exchange of RFC 7677, section 3: user "user", password
// "pencil".
func TestPgScramRFC7677(t *testing.T) {
	s, err := newPgScram("user", "pencil", "rOprNGfwEbeRWgbNEkqO")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(s.first()), "n,,n=user,r=rOprNGfwEbeRWgbNEkqO"; got != want {
		t.Fatalf("client-first-message %q, want %q", got, want)
	}
	serverFirst := "r=rOprNGfwEbeRWgbNEkqO%hvYDpWUa2RaTCAfuxFIlj)hNlF$k0,s=W22ZaJ0SNY7soEsUEjb6gQ==,i=4096"
	final, err := s.final(context.Background(), []byte(serverFirst))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(final), "c=biws,r=rOprNGfwEbeRWgbNEkqO%hvYDpWUa2RaTCAfuxFIlj)hNlF$k0,p=dHzbZapWIk4jUhN+Ute9ytag9zjfMHgsqmmiz7AndVQ="; got != want {
		t.Fatalf("client-final-message\n%q, want\n%q", got, want)
	}
	if err := s.verify([]byte("v=6rriTRBi23WpRR/wtup+mMhUZUn/dB5nLTJRsjl95G4=")); err != nil {
		t.Errorf("the RFC's server signature was refused: %v", err)
	}
	if err := s.verify([]byte("v=6rriTRBi23WpRR/wtup+mMhUZUn/dB5nLTJRsjl85G4=")); err == nil {
		t.Error("a wrong server signature was accepted")
	}
	if err := s.verify([]byte("e=invalid-proof")); err == nil || !strings.Contains(err.Error(), "invalid-proof") {
		t.Errorf("the server's refusal was read as %v", err)
	}

	for name, first := range map[string]string{
		"a nonce that does not continue the client's": "r=somebodyElse,s=W22ZaJ0SNY7soEsUEjb6gQ==,i=4096",
		"a nonce the server added nothing to":         "r=rOprNGfwEbeRWgbNEkqO,s=W22ZaJ0SNY7soEsUEjb6gQ==,i=4096",
		"no iteration count":                          "r=rOprNGfwEbeRWgbNEkqOx,s=W22ZaJ0SNY7soEsUEjb6gQ==",
		"an iteration count of zero":                  "r=rOprNGfwEbeRWgbNEkqOx,s=W22ZaJ0SNY7soEsUEjb6gQ==,i=0",
		"a salt that is not base64":                   "r=rOprNGfwEbeRWgbNEkqOx,s=***,i=4096",
		"a mandatory extension":                       "m=x,r=rOprNGfwEbeRWgbNEkqOx,s=W22ZaJ0SNY7soEsUEjb6gQ==,i=4096",
	} {
		s, _ := newPgScram("user", "pencil", "rOprNGfwEbeRWgbNEkqO")
		if _, err := s.final(context.Background(), []byte(first)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	fresh, _ := newPgScram("", "pencil", "")
	if err := fresh.verify([]byte("v=6rriTRBi23WpRR/wtup+mMhUZUn/dB5nLTJRsjl95G4=")); err == nil {
		t.Error("a server signature was accepted before the sign-in began")
	}
	a, _ := newPgScram("a=b,c", "x", "")
	b, _ := newPgScram("", "x", "")
	if !strings.HasPrefix(a.firstBare, "n=a=3Db=2Cc,r=") || a.nonce == b.nonce || len(a.nonce) < 20 {
		t.Errorf("the user's name is not escaped or the nonce is not random: %q, %q", a.firstBare, b.firstBare)
	}

	// The server names the number of rounds: the work stops when nobody waits.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := pgScramHi(ctx, []byte("p"), []byte("s"), 1<<30); !errors.Is(err, context.Canceled) {
		t.Errorf("a billion rounds with nobody waiting: %v", err)
	}
}

func TestPgAddress(t *testing.T) {
	cfg, err := pgParseAddress("postgres://bo:s%40cret%2F1@db.example.com:6543/inventory?sslmode=require&connect_timeout=3&application_name=test")
	if err != nil {
		t.Fatal(err)
	}
	want := pgConfig{host: "db.example.com", port: "6543", user: "bo", password: "s@cret/1", database: "inventory", sslMode: "require", connectTimeout: 3 * time.Second, appName: "test"}
	if *cfg != want {
		t.Errorf("read as %#v", *cfg)
	}
	cfg, err = pgParseAddress("postgresql://bo@[2001:db8::1]")
	if err != nil || cfg.host != "2001:db8::1" || cfg.port != "5432" || cfg.database != "bo" || cfg.sslMode != "verify-full" || cfg.connectTimeout != 10*time.Second {
		t.Errorf("defaults read as %+v (%v)", cfg, err)
	}

	// The password is in no text made from a configuration.
	cfg, _ = pgParseAddress("postgres://bo:hunter2secret@db.example.com/inventory")
	for _, text := range []string{cfg.String(), fmt.Sprint(cfg), fmt.Sprintf("%v %+v %#v %s", cfg, cfg, cfg, cfg)} {
		if strings.Contains(text, "hunter2secret") {
			t.Errorf("the password is in %q", text)
		}
	}
	if got, want := cfg.String(), "postgres://bo@db.example.com:5432/inventory?sslmode=verify-full"; got != want {
		t.Errorf("address without password %q, want %q", got, want)
	}

	for name, address := range map[string]string{
		"another scheme":              "mysql://bo:hunter2secret@db/x",
		"no scheme":                   "bo:hunter2secret@db/x",
		"a port that is no number":    "postgres://bo:hunter2secret@db:port/x",
		"a bad percent code":          "postgres://bo:hunter2secret%zz@db/x",
		"no host":                     "postgres://bo:hunter2secret@/x",
		"no user":                     "postgres://db/x",
		"sslmode=prefer":              "postgres://bo:hunter2secret@db/x?sslmode=prefer",
		"sslmode=allow":               "postgres://bo:hunter2secret@db/x?sslmode=allow",
		"an unknown sslmode":          "postgres://bo:hunter2secret@db/x?sslmode=hunter2secret",
		"an unknown setting":          "postgres://bo:hunter2secret@db/x?sslkey=hunter2secret",
		"a connect_timeout of zero":   "postgres://bo:hunter2secret@db/x?connect_timeout=0",
		"sslrootcert without a check": "postgres://bo:hunter2secret@db/x?sslmode=require&sslrootcert=/ca.pem",
	} {
		_, err := pgParseAddress(address)
		if err == nil {
			t.Errorf("%s was accepted", name)
		} else if strings.Contains(err.Error(), "hunter2secret") {
			t.Errorf("%s: the error repeats the password: %v", name, err)
		}
	}
	if _, err := pgParseAddress("postgres://bo@db/x?sslmode=verify-full&sslrootcert=/no/such/file.pem"); err != nil {
		t.Errorf("a certificate file is read when connecting, not when the address is read: %v", err)
	}
	cfg, _ = pgParseAddress("postgres://bo@db/x?sslrootcert=/no/such/file.pem")
	if _, err := cfg.tlsConfig(); err == nil {
		t.Error("a certificate file that is not there was accepted")
	}
}

func TestPgValues(t *testing.T) {
	type role string
	moment := time.Date(2026, 10, 7, 19, 29, 13, 123456789, time.FixedZone("", 2*3600))
	text, n := "x", 7
	var nilText *string
	for i, c := range []struct {
		in     any
		want   string
		binary bool
		null   bool
	}{
		{in: "it's; DROP TABLE x", want: "it's; DROP TABLE x"},
		{in: role("admin"), want: "admin"},
		{in: 42, want: "42"},
		{in: int64(-9223372036854775808), want: "-9223372036854775808"},
		{in: uint64(18446744073709551615), want: "18446744073709551615"},
		{in: true, want: "true"},
		{in: false, want: "false"},
		{in: 1.5, want: "1.5"},
		{in: float32(0.1), want: "0.1"},
		{in: moment, want: "2026-10-07 17:29:13.123456Z"},
		{in: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), want: "2026-01-02 03:04:05Z"},
		{in: []byte{0, 0xff}, want: "\x00\xff", binary: true},
		{in: []byte{}, want: "", binary: true},
		{in: json.RawMessage(`{"a":1}`), want: `{"a":1}`},
		{in: &text, want: "x"},
		{in: &n, want: "7"},
		{in: &moment, want: "2026-10-07 17:29:13.123456Z"},
		{in: nil, null: true},
		{in: nilText, null: true},
		{in: []byte(nil), null: true},
		{in: json.RawMessage(nil), null: true},
	} {
		p, err := pgEncodeParam(c.in)
		if err != nil || string(p.data) != c.want || p.binary != c.binary || p.null != c.null {
			t.Errorf("value %d (%T %v) sent as %q binary=%v null=%v (%v), want %q binary=%v null=%v", i, c.in, c.in, p.data, p.binary, p.null, err, c.want, c.binary, c.null)
		}
	}
	for _, bad := range []any{struct{}{}, []string{"a"}, map[string]int{}, time.Second, time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC)} {
		if _, err := pgEncodeParam(bad); err == nil {
			t.Errorf("a %T was accepted as a value", bad)
		}
	}
	if _, err := pgEncodeParams([]any{1, struct{}{}}); err == nil || !strings.Contains(err.Error(), "$2") {
		t.Errorf("the error for a bad value does not say which: %v", err)
	}

	col := func(oid uint32) pgColumn { return pgColumn{Name: "c", OID: oid} }
	var (
		s   string
		i   int
		i16 int16
		u   uint32
		f   float64
		b   bool
		tm  time.Time
		raw []byte
		js  json.RawMessage
		r   role
		ps  *string
		pi  *int64
		pt  *time.Time
		v   any
	)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Error(err)
		}
	}
	must(pgScanValue(col(25), []byte("héllo"), &s))
	must(pgScanValue(col(pgOIDInt4), []byte("-12"), &i))
	must(pgScanValue(col(pgOIDInt2), []byte("300"), &i16))
	must(pgScanValue(col(pgOIDInt8), []byte("4000000000"), &u))
	must(pgScanValue(col(pgOIDFloat8), []byte("2.5"), &f))
	must(pgScanValue(col(pgOIDBool), []byte("t"), &b))
	must(pgScanValue(col(pgOIDTimestampTZ), []byte("2026-10-07 19:29:13.123456+00"), &tm))
	must(pgScanValue(col(pgOIDBytea), []byte(`\x00ff10`), &raw))
	must(pgScanValue(col(pgOIDJSONB), []byte(`{"a": 1}`), &js))
	must(pgScanValue(col(25), []byte("admin"), &r))
	if s != "héllo" || i != -12 || i16 != 300 || u != 4000000000 || f != 2.5 || !b || !tm.Equal(time.Date(2026, 10, 7, 19, 29, 13, 123456000, time.UTC)) || !bytes.Equal(raw, []byte{0, 0xff, 0x10}) || string(js) != `{"a": 1}` || r != "admin" {
		t.Errorf("read back %q %d %d %d %v %v %v % x %s %q", s, i, i16, u, f, b, tm, raw, js, r)
	}
	// JSON read into []byte is its text, and a copy: not a part of the message.
	src := []byte(`[1]`)
	must(pgScanValue(col(pgOIDJSON), src, &raw))
	src[1] = '2'
	if string(raw) != "[1]" {
		t.Errorf("JSON as bytes read back %q", raw)
	}

	// NULL.
	must(pgScanValue(col(25), nil, &ps))
	must(pgScanValue(col(pgOIDInt8), nil, &pi))
	must(pgScanValue(col(pgOIDTimestampTZ), nil, &pt))
	must(pgScanValue(col(pgOIDBytea), nil, &raw))
	must(pgScanValue(col(pgOIDJSON), nil, &js))
	must(pgScanValue(col(25), nil, &v))
	if ps != nil || pi != nil || pt != nil || raw != nil || js != nil || v != nil {
		t.Errorf("NULL read back as %v %v %v %v %v %v", ps, pi, pt, raw, js, v)
	}
	must(pgScanValue(col(25), []byte("x"), &ps))
	must(pgScanValue(col(pgOIDInt8), []byte("9"), &pi))
	must(pgScanValue(col(pgOIDTimestampTZ), []byte("2026-10-07 19:29:13+00"), &pt))
	if ps == nil || *ps != "x" || pi == nil || *pi != 9 || pt == nil || !pt.Equal(time.Date(2026, 10, 7, 19, 29, 13, 0, time.UTC)) {
		t.Errorf("values behind pointers read back as %v %v %v", ps, pi, pt)
	}
	for name, dest := range map[string]any{"a string": &s, "an int": &i, "a bool": &b, "a time": &tm} {
		if err := pgScanValue(col(25), nil, dest); err == nil || !strings.Contains(err.Error(), "NULL") {
			t.Errorf("NULL into %s: %v", name, err)
		}
	}

	// What a column is read as when the caller did not choose.
	for oid, c := range map[uint32]struct {
		text string
		want any
	}{
		pgOIDBool: {"f", false}, pgOIDInt4: {"5", int64(5)}, pgOIDFloat4: {"1.5", 1.5}, 25: {"x", "x"},
		pgOIDDate: {"2026-10-07", time.Date(2026, 10, 7, 0, 0, 0, 0, time.UTC)},
	} {
		must(pgScanValue(col(oid), []byte(c.text), &v))
		if v != c.want {
			t.Errorf("type %d read as %T %v, want %T %v", oid, v, v, c.want, c.want)
		}
	}

	for name, c := range map[string]struct {
		oid  uint32
		text string
		dest any
	}{
		"a number too large for an int16": {pgOIDInt4, "40000", &i16},
		"a negative number into a uint":   {pgOIDInt4, "-1", &u},
		"text into an int":                {25, "abc", &i},
		"a wrong boolean":                 {pgOIDBool, "maybe", &b},
		"text into a time":                {25, "2026-10-07 19:29:13+00", &tm},
		"infinity into a time":            {pgOIDTimestampTZ, "infinity", &tm},
		"a year before 1 into a time":     {pgOIDTimestampTZ, "0044-03-15 12:00:00+00 BC", &tm},
		"a time in another DateStyle":     {pgOIDTimestampTZ, "Wed 07 Oct 19:29:13 2026 UTC", &tm},
		"a bytea in escape form":          {pgOIDBytea, `abc\000`, &raw},
		"a bytea of bad hex":              {pgOIDBytea, `\xzz`, &raw},
		"into a struct":                   {25, "x", &struct{}{}},
		"into something not a pointer":    {25, "x", s},
		"into a nil pointer":              {25, "x", (*string)(nil)},
	} {
		if err := pgScanValue(col(c.oid), []byte(c.text), c.dest); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}

	for text, want := range map[string]time.Time{
		"2026-10-07 19:29:13+00":           time.Date(2026, 10, 7, 19, 29, 13, 0, time.UTC),
		"2026-10-07 19:29:13.5+05:30":      time.Date(2026, 10, 7, 13, 59, 13, 500000000, time.UTC),
		"2026-10-07 19:29:13-08":           time.Date(2026, 10, 8, 3, 29, 13, 0, time.UTC),
		"1890-01-01 00:00:00+00:19:32":     time.Date(1889, 12, 31, 23, 40, 28, 0, time.UTC),
		"2026-10-07 19:29:13.000001-00:30": time.Date(2026, 10, 7, 19, 59, 13, 1000, time.UTC),
	} {
		got, err := pgParseTime(pgOIDTimestampTZ, text)
		if err != nil || !got.Equal(want) || got.Location() != time.UTC {
			t.Errorf("%q read as %v (%v), want %v", text, got, err, want)
		}
	}
	if got, err := pgParseTime(pgOIDTimestamp, "2026-10-07 19:29:13.25"); err != nil || !got.Equal(time.Date(2026, 10, 7, 19, 29, 13, 250000000, time.UTC)) {
		t.Errorf("a timestamp without time zone read as %v (%v)", got, err)
	}
}

// What follows is a pretend server. It speaks just enough of the protocol
// for a client to connect and send statements, and each test tells it what
// to answer.

type fakePgConn struct {
	net.Conn
	r *bufio.Reader
}

// first reads a message that has no type byte: a startup, a request for TLS
// or a request to cancel. It returns its code and what follows it.
func (f *fakePgConn) first() (int32, []byte, error) {
	var head [8]byte
	if _, err := io.ReadFull(f.r, head[:]); err != nil {
		return 0, nil, err
	}
	rest := make([]byte, binary.BigEndian.Uint32(head[:4])-8)
	_, err := io.ReadFull(f.r, rest)
	return int32(binary.BigEndian.Uint32(head[4:])), rest, err
}

func (f *fakePgConn) send(kind byte, body string) {
	msg := append([]byte{kind}, binary.BigEndian.AppendUint32(nil, uint32(len(body)+4))...)
	f.Write(append(msg, body...))
}

func (f *fakePgConn) ready() { f.send('Z', "I") }

func (f *fakePgConn) fail(severity, code, message string) {
	f.send('E', "S"+severity+"\x00V"+severity+"\x00C"+code+"\x00M"+message+"\x00\x00")
}

// welcome signs the client in without asking for anything.
func (f *fakePgConn) welcome(pid int32) {
	f.send('R', "\x00\x00\x00\x00")
	f.send('S', "server_version\x0099.9\x00")
	f.send('K', string(binary.BigEndian.AppendUint32(nil, uint32(pid)))+"key!")
	f.ready()
}

// statement reads what the client sends up to its Sync and returns the SQL
// of the Parse in it: "" for a lone Sync, an error when the client is gone.
func (f *fakePgConn) statement() (string, error) {
	sql := ""
	for {
		kind, body, err := pgReadMessage(f.r)
		if err != nil {
			return "", err
		}
		switch kind {
		case 'P':
			in := pgIn{b: body}
			in.str()
			sql = in.str()
		case 'S':
			return sql, nil
		case 'X':
			return "", io.EOF
		}
	}
}

// one answers a statement with a single row of a single text column.
func (f *fakePgConn) one(value string) {
	f.send('1', "")
	f.send('2', "")
	f.send('T', "\x00\x01v\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x19\xff\xff\xff\xff\xff\xff\x00\x00")
	f.send('D', "\x00\x01"+string(binary.BigEndian.AppendUint32(nil, uint32(len(value))))+value)
	f.send('C', "SELECT 1\x00")
	f.ready()
}

// fakePg starts the pretend server and returns a configuration that reaches
// it. serve is called for each connection, with their count.
func fakePg(t *testing.T, serve func(f *fakePgConn, n int)) *pgConfig {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	var open []net.Conn
	t.Cleanup(func() {
		ln.Close()
		mu.Lock()
		for _, c := range open {
			c.Close()
		}
		mu.Unlock()
		wg.Wait()
	})
	go func() {
		for n := 1; ; n++ {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			open = append(open, c)
			mu.Unlock()
			wg.Add(1)
			go func(n int) {
				defer wg.Done()
				defer c.Close()
				serve(&fakePgConn{Conn: c, r: bufio.NewReader(c)}, n)
			}(n)
		}
	}()
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	return &pgConfig{host: host, port: port, user: "bo", password: "hunter2secret", database: "x", sslMode: "disable", connectTimeout: 5 * time.Second, appName: "test", requireAuth: "scram-sha-256,none"}
}

func TestPgSignInRefusals(t *testing.T) {
	auth := func(body string) func(f *fakePgConn) {
		return func(f *fakePgConn) { f.send('R', body) }
	}
	for name, c := range map[string]struct {
		answer func(f *fakePgConn) // what the server sends in reply to the startup message
		want   []string
	}{
		"clear text":                 {auth("\x00\x00\x00\x03"), []string{"clear text", `"password"`, "scram-sha-256"}},
		"MD5":                        {auth("\x00\x00\x00\x05salt"), []string{"MD5", "password_encryption", "scram-sha-256"}},
		"Kerberos":                   {auth("\x00\x00\x00\x02"), []string{"Kerberos", "scram-sha-256"}},
		"GSSAPI":                     {auth("\x00\x00\x00\x07"), []string{"GSSAPI", "scram-sha-256"}},
		"SSPI":                       {auth("\x00\x00\x00\x09"), []string{"SSPI", "scram-sha-256"}},
		"a method from the future":   {auth("\x00\x00\x00\x63"), []string{"number 99", "scram-sha-256"}},
		"SASL without SCRAM-SHA-256": {auth("\x00\x00\x00\x0aOAUTHBEARER\x00\x00"), []string{"OAUTHBEARER", "SCRAM-SHA-256"}},
		"a refusal":                  {func(f *fakePgConn) { f.fail("FATAL", "28P01", "password wrong") }, []string{"password wrong", "28P01"}},
		"a newer protocol only":      {func(f *fakePgConn) { f.send('v', "\x00\x03\x00\x02\x00\x00\x00\x00") }, []string{"3.0"}},
	} {
		cfg := fakePg(t, func(f *fakePgConn, _ int) {
			if _, _, err := f.first(); err == nil {
				c.answer(f)
				io.Copy(io.Discard, f)
			}
		})
		_, err := pgConnect(context.Background(), cfg)
		if err == nil {
			t.Errorf("%s: the connection was made", name)
			continue
		}
		for _, w := range c.want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: the error does not say %q: %v", name, w, err)
			}
		}
		if strings.Contains(err.Error(), "hunter2secret") {
			t.Errorf("%s: the error repeats the password: %v", name, err)
		}
		if !strings.Contains(err.Error(), "postgres://bo@127.0.0.1:") {
			t.Errorf("%s: the error does not say which server: %v", name, err)
		}
	}
}

func TestPgSignInGuards(t *testing.T) {
	// A server that asks for a password sign-in and then says "fine" without
	// finishing it has not shown that it knows the password.
	cfg := fakePg(t, func(f *fakePgConn, _ int) {
		f.first()
		f.send('R', "\x00\x00\x00\x0aSCRAM-SHA-256\x00\x00")
		pgReadMessage(f.r)
		f.welcome(1)
		io.Copy(io.Discard, f)
	})
	if _, err := pgConnect(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), "without proving") {
		t.Errorf("a server that skipped the proof: %v", err)
	}

	// No password in the address.
	cfg = fakePg(t, func(f *fakePgConn, _ int) {
		f.first()
		f.send('R', "\x00\x00\x00\x0aSCRAM-SHA-256\x00\x00")
		io.Copy(io.Discard, f)
	})
	cfg.password = ""
	if _, err := pgConnect(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), "holds none") {
		t.Errorf("a password asked for and none to give: %v", err)
	}

	// A server without TLS, asked for TLS.
	cfg = fakePg(t, func(f *fakePgConn, _ int) {
		if code, _, _ := f.first(); code == pgSSLRequestCode {
			f.Write([]byte("N"))
		}
		io.Copy(io.Discard, f)
	})
	cfg.sslMode = "require"
	if _, err := pgConnect(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), "sslmode=disable") || !strings.Contains(err.Error(), "postgresql.conf") {
		t.Errorf("a server without TLS: %v", err)
	}

	// A server that answers the request for TLS with an error message: the
	// message is from nobody in particular and is not shown.
	cfg = fakePg(t, func(f *fakePgConn, _ int) {
		f.first()
		f.fail("FATAL", "XX000", "visit evil.example")
		io.Copy(io.Discard, f)
	})
	cfg.sslMode = "require"
	if _, err := pgConnect(context.Background(), cfg); err == nil || strings.Contains(err.Error(), "evil.example") {
		t.Errorf("an error in answer to the request for TLS: %v", err)
	}

	// A server that never answers: the connect timeout ends the wait.
	cfg = fakePg(t, func(f *fakePgConn, _ int) { io.Copy(io.Discard, f) })
	cfg.connectTimeout = 200 * time.Millisecond
	start := time.Now()
	_, err := pgConnect(context.Background(), cfg)
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "connect_timeout") || time.Since(start) > 3*time.Second {
		t.Errorf("a silent server: %v after %s", err, time.Since(start))
	}
	// And so does the caller giving up first.
	cfg.connectTimeout = time.Minute
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)
	start = time.Now()
	if _, err := pgConnect(ctx, cfg); !errors.Is(err, context.Canceled) || time.Since(start) > 3*time.Second {
		t.Errorf("a silent server and a caller who gave up: %v after %s", err, time.Since(start))
	}
}

// A pretend server for the cancel tests: "slow" is answered only once a
// request to cancel arrives, in the way onCancel says.
func fakePgCancel(t *testing.T, onCancel func(f *fakePgConn), cancels *atomic.Int32) *pgConfig {
	var mu sync.Mutex
	var waiting *fakePgConn
	return fakePg(t, func(f *fakePgConn, _ int) {
		code, rest, err := f.first()
		if err != nil {
			return
		}
		if code == pgCancelRequestCode {
			if binary.BigEndian.Uint32(rest) != 4242 || string(rest[4:]) != "key!" {
				t.Errorf("the cancel request names % x, want process 4242 and its key", rest)
			}
			cancels.Add(1)
			mu.Lock()
			if waiting != nil && onCancel != nil {
				onCancel(waiting)
			}
			mu.Unlock()
			return
		}
		f.welcome(4242)
		for {
			sql, err := f.statement()
			if err != nil {
				return
			}
			if sql == "slow" {
				mu.Lock()
				waiting = f
				mu.Unlock()
				continue
			}
			f.one("quick")
		}
	})
}

func TestPgCancel(t *testing.T) {
	old := pgCancelGrace
	pgCancelGrace = 400 * time.Millisecond
	defer func() { pgCancelGrace = old }()
	short := func() (context.Context, context.CancelFunc) {
		return context.WithTimeout(context.Background(), 100*time.Millisecond)
	}
	var value string

	// The server stops the statement and says so: the caller gets the
	// context's error with the server's, and the connection goes on.
	var cancels atomic.Int32
	cfg := fakePgCancel(t, func(f *fakePgConn) {
		f.fail("ERROR", "57014", "canceling statement due to user request")
		f.ready()
	}, &cancels)
	c, err := pgConnect(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := short()
	_, err = c.query(ctx, "slow")
	cancel()
	if !errors.Is(err, context.DeadlineExceeded) || pgErrorCode(err) != "57014" || cancels.Load() != 1 {
		t.Errorf("a stopped statement: %v, %d cancel requests", err, cancels.Load())
	}
	if err := c.queryRow(context.Background(), "next").scan(&value); err != nil || value != "quick" || c.isClosed() {
		t.Errorf("the connection after a stopped statement: %q %v", value, err)
	}
	c.close()

	// The server never answers: the caller is let go after the grace
	// period and the connection is closed.
	cancels.Store(0)
	cfg = fakePgCancel(t, nil, &cancels)
	if c, err = pgConnect(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	ctx, cancel = short()
	start := time.Now()
	_, err = c.query(ctx, "slow")
	cancel()
	if !errors.Is(err, context.DeadlineExceeded) || !c.isClosed() || time.Since(start) > 3*time.Second || cancels.Load() != 1 {
		t.Errorf("a statement the server would not stop: %v after %s, closed=%v, %d cancel requests", err, time.Since(start), c.isClosed(), cancels.Load())
	}
	if _, err := c.query(context.Background(), "next"); !errors.Is(err, errPgConnClosed) {
		t.Errorf("a statement on the closed connection: %v", err)
	}

	// The statement finished just as the request to cancel went out: the
	// caller gets the result, and the connection is not used again, since
	// the request could still land on whatever came next.
	cfg = fakePgCancel(t, func(f *fakePgConn) { f.one("finished anyway") }, &cancels)
	if c, err = pgConnect(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	ctx, cancel = short()
	err = c.queryRow(ctx, "slow").scan(&value)
	cancel()
	if err != nil || value != "finished anyway" || !c.isClosed() {
		t.Errorf("a statement that finished while being cancelled: %q %v, closed=%v", value, err, c.isClosed())
	}

	// A context that has already ended sends nothing.
	cancels.Store(0)
	if c, err = pgConnect(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	ctx, cancel = context.WithCancel(context.Background())
	cancel()
	if _, err := c.query(ctx, "next"); !errors.Is(err, context.Canceled) || c.isClosed() || cancels.Load() != 0 {
		t.Errorf("a statement with a context that had ended: %v, closed=%v", err, c.isClosed())
	}
	c.close()
}

func TestPgConnectionFailures(t *testing.T) {
	// The server says why and hangs up, as it does when it is shut down.
	cfg := fakePg(t, func(f *fakePgConn, _ int) {
		f.first()
		f.welcome(1)
		f.statement()
		f.fail("FATAL", "57P01", "terminating connection due to administrator command")
	})
	c, err := pgConnect(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if v := c.serverVersion(); v != "99.9" {
		t.Errorf("server version %q", v)
	}
	_, err = c.query(context.Background(), "x")
	if !errors.Is(err, errPgConnLost) || pgErrorCode(err) != "57P01" || !c.isClosed() {
		t.Errorf("a server that hung up: %v, closed=%v", err, c.isClosed())
	}

	// The server sends a message that does not exist.
	cfg = fakePg(t, func(f *fakePgConn, _ int) {
		f.first()
		f.welcome(1)
		f.statement()
		f.send('~', "what")
		io.Copy(io.Discard, f)
	})
	if c, err = pgConnect(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if _, err = c.query(context.Background(), "x"); !errors.Is(err, errPgProtocol) || !c.isClosed() {
		t.Errorf("a message that does not exist: %v, closed=%v", err, c.isClosed())
	}

	// The server starts waiting for COPY data: it is told no, with a Sync
	// after, and the connection goes on.
	cfg = fakePg(t, func(f *fakePgConn, _ int) {
		f.first()
		f.welcome(1)
		f.statement()
		f.send('G', "\x00\x00\x00")
		kind, _, _ := pgReadMessage(f.r)
		next, _, _ := pgReadMessage(f.r)
		if kind != 'f' || next != 'S' {
			t.Errorf("in answer to COPY the client sent %q and %q, want CopyFail and Sync", kind, next)
		}
		f.fail("ERROR", "57014", "COPY from stdin failed")
		f.ready()
		f.statement()
		f.one("after")
		io.Copy(io.Discard, f)
	})
	if c, err = pgConnect(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if _, err = c.query(context.Background(), "COPY x FROM STDIN"); !errors.Is(err, errPgCopy) {
		t.Errorf("COPY: %v", err)
	}
	var value string
	if err := c.queryRow(context.Background(), "x").scan(&value); err != nil || value != "after" {
		t.Errorf("the connection after a refused COPY: %q %v", value, err)
	}
	c.close()
}

func TestPgPool(t *testing.T) {
	var opened atomic.Int32
	var mu sync.Mutex
	var conns []*fakePgConn
	cfg := fakePg(t, func(f *fakePgConn, n int) {
		f.first()
		opened.Add(1)
		mu.Lock()
		conns = append(conns, f)
		mu.Unlock()
		f.welcome(int32(n))
		for {
			sql, err := f.statement()
			if err != nil {
				return
			}
			if sql == "" { // a check
				f.ready()
				continue
			}
			time.Sleep(2 * time.Millisecond)
			f.one(sql)
		}
	})
	p := newPgPool(cfg, 3)
	defer p.close()
	ctx := context.Background()

	// Forty requests at once use three connections and no more.
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var got string
			want := fmt.Sprint("q", i)
			if err := p.queryRow(ctx, want).scan(&got); err != nil || got != want {
				t.Errorf("request %d: %q %v", i, got, err)
			}
		}()
	}
	wg.Wait()
	if n := opened.Load(); n != 3 {
		t.Errorf("%d connections were opened for a pool of 3", n)
	}

	// With all three out, a fourth request waits, and gives up when its
	// context does.
	var held []*pgConn
	for range 3 {
		c, err := p.acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, c)
	}
	short, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	_, err := p.acquire(short)
	cancel()
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "all 3 connections") {
		t.Errorf("a fourth request on a pool of 3: %v", err)
	}
	// And is served as soon as one comes back.
	got := make(chan error, 1)
	go func() {
		_, err := p.exec(ctx, "waited")
		got <- err
	}()
	time.Sleep(20 * time.Millisecond)
	p.release(held[0])
	if err := <-got; err != nil {
		t.Errorf("the request that waited: %v", err)
	}
	p.release(held[1])
	p.release(held[2])

	// The server drops every connection while they rest, as a restart
	// does. The next request finds that out by its check and is served on
	// a new connection, with no error.
	mu.Lock()
	for _, f := range conns {
		f.Close()
	}
	mu.Unlock()
	var value string
	if err := p.queryRow(ctx, "after restart").scan(&value); err != nil || value != "after restart" {
		t.Errorf("the first request after every connection was dropped: %q %v", value, err)
	}
	if n := opened.Load(); n != 4 {
		t.Errorf("%d connections opened in all, want 4", n)
	}

	// A connection that fails in use takes the resting ones with it.
	a, _ := p.acquire(ctx)
	b, _ := p.acquire(ctx)
	p.release(b)
	a.mu.Lock()
	a.fail(true)
	a.mu.Unlock()
	p.release(a)
	p.mu.Lock()
	resting := len(p.idle)
	p.mu.Unlock()
	if resting != 0 || !b.isClosed() {
		t.Errorf("after a connection failed in use, %d rest and the other is closed=%v", resting, b.isClosed())
	}

	p.close()
	if _, err := p.exec(ctx, "x"); err == nil {
		t.Error("a closed pool answered")
	}
}

func TestPgTransactionOnPretendServer(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	cfg := fakePg(t, func(f *fakePgConn, _ int) {
		f.first()
		f.welcome(1)
		status := "I"
		for {
			sql, err := f.statement()
			if err != nil {
				return
			}
			if sql == "" { // a check
				f.send('Z', status)
				continue
			}
			mu.Lock()
			seen = append(seen, sql)
			mu.Unlock()
			tag := sql
			switch sql {
			case "BEGIN":
				status = "T"
			case "COMMIT":
				if status == "E" {
					tag = "ROLLBACK"
				}
				status = "I"
			case "ROLLBACK":
				status = "I"
			case "bad":
				if status == "T" {
					status = "E"
				}
				f.fail("ERROR", "22012", "division by zero")
				f.send('Z', status)
				continue
			}
			f.send('1', "")
			f.send('2', "")
			f.send('n', "")
			f.send('C', tag+"\x00")
			f.send('Z', status)
		}
	})
	p := newPgPool(cfg, 1)
	defer p.close()
	ctx := context.Background()
	check := func(name string, err error, wantErr bool, want ...string) {
		t.Helper()
		mu.Lock()
		defer mu.Unlock()
		if (err != nil) != wantErr || strings.Join(seen, ",") != strings.Join(want, ",") {
			t.Errorf("%s: error %v, statements %v, want %v", name, err, seen, want)
		}
		seen = nil
	}

	err := p.tx(ctx, func(tx *pgTx) error { _, err := tx.exec(ctx, "a"); return err })
	check("a transaction that works", err, false, "BEGIN", "a", "COMMIT")

	err = p.tx(ctx, func(tx *pgTx) error { _, err := tx.exec(ctx, "bad"); return err })
	check("a statement fails", err, true, "BEGIN", "bad", "ROLLBACK")
	if pgErrorCode(err) != "22012" {
		t.Errorf("the statement's error did not come back: %v", err)
	}

	err = p.tx(ctx, func(tx *pgTx) error { return errors.New("changed my mind") })
	check("the function fails", err, true, "BEGIN", "ROLLBACK")

	err = p.tx(ctx, func(tx *pgTx) error { tx.exec(ctx, "bad"); return nil })
	check("a failed statement is ignored", err, true, "BEGIN", "bad", "COMMIT")
	if !errors.Is(err, errPgTxAborted) {
		t.Errorf("committing after a failed statement: %v", err)
	}

	func() {
		defer func() { recover() }()
		p.tx(ctx, func(tx *pgTx) error { panic("oops") })
	}()
	check("the function panics", nil, false, "BEGIN", "ROLLBACK")

	var kept *pgTx
	p.tx(ctx, func(tx *pgTx) error { kept = tx; return nil })
	if _, err := kept.exec(ctx, "late"); err == nil {
		t.Error("a transaction was used after it ended")
	}
	check("use after the end", nil, false, "BEGIN", "COMMIT")
}
