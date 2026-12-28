// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package tell

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

func init() {
	makers["discord"] = maker{options: []string{"thread_id", "thread_name", "username", "avatar", "title", "splitlines"}, make: discord}
	makers["slack"] = maker{options: []string{"botname", "icon", "color", "title", "thread_ts"}, make: slack}
	makers["teams"] = maker{options: []string{"host", "color", "title"}, make: teams}
	makers["telegram"] = maker{options: []string{"chats", "notification", "preview", "parsemode", "title", "apiurl", "skiptlsverify"}, make: telegram}
	makers["signal"] = maker{options: []string{"token", "disabletls", "skiptlsverify", "textmode", "title", "recipients", "to", "notify_self"}, make: signalMaker}
}

// secretOf is the whole of the part before the "@", which in some
// addresses is one token with a colon in it.
func secretOf(u *url.URL) string {
	if u.User == nil {
		return ""
	}
	if p, ok := u.User.Password(); ok {
		return u.User.Username() + ":" + p
	}
	return u.User.Username()
}

// discord is discord://TOKEN@WEBHOOK_ID. The webhook is executed as Discord
// documents it (resources, webhook, "Execute Webhook"): content of up to
// 2000 characters, and wait=true so that success means it was saved.
func discord(u *url.URL, q url.Values) (func(context.Context, message) error, error) {
	token, id := secretOf(u), u.Host
	if token == "" || id == "" || strings.Trim(id, "0123456789") != "" {
		return nil, errors.New("it is discord://TOKEN@WEBHOOK_ID, and the ID is a number")
	}
	query := url.Values{"wait": {"true"}}
	if t := q.Get("thread_id"); t != "" {
		query.Set("thread_id", t)
	}
	to := "https://discord.com/api/v10/webhooks/" + id + "/" + url.PathEscape(token) + "?" + query.Encode()
	return func(ctx context.Context, m message) error {
		for n, part := range split(joined(titled(m, q), m.body), 2000, false) {
			body := map[string]any{"content": part, "allowed_mentions": map[string]any{"parse": []string{}}}
			for from, field := range map[string]string{"username": "username", "avatar": "avatar_url"} {
				if v := q.Get(from); v != "" {
					body[field] = v
				}
			}
			if v := q.Get("thread_name"); v != "" && n == 0 {
				body["thread_name"] = v
			}
			if _, err := postJSON(ctx, to, nil, body, false); err != nil {
				return err
			}
		}
		return nil
	}, nil
}

// slack is slack://hook:A-B-C@webhook for an incoming webhook,
// slack://xoxb:TOKEN@CHANNEL for a bot, or the older slack://[name@]A/B/C.
func slack(u *url.URL, q url.Values) (func(context.Context, message) error, error) {
	botname, to, token, channel := q.Get("botname"), "", "", ""
	kind, secret := "", ""
	if u.User != nil {
		kind = u.User.Username()
		secret, _ = u.User.Password()
	}
	hook := func(parts []string) string {
		if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
			return ""
		}
		return "https://hooks.slack.com/services/" + url.PathEscape(parts[0]) + "/" + url.PathEscape(parts[1]) + "/" + url.PathEscape(parts[2])
	}
	switch {
	case kind == "hook" && secret != "":
		to = hook(strings.Split(secret, "-"))
	case (kind == "xoxb" || kind == "xoxp") && secret != "" && u.Host != "":
		to, token, channel = "https://slack.com/api/chat.postMessage", kind+"-"+secret, u.Host
	default:
		parts := append([]string{u.Host}, strings.Split(strings.Trim(u.Path, "/"), "/")...)
		if to = hook(parts); botname == "" {
			botname = kind
		}
	}
	if to == "" {
		return nil, errors.New("it is slack://hook:A-B-C@webhook, slack://xoxb:TOKEN@CHANNEL or slack://A/B/C")
	}
	return func(ctx context.Context, m message) error {
		text := m.body
		if t := titled(m, q); t != "" {
			text = "*" + t + "*\n" + text
		}
		// Slack reads these three as markup (formatting, "Escaping text").
		text = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(text)
		body := map[string]any{"text": text}
		if color := q.Get("color"); color != "" {
			body = map[string]any{"attachments": []any{map[string]any{"color": color, "text": text}}}
		}
		if botname != "" {
			body["username"] = botname
		}
		if icon := q.Get("icon"); strings.HasPrefix(icon, "http") {
			body["icon_url"] = icon
		} else if icon != "" {
			body["icon_emoji"] = ":" + strings.Trim(icon, ":") + ":"
		}
		if ts := q.Get("thread_ts"); ts != "" {
			body["thread_ts"] = ts
		}
		header := http.Header{}
		if token != "" {
			header.Set("Authorization", "Bearer "+token)
			body["channel"] = channel
		}
		answer, err := postJSON(ctx, to, header, body, false)
		if err != nil || token == "" {
			return err
		}
		// The bot interface answers 200 to what it refuses (chat.postMessage).
		var said struct {
			OK    bool
			Error string
		}
		if json.Unmarshal(answer, &said) != nil {
			return errors.New("its answer cannot be read")
		}
		if !said.OK {
			return fmt.Errorf("it refused the message: %s", errorCode(said.Error))
		}
		return nil
	}, nil
}

// errorCode keeps a service's short name for an error and nothing else of
// what it sent.
func errorCode(s string) string {
	if s == "" || len(s) > 60 || strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ_.") != "" {
		return "no reason that can be read"
	}
	return s
}

// teams is teams://?host=WORKFLOW_URL: a Workflows webhook, which takes an
// Adaptive Card (Microsoft's "Create Incoming Webhooks with Workflows").
func teams(u *url.URL, q url.Values) (func(context.Context, message) error, error) {
	to, err := url.Parse(q.Get("host"))
	if err != nil || to.Scheme != "https" || to.Host == "" {
		return nil, errors.New("it is teams://?host=WORKFLOW_URL, the https address of a Teams workflow, percent-encoded; the older webhook.office.com addresses no longer work and are not read")
	}
	colors := map[string]string{"red": "attention", "green": "good", "blue": "accent", "yellow": "warning", "orange": "warning", "accent": "accent", "good": "good", "warning": "warning", "attention": "attention", "dark": "dark", "light": "light", "default": "default"}
	return func(ctx context.Context, m message) error {
		block := func(text string, more map[string]any) map[string]any {
			b := map[string]any{"type": "TextBlock", "text": text, "wrap": true}
			for k, v := range more {
				b[k] = v
			}
			return b
		}
		var blocks []any
		if t := titled(m, q); t != "" {
			style := map[string]any{"weight": "bolder", "size": "medium"}
			if c := colors[strings.ToLower(q.Get("color"))]; c != "" {
				style["color"] = c
			}
			blocks = append(blocks, block(t, style))
		}
		// A workflow takes a message of about 28 KB. A block for each line
		// keeps the lines apart, which a single block would not.
		for _, line := range strings.Split(split(m.body, 20000, true)[0], "\n") {
			blocks = append(blocks, block(line, map[string]any{"spacing": "none"}))
		}
		_, err := postJSON(ctx, to.String(), nil, map[string]any{"type": "message", "attachments": []any{map[string]any{
			"contentType": "application/vnd.microsoft.card.adaptive",
			"content":     map[string]any{"$schema": "http://adaptivecards.io/schemas/adaptive-card.json", "type": "AdaptiveCard", "version": "1.2", "body": blocks},
		}}}, false)
		return err
	}, nil
}

// telegram is telegram://TOKEN@telegram?chats=A,B, sent with the Bot API's
// sendMessage, which takes 4096 characters.
func telegram(u *url.URL, q url.Values) (func(context.Context, message) error, error) {
	token := secretOf(u)
	var chats []string
	for _, c := range strings.Split(q.Get("chats"), ",") {
		if c = strings.TrimSpace(c); c != "" {
			chats = append(chats, c)
		}
	}
	if token == "" || strings.ContainsAny(token, "/?#") || len(chats) == 0 {
		return nil, errors.New("it is telegram://TOKEN@telegram?chats=CHAT, with one chat or more")
	}
	base := "https://api.telegram.org"
	if v := q.Get("apiurl"); v != "" {
		a, err := url.Parse(v)
		if err != nil || a.Scheme != "http" && a.Scheme != "https" || a.Host == "" || a.User != nil || a.RawQuery != "" {
			return nil, errors.New("its apiurl is not an http or https address with a host and no query")
		}
		base = strings.TrimSuffix(v, "/")
	}
	mode := q.Get("parsemode")
	if strings.EqualFold(mode, "none") {
		mode = ""
	}
	return func(ctx context.Context, m message) error {
		text, title := m.body, titled(m, q)
		switch {
		case title == "":
		case strings.EqualFold(mode, "html"):
			text = "<b>" + strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(title) + "</b>\n" + text
		case strings.EqualFold(mode, "markdownv2"):
			var b strings.Builder
			for _, r := range title {
				if strings.ContainsRune("_*[]()~`>#+-=|{}.!\\", r) {
					b.WriteByte('\\')
				}
				b.WriteRune(r)
			}
			text = "*" + b.String() + "*\n" + text
		default:
			text = joined(title, text)
		}
		// One chat that refuses does not keep the others from the message.
		var first error
		for _, chat := range chats {
			for _, part := range split(text, 4096, false) {
				body := map[string]any{"chat_id": chat, "text": part, "disable_notification": !yes(q, "notification", true)}
				if id, thread, found := strings.Cut(chat, ":"); found {
					body["chat_id"], body["message_thread_id"] = id, json.Number(thread)
				}
				if !yes(q, "preview", true) {
					body["link_preview_options"] = map[string]any{"is_disabled": true}
				}
				if mode != "" {
					body["parse_mode"] = mode
				}
				if _, err := postJSON(ctx, base+"/bot"+token+"/sendMessage", nil, body, yes(q, "skiptlsverify", false)); err != nil && first == nil {
					first = err
				}
			}
		}
		return first
	}, nil
}

// signalMaker is signal://[user:password@]host[:port]/SENDER/RECIPIENT...,
// sent to the Signal REST bridge's /v2/send, which takes recipients of one
// kind in one request.
func signalMaker(u *url.URL, q url.Values) (func(context.Context, message) error, error) {
	host := u.Host
	if host == "" || strings.HasPrefix(host, ":") {
		port := u.Port()
		if port == "" {
			port = "8080"
		}
		host = "localhost:" + port
	}
	starts := func(s string) bool {
		return strings.HasPrefix(s, "+") || strings.HasPrefix(s, "u:") || strings.HasPrefix(s, "group.")
	}
	var parts []string
	for _, p := range strings.Split(strings.Trim(u.EscapedPath(), "/"), "/") {
		p, err := url.PathUnescape(p)
		if err != nil {
			return nil, errors.New("its path cannot be read")
		}
		// A group's ID can hold a "/" that was not percent-encoded.
		if n := len(parts); n > 1 && !starts(p) && strings.HasPrefix(parts[n-1], "group.") {
			parts[n-1] += "/" + p
		} else if p != "" {
			parts = append(parts, p)
		}
	}
	for _, key := range []string{"recipients", "to"} {
		if v := q.Get(key); v != "" {
			for _, r := range strings.Split(v, ",") {
				// A "+" in a query reads as a space.
				if s := strings.TrimSpace(r); s != "" {
					if s != "" && strings.Trim(s, "0123456789") == "" {
						s = "+" + s
					}
					parts = append(parts, s)
				}
			}
		}
	}
	if len(parts) < 2 {
		return nil, errors.New("it is signal://host:port/SENDER/RECIPIENT, with one recipient or more")
	}
	var phones, names []string
	var batches [][]string
	for _, r := range parts[1:] {
		switch {
		case strings.HasPrefix(r, "group."):
			batches = append(batches, []string{r})
		case strings.HasPrefix(r, "u:"):
			names = append(names, r)
		default:
			phones = append(phones, r)
		}
	}
	for _, b := range [][]string{phones, names} {
		if len(b) > 0 {
			batches = append(batches, b)
		}
	}
	to := scheme(q, "signal") + "://" + host + "/v2/send"
	header := http.Header{}
	if token := q.Get("token"); token != "" {
		header.Set("Authorization", "Bearer "+token)
	} else if u.User != nil {
		p, _ := u.User.Password()
		r := http.Request{Header: header}
		r.SetBasicAuth(u.User.Username(), p)
	}
	return func(ctx context.Context, m message) error {
		text := joined(titled(m, q), m.body)
		var first error
		for _, b := range batches {
			body := map[string]any{"message": text, "number": parts[0], "recipients": b}
			if v := q.Get("textmode"); v != "" {
				body["text_mode"] = v
			}
			if q.Has("notify_self") {
				body["notify_self"] = yes(q, "notify_self", false)
			}
			if _, err := postJSON(ctx, to, header.Clone(), body, yes(q, "skiptlsverify", false)); err != nil && first == nil {
				first = err
			}
		}
		return first
	}, nil
}
