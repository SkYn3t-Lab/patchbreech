// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package agent

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"net"
	"strconv"
	"strings"
	"time"
)

// SNMP, for reading three things a device says about itself. Written from
// RFC 3416 (the operations), RFC 3412 (version 3's message), RFC 3414 (who
// is asking, and keeping it from being changed), RFC 3826 (AES) and
// RFC 7860 (SHA-2). It only ever sends a GetRequest.

const (
	oidSysDescr    = "1.3.6.1.2.1.1.1.0"
	oidSysObjectID = "1.3.6.1.2.1.1.2.0"
	oidSysName     = "1.3.6.1.2.1.1.5.0"

	berInt      = 0x02
	berOctets   = 0x04
	berNull     = 0x05
	berOID      = 0x06
	berSeq      = 0x30
	pduGet      = 0xa0
	pduResponse = 0xa2
	pduReport   = 0xa8

	usmStats = "1.3.6.1.6.3.15.1.1."
	// snmpMost is the largest answer read: a datagram holds no more.
	snmpMost = 65535
)

type snmpAuth struct {
	new func() hash.Hash
	// mac is how many octets of the digest go with a message.
	mac int
}

// RFC 3414 gives SHA-1 (12 octets), RFC 7860 SHA-256 (24) and SHA-512 (48).
var snmpAuths = map[string]snmpAuth{"sha1": {sha1.New, 12}, "sha256": {sha256.New, 24}, "sha512": {sha512.New, 48}}

type snmpLogin struct {
	community string // version 2c, and nothing else set
	user      string
	auth      snmpAuth
	password  string
	privacy   string // empty: not encrypted
}

// snmpKey turns a password into the key of one device: RFC 3414, A.2.
func snmpKey(h func() hash.Hash, password string, engine []byte) []byte {
	d := h()
	const all = 1 << 20
	block := make([]byte, 64)
	for n, at := 0, 0; n < all; n += len(block) {
		for i := range block {
			block[i] = password[at%len(password)]
			at++
		}
		d.Write(block)
	}
	ku := d.Sum(nil)
	d = h()
	d.Write(ku)
	d.Write(engine)
	d.Write(ku)
	return d.Sum(nil)
}

func ber(tag byte, parts ...[]byte) []byte {
	n := 0
	for _, p := range parts {
		n += len(p)
	}
	out := []byte{tag}
	switch {
	case n < 128:
		out = append(out, byte(n))
	case n < 256:
		out = append(out, 0x81, byte(n))
	default:
		out = append(out, 0x82, byte(n>>8), byte(n))
	}
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func berNumber(v int64) []byte {
	b := binary.BigEndian.AppendUint64(nil, uint64(v))
	for len(b) > 1 && (b[0] == 0 && b[1] < 0x80 || b[0] == 0xff && b[1] >= 0x80) {
		b = b[1:]
	}
	return ber(berInt, b)
}

func berName(oid string) []byte {
	var n []uint64
	for _, s := range strings.Split(oid, ".") {
		v, _ := strconv.ParseUint(s, 10, 32)
		n = append(n, v)
	}
	out := []byte{byte(n[0]*40 + n[1])}
	for _, v := range n[2:] {
		var part []byte
		part = append(part, byte(v&0x7f))
		for v >>= 7; v > 0; v >>= 7 {
			part = append([]byte{byte(v&0x7f) | 0x80}, part...)
		}
		out = append(out, part...)
	}
	return ber(berOID, out)
}

var errBER = errors.New("the device's answer is not a well formed SNMP message")

// berNext takes one value off the front of b.
func berNext(b []byte) (tag byte, value, rest []byte, err error) {
	if len(b) < 2 {
		return 0, nil, nil, errBER
	}
	tag, n, at := b[0], int(b[1]), 2
	if n >= 128 {
		k := n & 0x7f
		if k == 0 || k > 3 || len(b) < 2+k {
			return 0, nil, nil, errBER
		}
		n = 0
		for _, c := range b[2 : 2+k] {
			n = n<<8 | int(c)
		}
		at += k
	}
	if n > len(b)-at {
		return 0, nil, nil, errBER
	}
	return tag, b[at : at+n], b[at+n:], nil
}

// berParts are the values inside a constructed one.
func berParts(b []byte, want int) ([][]byte, []byte, error) {
	var values [][]byte
	var tags []byte
	for len(b) > 0 {
		tag, v, rest, err := berNext(b)
		if err != nil {
			return nil, nil, err
		}
		values, tags, b = append(values, v), append(tags, tag), rest
	}
	if len(values) < want {
		return nil, nil, errBER
	}
	return values, tags, nil
}

func berValue(b []byte) (n int64) {
	for i, c := range b {
		if i == 0 && c >= 0x80 {
			n = -1
		}
		n = n<<8 | int64(c)
	}
	return n
}

func berOIDText(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	out := []string{strconv.Itoa(int(b[0]) / 40), strconv.Itoa(int(b[0]) % 40)}
	v := uint64(0)
	for _, c := range b[1:] {
		v = v<<7 | uint64(c&0x7f)
		if c < 0x80 {
			out = append(out, strconv.FormatUint(v, 10))
			v = 0
		}
	}
	return strings.Join(out, ".")
}

func snmpPDU(id int32, oids []string) []byte {
	var binds [][]byte
	for _, o := range oids {
		binds = append(binds, ber(berSeq, berName(o), ber(berNull)))
	}
	return ber(pduGet, berNumber(int64(id)), berNumber(0), berNumber(0), ber(berSeq, binds...))
}

type snmpAnswer struct {
	tag    byte
	id     int64
	status int64
	values map[string]string
}

func parsePDU(tag byte, body []byte) (snmpAnswer, error) {
	a := snmpAnswer{tag: tag, values: map[string]string{}}
	f, _, err := berParts(body, 4)
	if err != nil {
		return a, err
	}
	a.id, a.status = berValue(f[0]), berValue(f[1])
	binds, _, err := berParts(f[3], 0)
	if err != nil {
		return a, err
	}
	for _, b := range binds {
		kv, tags, err := berParts(b, 2)
		if err != nil {
			return a, err
		}
		name := berOIDText(kv[0])
		switch tags[1] {
		case berOctets:
			a.values[name] = string(kv[1])
		case berOID:
			a.values[name] = berOIDText(kv[1])
		case 0x80, 0x81, 0x82: // noSuchObject, noSuchInstance, endOfMibView
		default:
			a.values[name] = strconv.FormatInt(berValue(kv[1]), 10)
		}
	}
	return a, nil
}

// snmpEngine is what a version 3 device says of itself before it can be
// asked anything.
type snmpEngine struct {
	id          []byte
	boots, time int64
}

// message3 builds one version 3 message. salt is used only when it is
// encrypted.
func (l snmpLogin) message3(msgID int32, e snmpEngine, authed bool, salt uint64, pdu []byte) ([]byte, error) {
	flags := byte(4) // reportable
	user, authParams, privParams := "", []byte{}, []byte{}
	scoped := ber(berSeq, ber(berOctets, e.id), ber(berOctets), pdu)
	if authed {
		flags |= 1
		user = l.user
		authParams = make([]byte, l.auth.mac)
		if l.privacy != "" {
			flags |= 2
			privParams = binary.BigEndian.AppendUint64(nil, salt)
			block, err := aes.NewCipher(snmpKey(l.auth.new, l.privacy, e.id)[:16])
			if err != nil {
				return nil, err
			}
			enc := make([]byte, len(scoped))
			//lint:ignore SA1019 RFC 3826 is CFB
			cipher.NewCFBEncrypter(block, snmpIV(e, privParams)).XORKeyStream(enc, scoped)
			scoped = ber(berOctets, enc)
		}
	}
	msg := func(mac []byte) []byte {
		sec := ber(berSeq, ber(berOctets, e.id), berNumber(e.boots), berNumber(e.time), ber(berOctets, []byte(user)), ber(berOctets, mac), ber(berOctets, privParams))
		return ber(berSeq, berNumber(3),
			ber(berSeq, berNumber(int64(msgID)), berNumber(snmpMost), ber(berOctets, []byte{flags}), berNumber(3)),
			ber(berOctets, sec), scoped)
	}
	if !authed {
		return msg(nil), nil
	}
	mac := hmac.New(l.auth.new, snmpKey(l.auth.new, l.password, e.id))
	mac.Write(msg(authParams))
	return msg(mac.Sum(nil)[:l.auth.mac]), nil
}

func snmpIV(e snmpEngine, salt []byte) []byte {
	iv := binary.BigEndian.AppendUint32(nil, uint32(e.boots))
	iv = binary.BigEndian.AppendUint32(iv, uint32(e.time))
	return append(iv, salt...)
}

// open3 reads a version 3 message, and says whether it was signed with the
// user's key and held together.
func (l snmpLogin) open3(b []byte) (msgID int64, e snmpEngine, authed bool, answer snmpAnswer, err error) {
	tag, body, _, err := berNext(b)
	if err != nil || tag != berSeq {
		return 0, e, false, answer, errBER
	}
	f, tags, err := berParts(body, 4)
	if err != nil {
		return 0, e, false, answer, err
	}
	head, _, err := berParts(f[1], 4)
	if err != nil || len(head[2]) != 1 {
		return 0, e, false, answer, errBER
	}
	msgID, flags := berValue(head[0]), head[2][0]
	_, secBody, _, err := berNext(f[2])
	if err != nil {
		return 0, e, false, answer, err
	}
	sec, _, err := berParts(secBody, 6)
	if err != nil {
		return 0, e, false, answer, err
	}
	e = snmpEngine{id: append([]byte(nil), sec[0]...), boots: berValue(sec[1]), time: berValue(sec[2])}
	if flags&1 != 0 {
		got := append([]byte(nil), sec[4]...)
		// The digest was made over the message with its own place zeroed.
		// sec[4] is a slice of b, so zeroing it there does that.
		copy(sec[4], make([]byte, len(sec[4])))
		mac := hmac.New(l.auth.new, snmpKey(l.auth.new, l.password, e.id))
		mac.Write(b)
		copy(sec[4], got)
		if len(got) != l.auth.mac || !hmac.Equal(got, mac.Sum(nil)[:l.auth.mac]) {
			return msgID, e, false, answer, errors.New("the device's answer is not signed with this user's password, so it was not used")
		}
		authed = true
	}
	scopedTag, scoped := tags[3], f[3]
	if flags&2 != 0 {
		if !authed || l.privacy == "" || scopedTag != berOctets || len(sec[5]) != 8 {
			return msgID, e, authed, answer, errBER
		}
		block, err := aes.NewCipher(snmpKey(l.auth.new, l.privacy, e.id)[:16])
		if err != nil {
			return msgID, e, authed, answer, err
		}
		plain := make([]byte, len(scoped))
		//lint:ignore SA1019 RFC 3826 is CFB
		cipher.NewCFBDecrypter(block, snmpIV(e, sec[5])).XORKeyStream(plain, scoped)
		if scopedTag, scoped, _, err = berNext(plain); err != nil {
			return msgID, e, authed, answer, errors.New("the device's answer could not be decrypted: is the privacy password right?")
		}
	}
	if scopedTag != berSeq {
		return msgID, e, authed, answer, errBER
	}
	parts, ptags, err := berParts(scoped, 3)
	if err != nil {
		return msgID, e, authed, answer, err
	}
	answer, err = parsePDU(ptags[2], parts[2])
	return msgID, e, authed, answer, err
}

// snmpReportWords is why a device refused, from the counter its Report
// carries (RFC 3414, section 5).
func snmpReportWords(a snmpAnswer) error {
	for name := range a.values {
		switch strings.TrimSuffix(strings.TrimPrefix(name, usmStats), ".0") {
		case "1":
			return errors.New("the device does not allow this user this level of security: check whether it expects encryption")
		case "3":
			return errors.New("the device does not know this user name")
		case "5":
			return errors.New("the device did not accept the password, or the authentication method is not the one it expects")
		case "6":
			return errors.New("the device could not decrypt the request: check the privacy password and that it uses AES")
		}
	}
	return errors.New("the device refused the request without saying why")
}

type snmpExchange func(request []byte) ([]byte, error)

func snmpRandom() int32 {
	var b [4]byte
	rand.Read(b[:])
	return int32(binary.BigEndian.Uint32(b[:]) >> 1)
}

// snmpGet asks for some values. exchange sends one datagram and returns
// the answer.
func snmpGet(l snmpLogin, oids []string, exchange snmpExchange) (map[string]string, error) {
	id := snmpRandom()
	if l.community != "" {
		b, err := exchange(ber(berSeq, berNumber(1), ber(berOctets, []byte(l.community)), snmpPDU(id, oids)))
		if err != nil {
			return nil, err
		}
		_, body, _, err := berNext(b)
		if err != nil {
			return nil, err
		}
		f, tags, err := berParts(body, 3)
		if err != nil {
			return nil, err
		}
		a, err := parsePDU(tags[2], f[2])
		return checkedAnswer(a, err, id)
	}
	var salt [8]byte
	rand.Read(salt[:])
	// Discovery: an unsigned request that names no engine is answered with a
	// Report that does (RFC 3414, section 4).
	request, err := l.message3(id, snmpEngine{}, false, 0, snmpPDU(id, nil))
	if err != nil {
		return nil, err
	}
	b, err := exchange(request)
	if err != nil {
		return nil, err
	}
	_, engine, _, _, err := l.open3(b)
	if err != nil {
		return nil, err
	}
	if len(engine.id) < 5 {
		return nil, errors.New("the device did not say which SNMP engine it is: does it speak SNMP version 3?")
	}
	for attempt := 0; ; attempt++ {
		msg := snmpRandom()
		request, err := l.message3(msg, engine, true, binary.BigEndian.Uint64(salt[:])+uint64(attempt), snmpPDU(id, oids))
		if err != nil {
			return nil, err
		}
		b, err := exchange(request)
		if err != nil {
			return nil, err
		}
		gotID, again, authed, a, err := l.open3(b)
		if err != nil {
			return nil, err
		}
		if a.tag == pduReport {
			// A device that says the time is off has signed what it says, and
			// is asked once more with its time.
			if _, late := a.values[usmStats+"2.0"]; late && authed && attempt == 0 {
				engine = again
				continue
			}
			return nil, snmpReportWords(a)
		}
		if !authed || gotID != int64(msg) {
			return nil, errors.New("the device's answer is not signed or is not the answer to this request, so it was not used")
		}
		return checkedAnswer(a, nil, id)
	}
}

func checkedAnswer(a snmpAnswer, err error, id int32) (map[string]string, error) {
	switch {
	case err != nil:
		return nil, err
	case a.tag != pduResponse || a.id != int64(id):
		return nil, errors.New("the device's answer is not the answer to this request")
	case a.status != 0:
		return nil, fmt.Errorf("the device answered with SNMP error status %d", a.status)
	}
	return a.values, nil
}

// snmpUDP sends a datagram and waits for one back, three times.
func snmpUDP(ctx context.Context, address string) (snmpExchange, func(), error) {
	conn, err := (&net.Dialer{}).DialContext(ctx, "udp", address)
	if err != nil {
		return nil, nil, err
	}
	buf := make([]byte, snmpMost)
	return func(request []byte) ([]byte, error) {
		for try := 0; try < 3 && ctx.Err() == nil; try++ {
			conn.SetDeadline(time.Now().Add(3 * time.Second))
			if _, err := conn.Write(request); err != nil {
				return nil, err
			}
			n, err := conn.Read(buf)
			if err == nil {
				return append([]byte(nil), buf[:n]...), nil
			}
		}
		return nil, errors.New("nothing answered SNMP at " + address + ": is SNMP on, and may this machine ask? A device asked with a wrong community does not answer at all")
	}, func() { conn.Close() }, nil
}
