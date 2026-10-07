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
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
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
	Role     string `json:"role"`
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
}

// builtIn is the name the holder of the administrator token acts under.
const builtIn = "administrator"

var roleRank = map[string]int{"viewer": 1, "operator": 2, "admin": 3}

var accountName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,31}$`)

// passwordRounds is how many times a password is hashed before it is
// stored, so that a stolen accounts file is slow to guess against.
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

func (p *Portal) loadAccounts() {
	p.accounts = map[string]*Account{}
	if b, err := os.ReadFile(filepath.Join(p.dir, "accounts.json")); err == nil {
		json.Unmarshal(b, &p.accounts)
	}
}

// saveAccounts writes the accounts file. Callers hold the lock.
func (p *Portal) saveAccounts() error {
	return writeJSON(filepath.Join(p.dir, "accounts.json"), p.accounts)
}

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

// AddAccount makes a new account.
func (p *Portal) AddAccount(actor, name, role, password string) error {
	name = strings.ToLower(strings.TrimSpace(name))
	if !accountName.MatchString(name) || name == builtIn {
		return errors.New("an account name is 2 to 32 lower-case letters, digits, dots, dashes or underscores, and cannot be \"administrator\"")
	}
	if roleRank[role] == 0 {
		return errors.New("the role is viewer, operator or admin")
	}
	a := &Account{Name: name, Role: role, Created: time.Now()}
	if err := a.setPassword(password); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.accounts[name] != nil {
		return errors.New("there is already an account called " + name)
	}
	p.accounts[name] = a
	p.note(actor, "Made account "+name+" with the role "+role)
	return p.saveAccounts()
}

// ChangeAccount changes one thing about an account: its role, its password,
// whether it may sign in, or whether it exists. Nobody may take their own
// account's rights away, so there is always someone left who can undo it.
func (p *Portal) ChangeAccount(actor, name, change, value string) error {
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
	case path == "/jobs/new":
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
		if err := p.AddAccount(actor(r), r.PostFormValue("name"), r.PostFormValue("role"), r.PostFormValue("password")); err != nil {
			list(w, r, s, err.Error(), http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/accounts", http.StatusSeeOther)
	}))
	mux.HandleFunc("POST /accounts/{name}/{change}", p.signedIn(func(w http.ResponseWriter, r *http.Request, s *session) {
		value := r.PostFormValue("role")
		if r.PathValue("change") == "password" {
			value = r.PostFormValue("password")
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
		render(w, "account.html", struct {
			view
			Error, Done string
		}{p.view(r, "Your account", "account", s), problem, done})
	}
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
