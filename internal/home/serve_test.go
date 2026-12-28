// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package home

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const at = "http://" + Name + ":8495"

// opened is the page of a pretended computer that has been scanned.
func opened(t *testing.T) (*Page, *Home, *pretend, *time.Time) {
	t.Helper()
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	m := computer()
	h, err := Open(filepath.Join(t.TempDir(), "home.json"), m, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	h.Look(context.Background())
	return NewPage(context.Background(), h, []byte(strings.Repeat("k", 32)), 8495), h, m, &now
}

func ask(p *Page, method, url, body string, with ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, url, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json") // as the page sends it
	}
	for i := 0; i < len(with); i += 2 {
		r.Header.Set(with[i], with[i+1])
	}
	w := httptest.NewRecorder()
	p.Handler().ServeHTTP(w, r)
	return w
}

// letIn goes the way "patchbreech home open" goes and returns the cookie.
func letIn(t *testing.T, p *Page) string {
	t.Helper()
	w := ask(p, "POST", at+"/api/code", "", "Authorization", "Bearer "+hex.EncodeToString(p.key))
	var got struct{ Code string }
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.Code == "" {
		t.Fatalf("no code: %d %s", w.Code, w.Body)
	}
	w = ask(p, "GET", at+"/in?code="+got.Code, "")
	c := w.Header().Get("Set-Cookie")
	if w.Code != http.StatusSeeOther || !strings.Contains(c, "HttpOnly") || !strings.Contains(c, "SameSite=Strict") {
		t.Fatalf("not let in: %d %q", w.Code, c)
	}
	if again := ask(p, "GET", at+"/in?code="+got.Code, "").Header().Get("Set-Cookie"); again != "" {
		t.Error("a code let two browsers in")
	}
	c, _, _ = strings.Cut(c, ";")
	return c
}

func TestOnlyABrowserThatWasLetInChangesSomething(t *testing.T) {
	p, h, _, now := opened(t)
	c := letIn(t, p)
	const manual = `{"key":"winget|Notepad++","way":"manual"}`
	for what, with := range map[string][]string{
		"nobody was let in":       {"Origin", at},
		"another page asks":       {"Origin", "http://example.com", "Cookie", c},
		"no page is named":        {"Cookie", c},
		"the cookie is a guess":   {"Origin", at, "Cookie", cookie + "=99999999999." + strings.Repeat("0", 64)},
		"the cookie was extended": {"Origin", at, "Cookie", cookie + "=99999999999." + c[strings.Index(c, ".")+1:]},
	} {
		if w := ask(p, "POST", at+"/api/policy", manual, with...); w.Code != http.StatusForbidden {
			t.Errorf("%s: %d", what, w.Code)
		}
	}
	if w := ask(p, "POST", at+"/api/code", "", "Authorization", "Bearer 00"); w.Code != http.StatusForbidden {
		t.Errorf("a wrong key got a code: %d", w.Code)
	}
	if h.policy("winget", "Notepad++") != Automatic {
		t.Error("a refused request changed something")
	}
	if w := ask(p, "POST", at+"/api/policy", manual, "Origin", at, "Cookie", c); w.Code != http.StatusOK || h.policy("winget", "Notepad++") != Manual {
		t.Errorf("the page itself was refused: %d %s", w.Code, w.Body)
	}
	*now = now.Add(stays + time.Hour)
	if w := ask(p, "POST", at+"/api/policy", manual, "Origin", at, "Cookie", c); w.Code != http.StatusForbidden {
		t.Errorf("a cookie that ran out still counts: %d", w.Code)
	}
}

// A name that was made to lead to this computer must not open its page.
func TestThePageAnswersToItsOwnNamesOnly(t *testing.T) {
	p, _, _, _ := opened(t)
	for host, want := range map[string]int{Name + ":8495": 200, "127.0.0.1:8495": 200, "example.com:8495": 421, Name: 421, "localhost:8495": 421} {
		if w := ask(p, "GET", "http://"+host+"/api/state", ""); w.Code != want {
			t.Errorf("%s: %d, want %d", host, w.Code, want)
		}
	}
}

func TestAnybodyHereMayLook(t *testing.T) {
	p, _, _, _ := opened(t)
	var s State
	if err := json.Unmarshal(ask(p, "GET", at+"/api/state", "").Body.Bytes(), &s); err != nil {
		t.Fatal(err)
	}
	if s.May || s.Host != "pretend" || len(s.Updates) == 0 || s.Next.IsZero() {
		t.Errorf("not what there is: %+v", s)
	}
	if err := json.Unmarshal(ask(p, "GET", at+"/api/state", "", "Cookie", letIn(t, p)).Body.Bytes(), &s); err != nil || !s.May {
		t.Error("the browser that was let in is not told so")
	}
}

func TestInstallingFromThePage(t *testing.T) {
	p, h, m, _ := opened(t)
	c := letIn(t, p)
	hold, begun := make(chan bool), make(chan bool, 1)
	m.during = func([]string) { begun <- true; <-hold }
	post := func(path, body string) *httptest.ResponseRecorder {
		return ask(p, "POST", at+"/api/"+path, body, "Origin", at, "Cookie", c)
	}
	if w := post("install", `{"keys":["winget|7-Zip"]}`); w.Code != http.StatusOK {
		t.Fatalf("refused: %s", w.Body)
	}
	<-begun
	if s := h.State(); s.Work == nil || s.Work.Done || s.Work.State["winget|7-Zip"] != "installing" {
		t.Errorf("the page is not told what is going on: %+v", s.Work)
	}
	if w := post("install", `{"keys":["winget|Notepad++"]}`); w.Code != http.StatusConflict {
		t.Errorf("a second one began: %d", w.Code)
	}
	if w := post("restart", `{}`); w.Code != http.StatusConflict {
		t.Errorf("a restart in the middle of it: %d", w.Code)
	}
	close(hold)
	for range 200 {
		if s := h.State(); s.Work.Done {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	lines, all := h.History(0, 10)
	if all != 1 || lines[0].Name != "7-Zip" || lines[0].Status != "installed" || lines[0].Why != "asked" || lines[0].Title != "7-Zip" {
		t.Errorf("history: %+v", lines)
	}
	if w := post("install", `{"keys":["winget|7-Zip"]}`); w.Code != http.StatusConflict {
		t.Errorf("what is installed was installed again: %d", w.Code)
	}
}
