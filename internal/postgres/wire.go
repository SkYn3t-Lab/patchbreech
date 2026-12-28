// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package postgres

// The messages of PostgreSQL's frontend/backend protocol, version 3.0, as
// bytes: how each one the client sends is built and how each one the server
// sends is taken apart. Nothing here touches a network.
//
// Written from the PostgreSQL 18 documentation alone, chapter 54
// "Frontend/Backend Protocol":
//
//	54.1 Overview        https://www.postgresql.org/docs/18/protocol-overview.html
//	54.7 Message Formats https://www.postgresql.org/docs/18/protocol-message-formats.html
//	54.8 Error and Notice Message Fields
//	                     https://www.postgresql.org/docs/18/protocol-error-fields.html
//
// Version 3.0 is asked for, not 3.2: every server the PostgreSQL project
// supports speaks 3.0, and the only thing 3.2 changes is a longer key for
// canceling a query.

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const (
	// "The most significant 16 bits are the major version number (3 for the
	// protocol described here). The least significant 16 bits are the minor
	// version number" (54.7, StartupMessage).
	pgProtocolVersion = 3 << 16
	// "The value is chosen to contain 1234 in the most significant 16 bits,
	// and 5679 in the least significant 16 bits" (54.7, SSLRequest), and
	// 5678 for CancelRequest.
	pgSSLRequestCode    = 1234<<16 | 5679
	pgCancelRequestCode = 1234<<16 | 5678

	// The largest message accepted from a server. A length field is 32 bits,
	// and PostgreSQL itself holds no single value over one gigabyte.
	pgMaxMessage = 1 << 30
)

// errPgProtocol is wrapped by every error that means the two ends no longer
// agree on where a message starts. The connection is closed when it happens:
// "Closing the connection is also advisable if an unrecognizable message type
// is received, since this probably indicates loss of message-boundary sync"
// (54.2.9).
var errPgProtocol = errors.New("the database server sent something this program does not understand")

// pgOut builds the messages the client sends. Every message is "a
// single-byte message type, a four-byte length (which includes itself, but
// not the message-type byte)" and a body (54.1.1); the two messages that
// open a connection have no type byte.
type pgOut struct {
	b     []byte
	start int
	err   error
}

func (o *pgOut) begin(kind byte) {
	if kind != 0 {
		o.b = append(o.b, kind)
	}
	o.start = len(o.b)
	o.b = append(o.b, 0, 0, 0, 0)
}

func (o *pgOut) end() {
	n := len(o.b) - o.start
	if n > pgMaxMessage && o.err == nil {
		o.err = errors.New("the statement and its values are larger than one gigabyte, more than a PostgreSQL message can hold")
	}
	binary.BigEndian.PutUint32(o.b[o.start:], uint32(n))
}

func (o *pgOut) int16(v int)    { o.b = binary.BigEndian.AppendUint16(o.b, uint16(v)) }
func (o *pgOut) int32(v int32)  { o.b = binary.BigEndian.AppendUint32(o.b, uint32(v)) }
func (o *pgOut) bytes(v []byte) { o.b = append(o.b, v...) }

// str writes a String: "A null-terminated string (C-style string)" (54.6,
// "Message Data Types"). A zero byte inside one would end it early and shift
// everything after it, so it is refused.
func (o *pgOut) str(s string) {
	if strings.IndexByte(s, 0) >= 0 && o.err == nil {
		o.err = errors.New("a statement cannot contain a zero byte")
	}
	o.b = append(o.b, s...)
	o.b = append(o.b, 0)
}

// pgStartupMessage is the first message on a connection: the protocol
// version, then name and value pairs, then "A zero byte is required as a
// terminator after the last name/value pair".
func pgStartupMessage(settings [][2]string) ([]byte, error) {
	var o pgOut
	o.begin(0)
	o.int32(pgProtocolVersion)
	for _, kv := range settings {
		o.str(kv[0])
		o.str(kv[1])
	}
	o.b = append(o.b, 0)
	o.end()
	return o.b, o.err
}

// pgSSLRequest asks the server to switch to TLS before anything else is said.
func pgSSLRequest() []byte {
	var o pgOut
	o.begin(0)
	o.int32(pgSSLRequestCode)
	o.end()
	return o.b
}

// pgCancelRequest is sent on a connection of its own to stop what another
// connection is doing. "The secret key for the target backend. This field
// extends to the end of the message".
func pgCancelRequest(pid int32, key []byte) []byte {
	var o pgOut
	o.begin(0)
	o.int32(pgCancelRequestCode)
	o.int32(pid)
	o.bytes(key)
	o.end()
	return o.b
}

// pgParam is one value for a statement, already in the form it travels in.
type pgParam struct {
	data   []byte
	binary bool
	null   bool
}

// pgExtendedQuery is one statement with its values in the extended query
// protocol (54.2.3): Parse, Bind, Describe, Execute and Sync, sent together.
// The statement and the portal are the unnamed ones, which the next Parse
// and Bind replace, so nothing is left behind on the server.
func pgExtendedQuery(sql string, params []pgParam) ([]byte, error) {
	// "Int16: The number of parameter values that follow".
	if len(params) > 65535 {
		return nil, fmt.Errorf("a statement can take at most 65535 values, and this one was given %d", len(params))
	}
	var o pgOut

	o.begin('P') // Parse
	o.str("")    // the unnamed prepared statement
	o.str(sql)
	// "Placing a zero here is equivalent to leaving the type
	// unspecified": the server works out the type of every value sent as
	// text. A value sent in binary form is named a bytea, because the server
	// would otherwise read its bytes as whatever type stands at that place
	// in the statement: four of them as an integer, eight as a timestamp.
	// No more types are named than that takes: a type named for a value the
	// statement has no place for is an error of its own at Parse, in place
	// of the plainer one at Bind about the number of values.
	typed := 0
	for i, p := range params {
		if p.binary {
			typed = i + 1
		}
	}
	o.int16(typed)
	for _, p := range params[:typed] {
		if p.binary {
			o.int32(pgOIDBytea)
		} else {
			o.int32(0)
		}
	}
	o.end()

	o.begin('B') // Bind
	o.str("")    // the unnamed portal
	o.str("")    // the unnamed prepared statement
	o.int16(len(params))
	for _, p := range params {
		if p.binary {
			o.int16(1)
		} else {
			o.int16(0)
		}
	}
	o.int16(len(params))
	for _, p := range params {
		if p.null {
			// "As a special case, -1 indicates a NULL parameter value. No
			// value bytes follow in the NULL case."
			o.int32(-1)
			continue
		}
		o.int32(int32(len(p.data)))
		o.bytes(p.data)
	}
	o.int16(0) // "zero to indicate ... the result columns should all use the default format (text)"
	o.end()

	o.begin('D') // Describe
	o.b = append(o.b, 'P')
	o.str("")
	o.end()

	o.begin('E') // Execute
	o.str("")
	o.int32(0) // "Zero denotes 'no limit'"
	o.end()

	o.pgSync()
	return o.b, o.err
}

func (o *pgOut) pgSync() {
	o.begin('S')
	o.end()
}

// pgSimpleQuery is a Query message, which may hold several statements.
func pgSimpleQuery(sql string) ([]byte, error) {
	var o pgOut
	o.begin('Q')
	o.str(sql)
	o.end()
	return o.b, o.err
}

func pgTerminate() []byte {
	var o pgOut
	o.begin('X')
	o.end()
	return o.b
}

// pgCopyFail refuses a COPY ... FROM STDIN the server has started to wait
// for. After a statement sent with the extended protocol the server then
// "will now discard frontend messages until a Sync message is received"
// (54.2.6), and the Sync sent with the statement was read and ignored while
// it waited, so another one follows.
func pgCopyFail(reason string, thenSync bool) []byte {
	var o pgOut
	o.begin('f')
	o.str(reason)
	o.end()
	if thenSync {
		o.pgSync()
	}
	return o.b
}

// pgSASLInitialResponse names the chosen mechanism and carries its first
// message.
func pgSASLInitialResponse(mechanism string, first []byte) []byte {
	var o pgOut
	o.begin('p')
	o.str(mechanism)
	o.int32(int32(len(first)))
	o.bytes(first)
	o.end()
	return o.b
}

func pgSASLResponse(data []byte) []byte {
	var o pgOut
	o.begin('p')
	o.bytes(data)
	o.end()
	return o.b
}

// pgReadMessage reads one message from a server: its type and its body.
func pgReadMessage(r *bufio.Reader) (kind byte, body []byte, err error) {
	var head [5]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return 0, nil, err
	}
	n := int64(binary.BigEndian.Uint32(head[1:]))
	if n < 4 || n > pgMaxMessage {
		return 0, nil, fmt.Errorf("%w: a message of type %q claims a length of %d", errPgProtocol, head[0], n)
	}
	// A new slice for every message: the values of a row are kept as parts
	// of it, with no second copy. The length is only a claim until the bytes
	// arrive, so the slice grows as they do: a peer that sends five bytes
	// cannot make this program set a gigabyte aside.
	size := int(n - 4)
	body = make([]byte, min(size, pgReadStep))
	for got := 0; ; {
		if _, err := io.ReadFull(r, body[got:]); err != nil {
			if errors.Is(err, io.EOF) {
				err = io.ErrUnexpectedEOF
			}
			return 0, nil, err
		}
		if got = len(body); got == size {
			return head[0], body, nil
		}
		grown := make([]byte, min(size, 2*got))
		copy(grown, body)
		body = grown
	}
}

// pgReadStep is how much of a message is made room for before any of it has
// arrived.
const pgReadStep = 1 << 20

// pgIn takes a message body apart. A read past the end sets bad and returns
// zero values, so a caller checks once at the end.
type pgIn struct {
	b   []byte
	bad bool
}

func (in *pgIn) take(n int) []byte {
	if n < 0 || n > len(in.b) {
		in.bad = true
		in.b = nil
		return nil
	}
	v := in.b[:n]
	in.b = in.b[n:]
	return v
}

func (in *pgIn) byte() byte {
	v := in.take(1)
	if v == nil {
		return 0
	}
	return v[0]
}

func (in *pgIn) int16() int {
	v := in.take(2)
	if v == nil {
		return 0
	}
	return int(binary.BigEndian.Uint16(v))
}

func (in *pgIn) int32() int32 {
	v := in.take(4)
	if v == nil {
		return 0
	}
	return int32(binary.BigEndian.Uint32(v))
}

func (in *pgIn) str() string {
	for i, c := range in.b {
		if c == 0 {
			s := string(in.b[:i])
			in.b = in.b[i+1:]
			return s
		}
	}
	in.bad = true
	in.b = nil
	return ""
}

// Error is what a server said went wrong: an ErrorResponse (54.8). Code is
// the SQLSTATE, five characters that do not change with the server's
// language, so code that needs to tell one failure from another compares
// that and never the message.
type Error struct {
	Severity   string // ERROR, FATAL or PANIC
	Code       string // SQLSTATE
	Message    string
	Detail     string
	Hint       string
	Position   int // of the fault in the statement, counted in characters from 1; 0 when not given
	Where      string
	Schema     string
	Table      string
	Column     string
	DataType   string
	Constraint string
	// Line is the line of a file of statements that Position falls on. Only
	// running a file sets it.
	Line int
	// guarded is set for a statement that was sent with its values apart
	// from its text. The server's words about such a statement can repeat
	// the values: "Key (token)=(...) already exists", "Failing row contains
	// (...)", "invalid input syntax for type integer: ...". An error's text
	// ends up in logs and on pages, so Error leaves those words out; they
	// stay in Message and Detail for code that asks for them by name.
	guarded bool
}

func (e *Error) Error() string {
	var b strings.Builder
	// Class 22 is "data exception": a value that does not fit, quoted in
	// the message itself.
	if e.guarded && strings.HasPrefix(e.Code, "22") {
		b.WriteString("a value given to the statement does not fit its type or its limits")
	} else {
		b.WriteString(e.Message)
	}
	if e.Line > 0 {
		fmt.Fprintf(&b, " (line %d)", e.Line)
	}
	if e.Detail != "" && !e.guarded {
		b.WriteString(". " + e.Detail)
	}
	if e.Hint != "" {
		b.WriteString(". " + e.Hint)
	}
	fmt.Fprintf(&b, " [PostgreSQL error %s]", e.Code)
	return b.String()
}

// pgErrorCode is the SQLSTATE of the server error inside err, or "" when
// err is not one.
func pgErrorCode(err error) string {
	var pe *Error
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}

// pgParseError reads the body of an ErrorResponse or NoticeResponse: "one or
// more identified fields, followed by a zero byte as a terminator ...
// frontends should silently ignore fields of unrecognized type".
func pgParseError(body []byte) *Error {
	in := pgIn{b: body}
	e := &Error{}
	localSeverity := ""
	for {
		field := in.byte()
		if field == 0 || in.bad {
			break
		}
		v := in.str()
		switch field {
		case 'S':
			localSeverity = v
		case 'V': // the severity, never translated
			e.Severity = v
		case 'C':
			e.Code = v
		case 'M':
			e.Message = v
		case 'D':
			e.Detail = v
		case 'H':
			e.Hint = v
		case 'P':
			e.Position, _ = strconv.Atoi(v)
		case 'W':
			e.Where = v
		case 's':
			e.Schema = v
		case 't':
			e.Table = v
		case 'c':
			e.Column = v
		case 'd':
			e.DataType = v
		case 'n':
			e.Constraint = v
		}
	}
	if e.Severity == "" {
		e.Severity = localSeverity
	}
	if e.Message == "" {
		e.Message = "the database server reported an error without a message"
	}
	return e
}

// pgColumn is one column of a result, from a RowDescription.
type pgColumn struct {
	Name string
	OID  uint32 // "The object ID of the field's data type"
}

func pgParseRowDescription(body []byte) ([]pgColumn, error) {
	in := pgIn{b: body}
	n := in.int16()
	// A column is a name, its zero byte and 18 bytes more, so the count is
	// checked against what arrived before room is made for it.
	if n*19 > len(in.b) {
		return nil, fmt.Errorf("%w: a description of a result that ends too soon", errPgProtocol)
	}
	cols := make([]pgColumn, n)
	for i := range cols {
		cols[i].Name = in.str()
		in.int32() // the table the column comes from
		in.int16() // its number in that table
		cols[i].OID = uint32(in.int32())
		in.int16() // the type's size
		in.int32() // the type's modifier
		if format := in.int16(); format != 0 && !in.bad {
			return nil, fmt.Errorf("%w: column %q comes in binary although text was asked for", errPgProtocol, cols[i].Name)
		}
	}
	if in.bad {
		return nil, fmt.Errorf("%w: a description of a result that ends too soon", errPgProtocol)
	}
	return cols, nil
}

// pgParseDataRow returns the values of one row as parts of body. A nil
// value is NULL: "As a special case, -1 indicates a NULL column value."
func pgParseDataRow(body []byte, columns int) ([][]byte, error) {
	in := pgIn{b: body}
	n := in.int16()
	if n != columns {
		return nil, fmt.Errorf("%w: a row of %d values for a result of %d columns", errPgProtocol, n, columns)
	}
	row := make([][]byte, n)
	for i := range row {
		size := in.int32()
		if size == -1 {
			continue
		}
		v := in.take(int(size))
		if v == nil {
			v = []byte{} // a value of no bytes is not NULL
		}
		row[i] = v
	}
	if in.bad {
		return nil, fmt.Errorf("%w: a row that ends too soon", errPgProtocol)
	}
	return row, nil
}

// pgCommandTag reads a CommandComplete: the tag, and the row count that ends
// it for the commands that have one ("INSERT 0 3", "UPDATE 2", "SELECT 5").
func pgCommandTag(body []byte) (tag string, rows int64) {
	in := pgIn{b: body}
	tag = in.str()
	if i := strings.LastIndexByte(tag, ' '); i >= 0 {
		rows, _ = strconv.ParseInt(tag[i+1:], 10, 64)
	}
	return tag, rows
}
