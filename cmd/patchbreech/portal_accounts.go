// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/mail"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Account is one person who may sign in to the portal.
type Account struct {
	Name string `json:"name"`
	// Role is what the account may do: "viewer" reads, "operator" also sends
	// work to devices, "admin" also manages scripts, devices and accounts.
	Role string `json:"role"`
	// Email is where to reach the person, for what the portal sends out.
	Email    string `json:"email,omitempty"`
	Salt     string `json:"salt"`
	Hash     string `json:"hash"`
	Rounds   int    `json:"rounds"`
	Disabled bool   `json:"disabled,omitempty"`
	// SecondFactor says a code from an authenticator app is needed as well
	// as the password. Key is what the codes are made from, and LastStep the
	// last code that was accepted, which is never accepted again.
	SecondFactor bool      `json:"second_factor,omitempty"`
	Key          string    `json:"key,omitempty"`
	LastStep     uint64    `json:"last_step,omitempty"`
	Created      time.Time `json:"created"`
	// Display is the name the person chose to be shown by, Theme how the
	// portal looks to them, and Avatar when their picture was last set.
	Display string `json:"display,omitempty"`
	Theme   string `json:"theme,omitempty"`
	// Palette is the colours they chose. Empty is the first of them.
	Palette string    `json:"palette,omitempty"`
	Avatar  time.Time `json:"avatar,omitempty"`
	// Keys are the account's API keys, each kept as a hash.
	Keys []APIKey `json:"keys,omitempty"`
}

// builtIn is the name the holder of the administrator token acts under.
const builtIn = "administrator"

var roleRank = map[string]int{"viewer": 1, "operator": 2, "admin": 3}

var accountName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,31}$`)

// passwordRounds is how many times a password is hashed before it is
// stored, so that stolen accounts are slow to guess against.
const passwordRounds = 600000

// stretch is PBKDF2 with HMAC-SHA256 (RFC 8018).
func stretch(password, salt []byte, rounds, size int) []byte {
	var out []byte
	for block := uint32(1); len(out) < size; block++ {
		mac := hmac.New(sha256.New, password)
		mac.Write(salt)
		mac.Write([]byte{byte(block >> 24), byte(block >> 16), byte(block >> 8), byte(block)})
		u := mac.Sum(nil)
		t := append([]byte(nil), u...)
		for i := 1; i < rounds; i++ {
			mac.Reset()
			mac.Write(u)
			u = mac.Sum(u[:0])
			for j := range t {
				t[j] ^= u[j]
			}
		}
		out = append(out, t...)
	}
	return out[:size]
}

func (a *Account) setPassword(password string) error {
	if len(password) < 12 {
		return errors.New("a password is at least 12 characters")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return err
	}
	a.Salt, a.Rounds = hex.EncodeToString(salt), passwordRounds
	a.Hash = hex.EncodeToString(stretch([]byte(password), salt, a.Rounds, 32))
	return nil
}

func (a *Account) matches(password string) bool {
	salt, _ := hex.DecodeString(a.Salt)
	want, _ := hex.DecodeString(a.Hash)
	return hmac.Equal(stretch([]byte(password), salt, a.Rounds, 32), want)
}

// saveAccounts keeps the accounts. Callers hold the lock.
func (p *Portal) saveAccounts() error { return p.store.saveAccounts(p.accounts) }

// checkPassword reports whether a name and password belong to an account
// that may sign in. It takes as long for a name that does not exist as for
// one that does.
func (p *Portal) checkPassword(name, password string) bool {
	p.mu.Lock()
	a := p.accounts[name]
	var copyOf Account
	if a != nil {
		copyOf = *a
	}
	p.mu.Unlock()
	if a == nil {
		stretch([]byte(password), []byte("no such account"), passwordRounds, 32)
		return false
	}
	return copyOf.matches(password) && !copyOf.Disabled
}

// who says which account a session belongs to and what it may do now. A
// session whose account has been removed or turned off is no longer good.
func (p *Portal) who(s *session) (name, role string, ok bool) {
	if s.User == "" {
		return builtIn, "admin", true
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	a := p.accounts[s.User]
	if a == nil || a.Disabled {
		return "", "", false
	}
	return a.Name, a.Role, true
}

// endSessions signs an account out everywhere. Callers hold the lock.
func (p *Portal) endSessions(name string) {
	for id, s := range p.sessions {
		if s.User == name {
			delete(p.sessions, id)
		}
	}
	p.saveSessions()
}

// accountByEmail returns the name of the account that carries an email
// address, or nothing when none does.
func (p *Portal) accountByEmail(email string) string {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return ""
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for name, a := range p.accounts {
		if a.Email == email {
			return name
		}
	}
	return ""
}

// emailTaken says whether another account already carries an address. A
// person signs in with their address, so it has to be theirs alone. Callers
// hold the lock.
func (p *Portal) emailTaken(email, except string) bool {
	if email == "" {
		return false
	}
	for name, a := range p.accounts {
		if name != except && a.Email == email {
			return true
		}
	}
	return false
}

// checkEmail returns an address in the form it is kept in, or says what is
// wrong with it. No address at all is acceptable.
func checkEmail(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	a, err := mail.ParseAddress(s)
	local, domain, _ := strings.Cut(s, "@")
	if err != nil || a.Address != s || len(s) > 254 || local == "" || !strings.Contains(domain, ".") || strings.ContainsAny(s, " <>\"\r\n") {
		return "", errors.New("that is not an email address: give it as name@example.com")
	}
	return strings.ToLower(s), nil
}

// AddAccount makes a new account.
func (p *Portal) AddAccount(actor, name, role, password, email string) error {
	name = strings.ToLower(strings.TrimSpace(name))
	if !accountName.MatchString(name) || name == builtIn {
		return errors.New("an account name is 2 to 32 lower-case letters, digits, dots, dashes or underscores, and cannot be \"administrator\"")
	}
	if roleRank[role] == 0 {
		return errors.New("the role is viewer, operator or admin")
	}
	email, err := checkEmail(email)
	if err != nil {
		return err
	}
	a := &Account{Name: name, Role: role, Email: email, Created: time.Now()}
	if err := a.setPassword(password); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.accounts[name] != nil {
		return errors.New("there is already an account called " + name)
	}
	if p.emailTaken(email, name) {
		return errors.New("another account already has that email address")
	}
	p.accounts[name] = a
	p.note(actor, "Made account "+name+" with the role "+role)
	return p.saveAccounts()
}

// ChangeAccount changes one thing about an account: its role, its password,
// whether it may sign in, or whether it exists. Nobody may take their own
// account's rights away, so there is always someone left who can undo it.
func (p *Portal) ChangeAccount(actor, name, change, value string) error {
	if change == "email" {
		// An address takes no rights away, so an account may change its own.
		email, err := checkEmail(value)
		if err != nil {
			return err
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		a := p.accounts[name]
		if a == nil {
			return errors.New("there is no account called " + name)
		}
		if a.Email == email {
			return nil
		}
		if p.emailTaken(email, name) {
			return errors.New("another account already has that email address")
		}
		a.Email = email
		if email == "" {
			p.note(actor, "Removed the email address of account "+name)
		} else {
			p.note(actor, "Set the email address of account "+name+" to "+email)
		}
		return p.saveAccounts()
	}
	if change == "password" {
		// Hashing is slow, so it is done before the lock is taken.
		fresh := &Account{}
		if err := fresh.setPassword(value); err != nil {
			return err
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		a := p.accounts[name]
		if a == nil {
			return errors.New("there is no account called " + name)
		}
		a.Salt, a.Hash, a.Rounds = fresh.Salt, fresh.Hash, fresh.Rounds
		p.endSessions(name)
		p.note(actor, "Changed the password of account "+name)
		return p.saveAccounts()
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	a := p.accounts[name]
	if a == nil {
		return errors.New("there is no account called " + name)
	}
	if actor == name {
		return errors.New("you cannot change the rights of the account you are signed in with")
	}
	switch change {
	case "role":
		if roleRank[value] == 0 {
			return errors.New("the role is viewer, operator or admin")
		}
		a.Role = value
		p.note(actor, "Gave account "+name+" the role "+value)
	case "disable":
		a.Disabled = true
		p.endSessions(name)
		p.note(actor, "Turned off account "+name)
	case "enable":
		a.Disabled = false
		p.note(actor, "Turned on account "+name)
	case "second-factor-off":
		a.SecondFactor, a.Key, a.LastStep = false, "", 0
		p.note(actor, "Turned off the second factor of account "+name)
	case "delete":
		p.store.saveAvatar(name, nil)
		delete(p.accounts, name)
		p.endSessions(name)
		p.note(actor, "Deleted account "+name)
	default:
		return errors.New("unknown change")
	}
	return p.saveAccounts()
}

type actorKey struct{}

// actor is the name of the account a request was made by.
func actor(r *http.Request) string {
	if name, ok := r.Context().Value(actorKey{}).(string); ok {
		return name
	}
	return builtIn
}

func withActor(r *http.Request, name string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), actorKey{}, name))
}

// needs is the least role a request calls for. Reading is for everyone who
// is signed in. Sending work to devices is for operators. Anything that
// decides what can run as root on a device, or who can sign in, is for
// administrators: saved scripts, adding and removing devices, and accounts.
func needs(r *http.Request) string {
	path := r.URL.Path
	switch {
	case strings.HasPrefix(path, "/accounts"), path == "/add", strings.HasPrefix(path, "/logs"), strings.HasPrefix(path, "/settings"):
		return "admin"
	case path == "/jobs/new", path == "/policies/new":
		return "operator"
	case r.Method != http.MethodPost:
		return "viewer"
	case path == "/logout", path == "/account", strings.HasPrefix(path, "/account/"):
		return "viewer"
	case strings.HasPrefix(path, "/scripts"), strings.HasSuffix(path, "/revoke"):
		return "admin"
	}
	return "operator"
}

// webAccounts serves the pages for accounts.
func (p *Portal) webAccounts(mux *http.ServeMux) {
	type row struct {
		Account
		Self bool
	}
	list := func(w http.ResponseWriter, r *http.Request, s *session, problem string, status int) {
		p.mu.Lock()
		var rows []row
		for _, a := range p.accounts {
			rows = append(rows, row{*a, a.Name == actor(r)})
		}
		p.mu.Unlock()
		sort.Slice(rows, func(a, b int) bool { return rows[a].Name < rows[b].Name })
		if status != 0 {
			w.WriteHeader(status)
		}
		render(w, "accounts.html", struct {
			view
			Rows  []row
			Error string
		}{p.view(r, "Accounts", "accounts", s), rows, problem})
	}
	mux.HandleFunc("GET /accounts", p.signedIn(func(w http.ResponseWriter, r *http.Request, s *session) {
		list(w, r, s, "", 0)
	}))
	mux.HandleFunc("POST /accounts", p.signedIn(func(w http.ResponseWriter, r *http.Request, s *session) {
		if err := p.AddAccount(actor(r), r.PostFormValue("name"), r.PostFormValue("role"), r.PostFormValue("password"), r.PostFormValue("email")); err != nil {
			list(w, r, s, err.Error(), http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/accounts", http.StatusSeeOther)
	}))
	mux.HandleFunc("POST /accounts/{name}/{change}", p.signedIn(func(w http.ResponseWriter, r *http.Request, s *session) {
		value := r.PostFormValue("role")
		switch r.PathValue("change") {
		case "password":
			value = r.PostFormValue("password")
		case "email":
			value = r.PostFormValue("email")
		}
		if err := p.ChangeAccount(actor(r), r.PathValue("name"), r.PathValue("change"), value); err != nil {
			list(w, r, s, err.Error(), http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/accounts", http.StatusSeeOther)
	}))

	own := func(w http.ResponseWriter, r *http.Request, s *session, problem, done string, status int) {
		if status != 0 {
			w.WriteHeader(status)
		}
		v := p.view(r, "Your account", "account", s)
		if done == "" {
			done = map[string]string{"profile": "Your profile is saved.", "theme": "Your appearance is saved.", "picture": "Your picture is saved.", "sessions": "You are signed out everywhere else.", "key": "The key is revoked. Anything that used it is refused from now on."}[r.URL.Query().Get("saved")]
		}
		var email, display string
		second := false
		var keys []APIKey
		var tags []string
		var devices []struct{ ID, Name string }
		names := map[string]string{}
		canDo := false
		p.mu.Lock()
		if a := p.accounts[s.User]; a != nil && s.User != "" {
			email, display, second = a.Email, a.Display, a.SecondFactor
			keys = append(keys, a.Keys...)
			for _, area := range keyAreas {
				canDo = canDo || roleLevel(a.Role, area.ID) == levelWrite
			}
		}
		for name := range p.tags {
			tags = append(tags, name)
		}
		for id, d := range p.devices {
			if !d.Revoked {
				names[id] = d.Name
				devices = append(devices, struct{ ID, Name string }{id, d.Name})
			}
		}
		p.mu.Unlock()
		sort.Strings(tags)
		sort.Slice(devices, func(a, b int) bool { return devices[a].Name < devices[b].Name })
		// A key that was just made is shown once, on the page that follows.
		fresh := ""
		if strings.HasPrefix(done, "pb_") {
			fresh, done = done, "Your key is made. Copy it now: it is not shown again."
		}
		render(w, "account.html", struct {
			view
			Error, Done    string
			Email, Display string
			SecondFactor   bool
			Sessions, Side int
			Keys           []keyRow
			Fresh          string
			MostKeys       int
			KeyAreas       []keyArea
			KeyTags        []string
			KeyDevices     []struct{ ID, Name string }
			CanDo          bool
			Today          string
			Soon           int
		}{v, problem, done, email, display, second, p.sessionsOf(s.User), avatarSide, keyRows(keys, names, time.Now()), fresh, maxAPIKeys, keyAreas, tags, devices, canDo, time.Now().Format("2006-01-02"), keySoon})
	}
	mux.HandleFunc("POST /account/keys", p.signedIn(func(w http.ResponseWriter, r *http.Request, s *session) {
		if s.User == "" {
			own(w, r, s, "The administrator token is not an account. Make yourself one under Accounts, and its keys here.", "", http.StatusBadRequest)
			return
		}
		// What the form leaves unsaid is refused, not guessed. A level is
		// sent for each area as p_<area>; one for an area that does not
		// exist is refused with the rest.
		r.ParseForm()
		scope := KeyScope{Grants: map[string]string{}, Devices: r.PostFormValue("where"), Tags: r.PostForm["tag"], IDs: r.PostForm["device"]}
		for name, values := range r.PostForm {
			if area, ok := strings.CutPrefix(name, "p_"); ok {
				scope.Grants[area] = "sent more than once"
				if len(values) == 1 {
					scope.Grants[area] = values[0]
				}
			}
		}
		var err error
		scope.Until, err = keyEnd(r.PostFormValue("ends"), r.PostFormValue("until"), time.Now())
		key := ""
		if err == nil {
			key, err = p.NewAPIKey(s.User, r.PostFormValue("label"), r.PostFormValue("about"), scope)
		}
		if err != nil {
			own(w, r, s, err.Error(), "", http.StatusBadRequest)
			return
		}
		own(w, r, s, "", key, 0)
	}))
	mux.HandleFunc("POST /account/keys/{id}/revoke", p.signedIn(func(w http.ResponseWriter, r *http.Request, s *session) {
		if err := p.RevokeAPIKey(s.User, r.PathValue("id")); err != nil {
			own(w, r, s, err.Error(), "", http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/account?saved=key", http.StatusSeeOther)
	}))
	p.webProfile(mux, own)
	mux.HandleFunc("GET /account", p.signedIn(func(w http.ResponseWriter, r *http.Request, s *session) {
		own(w, r, s, "", "", 0)
	}))
	// Changing a password signs the account out everywhere, this session
	// included, so the next thing its owner does is sign in with the new one.
	mux.HandleFunc("POST /account", p.signedIn(func(w http.ResponseWriter, r *http.Request, s *session) {
		name := actor(r)
		switch {
		case s.User == "":
			own(w, r, s, "The administrator token is not a password and cannot be changed here.", "", http.StatusBadRequest)
		case !p.checkPassword(name, r.PostFormValue("current")):
			own(w, r, s, "That is not your current password.", "", http.StatusForbidden)
		default:
			if err := p.ChangeAccount(name, name, "password", r.PostFormValue("password")); err != nil {
				own(w, r, s, err.Error(), "", http.StatusBadRequest)
				return
			}
			http.SetCookie(w, p.cookie("pb_session", "", -1, true))
			http.Redirect(w, r, "/login", http.StatusSeeOther)
		}
	}))
}
