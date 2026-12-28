// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// What a view keeps of an address: what the page was asked, in one order,
// and never where a list was turned to or what was ticked.
func TestWhatAViewKeepsOfAnAddress(t *testing.T) {
	for _, c := range []struct{ page, asked, want string }{
		{"/", "tag=site%3Aberlin&q=web", "q=web&tag=site%3Aberlin"},
		{"/", "q=web&from=500&tick=all", "q=web"},
		{"/", "q=&tag=", ""},
		{"/", "from=300", ""},
		{"/", "q=web&rated=critical", "q=web"},
		{"/activity", "who=vera&q=rack&before=12345&since=2026-10-01", "q=rack&since=2026-10-01&who=vera"},
		{"/vulnerabilities", "rated=critical&device=abc", "device=abc&rated=critical"},
		{"/containers", "show=everything&system=alpine", "system=alpine"},
		{"/containers", "show=unread", "show=unread"},
		{"/patches", "impact=nonsense&q=ssl", "q=ssl"},
		{"/patches", "impact=routine", "impact=routine"},
		{"/account", "q=web", ""},
	} {
		q, _ := url.ParseQuery(c.asked)
		if got := viewQuery(c.page, q); got != c.want {
			t.Errorf("of %s?%s a view keeps %q, and should keep %q", c.page, c.asked, got, c.want)
		}
	}
}

// A person saves a narrowed page under a name, finds it on that page and
// on their account page, shares it, and removes it. A view is its owner's
// until it is shared, and then it is offered to whoever can open the page.
func TestSavedViews(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	for i := 0; i < 3; i++ {
		tok, _ := s.p.NewEnrollToken()
		if _, _, err := s.p.Enroll(tok, fmt.Sprintf("rack-%02d", i)); err != nil {
			t.Fatal(err)
		}
	}
	vera := s.account("vera", "viewer")
	omar := s.account("omar", "operator")
	form := `<form class="save-view" method="post" action="/account/views">`

	if _, page := vera.get("/"); strings.Contains(page, form) || strings.Contains(page, "Saved views") {
		t.Error("a page that shows everything offers to save a view of it")
	}
	_, page := vera.get("/?q=rack&from=0")
	if !strings.Contains(page, form) || !strings.Contains(page, `name="page" value="/"`) || !strings.Contains(page, `name="query" value="q=rack"`) {
		t.Error("a narrowed Devices page does not offer to save what it shows")
	}
	if _, page := vera.get("/account"); strings.Contains(page, form) {
		t.Error("a page that is no list offers to save a view")
	}

	// Saved, it is on that page, marked as what the page shows, and on no other.
	if status, body := vera.post("/account/views", url.Values{"name": {"  The   racks "}, "page": {"/"}, "query": {"q=rack&from=500"}}); status != 303 {
		t.Fatalf("saving a view: %d %s", status, body)
	}
	chip := `<a class="chip on" href="/?q=rack">The racks</a>`
	if _, page := vera.get("/?q=rack"); !strings.Contains(page, chip) {
		t.Error("the page a view was saved from does not offer it, under its name with the spaces put right, marked as what the page shows")
	}
	if _, page := vera.get("/"); !strings.Contains(page, `<a class="chip" href="/?q=rack">The racks</a>`) {
		t.Error("the page not narrowed does not offer the view, unmarked")
	}
	if _, page := vera.get("/patches"); strings.Contains(page, "The racks") {
		t.Error("a view of the Devices page is offered on the Patches page")
	}
	if _, page := omar.get("/?q=rack"); strings.Contains(page, "The racks") {
		t.Error("a view that is not shared is offered to another account")
	}
	// The same name on the same page replaces; another page is another view.
	vera.post("/account/views", url.Values{"name": {"The racks"}, "page": {"/"}, "query": {"q=rack-0"}})
	vera.post("/account/views", url.Values{"name": {"The racks"}, "page": {"/patches"}, "query": {"q=openssl"}})
	if views := s.p.viewsOf("vera"); len(views) != 2 || views[0].Query != "q=rack-0" || views[1].Page != "/patches" {
		t.Errorf("after saving the same name again and on another page, the views are %+v", views)
	}
	_, account := vera.get("/account")
	if !strings.Contains(account, `Saved views <span class="count">2</span>`) || !strings.Contains(account, `<a href="/?q=rack-0">The racks</a>`) || !strings.Contains(account, ">only you<") {
		t.Error("the account page does not list the two views, each with where it leads and who sees it")
	}

	// Shared, it is offered to another account, with whose it is.
	if status, _ := vera.post("/account/views/change", url.Values{"page": {"/"}, "name": {"The racks"}, "do": {"share"}}); status != 303 {
		t.Fatalf("sharing a view: %d", status)
	}
	if _, page := omar.get("/"); !strings.Contains(page, `<a class="chip" href="/?q=rack-0" title="Shared by vera">The racks <span class="meta">vera</span></a>`) {
		t.Error("a shared view is not offered to another account with whose it is")
	}
	if _, page := omar.get("/patches"); strings.Contains(page, "The racks") {
		t.Error("the view of the same name that was not shared is offered to another account")
	}
	if _, record := s.account("the-admin", "admin").get("/activity?q=view"); !strings.Contains(record, `Shared the view &#34;The racks&#34; of the Devices page with everybody`) {
		t.Error("sharing a view is not in the activity record")
	}
	// Nobody changes another's view.
	if status, _ := omar.post("/account/views/change", url.Values{"page": {"/"}, "name": {"The racks"}, "do": {"remove"}}); status != 400 || len(s.p.viewsOf("vera")) != 2 {
		t.Errorf("another account removed a view that is not its own: %d", status)
	}
	if status, _ := vera.post("/account/views/change", url.Values{"page": {"/"}, "name": {"The racks"}, "do": {"unshare"}}); status != 303 {
		t.Fatalf("ending the sharing of a view: %d", status)
	}
	if _, page := omar.get("/"); strings.Contains(page, "The racks") {
		t.Error("a view no longer shared is still offered to another account")
	}
	if status, _ := vera.post("/account/views/change", url.Values{"page": {"/"}, "name": {"The racks"}, "do": {"remove"}}); status != 303 || len(s.p.viewsOf("vera")) != 1 {
		t.Errorf("removing a view: %d, and %d are left", status, len(s.p.viewsOf("vera")))
	}

	// What is refused, and that it saves nothing.
	for what, f := range map[string]url.Values{
		"no name":                       {"name": {"  "}, "page": {"/"}, "query": {"q=rack"}},
		"a name too long":               {"name": {strings.Repeat("n", 61)}, "page": {"/"}, "query": {"q=rack"}},
		"a page that is no list":        {"name": {"x"}, "page": {"/account"}, "query": {"q=rack"}},
		"an address somewhere else":     {"name": {"x"}, "page": {"https://example.com/"}, "query": {"q=rack"}},
		"a page that shows everything":  {"name": {"x"}, "page": {"/"}, "query": {"from=500"}},
		"what the page does not take":   {"name": {"x"}, "page": {"/"}, "query": {"rated=critical"}},
		"something that is not a query": {"name": {"x"}, "page": {"/"}, "query": {"%zz"}},
	} {
		if status, _ := vera.post("/account/views", f); status != 400 {
			t.Errorf("%s was answered %d and should be refused with 400", what, status)
		}
	}
	if len(s.p.viewsOf("vera")) != 1 {
		t.Errorf("a refused view was saved: %+v", s.p.viewsOf("vera"))
	}
	// The administrator token is no account and keeps none.
	token := s.signIn(url.Values{"with": {"token"}, "token": {s.adminToken}})
	if _, page := token.get("/?q=rack"); strings.Contains(page, form) {
		t.Error("the administrator token is offered to save a view")
	}
	if status, _ := token.post("/account/views", url.Values{"name": {"x"}, "page": {"/"}, "query": {"q=rack"}}); status != 400 {
		t.Errorf("the administrator token saved a view: %d", status)
	}
	if _, page := token.get("/account"); strings.Contains(page, `id="views"`) {
		t.Error("the administrator token's account page has a box of saved views")
	}
	// An account keeps so many and no more.
	for i := 0; i < viewsMost; i++ {
		vera.post("/account/views", url.Values{"name": {fmt.Sprintf("view %d", i)}, "page": {"/tags"}, "query": {"q=a"}})
	}
	if n := len(s.p.viewsOf("vera")); n != viewsMost {
		t.Errorf("an account keeps %d views, and the most is %d", n, viewsMost)
	}
}
