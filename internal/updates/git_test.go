// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// gitSite is a repository somewhere and a checkout of it on this machine,
// made with the real Git.
type gitSite struct {
	t             *testing.T
	origin, place string
	p             gitProvider
	ran           []string // what ran after an update
	fails         string   // the text of the file with which that fails
}

func newGitSite(t *testing.T, follow string) *gitSite {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("there is no Git here")
	}
	dir := t.TempDir()
	g := &gitSite{t: t, origin: filepath.Join(dir, "origin"), place: filepath.Join(dir, "My App.d")}
	for name, value := range map[string]string{"GIT_CONFIG_SYSTEM": filepath.Join(dir, "gitconfig"), "GIT_CONFIG_GLOBAL": os.DevNull,
		"GIT_AUTHOR_NAME": "A", "GIT_AUTHOR_EMAIL": "a@example.com", "GIT_COMMITTER_NAME": "A", "GIT_COMMITTER_EMAIL": "a@example.com"} {
		t.Setenv(name, value)
	}
	g.git("", "init", "--quiet", "--initial-branch=main", g.origin)
	g.commit("one", "v1.2.0")
	g.git("", "clone", "--quiet", g.origin, g.place)
	g.git("", "config", "--system", "patchbreech."+g.place+".follow", follow)
	g.git("", "config", "--system", "patchbreech."+g.place+".after", "restart the app")
	g.p = gitProvider{hostos.Local{}, func(_ context.Context, _, body string) (int, string) {
		g.ran = append(g.ran, body)
		if g.fails != "" && g.now() == g.fails {
			return 3, "it does not start\n"
		}
		return 0, ""
	}}
	return g
}

func (g *gitSite) git(in string, args ...string) string {
	g.t.Helper()
	if in != "" {
		args = append([]string{"-C", in}, args...)
	}
	out, err := exec.Command("git", args...).CombinedOutput()
	if err != nil {
		g.t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// commit puts a new text into the repository, under a tag if one is given.
func (g *gitSite) commit(text, tag string) {
	os.WriteFile(filepath.Join(g.origin, "app"), []byte(text), 0o644)
	g.git(g.origin, "add", "app")
	g.git(g.origin, "commit", "--quiet", "-m", text)
	if tag != "" {
		g.git(g.origin, "tag", tag)
	}
}

func (g *gitSite) now() string {
	b, _ := os.ReadFile(filepath.Join(g.place, "app"))
	return string(b)
}

func (g *gitSite) pending() []model.Update {
	g.t.Helper()
	found, err := g.p.Scan(context.Background())
	if err != nil {
		g.t.Fatal(err)
	}
	return found
}

func TestACheckoutFollowsItsBranch(t *testing.T) {
	g := newGitSite(t, "main")
	if !g.p.Present(context.Background()) || len(g.pending()) != 0 {
		t.Fatal("a checkout that is up to date")
	}
	g.commit("two", "")
	before := g.git(g.place, "rev-parse", "HEAD", "refs/remotes/origin/main")
	found := g.pending()
	if len(found) != 1 || found[0].Name != g.place || found[0].Blocked != "" || !strings.HasPrefix(g.git(g.origin, "rev-parse", "HEAD"), found[0].Target) {
		t.Fatalf("pending: %+v", found)
	}
	if g.git(g.place, "rev-parse", "HEAD", "refs/remotes/origin/main") != before || g.now() != "one" {
		t.Error("looking changed something")
	}
	if err := g.p.Apply(context.Background(), found); err != nil || g.now() != "two" || len(g.pending()) != 0 {
		t.Fatalf("%v, now %q", err, g.now())
	}
	if g.git(g.place, "symbolic-ref", "--short", "HEAD") != "main" || len(g.ran) != 1 || !strings.Contains(g.ran[0], "restart the app") || !strings.Contains(g.ran[0], "My App.d'") {
		t.Errorf("on its branch, and what runs afterward: %q", g.ran)
	}

	// One that does not work goes back, and what runs afterward runs again.
	g.commit("three", "")
	g.fails, g.ran = "three", nil
	err := g.p.Apply(context.Background(), g.pending())
	if err == nil || !strings.Contains(err.Error(), "it does not start; it went back to") || g.now() != "two" || len(g.ran) != 2 || g.git(g.place, "symbolic-ref", "--short", "HEAD") != "main" {
		t.Errorf("one that does not start: %v, now %q, ran %d times", err, g.now(), len(g.ran))
	}
}

func TestACheckoutOfAPersonsWorkIsLeft(t *testing.T) {
	g := newGitSite(t, "main")
	g.commit("two", "")
	os.WriteFile(filepath.Join(g.place, "app"), []byte("mine"), 0o644)
	found := g.pending()
	if len(found) != 1 || found[0].Blocked != gitChanged {
		t.Fatalf("with a change: %+v", found)
	}
	if err := g.p.Apply(context.Background(), found); err == nil || g.now() != "mine" {
		t.Errorf("%v, now %q", err, g.now())
	}
	g.git(g.place, "commit", "--quiet", "-a", "-m", "mine")
	if err := g.p.Apply(context.Background(), g.pending()); err == nil || !strings.Contains(err.Error(), "commits of its own") || g.now() != "mine" || len(g.ran) != 0 {
		t.Errorf("with a commit: %v, now %q", err, g.now())
	}
	// Ahead of its branch, it is not out of date.
	g.git(g.place, "pull", "--quiet", "--rebase", "-X", "theirs", "origin", "main")
	if found := g.pending(); len(found) != 0 {
		t.Errorf("ahead: %+v", found)
	}
}

func TestACheckoutFollowsVersionTags(t *testing.T) {
	g := newGitSite(t, "1.2")
	g.commit("fix", "v1.2.3")
	g.commit("candidate", "v1.2.4-rc1")
	g.commit("next line", "v1.3.0")
	found := g.pending()
	if len(found) != 1 || found[0].Current != "v1.2.0" || found[0].Target != "v1.2.3" {
		t.Fatalf("pending: %+v", found)
	}
	if err := g.p.Apply(context.Background(), found); err != nil || g.now() != "fix" || len(g.pending()) != 0 {
		t.Fatalf("%v, now %q", err, g.now())
	}
	g.git("", "config", "--system", "patchbreech."+g.place+".follow", "any")
	g.fails = "next line"
	if err := g.p.Apply(context.Background(), g.pending()); err == nil || g.now() != "fix" {
		t.Errorf("one that does not start: %v, now %q", err, g.now())
	}
	g.fails = ""
	if err := g.p.Apply(context.Background(), g.pending()); err != nil || g.now() != "next line" {
		t.Errorf("any version: %v, now %q", err, g.now())
	}
	os.WriteFile(filepath.Join(g.place, "own"), nil, 0o644)
	g.git(g.place, "add", "own")
	g.git(g.place, "commit", "--quiet", "-m", "own")
	if found := g.pending(); len(found) != 1 || found[0].Blocked != gitNoVersion {
		t.Errorf("on no tag: %+v", found)
	}
}

func TestTheRepositorysOwnHooksDoNotRun(t *testing.T) {
	g := newGitSite(t, "main")
	mark := filepath.Join(t.TempDir(), "ran")
	for _, hook := range []string{"post-checkout", "post-merge", "reference-transaction"} {
		os.WriteFile(filepath.Join(g.place, ".git", "hooks", hook), []byte("#!/bin/sh\ntouch '"+mark+"'\n"), 0o755)
	}
	g.commit("two", "")
	if err := g.p.Apply(context.Background(), g.pending()); err != nil || g.now() != "two" {
		t.Fatal(err)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("a hook ran")
	}
}
