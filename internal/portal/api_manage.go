// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/support"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// The requests of the API for what an administrator arranges once and the
// portal then keeps to: saved scripts, the names that nothing installs,
// the rules about software, the checks tied to a package, and where a
// program that no package manager knows comes from. Each needs what its
// page needs, and each goes through the function its page's form goes
// through, so a request is refused for the reason a form would be.
//
// All of it is kept for the whole fleet, so a key that is for some devices
// only is refused every one of these.

// apiScript is a saved script. A list leaves the text out and says how
// long it is.
type apiScript struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Shell   string    `json:"shell"`
	Updated time.Time `json:"updated"`
	Size    int       `json:"size"`
	Body    *string   `json:"body,omitempty"`
}

// apiScriptIn is what a script is saved from.
type apiScriptIn struct {
	Name  string `json:"name"`
	Shell string `json:"shell"`
	Body  string `json:"body"`
}

// apiHold is a name that nothing installs, or a limit on how new it may
// become.
type apiHold struct {
	ID           string    `json:"id"`
	Pattern      string    `json:"pattern"`
	Tag          string    `json:"tag,omitempty"`
	Device       string    `json:"device,omitempty"`
	Why          string    `json:"why,omitempty"`
	LimitName    string    `json:"limit_name,omitempty"`
	LimitDevice  string    `json:"limit_device,omitempty"`
	LimitVersion string    `json:"limit_version,omitempty"`
	By           string    `json:"by"`
	Made         time.Time `json:"made"`
	// Review is the day to look at it again, where one was given.
	Review string `json:"review,omitempty"`
}

// apiHoldIn is what a hold is made from.
type apiHoldIn struct {
	Pattern     string `json:"pattern"`
	Tag         string `json:"tag"`
	Device      string `json:"device"`
	Why         string `json:"why"`
	LimitName   string `json:"limit_name"`
	LimitDevice string `json:"limit_device"`
	Review      string `json:"review"`
}

// apiSoftwareRule is a rule about what software devices must or must not
// have.
type apiSoftwareRule struct {
	ID      string `json:"id"`
	Name    string `json:"name,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Pattern string `json:"pattern"`
	Must    string `json:"must"`
	Version string `json:"version,omitempty"`
	Tag     string `json:"tag,omitempty"`
}

// apiSoftwareRuleIn is what a rule is made from.
type apiSoftwareRuleIn struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Pattern string `json:"pattern"`
	Must    string `json:"must"`
	Version string `json:"version"`
	Tag     string `json:"tag"`
}

// apiCheck is a check tied to a package: a script that says whether the
// package still works, and one that repairs it.
type apiCheck struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Package string    `json:"package"`
	Tag     string    `json:"tag,omitempty"`
	Device  string    `json:"device,omitempty"`
	Script  string    `json:"script"`
	Repair  string    `json:"repair,omitempty"`
	By      string    `json:"by"`
	Made    time.Time `json:"made"`
}

// apiCheckIn is what a check is made from.
type apiCheckIn struct {
	Name    string `json:"name"`
	Package string `json:"package"`
	Tag     string `json:"tag"`
	Device  string `json:"device"`
	Script  string `json:"script"`
	Repair  string `json:"repair"`
}

// apiProgram is where a program comes from that no package manager knows,
// and for which devices.
type apiProgram struct {
	updates.VendorProgram
	Tag    string    `json:"tag,omitempty"`
	Device string    `json:"device,omitempty"`
	By     string    `json:"by"`
	Made   time.Time `json:"made"`
}

// apiProgramIn is what such a definition is saved from.
type apiProgramIn struct {
	updates.VendorProgram
	Tag    string `json:"tag"`
	Device string `json:"device"`
}

// apiDeleted is what was deleted, and that it was.
type apiDeleted struct {
	ID  string `json:"id"`
	Did string `json:"did"`
}

// apiRan is a check that was sent to its devices again.
type apiRan struct {
	Check string `json:"check"`
	Did   string `json:"did"`
}

func apiHoldOf(h model.Hold) apiHold {
	return apiHold{Review: dayOf(h.Review), ID: h.ID, Pattern: h.Pattern, Tag: h.Tag, Device: h.Device, Why: h.Why,
		LimitName: h.LimitName, LimitDevice: h.LimitDevice, LimitVersion: h.LimitVersion, By: h.By, Made: h.Made}
}

// A check and a definition are answered with the fields the portal keeps
// of them, under the names the API gives those fields.
func apiCheckOf(c PackageCheck) apiCheck { return apiCheck(c) }

func apiProgramOf(r ReleaseProgram) apiProgram { return apiProgram(r) }

// apiManage registers those requests.
func (p *Portal) apiManage(handle func(pattern, area, level string, h func(r *http.Request, v apiView) (any, int, error))) {
	notFound := errNoSuchThing
	whole := func(v apiView) *refusal { return v.fleetWide("this is kept for the whole fleet") }
	read := func(r *http.Request, into any, example string) error {
		if err := json.NewDecoder(r.Body).Decode(into); err != nil {
			return errors.New("send a JSON object, such as " + example)
		}
		return nil
	}

	// Saved scripts.
	scriptOf := func(s model.Script, text bool) apiScript {
		out := apiScript{ID: s.ID, Name: s.Name, Shell: s.Shell, Updated: s.Updated, Size: len(s.Body)}
		if text {
			body := s.Body
			out.Body = &body
		}
		return out
	}
	script := func(id string) (model.Script, bool) {
		_, _, scripts, _, _ := p.snapshot()
		at := slices.IndexFunc(scripts, func(s model.Script) bool { return s.ID == id })
		if at < 0 {
			return model.Script{}, false
		}
		return scripts[at], true
	}
	scriptIn := func(r *http.Request) (apiScriptIn, error) {
		var in apiScriptIn
		if err := read(r, &in, `{"name": "restart nginx", "shell": "sh", "body": "systemctl restart nginx"}`); err != nil {
			return in, err
		}
		if in.Shell != "" && in.Shell != "sh" && in.Shell != "powershell" {
			return in, errors.New(`"shell" is "sh" or "powershell"`)
		}
		return in, nil
	}
	handle("GET /api/v2/scripts", areaScripts, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		_, _, scripts, _, _ := p.snapshot()
		out := []apiScript{}
		for _, s := range scripts {
			out = append(out, scriptOf(s, false))
		}
		return paged(r, out)
	})
	handle("GET /api/v2/scripts/{id}", areaScripts, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		s, ok := script(r.PathValue("id"))
		if !ok {
			return nil, http.StatusNotFound, notFound
		}
		return scriptOf(s, true), 0, nil
	})
	handle("POST /api/v2/scripts", areaScriptEditing, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		in, err := scriptIn(r)
		if err != nil {
			return nil, 0, err
		}
		id, err := p.SaveScript(actor(r), "", in.Name, in.Shell, in.Body)
		if err != nil {
			return nil, 0, err
		}
		s, _ := script(id)
		return scriptOf(s, true), http.StatusCreated, nil
	})
	handle("PUT /api/v2/scripts/{id}", areaScriptEditing, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		if _, ok := script(r.PathValue("id")); !ok {
			return nil, http.StatusNotFound, notFound
		}
		in, err := scriptIn(r)
		if err != nil {
			return nil, 0, err
		}
		id, err := p.SaveScript(actor(r), r.PathValue("id"), in.Name, in.Shell, in.Body)
		if err != nil {
			return nil, 0, err
		}
		s, _ := script(id)
		return scriptOf(s, true), 0, nil
	})
	handle("DELETE /api/v2/scripts/{id}", areaScriptEditing, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		id := r.PathValue("id")
		if _, ok := script(id); !ok {
			return nil, http.StatusNotFound, notFound
		}
		if check := p.checkUsing(id); check != "" {
			return nil, http.StatusConflict, errors.New("the package check " + strconv.Quote(check) + " runs this script: delete that check first")
		}
		p.DeleteScript(actor(r), id)
		return apiDeleted{ID: id, Did: "deleted"}, 0, nil
	})

	// The names that nothing installs.
	holds := func() []model.Hold {
		p.mu.Lock()
		defer p.done()
		return slices.Clone(p.Holds)
	}
	handle("GET /api/v2/held", areaDevices, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		out := []apiHold{}
		for _, h := range holds() {
			out = append(out, apiHoldOf(h))
		}
		return paged(r, out)
	})
	handle("POST /api/v2/held", areaSettings, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		var in apiHoldIn
		if err := read(r, &in, `{"pattern": "postgresql-*", "tag": "database", "why": "the upgrade is planned for March"}`); err != nil {
			return nil, 0, err
		}
		h := model.Hold{Pattern: in.Pattern, Tag: in.Tag, Device: in.Device, Why: in.Why, LimitName: in.LimitName, LimitDevice: in.LimitDevice}
		var err error
		if h.Review, err = reviewDay(in.Review); err != nil {
			return nil, 0, err
		}
		if err := p.SaveHold(actor(r), h); err != nil {
			return nil, 0, err
		}
		// No two holds say the same, so the one just made is the one that
		// says this.
		pattern, tag, limit := strings.TrimSpace(in.Pattern), strings.TrimSpace(in.Tag), strings.TrimSpace(in.LimitName)
		for _, have := range holds() {
			if strings.EqualFold(have.Pattern, pattern) && have.Tag == tag && have.Device == in.Device && strings.EqualFold(have.LimitName, limit) && have.LimitDevice == in.LimitDevice {
				return apiHoldOf(have), http.StatusCreated, nil
			}
		}
		return nil, http.StatusServiceUnavailable, errors.New("the hold was made and could not be read back: look at the list")
	})
	handle("PUT /api/v2/held/{id}", areaSettings, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		is := func(h model.Hold) bool { return h.ID == r.PathValue("id") }
		all := holds()
		at := slices.IndexFunc(all, is)
		if at < 0 {
			return nil, http.StatusNotFound, notFound
		}
		// What is not sent stays as it is.
		in := struct {
			Why    string `json:"why"`
			Review string `json:"review"`
		}{all[at].Why, dayOf(all[at].Review)}
		if err := read(r, &in, `{"why": "waits for version 9", "review": "2027-03-31"}`); err != nil {
			return nil, 0, err
		}
		review, err := reviewDay(in.Review)
		if err == nil {
			err = p.ChangeHold(actor(r), all[at].ID, in.Why, review)
		}
		if err != nil {
			return nil, 0, err
		}
		all = holds()
		if at = slices.IndexFunc(all, is); at < 0 {
			return nil, http.StatusNotFound, notFound
		}
		return apiHoldOf(all[at]), 0, nil
	})
	handle("DELETE /api/v2/held/{id}", areaSettings, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		if !slices.ContainsFunc(holds(), func(h model.Hold) bool { return h.ID == r.PathValue("id") }) {
			return nil, http.StatusNotFound, notFound
		}
		if err := p.DeleteHold(actor(r), r.PathValue("id")); err != nil {
			return nil, 0, err
		}
		return apiDeleted{ID: r.PathValue("id"), Did: "deleted"}, 0, nil
	})

	// The rules about software.
	ruleOf := func(r support.Rule) apiSoftwareRule {
		return apiSoftwareRule{ID: r.ID, Name: r.Name, Kind: r.Kind, Pattern: r.Pattern, Must: r.Must, Version: r.Version, Tag: r.Tag}
	}
	handle("GET /api/v2/software-rules", areaInventory, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		out := []apiSoftwareRule{}
		for _, rule := range p.rules() {
			out = append(out, ruleOf(rule))
		}
		return paged(r, out)
	})
	handle("POST /api/v2/software-rules", areaSettings, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		var in apiSoftwareRuleIn
		if err := read(r, &in, `{"pattern": "telnetd", "must": "`+support.Absent+`"}`); err != nil {
			return nil, 0, err
		}
		rule := support.RuleTidy(support.Rule{Name: in.Name, Kind: in.Kind, Pattern: in.Pattern, Must: in.Must, Version: in.Version, Tag: in.Tag})
		if err := p.SaveRule(actor(r), rule); err != nil {
			return nil, 0, err
		}
		// No two rules say the same either.
		for _, have := range p.rules() {
			if have.Kind == rule.Kind && have.Pattern == rule.Pattern && have.Must == rule.Must && have.Version == rule.Version && have.Tag == rule.Tag {
				return ruleOf(have), http.StatusCreated, nil
			}
		}
		return nil, http.StatusServiceUnavailable, errors.New("the rule was made and could not be read back: look at the list")
	})
	handle("DELETE /api/v2/software-rules/{id}", areaSettings, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		if !slices.ContainsFunc(p.rules(), func(rule support.Rule) bool { return rule.ID == r.PathValue("id") }) {
			return nil, http.StatusNotFound, notFound
		}
		if err := p.DeleteRule(actor(r), r.PathValue("id")); err != nil {
			return nil, 0, err
		}
		return apiDeleted{ID: r.PathValue("id"), Did: "deleted"}, 0, nil
	})

	// The checks tied to a package.
	checks := func() []PackageCheck {
		p.mu.Lock()
		defer p.done()
		return slices.Clone(p.PackageChecks)
	}
	handle("GET /api/v2/package-checks", areaScripts, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		out := []apiCheck{}
		for _, c := range checks() {
			out = append(out, apiCheckOf(c))
		}
		return paged(r, out)
	})
	handle("POST /api/v2/package-checks", areaScripts, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		var in apiCheckIn
		if err := read(r, &in, `{"name": "nginx still answers", "package": "nginx*", "script": "the ID of a saved script"}`); err != nil {
			return nil, 0, err
		}
		before := checks()
		if err := p.SavePackageCheck(actor(r), PackageCheck{Name: in.Name, Package: in.Package, Tag: in.Tag, Device: in.Device, Script: in.Script, Repair: in.Repair}); err != nil {
			return nil, 0, err
		}
		// A check is added at the end, and two may say the same: the new
		// one is the one that was not there before.
		for _, have := range slices.Backward(checks()) {
			if !slices.ContainsFunc(before, func(c PackageCheck) bool { return c.ID == have.ID }) {
				return apiCheckOf(have), http.StatusCreated, nil
			}
		}
		return nil, http.StatusServiceUnavailable, errors.New("the check was made and could not be read back: look at the list")
	})
	handle("DELETE /api/v2/package-checks/{id}", areaScripts, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		if !slices.ContainsFunc(checks(), func(c PackageCheck) bool { return c.ID == r.PathValue("id") }) {
			return nil, http.StatusNotFound, notFound
		}
		if err := p.DeletePackageCheck(actor(r), r.PathValue("id")); err != nil {
			return nil, 0, err
		}
		return apiDeleted{ID: r.PathValue("id"), Did: "deleted"}, 0, nil
	})
	handle("POST /api/v2/package-checks/{id}/run", areaScripts, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		id := r.PathValue("id")
		if !slices.ContainsFunc(checks(), func(c PackageCheck) bool { return c.ID == id }) {
			return nil, http.StatusNotFound, notFound
		}
		p.mu.Lock()
		p.note(actor(r), "Had a package check run again")
		p.done()
		if err := p.runPackageCheck(id); err != nil {
			return nil, 0, err
		}
		return apiRan{Check: id, Did: "sent to its devices"}, 0, nil
	})

	// Where a program comes from that no package manager knows.
	programs := func() []ReleaseProgram {
		p.mu.Lock()
		defer p.done()
		return slices.Clone(p.Programs)
	}
	programIn := func(r *http.Request) (ReleaseProgram, error) {
		var in apiProgramIn
		err := read(r, &in, `{"name": "gh", "path": "/usr/local/bin/gh", "repo": "cli/cli", "file": "gh_{version}_linux_amd64.tar.gz"}`)
		return ReleaseProgram{VendorProgram: in.VendorProgram, Tag: in.Tag, Device: in.Device}, err
	}
	saved := func(name, tag, device string) (any, bool) {
		for _, have := range programs() {
			if strings.EqualFold(have.Name, name) && have.Tag == tag && have.Device == device {
				return apiProgramOf(have), true
			}
		}
		return nil, false
	}
	handle("GET /api/v2/vendor-releases", areaScripts, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		out := []apiProgram{}
		for _, one := range programs() {
			out = append(out, apiProgramOf(one))
		}
		return paged(r, out)
	})
	handle("POST /api/v2/vendor-releases", areaScripts, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		in, err := programIn(r)
		if err != nil {
			return nil, 0, err
		}
		in.ID = "" // a new one: the portal names it
		if err := p.SaveProgram(actor(r), in); err != nil {
			return nil, 0, err
		}
		// No two are called the same for the same devices.
		if out, ok := saved(in.Name, in.Tag, in.Device); ok {
			return out, http.StatusCreated, nil
		}
		return nil, http.StatusServiceUnavailable, errors.New("the definition was saved and could not be read back: look at the list")
	})
	handle("PUT /api/v2/vendor-releases/{id}", areaScripts, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		if !slices.ContainsFunc(programs(), func(one ReleaseProgram) bool { return one.ID == r.PathValue("id") }) {
			return nil, http.StatusNotFound, notFound
		}
		in, err := programIn(r)
		if err != nil {
			return nil, 0, err
		}
		in.ID = r.PathValue("id")
		if err := p.SaveProgram(actor(r), in); err != nil {
			return nil, 0, err
		}
		for _, have := range programs() {
			if have.ID == in.ID {
				return apiProgramOf(have), 0, nil
			}
		}
		return nil, http.StatusNotFound, notFound
	})
	handle("DELETE /api/v2/vendor-releases/{id}", areaScripts, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		if err := p.DeleteProgram(actor(r), r.PathValue("id")); err != nil {
			return nil, http.StatusNotFound, notFound
		}
		return apiDeleted{ID: r.PathValue("id"), Did: "deleted"}, 0, nil
	})
}
