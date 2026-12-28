// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package tell

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

func init() {
	makers["ntfy"] = maker{options: []string{"priority", "tags", "title", "token", "click", "actions", "delay", "email", "disabletls", "skiptlsverify"}, make: ntfy}
	makers["gotify"] = maker{options: []string{"title", "priority", "disabletls", "skiptlsverify", "extras", "useheader"}, make: gotify}
	// The encryption parameters are listed to be refused, not left out.
	makers["pushover"] = maker{options: []string{"devices", "title", "priority", "retry", "expire", "encryptionkey", "key"}, make: pushover}
	makers["generic"] = maker{open: true, make: generic}
}

// ntfy is ntfy://[user:password@]host[/base]/TOPIC. The message is published
// as JSON to the server's root (docs.ntfy.sh, "Publish as JSON"), which
// keeps a title in any language whole. A message is at most 4096 bytes.
func ntfy(u *url.URL, q url.Values) (func(context.Context, message) error, error) {
	host := u.Host
	if host == "" {
		host = "ntfy.sh"
	}
	path := strings.Trim(u.Path, "/")
	base, topic := "", path
	if i := strings.LastIndexByte(path, '/'); i >= 0 {
		base, topic = path[:i+1], path[i+1:]
	}
	if topic == "" {
		return nil, errors.New("it is ntfy://host/TOPIC")
	}
	priority := 0
	if v := strings.ToLower(q.Get("priority")); v != "" {
		var known bool
		priority, known = map[string]int{"1": 1, "min": 1, "2": 2, "low": 2, "3": 3, "default": 3, "4": 4, "high": 4, "5": 5, "max": 5, "urgent": 5}[v]
		if !known {
			return nil, errors.New("its priority is a number from 1 to 5")
		}
	}
	header := http.Header{}
	if token := q.Get("token"); token != "" {
		header.Set("Authorization", "Bearer "+token)
	} else if u.User != nil {
		p, _ := u.User.Password()
		r := http.Request{Header: header}
		r.SetBasicAuth(u.User.Username(), p)
	}
	to := scheme(q, "ntfy") + "://" + host + "/" + base
	return func(ctx context.Context, m message) error {
		for _, part := range split(m.body, 4096, true) {
			p := priority
			if p == 0 {
				p = map[string]int{"info": 3, "warning": 4, "error": 5}[m.level]
			}
			body := map[string]any{"topic": topic, "message": part, "priority": p}
			if t := titled(m, q); t != "" {
				body["title"] = t
			}
			if v := q.Get("tags"); v != "" {
				body["tags"] = strings.Split(v, ",")
			}
			for _, key := range []string{"click", "delay", "email"} {
				if v := q.Get(key); v != "" {
					body[key] = v
				}
			}
			if v := q.Get("actions"); v != "" {
				actions, err := rawJSON(v)
				if err != nil {
					return errors.New("the actions of its address are not JSON")
				}
				body["actions"] = actions
			}
			if _, err := postJSON(ctx, to, header.Clone(), body, yes(q, "skiptlsverify", false)); err != nil {
				return err
			}
		}
		return nil
	}, nil
}

// gotify is gotify://host[:port][/path]/TOKEN, sent to POST /message
// (gotify.net, "Push messages").
func gotify(u *url.URL, q url.Values) (func(context.Context, message) error, error) {
	path := strings.Trim(u.Path, "/")
	base, token := "", path
	if i := strings.LastIndexByte(path, '/'); i >= 0 {
		base, token = "/"+path[:i], path[i+1:]
	}
	if u.Host == "" || token == "" {
		return nil, errors.New("it is gotify://host/TOKEN, the token of a Gotify application")
	}
	priority, set := 0, q.Get("priority") != ""
	if set {
		n, err := strconv.Atoi(q.Get("priority"))
		if err != nil {
			return nil, errors.New("its priority is not a number")
		}
		priority = n
	}
	to := scheme(q, "gotify") + "://" + u.Host + base + "/message"
	header := http.Header{}
	if yes(q, "useheader", true) {
		header.Set("X-Gotify-Key", token)
	} else {
		to += "?token=" + url.QueryEscape(token)
	}
	return func(ctx context.Context, m message) error {
		body := map[string]any{"message": m.body}
		if t := titled(m, q); t != "" {
			body["title"] = t
		}
		switch {
		case set:
			body["priority"] = priority
		case m.level == "warning":
			body["priority"] = 5
		case m.level == "error":
			body["priority"] = 8
		}
		if v := q.Get("extras"); v != "" {
			extras, err := rawJSON(v)
			if err != nil {
				return errors.New("the extras of its address are not JSON")
			}
			body["extras"] = extras
		}
		_, err := postJSON(ctx, to, header.Clone(), body, yes(q, "skiptlsverify", false))
		return err
	}, nil
}

// pushover is pushover://shoutrrr:API_TOKEN@USER_KEY/. A message is at most
// 1024 characters and a title 250 (pushover.net/api).
func pushover(u *url.URL, q url.Values) (func(context.Context, message) error, error) {
	token := ""
	if u.User != nil {
		token, _ = u.User.Password()
	}
	if token == "" || u.Host == "" {
		return nil, errors.New("it is pushover://shoutrrr:API_TOKEN@USER_KEY/")
	}
	if q.Get("encryptionkey") != "" || q.Get("key") != "" {
		return nil, errors.New("end-to-end encryption is not supported, and nothing is sent in the clear to an address that asks for it: remove the key to send without it")
	}
	return func(ctx context.Context, m message) error {
		for _, part := range split(m.body, 1024, false) {
			form := url.Values{"token": {token}, "user": {u.Host}, "message": {part}}
			if t := titled(m, q); t != "" {
				form.Set("title", split(t, 250, false)[0])
			}
			if v := q.Get("devices"); v != "" {
				form.Set("device", v)
			}
			priority := q.Get("priority")
			if priority == "" && m.level == "error" {
				priority = "1"
			}
			if priority != "" {
				form.Set("priority", priority)
			}
			// An emergency must say how often and for how long.
			if priority == "2" {
				for key, def := range map[string]string{"retry": "15m", "expire": "1h"} {
					v := q.Get(key)
					if v == "" {
						v = def
					}
					d, err := duration(v)
					if err != nil {
						return errors.New("the " + key + " of its address is not a time such as 30s or 15m")
					}
					form.Set(key, strconv.Itoa(int(d.Seconds())))
				}
			}
			if _, err := postForm(ctx, "https://api.pushover.net/1/messages.json", form); err != nil {
				return err
			}
		}
		return nil
	}, nil
}

// generic is generic://host/path, or generic+https://host/path: the message
// in a POST, as text, or with template=json in a JSON object. "@name" adds a
// header and "$name" a field; other parameters go to the other side, "__"
// before one that would otherwise be read here.
func generic(u *url.URL, q url.Values) (func(context.Context, message) error, error) {
	options := map[string]string{}
	forward := url.Values{}
	header := http.Header{}
	fields := map[string]string{}
	for key, v := range q {
		value := v[0]
		switch low := strings.ToLower(key); {
		case strings.HasPrefix(key, "@"):
			header.Set(headerName(key[1:]), value)
		case strings.HasPrefix(key, "$"):
			fields[key[1:]] = value
		case strings.HasPrefix(key, "__"):
			forward[key[2:]] = v
		case low == "contenttype" || low == "disabletls" || low == "template" || low == "titlekey" || low == "messagekey" || low == "method" || low == "title" || low == "skiptlsverify":
			options[low] = value
		default:
			forward[key] = v
		}
	}
	as := url.Values{}
	for k, v := range options {
		as.Set(k, v)
	}
	to := *u
	switch u.Scheme {
	case "generic+http":
		to.Scheme = scheme(url.Values{"disabletls": {"yes"}}, "generic")
	case "generic+https":
		to.Scheme = "https"
	case "generic":
		to.Scheme = scheme(as, "generic")
	default:
		return nil, errors.New("it begins with generic://, generic+https:// or generic+http://")
	}
	to.RawQuery, to.Fragment = forward.Encode(), ""
	if to.Host == "" {
		return nil, errors.New("it names no host")
	}
	if t := options["template"]; t != "" && !strings.EqualFold(t, "json") {
		return nil, errors.New("the one template it knows is template=json")
	}
	if to.User != nil {
		p, _ := to.User.Password()
		r := http.Request{Header: header}
		r.SetBasicAuth(to.User.Username(), p)
		to.User = nil
	}
	method := strings.ToUpper(options["method"])
	if method == "" {
		method = "POST"
	}
	key := func(name, def string) string {
		if v := options[name]; v != "" {
			return v
		}
		return def
	}
	return func(ctx context.Context, m message) error {
		h := header.Clone()
		contentType := "text/plain; charset=utf-8"
		body := []byte(m.body)
		if options["template"] != "" {
			object := map[string]string{key("messagekey", "message"): m.body}
			if t := titled(m, as); t != "" {
				object[key("titlekey", "title")] = t
			}
			for k, v := range fields {
				object[k] = v
			}
			b, err := jsonBytes(object)
			if err != nil {
				return err
			}
			body, contentType = b, "application/json"
		}
		h.Set("Content-Type", key("contenttype", contentType))
		_, err := call(ctx, request{method: method, url: to.String(), header: h, body: body, insecure: yes(as, "skiptlsverify", false)})
		return err
	}, nil
}

// headerName makes a header's name of the way the address writes it:
// "acceptLanguage" is Accept-Language.
func headerName(s string) string {
	var b strings.Builder
	last := rune(0)
	for _, r := range s {
		if r >= 'A' && r <= 'Z' && (last >= 'a' && last <= 'z' || last >= '0' && last <= '9') {
			b.WriteByte('-')
		}
		b.WriteRune(r)
		last = r
	}
	return http.CanonicalHeaderKey(b.String())
}
