// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// Tokens that enroll many machines.
//
// A token used to enroll one machine and be spent, so putting agents on a
// site of five hundred meant five hundred tokens. A token can now be made
// for a number of machines and for some days: it is given to whatever
// installs the agent across the site, each machine it enrolls is counted,
// and it stops at its number or its day, whichever comes first. Every
// machine it enrolls is given the manual tags it carries, so the machines
// of a site arrive already told apart. The tokens in force are listed with
// who made them and how many machines each has left, and any of them can
// be withdrawn at once.
//
// Only a token's hash is kept, as before: the token itself is shown once.

const (
	// enrollMostUses is the most machines one token may enroll.
	enrollMostUses = 100000
	// enrollMostHours is the longest a token may last: ninety days.
	enrollMostHours = 90 * 24
)

// tokenRow is a token in force, as the page lists it.
type tokenRow struct {
	ID, Label, By string
	Uses, Used    int
	Expires       time.Time
	Tags          []string
}

// Left is how many machines the token may still enroll.
func (t tokenRow) Left() int { return t.Uses - t.Used }

// live keeps the tokens that can still enroll a machine: not expired and
// not used up. It is called with the lock held, wherever tokens change.
func (p *Portal) liveTokens(now time.Time) []enrollToken {
	kept := p.Tokens[:0:0]
	for _, t := range p.Tokens {
		if now.Before(t.Expires) && t.Left() > 0 {
			kept = append(kept, t)
		}
	}
	return kept
}

// NewEnrollTokenFor makes a token that enrolls up to uses machines within
// hours, each given tags, and returns it. The label is what the list of
// tokens calls it.
func (p *Portal) NewEnrollTokenFor(who, label string, uses, hours int, tags []string) (string, error) {
	label = strings.Join(strings.Fields(label), " ")
	switch {
	case len([]rune(label)) > 60 || strings.ContainsAny(label, "<>"):
		return "", errors.New("a token's name is at most 60 characters of plain text")
	case uses < 1 || uses > enrollMostUses:
		return "", fmt.Errorf("a token enrolls between 1 and %d machines", enrollMostUses)
	case hours < 1 || hours > enrollMostHours:
		return "", fmt.Errorf("a token lasts between 1 hour and %d days", enrollMostHours/24)
	}
	p.mu.Lock()
	defer p.done()
	var given []string
	seen := map[string]bool{}
	for _, name := range tags {
		tag := p.tags[name]
		switch {
		case seen[name]:
		case tag == nil:
			return "", fmt.Errorf("there is no tag %q: make it first, on the Tags page", text.Clip(name, 60))
		case tag.Dynamic:
			return "", fmt.Errorf("the tag %q is put on by its rule and cannot be given by a token", name)
		default:
			seen[name] = true
			given = append(given, name)
		}
	}
	sort.Strings(given)
	now := time.Now()
	token := newSecret(16)
	p.Tokens = append(p.liveTokens(now), enrollToken{Hash: hostos.HashOf(token), Expires: now.Add(time.Duration(hours) * time.Hour), Uses: uses, Tags: given, Label: label, By: who})
	what := fmt.Sprintf("Made a token for adding %s, good for %s", text.Plural(uses, "device"), text.Plural(hours, "hour"))
	if label != "" {
		what += fmt.Sprintf(", called %q", label)
	}
	if len(given) > 0 {
		what += ", which gives each the tags " + strings.Join(given, ", ")
	}
	p.note(who, what)
	return token, p.save()
}

// EnrollTokens is the tokens in force, the one that ends soonest first.
func (p *Portal) EnrollTokens() []tokenRow {
	p.mu.Lock()
	defer p.done()
	var out []tokenRow
	for _, t := range p.liveTokens(time.Now()) {
		out = append(out, tokenRow{t.ID(), t.Label, t.By, max(t.Uses, 1), t.Used, t.Expires, t.Tags})
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Expires.Before(out[b].Expires) })
	return out
}

// WithdrawEnrollToken ends a token at once, by the ID its page calls it.
// The machines it has enrolled stay enrolled.
func (p *Portal) WithdrawEnrollToken(who, id string) error {
	p.mu.Lock()
	defer p.done()
	for i, t := range p.Tokens {
		if id != "" && t.ID() == id {
			p.Tokens = append(p.Tokens[:i:i], p.Tokens[i+1:]...)
			what := "Withdrew a token for adding devices"
			if t.Label != "" {
				what += fmt.Sprintf(", %q", t.Label)
			}
			p.note(who, fmt.Sprintf("%s, which had enrolled %d of %d", what, t.Used, max(t.Uses, 1)))
			return p.save()
		}
	}
	return errors.New("there is no such token: it was used up, has ended or was withdrawn")
}
