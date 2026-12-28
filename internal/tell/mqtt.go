// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package tell

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
)

func init() {
	m := maker{options: []string{"qos", "retained", "clientid", "cleansession", "disabletls", "skiptlsverify", "disabletlsverification", "websocketpath"}, make: mqtt}
	makers["mqtt"], makers["mqtts"] = m, m
}

// mqtt is mqtt://[user:password@]host[:port]/TOPIC, or mqtts:// with TLS. It
// publishes the message's text and no more, with MQTT 3.1.1 (OASIS standard,
// sections 3.1 to 3.7), at the quality of service the address names.
func mqtt(u *url.URL, q url.Values) (func(context.Context, message) error, error) {
	topic := strings.TrimPrefix(u.Path, "/")
	if topic == "" || strings.ContainsAny(topic, "+#\x00") || len(topic) > 65535 {
		return nil, errors.New("it is mqtt://host/TOPIC, and a topic has no \"+\" or \"#\"")
	}
	if q.Get("websocketpath") != "" {
		return nil, errors.New("MQTT over WebSocket is not supported: use the broker's plain or TLS port")
	}
	secure := u.Scheme == "mqtts" && !yes(q, "disabletls", false)
	if u.Scheme == "mqtts" && !secure {
		scheme(q, "mqtt") // says it goes in the clear
	}
	host, port := u.Hostname(), u.Port()
	if host == "" {
		host = "localhost"
	}
	if port == "" {
		port = "1883"
		if secure {
			port = "8883"
		}
	}
	qos := 0
	if v := q.Get("qos"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > 2 {
			return nil, errors.New("qos is 0, 1 or 2")
		}
		qos = n
	}
	user, password, hasPassword := "", "", false
	if u.User != nil {
		user = u.User.Username()
		password, hasPassword = u.User.Password()
	}
	if hasPassword && user == "" {
		return nil, errors.New("MQTT 3.1.1 takes a password only with a user name")
	}
	insecure := yes(q, "skiptlsverify", yes(q, "disabletlsverification", false))
	return func(ctx context.Context, m message) error {
		id := q.Get("clientid")
		if id == "" {
			// A broker need take no more than 23 letters and digits.
			b := make([]byte, 6)
			rand.Read(b)
			id = "patchbreech" + hex.EncodeToString(b)
		}
		return again(ctx, func() error {
			ctx, cancel := context.WithTimeout(ctx, callTimeout)
			defer cancel()
			conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(host, port))
			if err != nil {
				return network(err)
			}
			defer conn.Close()
			deadline, _ := ctx.Deadline()
			conn.SetDeadline(deadline)
			if secure {
				t := tls.Client(conn, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12, InsecureSkipVerify: insecure})
				if err := t.HandshakeContext(ctx); err != nil {
					return network(err)
				}
				conn = t
			}
			// A session kept by the broker is one asked for by name.
			clean := yes(q, "cleansession", true) || q.Get("clientid") == ""
			var flags byte
			if clean {
				flags |= 0x02
			}
			payload := mqttString(id)
			if user != "" {
				flags |= 0x80
				payload = append(payload, mqttString(user)...)
			}
			if hasPassword {
				flags |= 0x40
				payload = append(payload, mqttString(password)...)
			}
			connect := append(mqttString("MQTT"), 4, flags, 0, 60) // level 4 is 3.1.1; keep alive 60 s
			r := bufio.NewReader(conn)
			if _, err := conn.Write(mqttPacket(0x10, append(connect, payload...))); err != nil {
				return network(err)
			}
			kind, body, err := mqttRead(r)
			if err != nil {
				return network(err)
			}
			if kind != 0x20 || len(body) != 2 {
				return errors.New("its answer is not that of an MQTT broker")
			}
			if body[1] != 0 {
				why := map[byte]string{1: "it does not speak MQTT 3.1.1", 2: "it refused the client ID", 4: "the user name or password was refused", 5: "the client is not allowed to connect"}[body[1]]
				if body[1] == 3 {
					return later{err: errors.New("the broker is unavailable")}
				}
				if why == "" {
					why = "it refused the connection"
				}
				return errors.New(why)
			}
			head := byte(0x30) | byte(qos<<1)
			if yes(q, "retained", false) {
				head |= 1
			}
			publish := mqttString(topic)
			if qos > 0 {
				publish = append(publish, 0, 1) // the one packet of this session
			}
			if _, err := conn.Write(mqttPacket(head, append(publish, m.body...))); err != nil {
				return network(err)
			}
			expect := func(want byte) error {
				kind, body, err := mqttRead(r)
				if err != nil {
					return network(err)
				}
				if kind&0xf0 != want || len(body) < 2 || body[0] != 0 || body[1] != 1 {
					return errors.New("the broker did not confirm the message")
				}
				return nil
			}
			switch qos {
			case 1: // PUBACK
				if err := expect(0x40); err != nil {
					return err
				}
			case 2: // PUBREC, PUBREL, PUBCOMP
				if err := expect(0x50); err != nil {
					return err
				}
				if _, err := conn.Write(mqttPacket(0x62, []byte{0, 1})); err != nil {
					return network(err)
				}
				if err := expect(0x70); err != nil {
					return err
				}
			}
			conn.Write([]byte{0xe0, 0}) // DISCONNECT
			return nil
		})
	}, nil
}

func mqttString(s string) []byte {
	return append([]byte{byte(len(s) >> 8), byte(len(s))}, s...)
}

// mqttPacket puts the fixed header before a body: the type and flags, and
// the length in groups of seven bits (section 2.2.3).
func mqttPacket(head byte, body []byte) []byte {
	out := []byte{head}
	for n := len(body); ; {
		b := byte(n % 128)
		if n /= 128; n > 0 {
			b |= 128
		}
		out = append(out, b)
		if n == 0 {
			break
		}
	}
	return append(out, body...)
}

func mqttRead(r *bufio.Reader) (byte, []byte, error) {
	head, err := r.ReadByte()
	if err != nil {
		return 0, nil, err
	}
	n, shift := 0, 0
	for {
		b, err := r.ReadByte()
		if err != nil {
			return 0, nil, err
		}
		n |= int(b&127) << shift
		if b&128 == 0 {
			break
		}
		if shift += 7; shift > 21 {
			return 0, nil, fmt.Errorf("a length that cannot be")
		}
	}
	if n > answerMost {
		return 0, nil, errors.New("an answer longer than is read")
	}
	body := make([]byte, n)
	_, err = io.ReadFull(r, body)
	return head, body, err
}
