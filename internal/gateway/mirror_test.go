// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package gateway

import (
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// pretendRegistry is a registry that wants a token, as the public ones do.
type pretendRegistry struct {
	mu        sync.Mutex
	asked     map[string]int // by method and path
	logins    []string       // every Authorization header the registry saw that was not the anonymous token
	tokenAuth []string       // every Authorization header the token service saw
	manifest  []byte
	blobs     map[string][]byte // by digest
}

func (p *pretendRegistry) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked[r.Method+" "+r.URL.Path]++
	if r.URL.Path == "/token" {
		p.tokenAuth = append(p.tokenAuth, r.Header.Get("Authorization"))
		w.Write([]byte(`{"token":"anybody","expires_in":300}`))
		return
	}
	auth := r.Header.Get("Authorization")
	if auth != "Bearer anybody" && auth != "" {
		p.logins = append(p.logins, auth)
	}
	if auth == "" {
		w.Header().Set("WWW-Authenticate", `Bearer realm="https://`+r.Host+`/token",service="pretend"`)
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	switch {
	case r.URL.Path == "/v2/team/app/manifests/latest" || r.URL.Path == "/v2/team/app/manifests/"+digestOf(p.manifest):
		w.Header().Set("Content-Type", "application/vnd.oci.image.manifest.v1+json")
		w.Header().Set("Docker-Content-Digest", digestOf(p.manifest))
		w.Write(p.manifest)
	case strings.HasPrefix(r.URL.Path, "/v2/team/app/blobs/") && p.blobs[filepath.Base(r.URL.Path)] != nil:
		w.Write(p.blobs[filepath.Base(r.URL.Path)])
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func TestRegistryMirror(t *testing.T) {
	layer := []byte("the contents of a layer")
	wrong := "sha256:" + strings.Repeat("ab", 32)
	reg := &pretendRegistry{
		asked:    map[string]int{},
		manifest: []byte(`{"schemaVersion":2,"mediaType":"application/vnd.oci.image.manifest.v1+json","layers":[]}`),
		blobs:    map[string][]byte{digestOf(layer): layer, wrong: []byte("not what the digest says")},
	}
	srv := httptest.NewTLSServer(reg)
	defer srv.Close()
	_, clients, _ := net.ParseCIDR("192.0.2.0/24")
	g := &Gateway{cache: t.TempDir(), limit: 1 << 30, clients: []*net.IPNet{clients}, following: srv.Client()}
	g.reg.names = []string{"registry.test"}
	g.reg.elsewhere = map[string]string{"registry.test": srv.Listener.Addr().String()}

	get := func(method, path, login string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		if login != "" {
			r.Header.Set("Authorization", login)
		}
		w := httptest.NewRecorder()
		g.ServeHTTP(w, r)
		return w
	}
	want := func(what string, got, expected any) {
		t.Helper()
		if got != expected {
			t.Errorf("%s: got %v, want %v", what, got, expected)
		}
	}
	held := func() int {
		entries, _ := os.ReadDir(g.cache)
		return len(entries)
	}
	tag := "/v2/team/app/manifests/latest?ns=registry.test"
	blob := "/v2/team/app/blobs/" + digestOf(layer) + "?ns=registry.test"

	want("the engine's first question", get("GET", "/v2/", "").Code, 200)
	want("a registry that is not mirrored", get("GET", "/v2/team/app/manifests/latest?ns=other.test", "").Code, 404)
	want("a registry not named is Docker Hub, not mirrored here", get("GET", "/v2/team/app/manifests/latest", "").Code, 404)
	want("a push", get("PUT", tag, "").Code, 405)
	want("a name that is not one", get("GET", "/v2/Team/../app/manifests/latest?ns=registry.test", "").Code, 400)

	w := get("GET", tag, "")
	want("a tag, first time", w.Header().Get("X-Cache"), "MISS")
	want("its contents", w.Body.String(), string(reg.manifest))
	want("its kind", w.Header().Get("Content-Type"), "application/vnd.oci.image.manifest.v1+json")
	want("its digest", w.Header().Get("Docker-Content-Digest"), digestOf(reg.manifest))
	w = get("GET", tag, "")
	want("the tag again", w.Header().Get("X-Cache"), "HIT")
	want("its contents again", w.Body.String(), string(reg.manifest))
	want("the registry was asked about the tag both times", reg.asked["HEAD /v2/team/app/manifests/latest"], 3) // one of them before the token
	want("and for the manifest once", reg.asked["GET /v2/team/app/manifests/"+digestOf(reg.manifest)], 1)
	want("the token service was asked once", reg.asked["GET /token"], 1)
	want("and with no login", strings.Join(reg.tokenAuth, ","), "")
	want("by digest it comes from the cache", get("GET", "/v2/team/app/manifests/"+digestOf(reg.manifest)+"?ns=registry.test", "").Header().Get("X-Cache"), "HIT")

	want("a layer, first time", get("GET", blob, "").Header().Get("X-Cache"), "MISS")
	w = get("GET", blob, "")
	want("the layer again", w.Header().Get("X-Cache"), "HIT")
	want("its contents", w.Body.String(), string(layer))
	want("the registry gave the layer once", reg.asked["GET /v2/team/app/blobs/"+digestOf(layer)], 1)

	file := filepath.Join(g.cache, "blob-sha256-"+strings.TrimPrefix(digestOf(layer), "sha256:"))
	os.WriteFile(file, []byte("damaged on the disk"), 0o600)
	w = get("GET", blob, "")
	want("a damaged layer is not served", w.Body.String(), string(layer))
	want("it is fetched again", w.Header().Get("X-Cache"), "MISS")
	want("and counted", g.reg.corrupt.Load(), int64(1))

	before := held()
	w = get("GET", "/v2/team/app/blobs/"+wrong+"?ns=registry.test", "")
	want("a layer that is not what its digest says is handed on for the engine to refuse", w.Body.String(), "not what the digest says")
	want("but never kept", held(), before)
	want("and counted", g.reg.corrupt.Load(), int64(2))

	w = get("GET", blob, "Basic c29tZW9uZTpzZWNyZXQ=")
	want("a request with a login is passed on", w.Header().Get("X-Cache"), "PASS")
	want("with that login", strings.Join(reg.logins, ","), "Basic c29tZW9uZTpzZWNyZXQ=")
	want("and nothing is kept of it", held(), before)

	srv.Close()
	w = get("GET", tag, "")
	want("with the registry gone, the tag comes from the cache", w.Body.String(), string(reg.manifest))
	want("and is counted as served unchecked", g.reg.stale.Load(), int64(1))
	want("a tag never seen cannot be served", get("GET", "/v2/team/app/manifests/other?ns=registry.test", "").Code, 502)
	want("a layer held is still served", get("GET", blob, "").Body.String(), string(layer))
}

func TestParseRegistries(t *testing.T) {
	got, err := parseRegistries(" Docker.io, index.docker.io ,ghcr.io")
	if err != nil || strings.Join(got, ",") != "docker.io,docker.io,ghcr.io" {
		t.Errorf("got %v, %v", got, err)
	}
	if got, err := parseRegistries("none"); err != nil || len(got) != 0 {
		t.Errorf("none: got %v, %v", got, err)
	}
	for _, bad := range []string{"https://ghcr.io", "ghcr.io:5000", "user@ghcr.io", "localhost"} {
		if _, err := parseRegistries(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func digestOf(b []byte) string {
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}
