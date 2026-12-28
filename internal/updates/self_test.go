// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/signed"
	"github.com/SkYn3t-Lab/patchbreech/internal/version"
)

// selfSite is a portal that hands out a program for this machine.
type selfSite struct {
	program, version, sum string
	says                  string // what the program says it is
	owned                 bool
	list                  func(version, sums string) string // the signed list; nil is none
}

// selfSigner is a made-up maker of releases.
func selfSigner(fill byte) *signed.Signer {
	s, err := signed.NewSigner(bytes.Repeat([]byte{fill}, signed.SecretSize))
	if err != nil {
		panic(err)
	}
	return s
}

func listBy(fill byte) func(version, sums string) string {
	return func(version, sums string) string {
		text, _ := selfSigner(fill).Sign(version, sums)
		return string(text)
	}
}

func (s *selfSite) Run(_ context.Context, name string, args ...string) (string, error) {
	switch {
	case len(args) == 1 && args[0] == "version":
		if s.says == "" {
			return "", errors.New("exec format error")
		}
		return "patchbreech " + s.says + "\n", nil
	case name == "dpkg-query" && s.owned:
		return "patchbreech: " + args[1], nil
	}
	return "", errors.New("not here")
}

func (s *selfSite) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	name := "patchbreech-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	switch r.URL.Path {
	case "/download/sha256sums":
		w.Header().Set(SelfVersionHeader, s.version)
		fmt.Fprintf(w, "%s  patchbreech-plan9-amd64\n%s  %s\n", strings.Repeat("0", 64), s.sum, name)
	case "/download/" + signed.File:
		if s.list == nil {
			http.NotFound(w, r)
			return
		}
		sums := strings.Repeat("0", 64) + "  patchbreech-plan9-amd64\n"
		if s.sum != "" {
			sums += s.sum + "  " + name + "\n"
		}
		fmt.Fprint(w, s.list(s.version, sums))
	case "/download/" + name:
		fmt.Fprint(w, s.program)
	default:
		http.NotFound(w, r)
	}
}

// newSelfSite sets this process up as an agent of that portal, with a
// stand-in for its own program.
func newSelfSite(t *testing.T) (*selfSite, selfProvider) {
	t.Helper()
	sum := sha256.Sum256([]byte("the new one"))
	s := &selfSite{program: "the new one", version: "99.1.2", says: "99.1.2", sum: hex.EncodeToString(sum[:]), list: listBy(1)}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	was := Itself
	t.Cleanup(func() { Itself = was })
	dir := t.TempDir()
	Itself = selfUpdate{client: srv.Client(), portal: srv.URL, keys: []signed.Key{selfSigner(1).Key}, state: filepath.Join(dir, "agent.json"), Bin: filepath.Join(dir, "patchbreech"), runs: version.Version}
	os.WriteFile(Itself.Bin, []byte("the old one"), 0o755)
	return s, selfProvider{s}
}

func inPlace() string {
	b, _ := os.ReadFile(Itself.Bin)
	return string(b)
}

func TestAnAgentIsUpdatedFromItsPortal(t *testing.T) {
	defer logs.Reset()
	_, p := newSelfSite(t)
	ctx := context.Background()
	found, err := p.Scan(ctx)
	if err != nil || len(found) != 1 || found[0].Target != "99.1.2" || found[0].Current != version.Version || found[0].Blocked != "" {
		t.Fatalf("pending: %+v, %v", found, err)
	}
	if err := p.Apply(ctx, found); err != nil || !Itself.Next || inPlace() != "the new one" {
		t.Fatalf("installed: %v, next %v, in place %q", err, Itself.Next, inPlace())
	}
	if at, _ := os.Stat(Itself.Bin); runtime.GOOS != "windows" && at.Mode().Perm() != 0o755 {
		t.Errorf("its mode is %v", at.Mode())
	}
	if found, err := p.Scan(ctx); err != nil || len(found) != 0 {
		t.Errorf("still pending once in place: %+v, %v", found, err)
	}
	// The process that runs is the old one, and judges nothing.
	if Itself.Begin(time.Now()) || Itself.Late(time.Now().Add(time.Hour)) || inPlace() != "the new one" {
		t.Error("the old program undid the new one")
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(Itself.Bin), ".patchbreech-*"))
	if len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestWhatAnAgentDoesNotTakeForItself(t *testing.T) {
	defer logs.Reset()
	ctx := context.Background()
	for name, c := range map[string]struct {
		change func(s *selfSite)
		found  int
		why    string // of Blocked, or of what Apply says
	}{
		"not newer":       {func(s *selfSite) { s.version = version.Version }, 0, "no longer hands out"},
		"an older portal": {func(s *selfSite) { s.version = "" }, 0, "no longer hands out"},
		"from a package":  {func(s *selfSite) { s.owned = true }, 1, selfPackaged},
		"another file":    {func(s *selfSite) { s.program = "something else" }, 1, "not the file its makers signed"},
		// What whoever took over a portal could hand out.
		"not signed":     {func(s *selfSite) { s.list = nil }, 1, selfUnsigned},
		"signed by them": {func(s *selfSite) { s.list = listBy(2) }, 1, "which this program does not know"},
		"our list, theirs": {func(s *selfSite) {
			theirs := sha256.Sum256([]byte("their program"))
			ours := listBy(1)
			s.list = func(v, sums string) string {
				return strings.Replace(ours(v, sums), s.sum, hex.EncodeToString(theirs[:]), 1)
			}
			s.program = "their program"
		}, 1, "Ed25519 signature under the list of files is wrong"},
		"an old one of ours": {func(s *selfSite) {
			s.list = func(_, sums string) string { return listBy(1)("0.1.0", sums) }
		}, 0, "no longer hands out"},
		"does not run":     {func(s *selfSite) { s.says = "" }, 1, "does not run on this machine"},
		"another version":  {func(s *selfSite) { s.says = "98.0.0" }, 1, "and not 99.1.2"},
		"nothing for here": {func(s *selfSite) { s.sum = "" }, 0, "no longer hands out"},
	} {
		s, p := newSelfSite(t)
		c.change(s)
		if c.why == selfPackaged && runtime.GOOS != "linux" {
			continue
		}
		found, err := p.Scan(ctx)
		if err != nil || len(found) != c.found {
			t.Errorf("%s: %+v, %v", name, found, err)
			continue
		}
		if s.list == nil || strings.HasPrefix(name, "signed by") || strings.HasPrefix(name, "our list") {
			if !strings.Contains(found[0].Blocked, c.why) {
				t.Errorf("%s: it is offered as %+v", name, found)
			}
		}
		if c.why == selfPackaged {
			if found[0].Blocked != selfPackaged {
				t.Errorf("%s: %+v", name, found)
			}
			continue
		}
		if err := p.Apply(ctx, nil); err == nil || !strings.Contains(err.Error(), c.why) || inPlace() != "the old one" || Itself.Next {
			t.Errorf("%s: %v, in place %q", name, err, inPlace())
		}
	}
}

func TestANewAgentThatDoesNotReachThePortalIsUndone(t *testing.T) {
	defer logs.Reset()
	now := time.Now()
	// swapped is how things stand when the new program, which is this one,
	// starts for the first time.
	swapped := func() selfProvider {
		_, p := newSelfSite(t)
		os.Rename(Itself.Bin, Itself.oldFile())
		os.WriteFile(Itself.Bin, []byte("the new one"), 0o755)
		hostos.WriteJSON(Itself.markFile(), selfMark{From: "1.0", To: version.Version, At: now})
		return p
	}

	swapped()
	if Itself.Begin(now) || Itself.Late(now.Add(9*time.Minute)) {
		t.Error("undone before its time was over")
	}
	Itself.Reached()
	if _, err := os.Stat(Itself.oldFile()); err == nil || Itself.mark().To != "" || Itself.Late(now.Add(time.Hour)) {
		t.Error("a new program that reached the portal is not taken for proved")
	}

	swapped()
	Itself.Begin(now)
	if !Itself.Late(now.Add(11*time.Minute)) || inPlace() != "the old one" || !Itself.mark().Back {
		t.Errorf("one that does not reach the portal: in place %q, %+v", inPlace(), Itself.mark())
	}

	p := swapped()
	for i := 0; i < selfStarts; i++ {
		if Itself.Begin(now) {
			t.Fatal("undone too soon")
		}
	}
	if !Itself.Begin(now) || inPlace() != "the old one" {
		t.Errorf("one that keeps ending: in place %q", inPlace())
	}
	// It is not offered again for a day.
	m := Itself.mark()
	m.To = "99.1.2"
	hostos.WriteJSON(Itself.markFile(), m)
	if found, _ := p.Scan(context.Background()); len(found) != 1 || found[0].Blocked != selfPutBack {
		t.Errorf("one that was put back: %+v", found)
	}
	m.At = now.Add(-25 * time.Hour)
	hostos.WriteJSON(Itself.markFile(), m)
	if found, _ := p.Scan(context.Background()); len(found) != 1 || found[0].Blocked != "" {
		t.Errorf("a day later: %+v", found)
	}
}
