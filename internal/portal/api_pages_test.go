// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"net/http"
	"strings"
	"testing"
)

// What each form of the pages is in the API: the requests that do the same,
// or, after "not: ", why a program has none. A form added to a page fails
// the test below until it has a line here, so that a page never again does
// what a program cannot.
var pagesInTheAPI = map[string][]string{
	"POST /accounts":                            {"POST /api/v2/accounts"},
	"POST /accounts/sign-out":                   {"POST /api/v2/accounts/sign-out"},
	"POST /accounts/{name}/{change}":            {"POST /api/v2/accounts/{name}/{change}", "PUT /api/v2/accounts/{name}/password", "DELETE /api/v2/accounts/{name}"},
	"POST /roles":                               {"POST /api/v2/roles", "PUT /api/v2/roles/{name}"},
	"POST /roles/{name}/delete":                 {"DELETE /api/v2/roles/{name}"},
	"POST /settings/sign-in":                    {"POST /api/v2/sign-in-providers", "PUT /api/v2/sign-in-providers/{id}"},
	"POST /settings/sign-in/{id}/delete":        {"DELETE /api/v2/sign-in-providers/{id}"},
	"POST /settings/sign-in/{id}/accounts":      {"PUT /api/v2/sign-in-providers/{id}/accounts"},
	"POST /settings/sign-in/{id}/accounts/stop": {"DELETE /api/v2/sign-in-providers/{id}/accounts"},

	"POST /add":                          {"POST /api/v2/enrollment-tokens"},
	"POST /add/tokens/{id}/withdraw":     {"DELETE /api/v2/enrollment-tokens/{id}"},
	"POST /devices/do":                   {"POST /api/v2/jobs", "POST /api/v2/tags/{name}/devices", "POST /api/v2/devices/{id}/check"},
	"POST /devices/{id}/act":             {"POST /api/v2/devices/{id}/check", "POST /api/v2/devices/{id}/install", "POST /api/v2/devices/{id}/restart"},
	"POST /devices/{id}/revoke":          {"POST /api/v2/devices/{id}/end"},
	"POST /devices/{id}/tags":            {"PUT /api/v2/devices/{id}/tags"},
	"POST /tags":                         {"POST /api/v2/tags"},
	"POST /tags/{name}/plan":             {"PUT /api/v2/tags/{name}"},
	"POST /tags/{name}/delete":           {"DELETE /api/v2/tags/{name}"},
	"POST /jobs":                         {"POST /api/v2/jobs"},
	"POST /jobs/{id}/{action}":           {"POST /api/v2/jobs/{id}/{action}"},
	"POST /jobs/{id}/people":             {"PUT /api/v2/jobs/{id}/people"},
	"POST /patches/job":                  {"POST /api/v2/jobs"},
	"POST /software/job":                 {"POST /api/v2/jobs"},
	"POST /tasks/{id}/cancel":            {"POST /api/v2/runs/{id}/cancel"},
	"POST /scripts":                      {"POST /api/v2/scripts", "PUT /api/v2/scripts/{id}"},
	"POST /scripts/{id}/delete":          {"DELETE /api/v2/scripts/{id}"},
	"POST /package-checks":               {"POST /api/v2/package-checks"},
	"POST /package-checks/{id}/delete":   {"DELETE /api/v2/package-checks/{id}"},
	"POST /package-checks/{id}/run":      {"POST /api/v2/package-checks/{id}/run"},
	"POST /vendor-releases":              {"POST /api/v2/vendor-releases", "PUT /api/v2/vendor-releases/{id}"},
	"POST /vendor-releases/{id}/delete":  {"DELETE /api/v2/vendor-releases/{id}"},
	"POST /reports":                      {"POST /api/v2/reports"},
	"POST /reports/goals":                {"POST /api/v2/goals"},
	"POST /settings/sign-in/{id}/groups": {"PUT /api/v2/sign-in-providers/{id}/group-roles"},
	"POST /tags/from-file":               {"POST /api/v2/tags/from-file"},
	"POST /tags/from-file/forget":        {"DELETE /api/v2/expected-devices/{name}"},
	"POST /reports/goals/{id}/delete":    {"DELETE /api/v2/goals/{id}"},
	"POST /reports/{id}/{action}":        {"POST /api/v2/reports/{id}/{action}", "DELETE /api/v2/reports/{id}"},
	"POST /settings":                     {"PUT /api/v2/settings/{key}"},
	"POST /settings/reset":               {"POST /api/v2/settings/reset"},
	"POST /settings/mail-test":           {"POST /api/v2/settings/mail-test"},
	"POST /settings/held":                {"POST /api/v2/held"},
	"POST /settings/held/{id}/change":    {"PUT /api/v2/held/{id}"},
	"POST /settings/held/{id}/delete":    {"DELETE /api/v2/held/{id}"},
	"POST /settings/rules":               {"POST /api/v2/software-rules"},
	"POST /settings/rules/{id}/delete":   {"DELETE /api/v2/software-rules/{id}"},

	// A person's own: done by that person, signed in, in a browser.
	"POST /logout":                        {"not: it ends the session of the browser it is pressed in, and a key has no session"},
	"POST /account":                       {"not: one's own password is changed by the person who knows the present one"},
	"POST /settings/webhooks":             {"POST /api/v2/webhooks", "PUT /api/v2/webhooks/{id}"},
	"POST /settings/webhooks/{id}/test":   {"POST /api/v2/webhooks/{id}/test"},
	"POST /settings/webhooks/{id}/delete": {"DELETE /api/v2/webhooks/{id}"},
	"POST /account/profile":               {"not: one's own name and address"},
	"POST /account/avatar":                {"not: one's own picture, chosen by that person"},
	"POST /account/theme":                 {"not: how the pages look to one person"},
	"POST /account/alerts":                {"not: which notices one person is shown"},
	"POST /account/views":                 {"not: one person's saved views of the pages"},
	"POST /account/views/change":          {"not: one person's saved views of the pages"},
	"POST /account/sessions":              {"not: one's own browser sessions"},
	"POST /account/second-factor/{step}":  {"not: a second factor is set up by the person who holds it"},
	"POST /account/sso/{id}/{step}":       {"not: connecting an account to a sign-in provider is a sign-in there, in a browser"},
	"POST /account/keys":                  {"not: an API key is made by a person, so that a key cannot make keys"},
	"POST /account/keys/{id}/revoke":      {"not: an API key is ended by the person it is of; turning the account off ends them all"},
}

// Everything a page can change, a program can change through the API, or
// the table says in so many words why not.
func TestEveryFormOfThePagesIsInTheAPIOrSaysWhyNot(t *testing.T) {
	p, err := OpenPortal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	served := map[string]bool{}
	for _, e := range p.webAPI(http.NewServeMux()) {
		served[e.Request] = true
	}
	forms := 0
	seen := map[string]bool{}
	for _, r := range pageRoutes(t) {
		if strings.HasPrefix(r.Pattern, "GET ") {
			continue
		}
		forms++
		seen[r.Pattern] = true
		in, ok := pagesInTheAPI[r.Pattern]
		if !ok || len(in) == 0 {
			t.Errorf("%s: the form %q has no line in pagesInTheAPI: give it the API's requests that do the same, or \"not: \" and the reason", r.Where, r.Pattern)
			continue
		}
		for _, request := range in {
			if why, isNot := strings.CutPrefix(request, "not: "); isNot {
				if len(in) != 1 || len(why) < 20 {
					t.Errorf("%q: a form that is not in the API has one line, which says why", r.Pattern)
				}
				continue
			}
			if !served[request] {
				t.Errorf("%q is said to be %s in the API, which the API does not serve", r.Pattern, request)
			}
		}
	}
	for pattern := range pagesInTheAPI {
		if !seen[pattern] {
			t.Errorf("pagesInTheAPI has a line for %q, which no page serves", pattern)
		}
	}
	if forms < 40 {
		t.Errorf("found %d forms: this test no longer reads the portal's source", forms)
	}
}
