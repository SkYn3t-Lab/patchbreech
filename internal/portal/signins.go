// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// newSession is what a browser gets for signing in: through is the name of
// the provider that vouched for the person, and empty for a password and
// for the administrator token.
func (p *Portal) newSession(r *http.Request, user, through string, life time.Duration) *session {
	now := time.Now()
	return &session{CSRF: newSecret(16), Expires: now.Add(life), User: user, seen: now,
		Opened: now, From: p.remote(r), Through: through, Browser: browserOf(r.UserAgent())}
}

// browserOf says which browser this is and on what, in words of this
// program's own: what a browser calls itself is typed by whoever sends it.
// It is a help to its owner's memory and decides nothing.
func browserOf(agent string) string {
	first := func(of [][2]string) string {
		for _, one := range of {
			if strings.Contains(agent, one[0]) {
				return one[1]
			}
		}
		return ""
	}
	// In this order, since each also carries the names of those after it.
	browser := first([][2]string{{"Edg", "Edge"}, {"OPR/", "Opera"}, {"Firefox/", "Firefox"}, {"FxiOS/", "Firefox"},
		{"Chrome/", "Chrome"}, {"CriOS/", "Chrome"}, {"Safari/", "Safari"}})
	system := first([][2]string{{"Windows", "Windows"}, {"iPhone", "an iPhone"}, {"iPad", "an iPad"}, {"Android", "Android"},
		{"Mac OS X", "macOS"}, {"CrOS", "ChromeOS"}, {"Linux", "Linux"}, {"FreeBSD", "FreeBSD"}})
	switch {
	case browser == "":
		return "another program"
	case system == "":
		return browser
	}
	return browser + " on " + system
}

// A signIn is one browser an account is signed in on, as its owner sees it.
type signIn struct {
	// ID names it on the page. It is made from what the session is kept
	// under and leads back to neither that nor the cookie.
	ID, Browser, From, Through string
	Opened, Used, Ends         time.Time
	Here                       bool
}

func signInID(key string) string { return hostos.HashOf("sign-in " + key)[:16] }

// signIns lists the browsers an account is signed in on: this one first,
// then the ones signed in last.
func (p *Portal) signIns(name string, here *session) []signIn {
	if name == "" {
		return nil
	}
	p.mu.Lock()
	defer p.done()
	var out []signIn
	now := time.Now()
	for key, s := range p.sessions {
		if s.User != name || p.goneLocked(s, now) {
			continue
		}
		out = append(out, signIn{ID: signInID(key), Browser: s.Browser, From: s.From, Through: s.Through,
			Opened: s.Opened, Used: s.seen, Ends: s.Expires, Here: s == here})
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Here != b.Here {
			return a.Here
		}
		if !a.Opened.Equal(b.Opened) {
			return a.Opened.After(b.Opened)
		}
		return a.ID < b.ID
	})
	return out
}

// SignOutOf ends the sessions of an account that are named, never the one
// given, and says how many there were.
func (p *Portal) SignOutOf(name string, keep *session, ids []string) int {
	wanted := map[string]bool{}
	for _, id := range ids {
		wanted[id] = true
	}
	p.mu.Lock()
	defer p.done()
	n := 0
	for key, s := range p.sessions {
		if s.User == name && s != keep && wanted[signInID(key)] {
			delete(p.sessions, key)
			n++
		}
	}
	if n > 0 {
		p.saveSessions()
		p.note(name, "Signed out of "+text.Plural(n, "other browser"))
	}
	return n
}

// owesFactor says whether somebody has to set up a second factor before
// anything else: the settings ask one of every account, this one has none,
// and it signed in with its password. A sign-in provider asks for factors of
// its own, and the administrator token is no account.
func (p *Portal) owesFactor(r *http.Request, s *session) bool {
	if s.User == "" || s.Through != "" || r.Context().Value(inwardKey{}) != nil {
		return false
	}
	p.mu.Lock()
	defer p.done()
	a := p.accounts[s.User]
	return p.cfg().SecondFactor == factorRequired && a != nil && !a.SecondFactor
}

// factorPage says whether a page stays open to somebody who has yet to set
// up a second factor: the page that does it, one's picture on it, and the
// way out.
func factorPage(path string) bool {
	return path == "/account/second-factor" || strings.HasPrefix(path, "/account/second-factor/") ||
		strings.HasPrefix(path, "/avatars/") || path == "/logout"
}
