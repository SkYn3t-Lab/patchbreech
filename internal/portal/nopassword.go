// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"errors"
	"net/http"
	"slices"
	"time"
)

// A portal that takes no passwords: an administrator turns it on, and from
// then on people sign in through a sign-in provider alone. The
// administrator token, a file on the portal's machine, still signs in, so
// that a provider that is down or set up wrongly never locks everybody out.
// The passwords stay as they are kept and work again when it is turned off.

const (
	passwordsOff = "off"
	// freshSignIn is how old a sign-in through a provider may be where a
	// portal without passwords would otherwise ask for the password again.
	freshSignIn = 10 * time.Minute
)

const noPasswords = "this portal takes no passwords: people sign in through a sign-in provider"

// noPasswordsLocked says whether the portal takes no passwords. Callers
// hold the lock.
func (p *Portal) noPasswordsLocked() bool { return p.Settings.PasswordSignIn == passwordsOff }

func (p *Portal) noPasswords() bool {
	p.mu.Lock()
	defer p.done()
	return p.noPasswordsLocked()
}

// linkedLocked says whether an account is connected to a provider of the
// list that somebody could sign in through. Callers hold the lock.
func (p *Portal) linkedLocked(a *Account, providers []SSOProvider) bool {
	return slices.ContainsFunc(a.SSO, func(l SSOLink) bool {
		return slices.ContainsFunc(providers, func(v SSOProvider) bool { return v.ID == l.Provider && p.providerLacks(v) == "" })
	})
}

// mayEndPasswordsLocked says why passwords may not be turned off now. It
// takes an administrator who is signed in through a provider at this
// moment, which shows that the way that is left works. through is the
// provider the asker's session came through, empty for every other way of
// asking: the administrator token, an API key, a setup document. Callers
// hold the lock.
func (p *Portal) mayEndPasswordsLocked(who, through string) error {
	a := p.accounts[who]
	if through != "" && a != nil && !a.Disabled && manages(p.roleLocked(a.Role)) {
		for _, v := range p.Providers {
			if v.Name == through && p.linkedLocked(a, []SSOProvider{v}) {
				return nil
			}
		}
	}
	return errors.New("Passwords can only be turned off by an administrator who is signed in through a sign-in provider at that moment, so that somebody is known to get in that way. Connect your account to a provider on your account page, sign out, sign in with its button, and choose this again.")
}

// endPasswordSessionsLocked signs out every account that signed in with a
// password. Callers hold the lock.
func (p *Portal) endPasswordSessionsLocked() {
	for k, s := range p.sessions {
		if s.User != "" && s.Through == "" {
			delete(p.sessions, k)
		}
	}
	p.saveSessions()
}

// locksOutLocked refuses a change of the providers that would leave no
// administrator able to sign in, while passwords are off. Whoever holds the
// administrator token may make it: that token is the way back in. Callers
// hold the lock.
func (p *Portal) locksOutLocked(actor string, after []SSOProvider) error {
	if !p.noPasswordsLocked() || actor == builtIn {
		return nil
	}
	can := func(providers []SSOProvider) bool {
		for _, a := range p.accounts {
			if !a.Disabled && manages(p.roleLocked(a.Role)) && p.linkedLocked(a, providers) {
				return true
			}
		}
		return false
	}
	if can(p.Providers) && !can(after) {
		return errors.New("that would leave no administrator able to sign in, because this portal takes no passwords. First connect an administrator's account to another provider, or allow passwords again on the Settings page")
	}
	return nil
}

// confirmedByProvider stands in for asking the password again where there
// are no passwords: the browser signed in through a provider a short while
// ago.
func (p *Portal) confirmedByProvider(r *http.Request, name string) error {
	if s := p.current(r); s != nil && s.User == name && s.Through != "" && time.Since(s.Opened) < freshSignIn {
		return nil
	}
	return errors.New("sign out, sign in again through your sign-in provider, and do this within ten minutes: that stands for your password, which this portal does not take")
}
