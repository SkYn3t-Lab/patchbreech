// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// lookEngine is an engine whose images are Alpine: a container made of one
// answers apk, and says what was done with it.
type lookEngine struct {
	mu    sync.Mutex
	made  []map[string]any
	did   []string
	execs map[string][]string
	fail  string // the apk command that ends with an error
	cut   string // the container whose network reaches nothing
}

func (e *lookEngine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	e.mu.Lock()
	defer e.mu.Unlock()
	path := r.URL.Path[strings.Index(r.URL.Path[1:], "/")+1:]
	part := strings.Split(strings.Trim(path, "/"), "/")
	switch {
	case path == "/containers/create":
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		e.made = append(e.made, body)
		w.WriteHeader(201)
		fmt.Fprint(w, `{"Id":"second"}`)
	case r.Method == "DELETE" || strings.HasSuffix(path, "/start") && part[0] == "containers":
		e.did = append(e.did, r.Method+" "+path+"?"+r.URL.RawQuery)
		w.WriteHeader(204)
	case strings.HasSuffix(path, "/exec"):
		var body struct {
			Cmd  []string
			User string
		}
		json.NewDecoder(r.Body).Decode(&body)
		id := fmt.Sprintf("e%d", len(e.execs))
		e.execs[id] = append(body.Cmd, part[1], body.User)
		w.WriteHeader(201)
		fmt.Fprintf(w, `{"Id":%q}`, id)
	case part[0] == "exec" && part[2] == "start":
		w.Header().Set("Content-Type", "application/vnd.docker.multiplexed-stream")
		if cmd := e.execs[part[1]]; cmd[0] == "apk" && strings.Join(cmd[1:3], " ") == "list -u" {
			w.Write(frame(1, "busybox-1.36.1-r29 x86_64 {busybox} (GPL-2.0-only) [upgradable from: busybox-1.36.1-r28]\nmusl-1.2.5-r9 x86_64 {musl} (MIT) [upgradable from: musl-1.2.5-r0]\n"))
		}
	case part[0] == "exec":
		exit := 0
		if cmd := e.execs[part[1]]; cmd[0] != "apk" && cmd[0] != "sh" || e.fail != "" && cmd[1] == e.fail || cmd[1] == "update" && e.cut != "" && e.made[len(e.made)-1]["HostConfig"].(map[string]any)["NetworkMode"] == "container:"+e.cut {
			exit = 127
		}
		fmt.Fprintf(w, `{"Running":false,"ExitCode":%d}`, exit)
	default:
		http.Error(w, "not known: "+path, 500)
	}
}

func newLookEngine(t *testing.T) (*lookEngine, *Docker) {
	e := &lookEngine{execs: map[string][]string{}}
	srv := httptest.NewServer(e)
	t.Cleanup(srv.Close)
	addr := srv.Listener.Addr().String()
	return e, &Docker{ver: "1.52", drivers: map[string]string{}, hc: &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
		},
	}}}
}

func lookInside() *model.Inside {
	pkgs := []model.Package{{Kind: "apk", Name: "busybox", Version: "1.36.1-r28"}, {Kind: "apk", Name: "musl", Version: "1.2.5-r9"}}
	return &model.Inside{Containers: []model.InsideContainer{
		{Name: "web", ID: "c1", Image: "web:1", ImageID: "sha256:a", State: model.InsideRead, Packages: pkgs},
		{Name: "web2", ID: "c2", Image: "web:1", ImageID: "sha256:a", State: model.InsideRead, Packages: pkgs[:1]},
		{Name: "bare", ID: "c3", Image: "bare:1", ImageID: "sha256:b", State: model.InsideNoShell},
	}}
}

func TestAnImageIsAskedWhatIsOutOfDateInIt(t *testing.T) {
	now := insideTest(t)
	e, d := newLookEngine(t)
	kept := &imageLookKept{}

	// The first report of a machine waits for none of this.
	in := lookInside()
	lookAtImages(inHurry(context.Background()), d, in, "", kept)
	if len(e.made) != 0 || !in.Containers[0].LateAt.IsZero() {
		t.Fatalf("asked in a hurry: %v", e.made)
	}

	in = lookInside()
	lookAtImages(context.Background(), d, in, "", kept)
	web, web2, bare := in.Containers[0], in.Containers[1], in.Containers[2]
	// musl was updated in the first container already.
	if len(web.Late) != 1 || web.Late[0].Name != "busybox" || web.Late[0].Target != "1.36.1-r29" || web.LateAt.IsZero() || web.LateNote != "" {
		t.Errorf("web: %+v", web)
	}
	if len(web2.Late) != 2 || len(bare.Late) != 0 || !bare.LateAt.IsZero() {
		t.Errorf("web2: %+v, bare: %+v", web2, bare)
	}
	if len(e.made) != 1 || len(e.did) != 2 || !strings.HasPrefix(e.did[1], "DELETE /containers/second?") || !strings.Contains(e.did[1], "v=1") {
		t.Fatalf("made %d, did %v", len(e.made), e.did)
	}
	body, _ := json.Marshal(e.made[0])
	for _, want := range []string{`"Image":"sha256:a"`, `"NetworkMode":"container:c1"`, `"Memory":805306368`, `"patchbreech.look":"yes"`} {
		if !strings.Contains(string(body), want) {
			t.Errorf("the second container has no %s: %s", want, body)
		}
	}
	for _, cmd := range e.execs {
		if cmd[len(cmd)-2] != "second" {
			t.Errorf("a command ran in the container that is in use: %v", cmd)
		}
	}

	// The answer stands for a day.
	*now = now.Add(23 * time.Hour)
	lookAtImages(context.Background(), d, lookInside(), "", kept)
	if len(e.made) != 1 {
		t.Error("asked again within the day")
	}
	*now = now.Add(2 * time.Hour)
	e.fail = "update"
	in = lookInside()
	lookAtImages(context.Background(), d, in, "", kept)
	// It is asked once from the network of each container.
	if c := in.Containers[0]; len(e.made) != 3 || len(c.Late) != 0 || !strings.Contains(c.LateNote, "could not be fetched") || len(e.did) != 6 {
		t.Errorf("lists that cannot be fetched: %+v, did %v", c, e.did)
	}
	lookAtImages(context.Background(), d, lookInside(), "", kept)
	if len(e.made) != 3 {
		t.Error("one that gave no answer is asked again at every scan")
	}

	// One container's network reaches nothing, and another's does.
	e.fail, e.cut = "", "c1"
	in = lookInside()
	lookAtImages(context.Background(), d, in, "", &imageLookKept{})
	if a, b := in.Containers[0], in.Containers[1]; len(e.made) != 5 || a.LateNote != "" || len(a.Late) != 1 || len(b.Late) != 2 {
		t.Errorf("asked from the second container's network: %+v, %+v", a, b)
	}
}

func TestWhatBringsAContainerUpToDate(t *testing.T) {
	c := model.InsideContainer{Name: "web", Late: []model.Update{{Name: "musl"}}}
	for want, pending := range map[string][]model.Update{
		"own update brings it":    {{Provider: "container", Name: "web"}},
		"held back: pinned":       {{Provider: "container", Name: "web", Blocked: "pinned"}},
		"for whoever makes the i": {{Provider: "apt", Name: "web"}},
	} {
		if got := remedyFor(c, pending); !strings.Contains(got, want) {
			t.Errorf("%q, want it to say %q", got, want)
		}
	}
	if remedyFor(model.InsideContainer{Name: "web"}, nil) != "" {
		t.Error("nothing is out of date, and something helps")
	}
}

func TestWhatWasUpdatedInAContainerIsNotListed(t *testing.T) {
	found := []model.Update{
		{Provider: "dnf", Name: "bash.x86_64", Current: "5.1.8-6.el9", Target: "5.1.8-9.el9"},
		{Provider: "dnf", Name: "openssl-libs.x86_64", Current: "1:3.0.7-24.el9", Target: "1:3.5.10-1.el9"},
		{Provider: "dnf", Name: "zlib.x86_64", Current: "1.2.11-40.el9", Target: "1.2.11-41.el9"},
		{Provider: "apt", Name: "libc6", Current: "2.36-1", Target: "2.36-9"},
		{Provider: "apt", Name: "tar", Current: "1.34-1", Target: "1.34-2"},
	}
	has := []model.Package{
		{Name: "bash", Version: "5.1.8-9.el9"},
		{Name: "openssl-libs", Version: "1:3.5.12-2.el9"}, // newer still than was offered then
		{Name: "zlib", Version: "1.2.11-40.el9"},
		{Name: "libc6", Version: "2.36-9"},
		{Name: "tar", Version: "1.34-1"},
	}
	var left []string
	for _, u := range stillLate(found, has) {
		left = append(left, u.Name)
	}
	if strings.Join(left, " ") != "zlib.x86_64 tar" {
		t.Errorf("still listed: %v", left)
	}
}
