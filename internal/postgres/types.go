// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package postgres

// Go values to PostgreSQL values and back.
//
// Results always come in text form, which is the protocol's default
// ("zero (text)" in Bind, PostgreSQL 18 documentation, 54.7). The text of a
// timestamp or a bytea depends on settings of the session, so every
// connection is opened with DateStyle, TimeZone and bytea_output fixed (see
// pgSessionSettings); what is parsed here is the text those settings give:
//
//	8.4 Binary Data Types     https://www.postgresql.org/docs/18/datatype-binary.html
//	8.5 Date/Time Types       https://www.postgresql.org/docs/18/datatype-datetime.html

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"time"
)

// The object IDs of the built-in types this file treats specially. They are
// rows of the server's pg_type catalog that every PostgreSQL has under the
// same numbers; the test against a real server reads them back from it.
const (
	pgOIDBool        = 16
	pgOIDBytea       = 17
	pgOIDInt8        = 20
	pgOIDInt2        = 21
	pgOIDInt4        = 23
	pgOIDJSON        = 114
	pgOIDFloat4      = 700
	pgOIDFloat8      = 701
	pgOIDDate        = 1082
	pgOIDTimestamp   = 1114
	pgOIDTimestampTZ = 1184
	pgOIDJSONB       = 3802
)

var pgTypeTime = reflect.TypeOf(time.Time{})

// pgEncodeParam turns one Go value into a value for a statement.
//
//	nil, a nil pointer, a nil []byte    NULL
//	string                              as it is
//	whole numbers, floats, bool         their usual text
//	time.Time                           that moment, to the microsecond
//	[]byte                              those bytes, for a bytea column
//	json.RawMessage                     that text, for a json or jsonb column
//	a pointer to any of these           what it points to
//
// A []byte travels in binary form so that it reaches a bytea column
// unchanged; everything else travels as text and the server reads it as the
// type the statement needs there.
func pgEncodeParam(v any) (pgParam, error) {
	switch x := v.(type) {
	case nil:
		return pgParam{null: true}, nil
	case string:
		return pgParam{data: []byte(x)}, nil
	case json.RawMessage:
		if x == nil {
			return pgParam{null: true}, nil
		}
		return pgParam{data: x}, nil
	case []byte:
		if x == nil {
			return pgParam{null: true}, nil
		}
		return pgParam{data: x, binary: true}, nil
	case time.Time:
		return pgEncodeTime(x)
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Pointer:
		if rv.IsNil() {
			return pgParam{null: true}, nil
		}
		return pgEncodeParam(rv.Elem().Interface())
	case reflect.String:
		return pgParam{data: []byte(rv.String())}, nil
	case reflect.Bool:
		return pgParam{data: []byte(strconv.FormatBool(rv.Bool()))}, nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if rv.Type() == reflect.TypeOf(time.Duration(0)) {
			break // a count of nanoseconds is not what anyone means to store
		}
		return pgParam{data: strconv.AppendInt(nil, rv.Int(), 10)}, nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return pgParam{data: strconv.AppendUint(nil, rv.Uint(), 10)}, nil
	case reflect.Float32, reflect.Float64:
		f := rv.Float()
		switch {
		case math.IsNaN(f):
			return pgParam{data: []byte("NaN")}, nil
		case math.IsInf(f, 1):
			return pgParam{data: []byte("Infinity")}, nil
		case math.IsInf(f, -1):
			return pgParam{data: []byte("-Infinity")}, nil
		}
		return pgParam{data: strconv.AppendFloat(nil, f, 'g', -1, rv.Type().Bits())}, nil
	case reflect.Slice:
		if rv.Type().Elem().Kind() == reflect.Uint8 {
			if rv.IsNil() {
				return pgParam{null: true}, nil
			}
			return pgParam{data: rv.Bytes(), binary: true}, nil
		}
	}
	return pgParam{}, fmt.Errorf("a value of type %T cannot be sent to the database", v)
}

// pgEncodeTime writes a moment as PostgreSQL reads one (8.5.1.3): ISO 8601
// in UTC. PostgreSQL keeps microseconds, so anything finer is dropped here
// and not rounded there.
func pgEncodeTime(t time.Time) (pgParam, error) {
	t = t.UTC()
	if y := t.Year(); y < 1 || y > 9999 {
		return pgParam{}, fmt.Errorf("a time in the year %d cannot be sent to the database: only years 1 to 9999 can", y)
	}
	return pgParam{data: []byte(t.Format("2006-01-02 15:04:05.999999Z"))}, nil
}

// pgEncodeParams does every value of a statement, and says which one failed.
func pgEncodeParams(args []any) ([]pgParam, error) {
	params := make([]pgParam, len(args))
	for i, a := range args {
		p, err := pgEncodeParam(a)
		if err != nil {
			return nil, fmt.Errorf("value $%d: %w", i+1, err)
		}
		params[i] = p
	}
	return params, nil
}

// pgScanValue reads one value of a result into what dest points to.
//
//	*string                    any column, as its text
//	*int, *int64, ...          whole numbers
//	*float64, *float32         numbers
//	*bool                      boolean
//	*time.Time                 timestamp with time zone (also timestamp and date, taken as UTC)
//	*[]byte                    bytea as its bytes; any other column as its text, so JSON as it was stored
//	*json.RawMessage           the same as *[]byte
//	*any                       whichever of the above fits the column
//
// NULL goes into a nil []byte or json.RawMessage, a nil any, or a nil
// pointer when dest points to a pointer (**string, **time.Time, ...).
// Anything else has no way to hold NULL, and that is an error and not a
// silent zero.
func pgScanValue(col pgColumn, src []byte, dest any) error {
	if p, ok := dest.(*any); ok {
		if p == nil {
			return fmt.Errorf("column %q: a nil pointer was given to read it into", col.Name)
		}
		v, err := pgNaturalValue(col, src)
		if err != nil {
			return fmt.Errorf("column %q: %w", col.Name, err)
		}
		*p = v
		return nil
	}
	rv := reflect.ValueOf(dest)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return fmt.Errorf("column %q: a value of type %T was given to read it into, where a pointer is needed", col.Name, dest)
	}
	if err := pgScanInto(col, src, rv.Elem()); err != nil {
		return fmt.Errorf("column %q: %w", col.Name, err)
	}
	return nil
}

func pgScanInto(col pgColumn, src []byte, el reflect.Value) error {
	if el.Kind() == reflect.Pointer {
		if src == nil {
			el.Set(reflect.Zero(el.Type()))
			return nil
		}
		fresh := reflect.New(el.Type().Elem())
		if err := pgScanInto(col, src, fresh.Elem()); err != nil {
			return err
		}
		el.Set(fresh)
		return nil
	}
	if el.Kind() == reflect.Slice && el.Type().Elem().Kind() == reflect.Uint8 {
		if src == nil {
			el.Set(reflect.Zero(el.Type()))
			return nil
		}
		b, err := pgBytesOf(col, src)
		if err != nil {
			return err
		}
		el.SetBytes(b)
		return nil
	}
	if src == nil {
		return fmt.Errorf("it is NULL, which a %s cannot hold: read it into a pointer to one", el.Type())
	}
	text := string(src)
	if el.Type() == pgTypeTime {
		t, err := pgParseTime(col.OID, text)
		if err != nil {
			return err
		}
		el.Set(reflect.ValueOf(t))
		return nil
	}
	switch el.Kind() {
	case reflect.String:
		el.SetString(text)
	case reflect.Bool:
		b, err := pgParseBool(text)
		if err != nil {
			return err
		}
		el.SetBool(b)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, err := strconv.ParseInt(text, 10, el.Type().Bits())
		if err != nil {
			return fmt.Errorf("%q does not fit a %s", text, el.Type())
		}
		el.SetInt(n)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		n, err := strconv.ParseUint(text, 10, el.Type().Bits())
		if err != nil {
			return fmt.Errorf("%q does not fit a %s", text, el.Type())
		}
		el.SetUint(n)
	case reflect.Float32, reflect.Float64:
		f, err := strconv.ParseFloat(text, el.Type().Bits())
		if err != nil {
			return fmt.Errorf("%q does not fit a %s", text, el.Type())
		}
		el.SetFloat(f)
	default:
		return fmt.Errorf("it cannot be read into a %s", el.Type())
	}
	return nil
}

// pgBytesOf copies a value out of the message it arrived in. A bytea comes
// in the hex form of 8.4.1: "\x" and two digits for each byte.
func pgBytesOf(col pgColumn, src []byte) ([]byte, error) {
	if col.OID != pgOIDBytea {
		return append([]byte{}, src...), nil
	}
	if len(src) < 2 || src[0] != '\\' || src[1] != 'x' {
		return nil, errors.New("a bytea value did not arrive in hex form: this connection's bytea_output setting was changed")
	}
	out := make([]byte, hex.DecodedLen(len(src)-2))
	if _, err := hex.Decode(out, src[2:]); err != nil {
		return nil, errors.New("a bytea value arrived in hex form that cannot be read")
	}
	return out, nil
}

func pgParseBool(text string) (bool, error) {
	switch text {
	case "t", "true":
		return true, nil
	case "f", "false":
		return false, nil
	}
	return false, fmt.Errorf("%q is not a boolean", text)
}

// pgNaturalValue picks the Go type by the column's type, for a caller that
// did not choose one.
func pgNaturalValue(col pgColumn, src []byte) (any, error) {
	if src == nil {
		return nil, nil
	}
	text := string(src)
	switch col.OID {
	case pgOIDBool:
		return pgParseBool(text)
	case pgOIDInt2, pgOIDInt4, pgOIDInt8:
		return strconv.ParseInt(text, 10, 64)
	case pgOIDFloat4, pgOIDFloat8:
		return strconv.ParseFloat(text, 64)
	case pgOIDBytea:
		return pgBytesOf(col, src)
	case pgOIDJSON, pgOIDJSONB:
		return json.RawMessage(append([]byte{}, src...)), nil
	case pgOIDDate, pgOIDTimestamp, pgOIDTimestampTZ:
		return pgParseTime(col.OID, text)
	}
	return text, nil
}

// pgParseTime reads a date or timestamp in the ISO output style (8.5.2):
// "1997-12-17 07:37:16-08", with a fraction of a second when there is one
// and an offset from UTC of hours, hours and minutes, or hours, minutes and
// seconds. A timestamp without time zone and a date carry no offset and are
// taken as UTC.
func pgParseTime(oid uint32, text string) (time.Time, error) {
	if text == "infinity" || text == "-infinity" {
		return time.Time{}, fmt.Errorf("the value %q has no place among Go's times: read it into a string", text)
	}
	if strings.HasSuffix(text, " BC") {
		return time.Time{}, fmt.Errorf("the time %q is before year 1, which this program does not read: read it into a string", text)
	}
	var offset time.Duration
	layout := "2006-01-02 15:04:05.999999999"
	switch oid {
	case pgOIDDate:
		layout = "2006-01-02"
	case pgOIDTimestamp:
	case pgOIDTimestampTZ:
		// The date has "-" at 4 and 7; the sign of the offset comes after the time.
		i := strings.LastIndexAny(text, "+-")
		if i < len("2006-01-02 15:04:05") {
			return time.Time{}, fmt.Errorf("the time %q has no offset from UTC", text)
		}
		var err error
		if offset, err = pgParseOffset(text[i:]); err != nil {
			return time.Time{}, err
		}
		text = text[:i]
	default:
		return time.Time{}, errors.New("it is not a date or a timestamp, so it cannot be read into a time")
	}
	t, err := time.Parse(layout, text)
	if err != nil {
		return time.Time{}, fmt.Errorf("the time %q is not in the form this connection asked for: its DateStyle setting was changed, or the year is past 9999", text)
	}
	return t.Add(-offset), nil
}

// pgParseOffset reads "+05", "-03:30" or "+00:19:32".
func pgParseOffset(text string) (time.Duration, error) {
	sign := time.Duration(1)
	if text[0] == '-' {
		sign = -1
	}
	var total time.Duration
	unit := time.Hour
	parts := strings.Split(text[1:], ":")
	if len(parts) > 3 {
		return 0, fmt.Errorf("%q is not an offset from UTC", text)
	}
	for _, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || len(p) != 2 || n < 0 {
			return 0, fmt.Errorf("%q is not an offset from UTC", text)
		}
		total += time.Duration(n) * unit
		unit /= 60
	}
	return sign * total, nil
}
