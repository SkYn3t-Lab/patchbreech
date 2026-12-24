// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package portal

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

	"github.com/SkYn3t-Lab/patchbreech/internal/text"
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
	SecondFactor bool   `json:"second_factor,omitempty"`
	Key          string `json:"key,omitempty"`
	LastStep     uint64 `json:"last_step,omitempty"`
	// SSO are the identity providers the account is connected to, and who
	// its owner is at each.
	SSO     []SSOLink `json:"sso,omitempty"`
	Created time.Time `json:"created"`
	// Display is the name the person chose to be shown by, Theme how the
	// portal looks to them, and Avatar when their picture was last set.
	Display string `json:"display,omitempty"`
	Theme   string `json:"theme,omitempty"`
	// Palette is the colors they chose. Empty is the first of them.
	Palette string    `json:"palette,omitempty"`
	Avatar  time.Time `json:"avatar,omitempty"`
	// Alerts says the person asked to be told by mail when updating stops
	// somewhere. AlertsBase is the portal's address as their browser knew
	// it, for the links in the mail, AlertsTold until when they have been
	// told, and AlertsProblem why the last mail could not be sent.
	Alerts        bool      `json:"alerts,omitempty"`
	AlertsBase    string    `json:"alerts_base,omitempty"`
	AlertsTold    time.Time `json:"alerts_told,omitempty"`
	AlertsProblem string    `json:"alerts_problem,omitempty"`
	// Keys are the account's API keys, each kept as a hash.
	Keys []APIKey `json:"keys,omitempty"`
	// Views are the pages the person saved as they had narrowed them.
	Views []View `json:"views,omitempty"`
	// Reports are the reports the person has the portal make on a schedule.
	Reports []Scheduled `json:"reports,omitempty"`
}

// builtIn is the name the holder of the administrator token acts under.
const builtIn = "administrator"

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
func (p *Portal) saveAccounts() error {
	p.touch("accounts")
	return p.wrote(p.store.saveAccounts(p.accounts))
}

// accountAlerts is what the account page says of the mail about what
// needs attention: whether it is asked for, when it was last sent, why it
// could not be, and the settings it goes by.
type accountAlerts struct {
	On            bool
	Told, Problem string
	Watch         Settings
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
	p.done()
	if a == nil {
		stretch([]byte(password), []byte("no such account"), passwordRounds, 32)
		return false
	}
	return copyOf.matches(password) && !copyOf.Disabled
}

// who says which account a session belongs to and what it may do now. A
// session whose account has been removed or turned off is no longer good.
func (p *Portal) who(s *session) (name string, role Role, ok bool) {
	if s.User == "" {
		return builtIn, everything(), true
	}
	p.mu.Lock()
	defer p.done()
	a := p.accounts[s.User]
	if a == nil || a.Disabled {
		return "", Role{}, false
	}
	return a.Name, p.roleLocked(a.Role), true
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
	defer p.done()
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
	email, err := checkEmail(email)
	if err != nil {
		return err
	}
	a := &Account{Name: name, Role: role, Email: email, Created: time.Now()}
	if err := a.setPassword(password); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.done()
	switch given := p.roleLocked(role); {
	case given.Name == "":
		return errors.New("there is no role called " + text.Clip(role, 40))
	case !p.holderLocked(actor).holds(given):
		return errors.New("you cannot give a role that holds more than your own")
	}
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
		defer p.done()
		a := p.accounts[name]
		if a == nil {
			return errors.New("there is no account called " + name)
		}
		if err := p.mayChangeLocked(actor, a); err != nil {
			return err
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
		defer p.done()
		a := p.accounts[name]
		if a == nil {
			return errors.New("there is no account called " + name)
		}
		if err := p.mayChangeLocked(actor, a); err != nil {
			return err
		}
		a.Salt, a.Hash, a.Rounds = fresh.Salt, fresh.Hash, fresh.Rounds
		p.endSessions(name)
		p.note(actor, "Changed the password of account "+name)
		return p.saveAccounts()
	}
	p.mu.Lock()
	defer p.done()
	a := p.accounts[name]
	if a == nil {
		return errors.New("there is no account called " + name)
	}
	if actor == name {
		return errors.New("you cannot change the rights of the account you are signed in with")
	}
	if err := p.mayChangeLocked(actor, a); err != nil {
		return err
	}
	// What takes rights away is judged before it is done: an account that
	// can manage accounts and roles must be left.
	leaves := func(role string, on bool) bool {
		return !p.administeredLocked(nil, nil) || p.administeredLocked(func(other *Account) (string, bool) {
			if other == a {
				return role, on
			}
			return other.Role, !other.Disabled
		}, nil)
	}
	switch change {
	case "role":
		switch given := p.roleLocked(value); {
		case given.Name == "":
			return errors.New("there is no role called " + text.Clip(value, 40))
		case !p.holderLocked(actor).holds(given):
			return errors.New("you cannot give a role that holds more than your own")
		case !leaves(value, !a.Disabled):
			return errNoAdministrator
		}
		a.Role = value
		p.note(actor, "Gave account "+name+" the role "+value)
	case "disable":
		if !leaves(a.Role, false) {
			return errNoAdministrator
		}
		a.Disabled = true
		p.endSessions(name)
		p.note(actor, "Turned off account "+name)
	case "enable":
		a.Disabled = false
		p.note(actor, "Turned on account "+name)
	case "second-factor-off":
		a.SecondFactor, a.Key, a.LastStep = false, "", 0
		p.note(actor, "Turned off the second factor of account "+name)
	case "sso-off":
		a.SSO = nil
		p.note(actor, "Ended every connection of account "+name+" to a sign-in provider")
	case "delete":
		if !leaves(a.Role, false) {
			return errNoAdministrator
		}
		p.store.saveAvatar(name, nil)
		delete(p.accounts, name)
		p.endSessions(name)
		p.note(actor, "Deleted account "+name)
	default:
		return errors.New("unknown change")
	}
	return p.saveAccounts()
}

// mayChangeLocked says whether the one acting may change an account that
// is not their own: not one whose role holds more than theirs, or they
// could set its password and sign in as it. Callers hold the lock.
func (p *Portal) mayChangeLocked(actor string, a *Account) error {
	if actor != a.Name && !p.holderLocked(actor).holds(p.roleLocked(a.Role)) {
		return errors.New("you cannot change an account whose role holds more than your own")
	}
	return nil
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

// webAccounts serves the pages for accounts.
func (p *Portal) webAccounts(mux *http.ServeMux) {
	type row struct {
		Account
		Self bool
		Mine bool // the reader may change it: its role holds no more than theirs
		// Connected says it signs in through the identity provider.
		Connected bool
	}
	list := func(w http.ResponseWriter, r *http.Request, s *session, problem string, status int) {
		p.mu.Lock()
		var rows []row
		mine := roleOf(r)
		for _, a := range p.accounts {
			rows = append(rows, row{*a, a.Name == actor(r), mine.holds(p.roleLocked(a.Role)), len(a.SSO) > 0})
		}
		p.done()
		var roles []string
		for _, role := range p.Roles() {
			if mine.holds(role) {
				roles = append(roles, role.Name)
			}
		}
		sort.Slice(rows, func(a, b int) bool { return rows[a].Name < rows[b].Name })
		if status != 0 {
			w.WriteHeader(status)
		}
		render(w, "accounts.html", struct {
			view
			Rows  []row
			Error string
			Roles []string
		}{p.view(r, "Accounts", "accounts", s), rows, problem, roles})
	}
	mux.HandleFunc("GET /accounts", p.signedIn(areaAccounts, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		list(w, r, s, "", 0)
	}))
	mux.HandleFunc("POST /accounts", p.signedIn(areaAccounts, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		if err := p.AddAccount(actor(r), r.PostFormValue("name"), r.PostFormValue("role"), r.PostFormValue("password"), r.PostFormValue("email")); err != nil {
			list(w, r, s, err.Error(), http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/accounts", http.StatusSeeOther)
	}))
	mux.HandleFunc("POST /accounts/{name}/{change}", p.signedIn(areaAccounts, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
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

	// keyTyped is what the form for a new key holds when it is shown.
	type keyTyped struct {
		Label, About, Ends, Until, Where string
		Levels                           map[string]string
	}
	own := func(w http.ResponseWriter, r *http.Request, s *session, problem, done string, status int) {
		if status != 0 {
			w.WriteHeader(status)
		}
		v := p.view(r, "Your account", "account", s)
		if done == "" {
			done = map[string]string{"profile": "Your profile is saved.", "alerts": "Saved.", "theme": "Your appearance is saved.", "picture": "Your picture is saved.", "sessions": "You are signed out everywhere else.", "sso": "Your account is connected. From now on you can sign in with the button on the sign-in page.", "sso-off": "Your account is no longer connected. You sign in with your name and password.", "key": "The key is revoked. Anything that used it is refused from now on."}[r.URL.Query().Get("saved")]
		}
		var email, display string
		second := false
		var alerts accountAlerts
		var keys []APIKey
		var tags, devices []pick
		names := map[string]string{}
		form := []keyArea{}
		p.mu.Lock()
		if a := p.accounts[s.User]; a != nil && s.User != "" {
			email, display, second = a.Email, a.Display, a.SecondFactor
			alerts = accountAlerts{On: a.Alerts, Told: when(a.AlertsTold), Problem: a.AlertsProblem, Watch: p.cfg()}
			keys = append(keys, a.Keys...)
			// The form offers a key no level its owner's role does not have.
			for _, area := range keyAreas {
				if mine := roleLevel(p.roleLocked(a.Role), area.ID); mine != levelWrite {
					area.Write = ""
					if mine != levelRead {
						area.Read = ""
					}
				}
				if area.Read != "" || area.Write != "" {
					form = append(form, area)
				}
			}
		}
		for name := range p.tags {
			tags = append(tags, pick{ID: name, Label: name})
		}
		for id, d := range p.devices {
			if !d.Revoked {
				names[id] = d.Name
				devices = append(devices, pick{ID: id, Label: d.Name})
			}
		}
		p.done()
		sort.Slice(tags, func(a, b int) bool { return tags[a].Label < tags[b].Label })
		sort.Slice(devices, func(a, b int) bool { return devices[a].Label < devices[b].Label })
		// What the form for a new key was sent with, when it is shown again
		// after a search in one of its pickers or a refusal: nothing typed
		// or chosen is lost. A form not sent yet has its defaults.
		typed := keyTyped{Ends: "30", Where: devicesAll, Levels: map[string]string{}}
		if r.Method == http.MethodPost && r.URL.Path == "/account/keys" {
			typed.Label, typed.About, typed.Until = r.PostFormValue("label"), r.PostFormValue("about"), r.PostFormValue("until")
			if v := r.PostFormValue("ends"); v != "" {
				typed.Ends = v
			}
			if v := r.PostFormValue("where"); v != "" {
				typed.Where = v
			}
			for _, area := range form {
				typed.Levels[area.ID] = r.PostFormValue("p_" + area.ID)
			}
		}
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
			// SSO are the identity providers the account can sign in
			// through or is connected to.
			SSO            []ssoConnection
			Sessions, Side int
			Keys           []keyRow
			Fresh          string
			MostKeys       int
			KeyAreas       []keyArea
			Typed          keyTyped
			PickKeyTags    picker
			PickKeyDevices picker
			Today          string
			Soon           int
			// Alerts is whether the person is told by mail when updating
			// stops, and MailOff why the portal can send no mail now.
			Alerts  accountAlerts
			MailOff string
		}{v, problem, done, email, display, second, p.ssoConnections(s.User), p.sessionsOf(s.User), avatarSide, keyRows(keys, names, time.Now()), fresh, maxAPIKeys, form, typed,
			pickerOf("tags", "tag", "tag", tags, r.PostForm["tag"], r.PostFormValue("find_tag")),
			pickerOf("devices", "device", "device", devices, r.PostForm["device"], r.PostFormValue("find_device")),
			time.Now().Format("2006-01-02"), keySoon, alerts, p.mailOff()})
	}
	mux.HandleFunc("POST /account/keys", p.signedIn(areaKeys, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		if s.User == "" {
			own(w, r, s, "The administrator token is not an account. Make yourself one under Accounts, and its keys here.", "", http.StatusBadRequest)
			return
		}
		// A search in one of the form's pickers shows the page again with
		// the matches. No key is made, and nothing typed is lost.
		r.ParseForm()
		if finding(r, "tag", "device") {
			own(w, r, s, "", "", 0)
			return
		}
		// What the form leaves unsaid is refused, not guessed. A level is
		// sent for each area as p_<area>; one for an area that does not
		// exist is refused with the rest.
		scope := KeyScope{Grants: grantsFromForm(r), Devices: r.PostFormValue("where"), Tags: r.PostForm["tag"], IDs: r.PostForm["device"]}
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
	mux.HandleFunc("POST /account/keys/{id}/revoke", p.signedIn(areaKey, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		if err := p.RevokeAPIKey(s.User, r.PathValue("id")); err != nil {
			own(w, r, s, err.Error(), "", http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/account?saved=key", http.StatusSeeOther)
	}))
	p.webProfile(mux, own)
	mux.HandleFunc("GET /account", p.signedIn(areaKey, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		own(w, r, s, "", "", 0)
	}))
	// Changing a password signs the account out everywhere, this session
	// included, so the next thing its owner does is sign in with the new one.
	mux.HandleFunc("POST /account", p.signedIn(areaKey, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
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
