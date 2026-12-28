// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"encoding/base64"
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
	"time"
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

// Cred is a registry login read from the Docker client configuration.
type Cred struct{ User, Pass string }

// LoadCred returns the stored login for a registry, or nil when there is
// none. Credential helpers are not consulted.
func LoadCred(registry string) *Cred {
	dir := os.Getenv("DOCKER_CONFIG")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".docker")
	}
	b, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		return nil
	}
	var cfg struct {
		Auths map[string]struct {
			Auth string `json:"auth"`
		} `json:"auths"`
	}
	if json.Unmarshal(b, &cfg) != nil {
		return nil
	}
	for key, a := range cfg.Auths {
		host := strings.TrimPrefix(strings.TrimPrefix(key, "https://"), "http://")
		host, _, _ = strings.Cut(host, "/")
		if host == "index.docker.io" {
			host = "docker.io"
		}
		if host != registry {
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(a.Auth)
		if err != nil {
			return nil
		}
		if user, pass, ok := strings.Cut(string(raw), ":"); ok {
			return &Cred{user, pass}
		}
	}
	return nil
}

var RegistryHTTP = &http.Client{Timeout: 30 * time.Second}

var ChallengeField = regexp.MustCompile(`(\w+)="([^"]*)"`)

const ManifestTypes = "application/vnd.oci.image.index.v1+json, " +
	"application/vnd.docker.distribution.manifest.list.v2+json, " +
	"application/vnd.oci.image.manifest.v1+json, " +
	"application/vnd.docker.distribution.manifest.v2+json"

// ask sends one request to an image's registry, and once more with the
// login the registry asks for. The answer is a 200, or an error.
func (r Ref) ask(ctx context.Context, cred *Cred, method, path, accept string) (*http.Response, error) {
	host := r.Registry
	if host == "docker.io" {
		host = "registry-1.docker.io"
	}
	send := func(auth string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, method, "https://"+host+path, nil)
		if err != nil {
			return nil, err
		}
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		return RegistryHTTP.Do(req)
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
		case strings.HasPrefix(challenge, "Basic ") && cred != nil:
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
// downloading the image.
func RemoteDigest(ctx context.Context, r Ref, cred *Cred) (string, error) {
	resp, err := r.ask(ctx, cred, "HEAD", "/v2/"+r.Repo+"/manifests/"+r.Tag, ManifestTypes)
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	digest := resp.Header.Get("Docker-Content-Digest")
	if digest == "" {
		return "", fmt.Errorf("registry %s sent no digest for %s:%s", resp.Request.URL.Host, r.Repo, r.Tag)
	}
	return digest, nil
}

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
	Config map[string]any
	Layers []string
}

// remoteImage is RemoteConfig with the layers.
func remoteImage(ctx context.Context, r Ref, cred *Cred, arch string) (*registryImage, error) {
	var m struct {
		Manifests []struct {
			Digest   string `json:"digest"`
			Platform struct {
				OS           string `json:"os"`
				Architecture string `json:"architecture"`
			} `json:"platform"`
		} `json:"manifests"`
		Config struct {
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
		at := ""
		for _, p := range m.Manifests {
			if p.Platform.OS == "linux" && p.Platform.Architecture == arch {
				at = p.Digest
				break
			}
		}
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
		Config       map[string]any `json:"config"`
		RootFS       struct {
			Layers []string `json:"diff_ids"`
		} `json:"rootfs"`
	}
	if err := read("/v2/"+r.Repo+"/blobs/"+m.Config.Digest, "", &image); err != nil {
		return nil, err
	}
	if image.Architecture != arch {
		return nil, nil
	}
	if image.Config == nil {
		image.Config = map[string]any{}
	}
	return &registryImage{image.Config, image.RootFS.Layers}, nil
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
	q := url.Values{"scope": {f["scope"]}}
	if f["service"] != "" {
		q.Set("service", f["service"])
	}
	req, err := http.NewRequestWithContext(ctx, "GET", f["realm"]+"?"+q.Encode(), nil)
	if err != nil {
		return "", err
	}
	// The token service address comes from the registry's own reply, so a
	// login is only ever sent to it over TLS.
	if cred != nil && strings.HasPrefix(f["realm"], "https://") {
		req.SetBasicAuth(cred.User, cred.Pass)
	}
	resp, err := RegistryHTTP.Do(req)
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
