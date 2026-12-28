// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// The requests of the API that change the fleet itself, where the others
// start work on it: tags and the devices that carry them, the tokens that
// let machines join, a device whose access ends, and a run that is called
// off. Each does what a page does, through the function the page calls, so
// the activity record reads the same whoever asked.
//
// A tag decides which policies reach a device and which devices a key for
// tagged devices is for, and a token lets any machine join. So a key that is
// for some devices only makes neither and moves no tag: it could reach
// beyond its devices that way.

// apiTagIn is a tag as a program makes one. Without by_rule it is put on
// devices by hand; with it, the tag is on every device the rule fits.
type apiTagIn struct {
	Name       string `json:"name"`
	ByRule     bool   `json:"by_rule"`
	OS         string `json:"os"`
	Arch       string `json:"arch"`
	DeviceName string `json:"device_name"`
	Kind       string `json:"kind"`
	Security   bool   `json:"security"`
	Pending    bool   `json:"pending"`
	Restart    bool   `json:"restart"`
	Clean      bool   `json:"clean"`
	Impact     string `json:"impact"`
}

// apiTag is a tag as the API answers it.
type apiTag struct {
	Name    string   `json:"name"`
	Group   string   `json:"group,omitempty"`
	Dynamic bool     `json:"dynamic"`
	Rule    string   `json:"rule,omitempty"`
	Devices []string `json:"devices"`
	apiTagPlan
}

// apiTagPlan is how important a tag's devices are and how many days their
// security fixes may wait, by urgency; what is not there is the portal's own.
type apiTagPlan struct {
	Importance    string `json:"importance,omitempty"`
	DaysExploited int    `json:"days_exploited,omitempty"`
	DaysCritical  int    `json:"days_critical,omitempty"`
	DaysHigh      int    `json:"days_high,omitempty"`
	DaysMedium    int    `json:"days_medium,omitempty"`
	DaysLow       int    `json:"days_low,omitempty"`
}

func apiPlanOf(t Tag) apiTagPlan {
	d := t.Deadlines
	return apiTagPlan{t.Importance, d.Exploited, d.Critical, d.High, d.Medium, d.Low}
}

// apiDeviceTags is what a device carries after its tags were set: all of
// them, and the ones put on by hand.
type apiDeviceTags struct {
	Device string   `json:"device"`
	Tags   []string `json:"tags"`
	Manual []string `json:"manual"`
}

// apiTagged is how many devices a tag was put on or taken off.
type apiTagged struct {
	Tag     string `json:"tag"`
	On      bool   `json:"on"`
	Changed int    `json:"changed"`
}

// apiToken is a token for adding devices that is in force. Token is the
// token itself, in the answer that made it and never again.
type apiToken struct {
	ID      string    `json:"id"`
	Label   string    `json:"label,omitempty"`
	By      string    `json:"by,omitempty"`
	Uses    int       `json:"uses"`
	Used    int       `json:"used"`
	Expires time.Time `json:"expires"`
	Tags    []string  `json:"tags"`
	Token   string    `json:"token,omitempty"`
}

func apiTokenOf(t tokenRow) apiToken {
	out := apiToken{ID: t.ID, Label: t.Label, By: t.By, Uses: t.Uses, Used: t.Used, Expires: t.Expires, Tags: t.Tags}
	if out.Tags == nil {
		out.Tags = []string{}
	}
	return out
}

// apiGone names what a request removed or ended.
type apiGone struct {
	Tag    string `json:"tag,omitempty"`
	Token  string `json:"token,omitempty"`
	Device string `json:"device,omitempty"`
	Did    string `json:"did"`
}

// apiCanceled is a run that was called off, and the job it was of.
type apiCanceled struct {
	Run string `json:"run"`
	Job string `json:"job"`
	Did string `json:"did"`
}

// fleetWide refuses a key that is for some devices only what concerns every
// device.
func (v apiView) fleetWide(what string) *refusal {
	if s := v.g.Key.Scope; s.limited() {
		return &refusal{why: "this key is for " + s.only() + " only, and " + what}
	}
	return nil
}

// apiFleet registers those requests.
func (p *Portal) apiFleet(handle func(pattern, area, level string, h func(r *http.Request, v apiView) (any, int, error))) {
	notFound := errNoSuchThing
	// A tag by its name, of those the key may know of: every one of them
	// here, since a key for some devices only has been refused by then.
	tag := func(v apiView, name string) (Tag, bool) {
		tags := v.tags()
		at := slices.IndexFunc(tags, func(t Tag) bool { return t.Name == name })
		if at < 0 {
			return Tag{}, false
		}
		return tags[at], true
	}

	handle("POST /api/v2/tags", areaTags, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := v.fleetWide("a tag is for every device"); no != nil {
			return nil, 0, no
		}
		var in apiTagIn
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			return nil, 0, errors.New("send a JSON object, such as {\"name\": \"site:berlin\"}")
		}
		t := Tag{Name: in.Name, Dynamic: in.ByRule, Rule: Rule{OS: in.OS, Arch: in.Arch, Name: in.DeviceName, Provider: in.Kind,
			Security: in.Security, Pending: in.Pending, Reboot: in.Restart, Clean: in.Clean, Impact: in.Impact}}
		switch {
		case !in.ByRule && t.Rule != (Rule{}):
			return nil, 0, errors.New("a rule was given without \"by_rule\": true, and a tag without it is put on devices by hand")
		case in.ByRule && t.Rule == (Rule{}):
			return nil, 0, errors.New("a tag by a rule needs what the rule asks, such as \"os\": \"linux\" or \"security\": true")
		case in.Impact != "" && !slices.Contains(model.ImpactClasses, in.Impact):
			return nil, 0, fmt.Errorf("\"impact\" is one of %v", model.ImpactClasses)
		}
		if err := p.SaveTag(actor(r), t); err != nil {
			return nil, 0, err
		}
		made, _ := tag(v, strings.ToLower(strings.TrimSpace(in.Name)))
		out := apiTag{Name: made.Name, Group: tagGroup(made.Name), Dynamic: made.Dynamic, Devices: []string{}}
		if made.Dynamic {
			out.Rule = made.Rule.describe()
		}
		return out, http.StatusCreated, nil
	})
	handle("PUT /api/v2/tags/{name}", areaTags, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := v.fleetWide("a tag is for every device"); no != nil {
			return nil, 0, no
		}
		t, ok := tag(v, r.PathValue("name"))
		if !ok {
			return nil, http.StatusNotFound, notFound
		}
		// What is not sent stays as it is.
		plan := apiPlanOf(t)
		if err := json.NewDecoder(r.Body).Decode(&plan); err != nil {
			return nil, 0, errors.New("send how important its devices are, or days, such as {\"importance\": \"high\", \"days_critical\": 7}")
		}
		days := Deadlines{plan.DaysExploited, plan.DaysCritical, plan.DaysHigh, plan.DaysMedium, plan.DaysLow}
		if err := p.PlanTag(actor(r), t.Name, plan.Importance, days); err != nil {
			return nil, 0, err
		}
		t, _ = tag(v, t.Name)
		out := apiTag{Name: t.Name, Group: tagGroup(t.Name), Dynamic: t.Dynamic, Devices: []string{}, apiTagPlan: apiPlanOf(t)}
		if t.Dynamic {
			out.Rule = t.Rule.describe()
		}
		for _, d := range v.devices() {
			if !d.Revoked && slices.Contains(d.Tags, t.Name) {
				out.Devices = append(out.Devices, d.Name)
			}
		}
		return out, 0, nil
	})
	handle("DELETE /api/v2/tags/{name}", areaTags, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := v.fleetWide("a tag is for every device"); no != nil {
			return nil, 0, no
		}
		name := r.PathValue("name")
		if _, ok := tag(v, name); !ok {
			return nil, http.StatusNotFound, notFound
		}
		if err := p.DeleteTag(actor(r), name); err != nil {
			return nil, http.StatusConflict, err
		}
		return apiGone{Tag: name, Did: "deleted"}, 0, nil
	})
	handle("PUT /api/v2/devices/{id}/tags", areaTags, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := v.fleetWide("a tag can put a device under a policy for others"); no != nil {
			return nil, 0, no
		}
		d, ok := v.device(r.PathValue("id"))
		if !ok || d.Revoked {
			return nil, http.StatusNotFound, notFound
		}
		var in struct {
			Tags []string `json:"tags"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Tags == nil {
			return nil, 0, errors.New("send the tags the device is to carry, such as {\"tags\": [\"site:berlin\"]}; an empty list takes all off")
		}
		for _, name := range in.Tags {
			switch t, ok := tag(v, name); {
			case !ok:
				return nil, 0, errors.New("there is no tag called " + strconv.Quote(text.Clip(name, 40)))
			case t.Dynamic:
				return nil, 0, errors.New("the tag " + strconv.Quote(name) + " is put on by its rule, not by hand")
			}
		}
		if err := p.SetDeviceTags(actor(r), d.ID, in.Tags); err != nil {
			return nil, 0, err
		}
		d, _ = v.device(d.ID)
		out := apiDeviceTags{Device: d.ID, Tags: append([]string{}, d.Tags...), Manual: append([]string{}, d.ManualTags...)}
		return out, 0, nil
	})
	handle("POST /api/v2/tags/{name}/devices", areaTags, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := v.fleetWide("a tag can put a device under a policy for others"); no != nil {
			return nil, 0, no
		}
		name := r.PathValue("name")
		if _, ok := tag(v, name); !ok {
			return nil, http.StatusNotFound, notFound
		}
		var in struct {
			Devices []string `json:"devices"`
			On      *bool    `json:"on"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || len(in.Devices) == 0 || in.On == nil {
			return nil, 0, errors.New("send the devices by their IDs and whether the tag goes on, such as {\"devices\": [\"...\"], \"on\": true}")
		}
		if len(in.Devices) > bulkMost {
			return nil, 0, fmt.Errorf("that is %d devices, and one request names %d at most", len(in.Devices), bulkMost)
		}
		known := v.names()
		for _, id := range in.Devices {
			if known[id] == "" {
				return nil, 0, errors.New("there is no device with the ID " + strconv.Quote(text.Clip(id, 40)))
			}
		}
		changed, err := p.TagDevices(actor(r), in.Devices, name, *in.On)
		if err != nil {
			return nil, 0, err
		}
		return apiTagged{Tag: name, On: *in.On, Changed: changed}, 0, nil
	})

	handle("POST /api/v2/devices/{id}/end", areaEnrollment, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		d, ok := v.device(r.PathValue("id"))
		if !ok {
			return nil, http.StatusNotFound, notFound
		}
		if err := p.Revoke(actor(r), d.ID); err != nil {
			return nil, http.StatusNotFound, notFound
		}
		return apiGone{Device: d.ID, Did: "ended"}, 0, nil
	})
	handle("GET /api/v2/enrollment-tokens", areaEnrollment, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := v.fleetWide("a token adds devices to the whole fleet"); no != nil {
			return nil, 0, no
		}
		out := []apiToken{}
		for _, t := range p.EnrollTokens() {
			out = append(out, apiTokenOf(t))
		}
		return paged(r, out)
	})
	handle("POST /api/v2/enrollment-tokens", areaEnrollment, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := v.fleetWide("a token adds devices to the whole fleet"); no != nil {
			return nil, 0, no
		}
		in := struct {
			Label string   `json:"label"`
			Uses  int      `json:"uses"`
			Hours int      `json:"hours"`
			Tags  []string `json:"tags"`
		}{Uses: 1, Hours: p.cfg().EnrollHours}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			return nil, 0, errors.New("send a JSON object, such as {\"label\": \"the Berlin site\", \"uses\": 40, \"hours\": 72, \"tags\": [\"site:berlin\"]}; {} is a token for one device")
		}
		token, err := p.NewEnrollTokenFor(actor(r), in.Label, in.Uses, in.Hours, in.Tags)
		if err != nil {
			return nil, 0, err
		}
		// The row of the token just made: the one whose ID is the start of
		// this token's hash.
		id := enrollToken{Hash: hostos.HashOf(token)}.ID()
		for _, t := range p.EnrollTokens() {
			if t.ID == id {
				out := apiTokenOf(t)
				out.Token = token
				return out, http.StatusCreated, nil
			}
		}
		return nil, http.StatusServiceUnavailable, errors.New("the token was made and could not be read back: look at the list of tokens")
	})
	handle("DELETE /api/v2/enrollment-tokens/{id}", areaEnrollment, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := v.fleetWide("a token adds devices to the whole fleet"); no != nil {
			return nil, 0, no
		}
		if err := p.WithdrawEnrollToken(actor(r), r.PathValue("id")); err != nil {
			return nil, http.StatusNotFound, notFound
		}
		return apiGone{Token: r.PathValue("id"), Did: "withdrawn"}, 0, nil
	})

	handle("POST /api/v2/runs/{id}/cancel", areaJobs, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		// A run is one of a job the key may see, or it is not there.
		id := r.PathValue("id")
		_, tasks := v.jobs()
		at := slices.IndexFunc(tasks, func(t model.Task) bool { return t.ID == id })
		if at < 0 {
			return nil, http.StatusNotFound, notFound
		}
		job, err := p.CancelTask(actor(r), id)
		switch {
		case errors.Is(err, errDenied):
			return nil, http.StatusNotFound, notFound
		case err != nil:
			return nil, http.StatusConflict, err
		}
		return apiCanceled{Run: id, Job: job, Did: "canceled"}, 0, nil
	})
}
