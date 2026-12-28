// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// listener is what a webhook's address leads to in a test: it keeps what it
// is sent and answers as it is told.
type listener struct {
	*httptest.Server
	mu    sync.Mutex
	code  int
	heads []http.Header
	said  []string
}

func newListener(t *testing.T) *listener {
	l := &listener{code: 200}
	l.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		l.mu.Lock()
		defer l.mu.Unlock()
		l.heads, l.said = append(l.heads, r.Header.Clone()), append(l.said, string(b))
		if l.code == http.StatusFound {
			w.Header().Set("Location", "/elsewhere")
		}
		w.WriteHeader(l.code)
	}))
	t.Cleanup(l.Close)
	return l
}

func (l *listener) answer(code int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.code = code
}

// got is what came since it was last asked.
func (l *listener) got() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := l.said
	l.said = nil
	return out
}

// testSecret is what calls are signed with here, as a file holds it.
var testSecret = "whsec_" + base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))

// hooked gives a site a folder with the listener's address in the file
// "ops", and one webhook of that form for those events.
func hooked(t *testing.T, s *site, l *listener, form string, events ...string) Webhook {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ops"), []byte(l.URL+"/in\n"+testSecret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.p.mu.Lock()
	s.p.hooks.folder = dir
	s.p.mu.Unlock()
	w, err := s.p.SaveWebhook("ann", Webhook{Name: "ops", File: "ops", Form: form, Events: events, Base: "https://portal.example"})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func (s *site) webhook(id string) Webhook {
	for _, w := range s.p.WebhookList() {
		if w.ID == id {
			return w
		}
	}
	s.t.Fatal("the webhook is gone")
	return Webhook{}
}

func TestAWebhookIsToldWhenAJobEnds(t *testing.T) {
	s, l := newSite(t), newListener(t)
	hooked(t, s, l, formJSON, onFinished)
	token, _ := s.p.NewEnrollToken()
	id, secret, err := s.p.Enroll(token, "web-07")
	if err != nil {
		t.Fatal(err)
	}
	run := func(state string) {
		t.Helper()
		j := &Job{Title: "nightly", Devices: []string{id}, When: "now", Reboot: "always", Enabled: true, Select: model.Selection{Mode: "none"}}
		if err := s.p.SaveJob("ann", j); err != nil {
			t.Fatal(err)
		}
		work, err := s.p.Poll(id, secret, model.Caps{Root: true, Reboot: true})
		if err != nil || len(work) != 1 {
			t.Fatalf("%v, %d pieces of work", err, len(work))
		}
		if s.p.sendWaiting(context.Background(), time.Now()); len(l.got()) != 0 {
			t.Error("told of a job that still runs")
		}
		if err := s.p.Finish(id, secret, work[0].ID, state, nil); err != nil {
			t.Fatal(err)
		}
		s.p.sendWaiting(context.Background(), time.Now())
	}
	run("done")
	got := l.got()
	if len(got) != 1 {
		t.Fatalf("%d calls", len(got))
	}
	var c struct {
		Event, Text, Link string
		At                time.Time
		Data              struct {
			Title, Result string
			Devices       map[string]int
		}
	}
	if err := json.Unmarshal([]byte(got[0]), &c); err != nil {
		t.Fatal(err)
	}
	if c.Event != onFinished || c.Text != `Job "nightly" finished on 1 device: 1 succeeded, 0 failed, 0 never answered.` || !strings.HasPrefix(c.Link, "https://portal.example/jobs/") || c.Data.Result != "done" || c.Data.Devices["done"] != 1 || c.At.IsZero() {
		t.Errorf("the call says %s", got[0])
	}
	// Signed as Standard Webhooks has it, over exactly what came.
	h := l.heads[0]
	key, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(testSecret, "whsec_"))
	if want := signCall(key, h.Get("webhook-id"), h.Get("webhook-timestamp"), []byte(got[0])); h.Get("webhook-signature") != want || h.Get("webhook-id") == "" {
		t.Errorf("signed %q, want %q", h.Get("webhook-signature"), want)
	}
	run("failed")
	if got := l.got(); len(got) != 1 || !strings.Contains(got[0], "finished on 1 device: 0 succeeded, 1 failed, 0 never answered.") || !strings.Contains(got[0], `"result":"not clean"`) {
		t.Errorf("a job that failed: %q", got)
	}
}

// The signed example in the tests of the Standard Webhooks project, so that what this
// program signs is what the libraries for it verify.
func TestASignatureIsTheStandardsOwn(t *testing.T) {
	key, _ := base64.StdEncoding.DecodeString("MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw")
	id, stamp, body := "msg_p5jXN8AQM9LWM0D4loKWxJek", "1614265330", `{"test": 2432232314}`
	want := "v1,g0hM9SsE+OTPJTGt/tmIKtSyZlE3uFJELVlNIOLJ1OE="
	if got := signCall(key, id, stamp, []byte(body)); got != want {
		t.Errorf("signed %q, want %q", got, want)
	}
}

func TestACallThatIsNotTakenWaitsAndIsTriedAgain(t *testing.T) {
	s, l := newSite(t), newListener(t)
	w := hooked(t, s, l, formJSON, onDevice)
	add := func(name string) {
		t.Helper()
		token, _ := s.p.NewEnrollToken()
		if _, _, err := s.p.Enroll(token, name); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	send := func(at time.Time) int { s.p.sendWaiting(context.Background(), at); return len(l.got()) }
	l.answer(503)
	add("web-08")
	add("web-09")
	if n := send(now); n != 1 {
		t.Errorf("%d calls: only the oldest is tried", n)
	}
	if have := s.webhook(w.ID); len(have.Waiting) != 2 || have.Failed != 1 || have.Said != "it answered 503" {
		t.Errorf("after a failure: %+v", have)
	}
	if n := send(now.Add(5 * time.Second)); n != 0 {
		t.Error("tried again before its time")
	}
	send(now.Add(11 * time.Second))
	if have := s.webhook(w.ID); have.Failed != 2 || have.Next.Sub(now) < time.Minute {
		t.Errorf("the second pause is no longer than the first: %+v", have.Next.Sub(now))
	}

	// What waits is among what the portal keeps, and goes out in its order.
	l.answer(204)
	at := now.Add(3 * time.Minute)
	for i, name := range []string{"web-08", "web-09"} {
		s.p.sendWaiting(context.Background(), at)
		if got := l.got(); len(got) != 1 || !strings.Contains(got[0], name) {
			t.Errorf("call %d: %q", i, got)
		}
	}
	if have := s.webhook(w.ID); len(have.Waiting) != 0 || have.Failed != 0 || have.Said != "" {
		t.Errorf("after it was taken: %+v", have)
	}

	// One it will never take is dropped, and the next one goes.
	l.answer(400)
	add("web-10")
	send(at)
	if have := s.webhook(w.ID); len(have.Waiting) != 0 || have.Off {
		t.Errorf("a refused call: %+v", have)
	}
	// An address that sends the portal elsewhere is not followed.
	l.answer(http.StatusFound)
	add("web-11")
	if n := send(at); n != 1 {
		t.Errorf("%d calls: a redirect was followed", n)
	}
	// A day later what still waits is dropped.
	send(at.Add(25 * time.Hour))
	if have := s.webhook(w.ID); len(have.Waiting) != 0 {
		t.Error("a call waits longer than a day")
	}
	// 410 says that nobody listens there any more.
	l.answer(http.StatusGone)
	add("web-12")
	send(at.Add(48 * time.Hour))
	if have := s.webhook(w.ID); !have.Off {
		t.Error("410 leaves the webhook on")
	}
	add("web-13")
	if have := s.webhook(w.ID); len(have.Waiting) != 0 {
		t.Error("a webhook that is off gathers calls")
	}
}

// Whoever names a device or a job must not be able to call a whole channel
// or to put a link of their own into it.
func TestAChatIsGivenWordsAlone(t *testing.T) {
	c := webhookCall{Event: onDevice, Text: "The device \"<!channel> @here [x](https://evil.example)\nweb\" was added.", Link: "https://portal.example/devices/1"}
	chat, err := callBody(formChat, c)
	if err != nil {
		t.Fatal(err)
	}
	var said struct{ Text string }
	if err := json.Unmarshal(chat, &said); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"<!", "@here", "](", "\n"} {
		if strings.Contains(said.Text, bad) {
			t.Errorf("a chat is given %q in %q", bad, said.Text)
		}
	}
	if !strings.HasSuffix(said.Text, " https://portal.example/devices/1") {
		t.Errorf("no link: %q", said.Text)
	}
	teams, err := callBody(formTeams, c)
	if err != nil {
		t.Fatal(err)
	}
	var card struct {
		Type        string
		Attachments []struct {
			ContentType string
			Content     struct {
				Type, Version string
				Body          []struct{ Text string }
				Actions       []struct{ Type, URL string }
			}
		}
	}
	if err := json.Unmarshal(teams, &card); err != nil {
		t.Fatal(err)
	}
	if card.Type != "message" || len(card.Attachments) != 1 || card.Attachments[0].ContentType != "application/vnd.microsoft.card.adaptive" ||
		strings.Contains(card.Attachments[0].Content.Body[0].Text, "](") || card.Attachments[0].Content.Actions[0].URL != c.Link {
		t.Errorf("the card: %s", teams)
	}
}

func TestNewCriticalUpdatesAreOneCall(t *testing.T) {
	s, l := newSite(t), newListener(t)
	hooked(t, s, l, formJSON, onCritical)
	type agent struct{ id, secret, name string }
	var agents []agent
	for _, name := range []string{"db-07", "db-08"} {
		token, _ := s.p.NewEnrollToken()
		id, secret, err := s.p.Enroll(token, name)
		if err != nil {
			t.Fatal(err)
		}
		agents = append(agents, agent{id, secret, name})
	}
	report := func(updates ...model.Update) {
		t.Helper()
		for _, a := range agents {
			if err := s.p.Accept(a.id, a.secret, &model.Report{Hostname: a.name, OS: "linux", Arch: "amd64", Agent: "a", Providers: []string{"apt"}, Updates: append([]model.Update(nil), updates...)}); err != nil {
				t.Fatal(err)
			}
		}
	}
	later := func() []string {
		s.p.saved(func() { s.p.tick(time.Now().Add(2 * freshFor)) })
		s.p.sendWaiting(context.Background(), time.Now())
		return l.got()
	}
	critical := model.Update{Provider: "apt", Name: "openssl", Current: "1", Target: "2", Security: true, Severity: "critical", CVEs: []string{"CVE-2032-0001"}}
	plain := model.Update{Provider: "apt", Name: "vim", Current: "1", Target: "2", Security: true, Severity: "low", CVEs: []string{"CVE-2032-0002"}}
	report(critical, plain)
	got := later()
	if len(got) != 1 || !strings.Contains(got[0], "1 critical security update is newly pending: openssl on 2 devices.") || strings.Contains(got[0], "vim") {
		t.Fatalf("the first report: %q", got)
	}
	report(critical, plain)
	if got := later(); len(got) != 0 {
		t.Errorf("told of it twice: %q", got)
	}
	// Attackers begin to use what the other one fixes.
	s.p.learnExploited(map[string]bool{"CVE-1999-0001": true})
	if got := later(); len(got) != 0 {
		t.Errorf("the first list there is tells of what it holds: %q", got)
	}
	s.p.learnExploited(map[string]bool{"CVE-1999-0001": true, "CVE-2032-0002": true})
	if got := later(); len(got) != 1 || !strings.Contains(got[0], "Attackers are now known to use a vulnerability that a pending update fixes: CVE-2032-0002 on 2 devices.") {
		t.Errorf("a vulnerability that is attacked now: %q", got)
	}
}

func TestAWebhookIsToldOfAPauseAndOfAnApproval(t *testing.T) {
	s, l := newSite(t), newListener(t)
	hooked(t, s, l, formChat, onPaused, onWaiting)
	s.set("approve_from", "2")
	if err := s.p.SaveJob("ann", &Job{Title: "both", Devices: []string{s.device, s.other}, When: "now", Reboot: "always", Enabled: true, Select: model.Selection{Mode: "none"}}); err != nil {
		t.Fatal(err)
	}
	s.p.sendWaiting(context.Background(), time.Now())
	if got := l.got(); len(got) != 1 || !strings.Contains(got[0], "waits for somebody's approval.") {
		t.Errorf("a job that waits: %q", got)
	}
	s.p.saved(func() {
		s.p.mu.Lock()
		defer s.p.done()
		for range 30 {
			s.p.sawFailure("203.0.113.9", "nobody-has-this-name")
		}
	})
	s.p.sendWaiting(context.Background(), time.Now())
	if got := l.got(); len(got) != 1 || !strings.Contains(got[0], "203.0.113.9") || strings.Contains(got[0], "nobody-has") {
		t.Errorf("a pause: %q", got)
	}
}

func TestAWebhookSaysWhatIsWrongWithIt(t *testing.T) {
	s, l := newSite(t), newListener(t)
	good := hooked(t, s, l, formJSON, onDevice)
	for what, w := range map[string]Webhook{
		"an address where the file's name belongs": {Name: "a", File: "https://chat.example/x", Events: []string{onDevice}},
		"a path":                {Name: "a", File: "../ops", Events: []string{onDevice}},
		"no event":              {Name: "a", File: "ops"},
		"an event there is not": {Name: "a", File: "ops", Events: []string{"everything"}},
		"a form there is not":   {Name: "a", File: "ops", Form: "xml", Events: []string{onDevice}},
		"no name":               {File: "ops", Events: []string{onDevice}},
		"a name that is taken":  {Name: "OPS", File: "ops", Events: []string{onDevice}},
	} {
		if _, err := s.p.SaveWebhook("ann", w); err == nil {
			t.Errorf("%s was taken", what)
		}
	}
	folder := s.p.hooks.folder
	for name, holds := range map[string]string{"empty": "", "words": "not an address", "ftp": "ftp://x.example/", "short": l.URL + "\nwhsec_AAAA", "bare": l.URL + "\nsecret"} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(holds), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := webhookFile(folder, name); err == nil || strings.Contains(err.Error(), l.URL) {
			t.Errorf("the file %q: %v", name, err)
		}
	}
	// What went wrong never names the address, which is a secret.
	l.Close()
	if err := s.p.TestWebhook(context.Background(), "ann", good.ID); err == nil || strings.Contains(err.Error(), l.URL) || strings.Contains(err.Error(), "/in") {
		t.Errorf("an address that does not answer: %v", err)
	}
}

func TestThePageAndTheAPIOfWebhooks(t *testing.T) {
	s, l := newSite(t), newListener(t)
	w := hooked(t, s, l, formJSON, onDevice)
	admin := s.account("erin", "admin")
	code, page := admin.get("/settings/webhooks")
	if code != 200 || !strings.Contains(page, "address in the file <code>ops</code>") || strings.Contains(page, l.URL) {
		t.Errorf("the page: %d", code)
	}
	if code, _ := admin.post("/settings/webhooks", url.Values{"name": {"chat"}, "file": {"ops"}, "form": {formChat}, "event": {onFinished, onLate}}); code != http.StatusSeeOther {
		t.Errorf("adding one: %d", code)
	}
	if code, _ := admin.post("/settings/webhooks/"+w.ID+"/test", nil); code != http.StatusSeeOther {
		t.Errorf("a test: %d", code)
	}
	if got := l.got(); len(got) != 1 || !strings.Contains(got[0], `"event":"test"`) {
		t.Errorf("the test: %q", got)
	}
	if code, page := admin.get("/settings/webhooks"); code != 200 || !strings.Contains(page, `<span class="label ok">taken</span>`) {
		t.Errorf("after the test: %d", code)
	}
	if code, _ := s.account("vic", "viewer").get("/settings/webhooks"); code != http.StatusForbidden {
		t.Errorf("a viewer reads the page: %d", code)
	}

	ask := setupKey(t, s)
	tight := strings.NewReplacer(" ", "", "\n", "")
	if code, said := ask("PUT", "/api/v2/webhooks/"+w.ID, `{"events": ["device.added", "attention"]}`); code != 200 || !strings.Contains(tight.Replace(said), `"file":"ops"`) || !strings.Contains(said, `"attention"`) {
		t.Errorf("a change through the API: %d %s", code, said)
	}
	if have := s.webhook(w.ID); have.Base != "https://portal.example" || len(have.Events) != 2 {
		t.Errorf("after the change: %+v", have)
	}
	l.answer(500)
	if code, said := ask("POST", "/api/v2/webhooks/"+w.ID+"/test", ""); code != http.StatusBadGateway || !strings.Contains(said, "it answered 500") {
		t.Errorf("a test that is not taken: %d %s", code, said)
	}
	if code, said := ask("GET", setupPath, ""); code != 200 || !strings.Contains(tight.Replace(said), `"webhooks":[{"name":"ops","file":"ops","form":"json"`) {
		t.Errorf("the setup document: %d %s", code, said)
	}
	if code, _ := ask("DELETE", "/api/v2/webhooks/"+w.ID, ""); code != 200 || len(s.p.WebhookList()) != 1 {
		t.Errorf("deleting one: %d", code)
	}
}
