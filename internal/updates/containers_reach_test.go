// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build !windows

package updates

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// certFiles writes a certificate authority and a client certificate made for
// this test, under the names Docker gives them.
func certFiles(t *testing.T, server *httptest.Server) string {
	t.Helper()
	dir := t.TempDir()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "host1"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	k, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, kind string, b []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: b}), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("ca.pem", "CERTIFICATE", server.Certificate().Raw)
	write("cert.pem", "CERTIFICATE", der)
	write("key.pem", "EC PRIVATE KEY", k)
	return dir
}

// engineAnswers is an engine that says what it is told to.
func engineAnswers(answers map[string]string, header http.Header) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if _, rest, ok := strings.Cut(strings.TrimPrefix(path, "/"), "/"); ok && strings.HasPrefix(path, "/v1.") {
			path = "/" + rest
		}
		body, ok := answers[path]
		if !ok {
			http.Error(w, `{"message":"no such page"}`, http.StatusNotFound)
			return
		}
		for k, v := range header {
			w.Header()[k] = v
		}
		fmt.Fprint(w, body)
	}
}

func TestAnEngineOverTLSAndTCP(t *testing.T) {
	s := httptest.NewTLSServer(engineAnswers(map[string]string{
		"/version": `{"ApiVersion":"1.52","Arch":"arm64"}`,
		"/info":    `{"Architecture":"aarch64","CgroupVersion":"2","RegistryConfig":{"Mirrors":["https://mirror.example.com/"]}}`,
		"/_ping":   "OK",
	}, http.Header{"Libpod-Api-Version": {"5.0.0"}}))
	defer s.Close()
	certs := certFiles(t, s)
	address := "tcp://" + strings.TrimPrefix(s.URL, "https://")
	d, err := NewEngine(context.Background(), address, EngineOptions{TLSVerify: true, CertPath: certs})
	if err != nil {
		t.Fatal(err)
	}
	if d.Ver != "1.52" || d.variant != "v8" || !d.podman || !d.cgroup2 || d.away || len(d.mirrors) != 1 {
		t.Errorf("read wrongly: %+v", d)
	}
	for what, c := range map[string]struct {
		address string
		o       EngineOptions
		says    string
	}{
		"no certificates":           {address, EngineOptions{TLSVerify: true, CertPath: t.TempDir()}, "certificate authority"},
		"in the clear to another":   {"tcp://192.0.2.1:2375", EngineOptions{}, "not be encrypted"},
		"an unknown way":            {"ssh://host1", EngineOptions{}, "begins with"},
		"a name and password in it": {"tcp://a:b@192.0.2.1", EngineOptions{}, "tcp://host:port"},
		"no version number":         {address, EngineOptions{TLSVerify: true, CertPath: certs, APIVersion: "new"}, "not an API version"},
		"a pipe on another system":  {"npipe:////./pipe/docker_engine", EngineOptions{}, "Windows"},
		"an unknown processor mode": {address, EngineOptions{CPUCopy: "some"}, "auto, full and none"},
	} {
		if _, err := NewEngine(context.Background(), c.address, c.o); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v", what, err)
		}
	}
	if d, err = NewEngine(context.Background(), address, EngineOptions{TLSVerify: true, CertPath: certs, APIVersion: "v1.44"}); err != nil || d.Ver != "1.44" {
		t.Errorf("a fixed version: %v %v", d, err)
	}
}

func TestWhatPodmanWouldNotTakeBack(t *testing.T) {
	for what, c := range map[string]struct {
		d    Docker
		host map[string]any
		want string
	}{
		"Docker keeps all":         {Docker{}, map[string]any{"NanoCpus": 1.5e9, "MemorySwappiness": 0.0}, `{"MemorySwappiness":0,"NanoCpus":1500000000}`},
		"Podman, limit as a quota": {Docker{podman: true, cgroup2: true}, map[string]any{"NanoCpus": 1.5e9, "MemorySwappiness": 0.0}, `{"CpuPeriod":100000,"CpuQuota":150000}`},
		"Podman with both":         {Docker{podman: true}, map[string]any{"NanoCpus": 1e9, "CpuPeriod": 100000.0, "CpuQuota": 100000.0, "MemorySwappiness": 60.0}, `{"CpuPeriod":100000,"CpuQuota":100000,"MemorySwappiness":60}`},
		"full":                     {Docker{podman: true, opts: EngineOptions{CPUCopy: "full"}}, map[string]any{"NanoCpus": 1e9}, `{"NanoCpus":1000000000}`},
		"none, and no swappiness":  {Docker{opts: EngineOptions{CPUCopy: "none", NoSwappiness: true}}, map[string]any{"NanoCpus": 1e9, "CpuShares": 2.0, "MemorySwappiness": 60.0, "Memory": 5.0}, `{"Memory":5}`},
	} {
		c.d.adaptHost(c.host)
		if got, _ := json.Marshal(c.host); string(got) != c.want {
			t.Errorf("%s: %s", what, got)
		}
	}
}

// useRegistries sets the registry settings for one test.
func useRegistries(t *testing.T, o RegistryOptions) {
	t.Helper()
	was := Registries
	SetRegistries(o)
	t.Cleanup(func() { SetRegistries(was) })
}

func TestARegistrysCertificateAndPlainHTTP(t *testing.T) {
	digest := "sha256:" + strings.Repeat("a", 64)
	answer := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Docker-Content-Digest", digest) })
	secure, plain := httptest.NewTLSServer(answer), httptest.NewServer(answer)
	defer secure.Close()
	defer plain.Close()
	at, open := strings.TrimPrefix(secure.URL, "https://"), strings.TrimPrefix(plain.URL, "http://")
	certs := t.TempDir()
	ask := func(host string) error {
		_, err := RemoteDigest(context.Background(), ParseRef(host+"/app:1"), nil)
		return err
	}
	useRegistries(t, RegistryOptions{CertsDir: certs})
	if ask(at) == nil || ask(open) == nil {
		t.Error("a certificate nobody vouches for, or plain HTTP, was taken without being asked for")
	}
	useRegistries(t, RegistryOptions{CertsDir: certs, Unverified: []string{at}, Plain: []string{open}})
	if err := errorsOf(ask(at), ask(open)); err != nil {
		t.Error(err)
	}
	if err := os.Mkdir(filepath.Join(certs, at), 0o700); err != nil {
		t.Fatal(err)
	}
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: secure.Certificate().Raw})
	if err := os.WriteFile(filepath.Join(certs, at, "ca.crt"), ca, 0o600); err != nil {
		t.Fatal(err)
	}
	useRegistries(t, RegistryOptions{CertsDir: certs})
	if err := ask(at); err != nil {
		t.Errorf("with its authority: %v", err)
	}
}

func errorsOf(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func TestGETWhereHEADIsNotAnswered(t *testing.T) {
	body := `{"schemaVersion":2}`
	gets := 0
	status := http.StatusMethodNotAllowed
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "HEAD" {
			w.WriteHeader(status)
			return
		}
		gets++
		fmt.Fprint(w, body)
	}))
	defer s.Close()
	host := strings.TrimPrefix(s.URL, "http://")
	useRegistries(t, RegistryOptions{Plain: []string{host}})
	got, err := RemoteDigest(context.Background(), ParseRef(host+"/app:1"), nil)
	if want := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(body))); err != nil || got != want {
		t.Errorf("%s %v", got, err)
	}
	// Too many requests and "not found" are answers: asking again with GET
	// would only use up more.
	for _, status = range []int{http.StatusTooManyRequests, http.StatusNotFound} {
		if _, err := RemoteDigest(context.Background(), ParseRef(host+"/app:1"), nil); err == nil || gets != 1 {
			t.Errorf("after %d: %v, %d GETs", status, err, gets)
		}
	}
}

func TestTheEnginesMirrorIsAskedFirst(t *testing.T) {
	digest := "sha256:" + strings.Repeat("b", 64)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/library/nginx/manifests/1" || r.Header.Get("Authorization") != "" {
			t.Errorf("asked %s with %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		w.Header().Set("Docker-Content-Digest", digest)
	}))
	defer s.Close()
	d := &Docker{}
	u, err := url.Parse(s.URL)
	if err != nil {
		t.Fatal(err)
	}
	d.mirrors = []*url.URL{u}
	t.Setenv("DOCKER_CONFIG", t.TempDir())
	got, err := d.RemoteDigest(context.Background(), ParseRef("nginx:1"), &Cred{User: "a", Pass: "b"})
	if err != nil || got != digest {
		t.Errorf("%s %v", got, err)
	}
}

func TestWhereALoginComesFrom(t *testing.T) {
	dir, bin := t.TempDir(), t.TempDir()
	t.Setenv("DOCKER_CONFIG", dir)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	helper := `#!/bin/sh
read server
case "$server" in
registry.example.com) echo '{"ServerURL":"registry.example.com","Username":"u1","Secret":"s1"}';;
https://index.docker.io/v1/) echo '{"Username":"<token>","Secret":"t1"}';;
*) echo "credentials not found in native keychain"; exit 1;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "docker-credential-fixture"), []byte(helper), 0o700); err != nil {
		t.Fatal(err)
	}
	config := `{"credsStore":"fixture","credHelpers":{"bad.example.com":"../../bin/sh"},
"auths":{"other.example.com":{"auth":"dTI6czI="},"token.example.com":{"identitytoken":"t2"}}}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	useRegistries(t, RegistryOptions{User: "u0", Password: "s0", LoginHost: "mine.example.com"})
	for host, want := range map[string]*Cred{
		"registry.example.com": {User: "u1", Pass: "s1"},
		"docker.io":            {Identity: "t1"},
		"other.example.com":    {User: "u2", Pass: "s2"},
		"token.example.com":    {Identity: "t2"},
		"mine.example.com":     {User: "u0", Pass: "s0"},
		"bad.example.com":      nil,
		"none.example.com":     nil,
	} {
		got := LoadCred(host)
		if (got == nil) != (want == nil) || got != nil && *got != *want {
			t.Errorf("%s: %+v", host, got)
		}
	}
}

func TestAnIdentityTokenIsExchanged(t *testing.T) {
	digest := "sha256:" + strings.Repeat("c", 64)
	var s *httptest.Server
	s = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token":
			if r.Method != "POST" || r.FormValue("grant_type") != "refresh_token" || r.FormValue("refresh_token") != "t1" {
				t.Errorf("the token was asked for as %s %v", r.Method, r.Form)
			}
			fmt.Fprint(w, `{"access_token":"a1"}`)
		case r.Header.Get("Authorization") == "Bearer a1":
			w.Header().Set("Docker-Content-Digest", digest)
		default:
			w.Header().Set("WWW-Authenticate", `Bearer realm="`+s.URL+`/token",service="host1"`)
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	defer s.Close()
	host := strings.TrimPrefix(s.URL, "https://")
	useRegistries(t, RegistryOptions{Unverified: []string{host}})
	got, err := RemoteDigest(context.Background(), ParseRef(host+"/app:1"), &Cred{Identity: "t1"})
	if err != nil || got != digest {
		t.Errorf("%s %v", got, err)
	}
}

func TestThePlatformAsDockerChoosesIt(t *testing.T) {
	of := func(digest, arch, variant string) offered {
		return offered{digest, platform{"linux", arch, variant}}
	}
	list := []offered{of("five", "arm", "v5"), of("seven", "arm", "v7"), of("six", "arm", "v6"), of("eight", "arm64", ""), of("x", "amd64", "")}
	for want, p := range map[string]platform{
		"seven": {"linux", "arm", "v7"},
		"six":   {"linux", "arm", "v6"},
		"five":  {"linux", "arm", ""},
		"eight": {"linux", "arm64", "v8"},
		"x":     {"linux", "amd64", ""},
		"":      {"linux", "s390x", ""},
	} {
		if got := pickPlatform(list, p); got != want {
			t.Errorf("%+v: %q", p, got)
		}
	}
}

func TestAges(t *testing.T) {
	for in, want := range map[string]time.Duration{"": 0, "0": 0, "24h": 24 * time.Hour, "3d": 72 * time.Hour, "1w12h": 180 * time.Hour, "1M": 720 * time.Hour, "90m": 90 * time.Minute} {
		if got, err := ParseAge(in); err != nil || got != want {
			t.Errorf("%q: %v %v", in, got, err)
		}
	}
	for _, in := range []string{"3", "d", "3days", "-1h", "1y", "999999w"} {
		if _, err := ParseAge(in); err == nil {
			t.Errorf("%q was taken", in)
		}
	}
}

func TestAYoungImageWaits(t *testing.T) {
	config := "sha256:" + strings.Repeat("d", 64)
	created := ""
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/blobs/") {
			fmt.Fprintf(w, `{"architecture":"amd64","created":%q}`, created)
			return
		}
		fmt.Fprintf(w, `{"config":{"digest":%q}}`, config)
	}))
	defer s.Close()
	host := strings.TrimPrefix(s.URL, "http://")
	useRegistries(t, RegistryOptions{Plain: []string{host}})
	d := &Docker{arch: "amd64"}
	at := func(ago time.Duration) string { return time.Now().Add(-ago).Format(time.RFC3339Nano) }
	for what, c := range map[string]struct {
		created string
		labels  map[string]string
		says    string
	}{
		"young":                 {at(time.Hour), nil, "waits until"},
		"old enough":            {at(96 * time.Hour), nil, ""},
		"no date":               {"", nil, "cannot be read"},
		"made in the future":    {at(-time.Hour), nil, ""},
		"its label says none":   {at(time.Hour), map[string]string{"patchbreech.min-age": "0"}, ""},
		"the fork's label":      {at(96 * time.Hour), map[string]string{watchtowerPrefix + "cooldown-delay": "1w"}, "7 days"},
		"a label that is wrong": {at(time.Hour), map[string]string{"patchbreech.min-age": "soon"}, "3 days"},
	} {
		created = c.created
		got := d.waiting(context.Background(), ParseRef(host+"/app:1"), nil, c.labels, 72*time.Hour)
		if (got == "") != (c.says == "") || !strings.Contains(got, c.says) {
			t.Errorf("%s: %q", what, got)
		}
	}
}

func TestDiskLimits(t *testing.T) {
	for _, c := range []struct {
		most, warn string
		want       DiskLimits
		bad        bool
	}{
		{"40GB", "80%", DiskLimits{40e9, 32e9}, false},
		{"", "20GiB", DiskLimits{0, 20 << 30}, false},
		{"1000", "", DiskLimits{1000, 0}, false},
		{"1.5TB", "", DiskLimits{15e11, 0}, false},
		{"", "80%", DiskLimits{}, true},
		{"10GB", "10GB", DiskLimits{}, true},
		{"lots", "", DiskLimits{}, true},
		{"-1GB", "", DiskLimits{}, true},
	} {
		got, err := ParseDiskLimits(c.most, c.warn)
		if (err != nil) != c.bad || !c.bad && got != c.want {
			t.Errorf("%q %q: %+v %v", c.most, c.warn, got, err)
		}
	}
	for answer, full := range map[string]bool{
		`{"LayersSize":500}`:                false,
		`{"LayersSize":1000}`:               true,
		`{"ImageUsage":{"TotalSize":2000}}`: true,
		`{"ImageUsage":{"TotalSize":1}}`:    false,
		`{}`:                                true,
	} {
		sock := engineSocket(t)
		l, err := net.Listen("unix", sock)
		if err != nil {
			t.Fatal(err)
		}
		s := &httptest.Server{Listener: l, Config: &http.Server{Handler: engineAnswers(map[string]string{"/version": `{"ApiVersion":"1.52"}`, "/system/df": answer}, nil)}}
		s.Start()
		d, err := NewEngine(context.Background(), sock, EngineOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if err := d.DiskAllows(context.Background(), DiskLimits{Max: 1000}); (err != nil) != full {
			t.Errorf("%s: %v", answer, err)
		}
		s.Close()
	}
}

func TestAnEngineElsewhereHasNoComposeFileHere(t *testing.T) {
	if _, err := composeRun(context.Background(), "tcp://192.0.2.1:2376", "config"); err != errComposeAway {
		t.Error(err)
	}
}
