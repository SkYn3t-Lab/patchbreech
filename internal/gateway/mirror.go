// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package gateway

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// The gateway's mirror for container registries. A container engine that is
// given the gateway as a mirror asks it for the parts of an image; the
// gateway fetches each part from the registry once and serves it to every
// machine after that.
//
// It is written from these documents and from nothing else:
//
//   - the OCI Distribution Specification 1.1.1, "Pulling manifests",
//     "Pulling blobs" and "Error codes": the two addresses an engine reads,
//     /v2/<name>/manifests/<reference> and /v2/<name>/blobs/<digest>, and
//     the Docker-Content-Digest header;
//   - Docker's "Registry as a pull through cache": the engine's
//     "registry-mirrors" setting, which mirrors Docker Hub only and asks the
//     mirror at the root of its address;
//   - containerd's "Registry Configuration" (hosts.toml): an engine pointed
//     at a mirror for any registry adds "?ns=<registry>" to each request,
//     which is how one gateway mirrors several registries;
//   - the registry "Token Authentication Specification": the 401 challenge
//     and the token service, asked here with no login.
//
// An image part is named by the SHA-256 of its contents, so the gateway is
// not trusted for what an image contains: it checks every part it keeps and
// every part it serves against its name, and so does the engine.

// registryMirror is what the gateway holds for its registry mirror.
type registryMirror struct {
	names []string // the registries mirrored, such as "docker.io"
	// elsewhere gives a registry another address; only the tests use it.
	elsewhere map[string]string

	tokenMu sync.Mutex
	tokens  map[string]registryToken // by registry and repository

	hits, kept, passed atomic.Int64 // answers from the cache, fetched and kept, not kept
	checks             atomic.Int64 // times a registry was asked what a tag points at
	stale              atomic.Int64 // tags answered from the cache because the registry did not answer
	corrupt            atomic.Int64 // kept files that no longer matched their name
	blobAsks           atomic.Int64 // requests sent to a registry for a layer
	saved              atomic.Int64 // bytes served from the cache
}

type registryToken struct {
	value string
	until time.Time
}

// defaultRegistries is what the gateway mirrors unless told otherwise.
const defaultRegistries = "docker.io,ghcr.io,quay.io,registry.k8s.io,mcr.microsoft.com,gcr.io"

// The names the specification allows for a repository, a tag and a digest.
var (
	ociRepo   = regexp.MustCompile(`^[a-z0-9]+((\.|_|__|-+)[a-z0-9]+)*(/[a-z0-9]+((\.|_|__|-+)[a-z0-9]+)*)*$`)
	ociTag    = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9._-]{0,127}$`)
	ociDigest = regexp.MustCompile(`^[a-z0-9]+([+._-][a-z0-9]+)*:[a-zA-Z0-9=_-]+$`)
	ociSHA256 = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)
)

// parseRegistries reads the list of registries to mirror. "none" turns the
// mirror off.
func parseRegistries(list string) ([]string, error) {
	var out []string
	for _, s := range strings.Split(list, ",") {
		s = strings.ToLower(strings.TrimSpace(s))
		if s == "" || s == "none" {
			continue
		}
		if s == "index.docker.io" || s == "registry-1.docker.io" {
			s = "docker.io"
		}
		if strings.ContainsAny(s, "/:@ ") || !strings.Contains(s, ".") {
			return nil, fmt.Errorf("%q is not a registry name such as ghcr.io", s)
		}
		out = append(out, s)
	}
	return out, nil
}

// host is the address a registry's name is served from.
func (m *registryMirror) host(name string) string {
	if to := m.elsewhere[name]; to != "" {
		return to
	}
	if name == "docker.io" {
		return "registry-1.docker.io"
	}
	return name
}

// registryError answers in the shape the specification gives for errors, so
// that the engine can show the reason.
func registryError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"errors": []map[string]string{{"code": code, "message": message}}})
}

// registry answers a request under /v2/.
func (g *Gateway) registry(w http.ResponseWriter, r *http.Request) {
	m := &g.reg
	w.Header().Set("Docker-Distribution-API-Version", "registry/2.0")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		registryError(w, http.StatusMethodNotAllowed, "UNSUPPORTED", "the gateway's registry mirror can only be pulled from")
		return
	}
	// An engine asks for /v2/ first, to see that a registry is there.
	if r.URL.Path == "/v2/" || r.URL.Path == "/v2" {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, "{}")
		return
	}
	// Docker asks a mirror for Docker Hub only and names no registry;
	// containerd names the registry in "ns".
	name := strings.ToLower(r.URL.Query().Get("ns"))
	if name == "" || name == "index.docker.io" || name == "registry-1.docker.io" {
		name = "docker.io"
	}
	mirrored := false
	for _, n := range m.names {
		mirrored = mirrored || n == name
	}
	if !mirrored {
		// Not found is what sends an engine on to the registry itself.
		g.denied.Add(1)
		logs.Mark(w, "refused: "+name+" is not a registry this gateway mirrors")
		registryError(w, http.StatusNotFound, "NAME_UNKNOWN", "this gateway does not mirror "+name)
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/v2/")
	kind := "manifests"
	i := strings.LastIndex(rest, "/manifests/")
	if j := strings.LastIndex(rest, "/blobs/"); j > i {
		i, kind = j, "blobs"
	}
	if i < 0 {
		registryError(w, http.StatusNotFound, "UNSUPPORTED", "the gateway's registry mirror serves manifests and blobs only")
		return
	}
	repo, ref := rest[:i], rest[i+len(kind)+2:]
	if !ociRepo.MatchString(repo) || len(repo) > 255 || !(ociDigest.MatchString(ref) || kind == "manifests" && ociTag.MatchString(ref)) {
		registryError(w, http.StatusBadRequest, "NAME_INVALID", "that is not the name of an image")
		return
	}
	// A request that carries the client's own login is for something that
	// may not be for everyone: it is passed on as it is and nothing of it is
	// kept or written down.
	if r.Header.Get("Authorization") != "" {
		g.registryPass(w, r, name, repo, kind, ref)
		return
	}
	if kind == "blobs" {
		g.registryBlob(w, r, name, repo, ref)
		return
	}
	g.registryManifest(w, r, name, repo, ref)
}

// registryAsk sends one request to a registry, with no login. When the
// registry answers that a token is needed, the gateway fetches one from the
// token service the registry names, as anybody may, and asks again.
func (g *Gateway) registryAsk(ctx context.Context, method, name, repo, rest string, header http.Header) (*http.Response, error) {
	m := &g.reg
	key := name + "/" + repo
	ask := func(token string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, method, "https://"+g.reg.host(name)+"/v2/"+repo+"/"+rest, nil)
		if err != nil {
			return nil, err
		}
		for k, v := range header {
			req.Header[k] = v
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		return g.following.Do(req)
	}
	m.tokenMu.Lock()
	held := m.tokens[key]
	m.tokenMu.Unlock()
	if time.Now().After(held.until) {
		held.value = ""
	}
	resp, err := ask(held.value)
	if err != nil || resp.StatusCode != http.StatusUnauthorized {
		return resp, err
	}
	challenge := resp.Header.Get("WWW-Authenticate")
	if len(challenge) < 7 || !strings.EqualFold(challenge[:7], "Bearer ") {
		return resp, nil
	}
	token, life, err := g.registryToken(ctx, challenge, repo)
	if err != nil {
		// The registry's own refusal goes back to the client, which may
		// have a login of its own to answer it with.
		logs.Logf("warn", "The registry's token service gave no token", "registry", name, "error", err.Error())
		return resp, nil
	}
	resp.Body.Close()
	m.tokenMu.Lock()
	if m.tokens == nil {
		m.tokens = map[string]registryToken{}
	}
	m.tokens[key] = registryToken{token, time.Now().Add(life)}
	m.tokenMu.Unlock()
	return ask(token)
}

// registryToken asks a token service for a token to pull one repository,
// with no login. The service's address comes from the registry's reply and
// is reached like any other destination: over HTTPS, and never on a private
// address.
func (g *Gateway) registryToken(ctx context.Context, challenge, repo string) (string, time.Duration, error) {
	f := map[string]string{}
	for _, m := range updates.ChallengeField.FindAllStringSubmatch(challenge, -1) {
		f[m[1]] = m[2]
	}
	if !strings.HasPrefix(f["realm"], "https://") {
		return "", 0, errors.New("the registry names no token service reached over HTTPS")
	}
	if f["scope"] == "" {
		f["scope"] = "repository:" + repo + ":pull"
	}
	q := url.Values{"scope": {f["scope"]}}
	if f["service"] != "" {
		q.Set("service", f["service"])
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f["realm"]+"?"+q.Encode(), nil)
	if err != nil {
		return "", 0, err
	}
	resp, err := g.following.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", 0, fmt.Errorf("the token service answered %d", resp.StatusCode)
	}
	var t struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&t); err != nil {
		return "", 0, err
	}
	if t.Token == "" {
		t.Token = t.AccessToken
	}
	if t.Token == "" {
		return "", 0, errors.New("the token service returned no token")
	}
	// The token specification: a token with no stated life lasts 60
	// seconds. It is used for three quarters of its life.
	if t.ExpiresIn <= 0 {
		t.ExpiresIn = 60
	}
	return t.Token, time.Duration(t.ExpiresIn) * time.Second * 3 / 4, nil
}

// registryFailed answers a request the registry could not be asked.
func (g *Gateway) registryFailed(w http.ResponseWriter, err error) {
	if errors.Is(err, errRefused) {
		g.denied.Add(1)
		logs.Mark(w, "refused: the registry is private or not on the list of destinations")
		registryError(w, http.StatusForbidden, "DENIED", errRefused.Error())
		return
	}
	logs.Mark(w, "unreachable: "+err.Error())
	registryError(w, http.StatusBadGateway, "UNAVAILABLE", "the registry could not be reached: "+err.Error())
}

// registryRelay hands a registry's own answer to the client unkept.
func (g *Gateway) registryRelay(w http.ResponseWriter, resp *http.Response, note string) {
	defer resp.Body.Close()
	g.passed.Add(1)
	g.reg.passed.Add(1)
	logs.Mark(w, note)
	for k, v := range resp.Header {
		w.Header()[k] = v
	}
	w.Header().Set("X-Cache", "PASS")
	w.WriteHeader(resp.StatusCode)
	io.Copy(w, resp.Body)
}

// registryPass passes on a request that carries the client's own login.
func (g *Gateway) registryPass(w http.ResponseWriter, r *http.Request, name, repo, kind, ref string) {
	if kind == "blobs" {
		g.reg.blobAsks.Add(1)
	}
	req, err := http.NewRequestWithContext(r.Context(), r.Method, "https://"+g.reg.host(name)+"/v2/"+repo+"/"+kind+"/"+ref, nil)
	if err != nil {
		registryError(w, http.StatusBadRequest, "NAME_INVALID", "that is not the name of an image")
		return
	}
	for _, k := range []string{"Authorization", "Accept", "Range", "If-None-Match"} {
		if v := r.Header.Values(k); len(v) > 0 {
			req.Header[k] = v
		}
	}
	resp, err := g.following.Do(req)
	if err != nil {
		g.registryFailed(w, err)
		return
	}
	g.registryRelay(w, resp, "passed through with the client's own login, not kept: "+name)
}

// held opens a kept file and reports whether its contents still have the
// SHA-256 it is named by. One that does not is removed.
func (g *Gateway) held(file, hexsum string) (*os.File, int64) {
	f, err := os.Open(file)
	if err != nil {
		return nil, 0
	}
	sum := sha256.New()
	n, err := io.Copy(sum, f)
	if err == nil && hex.EncodeToString(sum.Sum(nil)) == hexsum {
		if _, err = f.Seek(0, io.SeekStart); err == nil {
			now := time.Now()
			os.Chtimes(file, now, now) // most recently used
			return f, n
		}
	}
	f.Close()
	os.Remove(file)
	g.reg.corrupt.Add(1)
	logs.Logf("warn", "A kept image file no longer matched its digest and was removed; it will be fetched again", "file", filepath.Base(file))
	return nil, 0
}

func (g *Gateway) registryHit(w http.ResponseWriter, n int64, note string) {
	g.hits.Add(1)
	g.saved.Add(n)
	g.reg.hits.Add(1)
	g.reg.saved.Add(n)
	logs.Mark(w, note)
	w.Header().Set("X-Cache", "HIT")
}

// registryBlob serves a layer or an image's configuration: from the cache
// when it is held and still whole, otherwise from the registry, keeping a
// copy once the copy has been checked against the digest it was asked by.
func (g *Gateway) registryBlob(w http.ResponseWriter, r *http.Request, name, repo, digest string) {
	keep := ociSHA256.MatchString(digest)
	file := filepath.Join(g.cache, "blob-sha256-"+strings.TrimPrefix(digest, "sha256:"))
	if keep {
		if f, n := g.held(file, digest[7:]); f != nil {
			defer f.Close()
			g.registryHit(w, n, "layer served from the cache: "+name)
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Docker-Content-Digest", digest)
			http.ServeContent(w, r, "", time.Time{}, f)
			return
		}
	}
	header := http.Header{}
	if v := r.Header.Get("Range"); v != "" {
		header.Set("Range", v)
	}
	g.reg.blobAsks.Add(1)
	resp, err := g.registryAsk(r.Context(), r.Method, name, repo, "blobs/"+digest, header)
	if err != nil {
		g.registryFailed(w, err)
		return
	}
	if !keep || r.Method != http.MethodGet || resp.StatusCode != http.StatusOK {
		g.registryRelay(w, resp, "layer passed through, not kept: "+name)
		return
	}
	defer resp.Body.Close()
	tmp, err := os.CreateTemp(g.cache, "incoming-*")
	if err != nil {
		g.registryRelay(w, resp, "layer passed through, the cache could not be written: "+name)
		return
	}
	g.misses.Add(1)
	g.reg.kept.Add(1)
	logs.Mark(w, "layer fetched and kept: "+name)
	if resp.ContentLength >= 0 {
		w.Header().Set("Content-Length", fmt.Sprint(resp.ContentLength))
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Docker-Content-Digest", digest)
	w.Header().Set("X-Cache", "MISS")
	sum := sha256.New()
	copyTo := &spare{w: tmp}
	_, err = io.Copy(io.MultiWriter(w, copyTo, sum), resp.Body)
	tmp.Close()
	// Kept only when it is what it was asked for by.
	if err == nil && copyTo.err == nil && hex.EncodeToString(sum.Sum(nil)) == digest[7:] && os.Rename(tmp.Name(), file) == nil {
		g.trim()
		return
	}
	os.Remove(tmp.Name())
	if err == nil && copyTo.err == nil {
		g.reg.corrupt.Add(1)
		logs.Logf("warn", "A layer from the registry did not match its digest and was not kept", "registry", name, "digest", digest)
	}
}

// spare writes a second copy of what a client is being sent. A copy that
// cannot be written, on a full disk for one, must not stop the client's.
type spare struct {
	w   io.Writer
	err error
}

func (s *spare) Write(p []byte) (int, error) {
	if s.err == nil {
		_, s.err = s.w.Write(p)
	}
	return len(p), nil
}

// manifestBody reads a manifest from a registry's answer, at most 8 MB of it.
func manifestBody(resp *http.Response) ([]byte, error) {
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20+1))
	if err == nil && len(b) > 8<<20 {
		err = errors.New("the registry sent a manifest larger than 8 MB")
	}
	return b, err
}

// registryManifest serves the description of an image. One asked for by
// digest never changes and is kept. One asked for by tag is checked with
// the registry every time, and comes from the cache only when the registry
// says the tag still points at what is held, or does not answer at all.
func (g *Gateway) registryManifest(w http.ResponseWriter, r *http.Request, name, repo, ref string) {
	m := &g.reg
	accept := http.Header{"Accept": r.Header.Values("Accept")}
	if len(accept["Accept"]) == 0 {
		accept.Set("Accept", updates.ManifestTypes)
	}
	digest, why := ref, "asked for by digest"
	var body []byte
	if !ociDigest.MatchString(ref) {
		tagFile := filepath.Join(g.cache, "tag-"+hostos.HashOf(name+"/"+repo+":"+ref))
		m.checks.Add(1)
		resp, err := g.registryAsk(r.Context(), http.MethodHead, name, repo, "manifests/"+ref, accept)
		switch {
		case errors.Is(err, errRefused):
			g.registryFailed(w, err)
			return
		case err != nil || resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests:
			// The registry did not answer the question. What the tag last
			// pointed at is served if it is held, and the log says so.
			reason := "the registry answered with an error"
			if err != nil {
				reason = "the registry could not be reached"
			} else if resp.StatusCode == http.StatusTooManyRequests {
				reason = "the registry said too many requests"
			}
			last, _ := os.ReadFile(tagFile)
			digest = string(last)
			f, n := (*os.File)(nil), int64(0)
			if ociSHA256.MatchString(digest) {
				f, n = g.held(filepath.Join(g.cache, "manifest-"+digest[7:]), digest[7:])
			}
			if f == nil {
				if err != nil {
					g.registryFailed(w, err)
				} else {
					g.registryRelay(w, resp, "passed through: "+reason+" and the tag is not held: "+name)
				}
				return
			}
			if err == nil {
				resp.Body.Close()
			}
			defer f.Close()
			body, _ = io.ReadAll(f)
			m.stale.Add(1)
			logs.Logf("warn", "A tag was served from the cache without the registry's word: "+reason, "registry", name, "image", repo+":"+ref, "digest", digest)
			g.registryHit(w, n, "manifest served from the cache, "+reason+": "+name)
			g.manifestOut(w, r, digest, body)
			return
		case resp.StatusCode != http.StatusOK:
			g.registryRelay(w, resp, "passed through: the registry answered "+fmt.Sprint(resp.StatusCode)+": "+name)
			return
		}
		resp.Body.Close()
		digest, why = resp.Header.Get("Docker-Content-Digest"), "the registry says the tag is unchanged"
		if !ociSHA256.MatchString(digest) {
			// A registry need not name the digest. The manifest is then
			// fetched by its tag and named by what it contains.
			resp, err := g.registryAsk(r.Context(), http.MethodGet, name, repo, "manifests/"+ref, accept)
			if err != nil {
				g.registryFailed(w, err)
				return
			}
			if resp.StatusCode != http.StatusOK {
				g.registryRelay(w, resp, "passed through: the registry answered "+fmt.Sprint(resp.StatusCode)+": "+name)
				return
			}
			kind := resp.Header.Get("Content-Type")
			if body, err = manifestBody(resp); err != nil {
				g.registryFailed(w, err)
				return
			}
			sum := sha256.Sum256(body)
			digest = "sha256:" + hex.EncodeToString(sum[:])
			g.manifestKeep(w, name, digest, kind, body)
		}
		os.WriteFile(tagFile, []byte(digest), 0o600)
	}
	if !ociSHA256.MatchString(digest) {
		// Named by a checksum the gateway does not keep by.
		resp, err := g.registryAsk(r.Context(), r.Method, name, repo, "manifests/"+digest, accept)
		if err != nil {
			g.registryFailed(w, err)
			return
		}
		g.registryRelay(w, resp, "manifest passed through, not kept: "+name)
		return
	}
	if body == nil {
		if f, n := g.held(filepath.Join(g.cache, "manifest-"+digest[7:]), digest[7:]); f != nil {
			body, _ = io.ReadAll(f)
			f.Close()
			g.registryHit(w, n, "manifest served from the cache, "+why+": "+name)
		}
	}
	if body == nil {
		resp, err := g.registryAsk(r.Context(), http.MethodGet, name, repo, "manifests/"+digest, accept)
		if err != nil {
			g.registryFailed(w, err)
			return
		}
		if resp.StatusCode != http.StatusOK {
			g.registryRelay(w, resp, "passed through: the registry answered "+fmt.Sprint(resp.StatusCode)+": "+name)
			return
		}
		kind := resp.Header.Get("Content-Type")
		if body, err = manifestBody(resp); err != nil {
			g.registryFailed(w, err)
			return
		}
		if sum := sha256.Sum256(body); hex.EncodeToString(sum[:]) != digest[7:] {
			m.corrupt.Add(1)
			logs.Mark(w, "refused: the registry's manifest did not match its digest: "+name)
			logs.Logf("warn", "A manifest from the registry did not match its digest and was not served", "registry", name, "digest", digest)
			registryError(w, http.StatusBadGateway, "DIGEST_INVALID", "the registry's answer did not match the digest asked for")
			return
		}
		g.manifestKeep(w, name, digest, kind, body)
	}
	g.manifestOut(w, r, digest, body)
}

// manifestType is the kind a manifest says it is.
func manifestType(body []byte) string {
	var doc struct {
		MediaType string `json:"mediaType"`
	}
	json.Unmarshal(body, &doc)
	return doc.MediaType
}

// manifestKeep keeps a manifest already checked against its digest. Its
// kind is served later from what the manifest says of itself, so one that
// does not say, or says otherwise than the registry did, is not kept.
func (g *Gateway) manifestKeep(w http.ResponseWriter, name, digest, kind string, body []byte) {
	kind, _, _ = strings.Cut(kind, ";")
	if said := manifestType(body); said == "" || said != strings.TrimSpace(kind) {
		g.passed.Add(1)
		g.reg.passed.Add(1)
		logs.Mark(w, "manifest passed through, not kept: "+name)
		w.Header().Set("X-Cache", "PASS")
		w.Header().Set("Content-Type", kind)
		return
	}
	g.misses.Add(1)
	g.reg.kept.Add(1)
	logs.Mark(w, "manifest fetched and kept: "+name)
	w.Header().Set("X-Cache", "MISS")
	tmp, err := os.CreateTemp(g.cache, "incoming-*")
	if err != nil {
		return
	}
	_, err = tmp.Write(body)
	tmp.Close()
	if err == nil && os.Rename(tmp.Name(), filepath.Join(g.cache, "manifest-"+digest[7:])) == nil {
		g.trim()
		return
	}
	os.Remove(tmp.Name())
}

func (g *Gateway) manifestOut(w http.ResponseWriter, r *http.Request, digest string, body []byte) {
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", manifestType(body))
	}
	w.Header().Set("Docker-Content-Digest", digest)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
}

// registryStatus adds the mirror's counts to the gateway's.
func (g *Gateway) registryStatus(out map[string]any) {
	m := &g.reg
	out["mirrored_registries"] = m.names
	out["mirror_served_from_cache"] = m.hits.Load()
	out["mirror_fetched_and_kept"] = m.kept.Load()
	out["mirror_passed_through"] = m.passed.Load()
	out["mirror_tag_checks"] = m.checks.Load()
	out["mirror_tags_served_unchecked"] = m.stale.Load()
	out["mirror_digest_mismatches"] = m.corrupt.Load()
	out["mirror_layer_requests_to_registries"] = m.blobAsks.Load()
	out["mirror_bytes_saved"] = m.saved.Load()
}
