// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package portal

import (
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// Saved views. A page narrowed by a search, a tag, a rating or a state is
// an address, and a person who looks at the same narrowed page every day
// should not have to narrow it every day. A view is that address under a
// name: the page and what it was asked, never where a list was turned to.
// It is its owner's, shown on the page it is a view of; its owner may
// share it, and then everybody who can open that page is offered it.

// View is one saved view.
type View struct {
	// Name is what its owner called it.
	Name string `json:"name"`
	// Page is the page it is a view of, one of viewPages, and Query what
	// the page was asked, as an address carries it.
	Page  string `json:"page"`
	Query string `json:"query"`
	// Shared says everybody is offered it, and not its owner alone.
	Shared bool `json:"shared,omitempty"`
}

// viewPages are the pages a view can be of, with what each is called: the
// pages that list things and can be narrowed.
var viewPages = map[string]string{
	"/": "Devices", "/patches": "Patches", "/vulnerabilities": "Vulnerabilities", "/security-settings": "Security settings",
	"/inventory": "Inventory", "/inventory/software": "Software", "/containers": "Containers", "/activity": "Activity", "/tags": "Tags",
	"/dashboard": "Dashboard", "/overview": "Dashboard", "/support": "End of support",
}

// viewMoved is the pages that became part of another. A view kept of one
// stays as it was kept, is offered on the page it became part of, and
// leads there.
var viewMoved = map[string]string{"/overview": "/dashboard"}

// viewPageNow is the page a view is of, as the portal has it today.
func viewPageNow(page string) string {
	if to := viewMoved[page]; to != "" {
		return to
	}
	return page
}

// viewAsks is what each of those pages can be asked, and so all a view of
// it keeps: never where a list was turned to or what was ticked, and
// nothing the page would not understand, which it would also not show.
var viewAsks = map[string][]string{
	"/": {"q", "tag", "of", "sort"}, "/patches": {"impact", "q"}, "/vulnerabilities": {"rated", "device", "q"}, "/security-settings": {"result", "device", "q"},
	"/inventory": {"q"}, "/inventory/software": {"q", "kind", "device"}, "/containers": {"device", "system", "show", "q"},
	"/activity": {"q", "who", "since", "until"}, "/tags": {"group", "q"}, "/dashboard": {"by", "days"}, "/overview": {"by"}, "/support": {"state", "q"},
}

// viewsMost is how many views one account keeps.
const viewsMost = 50

// viewQuery is what a page was asked as a view of it keeps it, in one
// order whatever order it came in. A filter that is one of a few words
// is kept only when it is one of them, as the page itself takes it.
func viewQuery(page string, q url.Values) string {
	kept := url.Values{}
	for _, name := range viewAsks[page] {
		v := strings.TrimSpace(text.Clip(q.Get(name), 200))
		switch {
		case v == "", name == "show" && v != "unread", name == "impact" && !model.Has(model.ImpactClasses, v), name == "state" && supportWords(v) == "", name == "days" && !dashRangeKept(v):
			continue
		}
		kept.Set(name, v)
	}
	return kept.Encode()
}

// address is where a view leads.
func (v View) address() string {
	if v.Query == "" {
		return viewPageNow(v.Page)
	}
	return viewPageNow(v.Page) + "?" + v.Query
}

// SaveView keeps a view for an account under a name. A view of the same
// page with the same name is replaced.
func (p *Portal) SaveView(who, name, page, query string) error {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" || len(name) > 60 {
		return errors.New("a view's name is 1 to 60 characters")
	}
	if viewPages[page] == "" {
		return errors.New("that page cannot be saved as a view")
	}
	asked, err := url.ParseQuery(query)
	if err != nil || len(query) > 1000 {
		return errors.New("that page cannot be saved as a view")
	}
	query = viewQuery(page, asked)
	if query == "" {
		return errors.New("the page shows everything: narrow it first, and then save what it shows")
	}
	p.mu.Lock()
	defer p.done()
	a := p.accounts[who]
	if a == nil {
		return errors.New("only an account keeps views: the administrator token is not one")
	}
	for i := range a.Views {
		if a.Views[i].Page == page && a.Views[i].Name == name {
			a.Views[i].Query = query
			return p.saveAccounts()
		}
	}
	if len(a.Views) >= viewsMost {
		return errors.New("an account keeps " + strconv.Itoa(viewsMost) + " views: remove one first")
	}
	a.Views = append(a.Views[:len(a.Views):len(a.Views)], View{Name: name, Page: page, Query: query})
	return p.saveAccounts()
}

// ChangeView removes one of an account's views, or shares it, or stops
// sharing it. The view is named by its page and its name.
func (p *Portal) ChangeView(who, page, name, what string) error {
	p.mu.Lock()
	defer p.done()
	a := p.accounts[who]
	if a == nil {
		return errDenied
	}
	for i := range a.Views {
		if a.Views[i].Page != page || a.Views[i].Name != name {
			continue
		}
		switch what {
		case "remove":
			kept := make([]View, 0, len(a.Views)-1)
			kept = append(kept, a.Views[:i]...)
			a.Views = append(kept, a.Views[i+1:]...)
		case "share":
			views := append([]View(nil), a.Views...)
			views[i].Shared = true
			a.Views = views
			p.note(who, "Shared the view "+strconv.Quote(name)+" of the "+viewPages[page]+" page with everybody")
		case "unshare":
			views := append([]View(nil), a.Views...)
			views[i].Shared = false
			a.Views = views
			p.note(who, "Stopped sharing the view "+strconv.Quote(name)+" of the "+viewPages[page]+" page")
		default:
			return errDenied
		}
		return p.saveAccounts()
	}
	return errDenied
}

// viewsOf is every view an account keeps, by page and then by name.
func (p *Portal) viewsOf(who string) []View {
	p.mu.Lock()
	defer p.done()
	a := p.accounts[who]
	if a == nil {
		return nil
	}
	out := append([]View(nil), a.Views...)
	sort.Slice(out, func(a, b int) bool {
		if out[a].Page != out[b].Page {
			return viewPages[out[a].Page] < viewPages[out[b].Page]
		}
		return strings.ToLower(out[a].Name) < strings.ToLower(out[b].Name)
	})
	return out
}

// PageName is what the page a view is of is called.
func (v View) PageName() string { return viewPages[v.Page] }

// Address is where a view leads.
func (v View) Address() string { return v.address() }

// webViews serves the saving, sharing and removing of views. They are an
// account's own, like its theme, so anybody signed in may.
func (p *Portal) webViews(mux *http.ServeMux) {
	mux.HandleFunc("POST /account/views", p.signedIn(areaKey, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		r.ParseForm()
		page := r.PostFormValue("page")
		if err := p.SaveView(s.User, r.PostFormValue("name"), page, r.PostFormValue("query")); err != nil {
			http.Error(w, capital(err.Error())+".", http.StatusBadRequest)
			return
		}
		// Back to the page as it was, which now offers the view.
		asked, _ := url.ParseQuery(r.PostFormValue("query"))
		http.Redirect(w, r, View{Page: page, Query: viewQuery(page, asked)}.address(), http.StatusSeeOther)
	}))
	mux.HandleFunc("POST /account/views/change", p.signedIn(areaKey, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		r.ParseForm()
		if err := p.ChangeView(s.User, r.PostFormValue("page"), r.PostFormValue("name"), r.PostFormValue("do")); err != nil {
			http.Error(w, "You keep no such view.", http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/account#views", http.StatusSeeOther)
	}))
}

// capital is a sentence with its first letter a capital.
func capital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// savedView is a view as a page offers it.
type savedView struct {
	Name, Address string
	// By is whose it is when it is another account's, shared; Mine says it
	// is the reader's own; On says the page shows exactly this view.
	By       string
	Mine, On bool
	Shared   bool
}

// viewsFor is the views a reader is offered on a page: their own, then
// the ones others share, each by name. now is what the page is being
// asked, to mark the view it shows.
func (p *Portal) viewsFor(who, page string, now url.Values) []savedView {
	if viewPages[page] == "" {
		return nil
	}
	asked := viewQuery(page, now)
	p.mu.Lock()
	defer p.done()
	var mine, theirs []savedView
	for _, a := range p.accounts {
		for _, v := range a.Views {
			if viewPageNow(v.Page) != page {
				continue
			}
			s := savedView{Name: v.Name, Address: v.address(), Shared: v.Shared, On: v.Query == asked}
			switch {
			case a.Name == who:
				s.Mine = true
				mine = append(mine, s)
			case v.Shared && !a.Disabled:
				s.By = a.Name
				if a.Display != "" {
					s.By = a.Display
				}
				theirs = append(theirs, s)
			}
		}
	}
	by := func(l []savedView) {
		sort.Slice(l, func(a, b int) bool {
			if l[a].Name != l[b].Name {
				return strings.ToLower(l[a].Name) < strings.ToLower(l[b].Name)
			}
			return l[a].By < l[b].By
		})
	}
	by(mine)
	by(theirs)
	return append(mine, theirs...)
}
