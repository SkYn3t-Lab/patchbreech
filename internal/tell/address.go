// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package tell

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// A service is given as an address, in the forms of the library Watchtower
// sends with (its documentation, "services"), so that somebody coming from
// Watchtower keeps the addresses. An address holds secrets. It is never
// printed, and neither is anything a service or the network says about it:
// a message names the service and what went wrong, in words of this program.

// message is one thing to say.
type message struct {
	title string // empty when titles are skipped
	body  string
	level string // "info", "warning" or "error", for services that rank
}

// sender is one address, read and checked.
type sender struct {
	service string
	send    func(context.Context, message) error
}

// maker reads an address of one service.
type maker struct {
	// options are the query parameters of the address that are followed.
	options []string
	// open is set where other parameters are passed on to the other side.
	open bool
	make func(u *url.URL, q url.Values) (func(context.Context, message) error, error)
}

var makers = map[string]maker{}

// parseAddress reads one address. The error never holds any part of it
// but the service's name and the names of its parameters.
func parseAddress(address string) (sender, error) {
	scheme, _, found := strings.Cut(address, "://")
	if !found {
		return sender{}, errors.New("a line is not an address: it begins with the service's name and \"://\"")
	}
	scheme = strings.ToLower(scheme)
	name := scheme
	if strings.HasPrefix(scheme, "generic+") {
		name = "generic"
	}
	m, known := makers[name]
	if !known {
		return sender{}, errors.New("an address names a service this program does not send to; it sends to discord, generic, gotify, matrix, mqtt, mqtts, ntfy, pushover, script, signal, slack, smtp, teams and telegram")
	}
	u, err := url.Parse(address)
	if err != nil {
		return sender{}, fmt.Errorf("the %s address cannot be read: characters such as spaces, \"#\" and \"%%\" are written percent-encoded", name)
	}
	q := url.Values{}
	given, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return sender{}, fmt.Errorf("the parameters of the %s address cannot be read", name)
	}
	for key, v := range given {
		low := strings.ToLower(key)
		if slices.Contains(m.options, low) {
			q[low] = v
		} else if m.open {
			q[key] = v
		} else {
			logs.Logf("warn", "A parameter of a notification address is not one this program follows, and is left out", "service", name, "parameter", key)
		}
	}
	send, err := m.make(u, q)
	if err != nil {
		return sender{}, fmt.Errorf("the %s address: %w", name, err)
	}
	return sender{name, send}, nil
}

// parseAddresses reads a file of addresses, one a line. Empty lines and
// lines that begin with "#" are passed over.
func parseAddresses(text string) ([]sender, error) {
	var out []sender
	for n, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		s, err := parseAddress(line)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", n+1, err)
		}
		out = append(out, s)
	}
	return out, nil
}

// yes reads a parameter that says yes or no, as the addresses write it.
func yes(q url.Values, key string, def bool) bool {
	switch strings.ToLower(q.Get(key)) {
	case "yes", "true", "1":
		return true
	case "no", "false", "0":
		return false
	}
	return def
}

// titled is the title to send: the run's, or else the address's own.
func titled(m message, q url.Values) string {
	if m.title != "" {
		return m.title
	}
	return q.Get("title")
}

// joined is the title and the body as one text, for services with no
// place of their own for a title.
func joined(title, body string) string {
	if title == "" {
		return body
	}
	return title + "\n" + body
}
