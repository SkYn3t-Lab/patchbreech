// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// Ref is an image reference split into its parts.
type Ref struct {
	Registry, Repo, Tag, Digest string
}

func ParseRef(s string) Ref {
	var r Ref
	if i := strings.Index(s, "@"); i >= 0 {
		r.Digest = s[i+1:]
		s = s[:i]
	}
	if i := strings.LastIndex(s, ":"); i > strings.LastIndex(s, "/") {
		r.Tag = s[i+1:]
		s = s[:i]
	}
	first, rest, ok := strings.Cut(s, "/")
	if ok && (strings.ContainsAny(first, ".:") || first == "localhost") {
		r.Registry, r.Repo = first, rest
	} else {
		r.Registry, r.Repo = "docker.io", s
		if !ok {
			r.Repo = "library/" + s
		}
	}
	if r.Registry == "index.docker.io" || r.Registry == "registry-1.docker.io" {
		r.Registry = "docker.io"
	}
	if r.Tag == "" && r.Digest == "" {
		r.Tag = "latest"
	}
	return r
}

// Familiar is the repository name as the engine wants it for a pull.
func (r Ref) Familiar() string {
	if r.Registry == "docker.io" {
		return r.Repo
	}
	return r.Registry + "/" + r.Repo
}

// Cred is a registry login: a user name and password, or the identity
// token a credential helper or "docker login" keeps instead.
type Cred struct{ User, Pass, Identity string }

// RegistryOptions is how registries are reached.
type RegistryOptions struct {
	// User and Password are one login, read from files, for LoginHost alone.
	User, Password, LoginHost string
	// CertsDir holds a folder per registry, as Docker's certs.d does.
	CertsDir string
	// TLSMin is the least TLS version, 1.2 when zero.
	TLSMin uint16
	// Unverified and Plain name, one by one, the registries (host or
	// host:port) whose certificate is not checked and which speak HTTP.
	Unverified, Plain []string
	// WarnHead is "auto", "always" or "never": when a refused HEAD request
	// is worth a warning.
	WarnHead string
}

// Registries is how this process reaches registries.
var Registries = RegistryOptions{CertsDir: "/etc/docker/certs.d", LoginHost: "docker.io"}

// SetRegistries replaces the settings and forgets the clients made of them.
func SetRegistries(o RegistryOptions) {
	if o.LoginHost == "" || o.LoginHost == "index.docker.io" || o.LoginHost == "registry-1.docker.io" {
		o.LoginHost = "docker.io"
	}
	Registries = o
	registryClients.Clear()
}

var RegistryHTTP = &http.Client{Timeout: 30 * time.Second}

// registryClients keeps one client for each registry with TLS of its own.
var registryClients sync.Map

// clientFor is RegistryHTTP, or a copy of it (its proxy included) with the
// TLS settings of this host. Docker's layout is used: every *.crt in the
// folder named for the host is an authority, and a *.cert with its *.key a
// client certificate (Docker, "Verify repository client with certificates").
func clientFor(host string) (*http.Client, error) {
	if c, ok := registryClients.Load(host); ok {
		return c.(*http.Client), nil
	}
	var cas, certs []string
	if Registries.CertsDir != "" {
		// Windows cannot have a colon in a folder's name, so it is left out.
		for _, name := range []string{host, strings.ReplaceAll(host, ":", "")} {
			dir := filepath.Join(Registries.CertsDir, name)
			entries, err := os.ReadDir(dir)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("the certificates of %s cannot be read: %w", host, err)
			}
			for _, e := range entries {
				switch filepath.Ext(e.Name()) {
				case ".crt":
					cas = append(cas, filepath.Join(dir, e.Name()))
				case ".cert":
					certs = append(certs, filepath.Join(dir, e.Name()))
				}
			}
			break
		}
	}
	unverified := slices.Contains(Registries.Unverified, host)
	if len(cas) == 0 && len(certs) == 0 && !unverified && Registries.TLSMin == 0 {
		return RegistryHTTP, nil
	}
	base, ok := RegistryHTTP.Transport.(*http.Transport)
	if !ok {
		base = http.DefaultTransport.(*http.Transport)
	}
	t := base.Clone()
	cfg := t.TLSClientConfig
	if cfg == nil {
		cfg = &tls.Config{}
	}
	cfg.MinVersion = Registries.TLSMin
	if cfg.MinVersion == 0 {
		cfg.MinVersion = tls.VersionTLS12
	}
	cfg.InsecureSkipVerify = unverified
	if len(cas) > 0 {
		pool, err := x509.SystemCertPool()
		if err != nil {
			pool = x509.NewCertPool()
		}
		for _, file := range cas {
			pem, err := os.ReadFile(file)
			if err != nil {
				return nil, fmt.Errorf("the certificate authority of %s cannot be read: %w", host, err)
			}
			if !pool.AppendCertsFromPEM(pem) {
				return nil, fmt.Errorf("%s holds no certificate in PEM form", file)
			}
		}
		cfg.RootCAs = pool
	}
	for _, file := range certs {
		pair, err := tls.LoadX509KeyPair(file, strings.TrimSuffix(file, ".cert")+".key")
		if err != nil {
			return nil, fmt.Errorf("the client certificate %s and its key cannot be used: %w", file, err)
		}
		cfg.Certificates = append(cfg.Certificates, pair)
	}
	t.TLSClientConfig = cfg
	c := &http.Client{Timeout: RegistryHTTP.Timeout, Transport: t}
	registryClients.Store(host, c)
	return c, nil
}

var ChallengeField = regexp.MustCompile(`(\w+)="([^"]*)"`)

const ManifestTypes = "application/vnd.oci.image.index.v1+json, " +
	"application/vnd.docker.distribution.manifest.list.v2+json, " +
	"application/vnd.oci.image.manifest.v1+json, " +
	"application/vnd.docker.distribution.manifest.v2+json"

// ask sends one request to an image's registry, and once more with the
// login the registry asks for. The answer is a 200, or an error.
func (r Ref) ask(ctx context.Context, cred *Cred, method, path, accept string) (*http.Response, error) {
	// Registry carries "http://" in front only for a mirror the engine
	// itself names so.
	host, plain := strings.CutPrefix(r.Registry, "http://")
	r.Registry = host
	if host == "docker.io" {
		host = "registry-1.docker.io"
	}
	scheme, named := "https://", slices.Contains(Registries.Plain, r.Registry)
	if named || plain {
		scheme = "http://"
	}
	// A login goes in the clear only to a registry the person named.
	if plain && !named {
		cred = nil
	}
	client, err := clientFor(r.Registry)
	if err != nil {
		return nil, err
	}
	send := func(auth string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, method, scheme+host+path, nil)
		if err != nil {
			return nil, err
		}
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		return client.Do(req)
	}
	resp, err := send("")
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		resp.Body.Close()
		challenge := resp.Header.Get("WWW-Authenticate")
		auth := ""
		switch {
		case strings.HasPrefix(challenge, "Bearer "):
			token, err := fetchToken(ctx, challenge, r, cred)
			if err != nil {
				return nil, err
			}
			auth = "Bearer " + token
		case strings.HasPrefix(challenge, "Basic ") && cred != nil && cred.Identity == "":
			auth = "Basic " + base64.StdEncoding.EncodeToString([]byte(cred.User+":"+cred.Pass))
		default:
			return nil, fmt.Errorf("registry %s refused the request and offered no usable login", host)
		}
		if resp, err = send(auth); err != nil {
			return nil, err
		}
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, &registryNo{host, resp.StatusCode, r.Repo + ":" + r.Tag}
	}
	return resp, nil
}

// registryNo is an answer of a registry that was not a yes.
type registryNo struct {
	host   string
	status int
	image  string
}

func (e *registryNo) Error() string {
	return fmt.Sprintf("registry %s answered %d for %s", e.host, e.status, e.image)
}

// nowhere reports whether a registry said that it does not have an image,
// or does not say so without a sign-in: many give one answer to both.
func nowhere(err error) bool {
	var no *registryNo
	return errors.As(err, &no) && (no.status == http.StatusUnauthorized || no.status == http.StatusForbidden || no.status == http.StatusNotFound)
}

// RemoteDigest asks the registry which digest a tag points at, without
// downloading the image: by a HEAD request, which costs nothing of a
// registry's allowance, and by a GET where that is not answered.
func RemoteDigest(ctx context.Context, r Ref, cred *Cred) (string, error) {
	path := "/v2/" + r.Repo + "/manifests/" + r.Tag
	resp, err := r.ask(ctx, cred, "HEAD", path, ManifestTypes)
	if err == nil {
		resp.Body.Close()
		if digest := resp.Header.Get("Docker-Content-Digest"); digestShape.MatchString(digest) {
			return digest, nil
		}
		err = fmt.Errorf("registry %s sent no digest for %s:%s", resp.Request.URL.Host, r.Repo, r.Tag)
	}
	var no *registryNo
	if nowhere(err) || errors.As(err, &no) && no.status == http.StatusTooManyRequests || ctx.Err() != nil {
		return "", err
	}
	level := "debug"
	// Docker Hub and GitHub's registry are known to answer HEAD.
	if Registries.WarnHead == "always" || Registries.WarnHead != "never" && (r.Registry == "docker.io" || r.Registry == "ghcr.io") {
		level = "warn"
	}
	logs.Logf(level, "A HEAD request for "+r.Familiar()+":"+r.Tag+" was not answered ("+err.Error()+"); asking with GET, which counts against a registry's allowance")
	if resp, err = r.ask(ctx, cred, "GET", path, ManifestTypes); err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, manifestMost+1))
	if err != nil {
		return "", err
	}
	if len(body) > manifestMost {
		return "", fmt.Errorf("the manifest of %s:%s is larger than a manifest may be", r.Repo, r.Tag)
	}
	if digest := resp.Header.Get("Docker-Content-Digest"); digestShape.MatchString(digest) {
		return digest, nil
	}
	// A digest is the hash of the manifest's bytes (OCI distribution
	// specification, "Pulling manifests").
	return fmt.Sprintf("sha256:%x", sha256.Sum256(body)), nil
}

// manifestMost is the size the OCI distribution specification has a registry
// accept at least.
const manifestMost = 4 << 20

// tagPages is how many pages of tags are read, of up to a thousand each. A
// list that is longer is an error: its newest tag could be on the rest.
const tagPages = 100

var nextPage = regexp.MustCompile(`<([^>]+)>\s*;\s*rel="?next"?`)

// RemoteTags lists every tag of an image.
func RemoteTags(ctx context.Context, r Ref, cred *Cred) ([]string, error) {
	var all []string
	path := "/v2/" + r.Repo + "/tags/list?n=1000"
	for range tagPages {
		resp, err := r.ask(ctx, cred, "GET", path, "")
		if err != nil {
			return nil, err
		}
		var page struct {
			Tags []string `json:"tags"`
		}
		err = json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&page)
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("the list of tags of %s was not understood: %w", r.Repo, err)
		}
		all = append(all, page.Tags...)
		m := nextPage.FindStringSubmatch(resp.Header.Get("Link"))
		if m == nil {
			return all, nil
		}
		// Only the path is taken: the login goes to this registry alone.
		u, err := url.Parse(m[1])
		if err != nil || !strings.HasPrefix(u.Path, "/v2/") {
			return nil, fmt.Errorf("the list of tags of %s goes on at an address that is not the registry's", r.Repo)
		}
		path = u.RequestURI()
	}
	return nil, fmt.Errorf("%s has more tags than are read (%d pages)", r.Repo, tagPages)
}

// RemoteConfig reads the settings of the image a tag points at, for one
// architecture, without downloading its layers. Nothing and no error is an
// image that is not made for that architecture.
func RemoteConfig(ctx context.Context, r Ref, cred *Cred, arch string) (map[string]any, error) {
	image, err := remoteImage(ctx, r, cred, arch)
	if image == nil {
		return nil, err
	}
	return image.Config, err
}

// registryImage is what a registry says of an image: its settings, and its
// layers by the sums of what is in them, as an engine names them too.
type registryImage struct {
	Config  map[string]any
	Layers  []string
	Created string
}

// platform is what an image must be made for to run on an engine.
type platform struct {
	OS           string `json:"os"`
	Architecture string `json:"architecture"`
	Variant      string `json:"variant"`
}

type offered struct {
	Digest   string   `json:"digest"`
	Platform platform `json:"platform"`
}

// pickPlatform chooses from a list of images the one Docker takes: the same
// system and architecture, and of the variants the engine's own, or else the
// newest one older than it. With no variant known the first is taken.
func pickPlatform(list []offered, want platform) string {
	best, rank := "", ""
	for _, m := range list {
		p := m.Platform
		if p.OS != want.OS || p.Architecture != want.Architecture {
			continue
		}
		v := p.Variant
		if v == "" && p.Architecture == "arm64" {
			v = "v8"
		}
		switch {
		case want.Variant == "" || v == want.Variant:
			return m.Digest
		case v < want.Variant && (best == "" || v > rank):
			best, rank = m.Digest, v
		}
	}
	return best
}

// remoteImage is RemoteConfig with the layers.
func remoteImage(ctx context.Context, r Ref, cred *Cred, arch string) (*registryImage, error) {
	return remoteImageFor(ctx, r, cred, platform{OS: "linux", Architecture: arch})
}

func remoteImageFor(ctx context.Context, r Ref, cred *Cred, want platform) (*registryImage, error) {
	var m struct {
		Manifests []offered `json:"manifests"`
		Config    struct {
			Digest string `json:"digest"`
		} `json:"config"`
	}
	read := func(path, accept string, into any) error {
		resp, err := r.ask(ctx, cred, "GET", path, accept)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		return json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(into)
	}
	manifests := "/v2/" + r.Repo + "/manifests/"
	if err := read(manifests+r.Tag, ManifestTypes, &m); err != nil {
		return nil, err
	}
	if m.Config.Digest == "" {
		at := pickPlatform(m.Manifests, want)
		if at == "" {
			return nil, nil
		}
		if !digestShape.MatchString(at) {
			return nil, fmt.Errorf("the registry's list of images for %s:%s was not understood", r.Repo, r.Tag)
		}
		if err := read(manifests+at, ManifestTypes, &m); err != nil {
			return nil, err
		}
	}
	if !digestShape.MatchString(m.Config.Digest) {
		return nil, fmt.Errorf("the registry did not say where the settings of %s:%s are", r.Repo, r.Tag)
	}
	var image struct {
		Architecture string         `json:"architecture"`
		Created      string         `json:"created"`
		Config       map[string]any `json:"config"`
		RootFS       struct {
			Layers []string `json:"diff_ids"`
		} `json:"rootfs"`
	}
	if err := read("/v2/"+r.Repo+"/blobs/"+m.Config.Digest, "", &image); err != nil {
		return nil, err
	}
	if image.Architecture != want.Architecture {
		return nil, nil
	}
	if image.Config == nil {
		image.Config = map[string]any{}
	}
	return &registryImage{image.Config, image.RootFS.Layers, image.Created}, nil
}

var digestShape = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

func fetchToken(ctx context.Context, challenge string, r Ref, cred *Cred) (string, error) {
	f := map[string]string{}
	for _, m := range ChallengeField.FindAllStringSubmatch(challenge, -1) {
		f[m[1]] = m[2]
	}
	if f["realm"] == "" {
		return "", fmt.Errorf("registry login challenge names no token service")
	}
	if f["scope"] == "" {
		f["scope"] = "repository:" + r.Repo + ":pull"
	}
	realm, err := url.Parse(f["realm"])
	if err != nil || realm.Host == "" {
		return "", fmt.Errorf("registry login challenge names a token service that is no address")
	}
	q := url.Values{"scope": {f["scope"]}}
	if f["service"] != "" {
		q.Set("service", f["service"])
	}
	// The token service address comes from the registry's own reply, so a
	// login is only ever sent to it over TLS.
	secure := realm.Scheme == "https"
	var req *http.Request
	if cred != nil && cred.Identity != "" && secure {
		// An identity token is exchanged by the OAuth2 form of the same
		// service (CNCF Distribution, "Oauth2 Token Authentication").
		q.Set("grant_type", "refresh_token")
		q.Set("refresh_token", cred.Identity)
		q.Set("client_id", "patchbreech")
		if req, err = http.NewRequestWithContext(ctx, "POST", f["realm"], strings.NewReader(q.Encode())); err != nil {
			return "", err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	} else {
		if req, err = http.NewRequestWithContext(ctx, "GET", f["realm"]+"?"+q.Encode(), nil); err != nil {
			return "", err
		}
		if cred != nil && cred.Identity == "" && secure {
			req.SetBasicAuth(cred.User, cred.Pass)
		}
	}
	host := realm.Host
	if host == "auth.docker.io" {
		host = "docker.io"
	}
	client, err := clientFor(host)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("token service answered %d", resp.StatusCode)
	}
	var t struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&t); err != nil {
		return "", err
	}
	if t.Token == "" {
		t.Token = t.AccessToken
	}
	if t.Token == "" {
		return "", fmt.Errorf("token service returned no token")
	}
	return t.Token, nil
}
