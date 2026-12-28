// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/docs"
	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
	"github.com/SkYn3t-Lab/patchbreech/internal/version"
)

// The API for other programs: what the pages show and do, as JSON.
//
// It lives under /api/v2 (the agents' own protocol is /api/v1). A program
// signs in with a key that a person makes on their account page. The key
// acts as that person, with their role and under their name in the record,
// so there is nothing a key can do that its owner could not do on a page:
// reading needs any role, sending work to devices needs an operator. A key
// can be made for less than that: see keys.go, which decides.
// Accounts and settings are not in the API; those are changed on a page.

// APIKey is one key of one account. Only a hash of it is kept.
type APIKey struct {
	ID       string    `json:"id"`
	Hash     string    `json:"hash"`
	Label    string    `json:"label"`
	About    string    `json:"about,omitempty"` // an optional description
	Created  time.Time `json:"created"`
	LastUsed time.Time `json:"last_used,omitempty"`
	// Scope is everything the key is held to: its level in each area, its
	// devices and its last day. See keys.go, which reads a key kept
	// before this field existed into it.
	Scope KeyScope `json:"scope"`
}

const maxAPIKeys = 10

// keyCallsAMinute is how many requests one key is answered in a minute. A
// program that pages through a fleet of a hundred thousand devices, 500 at
// a time, needs 200.
const keyCallsAMinute = 600

type keyCount struct {
	minute int64
	n      int
}

// errBusy is a key that has had its share of this minute.
type errBusy struct{ wait int }

func (e errBusy) Error() string {
	return fmt.Sprintf("this key has made %d requests this minute, which is its share: wait %d seconds", keyCallsAMinute, e.wait)
}

// keyBusy counts a request of a key, and says how many seconds the key has
// to wait when this minute's share is used up. Called with the lock held.
func (p *Portal) keyBusy(id string, now time.Time) int {
	if p.keyCalls == nil {
		p.keyCalls = map[string]keyCount{}
	}
	c := p.keyCalls[id]
	if minute := now.Unix() / 60; c.minute != minute {
		c = keyCount{minute: minute}
	}
	c.n++
	p.keyCalls[id] = c
	if c.n > keyCallsAMinute {
		return int(60 - now.Unix()%60)
	}
	return 0
}

// NewAPIKey makes a key for an account and returns it. It is shown once:
// the portal keeps only its hash.
func (p *Portal) NewAPIKey(name, label, about string, scope KeyScope) (string, error) {
	label, about = strings.Join(strings.Fields(label), " "), strings.Join(strings.Fields(about), " ")
	if label == "" || len([]rune(label)) > 60 || strings.ContainsAny(label, "<>") {
		return "", errors.New("give the key a name, in at most 60 characters of plain text")
	}
	if len([]rune(about)) > 200 || strings.ContainsAny(about, "<>") {
		return "", errors.New("a key's description is at most 200 characters of plain text")
	}
	p.mu.Lock()
	defer p.done()
	a := p.accounts[name]
	if a == nil {
		return "", errors.New("there is no such account")
	}
	if len(a.Keys) >= maxAPIKeys {
		return "", fmt.Errorf("an account has at most %d keys: revoke one first", maxAPIKeys)
	}
	names := map[string]string{}
	for id, d := range p.devices {
		if !d.Revoked {
			names[id] = d.Name
		}
	}
	role := p.roleLocked(a.Role)
	if !covers(roleLevel(role, areaKeys), levelWrite) {
		return "", errors.New("your role is " + role.Name + ", which may not have API keys")
	}
	scope, err := checkScope(scope, role, p.tags, names, time.Now())
	if err != nil {
		return "", err
	}
	id, secret := newSecret(6), newSecret(24)
	a.Keys = append(a.Keys, APIKey{ID: id, Hash: hostos.HashOf(secret), Label: label, About: about, Created: time.Now(), Scope: scope})
	p.note(name, "Made the API key "+strconv.Quote(label)+" with "+scope.GrantWords()+", for "+scope.WhereWords(names)+", until "+scope.UntilWords())
	return "pb_" + id + "_" + secret, p.saveAccounts()
}

// RevokeAPIKey ends a key.
func (p *Portal) RevokeAPIKey(name, id string) error {
	p.mu.Lock()
	defer p.done()
	a := p.accounts[name]
	if a == nil {
		return errors.New("there is no such account")
	}
	for i, k := range a.Keys {
		if k.ID == id {
			a.Keys = append(a.Keys[:i], a.Keys[i+1:]...)
			p.note(name, "Revoked the API key "+strconv.Quote(k.Label))
			return p.saveAccounts()
		}
	}
	return errors.New("there is no such key")
}

// apiWho finds the key a request was sent with, and its owner's role at
// this moment. A key of an account that is turned off does not work.
func (p *Portal) apiWho(r *http.Request) (apiGrant, error) {
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	parts := strings.Split(token, "_")
	from := p.remote(r)
	p.mu.Lock()
	defer p.done()
	if p.throttled(from, "") {
		return apiGrant{}, errThrottled
	}
	if len(parts) == 3 && parts[0] == "pb" && len(parts[1]) == 12 {
		for _, a := range p.accounts {
			for i := range a.Keys {
				k := &a.Keys[i]
				if k.ID == parts[1] && sameHash(k.Hash, hostos.HashOf(parts[2])) && !a.Disabled {
					// Saved at most once a minute: a program may call often.
					// A key that has ended is not used by being refused.
					if time.Since(k.LastUsed) > time.Minute && !k.Ended() && p.down == "" {
						k.LastUsed = time.Now()
						p.saveAccounts()
					}
					if wait := p.keyBusy(k.ID, time.Now()); wait > 0 {
						return apiGrant{}, errBusy{wait}
					}
					return apiGrant{Owner: a.Name, Role: p.roleLocked(a.Role), Key: *k}, nil
				}
			}
		}
	}
	p.sawFailure(from, "")
	return apiGrant{}, errDenied
}

func apiFail(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// The shapes the API answers with. They are written out here, field by
// field, so that nothing kept about a device or a job reaches a program by
// accident: a device's record holds the hash of its secret, for one.

type apiUpdate struct {
	Kind            string `json:"kind"`
	Name            string `json:"name"`
	Installed       string `json:"installed,omitempty"`
	Available       string `json:"available,omitempty"`
	Security        bool   `json:"security"`
	Blocked         string `json:"blocked,omitempty"`
	InstallingTakes string `json:"installing_takes,omitempty"`
	Why             string `json:"why,omitempty"`
	// Fixes are the published vulnerabilities the update fixes, and Rated
	// its publisher's rating of the worst; both only when the publisher
	// states them.
	Fixes []string `json:"fixes,omitempty"`
	Rated string   `json:"rated,omitempty"`
	// Exploited are those of Fixes that attackers are known to use.
	Exploited []string `json:"exploited,omitempty"`
	// EPSS is the highest likelihood among Fixes of being attacked in the
	// next 30 days, from 0 to 1, and the share of all vulnerabilities that
	// score as low or lower.
	EPSS           *float32 `json:"epss,omitempty"`
	EPSSPercentile *float32 `json:"epss_percentile,omitempty"`
}

type apiDevice struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	System       string     `json:"system,omitempty"`
	Architecture string     `json:"architecture,omitempty"`
	Agent        string     `json:"agent,omitempty"`
	Tags         []string   `json:"tags"`
	Enrolled     time.Time  `json:"enrolled"`
	LastReport   *time.Time `json:"last_report"`
	LastAsked    *time.Time `json:"last_asked_for_work"`
	AccessEnded  bool       `json:"access_ended"`
	// AccessEndedAt is when, for a device whose access was ended since the
	// portal began to keep the day.
	AccessEndedAt *time.Time `json:"access_ended_at,omitempty"`
	LookedAfterBy string     `json:"looked_after_by,omitempty"`
	RestartNeeded bool       `json:"restart_needed"`
	Pending       int        `json:"pending"`
	Security      int        `json:"security_pending"`
	Blocked       int        `json:"blocked"`
	// Unfinished is how many packages on the device did not finish
	// installing. They are no updates and are in no count of updates, and
	// a device that has one is not up to date.
	Unfinished int `json:"unfinished"`
	// Unchecked is why each kind of update that the last scan could not
	// check was not, by kind. A device that has one is not up to date.
	Unchecked map[string]string `json:"could_not_check,omitempty"`
	Packages  int               `json:"packages"`
	Asset     *model.Asset      `json:"asset,omitempty"`
	Updates   []apiUpdate       `json:"updates,omitempty"`
	// NotWhole is those packages, in the answer about one device.
	NotWhole []apiUnfinished `json:"unfinished_packages,omitempty"`
}

// apiUnfinished is a package that is on a device and whose installation
// did not finish. It has no version to install, so it is answered apart
// from the updates and never as one; Detail is what its package manager
// calls its state and what to run on the machine.
type apiUnfinished struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Installed string `json:"installed,omitempty"`
	Detail    string `json:"detail,omitempty"`
}

// A list is answered a page at a time. apiPageDefault is how many items an
// answer holds when the request does not say, and apiPageMost the most it
// may ask for.
const (
	apiPageDefault = 500
	apiPageMost    = 5000
)

// apiPage is one page of a list: its items, where the next page begins
// when there is one, and how many items the whole list has.
type apiPage struct {
	items any
	next  string
	total int
}

// pageLimit is how many items a request asks for in one answer.
func pageLimit(r *http.Request) (int, error) {
	return pageLimitOf(r, apiPageDefault, apiPageMost)
}

// pageLimitOf is pageLimit for a list that has its own size of page and
// its own largest, which the activity record does. What is not a number,
// or is outside the range, is refused and not quietly answered another
// number of items: a program that asked for 1000 and was sent 100 would
// take the list to be shorter than it is.
func pageLimitOf(r *http.Request, usual, most int) (int, error) {
	s := r.URL.Query().Get("limit")
	if s == "" {
		return usual, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > most {
		return 0, fmt.Errorf("limit is a number from 1 to %d", most)
	}
	return n, nil
}

// The activity record is answered fewer lines at a time than other lists.
const (
	activityPageDefault = 100
	activityPageMost    = 500
)

// devicesCounted is whether a request asks, with ?devices=count, for how
// many devices are under each item of a list in place of the devices
// themselves. ?devices=list, or nothing, asks for the devices.
func devicesCounted(r *http.Request) (bool, error) {
	switch r.URL.Query().Get("devices") {
	case "", "list":
		return false, nil
	case "count":
		return true, nil
	}
	return false, errors.New("devices is list or count")
}

// softwareBefore makes the name of a line of software fit to be carried in
// an address, and softwareAfterParam reads it back; what is not one is no
// place at all, and the list begins at its start.
func softwareBefore(cursor string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(cursor))
}

func softwareAfterParam(s string) string {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return ""
	}
	return string(b)
}

// paged cuts a list to the page a request asks for, with ?limit= and the
// ?after= that the answer before named. A list is never answered as null.
func paged[T any](r *http.Request, all []T) (any, int, error) {
	q := r.URL.Query()
	limit, err := pageLimit(r)
	if err != nil {
		return nil, 0, err
	}
	from := 0
	if s := q.Get("after"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 {
			return nil, 0, errors.New("after is the value the Link header of the answer before gave, and nothing else")
		}
		from = n
	}
	if all == nil {
		all = []T{}
	}
	if from > len(all) {
		from = len(all)
	}
	end := min(from+limit, len(all))
	page := apiPage{items: all[from:end], total: len(all)}
	if end < len(all) {
		page.next = strconv.Itoa(end)
	}
	return page, 0, nil
}

// pagedIn is paged for an answer that is an object with the list inside:
// wrap is given the page and returns what is answered.
func pagedIn[T any](r *http.Request, all []T, wrap func(page any) any) (any, int, error) {
	answer, status, err := paged(r, all)
	if err != nil {
		return nil, status, err
	}
	page := answer.(apiPage)
	page.items = wrap(page.items)
	return page, status, nil
}

// apiEndpoint is one endpoint of the API with the area it belongs to and
// the level it needs.
type apiEndpoint struct {
	Request    string `json:"request"`
	Permission string `json:"permission"`
	Level      string `json:"level"`
	Allowed    bool   `json:"allowed"`
}

// apiContainerHost is one device that reports its containers, with what
// its agent said about the list itself.
type apiContainerHost struct {
	Device     string `json:"device"`
	DeviceID   string `json:"device_id"`
	Containers int    `json:"containers"`
	Note       string `json:"note,omitempty"`
}

// apiContainer is one running container. Packages counts what is installed
// inside, what a limit kept out of the report included; Installed lists
// it, for the answer about one device.
type apiContainer struct {
	Device    string          `json:"device"`
	DeviceID  string          `json:"device_id"`
	Name      string          `json:"name"`
	ID        string          `json:"id"`
	Image     string          `json:"image"`
	ImageID   string          `json:"image_id"`
	System    string          `json:"system,omitempty"`
	SystemID  string          `json:"system_id,omitempty"`
	Version   string          `json:"version,omitempty"`
	State     string          `json:"state"`
	Note      string          `json:"note,omitempty"`
	ReadAt    time.Time       `json:"read_at"`
	Packages  int             `json:"packages"`
	LeftOut   int             `json:"left_out"`
	Installed []model.Package `json:"installed,omitempty"`
	// Late is null as long as it is not known what is out of date inside.
	Late     *int      `json:"late"`
	LateAt   time.Time `json:"late_at,omitzero"`
	LateNote string    `json:"late_note,omitempty"`
	Remedy   string    `json:"remedy,omitempty"`
	// PatchedAt is when its packages were updated in place, PatchLostAt when
	// that had been, of a container made again since.
	PatchedAt   time.Time       `json:"patched_at,omitzero"`
	PatchLostAt time.Time       `json:"patch_lost_at,omitzero"`
	Updates     []apiLateInside `json:"updates,omitempty"`
}

// apiLateInside is one package its system has a newer version of.
type apiLateInside struct {
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Current  string `json:"current,omitempty"`
	Target   string `json:"target,omitempty"`
	Security bool   `json:"security"`
}

func apiContainerOf(c containerRow, installed bool) apiContainer {
	out := apiContainer{Device: c.Device, DeviceID: c.DeviceID, Name: c.Name, ID: c.ID, Image: c.Image, ImageID: c.ImageID,
		System: c.System, SystemID: c.SystemID, Version: c.Version, State: c.State, Note: c.Note, ReadAt: c.ReadAt,
		Packages: c.Count, LeftOut: c.LeftOut, LateAt: c.LateAt, LateNote: c.LateNote, Remedy: c.Remedy, PatchedAt: c.PatchedAt, PatchLostAt: c.PatchLostAt}
	if c.Asked() {
		n := len(c.Late)
		out.Late = &n
	}
	if installed {
		out.Installed = c.Packages
		for _, u := range c.Late {
			out.Updates = append(out.Updates, apiLateInside{u.Provider, u.Name, u.Current, u.Target, u.Security})
		}
	}
	return out
}

// apiUpdateOf is an update as the API answers it. What it fixes belongs to
// the vulnerabilities area, and is left out when fixes is false.
func apiUpdateOf(u model.Update, fixes bool) apiUpdate {
	out := apiUpdate{Kind: u.Provider, Name: u.Name, Installed: u.Current, Available: u.Target, Security: u.Security, Blocked: u.Blocked}
	if fixes {
		out.Fixes, out.Rated = u.CVEs, u.Severity
	}
	if u.Target != "" && u.Blocked == "" {
		imp := model.ImpactOf(u)
		out.InstallingTakes, out.Why = imp.Class(), imp.Reason()
	}
	return out
}

// apiDeviceOf is a device as the API answers it: with its updates when
// full, with what they fix when fixes, and with its hardware, which belongs
// to the inventory area, when asset.
func apiDeviceOf(d Device, full, fixes, asset bool) apiDevice {
	out := apiDevice{ID: d.ID, Name: d.Name, Tags: d.Tags, Enrolled: d.Enrolled, AccessEnded: d.Revoked, LookedAfterBy: d.Parent, Packages: d.Packages}
	if out.Tags == nil {
		out.Tags = []string{}
	}
	if d.Revoked && !d.Ended.IsZero() {
		t := d.Ended
		out.AccessEndedAt = &t
	}
	if !d.LastSeen.IsZero() {
		t := d.LastSeen
		out.LastReport = &t
	}
	if !d.LastPoll.IsZero() {
		t := d.LastPoll
		out.LastAsked = &t
	}
	if r := d.Report; r != nil {
		out.System, out.Architecture, out.Agent, out.RestartNeeded = r.OS, r.Arch, r.Agent, r.RebootRequired
		// Pending is what can be installed; what is held back or names no
		// version is counted as blocked.
		sum := r.Summed()
		out.Pending, out.Security = sum.Installable, sum.InstallableSecurity
		out.Blocked = sum.Blocked + sum.Unblocked - sum.Installable
		out.Unfinished = sum.Unfinished
		out.Unchecked = r.Errors
		if full {
			// The reported list holds both; each is answered under its
			// own name, so that nothing that reads updates meets a
			// package with no version to install.
			for _, u := range d.pending() {
				out.Updates = append(out.Updates, apiUpdateOf(u, fixes))
			}
			for _, u := range d.unfinished() {
				out.NotWhole = append(out.NotWhole, apiUnfinished{u.Provider, u.Name, u.Current, u.Blocked})
			}
		}
		if full && asset {
			out.Asset = r.Asset
		}
	}
	return out
}

type apiRun struct {
	ID       string             `json:"id"`
	Device   string             `json:"device"`
	DeviceID string             `json:"device_id"`
	State    string             `json:"state"`
	Created  time.Time          `json:"created"`
	Started  *time.Time         `json:"started"`
	Finished *time.Time         `json:"finished"`
	Steps    []model.StepResult `json:"steps,omitempty"`
}

type apiJob struct {
	ID          string         `json:"id"`
	Title       string         `json:"title"`
	Policy      bool           `json:"policy"`
	Enabled     bool           `json:"enabled"`
	Does        string         `json:"does"`
	On          string         `json:"on"`
	When        string         `json:"when"`
	Next        string         `json:"next,omitempty"`
	LastRun     *time.Time     `json:"last_run"`
	WaitsSince  *time.Time     `json:"waits_for_approval_since,omitempty"`
	MadeBy      string         `json:"made_by,omitempty"`
	ApprovedBy  string         `json:"approved_by,omitempty"`
	TimesRun    int            `json:"times_run"`
	LastResults map[string]int `json:"last_results"`
	TellByMail  []string       `json:"tell_by_mail,omitempty"`
	TellHooks   []string       `json:"tell_webhooks,omitempty"`
	TellProblem string         `json:"tell_problem,omitempty"`
	CoOwners    []string       `json:"co_owners,omitempty"`
	Runs        []apiRun       `json:"runs,omitempty"`
}

// apiChange is one piece of software a job installs, uninstalls or rolls back.
type apiChange struct {
	Do      string `json:"do"` // "install", "uninstall" or "rollback"
	Source  string `json:"source"`
	Name    string `json:"name"`
	Version string `json:"version"`
}

// apiJobIn is a job as a program asks for one.
type apiJobIn struct {
	Title         string       `json:"title"`
	Devices       []string     `json:"devices"`
	Tags          []string     `json:"tags"`
	ExcludeTags   []string     `json:"exclude_tags"`
	Updates       string       `json:"updates"` // "security", "all", "match" or "none"
	Match         string       `json:"match"`
	Kinds         []string     `json:"kinds"`
	Only          string       `json:"only"` // "", "routine" or "no-hands"
	Items         []model.Item `json:"items"`
	Refresh       bool         `json:"refresh"`
	Software      []apiChange  `json:"software"`
	When          string       `json:"when"` // "now", "once" or "recurring"
	At            string       `json:"at"`
	Schedule      string       `json:"schedule"`
	WindowMinutes int          `json:"window_minutes"`
	Rollout       string       `json:"rollout"`
	Order         []string     `json:"order"`   // tags, first to last
	Restart       string       `json:"restart"` // "never", "if-required" or "always"
	Policy        bool         `json:"policy"`
	MinAgeDays    int          `json:"min_age_days"`
	Exclude       []string     `json:"exclude"`
	Approve       bool         `json:"approve"`
	jobExtras
}

func ptr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// webAPI serves the API, and returns its endpoints with what each needs.
func (p *Portal) webAPI(mux *http.ServeMux) []apiEndpoint {
	// handle wraps one endpoint: the key, the area the endpoint belongs to
	// and the level it needs there, the answer as JSON. Every endpoint
	// names both, and is given the portal only as its key may see it.
	var endpoints []apiEndpoint
	handle := func(pattern, area, level string, h func(r *http.Request, v apiView) (any, int, error)) {
		if !(area == areaKey && level == levelRead) && !keyAreaOf(area).has(level) {
			panic("the API endpoint " + pattern + " does not name an area and a level that area has")
		}
		endpoints = append(endpoints, apiEndpoint{Request: pattern, Permission: area, Level: level})
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			// What a key reads is the key's alone: nothing between keeps it.
			w.Header().Set("Cache-Control", "no-store")
			g, err := p.apiWho(r)
			var busy errBusy
			switch {
			case errors.As(err, &busy):
				w.Header().Set("Retry-After", strconv.Itoa(busy.wait))
				apiFail(w, http.StatusTooManyRequests, busy.Error())
				return
			case errors.Is(err, errThrottled):
				apiFail(w, http.StatusTooManyRequests, "too many failed attempts: wait a minute")
				return
			case err != nil:
				apiFail(w, http.StatusUnauthorized, "send an API key as: Authorization: Bearer pb_...")
				return
			}
			who := "key " + g.Key.Label + " of " + g.Owner
			v := apiView{p: p, g: g, now: time.Now()}
			if no := g.refuses(area, level, nil, v.now); no != nil {
				logs.Mark(w, who+", refused: "+no.why)
				apiFail(w, http.StatusForbidden, no.why)
				return
			}
			logs.Mark(w, who)
			most := int64(1 << 20)
			if strings.HasSuffix(pattern, " "+setupPath) {
				most = setupMost
			}
			// A list of devices, with its quotes and line ends as JSON.
			if strings.HasSuffix(pattern, " /api/v2/tags/from-file") {
				most = 2 * listMostBytes
			}
			r.Body = http.MaxBytesReader(w, r.Body, most)
			out, status, err := h(withActor(r, g.Owner), v)
			if err != nil {
				var no *refusal
				switch {
				case errors.As(err, &no) && no.hidden:
					status = http.StatusNotFound
				case errors.As(err, &no):
					status = http.StatusForbidden
					logs.Mark(w, who+", refused: "+no.why)
				case status == 0:
					status = http.StatusBadRequest
				}
				apiFail(w, status, err.Error())
				return
			}
			if t, ok := out.(apiText); ok {
				w.Header().Set("Content-Type", t.kind)
				io.WriteString(w, t.body)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			if page, ok := out.(apiPage); ok {
				// The whole list's size, and where the rest of it is: the
				// same request with after= set, as a Link header.
				w.Header().Set("X-Total-Count", strconv.Itoa(page.total))
				if page.next != "" {
					q := r.URL.Query()
					q.Set("after", page.next)
					w.Header().Set("Link", "<"+r.URL.Path+"?"+q.Encode()+">; rel=\"next\"")
				}
				out = page.items
			}
			if status != 0 {
				w.WriteHeader(status)
			}
			enc := json.NewEncoder(w)
			enc.SetIndent("", "  ")
			enc.Encode(out)
		})
	}
	notFound := errNoSuchThing
	jobOut := func(v apiView, j Job, tasks []model.Task, full bool) apiJob {
		dn := v.names()
		row := describeJob(j, v.scriptNames(), dn)
		out := apiJob{ID: j.ID, Title: j.Title, Policy: j.Policy, Enabled: j.Enabled, Does: row.What, On: row.Targets, When: row.Schedule, Next: row.Next,
			LastRun: ptr(j.LastRun), WaitsSince: ptr(j.Awaiting), MadeBy: j.By, ApprovedBy: j.ApprovedBy, TimesRun: j.Runs, LastResults: map[string]int{}}
		out.TellByMail, out.TellHooks, out.TellProblem, out.CoOwners = j.TellAccounts, p.webhookNames(j.TellWebhooks), j.TellProblem, j.CoOwners
		for _, t := range tasks {
			if t.JobID != j.ID {
				continue
			}
			if !j.LastRun.IsZero() && !t.Created.Before(j.LastRun) {
				out.LastResults[t.State]++
			}
			if full {
				out.Runs = append(out.Runs, apiRun{ID: t.ID, Device: dn[t.DeviceID], DeviceID: t.DeviceID, State: t.State, Created: t.Created, Started: ptr(t.Started), Finished: ptr(t.Finished), Steps: t.Results})
			}
		}
		sort.Slice(out.Runs, func(a, b int) bool { return out.Runs[a].Created.After(out.Runs[b].Created) })
		return out
	}
	start := func(r *http.Request, v apiView, j *Job) (any, int, error) {
		if no := v.start(j); no != nil {
			return nil, 0, no
		}
		j.TellBase = p.address(r)
		if err := p.SaveJob(actor(r), j); err != nil {
			return nil, http.StatusBadRequest, err
		}
		out := map[string]string{"job": j.ID, "see": "/api/v2/jobs/" + j.ID}
		if !j.Awaiting.IsZero() {
			out["waits_for"] = "approval by a second person"
		}
		return out, http.StatusCreated, nil
	}
	device := func(r *http.Request, v apiView) (Device, bool) { return v.device(r.PathValue("id")) }

	handle("GET /api/v2", areaKey, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		k := v.g.Key
		// The levels are the ones the key has at this moment: what its
		// owner's role does not allow is not among them.
		permissions := map[string]string{}
		for _, a := range keyAreas {
			permissions[a.ID] = "none"
			for _, level := range []string{levelRead, levelWrite} {
				if a.has(level) && v.g.refuses(a.ID, level, nil, v.now) == nil {
					permissions[a.ID] = level
				}
			}
		}
		devices := map[string]any{"which": k.Scope.Devices}
		switch k.Scope.Devices {
		case devicesTagged:
			devices["tags"] = k.Scope.Tags
		case devicesChosen:
			devices["ids"] = k.Scope.IDs
		}
		var ends any
		if k.Scope.Until != "" {
			ends = k.Scope.Until
		}
		can := []apiEndpoint{}
		for _, e := range endpoints {
			e.Allowed = v.g.refuses(e.Permission, e.Level, nil, v.now) == nil
			can = append(can, e)
		}
		return map[string]any{"patchbreech": version.Version, "you": actor(r),
			"key":       map[string]any{"name": k.Label, "description": k.About, "permissions": permissions, "devices": devices, "ends": ends},
			"endpoints": can}, 0, nil
	})
	handle("GET /api/v2/openapi.json", areaKey, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		return json.RawMessage(docs.OpenAPI), 0, nil
	})
	handle("GET /api/v2/overview", areaOverview, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		o := v.overview()
		kinds := map[string]int{}
		for _, k := range o.Kinds {
			kinds[k.Name] = k.Updates
		}
		// The pending updates by what installing them takes are counted
		// with every count beside them, in one pass and of the same
		// devices: the ones reporting now. A count kept until a device
		// changes could not be used: a device stops reporting by time
		// passing, which changes nothing about it.
		takes := o.Takes
		// Reporting, not reporting and waiting for a first report are
		// every device between them.
		return map[string]any{"devices": o.Devices, "reporting": o.Reporting, "waiting_for_a_first_report": o.Waiting,
			"up_to_date": o.Current, "with_updates_pending": o.Pending, "with_security_fixes_pending": o.Security,
			"needing_a_restart": o.Restart, "not_reporting": o.Silent, "with_something_not_checked": o.Unchecked, "with_updates_waiting_too_long": o.Stuck, "policies_needing_attention": o.Policies, "with_updates_nothing_installs": o.Uncovered, "updates_pending": o.Updates, "pending_by_kind": kinds, "pending_by_what_installing_takes": takes,
			"runs_last_seven_days": map[string]int{"finished_cleanly": o.Done, "did_not": o.Failed, "under_way_or_waiting": o.Open}}, 0, nil
	})
	handle("GET /api/v2/metrics", areaOverview, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		return apiText{metricsKind, v.metrics()}, 0, nil
	})
	handle("GET /api/v2/numbers", areaOverview, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		// What the Dashboard page is drawn from. It is about every
		// device, so a key that is for some devices only may not read it.
		if s := v.g.Key.Scope; s.limited() {
			return nil, 0, &refusal{why: "this key is for " + s.only() + " only, and the numbers of each day are about every device"}
		}
		n := dashRange(r)
		days := dashDays(v.now, n)
		rows, err := v.p.dashNumbers(days, v.now)
		if err != nil {
			return nil, http.StatusServiceUnavailable, errors.New("the numbers of each day could not be read from the database")
		}
		type number struct {
			Day   string `json:"day"`
			Tag   string `json:"tag,omitempty"`
			Name  string `json:"name"`
			Value int64  `json:"value"`
		}
		out := make([]number, 0, len(rows))
		for _, row := range rows {
			out = append(out, number{row.Day, strings.TrimPrefix(row.Scope, "tag:"), row.Name, row.Value})
		}
		return map[string]any{"from": days[0], "to": days[n-1], "numbers": out}, 0, nil
	})
	handle("GET /api/v2/devices", areaDevices, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		out := []apiDevice{}
		for _, d := range v.devices() {
			out = append(out, apiDeviceOf(d, false, false, false))
		}
		sort.Slice(out, func(a, b int) bool { return out[a].Name < out[b].Name })
		return paged(r, out)
	})
	handle("GET /api/v2/devices/{id}", areaDevices, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		d, ok := device(r, v)
		if !ok {
			return nil, http.StatusNotFound, notFound
		}
		out := apiDeviceOf(*v.p.listed(&d), true, v.reads(areaVulns), v.reads(areaInventory))
		for i := range out.Updates {
			out.Updates[i].Exploited = exploitedOf(v.p.known(), out.Updates[i].Fixes)
			out.Updates[i].EPSS, out.Updates[i].EPSSPercentile = epss(likeliest(v.p.likelihoods(), out.Updates[i].Fixes))
		}
		return out, 0, nil
	})
	handle("GET /api/v2/devices/{id}/software", areaInventory, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		d, ok := device(r, v)
		if !ok {
			return nil, http.StatusNotFound, notFound
		}
		return paged(r, v.software(d))
	})
	handle("GET /api/v2/software", areaInventory, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("name")))
		if q == "" {
			return nil, 0, errors.New("give ?name= with part of a name: every device's whole list is under /api/v2/devices/{id}/software")
		}
		type on struct {
			Device   string `json:"device"`
			DeviceID string `json:"device_id"`
			Kind     string `json:"kind"`
			Name     string `json:"name"`
			Version  string `json:"version"`
		}
		// A key for every device is answered from the database a page at
		// a time, in the order of name, kind and device. A key for some
		// devices only is answered from those devices' own lists.
		if !v.g.Key.Scope.limited() {
			limit, err := pageLimit(r)
			if err != nil {
				return nil, 0, err
			}
			ask := softwareAsk{Query: q, Limit: limit + 1}
			total, err := v.p.store.softwareMatches(ask)
			if err == nil {
				var lines []softwareLine
				if lines, err = v.p.store.softwareLines(ask, softwareAfterParam(r.URL.Query().Get("after"))); err == nil {
					page := apiPage{total: total}
					if len(lines) > limit {
						lines = lines[:limit]
						page.next = softwareBefore(softwareCursor(lines[limit-1]))
					}
					out := make([]on, 0, len(lines))
					for _, l := range lines {
						out = append(out, on(l))
					}
					page.items = out
					return page, 0, nil
				}
			}
			logs.Logf("error", "The fleet's software could not be read for the API", "why", err.Error())
			return nil, http.StatusServiceUnavailable, errors.New("the list of software could not be read just now: ask again in a moment")
		}
		out := []on{}
		for _, d := range v.devices() {
			if d.Revoked {
				continue
			}
			for _, pkg := range v.software(d) {
				if strings.Contains(strings.ToLower(pkg.Name), q) {
					out = append(out, on{d.Name, d.ID, pkg.Kind, pkg.Name, pkg.Version})
				}
			}
		}
		return paged(r, out)
	})
	handle("GET /api/v2/containers", areaInventory, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		rows, hosts, _ := containersOf(v.devices())
		// The containers are the list that is paged. The devices that
		// report them are named beside it, a page of them at most, with how
		// many there are.
		devices := []apiContainerHost{}
		for _, h := range hosts {
			if len(devices) == apiPageDefault {
				break
			}
			devices = append(devices, apiContainerHost{h.Name, h.ID, h.Containers, h.Note})
		}
		out := []apiContainer{}
		for _, c := range rows {
			out = append(out, apiContainerOf(c, false))
		}
		return pagedIn(r, out, func(page any) any {
			return map[string]any{"devices": devices, "devices_total": len(hosts), "containers": page}
		})
	})
	handle("GET /api/v2/devices/{id}/containers", areaInventory, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		d, ok := device(r, v)
		if !ok {
			return nil, http.StatusNotFound, notFound
		}
		rows, hosts, _ := containersOf([]Device{d})
		out := []apiContainer{}
		for _, c := range rows {
			out = append(out, apiContainerOf(c, true))
		}
		note := ""
		if len(hosts) > 0 {
			note = hosts[0].Note
		}
		return map[string]any{"reported": len(hosts) > 0, "note": note, "containers": out}, 0, nil
	})
	handle("GET /api/v2/vulnerabilities", areaVulns, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		type waiting struct {
			ID      string   `json:"id"`
			Name    string   `json:"name"`
			Updates []string `json:"updates"`
		}
		type row struct {
			ID        string    `json:"id"`
			Rated     string    `json:"rated,omitempty"`
			Exploited bool      `json:"exploited"`
			EPSS      *float32  `json:"epss,omitempty"`
			Share     *float32  `json:"epss_percentile,omitempty"`
			FixedBy   []string  `json:"fixed_by"`
			Devices   []waiting `json:"devices"`
			// FixPublished is false for one nobody has published a fix
			// for, which ?fix=none lists: Says is then what the publishers
			// say of it and Packages the source packages that have it.
			FixPublished bool     `json:"fix_published"`
			Says         string   `json:"publisher_says,omitempty"`
			Packages     []string `json:"packages,omitempty"`
		}
		// tally is a vulnerability with how many devices wait in place of
		// the devices themselves, which is what ?devices=count asks for:
		// across thousands of devices the devices are nearly all of the
		// answer, and a caller that wants the list alone need not be sent
		// them.
		type tally struct {
			ID        string   `json:"id"`
			Rated     string   `json:"rated,omitempty"`
			Exploited bool     `json:"exploited"`
			EPSS      *float32 `json:"epss,omitempty"`
			Share     *float32 `json:"epss_percentile,omitempty"`
			FixedBy   []string `json:"fixed_by"`
			Waiting   int      `json:"devices_total"`

			FixPublished bool     `json:"fix_published"`
			Says         string   `json:"publisher_says,omitempty"`
			Packages     []string `json:"packages,omitempty"`
		}
		counted, err := devicesCounted(r)
		if err != nil {
			return nil, 0, err
		}
		rated, by := r.URL.Query().Get("rated"), r.URL.Query().Get("by")
		if by != "" && by != byLikelihood {
			return nil, 0, errors.New("by is likelihood, for the likeliest to be attacked first, or nothing")
		}
		out := []row{}
		fix := r.URL.Query().Get("fix")
		if fix != "" && fix != "published" && fix != "none" {
			return nil, 0, errors.New("fix is published, for those a pending update fixes, or none, for those nobody has published a fix for")
		}
		if fix == "none" {
			unread := errors.New("the vulnerabilities could not be read just now: ask again in a moment")
			var lines []openLine
			var seen map[string]string // the names of the devices the key sees
			var err error
			if v.g.Key.Scope.limited() {
				var ids []string
				seen = map[string]string{}
				for _, d := range v.devices() {
					ids, seen[d.ID] = append(ids, d.ID), d.Name
				}
				lines, err = v.p.store.openAmong(ids)
				lines = v.p.openRanked(lines)
			} else {
				lines, err = v.p.openFleet()
			}
			if err != nil {
				logs.Logf("error", "The vulnerabilities with no published fix could not be read", "why", err.Error())
				return nil, http.StatusServiceUnavailable, unread
			}
			kept := openMatching(lines, rated, "")
			if by == byLikelihood {
				sort.SliceStable(kept, func(a, b int) bool { return scoreOf(kept[a].Likely) > scoreOf(kept[b].Likely) })
			}
			answer, status, err := paged(r, kept)
			if err != nil {
				return nil, status, err
			}
			page := answer.(apiPage)
			shown := page.items.([]openLine)
			if counted {
				tallies := make([]tally, 0, len(shown))
				for _, l := range shown {
					score, share := epss(l.Likely)
					tallies = append(tallies, tally{ID: l.ID, Rated: l.Severity, Exploited: l.Exploited, EPSS: score, Share: share, FixedBy: []string{}, Waiting: l.Waiting, Says: l.Says, Packages: l.Packages})
				}
				page.items = tallies
				return page, 0, nil
			}
			if seen == nil {
				seen = map[string]string{}
				for _, d := range v.devices() {
					seen[d.ID] = d.Name
				}
			}
			ids := make([]string, len(shown))
			for i, l := range shown {
				ids[i] = l.ID
			}
			on, err := v.p.store.openDevices(ids)
			if err != nil {
				logs.Logf("error", "The devices that have a vulnerability could not be read", "why", err.Error())
				return nil, http.StatusServiceUnavailable, unread
			}
			for _, l := range shown {
				item := row{ID: l.ID, Rated: l.Severity, Exploited: l.Exploited, FixedBy: []string{}, Devices: []waiting{}, Says: l.Says, Packages: l.Packages}
				item.EPSS, item.Share = epss(l.Likely)
				for _, id := range on[l.ID] {
					if name, ok := seen[id]; ok {
						item.Devices = append(item.Devices, waiting{ID: id, Name: name, Updates: []string{}})
					}
				}
				out = append(out, item)
			}
			page.items = out
			return page, 0, nil
		}
		if !v.g.Key.Scope.limited() {
			// A key that sees every device is answered from the database:
			// the lines, and the devices and updates of the ones this
			// page of the answer holds and no others.
			var kept []vulnLine
			for _, line := range v.p.vulnLines() {
				if ratedAs(rated, line.Severity, line.Exploited) {
					kept = append(kept, line)
				}
			}
			answer, status, err := paged(r, vulnLinesBy(by, kept))
			if err != nil {
				return nil, status, err
			}
			page := answer.(apiPage)
			shown := page.items.([]vulnLine)
			if counted {
				// Each line carries its count already, so the devices are
				// not read at all.
				tallies := make([]tally, 0, len(shown))
				for _, line := range shown {
					score, share := epss(line.Likely)
					tallies = append(tallies, tally{ID: line.ID, Rated: line.Severity, Exploited: line.Exploited, EPSS: score, Share: share, FixedBy: line.Fixes, Waiting: line.Waiting, FixPublished: true})
				}
				page.items = tallies
				return page, 0, nil
			}
			ids := make([]string, len(shown))
			for i, line := range shown {
				ids[i] = line.ID
			}
			fixes, err := v.p.store.vulnFixes(ids, "")
			if err != nil {
				logs.Logf("error", "The updates that fix vulnerabilities could not be read", "why", err.Error())
				return nil, http.StatusServiceUnavailable, errors.New("the vulnerabilities could not be read just now: ask again in a moment")
			}
			for _, line := range shown {
				item := row{ID: line.ID, Rated: line.Severity, Exploited: line.Exploited, FixedBy: line.Fixes, FixPublished: true}
				item.EPSS, item.Share = epss(line.Likely)
				for _, f := range fixes[line.ID] {
					if n := len(item.Devices); n == 0 || item.Devices[n-1].ID != f.DeviceID {
						item.Devices = append(item.Devices, waiting{ID: f.DeviceID, Name: f.Device})
					}
					on := &item.Devices[len(item.Devices)-1]
					on.Updates = append(on.Updates, f.Name)
				}
				out = append(out, item)
			}
			page.items = out
			return page, 0, nil
		}
		rows := slices.Clone(v.vulns())
		// Ranked as the page's lines are, by the same rule.
		lines, at := linesOf(rows), make(map[string]int, len(rows))
		for i := range rows {
			at[rows[i].ID] = i
		}
		v.p.rankVulnLines(lines)
		lines = vulnLinesBy(by, lines)
		ranked := make([]vuln, len(rows))
		for i, line := range lines {
			ranked[i] = rows[at[line.ID]]
			ranked[i].Exploited, ranked[i].Likely = line.Exploited, line.Likely
		}
		rows = ranked
		if counted {
			tallies := []tally{}
			for _, found := range rows {
				if ratedAs(rated, found.Severity, found.Exploited) {
					score, share := epss(found.Likely)
					tallies = append(tallies, tally{ID: found.ID, Rated: found.Severity, Exploited: found.Exploited, EPSS: score, Share: share, FixedBy: found.Fixes, Waiting: len(found.Devices), FixPublished: true})
				}
			}
			return paged(r, tallies)
		}
		for _, found := range rows {
			if !ratedAs(rated, found.Severity, found.Exploited) {
				continue
			}
			item := row{ID: found.ID, Rated: found.Severity, Exploited: found.Exploited, FixedBy: found.Fixes, FixPublished: true}
			item.EPSS, item.Share = epss(found.Likely)
			for _, on := range found.Devices {
				var updates []string
				for _, u := range on.Updates {
					updates = append(updates, u.Name)
				}
				item.Devices = append(item.Devices, waiting{on.ID, on.Name, updates})
			}
			out = append(out, item)
		}
		return paged(r, out)
	})
	handle("GET /api/v2/patching-times", areaOverview, levelRead, apiPatchingTimes)
	handle("GET /api/v2/not-covered", areaDevices, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		// Every pending update that nothing installs, with why. ?why=
		// keeps one reason and ?name= the names that hold that.
		q := r.URL.Query()
		why := q.Get("why")
		if why != "" && gapWords(why) == "" {
			return nil, 0, errors.New("why is no-policy, passed, blocked or unknown")
		}
		out := []apiGap{}
		for _, l := range gapsMatching(v.gaps().Lines, why, strings.ToLower(strings.TrimSpace(q.Get("name")))) {
			out = append(out, apiGapOf(l))
		}
		return paged(r, out)
	})
	handle("GET /api/v2/patches", areaDevices, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		type needs struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}
		type patch struct {
			apiUpdate
			Devices []needs `json:"devices"`
		}
		// tally is an update with how many devices need it in place of the
		// devices themselves, which is what ?devices=count asks for.
		type tally struct {
			apiUpdate
			Needed int `json:"devices_total"`
		}
		counted, err := devicesCounted(r)
		if err != nil {
			return nil, 0, err
		}
		set, fixes := v.patches(), v.reads(areaVulns)
		// ?name= keeps the updates whose name holds that, as the Patches
		// page's search does, so that one update can be asked for without
		// walking every page of the list.
		name := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("name")))
		lines := make([]*patchLine, 0, len(set.Lines))
		for _, line := range set.Lines {
			if name != "" && !strings.Contains(strings.ToLower(line.Name), name) {
				continue
			}
			lines = append(lines, line)
		}
		// Updates of one name stay in the order they are kept in, which is
		// the same every time.
		sort.SliceStable(lines, func(a, b int) bool {
			if lines[a].Security != lines[b].Security {
				return lines[a].Security
			}
			return lines[a].Name < lines[b].Name
		})
		// The devices are read for the updates of the page asked for, and
		// for no others.
		return pagedIn(r, lines, func(page any) any {
			shown := page.([]*patchLine)
			update := func(line *patchLine) apiUpdate {
				u := apiUpdate{Kind: line.Provider, Name: line.Name, Available: line.Target, Security: line.Security,
					InstallingTakes: line.Class, Why: line.Impact.Reason()}
				if fixes {
					u.Fixes, u.Rated, u.Exploited = line.Fixes, line.Rated, exploitedOf(v.p.known(), line.Fixes)
					u.EPSS, u.EPSSPercentile = epss(likeliest(v.p.likelihoods(), line.Fixes))
				}
				return u
			}
			if counted {
				// Each line carries its count already, so the devices are
				// not read at all.
				tallies := make([]tally, 0, len(shown))
				for _, line := range shown {
					tallies = append(tallies, tally{update(line), line.Needed})
				}
				return tallies
			}
			on := v.p.waiting(set, shown, 0)
			out := make([]patch, 0, len(shown))
			for _, line := range shown {
				row := patch{apiUpdate: update(line), Devices: make([]needs, 0, len(on[line]))}
				for _, d := range on[line] {
					row.Devices = append(row.Devices, needs(d))
				}
				out = append(out, row)
			}
			return out
		})
	})
	list := func(policies bool) func(r *http.Request, v apiView) (any, int, error) {
		return func(r *http.Request, v apiView) (any, int, error) {
			jobs, tasks := v.jobs()
			out := []apiJob{}
			for _, j := range jobs {
				if j.Policy == policies {
					out = append(out, jobOut(v, j, tasks, false))
				}
			}
			sort.Slice(out, func(a, b int) bool { return out[a].Title < out[b].Title })
			return paged(r, out)
		}
	}
	handle("GET /api/v2/jobs", areaJobs, levelRead, list(false))
	handle("GET /api/v2/policies", areaJobs, levelRead, list(true))
	handle("GET /api/v2/jobs/{id}", areaJobs, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		j, tasks, ok := v.job(r.PathValue("id"))
		if !ok {
			return nil, http.StatusNotFound, notFound
		}
		return jobOut(v, j, tasks, true), 0, nil
	})
	handle("GET /api/v2/tags", areaTags, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		tags := v.tags()
		type tag = apiTag
		out := []tag{}
		// What each tag is on is gathered in one pass over the devices,
		// whatever the number of tags.
		on := map[string][]string{}
		for _, d := range v.devices() {
			if d.Revoked {
				continue
			}
			for _, name := range d.Tags {
				on[name] = append(on[name], d.Name)
			}
		}
		// ?group= leaves the tags of one group, and ?group=- those in none.
		group, grouped := text.Clip(r.URL.Query().Get("group"), 40), r.URL.Query().Has("group")
		for _, t := range tags {
			g := tagGroup(t.Name)
			if grouped && (group == "-" && g != "" || group != "-" && g != group) {
				continue
			}
			row := tag{Name: t.Name, Group: g, Dynamic: t.Dynamic, Devices: on[t.Name], apiTagPlan: apiPlanOf(t)}
			if row.Devices == nil {
				row.Devices = []string{}
			}
			if t.Dynamic {
				row.Rule = t.Rule.describe()
			}
			sort.Strings(row.Devices)
			out = append(out, row)
		}
		sort.Slice(out, func(a, b int) bool { return out[a].Name < out[b].Name })
		return paged(r, out)
	})
	handle("GET /api/v2/activity", areaActivity, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		if _, no := v.events(); no != nil {
			return nil, 0, no
		}
		limit, err := pageLimitOf(r, activityPageDefault, activityPageMost)
		if err != nil {
			return nil, 0, err
		}
		// The page reads a day it cannot make out as no day at all, which
		// suits a person at a form. A program is told, or it would take
		// the whole record for the days it asked for.
		for _, name := range []string{"since", "until"} {
			if s := r.URL.Query().Get(name); s != "" {
				if _, err := time.ParseInLocation("2006-01-02", s, time.Local); err != nil {
					return nil, 0, errors.New(name + " is a day as 2026-10-08")
				}
			}
		}
		// The same search and days as the Activity page, and the next page
		// asked for by the number of the last line of this one.
		ask := activityAskOf(r)
		ask.Before, ask.Limit = 0, limit+1
		if s := r.URL.Query().Get("after"); s != "" {
			n, err := strconv.ParseInt(s, 10, 64)
			if err != nil || n < 1 {
				return nil, 0, errors.New("after is the value the Link header of the answer before gave, and nothing else")
			}
			ask.Before = n
		}
		lines, total, err := v.p.store.activity(ask)
		if err != nil && ask.Before == 0 {
			// The first page is answered from the lines held in memory
			// while the database is away, as it was before it was read.
			logs.Logf("warn", "The activity record could not be read from the database, so the API answers from the lines held in memory", "why", err.Error())
			ask.Limit = limit
			lines, total = v.p.activityHeld(ask)
			err = nil
		}
		if err != nil {
			logs.Logf("error", "The activity record could not be read for the API", "why", err.Error())
			return nil, http.StatusServiceUnavailable, errors.New("the activity record could not be read just now: ask again in a moment")
		}
		page := apiPage{total: total}
		if len(lines) > limit {
			lines = lines[:limit]
			page.next = strconv.FormatInt(lines[limit-1].ID, 10)
		}
		out := make([]Event, 0, len(lines))
		for _, l := range lines {
			out = append(out, l.Event)
		}
		page.items = out
		return page, 0, nil
	})

	handle("POST /api/v2/devices/{id}/check", areaDevices, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		d, ok := device(r, v)
		if !ok {
			return nil, http.StatusNotFound, notFound
		}
		return start(r, v, &Job{Title: "Check " + d.Name + " for updates", Devices: []string{d.ID}, When: "now", Reboot: "never", Enabled: true,
			Select: model.Selection{Mode: "none"}, Pre: []model.Action{{Kind: "refresh"}}})
	})
	handle("POST /api/v2/devices/{id}/restart", areaRestart, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		d, ok := device(r, v)
		if !ok {
			return nil, http.StatusNotFound, notFound
		}
		return start(r, v, &Job{Title: "Restart " + d.Name, Devices: []string{d.ID}, When: "now", Reboot: "always", Enabled: true, Select: model.Selection{Mode: "none"}})
	})
	handle("POST /api/v2/devices/{id}/install", areaInstall, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		d, ok := device(r, v)
		if !ok {
			return nil, http.StatusNotFound, notFound
		}
		var in apiJobIn
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			return nil, 0, errors.New("send a JSON object, such as {\"updates\": \"security\", \"only\": \"routine\"}")
		}
		j := &Job{Devices: []string{d.ID}, When: "now", Reboot: "never", Enabled: true, Pre: []model.Action{{Kind: "refresh"}},
			Select: model.Selection{Mode: in.Updates, Only: in.Only, Match: in.Match, Providers: in.Kinds, Items: in.Items}}
		switch {
		case len(in.Items) > 0:
			j.Select.Mode, j.Title = "manual", fmt.Sprintf("Install %s on %s", text.Plural(len(in.Items), "chosen update"), d.Name)
		case in.Updates == "security":
			j.Title = "Install security fixes on " + d.Name
		case in.Updates == "all":
			j.Title = "Install everything pending on " + d.Name
		case in.Updates == "match":
			j.Title = "Install updates named like " + in.Match + " on " + d.Name
		default:
			return nil, 0, errors.New("\"updates\" is \"security\", \"all\" or \"match\", or give \"items\"")
		}
		if in.Only != "" && in.Only != "routine" && in.Only != "no-hands" {
			return nil, 0, errors.New("\"only\" is \"routine\" or \"no-hands\"")
		}
		if in.Restart != "" {
			j.Reboot = in.Restart
		}
		return start(r, v, j)
	})
	handle("POST /api/v2/jobs", areaJobs, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		var in apiJobIn
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			return nil, 0, errors.New("send a JSON object describing the job")
		}
		j := &Job{Title: in.Title, Devices: in.Devices, Tags: in.Tags, ExcludeTags: in.ExcludeTags, When: in.When, Cron: in.Schedule, WindowMinutes: in.WindowMinutes,
			Rollout: in.Rollout, Order: in.Order, Reboot: in.Restart, Enabled: true, Policy: in.Policy, MinAgeDays: in.MinAgeDays, Approve: in.Approve,
			Select: model.Selection{Mode: in.Updates, Only: in.Only, Match: in.Match, Providers: in.Kinds, Items: in.Items, Exclude: in.Exclude}}
		if err := in.jobExtras.put(j); err != nil {
			return nil, 0, err
		}
		if len(in.Items) > 0 {
			j.Select.Mode = "manual"
		}
		switch j.Select.Mode {
		case "all", "security", "match", "manual":
		case "", "none":
			j.Select.Mode = "none"
		default:
			return nil, 0, errors.New("\"updates\" is \"security\", \"all\", \"match\" or \"none\"")
		}
		if in.Only != "" && in.Only != "routine" && in.Only != "no-hands" {
			return nil, 0, errors.New("\"only\" is \"routine\" or \"no-hands\"")
		}
		if j.When == "" {
			j.When = "now"
		}
		if j.Policy {
			j.When = "recurring"
		}
		if j.When != "now" && j.When != "once" && j.When != "recurring" {
			return nil, 0, errors.New("\"when\" is \"now\", \"once\" or \"recurring\"")
		}
		switch j.Reboot {
		case "":
			j.Reboot = "never"
		case "never", "if-required", "always":
		default:
			return nil, 0, errors.New("\"restart\" is \"never\", \"if-required\" or \"always\"")
		}
		if in.At != "" {
			at, err := time.Parse(time.RFC3339, in.At)
			if err != nil {
				return nil, 0, errors.New("\"at\" is a time such as 2026-10-08T03:00:00Z")
			}
			j.At = at
		}
		if in.Refresh {
			j.Pre = []model.Action{{Kind: "refresh"}}
		}
		for _, c := range in.Software {
			if !model.Changes(c.Do) {
				return nil, 0, errors.New("the \"do\" of a piece of software is \"install\", \"uninstall\" or \"rollback\"")
			}
			j.Pre = append(j.Pre, model.Action{Kind: c.Do, Source: c.Source, Name: c.Name, Version: c.Version})
		}
		// A device is named by its ID; a name that is not one finds nothing.
		known := v.names()
		for _, id := range j.Devices {
			if known[id] == "" {
				return nil, 0, errors.New("there is no device with the ID " + strconv.Quote(text.Clip(id, 40)))
			}
		}
		return start(r, v, j)
	})
	handle("PUT /api/v2/jobs/{id}/people", areaJobs, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		var in struct {
			TellByMail   *[]string `json:"tell_by_mail"`
			TellWebhooks *[]string `json:"tell_webhooks"`
			CoOwners     *[]string `json:"co_owners"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			return nil, 0, errors.New("send a JSON object with tell_by_mail, tell_webhooks or co_owners")
		}
		// A key for some devices changes only a job of its devices.
		if _, _, ok := v.job(r.PathValue("id")); !ok {
			return nil, http.StatusNotFound, notFound
		}
		if err := p.SetPeople(actor(r), r.PathValue("id"), People{in.TellByMail, in.TellWebhooks, in.CoOwners}, p.address(r)); err != nil {
			if errors.Is(err, errDenied) {
				return nil, http.StatusNotFound, notFound
			}
			return nil, 0, err
		}
		return map[string]string{"job": r.PathValue("id"), "see": "/api/v2/jobs/" + r.PathValue("id")}, 0, nil
	})
	handle("POST /api/v2/jobs/{id}/{action}", areaJobs, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		action := r.PathValue("action")
		switch action {
		case "run", "approve", "skip", "enable", "disable":
		default:
			return nil, http.StatusNotFound, errors.New("a job can be told to run, approve, skip, enable or disable")
		}
		if err := v.jobAction(r.PathValue("id"), action); err != nil {
			if errors.Is(err, errDenied) {
				return nil, http.StatusNotFound, notFound
			}
			return nil, 0, err
		}
		return map[string]string{"job": r.PathValue("id"), "did": action}, 0, nil
	})
	p.apiFleet(handle)
	p.apiManage(handle)
	p.apiMore(handle)
	p.apiPeople(handle)
	p.apiWebhooks(handle)
	p.apiProvision(handle)
	p.apiSetup(handle)
	p.apiGoals(handle)
	p.apiGroupRoles(handle)
	p.apiDeviceList(handle)
	// Anything else under /api/v2 is not there, and says so as JSON.
	mux.HandleFunc("/api/v2/", func(w http.ResponseWriter, r *http.Request) {
		apiFail(w, http.StatusNotFound, "there is no such part of the API: GET /api/v2 lists what there is")
	})
	return endpoints
}
