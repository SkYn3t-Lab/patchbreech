// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/environ"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// What a person may do.
//
// The portal is divided into areas, and this file holds the one table of
// them. A role is a level in each area: none, read, or write, which
// includes reading. A person has the role of their account, and an API key
// has a level in some of the same areas and never more than its owner's
// role. Every page, every form and every endpoint names the area it
// belongs to and the level it needs, and the one question asked anywhere
// is roleLevel: which level a role has in an area.

// The areas that were only people's at first. The table below says which
// of them a key can hold since; the ones keys had from the start are in
// keys.go.
const (
	areaScriptEditing = "script-editing"
	areaEnrollment    = "enrollment"
	areaLogs          = "logs"
	areaSettings      = "settings"
	areaAccounts      = "accounts"
	areaKeys          = "keys"
	areaReports       = "reports"
)

// permArea is one area. Read and Write say what that level lets a person
// do, and an empty one means the area has no such level. KeyRead and
// KeyWrite say which of the levels an API key can be given.
type permArea struct {
	ID, Name          string
	Read, Write       string
	KeyRead, KeyWrite bool
}

// areas is the table: every area of the portal, in the order the pages
// offer them. An area added here is no access for every role and every key
// that exists, because each holds only the levels written into it.
var areas = []permArea{
	{areaDevices, "Devices and their updates", "see the devices, the updates pending on each and the patches across them", "have a device check for updates", true, true},
	{areaInstall, "Installing updates", "", "install updates on devices", false, true},
	{areaRestart, "Restarting devices", "", "restart devices", false, true},
	{areaScripts, "Saved scripts", "see the saved scripts, the checks tied to a package and where programs come from", "run saved scripts on devices, as steps of a job, and make and delete checks and where programs come from", true, true},
	{areaScriptEditing, "Writing scripts", "", "save, change and delete scripts", false, true},
	{areaJobs, "Jobs and policies", "see jobs, policies and their runs", "make, run, approve, skip, enable, disable, copy and delete jobs and policies, and cancel a run", true, true},
	{areaInventory, "Inventory", "see the hardware, the installed software and the running containers of each device", "", true, false},
	{areaVulns, "Vulnerabilities", "see the published vulnerabilities that pending updates fix", "", true, false},
	{areaTags, "Tags", "see the tags, their rules and the devices that carry them", "make and delete tags, and set the tags of a device", true, true},
	{areaActivity, "Activity record", "see who did what", "", true, false},
	{areaOverview, "Overview", "see the Dashboard page, its counts and its charts", "", true, false},
	{areaReports, "Reports", "see the reports made on a schedule and download what they made, each for those who may see the page it is of", "set up reports of one's own, make them now, turn them off and remove them", true, true},
	{areaEnrollment, "Adding and removing devices", "", "add a device, and end a device's access", false, true},
	{areaLogs, "Logs", "read the portal's log and the log of each device", "", true, false},
	{areaSettings, "Settings", "see the settings", "change the settings, the names that are held and the rules about software", true, true},
	{areaAccounts, "Accounts and roles", "see the accounts and the roles", "make, change and delete accounts and roles", true, true},
	{areaKeys, "API keys", "", "make API keys of one's own", false, false},
}

func areaOf(id string) *permArea {
	for i := range areas {
		if areas[i].ID == id {
			return &areas[i]
		}
	}
	return nil
}

// has reports whether the area has that level.
func (a *permArea) has(level string) bool {
	return a != nil && (level == levelRead && a.Read != "" || level == levelWrite && a.Write != "")
}

// words are a level of this area as a page says it.
func (a *permArea) words(level string) string {
	switch {
	case !a.has(level):
		return "no access"
	case level == levelWrite && a.Read != "":
		return "read and write"
	}
	return level
}

// keyAreasOf are the areas a key can be given, each with the levels a key
// can have there.
func keyAreasOf(all []permArea) []keyArea {
	var out []keyArea
	for _, a := range all {
		k := keyArea{ID: a.ID, Name: a.Name}
		if a.KeyRead {
			k.Read = a.Read
		}
		if a.KeyWrite {
			k.Write = a.Write
		}
		if k.Read != "" || k.Write != "" {
			out = append(out, k)
		}
	}
	return out
}

// covers reports whether having one level is enough where another is
// needed. Write includes read; no level covers nothing.
func covers(have, need string) bool {
	return have != "" && (have == need || have == levelWrite)
}

// Role is a name, a description and a level in each area. An area that is
// not among its grants is no access.
type Role struct {
	Name   string            `json:"name"`
	About  string            `json:"about,omitempty"`
	Grants map[string]string `json:"grants"`
	// BuiltIn marks viewer, operator and admin, which are part of the
	// program and are neither kept nor changed.
	BuiltIn bool `json:"-"`
}

// roleLevel is the highest level a role has in an area, or "" for none. It
// is the one place that says what a role may do: every page, form and
// endpoint, and every key through its owner, asks here and nowhere else.
// What every signed-in person has, areaKey, any role with a name has.
func roleLevel(role Role, area string) string {
	if area == areaKey {
		if role.Name != "" {
			return levelRead
		}
		return ""
	}
	l := role.Grants[area]
	if l == "" {
		// A role saved before 0.55.0 names the area as it was spelled then.
		l = role.Grants[environ.Earlier(area)]
	}
	if areaOf(area).has(l) {
		return l
	}
	return ""
}

// holds reports whether a role has at least everything another has.
func (r Role) holds(other Role) bool {
	for _, a := range areas {
		if l := roleLevel(other, a.ID); l != "" && !covers(roleLevel(r, a.ID), l) {
			return false
		}
	}
	return true
}

// Words are the areas the role has a level in, each with the level.
func (r Role) Words() string {
	var w []string
	for _, a := range areas {
		if l := roleLevel(r, a.ID); l != "" {
			w = append(w, a.ID+": "+a.words(l))
		}
	}
	if len(w) == 0 {
		return "no access to anything"
	}
	return strings.Join(w, "; ")
}

// The built-in roles. Each holds exactly what the role of that name could
// do before roles could be made, written out area by area.
var builtInRoles = func() map[string]Role {
	viewer := map[string]string{
		areaDevices: levelRead, areaScripts: levelRead, areaJobs: levelRead, areaInventory: levelRead, areaVulns: levelRead,
		areaTags: levelRead, areaActivity: levelRead, areaOverview: levelRead, areaReports: levelRead, areaKeys: levelWrite,
	}
	with := func(base map[string]string, more map[string]string) map[string]string {
		out := map[string]string{}
		for k, v := range base {
			out[k] = v
		}
		for k, v := range more {
			out[k] = v
		}
		return out
	}
	operator := with(viewer, map[string]string{
		areaDevices: levelWrite, areaInstall: levelWrite, areaRestart: levelWrite, areaScripts: levelWrite, areaJobs: levelWrite, areaTags: levelWrite,
		areaReports: levelWrite,
	})
	admin := with(operator, map[string]string{
		areaScriptEditing: levelWrite, areaEnrollment: levelWrite, areaLogs: levelRead, areaSettings: levelWrite, areaAccounts: levelWrite,
	})
	return map[string]Role{
		"viewer":   {Name: "viewer", About: "Reads everything but the logs, the settings and the accounts.", Grants: viewer, BuiltIn: true},
		"operator": {Name: "operator", About: "Also sends work to devices: checks, installs, runs saved scripts, restarts, and makes jobs and tags.", Grants: operator, BuiltIn: true},
		"admin":    {Name: "admin", About: "Also writes scripts, adds and removes devices, reads the logs, and manages settings, accounts and roles.", Grants: admin, BuiltIn: true},
	}
}()

// everything is what the holder of the administrator token has: the
// highest level of every area there is.
func everything() Role {
	r := Role{Name: "admin", Grants: map[string]string{}, BuiltIn: true}
	for _, a := range areas {
		r.Grants[a.ID] = levelRead
		if a.has(levelWrite) {
			r.Grants[a.ID] = levelWrite
		}
	}
	return r
}

// roleLocked is the role of that name, or one with no name and nothing for
// a name that is no role. Callers hold the lock.
func (p *Portal) roleLocked(name string) Role {
	if r, ok := builtInRoles[name]; ok {
		return r
	}
	if r := p.roles[name]; r != nil {
		return *r
	}
	return Role{}
}

// holderLocked is what the one acting has: everything for the holder of
// the administrator token, their role for an account, and for a provider
// that makes accounts the role of whoever let it.
func (p *Portal) holderLocked(actor string) Role {
	if actor == builtIn {
		return everything()
	}
	if id, is := strings.CutPrefix(actor, scimActors); is {
		v, _ := p.provisionerLocked(id)
		return p.roleLocked(v.Most)
	}
	if a := p.accounts[actor]; a != nil && !a.Disabled {
		return p.roleLocked(a.Role)
	}
	return Role{}
}

// Roles are every role, the built-in ones first.
func (p *Portal) Roles() []Role {
	out := []Role{builtInRoles["viewer"], builtInRoles["operator"], builtInRoles["admin"]}
	p.mu.Lock()
	defer p.done()
	var made []Role
	for _, r := range p.roles {
		made = append(made, *r)
	}
	sort.Slice(made, func(a, b int) bool { return made[a].Name < made[b].Name })
	return append(out, made...)
}

// administeredLocked reports whether some account that may sign in can
// manage accounts and roles. account and role, when given, stand in for an
// account's role name and whether it may sign in, and for a role, so that
// a change can be judged before it is made.
func (p *Portal) administeredLocked(account func(*Account) (string, bool), role func(string) Role) bool {
	for _, a := range p.accounts {
		name, on := a.Role, !a.Disabled
		if account != nil {
			name, on = account(a)
		}
		r := p.roleLocked(name)
		if role != nil {
			r = role(name)
		}
		if on && covers(roleLevel(r, areaAccounts), levelWrite) {
			return true
		}
	}
	return false
}

var errNoAdministrator = errors.New("that would leave no account that can manage accounts and roles")

// checkGrants makes the levels a form sent tidy, or says what is wrong.
func checkGrants(grants map[string]string) (map[string]string, error) {
	out := map[string]string{}
	for id, level := range grants {
		a := areaOf(id)
		switch {
		case a == nil:
			return nil, errors.New("there is no permission named " + text.Clip(id, 40))
		case level == "" || level == "none":
			continue
		case !a.has(level):
			return nil, errors.New("the permission " + id + " has no level " + text.Clip(level, 20))
		}
		out[id] = level
	}
	return out, nil
}

// roleChanges says what differs between a role as it was and as it is.
func roleChanges(was, is Role) string {
	var w []string
	for _, a := range areas {
		if old, now := roleLevel(was, a.ID), roleLevel(is, a.ID); old != now {
			w = append(w, a.ID+" from "+a.words(old)+" to "+a.words(now))
		}
	}
	if was.About != is.About {
		w = append(w, "its description")
	}
	return strings.Join(w, "; ")
}

// SaveRole makes a role, or changes one that exists. Nobody makes or
// changes a role that holds more than they hold themselves.
func (p *Portal) SaveRole(actor string, fresh bool, name, about string, grants map[string]string) error {
	name, about = strings.ToLower(strings.TrimSpace(name)), strings.Join(strings.Fields(about), " ")
	if _, fixed := builtInRoles[name]; fixed {
		return errors.New("viewer, operator and admin are built in: they cannot be changed, and no other role can have one of their names")
	}
	if !accountName.MatchString(name) || name == builtIn {
		return errors.New("a role's name is 2 to 32 lower-case letters, digits, dots, dashes or underscores")
	}
	if len([]rune(about)) > 200 || strings.ContainsAny(about, "<>") {
		return errors.New("a role's description is at most 200 characters of plain text")
	}
	grants, err := checkGrants(grants)
	if err != nil {
		return err
	}
	is := Role{Name: name, About: about, Grants: grants}
	p.mu.Lock()
	defer p.done()
	was, mine := p.roles[name], p.holderLocked(actor)
	switch {
	case fresh && was != nil:
		return errors.New("there is already a role called " + name)
	case !fresh && was == nil:
		return errors.New("there is no role called " + name)
	case !mine.holds(is):
		return errors.New("you cannot give a role more than your own role holds")
	case was != nil && !mine.holds(*was):
		return errors.New("you cannot change a role that holds more than your own")
	case actor != builtIn && p.accounts[actor] != nil && p.accounts[actor].Role == name:
		return errors.New("you cannot change the role of the account you are signed in with")
	}
	if p.administeredLocked(nil, nil) && !p.administeredLocked(nil, func(n string) Role {
		if n == name {
			return is
		}
		return p.roleLocked(n)
	}) {
		return errNoAdministrator
	}
	if was == nil {
		p.note(actor, "Made the role "+name+" with "+is.Words())
	} else if what := roleChanges(*was, is); what != "" {
		p.note(actor, "Changed the role "+name+": "+what)
	} else {
		return nil
	}
	p.roles[name] = &is
	return p.put("roles", name, &is)
}

// DeleteRole removes a role. The accounts that hold it are given another
// in the same step, which the one deleting names.
func (p *Portal) DeleteRole(actor, name, moveTo string) error {
	if _, fixed := builtInRoles[name]; fixed {
		return errors.New("viewer, operator and admin are built in and cannot be deleted")
	}
	p.mu.Lock()
	defer p.done()
	was, mine := p.roles[name], p.holderLocked(actor)
	if was == nil {
		return errors.New("there is no role called " + text.Clip(name, 40))
	}
	if !mine.holds(*was) {
		return errors.New("you cannot delete a role that holds more than your own")
	}
	var holders []string
	for _, a := range p.accounts {
		if a.Role == name {
			holders = append(holders, a.Name)
		}
	}
	sort.Strings(holders)
	if len(holders) > 0 {
		next := p.roleLocked(moveTo)
		switch {
		case moveTo == "":
			return errors.New(text.Plural(len(holders), "account") + " " + map[bool]string{true: "has", false: "have"}[len(holders) == 1] + " this role: say which role they are given instead")
		case next.Name == "" || moveTo == name:
			return errors.New("there is no other role called " + text.Clip(moveTo, 40))
		case !mine.holds(next):
			return errors.New("you cannot give a role that holds more than your own")
		case model.Has(holders, actor):
			return errors.New("you cannot change the rights of the account you are signed in with")
		}
		if p.administeredLocked(nil, nil) && !p.administeredLocked(func(a *Account) (string, bool) {
			if a.Role == name {
				return moveTo, !a.Disabled
			}
			return a.Role, !a.Disabled
		}, nil) {
			return errNoAdministrator
		}
		for _, h := range holders {
			p.accounts[h].Role = moveTo
		}
		if err := p.saveAccounts(); err != nil {
			return err
		}
		p.note(actor, "Deleted the role "+name+", and gave the role "+moveTo+" to "+strings.Join(holders, ", "))
	} else {
		p.note(actor, "Deleted the role "+name)
	}
	delete(p.roles, name)
	p.drop("roles", name)
	return nil
}

// Who a request is made by, and with which role.

type roleKey struct{}

func withRole(r *http.Request, role Role) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), roleKey{}, role))
}

// roleOf is the role a request is made with: the one its session had when
// the request arrived. A request that came past no check has none.
func roleOf(r *http.Request) Role {
	role, _ := r.Context().Value(roleKey{}).(Role)
	return role
}

// can reports whether the one making a request has a level in an area.
func can(r *http.Request, area, level string) bool {
	return covers(roleLevel(roleOf(r), area), level)
}

// lacking is the sentence for a person who was refused.
func lacking(role Role, area, level string) string {
	name := area
	if a := areaOf(area); a != nil {
		name = a.Name
	}
	return "Your role is " + role.Name + ", which does not have the permission \"" + name + "\" at the level " + level + "."
}

// roleRefusesJob says whether a role may set a job going: it must have the
// level for everything the job does.
func roleRefusesJob(role Role, j *Job) error {
	for _, need := range jobDoes(j) {
		if !covers(roleLevel(role, need.Area), need.Level) {
			return &refusal{why: lacking(role, need.Area, need.Level) + " This needs it."}
		}
	}
	return nil
}

// grantsFromForm reads the level a form sent for each area, as p_<area>.
// One sent twice is kept as a level that does not exist, so that it is
// refused and not guessed.
func grantsFromForm(r *http.Request) map[string]string {
	r.ParseForm()
	out := map[string]string{}
	for name, values := range r.PostForm {
		if area, ok := strings.CutPrefix(name, "p_"); ok {
			out[area] = "sent more than once"
			if len(values) == 1 {
				out[area] = values[0]
			}
		}
	}
	return out
}

// formArea is one area as a form offers it to one reader: only the levels
// the reader holds, and the level a role being changed has now.
type formArea struct {
	ID, Name, Read, Write, Level string
}

// webRoles serves the Roles page.
func (p *Portal) webRoles(mux *http.ServeMux) {
	type row struct {
		Role
		Granted     string
		Permissions []struct{ Name, Level string }
		Accounts    []string
		Mine        bool // the reader may change or delete it
	}
	list := func(w http.ResponseWriter, r *http.Request, s *session, problem string, status int, edit *Role) {
		mine := roleOf(r)
		holders := map[string][]string{}
		p.mu.Lock()
		for _, a := range p.accounts {
			holders[a.Role] = append(holders[a.Role], a.Name)
		}
		p.done()
		var rows []row
		var names []string
		for _, role := range p.Roles() {
			one := row{Role: role, Granted: role.Words(), Accounts: holders[role.Name], Mine: !role.BuiltIn && mine.holds(role)}
			sort.Strings(one.Accounts)
			for _, a := range areas {
				one.Permissions = append(one.Permissions, struct{ Name, Level string }{a.Name, a.words(roleLevel(role, a.ID))})
			}
			rows = append(rows, one)
			if mine.holds(role) {
				names = append(names, role.Name)
			}
			if edit == nil && role.Name == r.URL.Query().Get("edit") && one.Mine {
				c := role
				edit = &c
			}
		}
		form := []formArea{}
		for _, a := range areas {
			f := formArea{ID: a.ID, Name: a.Name}
			if covers(roleLevel(mine, a.ID), levelRead) {
				f.Read = a.Read
			}
			if covers(roleLevel(mine, a.ID), levelWrite) {
				f.Write = a.Write
			}
			if edit != nil {
				f.Level = edit.Grants[a.ID]
			}
			if f.Read != "" || f.Write != "" {
				form = append(form, f)
			}
		}
		if status != 0 {
			w.WriteHeader(status)
		}
		render(w, "roles.html", struct {
			view
			Rows    []row
			Error   string
			Edit    *Role
			Areas   []formArea
			Givable []string
		}{p.view(r, "Roles", "roles", s), rows, problem, edit, form, names})
	}
	mux.HandleFunc("GET /roles", p.signedIn(areaAccounts, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		list(w, r, s, "", 0, nil)
	}))
	mux.HandleFunc("POST /roles", p.signedIn(areaAccounts, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		grants := grantsFromForm(r)
		name, fresh := r.PostFormValue("was"), false
		if name == "" {
			name, fresh = r.PostFormValue("name"), true
		}
		if err := p.SaveRole(actor(r), fresh, name, r.PostFormValue("about"), grants); err != nil {
			sent := &Role{Name: r.PostFormValue("was"), About: r.PostFormValue("about"), Grants: grants}
			if fresh {
				sent = nil
			}
			list(w, r, s, err.Error(), http.StatusBadRequest, sent)
			return
		}
		http.Redirect(w, r, "/roles", http.StatusSeeOther)
	}))
	mux.HandleFunc("POST /roles/{name}/delete", p.signedIn(areaAccounts, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		if err := p.DeleteRole(actor(r), r.PathValue("name"), r.PostFormValue("move_to")); err != nil {
			list(w, r, s, strconv.Quote(r.PathValue("name"))+" was not deleted: "+err.Error(), http.StatusBadRequest, nil)
			return
		}
		http.Redirect(w, r, "/roles", http.StatusSeeOther)
	}))
}
