// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// A second factor is the time-based code of RFC 6238 that authenticator
// apps show: six digits from a shared key and the time, in steps of half a
// minute. The key has to be kept as it is, because the portal must work
// out the same code; it lives in the accounts file, which only the portal's
// own account can read.

var keyText = base32.StdEncoding.WithPadding(base32.NoPadding)

// codeAt is the six-digit code for a key at a step of time.
func codeAt(key []byte, step uint64) string {
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], step)
	mac := hmac.New(sha1.New, key)
	mac.Write(counter[:])
	sum := mac.Sum(nil)
	at := sum[len(sum)-1] & 0x0f
	n := binary.BigEndian.Uint32(sum[at:at+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", n%1000000)
}

// codeStep reports which step of time a code belongs to: the current one,
// or the one before or after it to allow for a clock that is a little off.
// It is zero when the code is not right.
func codeStep(secret, code string, now time.Time) uint64 {
	key, err := keyText.DecodeString(strings.ToUpper(secret))
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if err != nil || len(key) == 0 || len(code) != 6 {
		return 0
	}
	current := uint64(now.Unix() / 30)
	for _, step := range []uint64{current, current - 1, current + 1} {
		if hmac.Equal([]byte(codeAt(key, step)), []byte(code)) {
			return step
		}
	}
	return 0
}

// checkCode reports whether a sign-in may go ahead as far as the second
// factor is concerned: the account has none, or the code is right and has
// not been used before. A used code is refused so that one seen over a
// shoulder cannot be used again in the same half minute.
func (p *Portal) checkCode(name, code string) bool {
	p.mu.Lock()
	defer p.done()
	a := p.accounts[name]
	if a == nil {
		return false
	}
	if !a.SecondFactor {
		return true
	}
	step := codeStep(a.Key, code, time.Now())
	if step == 0 || step <= a.LastStep {
		return false
	}
	a.LastStep = step
	p.saveAccounts()
	return true
}

// StartSecondFactor makes a new key for an account and returns it. The
// second factor is not on until a code made from the key has been given
// back, so a key that was never put into an app cannot lock anyone out.
func (p *Portal) StartSecondFactor(name string) (string, error) {
	raw := make([]byte, 20)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	p.mu.Lock()
	defer p.done()
	a := p.accounts[name]
	if a == nil {
		return "", errors.New("there is no account called " + name)
	}
	if p.noPasswordsLocked() {
		return "", errors.New(noPasswords + ", and asks for its own second factor there")
	}
	if a.SecondFactor {
		return "", errors.New("a second factor is already on; turn it off first")
	}
	a.Key = keyText.EncodeToString(raw)
	return a.Key, p.saveAccounts()
}

// ConfirmSecondFactor turns the second factor on once a code proves the
// key reached an app.
func (p *Portal) ConfirmSecondFactor(name, code string) error {
	p.mu.Lock()
	defer p.done()
	a := p.accounts[name]
	if a == nil || a.Key == "" {
		return errors.New("start again: there is no key waiting to be confirmed")
	}
	step := codeStep(a.Key, code, time.Now())
	if step == 0 {
		return errors.New("that code is not right; check the key and the clock on the device that makes the codes")
	}
	a.SecondFactor, a.LastStep = true, step
	p.note(name, "Turned on a second factor")
	return p.saveAccounts()
}

// EndSecondFactor turns an account's second factor off and forgets its key.
func (p *Portal) EndSecondFactor(actor, name string) error {
	p.mu.Lock()
	defer p.done()
	a := p.accounts[name]
	if a == nil {
		return errors.New("there is no account called " + name)
	}
	a.SecondFactor, a.Key, a.LastStep = false, "", 0
	if actor == name {
		p.note(actor, "Turned off their second factor")
	} else {
		p.note(actor, "Turned off the second factor of account "+name)
	}
	return p.saveAccounts()
}

// webSecondFactor serves the forms for an account's own second factor.
func (p *Portal) webSecondFactor(mux *http.ServeMux) {
	show := func(w http.ResponseWriter, r *http.Request, s *session, key, problem string, status int) {
		name := actor(r)
		p.mu.Lock()
		on := p.accounts[name] != nil && p.accounts[name].SecondFactor
		required := p.cfg().SecondFactor == factorRequired && s.Through == ""
		p.done()
		// Said to be an address, or the page would leave out a scheme it does
		// not know. The key is this program's own and the name is escaped.
		var link template.URL
		if key != "" {
			link = template.URL("otpauth://totp/" + url.PathEscape("patchbreech:"+name) + "?secret=" + url.QueryEscape(key) + "&issuer=patchbreech")
		}
		if status != 0 {
			w.WriteHeader(status)
		}
		render(w, "secondfactor.html", struct {
			view
			On, Required bool
			Key, Error   string
			Link         template.URL
		}{p.view(r, "Second factor", "account", s), on, required, key, problem, link})
	}
	mux.HandleFunc("GET /account/second-factor", p.signedIn(areaKey, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		show(w, r, s, "", "", 0)
	}))
	mux.HandleFunc("POST /account/second-factor/{step}", p.signedIn(areaKey, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		name := actor(r)
		if s.User == "" {
			show(w, r, s, "", "The administrator token is not an account and has no second factor.", http.StatusBadRequest)
			return
		}
		switch r.PathValue("step") {
		case "start":
			if err := p.passwordAgain(r, name, r.PostFormValue("current")); err != nil {
				show(w, r, s, "", capital(err.Error())+".", http.StatusForbidden)
				return
			}
			key, err := p.StartSecondFactor(name)
			if err != nil {
				show(w, r, s, "", err.Error(), http.StatusBadRequest)
				return
			}
			show(w, r, s, key, "", 0)
		case "confirm":
			if err := p.ConfirmSecondFactor(name, r.PostFormValue("code")); err != nil {
				p.mu.Lock()
				key := ""
				if a := p.accounts[name]; a != nil && !a.SecondFactor {
					key = a.Key
				}
				p.done()
				show(w, r, s, key, err.Error(), http.StatusBadRequest)
				return
			}
			http.Redirect(w, r, "/account/second-factor", http.StatusSeeOther)
		case "off":
			if err := p.passwordAgain(r, name, r.PostFormValue("current")); err != nil {
				show(w, r, s, "", capital(err.Error())+".", http.StatusForbidden)
				return
			}
			if err := p.EndSecondFactor(name, name); err != nil {
				show(w, r, s, "", err.Error(), http.StatusBadRequest)
				return
			}
			http.Redirect(w, r, "/account/second-factor", http.StatusSeeOther)
		default:
			http.NotFound(w, r)
		}
	}))
}
