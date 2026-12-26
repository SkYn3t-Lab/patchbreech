// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// answerMost is the largest answer handed to an assistant.
const answerMost = 4 << 20

// Portal is where the tools ask, and with which key.
type Portal struct {
	address, key string
	client       *http.Client
}

// NewPortal is the portal at address, asked with client. A redirect is not
// followed: the key goes to the address that was given and nowhere else.
func NewPortal(address, key string, client *http.Client) *Portal {
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Portal{strings.TrimRight(address, "/"), key, &c}
}

// call makes the request a tool stands for and answers it in words.
func (p *Portal) call(ctx context.Context, t tool, args map[string]any) (string, error) {
	if err := t.check(args); err != nil {
		return "", err
	}
	path, query, body := t.path, url.Values{}, map[string]any{}
	for name, v := range args {
		switch place := "{" + name + "}"; {
		case strings.Contains(path, place):
			s := fmt.Sprint(v)
			if s == "" || s == "." || s == ".." || strings.Contains(s, "/") {
				return "", fmt.Errorf("there is nothing with that %s", name)
			}
			path = strings.Replace(path, place, url.PathEscape(s), 1)
		case slices.Contains(t.query, name):
			query.Set(name, fmt.Sprint(v))
		default:
			body[name] = v
		}
	}
	if t.paged && !query.Has("limit") {
		query.Set("limit", strconv.Itoa(pageLimit))
	}
	address := p.address + path
	if len(query) > 0 {
		address += "?" + query.Encode()
	}
	var send io.Reader
	if len(body) > 0 {
		b, err := json.Marshal(body)
		if err != nil {
			return "", err
		}
		send = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, t.method, address, send)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+p.key)
	if send != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	// Of a change that got no whole answer, nothing says it was not made.
	unknown := ""
	if t.writes() {
		unknown = ". Whether it was done is not known: look at list_jobs before asking again"
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("the portal could not be asked: %v%s", err, unknown)
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, answerMost+1))
	switch {
	case err != nil:
		return "", fmt.Errorf("the portal's answer broke off: %v%s", err, unknown)
	case len(answer) > answerMost:
		return "", errors.New("the answer is larger than 4 MB: ask for fewer with limit, or with devices set to count" + unknown)
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		var said struct {
			Error string `json:"error"`
		}
		json.Unmarshal(answer, &said)
		if said.Error == "" {
			said.Error = http.StatusText(resp.StatusCode)
		}
		if resp.StatusCode == http.StatusForbidden {
			return "", fmt.Errorf("the portal refused this: %s", said.Error)
		}
		return "", fmt.Errorf("the portal answered %d: %s", resp.StatusCode, said.Error)
	}
	var compact bytes.Buffer
	if json.Compact(&compact, answer) != nil {
		return "", errors.New("what answered is not a portal's API: check the address" + unknown)
	}
	if !t.paged {
		return compact.String(), nil
	}
	out := struct {
		Total  int             `json:"total"`
		Next   string          `json:"next_after,omitempty"`
		Result json.RawMessage `json:"result"`
	}{Result: compact.Bytes(), Next: nextAfter(resp.Header.Get("Link"))}
	out.Total, _ = strconv.Atoi(resp.Header.Get("X-Total-Count"))
	b, err := json.Marshal(out)
	return string(b), err
}

// nextAfter is the after of the next page that a Link header names.
func nextAfter(link string) string {
	address, rest, ok := strings.Cut(strings.TrimPrefix(link, "<"), ">")
	if !ok || !strings.Contains(rest, `rel="next"`) {
		return ""
	}
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}
	return u.Query().Get("after")
}
