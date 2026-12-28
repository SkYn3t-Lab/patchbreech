// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"
)

// The Webhooks page, and what the API does with webhooks.

// WebhookList is the webhooks in the order they were made.
func (p *Portal) WebhookList() []Webhook {
	p.mu.Lock()
	defer p.done()
	return slices.Clone(p.Webhooks)
}

// webhookRow is a webhook as the page and the API say how it does.
type webhookRow struct {
	Webhook
	// Lacks says why it cannot be called, and Open that its address is one
	// that anybody on the way can read.
	Lacks string
	Open  bool
}

// Told is what the webhook is told of, in words.
func (w webhookRow) Told() []string {
	var out []string
	for _, e := range webhookEvents {
		if slices.Contains(w.Events, e.ID) {
			out = append(out, e.Label)
		}
	}
	return out
}

// For is what the webhook's calls are made for, in words.
func (w webhookRow) For() string {
	for _, f := range webhookForms {
		if f.ID == w.Form {
			return f.Name
		}
	}
	return w.Form
}

// Is says whether the webhook is told of something, for the page's boxes.
func (w webhookRow) Is(event string) bool { return slices.Contains(w.Events, event) }

func (p *Portal) webhookRows() []webhookRow {
	var out []webhookRow
	for _, w := range p.WebhookList() {
		row := webhookRow{Webhook: w}
		row.Lacks, row.Open = p.webhookLacks(w)
		out = append(out, row)
	}
	return out
}

func (p *Portal) webWebhooks(mux *http.ServeMux) {
	show := func(w http.ResponseWriter, r *http.Request, s *session, typed Webhook, problem string, status int) {
		p.mu.Lock()
		folder := p.hooks.folder != ""
		p.mu.Unlock()
		if typed.Form == "" {
			typed.Form = formJSON
		}
		if status != http.StatusOK {
			w.WriteHeader(status)
		}
		render(w, "webhooks.html", struct {
			view
			Rows         []webhookRow
			Typed        webhookRow
			Error, Saved string
			Folder       bool
			Forms        []webhookForm
			Kinds        []webhookEvent
			Most         int
		}{p.view(r, "Webhooks", "webhooks", s), p.webhookRows(), webhookRow{Webhook: typed}, problem,
			map[string]string{"added": "The webhook is added. Send it a test to see that it arrives.", "changed": "The webhook is changed.", "removed": "The webhook is removed.",
				"tested": "The test was taken."}[r.URL.Query().Get("saved")],
			folder, webhookForms, webhookEvents, webhooksMost})
	}
	mux.HandleFunc("GET /settings/webhooks", p.signedIn(areaSettings, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		show(w, r, s, Webhook{}, "", http.StatusOK)
	}))
	mux.HandleFunc("POST /settings/webhooks", p.signedIn(areaSettings, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		typed := Webhook{ID: r.PostFormValue("id"), Name: r.PostFormValue("name"), File: r.PostFormValue("file"), Form: r.PostFormValue("form"),
			Events: r.PostForm["event"], Off: r.PostFormValue("off") != "", Base: p.address(r)}
		saved := "added"
		if typed.ID != "" {
			saved = "changed"
		}
		_, err := p.SaveWebhook(actor(r), typed)
		switch {
		case errors.Is(err, errDenied):
			http.Error(w, "There is no such webhook.", http.StatusNotFound)
		case err != nil && typed.ID != "":
			// What was typed belongs in the webhook's own form, not in the
			// one for a new webhook.
			show(w, r, s, Webhook{}, capital(err.Error())+".", http.StatusBadRequest)
		case err != nil:
			show(w, r, s, typed, capital(err.Error())+".", http.StatusBadRequest)
		default:
			http.Redirect(w, r, "/settings/webhooks?saved="+saved, http.StatusSeeOther)
		}
	}))
	mux.HandleFunc("POST /settings/webhooks/{id}/test", p.signedIn(areaSettings, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		err := p.TestWebhook(context.WithoutCancel(r.Context()), actor(r), r.PathValue("id"))
		switch {
		case errors.Is(err, errDenied):
			http.Error(w, "There is no such webhook.", http.StatusNotFound)
		case err != nil:
			http.Redirect(w, r, "/settings/webhooks", http.StatusSeeOther) // the webhook's row says what came of it
		default:
			http.Redirect(w, r, "/settings/webhooks?saved=tested", http.StatusSeeOther)
		}
	}))
	mux.HandleFunc("POST /settings/webhooks/{id}/delete", p.signedIn(areaSettings, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		if err := p.DeleteWebhook(actor(r), r.PathValue("id")); err != nil {
			http.Error(w, "There is no such webhook.", http.StatusNotFound)
			return
		}
		http.Redirect(w, r, "/settings/webhooks?saved=removed", http.StatusSeeOther)
	}))
}

// apiWebhook is a webhook as the API gives it. file is the NAME of the file
// that holds its address: the address itself is never sent to the portal or
// by it.
type apiWebhook struct {
	ID      string     `json:"id"`
	Name    string     `json:"name"`
	File    string     `json:"file"`
	Form    string     `json:"form"`
	Events  []string   `json:"events"`
	Off     bool       `json:"off"`
	MadeBy  string     `json:"made_by"`
	Made    time.Time  `json:"made"`
	Waiting int        `json:"waiting"`
	Failed  int        `json:"failed_in_a_row"`
	Next    *time.Time `json:"tried_again,omitempty"`
	Last    *time.Time `json:"last_called,omitempty"`
	Said    string     `json:"last_problem,omitempty"`
	Lacks   string     `json:"cannot_be_called,omitempty"`
}

// apiWebhookIn is a webhook to make or to change.
type apiWebhookIn struct {
	Name   string   `json:"name"`
	File   string   `json:"file"`
	Form   string   `json:"form"`
	Events []string `json:"events"`
	Off    bool     `json:"off"`
}

type apiWebhookTest struct {
	ID  string `json:"id"`
	Did string `json:"did"`
}

// apiWebhooks registers those requests.
func (p *Portal) apiWebhooks(handle func(pattern, area, level string, h func(r *http.Request, v apiView) (any, int, error))) {
	whole := func(v apiView) *refusal { return v.fleetWide("this is kept for the whole portal") }
	webhooks := func() []apiWebhook {
		out := []apiWebhook{}
		for _, w := range p.webhookRows() {
			out = append(out, apiWebhook{ID: w.ID, Name: w.Name, File: w.File, Form: w.Form, Events: w.Events, Off: w.Off, MadeBy: w.By, Made: w.Made,
				Waiting: len(w.Waiting), Failed: w.Failed, Next: ptr(w.Next), Last: ptr(w.Last), Said: w.Said, Lacks: w.Lacks})
		}
		return out
	}
	webhook := func(id string) (apiWebhook, bool) {
		all := webhooks()
		at := slices.IndexFunc(all, func(w apiWebhook) bool { return w.ID == id })
		if at < 0 {
			return apiWebhook{}, false
		}
		return all[at], true
	}
	const example = `{"name": "Operations channel", "file": "ops-channel", "form": "chat", "events": ["job.finished", "update.critical"]}`

	handle("GET /api/v2/webhooks", areaSettings, levelRead, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		return webhooks(), 0, nil
	})
	handle("POST /api/v2/webhooks", areaSettings, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		var in apiWebhookIn
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			return nil, 0, errors.New("send a JSON object, such as " + example)
		}
		made, err := p.SaveWebhook(actor(r), Webhook{Name: in.Name, File: in.File, Form: in.Form, Events: in.Events, Off: in.Off, Base: p.address(r)})
		if err != nil {
			return nil, 0, err
		}
		out, _ := webhook(made.ID)
		return out, http.StatusCreated, nil
	})
	handle("PUT /api/v2/webhooks/{id}", areaSettings, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		was, ok := webhook(r.PathValue("id"))
		if !ok {
			return nil, http.StatusNotFound, errNoSuchThing
		}
		// What is not sent stays as it is.
		in := apiWebhookIn{was.Name, was.File, was.Form, was.Events, was.Off}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			return nil, 0, errors.New("send what is to change as a JSON object, such as " + example)
		}
		if _, err := p.SaveWebhook(actor(r), Webhook{ID: was.ID, Name: in.Name, File: in.File, Form: in.Form, Events: in.Events, Off: in.Off}); err != nil {
			return nil, 0, err
		}
		after, _ := webhook(was.ID)
		return after, 0, nil
	})
	handle("POST /api/v2/webhooks/{id}/test", areaSettings, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		id := r.PathValue("id")
		if _, ok := webhook(id); !ok {
			return nil, http.StatusNotFound, errNoSuchThing
		}
		if err := p.TestWebhook(context.WithoutCancel(r.Context()), actor(r), id); err != nil {
			after, _ := webhook(id)
			return nil, http.StatusBadGateway, errors.New("the test did not arrive: " + after.Said)
		}
		return apiWebhookTest{ID: id, Did: "sent a test, which was taken"}, 0, nil
	})
	handle("DELETE /api/v2/webhooks/{id}", areaSettings, levelWrite, func(r *http.Request, v apiView) (any, int, error) {
		if no := whole(v); no != nil {
			return nil, 0, no
		}
		id := r.PathValue("id")
		if _, ok := webhook(id); !ok {
			return nil, http.StatusNotFound, errNoSuchThing
		}
		if err := p.DeleteWebhook(actor(r), id); err != nil {
			return nil, 0, err
		}
		return apiDeleted{ID: id, Did: "deleted, with what waited to be sent to it"}, 0, nil
	})
}
