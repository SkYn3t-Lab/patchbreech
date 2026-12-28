// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/environ"
	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// The options of the standalone updater that say how engines and registries
// are reached and what holds an update back.

// words is an option that may be given more than once.
type words []string

func (w *words) String() string     { return strings.Join(*w, " ") }
func (w *words) Set(v string) error { *w = append(*w, v); return nil }

func engineFlags() *words {
	var hosts words
	flag.Var(&hosts, "host", "address of a Docker or Podman engine: a socket's path, unix://, npipe:// or tcp://host:port, or nerdctl:// for containerd; may be given more than once as name=address, with ,certs=folder for TLS")
	return &hosts
}

// engine is one engine the updater looks after.
type engine struct {
	name, address string
	host          string // as it was given with --host, without the name
	opts          updates.EngineOptions
	d             *updates.Docker
	// other is what is looked after when it is no Docker engine: a
	// Kubernetes cluster or containerd.
	other updates.Looker
	kube  *updates.KubeOptions
}

// connect reaches the engine again each time until it has answered once.
func (e *engine) connect(ctx context.Context) error {
	if e.d != nil || e.other != nil {
		return nil
	}
	if e.kube != nil {
		k, err := updates.NewKube(*e.kube)
		if err != nil {
			return err
		}
		logs.Logf("info", "Looking after the Kubernetes cluster at "+k.Server())
		e.other = k
		return nil
	}
	if namespace, ok := strings.CutPrefix(e.address, "nerdctl://"); ok {
		n, err := updates.NewNerdctl(namespace)
		if err != nil {
			return err
		}
		e.other = n
		return nil
	}
	d, err := updates.NewEngine(ctx, e.address, e.opts)
	if err != nil {
		return err
	}
	logs.Logf("info", "Reached the engine at "+e.address+", API "+d.Ver)
	e.d = d
	return nil
}

// args leads another start of this program to the same engine.
func (e *engine) args() []string {
	return []string{"--host", e.host, "--api-version", e.opts.APIVersion, "--cert-path", e.opts.CertPath, "--cpu-copy-mode", e.opts.CPUCopy,
		"--tls-verify=" + strconv.FormatBool(e.opts.TLSVerify), "--insecure-engine=" + strconv.FormatBool(e.opts.Insecure),
		"--disable-memory-swappiness=" + strconv.FormatBool(e.opts.NoSwappiness)}
}

var engineName = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,32}$`)

// podmanEngines names the socket of every Podman engine whose API is on:
// root's, and each person's (podman-system-service). run is /run.
func podmanEngines(run string) []string {
	var out []string
	if _, err := os.Stat(filepath.Join(run, "podman/podman.sock")); err == nil {
		out = append(out, "podman="+filepath.Join(run, "podman/podman.sock"))
	}
	found, _ := filepath.Glob(filepath.Join(run, "user/*/podman/podman.sock"))
	for _, path := range found {
		uid := filepath.Base(filepath.Dir(filepath.Dir(path)))
		name := uid
		if u, err := user.LookupId(uid); err == nil && engineName.MatchString("podman-"+u.Username) {
			name = u.Username
		}
		out = append(out, "podman-"+name+"="+path)
	}
	return out
}

func engineList(hosts []string, base updates.EngineOptions) ([]*engine, error) {
	if len(hosts) == 0 {
		hosts = []string{hostos.DockerSocket()}
	}
	var out []*engine
	seen := map[string]bool{}
	for _, h := range hosts {
		e := &engine{opts: base, host: h}
		address, certs, hasCerts := strings.Cut(h, ",certs=")
		if hasCerts {
			e.opts.TLSVerify, e.opts.CertPath = true, certs
		}
		if name, rest, ok := strings.Cut(address, "="); ok && engineName.MatchString(name) {
			e.name, address, e.host = name, rest, strings.TrimPrefix(h, name+"=")
		}
		e.address = address
		if len(hosts) > 1 && (e.name == "" || seen[e.name]) {
			return nil, errors.New("with more than one --host each needs a name of its own: --host name=address")
		}
		seen[e.name] = true
		out = append(out, e)
	}
	return out, nil
}

// withKubernetes adds the cluster to the engines. Without a --host it is the
// only thing looked after, and no engine of this machine is looked for.
func withKubernetes(engines []*engine, hostGiven bool, k *updates.KubeOptions) []*engine {
	if !hostGiven {
		return []*engine{{kube: k, address: "kubernetes"}}
	}
	if len(engines) == 1 && engines[0].name == "" {
		engines[0].name = "engine"
	}
	return append(engines, &engine{name: "kubernetes", address: "kubernetes", kube: k})
}

// reach holds the options until the command line has been read.
type reach struct {
	engine                               updates.EngineOptions
	userFile, passFile, loginHost, certs string
	tlsMin, unverified, plain, warnHead  string
	minAge, diskMax, diskWarn            string
	git                                  updates.GitOptions
	gitToken                             string
	gitImages                            words
	podmanUsers, inCluster               bool
	kube                                 updates.KubeOptions
	namespaces                           words
}

func reachFlags() *reach {
	s := &reach{engine: updates.EngineFromEnv()}
	flag.StringVar(&s.engine.APIVersion, "api-version", s.engine.APIVersion, "API version to speak with the engine instead of the negotiated one")
	flag.BoolVar(&s.engine.TLSVerify, "tls-verify", s.engine.TLSVerify, "reach a tcp:// engine over TLS and check its certificate")
	flag.StringVar(&s.engine.CertPath, "cert-path", s.engine.CertPath, "folder with ca.pem, cert.pem and key.pem for the engine")
	flag.BoolVar(&s.engine.Insecure, "insecure-engine", s.engine.Insecure, "allow a tcp:// engine on another machine without TLS")
	flag.StringVar(&s.engine.CPUCopy, "cpu-copy-mode", s.engine.CPUCopy, "processor limits given to a new container: auto, full or none")
	flag.BoolVar(&s.engine.NoSwappiness, "disable-memory-swappiness", s.engine.NoSwappiness, "leave a new container's memory swappiness unset")
	flag.BoolVar(&s.podmanUsers, "podman-users", environ.Bool("PODMAN_USERS"), "look after every Podman engine on this machine whose socket is on: root's and each person's")
	flag.BoolVar(&s.inCluster, "kubernetes", environ.Bool("KUBERNETES"), "look after the Kubernetes cluster this program runs in, with its pod's service account")
	flag.StringVar(&s.kube.Config, "kubeconfig", environ.Get("KUBECONFIG", ""), "look after the Kubernetes cluster that this kubeconfig file leads to")
	flag.StringVar(&s.kube.Context, "kube-context", environ.Get("KUBE_CONTEXT", ""), "the context of the kubeconfig file, instead of its current one")
	flag.Var(&s.namespaces, "kube-namespace", "look only at this Kubernetes namespace; may be given more than once, or with commas")
	flag.BoolVar(&s.kube.Update, "kube-update", environ.Bool("KUBE_UPDATE"), "change Kubernetes workloads that have the label or annotation patchbreech.update=true; without it they are only reported")
	flag.StringVar(&s.userFile, "registry-user-file", environ.Get("REGISTRY_USER_FILE", ""), "file with the user name for one registry")
	flag.StringVar(&s.passFile, "registry-password-file", environ.Get("REGISTRY_PASSWORD_FILE", ""), "file with the password or token for that registry")
	flag.StringVar(&s.loginHost, "registry-host", environ.Get("REGISTRY_HOST", "docker.io"), "the registry that login is for")
	flag.StringVar(&s.certs, "registry-certs", environ.Get("REGISTRY_CERTS", updates.Registries.CertsDir), "folder with one folder of certificates for each registry, laid out as Docker's /etc/docker/certs.d")
	flag.StringVar(&s.tlsMin, "registry-tls-min", environ.Get("REGISTRY_TLS_MIN", "1.2"), "least TLS version of a registry: 1.0, 1.1, 1.2 or 1.3")
	flag.StringVar(&s.unverified, "registry-unverified", environ.Get("REGISTRY_UNVERIFIED", ""), "registries whose certificate is not checked, such as registry.example.com:5000, separated by commas")
	flag.StringVar(&s.plain, "registry-plain", environ.Get("REGISTRY_PLAIN", ""), "registries that use HTTP without encryption, separated by commas")
	flag.StringVar(&s.warnHead, "warn-on-head-failure", environ.Get("WARN_ON_HEAD_FAILURE", "auto"), "warn when a registry does not answer HEAD: auto, always or never")
	flag.StringVar(&s.minAge, "min-age", environ.Get("MIN_AGE", ""), "take a new image only when it is this old, such as 3d")
	flag.StringVar(&s.diskMax, "disk-max", environ.Get("DISK_MAX", ""), "pull nothing once images take this much, such as 40GB")
	flag.StringVar(&s.diskWarn, "disk-warn", environ.Get("DISK_WARN", ""), "warn once images take this much: a size, or a percentage of --disk-max")
	flag.BoolVar(&s.git.All, "git", environ.Bool("GIT"), "build images again when the branch or tag of their Git repository moves")
	flag.Var(&s.gitImages, "git-image", "the Git repository an image is built from, image=https://...#branch; may be given more than once")
	flag.StringVar(&s.git.Host, "git-host", environ.Get("GIT_HOST", "github.com"), "the one Git server the token is for")
	flag.StringVar(&s.git.User, "git-user", environ.Get("GIT_USER", "git"), "user name that goes with the token")
	flag.StringVar(&s.gitToken, "git-token-file", environ.Get("GIT_TOKEN_FILE", ""), "file with a token that may read private repositories")
	return s
}

// apply checks what was given, sets how registries are reached and returns
// the engines.
func (s *reach) apply(o *updates.Options, hosts *words) ([]*engine, error) {
	var err error
	if o.MinAge, err = updates.ParseAge(s.minAge); err != nil {
		return nil, fmt.Errorf("--min-age: %w", err)
	}
	if o.Disk, err = updates.ParseDiskLimits(s.diskMax, s.diskWarn); err != nil {
		return nil, fmt.Errorf("--disk-max, --disk-warn: %w", err)
	}
	if s.git.Token, _, err = hostos.SecretFrom("the Git server's token", "--git-token-file", "", s.gitToken, os.Stdin); err != nil {
		return nil, err
	}
	if len(s.gitImages) == 0 {
		s.gitImages = strings.Fields(environ.Get("GIT_IMAGE", ""))
	}
	s.git.Images = map[string]string{}
	for _, v := range s.gitImages {
		image, repo, ok := strings.Cut(v, "=")
		if !ok {
			return nil, fmt.Errorf("--git-image: %q is not image=https://...", v)
		}
		s.git.Images[image] = repo
	}
	o.Git = s.git
	r := updates.Registries
	r.CertsDir, r.LoginHost, r.WarnHead = s.certs, s.loginHost, s.warnHead
	versions := map[string]uint16{"1.0": tls.VersionTLS10, "1.1": tls.VersionTLS11, "1.2": 0, "1.3": tls.VersionTLS13}
	min, ok := versions[strings.TrimPrefix(s.tlsMin, "TLS")]
	if !ok {
		return nil, fmt.Errorf("--registry-tls-min: %q is not 1.0, 1.1, 1.2 or 1.3", s.tlsMin)
	}
	r.TLSMin = min
	if s.warnHead != "auto" && s.warnHead != "always" && s.warnHead != "never" {
		return nil, fmt.Errorf("--warn-on-head-failure: %q is not auto, always or never", s.warnHead)
	}
	list := func(v string) []string {
		return strings.FieldsFunc(v, func(c rune) bool { return c == ',' || c == ' ' })
	}
	r.Unverified, r.Plain = list(s.unverified), list(s.plain)
	if (s.userFile == "") != (s.passFile == "") {
		return nil, errors.New("--registry-user-file and --registry-password-file go together")
	}
	if s.userFile != "" {
		if r.User, _, err = hostos.SecretFrom("the registry's user name", "--registry-user-file", "", s.userFile, os.Stdin); err != nil {
			return nil, err
		}
		if r.Password, _, err = hostos.SecretFrom("the registry's password", "--registry-password-file", "", s.passFile, os.Stdin); err != nil {
			return nil, err
		}
	}
	// Watchtower's variables hold the login itself, which is not taken here.
	if os.Getenv("REPO_USER") != "" || os.Getenv("REPO_PASS") != "" {
		logs.Logf("warn", "REPO_USER and REPO_PASS are not read: put each in a file and name it with --registry-user-file and --registry-password-file")
	}
	updates.SetRegistries(r)
	given := *hosts
	if s.podmanUsers {
		found := podmanEngines("/run")
		if len(found) == 0 {
			return nil, errors.New("--podman-users found no Podman socket: turn it on with \"systemctl enable --now podman.socket\", for a person with \"systemctl --user\" as that person")
		}
		given = append(found, given...)
	}
	engines, err := engineList(given, s.engine)
	if err != nil {
		return nil, err
	}
	if len(s.namespaces) == 0 {
		s.namespaces = words{environ.Get("KUBE_NAMESPACE", "")}
	}
	for _, v := range s.namespaces {
		s.kube.Namespaces = append(s.kube.Namespaces, list(v)...)
	}
	switch {
	case s.inCluster && s.kube.Config != "":
		return nil, errors.New("--kubernetes is for the cluster this runs in and --kubeconfig for the one a file names: give one")
	case s.inCluster || s.kube.Config != "":
		s.kube.Insecure = s.engine.Insecure
		engines = withKubernetes(engines, len(given) > 0, &s.kube)
	case s.kube.Update || s.kube.Context != "" || len(s.kube.Namespaces) > 0:
		return nil, errors.New("--kube-update, --kube-context and --kube-namespace need --kubeconfig or --kubernetes")
	}
	return engines, nil
}
