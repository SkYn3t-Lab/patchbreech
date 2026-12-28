// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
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

// followSite is a pretend registry with one image in several versions, and
// a pretend container engine with one container on one of them.
type followSite struct {
	host     string // of the registry
	images   map[string]pretendImage
	current  string
	pin      string // what follows the tag in the container's image and in the compose file
	labels   map[string]string
	unwell   bool     // a new container stops at once
	did      []string // what the engine was told to do
	pulled   string
	replaced string // the image of the new container
}

type pretendImage struct {
	env    string
	arch   string
	digest string // told of the tag; the image's own when empty
}

func fakeDigest(s string) string { return DigestOf([]byte(s)) }

func (f *followSite) registry(w http.ResponseWriter, r *http.Request) {
	const repo = "/v2/team/app/"
	path := strings.TrimPrefix(r.URL.Path, repo)
	if path == "tags/list" {
		// Two pages, to be read as one list.
		var first, second []string
		for _, tag := range slices.Sorted(maps.Keys(f.images)) {
			if len(first) == 0 {
				first = append(first, tag)
			} else {
				second = append(second, tag)
			}
		}
		if r.URL.Query().Get("last") == "" {
			w.Header().Set("Link", `<`+repo+`tags/list?n=1000&last=x>; rel="next"`)
			json.NewEncoder(w).Encode(map[string]any{"tags": first})
		} else {
			json.NewEncoder(w).Encode(map[string]any{"tags": second})
		}
		return
	}
	for tag, image := range f.images {
		switch path {
		case "manifests/" + tag:
			digest := image.digest
			if digest == "" {
				digest = fakeDigest("list " + tag)
			}
			w.Header().Set("Docker-Content-Digest", digest)
			fmt.Fprintf(w, `{"manifests":[{"digest":%q,"platform":{"os":"linux","architecture":%q}}]}`, fakeDigest("one "+tag), image.arch)
			return
		case "manifests/" + fakeDigest("one "+tag):
			fmt.Fprintf(w, `{"config":{"digest":%q}}`, fakeDigest("config "+tag))
			return
		case "blobs/" + fakeDigest("config "+tag):
			fmt.Fprintf(w, `{"architecture":%q,"config":{"Env":[%q]}}`, image.arch, image.env)
			return
		}
	}
	http.NotFound(w, r)
}

func (f *followSite) engine(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if strings.HasPrefix(path, "/v1.") {
		path = path[strings.Index(path[1:], "/")+1:]
	}
	image := func(tag string) map[string]any {
		return map[string]any{"Id": fakeDigest("config " + tag), "RepoDigests": []string{f.host + "/team/app@" + fakeDigest("list "+tag)}, "Config": map[string]any{"Env": []string{f.images[tag].env}}}
	}
	container := func(id, tag string, running bool) map[string]any {
		return map[string]any{"Id": id, "Name": "/app", "Image": fakeDigest("config " + tag), "Config": map[string]any{"Image": f.host + "/team/app:" + tag + f.pin, "Labels": f.labels}, "HostConfig": map[string]any{}, "State": map[string]any{"Running": running, "Status": "running"}, "NetworkSettings": map[string]any{}}
	}
	if r.Method != "GET" {
		f.did = append(f.did, r.Method+" "+path)
	}
	switch {
	case path == "/version":
		fmt.Fprint(w, `{"ApiVersion":"1.44","Arch":"amd64"}`)
	case path == "/containers/json":
		json.NewEncoder(w).Encode([]any{map[string]any{"Id": "old", "Names": []string{"/app"}, "State": "running", "Labels": f.labels}})
	case path == "/containers/old/json":
		json.NewEncoder(w).Encode(container("old", f.current, true))
	case path == "/containers/new/json":
		json.NewEncoder(w).Encode(container("new", f.pulled, !f.unwell))
	case strings.HasPrefix(path, "/images/sha256:"):
		json.NewEncoder(w).Encode(image(f.current))
	case strings.HasPrefix(path, "/images/"+f.host+"/team/app:"):
		tag := strings.TrimSuffix(path[strings.LastIndex(path, ":")+1:], "/json")
		json.NewEncoder(w).Encode(image(tag))
	case path == "/images/create":
		f.pulled = r.URL.Query().Get("tag")
		fmt.Fprint(w, `{}`)
	case path == "/containers/create":
		var body struct{ Image string }
		json.NewDecoder(r.Body).Decode(&body)
		f.replaced = body.Image
		w.WriteHeader(201)
		fmt.Fprint(w, `{"Id":"new"}`)
	default:
		w.WriteHeader(204)
	}
}

// start brings both up and gives the engine's socket. The compose file is
// written with the image as it runs.
func (f *followSite) start(t *testing.T) (sock, compose string) {
	registry := httptest.NewTLSServer(http.HandlerFunc(f.registry))
	t.Cleanup(registry.Close)
	f.host = registry.Listener.Addr().String()
	old := RegistryHTTP
	RegistryHTTP = registry.Client()
	t.Cleanup(func() { RegistryHTTP = old })
	t.Setenv("DOCKER_CONFIG", t.TempDir())

	dir := t.TempDir()
	compose = filepath.Join(dir, "compose.yml")
	os.WriteFile(compose, []byte("services:\n  app:\n    image: "+f.host+"/team/app:"+f.current+f.pin+"\n"), 0o644)
	for k, v := range map[string]string{composeProject: "shop", composeService: "app", composeDir: dir, composeFiles: compose} {
		f.labels[k] = v
	}
	sock = engineSocket(t)
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	engine := &httptest.Server{Listener: l, Config: &http.Server{Handler: http.HandlerFunc(f.engine)}}
	engine.Start()
	t.Cleanup(engine.Close)
	return sock, compose
}

func TestAContainerFollowsItsLineOfVersions(t *testing.T) {
	amd := func(env string) pretendImage { return pretendImage{env: env, arch: "amd64"} }
	plain := map[string]pretendImage{"1.30.1": amd("A=1"), "1.30.4": amd("A=1"), "1.30.5": {env: "A=1", arch: "arm64"}, "1.31.0": amd("A=1"), "latest": amd("A=1")}
	pg := map[string]pretendImage{"17.2": amd("PG_MAJOR=17"), "18.1": amd("PG_MAJOR=18"), "17.4": amd("PG_MAJOR=17")}
	for _, c := range []struct {
		what, current, follow string
		images                map[string]pretendImage
		target, blocked       string
	}{
		{"passes over one for another machine", "1.30.1", "1.30", plain, "1.30.4", ""},
		{"goes no further than its line", "1.30.4", "1.30", plain, "", ""},
		{"goes further when any will do", "1.30.1", "any", plain, "1.31.0", ""},
		{"a database stays on its major version", "17.2", "any", pg, "17.4", ""},
		{"a database is told of the next one", "17.4", "any", pg, "18.1", "17 to 18"},
		{"a label that is no line", "1.30.1", "newest", plain, "", "neither a line of versions"},
		{"a tag that is no version", "latest", "1.30", plain, "", "names no version"},
		{"no label, no following", "1.30.1", "", plain, "", ""},
	} {
		t.Run(c.what, func(t *testing.T) {
			f := &followSite{images: c.images, current: c.current, labels: map[string]string{}}
			if c.follow != "" {
				f.labels[followLabel] = c.follow
			}
			sock, _ := f.start(t)
			found, err := containerProvider{sock, Options{}}.Scan(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if c.target == "" && c.blocked == "" {
				if len(found) != 0 {
					t.Errorf("found %+v", found)
				}
				return
			}
			if len(found) != 1 || found[0].Target != c.target || (found[0].Blocked != "") != (c.blocked != "") || !strings.Contains(found[0].Blocked, c.blocked) {
				t.Errorf("found %+v, want %q and %q", found, c.target, c.blocked)
			}
			if len(f.did) != 0 {
				t.Errorf("a scan did %q", f.did)
			}
		})
	}
}

func TestAMovedContainerHasItsTagInTheComposeFile(t *testing.T) {
	images := map[string]pretendImage{"1.30.1": {arch: "amd64"}, "1.30.4": {arch: "amd64"}}
	for _, unwell := range []bool{false, true} {
		f := &followSite{images: images, current: "1.30.1", labels: map[string]string{followLabel: "1.30"}, unwell: unwell}
		sock, compose := f.start(t)
		err := containerProvider{sock, Options{Settle: 1, HealthTimeout: 2}}.Apply(context.Background(), []model.Update{{Provider: "container", Name: "app", Target: "1.30.4"}})
		if (err != nil) != unwell {
			t.Errorf("unwell %v: %v", unwell, err)
		}
		if f.pulled != "1.30.4" || !strings.HasSuffix(f.replaced, "/team/app:1.30.4") {
			t.Errorf("unwell %v: pulled %q, made of %q", unwell, f.pulled, f.replaced)
		}
		want := "1.30.4"
		if unwell {
			want = "1.30.1"
		}
		if b, _ := os.ReadFile(compose); !strings.Contains(string(b), "/team/app:"+want+"\n") {
			t.Errorf("unwell %v: the compose file reads\n%s", unwell, b)
		}
		if back := strings.Contains(strings.Join(f.did, "\n"), "POST /containers/old/start"); back != unwell {
			t.Errorf("unwell %v: the engine did\n%s", unwell, strings.Join(f.did, "\n"))
		}
	}
}

// A moving tag such as "latest" takes a database across a major version as
// surely as a tag that says so.
func TestAMovingTagTakesNoDatabaseAcrossAMajorVersion(t *testing.T) {
	for major, blocked := range map[string]string{"17": "", "18": "17 to 18"} {
		f := &followSite{images: map[string]pretendImage{"latest": {env: "PG_MAJOR=17", arch: "amd64"}}, current: "latest", labels: map[string]string{}}
		sock, _ := f.start(t)
		// The tag has moved on in the registry; the engine has the old image.
		f.images = map[string]pretendImage{"latest": {env: "PG_MAJOR=17", arch: "amd64"}, "moved": {}}
		moved := pretendImage{env: "PG_MAJOR=" + major, arch: "amd64", digest: fakeDigest("moved")}
		site := httptest.NewTLSServer(http.HandlerFunc((&followSite{images: map[string]pretendImage{"latest": moved}}).registry))
		client := site.Client()
		at := site.Listener.Addr().String()
		inner := client.Transport.(*http.Transport).Clone()
		inner.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, at)
		}
		RegistryHTTP = &http.Client{Transport: inner}
		found, err := containerProvider{sock, Options{}}.Scan(context.Background())
		site.Close()
		if err != nil || len(found) != 1 || (found[0].Blocked != "") != (blocked != "") || !strings.Contains(found[0].Blocked, blocked) {
			t.Errorf("to %s: %+v, %v", major, found, err)
		}
	}
}

// An image pinned to an exact version stays on it, unless a label asks for the
// pin to be written anew when its tag has moved.
func TestAPinIsWrittenAnew(t *testing.T) {
	images := map[string]pretendImage{"1.30": {arch: "amd64"}}
	now := fakeDigest("list 1.30")
	for _, c := range []struct {
		what, pin, label string
		found            int
		blocked          string
		moved            bool
	}{
		{"nobody asked", fakeDigest("before"), "", 1, ContainerPinned, false},
		{"its tag has moved", fakeDigest("before"), "true", 1, "", true},
		{"it has not", now, "true", 0, "", false},
	} {
		f := &followSite{images: images, current: "1.30", pin: "@" + c.pin, labels: map[string]string{}}
		if c.label != "" {
			f.labels["patchbreech.refresh-pin"] = c.label
		}
		sock, compose := f.start(t)
		p := containerProvider{sock, Options{Settle: 1, HealthTimeout: 2}}
		found, err := p.Scan(context.Background())
		if err != nil || len(found) != c.found || c.found == 1 && found[0].Blocked != c.blocked {
			t.Errorf("%s: found %+v, %v", c.what, found, err)
		}
		if err := p.Apply(context.Background(), []model.Update{{Provider: "container", Name: "app"}}); err != nil {
			t.Errorf("%s: %v", c.what, err)
		}
		want := c.pin
		if c.moved {
			want = now
			if f.pulled != now || !strings.HasSuffix(f.replaced, "/team/app:1.30@"+now) {
				t.Errorf("%s: pulled %q, made of %q", c.what, f.pulled, f.replaced)
			}
		} else if len(f.did) != 0 {
			t.Errorf("%s: the engine did %q", c.what, f.did)
		}
		if b, _ := os.ReadFile(compose); !strings.Contains(string(b), "/team/app:1.30@"+want+"\n") {
			t.Errorf("%s: the compose file reads\n%s", c.what, b)
		}
	}
}
