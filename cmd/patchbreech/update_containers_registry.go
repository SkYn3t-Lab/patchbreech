// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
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

var registryHTTP = &http.Client{Timeout: 30 * time.Second}

var challengeField = regexp.MustCompile(`(\w+)="([^"]*)"`)

const manifestTypes = "application/vnd.oci.image.index.v1+json, " +
	"application/vnd.docker.distribution.manifest.list.v2+json, " +
	"application/vnd.oci.image.manifest.v1+json, " +
	"application/vnd.docker.distribution.manifest.v2+json"

// RemoteDigest asks the registry which digest a tag points at, without
// downloading the image.
func RemoteDigest(ctx context.Context, r Ref, cred *Cred) (string, error) {
	host := r.Registry
	if host == "docker.io" {
		host = "registry-1.docker.io"
	}
	u := "https://" + host + "/v2/" + r.Repo + "/manifests/" + r.Tag
	head := func(auth string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, "HEAD", u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", manifestTypes)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		return registryHTTP.Do(req)
	}
	resp, err := head("")
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		challenge := resp.Header.Get("WWW-Authenticate")
		auth := ""
		switch {
		case strings.HasPrefix(challenge, "Bearer "):
			token, err := fetchToken(ctx, challenge, r, cred)
			if err != nil {
				return "", err
			}
			auth = "Bearer " + token
		case strings.HasPrefix(challenge, "Basic ") && cred != nil:
			auth = "Basic " + base64.StdEncoding.EncodeToString([]byte(cred.User+":"+cred.Pass))
		default:
			return "", fmt.Errorf("registry %s refused the request and offered no usable login", host)
		}
		if resp, err = head(auth); err != nil {
			return "", err
		}
		resp.Body.Close()
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("registry %s answered %d for %s:%s", host, resp.StatusCode, r.Repo, r.Tag)
	}
	digest := resp.Header.Get("Docker-Content-Digest")
	if digest == "" {
		return "", fmt.Errorf("registry %s sent no digest for %s:%s", host, r.Repo, r.Tag)
	}
	return digest, nil
}

func fetchToken(ctx context.Context, challenge string, r Ref, cred *Cred) (string, error) {
	f := map[string]string{}
	for _, m := range challengeField.FindAllStringSubmatch(challenge, -1) {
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
	resp, err := registryHTTP.Do(req)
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
