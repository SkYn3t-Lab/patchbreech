// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

// The PostgreSQL client against a real PostgreSQL server. tests/postgres.sh
// starts the servers and runs this; by hand it needs:
//
//	PATCHBREECH_PG_TEST_ADDRESS  a superuser's address on a throwaway server,
//	                             with sslmode=disable and the host 127.0.0.1
//	PATCHBREECH_PG_TEST_CA       the file of the authority that signed the
//	                             server's certificate, made for 127.0.0.1 only
//	PATCHBREECH_PG_TEST_RESTART  a shell command that restarts the server
//	PATCHBREECH_PG_TEST_MAJOR    the server's major version, to prove which
//	                             server answered
//
// and a server whose pg_hba.conf is the one tests/postgres.sh writes. It
// makes roles and tables whose names begin with pb and leaves them there:
// the server is thrown away.

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	mrand "math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	pgLivePassword        = "correct horse 7"
	pgLiveUnicodePassword = "pässwörd-ключ-7"
)

// pgLiveRoles makes one role for each way of signing in that the server's
// pg_hba.conf sets apart by name. It is a file of statements with fixed
// text, run the way a migration is.
const pgLiveRoles = `
DROP ROLE IF EXISTS pbscram, pbuni, pbtrust, pbtlsonly, pbmd5, pbclear;
CREATE ROLE pbscram LOGIN PASSWORD 'correct horse 7';
CREATE ROLE pbuni LOGIN PASSWORD 'pässwörd-ключ-7';
CREATE ROLE pbtrust LOGIN;
CREATE ROLE pbtlsonly LOGIN PASSWORD 'correct horse 7';
CREATE ROLE pbclear LOGIN PASSWORD 'correct horse 7';
SET password_encryption = 'md5';
CREATE ROLE pbmd5 LOGIN PASSWORD 'correct horse 7';
RESET password_encryption;
-- Settings a role can carry that would change how values read, were they
-- not fixed when the connection opens.
ALTER ROLE pbscram SET DateStyle = 'German, DMY';
ALTER ROLE pbscram SET TimeZone = 'Asia/Kolkata';
ALTER ROLE pbscram SET bytea_output = 'escape';
`

func pgLiveConfig(t *testing.T) *pgConfig {
	t.Helper()
	address := os.Getenv("PATCHBREECH_PG_TEST_ADDRESS")
	if address == "" {
		t.Skip("CANNOT RUN: no server to test against. Run tests/postgres.sh, which starts one, or set PATCHBREECH_PG_TEST_ADDRESS")
	}
	cfg, err := pgParseAddress(address)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// pgLiveAs is the configuration changed for one case.
func pgLiveAs(cfg *pgConfig, change func(c *pgConfig)) *pgConfig {
	c := *cfg
	change(&c)
	return &c
}

func pgLiveContext(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func pgLiveConnect(t *testing.T, cfg *pgConfig) *pgConn {
	t.Helper()
	c, err := pgConnect(pgLiveContext(t), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.close)
	return c
}

func TestPgLive(t *testing.T) {
	admin := pgLiveConfig(t)
	ctx := pgLiveContext(t)
	setup := pgLiveConnect(t, admin)
	if err := setup.execScript(ctx, "the test's roles", pgLiveRoles); err != nil {
		t.Fatal(err)
	}
	user := pgLiveAs(admin, func(c *pgConfig) { c.user, c.password = "pbscram", pgLivePassword })

	t.Run("sign-in", func(t *testing.T) { pgLiveSignIn(t, admin, user, setup) })
	t.Run("encryption", func(t *testing.T) { pgLiveEncryption(t, user) })
	t.Run("values", func(t *testing.T) { pgLiveValues(t, admin, user) })
	t.Run("errors", func(t *testing.T) { pgLiveErrors(t, admin) })
	t.Run("files of statements", func(t *testing.T) { pgLiveScripts(t, admin) })
	t.Run("transactions", func(t *testing.T) { pgLiveTransactions(t, admin) })
	t.Run("cancelling", func(t *testing.T) { pgLiveCancel(t, admin) })
	t.Run("pool", func(t *testing.T) { pgLivePool(t, admin) })
	t.Run("server restart", func(t *testing.T) { pgLiveRestart(t, admin) })
}

func pgLiveSignIn(t *testing.T, admin, user *pgConfig, setup *pgConn) {
	ctx := pgLiveContext(t)
	version := setup.serverVersion()
	if major := os.Getenv("PATCHBREECH_PG_TEST_MAJOR"); major == "" || !strings.HasPrefix(version, major+".") {
		t.Errorf("the server says it is version %q, and the test was told to expect major version %q", version, major)
	}
	t.Logf("server version %s", version)

	// The role's password is stored for SCRAM and the server asks for
	// SCRAM, so a sign-in that works is a SCRAM-SHA-256 sign-in.
	var stored, method string
	if err := setup.queryRow(ctx, "SELECT left(rolpassword, 14) FROM pg_authid WHERE rolname = $1", "pbscram").scan(&stored); err != nil || stored != "SCRAM-SHA-256$" {
		t.Errorf("pbscram's password is stored as %q (%v), want SCRAM-SHA-256", stored, err)
	}
	if err := setup.queryRow(ctx, "SELECT auth_method FROM pg_hba_file_rules WHERE type = 'host' AND user_name = '{all}'").scan(&method); err != nil || method != "scram-sha-256" {
		t.Errorf("the server's rule for other users is %q (%v), want scram-sha-256", method, err)
	}

	var who string
	for name, c := range map[string]struct {
		cfg  *pgConfig
		want string
	}{
		"a password, by SCRAM-SHA-256":             {user, "pbscram"},
		"a password with characters outside ASCII": {pgLiveAs(admin, func(c *pgConfig) { c.user, c.password = "pbuni", pgLiveUnicodePassword }), "pbuni"},
		"no password, where the server trusts":     {pgLiveAs(admin, func(c *pgConfig) { c.user, c.password = "pbtrust", "" }), "pbtrust"},
		"a database other than the user's name":    {pgLiveAs(user, func(c *pgConfig) { c.database = "template1" }), "pbscram"},
	} {
		conn, err := pgConnect(ctx, c.cfg)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if err := conn.queryRow(ctx, "SELECT current_user").scan(&who); err != nil || who != c.want {
			t.Errorf("%s: the server says the user is %q, want %q (%v)", name, who, c.want, err)
		}
		conn.close()
	}

	for name, c := range map[string]struct {
		cfg  *pgConfig
		code string
		say  string
	}{
		"a wrong password":                      {pgLiveAs(user, func(c *pgConfig) { c.password = "wrong-hunter2secret" }), "28P01", "pbscram"},
		"a wrong non-ASCII password":            {pgLiveAs(user, func(c *pgConfig) { c.password = "wröng-hunter2secret" }), "28P01", "outside ASCII"},
		"no password where one is due":          {pgLiveAs(user, func(c *pgConfig) { c.password = "" }), "", "holds none"},
		"a user stored as MD5":                  {pgLiveAs(user, func(c *pgConfig) { c.user = "pbmd5" }), "", "MD5"},
		"a user asked for clear text":           {pgLiveAs(user, func(c *pgConfig) { c.user = "pbclear" }), "", "clear text"},
		"a database that is not there":          {pgLiveAs(user, func(c *pgConfig) { c.database = "pbnosuch" }), "3D000", "pbnosuch"},
		"a user the server rejects without TLS": {pgLiveAs(user, func(c *pgConfig) { c.user = "pbtlsonly" }), "28000", "pbtlsonly"},
		"a port nothing listens on":             {pgLiveAs(user, func(c *pgConfig) { c.port = "1" }), "", "refused"},
	} {
		conn, err := pgConnect(ctx, c.cfg)
		if err == nil {
			conn.close()
			t.Errorf("%s: the connection was made", name)
			continue
		}
		if pgErrorCode(err) != c.code || !strings.Contains(err.Error(), c.say) {
			t.Errorf("%s: want SQLSTATE %q and the words %q: %v", name, c.code, c.say, err)
		}
		if !strings.Contains(err.Error(), "connecting to postgres://"+c.cfg.user+"@127.0.0.1:") {
			t.Errorf("%s: the error does not say where it was connecting: %v", name, err)
		}
		for _, secret := range []string{pgLivePassword, "hunter2secret", admin.password} {
			if strings.Contains(err.Error(), secret) {
				t.Errorf("%s: the error repeats a password: %v", name, err)
			}
		}
	}
}

// pgLiveOtherCA writes the certificate of an authority that signed nothing.
func pgLiveOtherCA(t *testing.T) string {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "another authority"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "other-ca.pem")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func pgLiveEncryption(t *testing.T, user *pgConfig) {
	ctx := pgLiveContext(t)
	ca := os.Getenv("PATCHBREECH_PG_TEST_CA")
	if ca == "" {
		t.Fatal("CANNOT RUN: PATCHBREECH_PG_TEST_CA is not set")
	}
	otherCA := pgLiveOtherCA(t)
	mode := func(sslMode, rootCert, host string) *pgConfig {
		return pgLiveAs(user, func(c *pgConfig) { c.sslMode, c.sslRootCert, c.host = sslMode, rootCert, host })
	}
	// The server itself says whether the connection it sees is encrypted.
	encrypted := func(c *pgConn) (on bool, version string) {
		if err := c.queryRow(ctx, "SELECT ssl, coalesce(version, '') FROM pg_stat_ssl WHERE pid = pg_backend_pid()").scan(&on, &version); err != nil {
			t.Error(err)
		}
		return on, version
	}
	for name, c := range map[string]struct {
		cfg  *pgConfig
		want bool
	}{
		"disable":     {mode("disable", "", "127.0.0.1"), false},
		"require":     {mode("require", "", "127.0.0.1"), true},
		"verify-full": {mode("verify-full", ca, "127.0.0.1"), true},
		"verify-ca":   {mode("verify-ca", ca, "127.0.0.1"), true},
		"verify-ca, by a name the certificate does not have": {mode("verify-ca", ca, "localhost"), true},
		"require, by a name the certificate does not have":   {mode("require", "", "localhost"), true},
		"require, for a user the server takes over TLS only": {pgLiveAs(mode("require", "", "127.0.0.1"), func(c *pgConfig) { c.user = "pbtlsonly" }), true},
	} {
		conn, err := pgConnect(ctx, c.cfg)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		on, version := encrypted(conn)
		if on != c.want {
			t.Errorf("%s: the server says encrypted=%v", name, on)
		}
		if on {
			t.Logf("%s: %s", name, version)
		}
		conn.close()
	}
	for name, c := range map[string]struct {
		cfg *pgConfig
		say string
	}{
		"verify-full, the authority not given":                  {mode("verify-full", "", "127.0.0.1"), "sslrootcert"},
		"verify-full, another authority":                        {mode("verify-full", otherCA, "127.0.0.1"), "sslrootcert"},
		"verify-full, by a name the certificate does not have":  {mode("verify-full", ca, "localhost"), "not for the host"},
		"verify-ca, another authority":                          {mode("verify-ca", otherCA, "127.0.0.1"), "sslrootcert"},
		"verify-full, an authority file that is not there":      {mode("verify-full", ca+".missing", "127.0.0.1"), "sslrootcert"},
		"verify-full, an authority file with no certificate in": {mode("verify-full", os.Args[0], "127.0.0.1"), "no certificate"},
	} {
		conn, err := pgConnect(ctx, c.cfg)
		if err == nil {
			conn.close()
			t.Errorf("%s: the connection was made", name)
		} else if !strings.Contains(err.Error(), c.say) {
			t.Errorf("%s: the error does not say %q: %v", name, c.say, err)
		}
	}
}

func pgLiveValues(t *testing.T, admin, user *pgConfig) {
	ctx := pgLiveContext(t)
	c := pgLiveConnect(t, admin)

	// The numbers this program knows the built-in types by are the server's.
	rows, err := c.query(ctx, "SELECT typname, oid::int8 FROM pg_type WHERE typname IN ('bool','bytea','int8','int2','int4','json','float4','float8','date','timestamp','timestamptz','jsonb')")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int64{"bool": pgOIDBool, "bytea": pgOIDBytea, "int8": pgOIDInt8, "int2": pgOIDInt2, "int4": pgOIDInt4, "json": pgOIDJSON, "float4": pgOIDFloat4, "float8": pgOIDFloat8, "date": pgOIDDate, "timestamp": pgOIDTimestamp, "timestamptz": pgOIDTimestampTZ, "jsonb": pgOIDJSONB}
	for rows.next() {
		var name string
		var oid int64
		if err := rows.scan(&name, &oid); err != nil || want[name] != oid {
			t.Errorf("type %s has the number %d on the server and %d here (%v)", name, oid, want[name], err)
		}
		delete(want, name)
	}
	if len(want) != 0 {
		t.Errorf("types the server did not list: %v", want)
	}

	if err := c.execScript(ctx, "the values table", `
		DROP TABLE IF EXISTS pb_values;
		CREATE TABLE pb_values (id int PRIMARY KEY, t text, i2 smallint, i4 integer, i8 bigint, f8 double precision,
			b boolean, ts timestamptz, raw bytea, j json, jb jsonb, n numeric(10,2), d date, tsn timestamp);
		GRANT ALL ON pb_values TO pbscram;`); err != nil {
		t.Fatal(err)
	}
	// As pbscram, whose role is set to a German date style, an Indian time
	// zone and the old bytea form: the connection overrides all three.
	u := pgLiveConnect(t, user)

	text := "it's \"quoted\" \\ back\nline two; DROP TABLE pb_values; -- ünï©ødé 日本語 \U0001F600"
	moment := time.Date(2026, 10, 7, 23, 59, 58, 123456789, time.FixedZone("", 5*3600+1800))
	every := make([]byte, 256)
	for i := range every {
		every[i] = byte(i)
	}
	doc := `{"b": [1, 2, {"c": null}],   "a": "x"}`
	insert := "INSERT INTO pb_values (id, t, i2, i4, i8, f8, b, ts, raw, j, jb, n, d, tsn) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)"
	res, err := u.exec(ctx, insert, 1, text, int16(-32768), int32(2147483647), int64(-9223372036854775808), 0.1, true, moment, every, json.RawMessage(doc), json.RawMessage(doc), "12345.67", moment, moment)
	if err != nil || res.Rows != 1 || res.Tag != "INSERT 0 1" {
		t.Fatalf("insert: %+v %v", res, err)
	}
	if _, err := u.exec(ctx, insert, 2, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil); err != nil {
		t.Fatalf("insert of NULLs: %v", err)
	}
	// Empty is not NULL, false is not NULL, and a string will do for jsonb.
	if _, err := u.exec(ctx, insert, 3, "", 0, 0, 0, 0.0, false, moment, []byte{}, `""`, `{"k":"v"}`, 0, moment, moment); err != nil {
		t.Fatalf("insert of empty values: %v", err)
	}

	var (
		id  int
		gt  string
		i2  int16
		i4  int32
		i8  int64
		f8  float64
		b   bool
		ts  time.Time
		raw []byte
		j   []byte
		jb  json.RawMessage
		n   string
		nf  float64
		d   time.Time
		tsn time.Time
	)
	sel := "SELECT id, t, i2, i4, i8, f8, b, ts, raw, j, jb, n, n, d, tsn FROM pb_values WHERE id = $1"
	if err := u.queryRow(ctx, sel, 1).scan(&id, &gt, &i2, &i4, &i8, &f8, &b, &ts, &raw, &j, &jb, &n, &nf, &d, &tsn); err != nil {
		t.Fatal(err)
	}
	micro := moment.Truncate(time.Microsecond)
	if id != 1 || gt != text || i2 != -32768 || i4 != 2147483647 || i8 != -9223372036854775808 || f8 != 0.1 || !b {
		t.Errorf("read back %d %q %d %d %d %v %v", id, gt, i2, i4, i8, f8, b)
	}
	if !ts.Equal(micro) || ts.Location() != time.UTC {
		t.Errorf("timestamp with time zone read back as %v, want %v in UTC", ts, micro.UTC())
	}
	if !bytes.Equal(raw, every) {
		t.Errorf("bytea read back as % x", raw)
	}
	if string(j) != doc {
		t.Errorf("json read back as %q, want it as it was stored: %q", j, doc)
	}
	var back, orig any
	if json.Unmarshal(jb, &back) != nil || json.Unmarshal([]byte(doc), &orig) != nil || fmt.Sprint(back) != fmt.Sprint(orig) {
		t.Errorf("jsonb read back as %q", jb)
	}
	if n != "12345.67" || nf != 12345.67 {
		t.Errorf("numeric read back as %q and %v", n, nf)
	}
	// The moment is the 7th at 23:59 in its own zone and 18:29 in UTC.
	if !d.Equal(time.Date(2026, 10, 7, 0, 0, 0, 0, time.UTC)) || !tsn.Equal(micro) || tsn.Hour() != 18 {
		t.Errorf("date read back as %v and timestamp without time zone as %v", d, tsn)
	}

	var (
		pt         *string
		pi2        *int16
		pi4        *int32
		pi8        *int64
		pf8        *float64
		pb         *bool
		pts        *time.Time
		pn         *string
		pd         *time.Time
		any1, any2 any
	)
	raw, j, jb = []byte("x"), []byte("x"), json.RawMessage("x")
	if err := u.queryRow(ctx, sel, 2).scan(&id, &pt, &pi2, &pi4, &pi8, &pf8, &pb, &pts, &raw, &j, &jb, &pn, &any1, &pd, &any2); err != nil {
		t.Fatal(err)
	}
	if pt != nil || pi2 != nil || pi4 != nil || pi8 != nil || pf8 != nil || pb != nil || pts != nil || raw != nil || j != nil || jb != nil || pn != nil || any1 != nil || pd != nil || any2 != nil {
		t.Error("a NULL was read back as something")
	}
	if err := u.queryRow(ctx, sel, 2).scan(&id, &gt, &i2, &i4, &i8, &f8, &b, &ts, &raw, &j, &jb, &n, &nf, &d, &tsn); err == nil || !strings.Contains(err.Error(), "NULL") || !strings.Contains(err.Error(), `"t"`) {
		t.Errorf("NULL read into a string: %v", err)
	}
	if err := u.queryRow(ctx, sel, 3).scan(&id, &pt, &pi2, &pi4, &pi8, &pf8, &pb, &pts, &raw, &j, &jb, &pn, &any1, &pd, &any2); err != nil {
		t.Fatal(err)
	}
	if pt == nil || *pt != "" || pi2 == nil || *pi2 != 0 || pb == nil || *pb || raw == nil || len(raw) != 0 || string(j) != `""` || string(jb) != `{"k": "v"}` || pts == nil || !pts.Equal(micro) {
		t.Errorf("empty values read back as %v %v %v %v %q %q %v", pt, pi2, pb, raw, j, jb, pts)
	}
	if err := u.queryRow(ctx, "SELECT id FROM pb_values WHERE id = $1", 99).scan(&id); !errors.Is(err, errPgNoRows) {
		t.Errorf("a query that finds nothing: %v", err)
	}

	// What each column is read as when the caller did not choose.
	natural := make([]any, 14)
	dests := make([]any, 14)
	for i := range natural {
		dests[i] = &natural[i]
	}
	if err := u.queryRow(ctx, "SELECT id, t, i2, i4, i8, f8, b, ts, raw, j, jb, n, d, tsn FROM pb_values WHERE id = 1").scan(dests...); err != nil {
		t.Fatal(err)
	}
	types := ""
	for _, v := range natural {
		types += fmt.Sprintf("%T ", v)
	}
	if want := "int64 string int64 int64 int64 float64 bool time.Time []uint8 json.RawMessage json.RawMessage string time.Time time.Time "; types != want {
		t.Errorf("columns read as\n%s, want\n%s", types, want)
	}

	// The text that tried to be SQL is in the table as text, and the table is there.
	var count int
	if err := u.queryRow(ctx, "SELECT count(*) FROM pb_values WHERE t = $1", text).scan(&count); err != nil || count != 1 {
		t.Errorf("the text with SQL in it: found %d times (%v)", count, err)
	}

	// A megabyte in one value, both ways, and two hundred thousand rows.
	big := make([]byte, 1<<20)
	rand.Read(big)
	var bigBack []byte
	if err := u.queryRow(ctx, "SELECT $1::bytea", big).scan(&bigBack); err != nil || !bytes.Equal(big, bigBack) {
		t.Errorf("a megabyte of bytea came back as %d bytes (%v)", len(bigBack), err)
	}
	rows, err = u.query(ctx, "SELECT g, repeat('x', g % 50) FROM generate_series(1, $1) g", 200000)
	if err != nil || rows.count() != 200000 || rows.Rows != 200000 || rows.Tag != "SELECT 200000" {
		t.Fatalf("two hundred thousand rows: %d (%v)", rows.count(), err)
	}
	sum := 0
	for rows.next() {
		var g int
		var pad string
		if err := rows.scan(&g, &pad); err != nil || len(pad) != g%50 {
			t.Fatalf("row %d: %q %v", g, pad, err)
		}
		sum += g
	}
	if sum != 200000*200001/2 {
		t.Errorf("the rows add up to %d", sum)
	}
	if rows.Columns[0].Name != "g" || rows.Columns[1].Name != "repeat" {
		t.Errorf("column names %+v", rows.Columns)
	}

	// A statement that returns no rows, and an empty statement.
	res, err = u.exec(ctx, "UPDATE pb_values SET t = t WHERE id > $1", 1)
	if err != nil || res.Rows != 2 || res.Tag != "UPDATE 2" {
		t.Errorf("update: %+v %v", res, err)
	}
	if res, err = u.exec(ctx, ""); err != nil || res.Tag != "" {
		t.Errorf("an empty statement: %+v %v", res, err)
	}
	// Times the server can hold and Go's time cannot say so plainly.
	if err := u.queryRow(ctx, "SELECT 'infinity'::timestamptz").scan(&ts); err == nil || !strings.Contains(err.Error(), "infinity") {
		t.Errorf("infinity read into a time: %v", err)
	}
	if err := u.queryRow(ctx, "SELECT 'infinity'::timestamptz, '0044-03-15 12:00:00 BC'::timestamptz").scan(&gt, &n); err != nil || gt != "infinity" || !strings.HasSuffix(n, " BC") {
		t.Errorf("infinity and a year before 1 read into strings: %q %q %v", gt, n, err)
	}
}

func pgLiveErrors(t *testing.T, admin *pgConfig) {
	ctx := pgLiveContext(t)
	c := pgLiveConnect(t, admin)
	if err := c.execScript(ctx, "the errors table", "DROP TABLE IF EXISTS pb_errors; CREATE TABLE pb_errors (id int CONSTRAINT pb_errors_one PRIMARY KEY, v text NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.exec(ctx, "INSERT INTO pb_errors VALUES ($1, $2)", 1, "a"); err != nil {
		t.Fatal(err)
	}
	var pe *pgError
	_, err := c.exec(ctx, "INSERT INTO pb_errors VALUES ($1, $2)", 1, "b")
	if !errors.As(err, &pe) || pe.Code != "23505" || pe.Constraint != "pb_errors_one" || pe.Table != "pb_errors" || pe.Severity != "ERROR" || pe.Detail == "" || !strings.Contains(err.Error(), "23505") {
		t.Errorf("a second row with the same key: %+v", err)
	}
	_, err = c.exec(ctx, "INSERT INTO pb_errors VALUES ($1, $2)", 2, nil)
	if !errors.As(err, &pe) || pe.Code != "23502" || pe.Column != "v" {
		t.Errorf("NULL where none may be: %+v", err)
	}
	_, err = c.query(ctx, "SELECT id, FROM pb_errors")
	if !errors.As(err, &pe) || pe.Code != "42601" || pe.Position != 12 {
		t.Errorf("a misspelt statement: %+v", err)
	}
	for name, c2 := range map[string]struct {
		sql  string
		args []any
		code string
	}{
		"a table that is not there": {"SELECT * FROM pb_nosuch", nil, "42P01"},
		"a value missing":           {"SELECT $1::int", nil, "08P01"},
		"a value too many":          {"SELECT $1::int", []any{1, 2}, "08P01"},
		"a value of the wrong kind": {"SELECT $1::int", []any{"abc"}, "22P02"},
		// Bytes are for bytea. The server refuses them for jsonb, as an
		// internal error, and stores nothing wrong.
		"bytes for a jsonb":                 {"SELECT $1::jsonb", []any{[]byte(`{"a":1}`)}, "XX000"},
		"two statements where one is due":   {"SELECT 1; SELECT 2", nil, "42601"},
		"division by zero half-way through": {"SELECT 10 / (g - 500) FROM generate_series(1, 1000) g", nil, "22012"},
	} {
		_, err := c.query(ctx, c2.sql, c2.args...)
		if pgErrorCode(err) != c2.code {
			t.Errorf("%s: want SQLSTATE %s: %v", name, c2.code, err)
		}
	}
	// A value that cannot be sent is refused before anything is sent.
	if _, err := c.exec(ctx, "SELECT $1, $2", 1, struct{}{}); err == nil || !strings.Contains(err.Error(), "$2") {
		t.Errorf("a value that cannot be sent: %v", err)
	}
	// After all of that the connection is as good as new.
	var v string
	if err := c.queryRow(ctx, "SELECT v FROM pb_errors WHERE id = $1", 1).scan(&v); err != nil || v != "a" || c.isClosed() || c.txStatus() != 'I' {
		t.Errorf("the connection after the errors: %q %v", v, err)
	}
	// COPY is refused in both directions and the connection goes on.
	if _, err := c.exec(ctx, "COPY pb_errors FROM STDIN"); !errors.Is(err, errPgCopy) {
		t.Errorf("COPY FROM STDIN: %v", err)
	}
	if _, err := c.exec(ctx, "COPY pb_errors TO STDOUT"); !errors.Is(err, errPgCopy) {
		t.Errorf("COPY TO STDOUT: %v", err)
	}
	if err := c.queryRow(ctx, "SELECT v FROM pb_errors WHERE id = $1", 1).scan(&v); err != nil || v != "a" {
		t.Errorf("the connection after COPY: %q %v", v, err)
	}
}

func pgLiveScripts(t *testing.T, admin *pgConfig) {
	ctx := pgLiveContext(t)
	c := pgLiveConnect(t, admin)
	exists := func(table string) bool {
		var n int
		if err := c.queryRow(ctx, "SELECT count(*) FROM pg_tables WHERE tablename = $1", table).scan(&n); err != nil {
			t.Error(err)
		}
		return n == 1
	}
	count := func(table string) (n int) {
		// The table's name is fixed text from this file, never a value.
		if err := c.queryRow(ctx, "SELECT count(*) FROM "+table).scan(&n); err != nil {
			t.Error(err)
		}
		return n
	}
	if err := c.execScript(ctx, "clean", "DROP TABLE IF EXISTS pb_m1, pb_m2, pb_m3; DROP FUNCTION IF EXISTS pb_twice(int)"); err != nil {
		t.Fatal(err)
	}

	// Several statements, comments, a semicolon inside a string and inside
	// a function's body: the server splits the file, not this program.
	good := `-- the first migration
CREATE TABLE pb_m1 (id int PRIMARY KEY, note text);
INSERT INTO pb_m1 VALUES (1, 'semi;colon'), (2, 'two');
/* a function whose body has semicolons */
CREATE FUNCTION pb_twice(n int) RETURNS int LANGUAGE plpgsql AS $$
BEGIN
	RETURN n * 2;
END;
$$;
INSERT INTO pb_m1 SELECT 3, 'three' WHERE pb_twice(2) = 4;
SELECT count(*) FROM pb_m1;
`
	if err := c.execScript(ctx, "0001_first.sql", good); err != nil {
		t.Fatal(err)
	}
	if n := count("pb_m1"); n != 3 {
		t.Errorf("the file left %d rows, want 3", n)
	}

	// The fourth line fails: nothing of the file stays, and the error says
	// which file, which line and why.
	bad := `CREATE TABLE pb_m2 (id int);
INSERT INTO pb_m2 VALUES (1);
INSERT INTO pb_m1 VALUES (10, 'ten');
INSERT INTO pb_m2 VALUES ('not a number');
CREATE TABLE pb_m3 (id int);
`
	err := c.execScript(ctx, "0002_second.sql", bad)
	var pe *pgError
	if !errors.As(err, &pe) || pe.Code != "22P02" || pe.Line != 4 || !strings.Contains(err.Error(), "0002_second.sql") || !strings.Contains(err.Error(), "(line 4)") {
		t.Errorf("a file that fails on its fourth line: %v", err)
	}
	if exists("pb_m2") || exists("pb_m3") || count("pb_m1") != 3 {
		t.Error("a file that failed left something behind")
	}

	// A failure the server finds when the statement runs, with no place in
	// the text to point at, still undoes the file.
	err = c.execScript(ctx, "0003_third.sql", "CREATE TABLE pb_m2 (id int);\nINSERT INTO pb_m1 VALUES (1, 'again');\n")
	if pgErrorCode(err) != "23505" || exists("pb_m2") {
		t.Errorf("a file that fails on a duplicate: %v", err)
	}

	// A file that opens a transaction and commits it is its own master.
	if err := c.execScript(ctx, "0004_fourth.sql", "BEGIN;\nCREATE TABLE pb_m2 (id int);\nCOMMIT;\nINSERT INTO pb_m2 VALUES (1);"); err != nil || count("pb_m2") != 1 {
		t.Errorf("a file with its own transaction: %v", err)
	}
	// One that forgets to commit is undone and says so.
	err = c.execScript(ctx, "0005_fifth.sql", "BEGIN;\nCREATE TABLE pb_m3 (id int);\n")
	if err == nil || !strings.Contains(err.Error(), "COMMIT") || exists("pb_m3") || c.txStatus() != 'I' {
		t.Errorf("a file that never commits: %v", err)
	}
	// One that fails inside its own transaction leaves the connection clean.
	err = c.execScript(ctx, "0006_sixth.sql", "BEGIN;\nCREATE TABLE pb_m3 (id int);\nSELECT 1/0;\nCOMMIT;")
	if pgErrorCode(err) != "22012" || exists("pb_m3") || c.txStatus() != 'I' || c.isClosed() {
		t.Errorf("a file that fails inside its own transaction: %v, status %q", err, c.txStatus())
	}
	// A file that tries COPY, an empty file, a file of comments.
	if err := c.execScript(ctx, "0007_copy.sql", "COPY pb_m1 FROM STDIN;"); !errors.Is(err, errPgCopy) {
		t.Errorf("a file with COPY in it: %v", err)
	}
	if err := c.execScript(ctx, "empty", ""); err != nil {
		t.Errorf("an empty file: %v", err)
	}
	if err := c.execScript(ctx, "comments", "-- nothing\n/* at all */\n"); err != nil {
		t.Errorf("a file of comments: %v", err)
	}
	if n := count("pb_m1"); n != 3 || c.txStatus() != 'I' {
		t.Errorf("after all the files: %d rows, status %q", n, c.txStatus())
	}
}

func pgLiveTransactions(t *testing.T, admin *pgConfig) {
	ctx := pgLiveContext(t)
	p := newPgPool(admin, 2)
	defer p.close()
	if err := p.execScript(ctx, "the transactions table", `DROP TABLE IF EXISTS pb_tx; CREATE TABLE pb_tx (id int PRIMARY KEY, peer int REFERENCES pb_tx (id) DEFERRABLE INITIALLY DEFERRED)`); err != nil {
		t.Fatal(err)
	}
	ids := func() string {
		rows, err := p.query(ctx, "SELECT id FROM pb_tx ORDER BY id")
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for rows.next() {
			var id int
			rows.scan(&id)
			out = append(out, fmt.Sprint(id))
		}
		return strings.Join(out, ",")
	}
	insert := func(tx pgQuerier, id int) error {
		_, err := tx.exec(ctx, "INSERT INTO pb_tx (id) VALUES ($1)", id)
		return err
	}

	// Committed: both rows, and seen from inside before the end.
	err := p.tx(ctx, func(tx *pgTx) error {
		if err := insert(tx, 1); err != nil {
			return err
		}
		if err := insert(tx, 2); err != nil {
			return err
		}
		var n int
		if err := tx.queryRow(ctx, "SELECT count(*) FROM pb_tx").scan(&n); err != nil || n != 2 {
			t.Errorf("inside the transaction: %d rows (%v)", n, err)
		}
		// Another connection does not see them yet.
		if got := ids(); got != "" {
			t.Errorf("rows seen from outside before the commit: %s", got)
		}
		return nil
	})
	if err != nil || ids() != "1,2" {
		t.Errorf("a transaction that works: %v, rows %s", err, ids())
	}

	// A statement fails: the row before it goes too.
	err = p.tx(ctx, func(tx *pgTx) error {
		if err := insert(tx, 3); err != nil {
			return err
		}
		return insert(tx, 1)
	})
	if pgErrorCode(err) != "23505" || ids() != "1,2" {
		t.Errorf("a statement fails: %v, rows %s", err, ids())
	}

	// The function fails for a reason of its own.
	mine := errors.New("changed my mind")
	err = p.tx(ctx, func(tx *pgTx) error { insert(tx, 4); return mine })
	if err != mine || ids() != "1,2" {
		t.Errorf("the function fails: %v, rows %s", err, ids())
	}

	// A failed statement is ignored: nothing is committed, and it says so.
	err = p.tx(ctx, func(tx *pgTx) error {
		insert(tx, 5)
		insert(tx, 1)
		if err := insert(tx, 6); pgErrorCode(err) != "25P02" { // in_failed_sql_transaction
			t.Errorf("a statement after a failed one: %v", err)
		}
		return nil
	})
	if !errors.Is(err, errPgTxAborted) || ids() != "1,2" {
		t.Errorf("a failed statement ignored: %v, rows %s", err, ids())
	}

	// The function panics.
	func() {
		defer func() {
			if recover() == nil {
				t.Error("the panic did not come through")
			}
		}()
		p.tx(ctx, func(tx *pgTx) error { insert(tx, 7); panic("oops") })
	}()
	if ids() != "1,2" {
		t.Errorf("after a panic: rows %s", ids())
	}

	// The commit itself fails, on a check the table puts off until then.
	err = p.tx(ctx, func(tx *pgTx) error {
		_, err := tx.exec(ctx, "INSERT INTO pb_tx (id, peer) VALUES ($1, $2)", 8, 999)
		return err
	})
	if pgErrorCode(err) != "23503" || !strings.Contains(err.Error(), "committing") || ids() != "1,2" {
		t.Errorf("a commit that fails: %v, rows %s", err, ids())
	}

	// The caller gives up half-way: rolled back, and the connection, which
	// is the same one before and after, goes on.
	one := newPgPool(admin, 1)
	defer one.close()
	var before, after int
	one.queryRow(ctx, "SELECT pg_backend_pid()").scan(&before)
	short, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	start := time.Now()
	err = one.tx(short, func(tx *pgTx) error {
		if err := insert(tx, 9); err != nil {
			return err
		}
		_, err := tx.exec(short, "SELECT pg_sleep(30)")
		return err
	})
	cancel()
	one.queryRow(ctx, "SELECT pg_backend_pid()").scan(&after)
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 5*time.Second || ids() != "1,2" || before == 0 || before != after {
		t.Errorf("a caller who gave up: %v after %s, rows %s, server process %d then %d", err, time.Since(start), ids(), before, after)
	}

	// No connection is left inside a transaction.
	var open int
	if err := p.queryRow(ctx, "SELECT count(*) FROM pg_stat_activity WHERE application_name = $1 AND state LIKE 'idle in transaction%'", admin.appName).scan(&open); err != nil || open != 0 {
		t.Errorf("%d connections left inside a transaction (%v)", open, err)
	}
}

func pgLiveCancel(t *testing.T, admin *pgConfig) {
	ctx := pgLiveContext(t)
	ca := os.Getenv("PATCHBREECH_PG_TEST_CA")
	for name, cfg := range map[string]*pgConfig{
		"plain":     admin,
		"encrypted": pgLiveAs(admin, func(c *pgConfig) { c.sslMode, c.sslRootCert = "verify-full", ca }),
	} {
		c := pgLiveConnect(t, cfg)
		var before, after int
		c.queryRow(ctx, "SELECT pg_backend_pid()").scan(&before)

		// A deadline.
		short, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
		start := time.Now()
		_, err := c.exec(short, "SELECT pg_sleep(30)")
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) || pgErrorCode(err) != "57014" || time.Since(start) > 5*time.Second {
			t.Errorf("%s: a statement past its deadline: %v after %s", name, err, time.Since(start))
		}
		// A caller who cancels.
		gone, cancel := context.WithCancel(ctx)
		time.AfterFunc(200*time.Millisecond, cancel)
		start = time.Now()
		_, err = c.exec(gone, "SELECT count(*) FROM generate_series(1, 1000000000)")
		if !errors.Is(err, context.Canceled) || pgErrorCode(err) != "57014" || time.Since(start) > 5*time.Second {
			t.Errorf("%s: a statement whose caller left: %v after %s", name, err, time.Since(start))
		}
		// The same connection, to the same server process, still works.
		c.queryRow(ctx, "SELECT pg_backend_pid()").scan(&after)
		if before == 0 || before != after || c.isClosed() {
			t.Errorf("%s: the connection after two stopped statements: server process %d then %d, closed=%v", name, before, after, c.isClosed())
		}
		// A context that ended before the statement was sent runs nothing.
		if _, err := c.exec(gone, "CREATE TABLE pb_never (id int)"); !errors.Is(err, context.Canceled) {
			t.Errorf("%s: a statement whose context had ended: %v", name, err)
		}
		// A file of statements can be stopped too.
		short, cancel = context.WithTimeout(ctx, 300*time.Millisecond)
		err = c.execScript(short, "slow.sql", "CREATE TABLE pb_never (id int); SELECT pg_sleep(30);")
		cancel()
		var n int
		c.queryRow(ctx, "SELECT count(*) FROM pg_tables WHERE tablename = 'pb_never'").scan(&n)
		if !errors.Is(err, context.DeadlineExceeded) || n != 0 || c.txStatus() != 'I' {
			t.Errorf("%s: a file of statements past its deadline: %v, table made %d times", name, err, n)
		}
	}

	// The race that matters: a deadline that lands just as the statement
	// finishes. Whatever happens to that statement, the request to cancel
	// it must never stop the next one, on any connection of the pool.
	p := newPgPool(admin, 2)
	defer p.close()
	random := mrand.New(mrand.NewSource(1))
	stopped, finished := 0, 0
	for i := 0; i < 300; i++ {
		short, cancel := context.WithTimeout(ctx, time.Duration(1000+random.Intn(3000))*time.Microsecond)
		_, err := p.exec(short, "SELECT pg_sleep(0.002)")
		cancel()
		switch {
		case err == nil:
			finished++
		case errors.Is(err, context.DeadlineExceeded):
			stopped++
		default:
			t.Fatalf("round %d: the statement with a deadline: %v", i, err)
		}
		var got int
		if err := p.queryRow(ctx, "SELECT $1::int", i).scan(&got); err != nil || got != i {
			t.Fatalf("round %d: the statement after a cancelled one: %d %v", i, got, err)
		}
	}
	t.Logf("of 300 statements with a deadline close to their length, %d were stopped and %d finished; none of the 300 that followed was touched", stopped, finished)
	if stopped == 0 || finished == 0 {
		t.Errorf("the race was not run both ways: %d stopped, %d finished", stopped, finished)
	}
}

func pgLivePool(t *testing.T, admin *pgConfig) {
	ctx := pgLiveContext(t)
	watch := pgLiveConnect(t, admin)
	cfg := pgLiveAs(admin, func(c *pgConfig) { c.appName = "pbpg-pool-test" })
	inUse := func() (n int) {
		if err := watch.queryRow(ctx, "SELECT count(*) FROM pg_stat_activity WHERE application_name = $1", cfg.appName).scan(&n); err != nil {
			t.Error(err)
		}
		return n
	}
	p := newPgPool(cfg, 3)
	defer p.close()

	// Thirty requests at once, each a twentieth of a second long: the
	// server never sees more than three connections.
	var wg sync.WaitGroup
	for i := range 30 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var got int
			if err := p.queryRow(ctx, "SELECT $1::int FROM pg_sleep(0.05)", i).scan(&got); err != nil || got != i {
				t.Errorf("request %d: %d %v", i, got, err)
			}
		}()
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	most := 0
	for sampling := true; sampling; {
		select {
		case <-done:
			sampling = false
		default:
			most = max(most, inUse())
			time.Sleep(10 * time.Millisecond)
		}
	}
	if most != 3 || inUse() != 3 {
		t.Errorf("the server saw at most %d connections and %d now, want 3", most, inUse())
	}

	// A request that cannot get a connection waits no longer than its context.
	var held []*pgConn
	for range 3 {
		c, err := p.acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, c)
	}
	short, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	_, err := p.exec(short, "SELECT 1")
	cancel()
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "all 3 connections") {
		t.Errorf("a fourth request: %v", err)
	}
	pids := map[int]bool{}
	for _, c := range held {
		var pid int
		c.queryRow(ctx, "SELECT pg_backend_pid()").scan(&pid)
		pids[pid] = true
		p.release(c)
	}

	// The server ends all three while they rest. Each is found dead by
	// its check when next wanted, and the request is served on a new one.
	for pid := range pids {
		if _, err := watch.exec(ctx, "SELECT pg_terminate_backend($1)", pid); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(200 * time.Millisecond)
	for i := range 6 {
		var pid int
		if err := p.queryRow(ctx, "SELECT pg_backend_pid()").scan(&pid); err != nil || pids[pid] {
			t.Errorf("request %d after the connections were ended: server process %d, %v", i, pid, err)
		}
	}
	if n := inUse(); n < 1 || n > 3 {
		t.Errorf("%d connections after the connections were ended", n)
	}

	// A connection ended while a statement runs on it: the caller is told
	// the connection was lost and why, and the pool goes on.
	var victim int
	c, _ := p.acquire(ctx)
	c.queryRow(ctx, "SELECT pg_backend_pid()").scan(&victim)
	time.AfterFunc(200*time.Millisecond, func() {
		watch.exec(context.Background(), "SELECT pg_terminate_backend($1)", victim)
	})
	_, err = c.exec(ctx, "SELECT pg_sleep(30)")
	p.release(c)
	if !errors.Is(err, errPgConnLost) || pgErrorCode(err) != "57P01" {
		t.Errorf("a connection ended under a statement: %v", err)
	}
	if _, err := p.exec(ctx, "SELECT 1"); err != nil {
		t.Errorf("the pool after a connection was ended under a statement: %v", err)
	}
	p.close()
	left := inUse()
	for wait := 0; left != 0 && wait < 50; wait++ { // a server process takes a moment to go
		time.Sleep(100 * time.Millisecond)
		left = inUse()
	}
	if left != 0 {
		t.Errorf("%d connections left after the pool was closed", left)
	}
}

func pgLiveRestart(t *testing.T, admin *pgConfig) {
	command := os.Getenv("PATCHBREECH_PG_TEST_RESTART")
	if command == "" {
		t.Skip("CANNOT RUN: PATCHBREECH_PG_TEST_RESTART names no command to restart the server with")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	p := newPgPool(admin, 3)
	defer p.close()
	if err := p.execScript(ctx, "the restart table", "DROP TABLE IF EXISTS pb_restart; CREATE TABLE pb_restart (id int PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.exec(ctx, "INSERT INTO pb_restart VALUES ($1)", 1); err != nil {
		t.Fatal(err)
	}
	// Three connections open and resting, and one more busy with a
	// transaction when the server goes down.
	var held []*pgConn
	for range 3 {
		c, err := p.acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, c)
	}
	for _, c := range held[1:] {
		p.release(c)
	}
	busy := make(chan error, 1)
	go func() {
		busy <- held[0].tx(ctx, func(tx *pgTx) error {
			if _, err := tx.exec(ctx, "INSERT INTO pb_restart VALUES ($1)", 2); err != nil {
				return err
			}
			_, err := tx.exec(ctx, "SELECT pg_sleep(120)")
			return err
		})
	}()
	time.Sleep(500 * time.Millisecond)

	start := time.Now()
	out, err := exec.Command("sh", "-c", command).CombinedOutput()
	if err != nil {
		t.Fatalf("CANNOT RUN: the restart command failed: %v: %s", err, out)
	}
	t.Logf("the server was restarted in %s", time.Since(start).Round(time.Millisecond))

	err = <-busy
	p.release(held[0])
	if !errors.Is(err, errPgConnLost) {
		t.Errorf("the transaction that was running when the server stopped: %v", err)
	} else {
		t.Logf("the transaction that was running was told: %v", err)
	}

	// The pool is asked again and again until the server answers. While it
	// is starting, every request fails with an error, quickly; none hangs.
	refused := 0
	for {
		attempt, cancelAttempt := context.WithTimeout(ctx, 10*time.Second)
		began := time.Now()
		_, err := p.exec(attempt, "SELECT 1")
		cancelAttempt()
		if err == nil {
			break
		}
		refused++
		if time.Since(began) > 11*time.Second || time.Since(start) > 2*time.Minute {
			t.Fatalf("after the restart the pool did not come back: the last error after %s was %v", time.Since(began), err)
		}
		if refused == 1 {
			t.Logf("while the server was starting, a request was told: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Logf("the pool answered again %s after the restart began, after %d refused requests", time.Since(start).Round(time.Millisecond), refused)

	// From the first answer on, every request works, on every connection.
	var wg sync.WaitGroup
	for i := range 30 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var got int
			if err := p.queryRow(ctx, "SELECT $1::int", i).scan(&got); err != nil || got != i {
				t.Errorf("request %d after the restart: %d %v", i, got, err)
			}
		}()
	}
	wg.Wait()
	// What was committed is there; what the stopped transaction did is not.
	rows, err := p.query(ctx, "SELECT id FROM pb_restart")
	if err != nil || rows.count() != 1 {
		t.Errorf("after the restart the table holds %d rows, want the one that was committed (%v)", rows.count(), err)
	}
}

// A restart with nothing running: the connections rest through it, and the
// first request afterwards is served without an error. It runs after
// TestPgLive, on the server that test restarted once already.
func TestPgLiveQuietRestart(t *testing.T) {
	admin := pgLiveConfig(t)
	command := os.Getenv("PATCHBREECH_PG_TEST_RESTART")
	if command == "" {
		t.Skip("CANNOT RUN: PATCHBREECH_PG_TEST_RESTART names no command to restart the server with")
	}
	ctx := pgLiveContext(t)
	p, err := pgOpenPool(ctx, os.Getenv("PATCHBREECH_PG_TEST_ADDRESS"), 3)
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	var held []*pgConn
	for range 3 {
		c, err := p.acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, c)
	}
	for _, c := range held {
		p.release(c)
	}
	if out, err := exec.Command("sh", "-c", command).CombinedOutput(); err != nil {
		t.Fatalf("CANNOT RUN: the restart command failed: %v: %s", err, out)
	}
	// Wait for the server on a connection of its own, not the pool's.
	for deadline := time.Now().Add(time.Minute); ; {
		c, err := pgConnect(ctx, admin)
		if err == nil {
			c.close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the server did not come back: %v", err)
		}
		time.Sleep(200 * time.Millisecond)
	}
	for i := range 10 {
		var got int
		if err := p.queryRow(ctx, "SELECT $1::int", i).scan(&got); err != nil || got != i {
			t.Errorf("request %d after a quiet restart: %d %v", i, got, err)
		}
	}
	for _, c := range held {
		if !c.isClosed() {
			t.Error("a connection from before the restart is still in use")
		}
	}
}
