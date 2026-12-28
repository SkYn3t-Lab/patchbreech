// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// A replaced administrator token: the old one stops working and its
// sessions end, the new one works, and accounts are left alone.
func TestTheAdministratorTokenIsReplaced(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	withOld := s.signIn(url.Values{"with": {"token"}, "token": {s.adminToken}})
	vera := s.account("vera", "viewer")
	if status, _ := withOld.get("/settings"); status != 200 {
		t.Fatalf("the old token's session before the change: %d", status)
	}

	token, ended, ok := s.p.replaceAdminToken("administrator")
	if !ok || len(token) != 64 || token == s.adminToken || ended != 1 {
		t.Fatalf("replacing the token: ok %v, %d characters, %d sessions ended", ok, len(token), ended)
	}
	if status, _ := withOld.get("/settings"); status != http.StatusSeeOther {
		t.Errorf("a session opened with the old token is still open: %d", status)
	}
	if status, _ := vera.get("/"); status != 200 {
		t.Errorf("an account's session ended with the token's: %d", status)
	}
	// The old token signs nobody in, and says so.
	jar, _ := cookiejar.New(nil)
	nobody := &visitor{t: t, base: s.srv.URL, client: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	if status, body := nobody.post("/login", url.Values{"with": {"token"}, "token": {s.adminToken}}); status == http.StatusSeeOther || !strings.Contains(body, "That is not the administrator token.") {
		t.Errorf("signing in with the old token: %d", status)
	}
	withNew := s.signIn(url.Values{"with": {"token"}, "token": {token}})
	if status, _ := withNew.get("/settings"); status != 200 {
		t.Errorf("the new token's session: %d", status)
	}
	// The record says it happened, and holds neither token.
	_, record := withNew.get("/activity?q=replaced+the+administrator+token")
	if found(t, record) != 1 || strings.Contains(record, token) || strings.Contains(record, s.adminToken) {
		t.Errorf("the activity record after the change counts %d such lines", found(t, record))
	}
}
