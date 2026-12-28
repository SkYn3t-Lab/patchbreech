// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

var (
	first  = strings.Repeat("a", 40)
	second = strings.Repeat("b", 40)
	tagged = strings.Repeat("c", 40)
)

// refs is what a server says of a repository (gitprotocol-http, "Smart
// Clients": the service's name, an end, the list, an end).
func refs(lines ...string) string {
	pkt := func(s string) string { return fmt.Sprintf("%04x%s", len(s)+4, s) }
	out := pkt("# service=git-upload-pack\n") + "0000"
	for i, l := range lines {
		if i == 0 {
			l += "\x00multi_ack side-band-64k"
		}
		out += pkt(l + "\n")
	}
	return out + "0000"
}

func TestWhichCommitABranchIsAt(t *testing.T) {
	list := refs(first+" HEAD", first+" refs/heads/main", second+" refs/heads/next/one", first+" refs/pull/7/head", second+" refs/tags/v1", tagged+" refs/tags/v1^{}", second+" refs/tags/v2")
	for ref, want := range map[string]string{"": first, "main": first, "next/one": second, "v1": tagged, "v2": second, "refs/pull/7/head": first} {
		if got, err := (&gitSource{ref: ref}).pick(strings.NewReader(list)); err != nil || got != want {
			t.Errorf("%q: %s, %v", ref, got, err)
		}
	}
	for name, list := range map[string]string{
		"no branch or tag": list,
		"ends early":       list[:len(list)-9],
		"not understood":   "zzzz" + list,
	} {
		if _, err := (&gitSource{ref: "gone"}).pick(strings.NewReader(list)); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestWhichRepositoryAContainerNames(t *testing.T) {
	at := "https://example.com/team/app.git"
	for name, c := range map[string]struct {
		labels map[string]string
		o      GitOptions
		want   string // repository, ref, folder and Dockerfile; empty for none
		err    string
	}{
		"nothing":                {nil, GitOptions{All: true}, "", ""},
		"its own label":          {map[string]string{"patchbreech.git-repo": at}, GitOptions{}, at + " . . .", ""},
		"with everything":        {map[string]string{"patchbreech.git-repo": at + "#main:api", "patchbreech.git-dockerfile": "build/Dockerfile"}, GitOptions{}, at + " main api build/Dockerfile", ""},
		"told not to":            {map[string]string{"patchbreech.git-repo": at, "patchbreech.git-watch": "false"}, GitOptions{All: true}, "", ""},
		"Watchtower's, not on":   {map[string]string{watchtowerPrefix + "git-repo": at}, GitOptions{}, "", ""},
		"Watchtower's, on":       {map[string]string{watchtowerPrefix + "git-repo": at, watchtowerPrefix + "git-watch": "true", watchtowerPrefix + "git-ref": "v2"}, GitOptions{}, at + " v2 . .", ""},
		"Watchtower's, by all":   {map[string]string{watchtowerPrefix + "git-repo": at}, GitOptions{All: true}, at + " . . .", ""},
		"by the image":           {nil, GitOptions{Images: map[string]string{"app": at + "#main"}}, at + " main . .", ""},
		"not encrypted":          {map[string]string{"patchbreech.git-repo": "http://example.com/app.git"}, GitOptions{}, "", "https://"},
		"a file":                 {map[string]string{"patchbreech.git-repo": "file:///etc"}, GitOptions{}, "", "https://"},
		"a password in it":       {map[string]string{"patchbreech.git-repo": "https://me:pw@example.com/app.git"}, GitOptions{}, "", "--git-token-file"},
		"an option for a branch": {map[string]string{"patchbreech.git-repo": at, "patchbreech.git-ref": "--upload-pack=x"}, GitOptions{}, "", "branch or tag"},
		"a folder above":         {map[string]string{"patchbreech.git-repo": at, "patchbreech.git-context": "a/../../b"}, GitOptions{}, "", "folder or file"},
	} {
		g, err := gitOf(c.labels, "app:latest", c.o)
		got := ""
		if g != nil && err == nil {
			got = g.repo
			for _, v := range []string{g.ref, g.folder, g.dockerfile} {
				if v == "" {
					v = "."
				}
				got += " " + v
			}
		}
		if got != c.want || (err != nil) != (c.err != "") || err != nil && !strings.Contains(err.Error(), c.err) {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}

func TestAnImageIsBuiltAgainWhenItsBranchMoves(t *testing.T) {
	at, asked := first, ""
	site := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, token, _ := r.BasicAuth()
		asked = r.URL.String() + " " + user + ":" + token
		w.Header().Set("Content-Type", "application/x-git-upload-pack-advertisement")
		fmt.Fprint(w, refs(at+" HEAD", at+" refs/heads/main"))
	}))
	defer site.Close()
	was := gitClient
	gitClient = site.Client()
	defer func() { gitClient = was }()
	host := strings.TrimPrefix(site.URL, "https://")
	git := GitOptions{Host: host, User: "me", Token: "made-up-token"}

	d := &dock{t: t, fresh: map[string]bool{}, marks: map[string]string{"sha256:old-app:1": first}}
	e := d.up(t)
	run := func(o Options) Result { return Session(context.Background(), e, o) }
	d.add("app", "app:1", true, map[string]string{"patchbreech.git-repo": site.URL + "/app.git", "patchbreech.git-ref": "main", "patchbreech.git-context": "api"}, nil)
	if res := run(Options{Git: git}); res.Failed != 0 || res.Updated != 0 || len(d.did) != 0 {
		t.Fatalf("nothing moved: %+v, %v", res, d.did)
	}
	if asked != "/app.git/info/refs?service=git-upload-pack me:made-up-token" {
		t.Errorf("the server was asked %q", asked)
	}
	at = second
	var found []model.Update
	if res := run(Options{Git: git, MonitorOnly: true, Report: func(u model.Update) { found = append(found, u) }}); res.Available != 1 || len(found) != 1 || found[0].Target != "main at bbbbbbbbbbbb" || d.asked != nil {
		t.Fatalf("a look: %+v, %+v", res, found)
	}
	if res := run(Options{Git: git}); res.Updated != 1 {
		t.Fatalf("it moved: %+v, %v", res, d.did)
	}
	u, _ := url.Parse(d.asked.Get("remote"))
	if token, _ := u.User.Password(); token != "made-up-token" || u.Host != host || u.Fragment != "main:api" || d.asked.Get("t") != "app:1" || !strings.Contains(d.asked.Get("labels"), second) {
		t.Errorf("the engine was asked to build %v", d.asked)
	}
	if b := d.of("app"); b == nil || b.image != "sha256:new-app:1" || !b.running {
		t.Errorf("the container runs %+v", b)
	}
	if res := run(Options{Git: git}); res.Updated != 0 || res.Failed != 0 {
		t.Errorf("a second time: %+v", res)
	}

	// Another server is not shown the token, and what an engine says of a
	// failed build does not repeat it.
	if user, token := (&gitSource{repo: "https://elsewhere.example.com/app.git"}).login(git); user+token != "" {
		t.Error("the token goes to a server it is not for")
	}
	at, d.refuse = first, "fatal: could not read https://me:made-up-token@"+host+"/app.git"
	said := ""
	res := run(Options{Git: git, Ran: func(name, outcome string, err error) { said = fmt.Sprint(err) }})
	if res.Failed != 1 || !strings.Contains(said, "could not be built") || strings.Contains(said, "made-up-token") {
		t.Errorf("a build that fails: %+v, %q", res, said)
	}
	if b := d.of("app"); b == nil || !b.running {
		t.Error("and the container is gone")
	}
}
