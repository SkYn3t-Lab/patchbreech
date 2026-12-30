// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/environ"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// Docker talks to the Engine API directly, over a unix socket, a named
// pipe or TCP, so the binary carries no client library and negotiates the
// API version itself.
type Docker struct {
	hc   *http.Client
	sock string // the address as it was given
	base string // what a request's path follows
	Ver  string
	arch string
	// variant is the processor's variant ("v7"), where the engine tells it.
	variant string
	// away is an engine on another machine, whose files are not this one's.
	away            bool
	podman, cgroup2 bool
	libpod          string     // the version of Podman's own API
	mirrors         []*url.URL // the engine's mirrors of Docker Hub
	opts            EngineOptions
	drivers         map[string]string
}

// EngineOptions is how an engine is reached and how a container is made
// again on it.
type EngineOptions struct {
	APIVersion string // a fixed API version, or negotiated when empty
	TLSVerify  bool
	CertPath   string // the folder with ca.pem, cert.pem and key.pem
	Insecure   bool   // allow TCP in the clear to another machine
	// CPUCopy is "auto", "full" or "none": which processor limits are
	// carried over to the new container.
	CPUCopy      string
	NoSwappiness bool // leave the memory swappiness unset
}

// EngineFromEnv reads DOCKER_API_VERSION, DOCKER_TLS_VERIFY and
// DOCKER_CERT_PATH as Docker's own client does: any value of the second
// turns verification on, and the certificates are then looked for in the
// client's folder unless the third names another (Docker, "Protect the
// Docker daemon socket").
func EngineFromEnv() EngineOptions {
	o := EngineOptions{
		APIVersion:   os.Getenv("DOCKER_API_VERSION"),
		TLSVerify:    os.Getenv("DOCKER_TLS_VERIFY") != "",
		CertPath:     os.Getenv("DOCKER_CERT_PATH"),
		Insecure:     environ.Bool("INSECURE_ENGINE"),
		CPUCopy:      environ.Get("CPU_COPY_MODE", "auto"),
		NoSwappiness: environ.Bool("DISABLE_MEMORY_SWAPPINESS"),
	}
	if o.CertPath == "" {
		o.CertPath = dockerConfigDir()
	}
	return o
}

type apiError struct {
	Status  int
	Message string
}

func (e *apiError) Error() string { return fmt.Sprintf("engine %d: %s", e.Status, e.Message) }

// Summary is one row of the container list.
type Summary struct {
	ID         string `json:"Id"`
	Names      []string
	Image      string // the name it was made from
	ImageID    string
	State      string
	Labels     map[string]string
	HostConfig struct {
		NetworkMode string
	}
}

// Container is the part of an inspect result that a recreate needs. Config
// and HostConfig stay untyped so that fields this program has never heard
// of are carried across unchanged.
type Container struct {
	ID              string `json:"Id"`
	Name            string
	Image           string
	Config          map[string]any
	HostConfig      map[string]any
	NetworkSettings struct {
		Networks map[string]map[string]any
	}
	Mounts []struct {
		Type, Name, Source, Destination string
		RW                              bool
	}
	RestartCount int
	State        struct {
		Running, Restarting bool
		ExitCode            int
		Health              *struct{ Status string }
	}
}

// Image is the part of an image inspect result that an update needs.
type Image struct {
	ID          string `json:"Id"`
	RepoTags    []string
	RepoDigests []string
	Config      map[string]any
	RootFS      struct{ Layers []string }
	Manifests   []struct {
		Kind       string
		Available  bool
		Descriptor struct {
			Digest string `json:"digest"`
		}
		ImageData struct {
			Platform struct {
				Architecture string `json:"architecture"`
			}
		}
	}
}

// ComposeDigest is the value Docker Compose records in a container's
// "com.docker.compose.image" label and later compares to decide whether the
// container is out of date: the digest of the image's manifest for this
// machine's architecture when the engine reports manifests, and the image
// ID when it does not.
func (i *Image) ComposeDigest(arch string) string {
	found := ""
	for _, m := range i.Manifests {
		if m.Kind != "image" || !m.Available {
			continue
		}
		if m.ImageData.Platform.Architecture == arch {
			return m.Descriptor.Digest
		}
		if found == "" {
			found = m.Descriptor.Digest
		}
	}
	if found != "" {
		return found
	}
	return i.ID
}

func NewDocker(ctx context.Context, sock string) (*Docker, error) {
	return NewEngine(ctx, sock, EngineFromEnv())
}

var versionShape = regexp.MustCompile(`^[0-9]{1,2}\.[0-9]{1,3}$`)

// NewEngine connects to the engine at an address: the path of a unix socket,
// unix://path, npipe:////./pipe/name (Windows) or tcp://host:port.
func NewEngine(ctx context.Context, address string, o EngineOptions) (*Docker, error) {
	switch o.CPUCopy {
	case "":
		o.CPUCopy = "auto"
	case "auto", "full", "none":
	default:
		return nil, fmt.Errorf("the CPU copy mode %q is not one of auto, full and none", o.CPUCopy)
	}
	d := &Docker{sock: address, opts: o, drivers: map[string]string{}}
	if err := d.connect(address, o); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var v struct{ ApiVersion, Arch string }
	fixed := strings.TrimPrefix(o.APIVersion, "v")
	if fixed != "" && !versionShape.MatchString(fixed) {
		return nil, fmt.Errorf("%q is not an API version such as 1.44", o.APIVersion)
	}
	d.Ver = fixed
	err := d.call(ctx, "GET", "/version", nil, nil, &v)
	var ae *apiError
	if fixed != "" && errors.As(err, &ae) && ae.Status == 400 {
		logs.Logf("warn", "The engine does not take API version "+fixed+" ("+ae.Message+"), so the version is negotiated")
		fixed, d.Ver = "", ""
		err = d.call(ctx, "GET", "/version", nil, nil, &v)
	}
	if err != nil {
		return nil, err
	}
	if fixed == "" {
		d.Ver = v.ApiVersion
	}
	d.arch = v.Arch
	d.learn(ctx)
	// The files of another person's engine are theirs.
	d.away = d.away || anothersSocket(address)
	return d, nil
}

// connect sets up the way to the address.
func (d *Docker) connect(address string, o EngineOptions) error {
	scheme, rest, ok := strings.Cut(address, "://")
	if !ok {
		scheme, rest = "unix", address
	}
	tr := &http.Transport{}
	d.hc = &http.Client{Transport: tr}
	dialer := &net.Dialer{Timeout: 30 * time.Second}
	switch scheme {
	case "unix":
		tr.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", rest)
		}
	case "npipe":
		tr.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialPipe(ctx, strings.ReplaceAll(rest, "/", `\`))
		}
	case "tcp":
		u, err := url.Parse(address)
		if err != nil || u.Hostname() == "" || u.User != nil || strings.Trim(u.Path, "/") != "" {
			return errors.New("an engine reached over TCP is written tcp://host:port")
		}
		d.away = remoteEngine(address)
		port := u.Port()
		tr.DialContext = dialer.DialContext
		tr.TLSHandshakeTimeout = 30 * time.Second
		if o.TLSVerify {
			if port == "" {
				port = "2376"
			}
			if tr.TLSClientConfig, err = engineTLS(o.CertPath); err != nil {
				return err
			}
			d.base = "https://" + net.JoinHostPort(u.Hostname(), port)
			return nil
		}
		if d.away && !o.Insecure {
			return errors.New("this engine is on another machine and the connection would not be encrypted, so whoever can read or change that traffic can take over that machine: turn on TLS (--tls-verify and --cert-path, or DOCKER_TLS_VERIFY and DOCKER_CERT_PATH), or say --insecure-engine if the network is yours alone")
		}
		if port == "" {
			port = "2375"
		}
		d.base = "http://" + net.JoinHostPort(u.Hostname(), port)
	default:
		return fmt.Errorf("an engine's address begins with unix://, npipe:// or tcp://, not %s://", scheme)
	}
	return nil
}

// engineTLS reads the certificates an engine is reached with, under the
// names Docker's client looks for them.
func engineTLS(dir string) (*tls.Config, error) {
	ca, err := os.ReadFile(filepath.Join(dir, "ca.pem"))
	if err != nil {
		return nil, fmt.Errorf("the certificate authority of the engine cannot be read: %w", err)
	}
	cfg := &tls.Config{RootCAs: x509.NewCertPool(), MinVersion: tls.VersionTLS12}
	if !cfg.RootCAs.AppendCertsFromPEM(ca) {
		return nil, fmt.Errorf("%s holds no certificate in PEM form", filepath.Join(dir, "ca.pem"))
	}
	cert, key := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	_, certErr := os.Stat(cert)
	_, keyErr := os.Stat(key)
	if errors.Is(certErr, fs.ErrNotExist) && errors.Is(keyErr, fs.ErrNotExist) {
		return cfg, nil
	}
	pair, err := tls.LoadX509KeyPair(cert, key)
	if err != nil {
		return nil, fmt.Errorf("the client certificate and key in %s cannot be used: %w", dir, err)
	}
	cfg.Certificates = []tls.Certificate{pair}
	return cfg, nil
}

// learn asks what else is worth knowing of the engine. None of it is needed:
// a proxy in front of the socket may refuse these.
func (d *Docker) learn(ctx context.Context) {
	// Podman says it is Podman in this header of a ping (Podman API
	// reference, "Libpod-API-Version").
	if resp, err := d.do(ctx, "GET", "/_ping", nil, nil, nil); err == nil {
		d.libpod = resp.Header.Get("Libpod-API-Version")
		d.podman = d.libpod != ""
		resp.Body.Close()
	}
	var info struct {
		Architecture   string
		CgroupVersion  string
		RegistryConfig struct{ Mirrors []string }
	}
	if d.call(ctx, "GET", "/info", nil, nil, &info) != nil {
		return
	}
	d.cgroup2 = info.CgroupVersion == "2"
	d.variant = map[string]string{"armv6l": "v6", "armv7l": "v7", "aarch64": "v8"}[info.Architecture]
	for _, m := range info.RegistryConfig.Mirrors {
		if u, err := url.Parse(m); err == nil && u.Host != "" && u.User == nil && (u.Scheme == "https" || u.Scheme == "http") {
			d.mirrors = append(d.mirrors, u)
		}
	}
}

// RemoteDigest is RemoteDigest asked of the engine's mirrors first, for an
// image of Docker Hub, as the engine itself pulls it. A mirror is given its
// own stored login, never Docker Hub's. A mirror that says "too many
// requests" ends the question.
func (d *Docker) RemoteDigest(ctx context.Context, r Ref, cred *Cred) (string, error) {
	if r.Registry == "docker.io" {
		for _, m := range d.mirrors {
			at := r
			at.Registry = m.Host
			if m.Scheme == "http" {
				at.Registry = "http://" + m.Host
			}
			digest, err := RemoteDigest(ctx, at, LoadCred(m.Host))
			if err == nil {
				return digest, nil
			}
			var no *registryNo
			if errors.As(err, &no) && no.status == http.StatusTooManyRequests {
				return "", err
			}
			logs.Logf("debug", "The mirror "+m.Host+" did not answer for "+r.Familiar()+": "+err.Error())
		}
	}
	return RemoteDigest(ctx, r, cred)
}

// errComposeAway keeps a Compose file of this machine from being built or
// written for a container of another.
var errComposeAway = errors.New("the Compose files of an engine on another machine, or of another person's engine, are not this program's to read or write")

// remoteEngine reports whether an address is an engine on another machine.
func remoteEngine(address string) bool {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "tcp" {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	return !(u.Hostname() == "localhost" || ip != nil && ip.IsLoopback())
}

// adaptHost changes what of an old container's host settings the engine
// would not take back.
func (d *Docker) adaptHost(host map[string]any) {
	number := func(key string) float64 {
		v, _ := host[key].(float64)
		return v
	}
	// Podman's inspect gives 0 for a swappiness nobody set, and a machine
	// with cgroups v2 takes none at all (podman-run, "--memory-swappiness").
	if v, ok := host["MemorySwappiness"].(float64); d.opts.NoSwappiness || d.podman && ok && (d.cgroup2 || v < 0) {
		delete(host, "MemorySwappiness")
	}
	switch {
	case d.opts.CPUCopy == "none":
		for _, k := range []string{"NanoCpus", "CpuShares", "CpuPeriod", "CpuQuota", "CpusetCpus", "CpusetMems", "CpuRealtimePeriod", "CpuRealtimeRuntime", "CpuCount", "CpuPercent"} {
			delete(host, k)
		}
	case d.opts.CPUCopy != "full" && d.podman && number("NanoCpus") > 0:
		// Podman reports NanoCpus beside the period and quota that carry it
		// out, and the two ways of saying it cannot both be given. The limit
		// is kept, as a period and a quota.
		if number("CpuQuota") == 0 && number("CpuPeriod") == 0 {
			host["CpuPeriod"] = float64(100000)
			host["CpuQuota"] = math.Round(number("NanoCpus") / 10000)
		}
		delete(host, "NanoCpus")
	}
}

func (d *Docker) do(ctx context.Context, method, path string, q url.Values, body any, hdr map[string]string) (*http.Response, error) {
	u := "http://docker" // a socket or pipe has no host of its own
	if d.base != "" {
		u = d.base
	}
	if d.Ver != "" {
		u += "/v" + d.Ver
	}
	u += path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var rd io.Reader
	kind := "application/json"
	if raw, ok := body.([]byte); ok {
		rd, kind = bytes.NewReader(raw), "application/x-tar"
	} else if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", kind)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := d.hc.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
		var m struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(b, &m) != nil || m.Message == "" {
			m.Message = strings.TrimSpace(string(b))
		}
		return nil, &apiError{resp.StatusCode, m.Message}
	}
	return resp, nil
}

func (d *Docker) call(ctx context.Context, method, path string, q url.Values, body, out any) error {
	resp, err := d.do(ctx, method, path, q, body, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out == nil {
		_, err = io.Copy(io.Discard, resp.Body)
		return err
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func (d *Docker) List(ctx context.Context, all bool) ([]Summary, error) {
	var out []Summary
	q := url.Values{}
	if all {
		q.Set("all", "1")
	}
	return out, d.call(ctx, "GET", "/containers/json", q, nil, &out)
}

func (d *Docker) Inspect(ctx context.Context, id string) (*Container, error) {
	var c Container
	return &c, d.call(ctx, "GET", "/containers/"+url.PathEscape(id)+"/json", nil, nil, &c)
}

func (d *Docker) Image(ctx context.Context, ref string) (*Image, error) {
	var i Image
	err := d.call(ctx, "GET", "/images/"+ref+"/json", url.Values{"manifests": {"1"}}, nil, &i)
	if err == nil && d.podman {
		i.RepoDigests = append(i.RepoDigests, d.podmanOrigin(ctx, i.ID)...)
	}
	return &i, err
}

// Pull fetches ref and reads the progress stream to its end, because the
// engine reports a failed pull inside that stream with a 200 status.
func (d *Docker) Pull(ctx context.Context, r Ref, cred *Cred) error {
	name := r.Familiar()
	// Podman looks for a short name in every registry it is told to search.
	if d.podman && r.Registry == "docker.io" {
		name = r.Registry + "/" + r.Repo
	}
	q := url.Values{"fromImage": {name}, "tag": {r.Tag}}
	hdr := map[string]string{}
	if cred != nil {
		hdr["X-Registry-Auth"] = registryAuth(r.Registry, cred)
	}
	resp, err := d.do(ctx, "POST", "/images/create", q, nil, hdr)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	dec := json.NewDecoder(resp.Body)
	for {
		var m struct {
			Error string `json:"error"`
		}
		if err := dec.Decode(&m); err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
		if m.Error != "" {
			return fmt.Errorf("pull %s: %s", r.Familiar(), m.Error)
		}
	}
}

func (d *Docker) Stop(ctx context.Context, id string, seconds int) error {
	return d.StopWith(ctx, id, seconds, "")
}

// StopWith stops a container with a signal other than its own, when one is
// given. Engines before API 1.42 take none when they stop a container, so
// there it is sent first and the container given its time to end.
func (d *Docker) StopWith(ctx context.Context, id string, seconds int, signal string) error {
	q := url.Values{"t": {strconv.Itoa(seconds)}}
	if signal != "" {
		if d.speaks(1, 42) {
			q.Set("signal", signal)
		} else {
			if err := d.call(ctx, "POST", "/containers/"+id+"/kill", url.Values{"signal": {signal}}, nil, nil); err != nil {
				return err
			}
			for until := time.Now().Add(time.Duration(seconds) * time.Second); time.Now().Before(until); time.Sleep(200 * time.Millisecond) {
				if c, err := d.Inspect(ctx, id); err != nil {
					return err
				} else if !c.State.Running {
					break
				}
			}
		}
	}
	return d.call(ctx, "POST", "/containers/"+id+"/stop", q, nil, nil)
}

// speaks reports whether the engine's API is of this version or a later one.
func (d *Docker) speaks(major, minor int) bool {
	var a, b int
	if n, _ := fmt.Sscanf(d.Ver, "%d.%d", &a, &b); n != 2 {
		return false
	}
	return a > major || a == major && b >= minor
}

func (d *Docker) Start(ctx context.Context, id string) error {
	return d.call(ctx, "POST", "/containers/"+id+"/start", nil, nil, nil)
}

func (d *Docker) Restart(ctx context.Context, id string, seconds int) error {
	return d.call(ctx, "POST", "/containers/"+id+"/restart", url.Values{"t": {strconv.Itoa(seconds)}}, nil, nil)
}

func (d *Docker) Rename(ctx context.Context, id, name string) error {
	return d.call(ctx, "POST", "/containers/"+id+"/rename", url.Values{"name": {name}}, nil, nil)
}

// Remove deletes a container and leaves its anonymous volumes in place,
// because the replacement container has just been given them.
func (d *Docker) Remove(ctx context.Context, id string, force bool) error {
	q := url.Values{}
	if force {
		q.Set("force", "1")
	}
	return d.call(ctx, "DELETE", "/containers/"+id, q, nil, nil)
}

func (d *Docker) Create(ctx context.Context, name string, body map[string]any) (string, error) {
	var out struct {
		ID string `json:"Id"`
	}
	return out.ID, d.call(ctx, "POST", "/containers/create", url.Values{"name": {name}}, body, &out)
}

func (d *Docker) Connect(ctx context.Context, network, id string, endpoint map[string]any) error {
	body := map[string]any{"Container": id, "EndpointConfig": endpoint}
	return d.call(ctx, "POST", "/networks/"+url.PathEscape(network)+"/connect", nil, body, nil)
}

// Tag has a name point at an image.
func (d *Docker) Tag(ctx context.Context, id, ref string) error {
	repo, tag := ref, "latest"
	if at := strings.LastIndex(ref, ":"); at > strings.LastIndex(ref, "/") {
		repo, tag = ref[:at], ref[at+1:]
	}
	return d.call(ctx, "POST", "/images/"+id+"/tag", url.Values{"repo": {repo}, "tag": {tag}}, nil, nil)
}

func (d *Docker) RemoveImage(ctx context.Context, id string) error {
	return d.call(ctx, "DELETE", "/images/"+id, nil, nil, nil)
}

// NetworkDriver reports a network's driver ("bridge", "macvlan", ...).
func (d *Docker) NetworkDriver(ctx context.Context, name string) string {
	if v, ok := d.drivers[name]; ok {
		return v
	}
	var n struct{ Driver string }
	if d.call(ctx, "GET", "/networks/"+url.PathEscape(name), nil, nil, &n) != nil {
		return ""
	}
	d.drivers[name] = n.Driver
	return n.Driver
}
