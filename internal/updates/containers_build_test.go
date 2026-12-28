// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

func TestTheImageADockerfileStandsOn(t *testing.T) {
	for _, c := range []struct{ name, recipe, target, want string }{
		{"one stage", "FROM alpine:3.22\nRUN true\n", "", "alpine:3.22"},
		{"the last of two", "FROM golang:1.27 AS build\nRUN go build\nFROM alpine:3.22\nCOPY --from=build /a /a\n", "", "alpine:3.22"},
		{"a stage on another", "from python:3.14-slim as base\nFROM base AS tests\nRUN x\nFROM base\n", "", "python:3.14-slim"},
		{"a platform and an argument", "ARG V=3.21\n# FROM nothing\nARG FULL=alpine:${V}\nFROM --platform=linux/amd64 ${FULL}\nARG V=9\n", "", "alpine:3.21"},
		{"an argument that is given", "ARG TAG=1\nFROM alpine:$TAG\n", "", "alpine:3.22"},
		{"a value of its own", "FROM alpine:${NONE:-3.20}\n", "", "alpine:3.20"},
		{"a named stage", "FROM alpine:3.22 AS small\nFROM debian:13 AS large\n", "small", "alpine:3.22"},
		{"joined lines", "FROM \\\n  alpine:3.22 \\\n  AS x\n", "", "alpine:3.22"},
		{"from nothing", "FROM scratch\nCOPY a /\n", "", ""},
		{"no such stage", "FROM alpine\n", "other", "error"},
		{"no Dockerfile at all", "RUN true\n", "", "error"},
	} {
		got, err := baseOf(c.recipe, c.target, map[string]string{"TAG": "3.22"})
		if err != nil {
			got = "error"
		}
		if got != c.want {
			t.Errorf("%s: %q, %v, want %q", c.name, got, err, c.want)
		}
	}
}

// buildSite is a registry with a base image, and an engine with one
// container of an image that was built here on an older one of it.
type buildSite struct {
	host   string
	base   []string // the layers of the base in the registry
	image  []string // the layers of the image its tag names
	id     string   // of that image
	labels map[string]string
	recipe string
	config string // what Compose says; made from the recipe when empty
	built  []string
	fails  bool // the build fails
	unwell bool // a new container stops at once
	did    []string
	asked  []string // what Compose was asked
	stored bool     // the engine gives what is built here a digest, as containerd's store does
}

func newBuildSite() *buildSite {
	return &buildSite{base: []string{"b2", "b3"}, image: []string{"b1", "app"}, id: "sha256:old", labels: map[string]string{}, built: []string{"b2", "b3", "app"}}
}

func (b *buildSite) registry(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/v2/team/base/manifests/1":
		fmt.Fprintf(w, `{"config":{"digest":%q}}`, fakeDigest("base"))
	case "/v2/team/base/blobs/" + fakeDigest("base"):
		json.NewEncoder(w).Encode(map[string]any{"architecture": "amd64", "config": map[string]any{}, "rootfs": map[string]any{"diff_ids": b.base}})
	default:
		http.NotFound(w, r)
	}
}

func (b *buildSite) engine(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if strings.HasPrefix(path, "/v1.") {
		path = path[strings.Index(path[1:], "/")+1:]
	}
	image := func(id string, layers []string) {
		digests := []string{}
		if b.stored {
			digests = append(digests, b.name()+"@"+fakeDigest(id))
		}
		json.NewEncoder(w).Encode(map[string]any{"Id": id, "RepoDigests": digests, "Config": map[string]any{}, "RootFS": map[string]any{"Layers": layers}})
	}
	container := func(id, image string, running bool) {
		json.NewEncoder(w).Encode(map[string]any{"Id": id, "Name": "/app", "Image": image, "Config": map[string]any{"Image": b.name(), "Labels": b.labels}, "HostConfig": map[string]any{}, "State": map[string]any{"Running": running, "Status": "running"}, "NetworkSettings": map[string]any{}})
	}
	if r.Method != "GET" {
		b.did = append(b.did, strings.TrimSpace(r.Method+" "+path+" "+r.URL.Query().Get("repo")))
	}
	switch path {
	case "/version":
		fmt.Fprint(w, `{"ApiVersion":"1.44","Arch":"amd64"}`)
	case "/containers/json":
		json.NewEncoder(w).Encode([]any{map[string]any{"Id": "old", "Names": []string{"/app"}, "State": "running", "Labels": b.labels}})
	case "/containers/old/json":
		container("old", "sha256:old", true)
	case "/containers/new/json":
		container("new", b.id, !b.unwell)
	case "/images/sha256:old/json":
		image("sha256:old", []string{"b1", "app"})
	case "/images/" + b.name() + "/json":
		image(b.id, b.image)
	case "/images/sha256:old/tag":
		b.id, b.image = "sha256:old", []string{"b1", "app"}
		w.WriteHeader(201)
	case "/containers/create":
		w.WriteHeader(201)
		fmt.Fprint(w, `{"Id":"new"}`)
	default:
		w.WriteHeader(204)
	}
}

// name is what the image is called. A registry is asked only about one that
// has a digest, and the one in its name here has no such image.
func (b *buildSite) name() string {
	if b.stored {
		return b.host + "/shop-app"
	}
	return "shop-app"
}

// run starts both, has the container looked at or updated, and hands back
// what was reported.
func (b *buildSite) run(t *testing.T, look bool) ([]model.Update, Result) {
	t.Helper()
	registry := httptest.NewTLSServer(http.HandlerFunc(b.registry))
	t.Cleanup(registry.Close)
	b.host = registry.Listener.Addr().String()
	was, wasRun := RegistryHTTP, composeRun
	RegistryHTTP = registry.Client()
	t.Cleanup(func() { RegistryHTTP, composeRun = was, wasRun })
	t.Setenv("DOCKER_CONFIG", t.TempDir())

	dir := t.TempDir()
	compose := filepath.Join(dir, "compose.yml")
	os.WriteFile(compose, []byte("services: {}\n"), 0o644)
	if b.recipe == "" {
		b.recipe = "FROM " + b.host + "/team/base:1\nRUN true\n"
	}
	os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte(b.recipe), 0o644)
	if b.labels != nil && b.labels["by-hand"] == "" {
		for k, v := range map[string]string{composeProject: "shop", composeService: "app", composeDir: dir, composeFiles: compose} {
			b.labels[k] = v
		}
	}
	composeRun = func(_ context.Context, _ string, args ...string) (string, error) {
		line := strings.Join(args, " ")
		b.asked = append(b.asked, line)
		switch {
		case strings.HasSuffix(line, "config --format json app"):
			if b.config != "" {
				return b.config, nil
			}
			return fmt.Sprintf(`{"services":{"app":{"build":{"context":%q},"environment":{"PASSWORD":"x"}}}}`, dir), nil
		case strings.HasSuffix(line, "build --pull app") && b.fails:
			return "Step 2/3 : RUN true\n ---> Running in 88142b9b13bc\n ---> Removed intermediate container 88142b9b13bc\n ---> 6db44c6f9c94\n" +
				"Step 3/3 : RUN false\n ---> Running in d021f10d5cff\nno\n", errors.New("exit status 17")
		case strings.HasSuffix(line, "build --pull app"):
			b.id, b.image = "sha256:new", b.built
			return "", nil
		}
		return "", errors.New("not expected: " + line)
	}

	sock := engineSocket(t)
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	engine := &httptest.Server{Listener: l, Config: &http.Server{Handler: http.HandlerFunc(b.engine)}}
	engine.Start()
	t.Cleanup(engine.Close)
	d, err := NewDocker(context.Background(), sock)
	if err != nil {
		t.Fatal(err)
	}
	var found []model.Update
	o := Options{Settle: 0, HealthTimeout: 2, MonitorOnly: look}
	if look {
		o.Report = func(u model.Update) { found = append(found, u) }
	}
	return found, Session(context.Background(), d, o)
}

func (b *buildSite) builds() int {
	n := 0
	for _, a := range b.asked {
		if strings.HasSuffix(a, "build --pull app") {
			n++
		}
	}
	return n
}

func TestAnImageBuiltHereIsBuiltAgainWhenItsBaseMoves(t *testing.T) {
	b := newBuildSite()
	found, res := b.run(t, true)
	if len(found) != 1 || found[0].Blocked != "" || !strings.HasSuffix(found[0].Target, "/team/base:1") || res.Available != 1 || b.builds() != 0 || len(b.did) != 0 {
		t.Fatalf("looking: %+v, %+v, built %d times, did %v", found, res, b.builds(), b.did)
	}
	b = newBuildSite()
	if _, res = b.run(t, false); res.Updated != 1 || res.Failed != 0 || b.builds() != 1 || !slices.Contains(b.did, "POST /containers/create") {
		t.Errorf("updating: %+v, asked %v, did %v", res, b.asked, b.did)
	}

	// The image was built already, for another container of it.
	b = newBuildSite()
	b.id, b.image = "sha256:new", b.built
	if _, res = b.run(t, false); res.Updated != 1 || b.builds() != 0 {
		t.Errorf("built already: %+v, built %d times", res, b.builds())
	}

	// The base has not moved.
	b = newBuildSite()
	b.base = []string{"b1"}
	if found, res = b.run(t, true); len(found) != 0 || res.Available != 0 || res.Failed != 0 {
		t.Errorf("nothing moved: %+v, %+v", found, res)
	}
}

func TestAnImageBuiltHereIsKnownOnContainerdsStore(t *testing.T) {
	site := func() *buildSite {
		b := newBuildSite()
		b.stored = true
		return b
	}

	b := site()
	if found, res := b.run(t, true); len(found) != 1 || found[0].Blocked != "" || !strings.HasSuffix(found[0].Target, "/team/base:1") || res.Failed != 0 {
		t.Errorf("built by Compose: %+v, %+v", found, res)
	}
	b = site()
	if _, res := b.run(t, false); res.Updated != 1 || b.builds() != 1 {
		t.Errorf("updating it: %+v, built %d times", res, b.builds())
	}
	b = site()
	b.labels["by-hand"] = "yes"
	if found, res := b.run(t, true); len(found) != 1 || found[0].Blocked != containerNowhere || res.Failed != 0 {
		t.Errorf("built by hand: %+v, %+v", found, res)
	}
}

func TestABuildThatDoesNotWorkOutLeavesTheOldImage(t *testing.T) {
	for name, change := range map[string]func(b *buildSite){
		"the new container stops at once":   func(b *buildSite) { b.unwell = true },
		"it stands on something else still": func(b *buildSite) { b.built = []string{"b1", "app2"} },
	} {
		b := newBuildSite()
		change(b)
		if _, res := b.run(t, false); res.Failed != 1 || res.Updated != 0 {
			t.Errorf("%s: %+v", name, res)
		}
		if b.id != "sha256:old" || !slices.Contains(b.did, "POST /images/sha256:old/tag shop-app") {
			t.Errorf("%s: the tag names %s, after %v", name, b.id, b.did)
		}
	}
	b := newBuildSite()
	b.fails = true
	if _, res := b.run(t, false); res.Failed != 1 || !slices.Equal(b.did, []string{"DELETE /containers/d021f10d5cff"}) {
		t.Errorf("the build fails: %+v, did %v", res, b.did)
	}
	if id := leftByBuild(" ---> Running in 88142b9b13bc\n ---> Removed intermediate container 88142b9b13bc\n"); id != "" {
		t.Errorf("%s was removed by the builder, and is taken for one it left", id)
	}
}

func TestWhyAnImageBuiltHereIsNotFollowed(t *testing.T) {
	for want, change := range map[string]func(b *buildSite){
		containerBuiltByHand: func(b *buildSite) { b.labels["by-hand"] = "yes" },
		containerNoBuild:     func(b *buildSite) { b.config = `{"services":{"app":{}}}` },
		containerGitUnwatched: func(b *buildSite) {
			b.config = `{"services":{"app":{"build":{"context":"https://example.com/app.git"}}}}`
		},
		containerRemoteBuild: func(b *buildSite) {
			b.config = `{"services":{"app":{"build":{"context":"git@example.com:app.git"}}}}`
		},
		containerFromScratch: func(b *buildSite) { b.recipe = "FROM scratch\n" },
		containerBasePinned:  func(b *buildSite) { b.recipe = "FROM alpine@" + fakeDigest("x") + "\n" },
		"was not understood": func(b *buildSite) { b.config = "no" },
		"no stage called tiny": func(b *buildSite) {
			b.config = `{"services":{"app":{"build":{"dockerfile_inline":"FROM alpine\n","target":"tiny"}}}}`
		},
	} {
		b := newBuildSite()
		change(b)
		found, res := b.run(t, true)
		if len(found) != 1 || !strings.Contains(found[0].Blocked, want) || found[0].Target != "" || res.Failed != 0 {
			t.Errorf("want %q: %+v, %+v", want, found, res)
		}
	}
	b := newBuildSite()
	b.recipe = "FROM localhost:1/none:1\n"
	if found, res := b.run(t, true); len(found) != 0 || res.Failed != 1 {
		t.Errorf("a registry that does not answer: %+v, %+v", found, res)
	}
}
