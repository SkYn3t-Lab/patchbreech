// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/postgres"
)

// A COMMIT the server refuses was not committed; one whose answer never
// came may have been, and the error says which.
func TestACommitWithoutAnAnswerIsInDoubt(t *testing.T) {
	doubt := error(&postgres.InDoubt{Err: errors.New("the connection ended")})
	if !errors.As(doubt, new(*postgres.InDoubt)) || !strings.HasPrefix(doubt.Error(), "committing the transaction: ") || errors.Unwrap(doubt) == nil {
		t.Errorf("the error of a commit in doubt: %v", doubt)
	}
	if errors.As(errors.New("the test's store is away"), new(*postgres.InDoubt)) {
		t.Error("an error that is no commit is taken for one in doubt")
	}
}

// The database goes away at the moment a change is committed, and the
// change was in fact saved. The person is told that nobody can tell, never
// that it was not saved, and when the database returns the change is there.
func TestAChangeInDoubtIsNotCalledUnsaved(t *testing.T) {
	p, st := brittlePortal(t)
	h := p.guard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := p.SaveTag("ann", Tag{Name: r.URL.Query().Get("name")}); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Write([]byte("SAVED"))
	}))
	ask := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", path, nil))
		return w
	}
	st.mu.Lock()
	st.doubt = true
	st.mu.Unlock()
	w := ask("/tags?name=in-doubt")
	body := w.Body.String()
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(body, "cannot tell whether it was") || strings.Contains(body, "was not saved") || strings.Contains(body, "SAVED") || w.Header().Get("Retry-After") == "" {
		t.Fatalf("the change whose commit lost its answer was answered: %d %q", w.Code, body)
	}
	// Until the database returns, no page shows what may not be there.
	p.mu.Lock()
	shown := p.tags["in-doubt"] != nil
	p.mu.Unlock()
	if shown {
		t.Error("a change in doubt is shown before the database has said whether it is there")
	}
	// The next change is refused before anything is tried, and that one
	// was certainly not saved.
	if w := ask("/tags?name=after-it"); w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "this was not saved") {
		t.Errorf("a change after the database went: %d %q", w.Code, w.Body)
	}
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
	there, other := p.tags["in-doubt"] != nil, p.tags["after-it"] != nil
	p.mu.Unlock()
	if !there || other {
		t.Errorf("after the database returned: the change that was in fact saved is there: %v; the one refused outright is there: %v", there, other)
	}
}
