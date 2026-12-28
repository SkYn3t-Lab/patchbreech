// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

// Tests of how the portal behaves toward its store, with a store that can
// be told to fail: what is answered when a change cannot be saved, that
// nothing is changed while it cannot, and that the portal mends itself.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/postgres"
)

// brittleStore keeps files, as the tests' store does, but writes nothing
// until commit, and can be told to be away: then commit writes nothing and
// fails, the store is not alive, and it cannot be reopened.
type brittleStore struct {
	*fileStore
	mu      sync.Mutex
	away    bool
	taken   bool // another portal has taken this one's place
	pending []func()
	stale   bool
	loads   int
	// doubt makes the next commit write everything and then fail as a
	// commit does whose answer was lost, with the store away after it.
	doubt bool
	// full makes every commit fail while the store answers and can be
	// read, as a database does whose disk is full.
	full bool
	// sure makes the store say, once it answers again, that it holds
	// exactly what it last knew it to hold, as a database does that was
	// only slow or away for a while.
	sure bool
}

func (s *brittleStore) settled() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.sure || s.away || s.taken {
		return false
	}
	s.stale = false
	return true
}

func (s *brittleStore) later(write func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending = append(s.pending, write)
}

func (s *brittleStore) saveCore(c core) error {
	s.later(func() { s.fileStore.saveCore(c) })
	return nil
}
func (s *brittleStore) saveDevice(d *Device) error {
	s.later(func() { s.fileStore.saveDevice(d) })
	return nil
}
func (s *brittleStore) saveSoftware(id string, list []model.Package) error {
	s.later(func() { s.fileStore.saveSoftware(id, list) })
	return nil
}
func (s *brittleStore) put(kind, id string, v any) error {
	s.later(func() { s.fileStore.put(kind, id, v) })
	return nil
}
func (s *brittleStore) drop(kind, id string) error {
	s.later(func() { s.fileStore.drop(kind, id) })
	return nil
}
func (s *brittleStore) saveAccounts(all map[string]*Account) error {
	s.later(func() { s.fileStore.saveAccounts(all) })
	return nil
}
func (s *brittleStore) saveSessions(all map[string]*session) error {
	s.later(func() { s.fileStore.saveSessions(all) })
	return nil
}
func (s *brittleStore) note(e Event) error { s.later(func() { s.fileStore.note(e) }); return nil }
func (s *brittleStore) noteNumbers(op numberOp) error {
	s.later(func() { s.fileStore.noteNumbers(op) })
	return nil
}
func (s *brittleStore) prune(before time.Time) error {
	s.later(func() { s.fileStore.prune(before) })
	return nil
}

func (s *brittleStore) commit() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	pending := s.pending
	s.pending = nil
	if len(pending) == 0 {
		return nil
	}
	if s.full {
		return errors.New("the test's store has no space left")
	}
	if s.away || s.stale {
		s.stale = true
		return errors.New("the test's store is away")
	}
	for _, write := range pending {
		write()
	}
	if s.doubt {
		s.doubt, s.away, s.stale = false, true, true
		return &postgres.InDoubt{Err: errors.New("the test's connection ended")}
	}
	return nil
}

func (s *brittleStore) alive() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.away
}

func (s *brittleStore) reopen() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.taken {
		return fmt.Errorf("%w (in a test)", errPgStoreBusy)
	}
	if s.away {
		return errors.New("the test's store is still away")
	}
	return nil
}

func (s *brittleStore) load() (*stored, error) {
	s.mu.Lock()
	s.pending, s.stale = nil, false
	s.loads++
	s.mu.Unlock()
	return s.fileStore.load()
}

func (s *brittleStore) set(away bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.away = away
}

func brittlePortal(t *testing.T) (*Portal, *brittleStore) {
	t.Helper()
	dir := t.TempDir()
	files, err := openFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	st := &brittleStore{fileStore: files}
	p, err := openPortal(dir, st)
	if err != nil {
		t.Fatal(err)
	}
	return p, st
}

func TestPortalWritesBeforeItAnswers(t *testing.T) {
	p, st := brittlePortal(t)
	if _, err := os.Stat(filepath.Join(p.dir, "portal.json")); err != nil {
		t.Fatalf("a new portal's first state was not written before it was handed out: %v", err)
	}
	if err := p.SaveTag("ann", Tag{Name: "kept"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(p.dir, "tags", "kept.json")); err != nil {
		t.Errorf("a change was answered before it was written: %v", err)
	}
	st.mu.Lock()
	left := len(st.pending)
	st.mu.Unlock()
	if left != 0 {
		t.Errorf("%d writes of a finished change are still waiting", left)
	}
}

func TestPortalRefusesWhatItCannotSave(t *testing.T) {
	p, st := brittlePortal(t)
	token, err := p.NewEnrollToken()
	if err != nil {
		t.Fatal(err)
	}
	id, secret, err := p.Enroll(token, "web-01")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.SaveTag("ann", Tag{Name: "before"}); err != nil {
		t.Fatal(err)
	}
	if err := p.SaveJob("ann", &Job{Title: "due in an hour", Devices: []string{id}, When: "once", At: time.Now().Add(time.Hour), Reboot: "never", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	reached := 0
	h := p.guard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached++
		switch r.URL.Path {
		case "/tags":
			if err := p.SaveTag("ann", Tag{Name: r.URL.Query().Get("name")}); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
		case "/api/v1/report":
			if err := p.Accept(id, secret, &model.Report{Hostname: "web-01", OS: "linux"}); err != nil {
				deny(w, err)
				return
			}
		case "/api/v2/devices":
			p.Devices()
		}
		w.Write([]byte("SAVED"))
	}))
	ask := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		return w
	}
	if w := ask("POST", "/tags?name=while-well"); w.Code != 200 || w.Body.String() != "SAVED" {
		t.Fatalf("a change while all is well: %d %s", w.Code, w.Body)
	}

	// The store goes away. The request that finds out is answered that it
	// was not saved, and never that it was.
	st.set(true)
	w := ask("POST", "/tags?name=lost")
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "this was not saved") || strings.Contains(w.Body.String(), "SAVED") || w.Header().Get("Retry-After") == "" {
		t.Fatalf("the change that could not be saved was answered: %d %q", w.Code, w.Body)
	}
	if _, err := os.Stat(filepath.Join(p.dir, "tags", "lost.json")); err == nil {
		t.Error("the change that was refused was written all the same")
	}
	// From then on a change is refused before anything is touched.
	reached = 0
	if w := ask("POST", "/api/v1/report"); w.Code != http.StatusServiceUnavailable || reached != 0 {
		t.Errorf("a report while nothing can be saved: %d, and the portal was reached %d times", w.Code, reached)
	}
	if w := ask("POST", "/api/v2/devices"); w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), `{"error":"The portal cannot save to its database`) {
		t.Errorf("a program's change while nothing can be saved: %d %s", w.Code, w.Body)
	}
	if w := ask("GET", "/api/v2/devices"); w.Code != 200 || reached != 1 {
		t.Errorf("reading while nothing can be saved: %d", w.Code)
	}
	// What only the portal itself starts is not started either: the job
	// that has come due by then stays where it is.
	before := len(p.tasks)
	if !p.saved(func() { p.tick(time.Now().Add(2 * time.Hour)) }) || len(p.tasks) != before {
		t.Errorf("the portal started work while it could save nothing: %d runs, then %d", before, len(p.tasks))
	}

	// The store returns: the watcher reads everything back, and what was
	// refused is gone from memory too.
	st.set(false)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go p.watchStore(ctx)
	deadline := time.Now().Add(10 * time.Second)
	for {
		p.mu.Lock()
		down := p.down
		p.mu.Unlock()
		if down == "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the portal did not mend itself: %s", down)
		}
		time.Sleep(20 * time.Millisecond)
	}
	p.mu.Lock()
	lost, kept := p.tags["lost"] != nil, p.tags["before"] != nil && p.tags["while-well"] != nil && p.devices[id] != nil
	p.mu.Unlock()
	if lost || !kept {
		t.Errorf("after the store returned: the refused change is there: %v; what was answered before is there: %v", lost, kept)
	}
	if w := ask("POST", "/tags?name=after"); w.Code != 200 {
		t.Errorf("a change after the store returned: %d %s", w.Code, w.Body)
	}
	if _, err := os.Stat(filepath.Join(p.dir, "tags", "after.json")); err != nil {
		t.Errorf("a change after the store returned was not written: %v", err)
	}
}

// TestPortalNoticesAStoreThatWentQuietly proves that a store which stops
// answering between two changes is noticed without a change having to fail.
func TestPortalNoticesAStoreThatWentQuietly(t *testing.T) {
	p, st := brittlePortal(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go p.watchStore(ctx)
	st.set(true)
	p.wake <- struct{}{}
	deadline := time.Now().Add(10 * time.Second)
	for {
		p.mu.Lock()
		down := p.down
		p.mu.Unlock()
		if down != "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the portal did not notice that its store is away")
		}
		time.Sleep(20 * time.Millisecond)
	}
	st.set(false)
	p.wake <- struct{}{}
	for {
		p.mu.Lock()
		down := p.down
		p.mu.Unlock()
		if down == "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the portal did not notice that its store is back")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestDatabaseAddress(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "address")
	os.WriteFile(file, []byte("  postgres://u:p@h/d\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "empty"), []byte("\n"), 0o600)
	for _, c := range []struct{ direct, file, env, envFile, want, wrong string }{
		{want: "", wrong: "was not told where it is"},
		{direct: "postgres://a", want: "postgres://a"},
		{file: file, want: "postgres://u:p@h/d"},
		{env: "postgres://e", want: "postgres://e"},
		{envFile: file, want: "postgres://u:p@h/d"},
		{direct: "postgres://a", env: "postgres://e", want: "postgres://a"},
		{file: file, env: "postgres://e", want: "postgres://u:p@h/d"},
		{direct: "postgres://a", file: file, wrong: "given twice"},
		{env: "postgres://e", envFile: file, wrong: "given twice"},
		{file: filepath.Join(dir, "none"), wrong: "cannot be read"},
		{file: filepath.Join(dir, "empty"), wrong: "is empty"},
	} {
		t.Setenv("PATCHBREECH_DATABASE", c.env)
		t.Setenv("PATCHBREECH_DATABASE_FILE", c.envFile)
		got, given, err := databaseAddress(c.direct, c.file)
		if err == nil && given != (got != "postgres://u:p@h/d") {
			t.Errorf("%+v: said to be given as it is: %v", c, given)
		}
		switch {
		case c.wrong != "" && (err == nil || !strings.Contains(err.Error(), c.wrong)):
			t.Errorf("%+v: %v, want an error saying %q", c, err, c.wrong)
		case c.wrong == "" && (err != nil || got != c.want):
			t.Errorf("%+v: %q %v, want %q", c, got, err, c.want)
		}
		if err != nil && (strings.Contains(err.Error(), "postgres://a") || strings.Contains(err.Error(), "postgres://e") || strings.Contains(err.Error(), "u:p@h")) {
			t.Errorf("%+v: the error repeats an address: %v", c, err)
		}
	}
}

func TestReadBackupRefusals(t *testing.T) {
	dir := t.TempDir()
	head := `{"patchbreech_backup":1,"program":"0.34.0","schema":1,"made":"2026-10-07T21:59:59Z"}`
	portal := `{"portal":{"admin_hash":"aa","enrol_tokens":null,"seeded":true,"settings":{}}}`
	device := `{"device":{"id":"aaaaaaaaaaaa","secret_hash":"x","name":"web-01","enrolled":"2026-10-07T21:59:59Z","last_seen":"0001-01-01T00:00:00Z","caps":{"root":false,"scripts":false,"reboot":false}}}`
	software := `{"software":{"device":"aaaaaaaaaaaa","packages":[{"kind":"apt","name":"curl","version":"8"}]}}`
	session := `{"session":{"id":"ff","csrf":"c","expires":"2030-01-01T00:00:00Z","user":"nobody"}}`
	whole := []string{head, portal, device, software, session, `{"event":{"at":"2026-10-07T21:59:59Z","who":"portal","what":"x"}}`, `{"end":{"lines":5}}`}
	write := func(lines ...string) string {
		file := filepath.Join(dir, "b")
		os.WriteFile(file, []byte(strings.Join(lines, "\n")+"\n"), 0o600)
		return file
	}
	e, err := readBackup(write(whole...))
	if err != nil {
		t.Fatalf("a whole backup: %v", err)
	}
	if len(e.Devices) != 1 || len(e.Software["aaaaaaaaaaaa"]) != 1 || len(e.Events) != 1 || e.Core.Admin != "aa" || len(e.Sessions) != 0 {
		t.Errorf("a whole backup was not read whole, or the session of an account that is not there was kept: %+v", e)
	}
	for _, c := range []struct {
		what  string
		lines []string
		wrong string
	}{
		{"nothing", nil, "is empty"},
		{"something else", []string{`{"hello":"world"}`}, "not a backup"},
		{"not JSON", []string{"hello"}, "not a backup"},
		{"a newer format", append([]string{strings.Replace(head, `"patchbreech_backup":1`, `"patchbreech_backup":2`, 1)}, whole[1:]...), "newer patchbreech"},
		{"cut after a whole line", whole[:4], "cut short"},
		{"cut in a line", append(append([]string{}, whole[:3]...), whole[3][:20]), "damaged"},
		{"a line missing", append(append([]string{}, whole[:3]...), whole[4:]...), "says it has 5 lines and has 4"},
		{"a line after the end", append(append([]string{}, whole...), device), "goes on after its end"},
		{"a kind this program does not know", append(append([]string{}, whole[:2]...), `{"hologram":{}}`, `{"end":{"lines":2}}`), `holds a "hologram"`},
		{"two portals", []string{head, portal, portal, `{"end":{"lines":2}}`}, "exactly one portal"},
		{"no portal", []string{head, device, `{"end":{"lines":1}}`}, "exactly one portal"},
		{"software of no device", []string{head, portal, software, `{"end":{"lines":2}}`}, "no such device"},
		{"a picture that is no picture", []string{head, portal, `{"picture":{"account":"x","png":"***"}}`, `{"end":{"lines":2}}`}, "damaged"},
	} {
		if _, err := readBackup(write(c.lines...)); err == nil || !strings.Contains(err.Error(), c.wrong) {
			t.Errorf("%s: %v, want an error saying %q", c.what, err, c.wrong)
		}
	}
}

// TestPortalStopsWhenReplaced proves that a portal which finds another one
// in its place as the database's writer stops, and does not go on showing
// what it holds: that may no longer be what the database holds.
func TestPortalStopsWhenReplaced(t *testing.T) {
	p, st := brittlePortal(t)
	stopped := make(chan int, 1)
	portalExit = func(code int) { stopped <- code }
	defer func() { portalExit = os.Exit }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go p.watchStore(ctx)
	st.mu.Lock()
	st.away, st.taken = true, true
	st.mu.Unlock()
	h := p.guard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.SaveTag("ann", Tag{Name: "from-the-one-replaced"})
		w.Write([]byte("SAVED"))
	}))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/tags", nil))
	if w.Code != http.StatusServiceUnavailable || strings.Contains(w.Body.String(), "SAVED") {
		t.Errorf("a change by a portal that was replaced was answered: %d %s", w.Code, w.Body)
	}
	select {
	case code := <-stopped:
		if code != 1 {
			t.Errorf("it stopped with status %d", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a portal that was replaced did not stop")
	}
	if _, err := os.Stat(filepath.Join(p.dir, "tags", "from-the-one-replaced.json")); err == nil {
		t.Error("what the replaced portal held was written")
	}
}

func TestDatabaseRule(t *testing.T) {
	for address, refused := range map[string]bool{
		"postgres://u:p@h/d": false,
		"postgres://u:p@h/d?sslmode=verify-full&sslrootcert=/ca.pem":     false,
		"postgres://u:p@h/d?sslmode=verify-ca":                           false,
		"postgres://u:p@h/d?sslmode=disable":                             false,
		"postgres://u:p@h/d?sslmode=require":                             true,
		"postgres://u:p@h/d?sslmode=require&channel_binding=require":     false,
		"postgres://u:p@h/d?sslmode=require&channel_binding=prefer":      false,
		"postgres://u:p@h/d?connect_timeout=5&sslmode=require":           true,
		"postgres://u:p@h/d?channel_binding=require&sslmode=require":     false,
		"postgres://u:p@h/d?sslmode=verify-full&channel_binding=require": false,
	} {
		err := databaseRule(address)
		if (err != nil) != refused {
			t.Errorf("%s: %v", address, err)
		}
		if err != nil && (strings.Contains(err.Error(), "u:p") || !strings.Contains(err.Error(), "verify-full")) {
			t.Errorf("%s: the refusal repeats the address or does not name the way that is right: %v", address, err)
		}
	}
}

// A secret comes from a file, from standard input when the file is "-", or
// as it is, which the caller is told; never from two of them, and an error
// never repeats it.
func TestSecretFrom(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "secret")
	os.WriteFile(file, []byte("  s3cret-in-a-file \n"), 0o600)
	os.WriteFile(filepath.Join(dir, "empty"), []byte(" \n"), 0o600)
	big := filepath.Join(dir, "big")
	os.WriteFile(big, []byte(strings.Repeat("x", hostos.SecretMost+100)), 0o600)
	for _, c := range []struct {
		what, direct, file, stdin string
		want                      string
		given                     bool
		wrong                     string
	}{
		{what: "nothing given"},
		{what: "a file", file: file, want: "s3cret-in-a-file"},
		{what: "as it is", direct: "s3cret-given", want: "s3cret-given", given: true},
		{what: "standard input", file: "-", stdin: "s3cret-on-stdin\nthe next line is not read\n", want: "s3cret-on-stdin"},
		{what: "standard input with no line end", file: "-", stdin: "s3cret-on-stdin", want: "s3cret-on-stdin"},
		{what: "standard input with nothing on it", file: "-", wrong: "nothing came"},
		{what: "both", direct: "s3cret-given", file: file, wrong: "given twice"},
		{what: "a file that is not there", file: filepath.Join(dir, "none"), wrong: "cannot be read"},
		{what: "an empty file", file: filepath.Join(dir, "empty"), wrong: "is empty"},
		{what: "a file larger than any secret", file: big, want: strings.Repeat("x", hostos.SecretMost)},
	} {
		got, given, err := hostos.SecretFrom("the test's secret", "--test-file", c.direct, c.file, strings.NewReader(c.stdin))
		switch {
		case c.wrong != "" && (err == nil || !strings.Contains(err.Error(), c.wrong)):
			t.Errorf("%s: %v, want an error saying %q", c.what, err, c.wrong)
		case c.wrong == "" && (err != nil || got != c.want || given != c.given):
			t.Errorf("%s: %q, given %v, %v; want %q, given %v", c.what, got, given, err, c.want, c.given)
		}
		if err != nil && strings.Contains(err.Error(), "s3cret") {
			t.Errorf("%s: the error repeats the secret: %v", c.what, err)
		}
	}
}
