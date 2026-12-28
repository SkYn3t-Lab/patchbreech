// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package tell

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

func init() {
	makers["matrix"] = maker{options: []string{"rooms", "room", "format", "title", "disabletls", "skiptlsverify"}, make: matrix}
}

var tags = regexp.MustCompile(`<[^>]*>`)

// matrix is matrix://[user]:password@host[:port]/?rooms=A,B. With no user
// the password is an access token. The calls are those of the Client-Server
// API, version 3: login, join, joined_rooms and send, the last with a
// transaction ID, so that a try made again is not a second message.
func matrix(u *url.URL, q url.Values) (func(context.Context, message) error, error) {
	user, password := "", ""
	if u.User != nil {
		user = u.User.Username()
		password, _ = u.User.Password()
		if _, has := u.User.Password(); !has {
			user, password = "", user
		}
	}
	if u.Host == "" || password == "" {
		return nil, errors.New("it is matrix://user:password@host/ or matrix://:TOKEN@host/")
	}
	format := strings.ToLower(q.Get("format"))
	if format != "" && format != "text" && format != "html" {
		return nil, errors.New("its format is text or html; markdown is not supported")
	}
	var rooms []string
	for _, key := range []string{"rooms", "room"} {
		for _, r := range strings.Split(q.Get(key), ",") {
			if r = strings.TrimSpace(r); r != "" {
				if r[0] != '#' && r[0] != '!' {
					r = "#" + r
				}
				rooms = append(rooms, r)
			}
		}
	}
	base := scheme(q, "matrix") + "://" + u.Host + "/_matrix/client/v3"
	insecure := yes(q, "skiptlsverify", false)
	return func(ctx context.Context, m message) error {
		token := password
		type answer struct {
			AccessToken string   `json:"access_token"`
			RoomID      string   `json:"room_id"`
			Joined      []string `json:"joined_rooms"`
		}
		ask := func(method, path string, body any) (answer, error) {
			var a answer
			r := request{method: method, url: base + path, header: http.Header{}, insecure: insecure}
			if token != "" {
				r.header.Set("Authorization", "Bearer "+token)
			}
			if body != nil {
				b, err := jsonBytes(body)
				if err != nil {
					return a, err
				}
				r.body = b
				r.header.Set("Content-Type", "application/json")
			}
			said, err := call(ctx, r)
			if err != nil {
				return a, err
			}
			if json.Unmarshal(said, &a) != nil {
				return a, errors.New("its answer cannot be read")
			}
			return a, nil
		}
		if user != "" {
			token = ""
			a, err := ask("POST", "/login", map[string]any{"type": "m.login.password", "identifier": map[string]any{"type": "m.id.user", "user": user}, "password": password, "initial_device_display_name": "patchbreech"})
			if err != nil {
				return err
			}
			if a.AccessToken == "" {
				return errors.New("the sign-in gave no token")
			}
			token = a.AccessToken
			// A sign-in makes a device; it is signed out again when done.
			defer ask("POST", "/logout", map[string]any{})
		}
		var ids []string
		var first error
		if len(rooms) == 0 {
			a, err := ask("GET", "/joined_rooms", nil)
			if err != nil {
				return err
			}
			ids = a.Joined
		}
		for _, room := range rooms {
			// Joining gives the ID of an alias, and changes nothing for a
			// room already joined.
			a, err := ask("POST", "/join/"+url.PathEscape(room), map[string]any{})
			if err != nil {
				if first == nil {
					first = err
				}
				continue
			}
			ids = append(ids, a.RoomID)
		}
		text := joined(titled(m, q), m.body)
		body := map[string]any{"msgtype": "m.text", "body": text}
		if format == "html" {
			body["format"] = "org.matrix.custom.html"
			body["formatted_body"] = strings.ReplaceAll(text, "\n", "<br>\n")
			body["body"] = tags.ReplaceAllString(text, "")
		}
		for _, id := range ids {
			txn := make([]byte, 12)
			rand.Read(txn)
			if _, err := ask("PUT", "/rooms/"+url.PathEscape(id)+"/send/m.room.message/"+hex.EncodeToString(txn), body); err != nil && first == nil {
				first = err
			}
		}
		if len(ids) == 0 && first == nil {
			return errors.New("the account is in no room: name one with rooms= in the address")
		}
		return first
	}, nil
}
