// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"bytes"
	"context"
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
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// The container engines of a machine that reaches everything through a
// gateway are told to pull through the gateway's registry mirror. It is
// written from these documents and from nothing else:
//
//   - Docker's "dockerd", "Daemon configuration file", "Configuration reload
//     behavior" (registry-mirrors and insecure-registries are taken up again
//     on SIGHUP, so the engine is never restarted) and "Insecure registries"
//     (a registry on plain HTTP has to be listed as insecure);
//   - containerd's "Registry Configuration" (hosts.toml under config_path,
//     which needs no restart of containerd);
//   - containers-registries.conf(5) and containers-registries.conf.d(5),
//     which Podman reads.
//
// Every setting somebody else made stays. What is added is written down
// beside the agent's identity, and exactly that is taken away again.

const (
	engineFileLimit = 1 << 20
	daemonJSON      = "/etc/docker/daemon.json"
	containerdTOML  = "/etc/containerd/config.toml"
	podmanDropIn    = "/etc/containers/registries.conf.d/999-patchbreech-gateway.conf"
	engineFileHead  = "# Written by the patchbreech agent (--engine-gateway), which also removes it.\n"
)

// engineNote is what an agent added to the engines of its machine.
type engineNote struct {
	Gateway string            `json:"gateway,omitempty"`
	Docker  *dockerAdded      `json:"docker,omitempty"`
	Files   map[string]string `json:"files,omitempty"` // whole files of ours, and what was written
}

type dockerAdded struct {
	Mirror   string `json:"mirror,omitempty"`
	Insecure string `json:"insecure,omitempty"`
	// Exact says Before and After are the whole file around the one change,
	// so that a file nobody touched since goes back byte for byte.
	Exact  bool   `json:"exact,omitempty"`
	Before []byte `json:"before,omitempty"` // nil: there was no file
	After  []byte `json:"after,omitempty"`
}

type engines struct {
	root   string // empty but in tests
	x      hostos.Executor
	reload func(pid int) error
	pause  func(time.Duration)
	said   []string
	warn   bool
}

func (e *engines) say(format string, a ...any) { e.said = append(e.said, fmt.Sprintf(format, a...)) }

func (e *engines) fail(format string, a ...any) {
	e.warn = true
	e.say(format, a...)
}

// EngineGateway brings the container engines of this machine to what the
// agent's options say: through the gateway when on is set and there is one,
// and otherwise as they were. It reports false when it should be tried
// again, which is when the gateway did not answer.
func EngineGateway(ctx context.Context, proxy string, on bool, statePath string) bool {
	note := statePath + ".engine-gateway"
	if _, err := os.Stat(note); !on && errors.Is(err, os.ErrNotExist) {
		return true
	}
	if runtime.GOOS != "linux" {
		logs.Logf("warn", "--engine-gateway does nothing here: the agent sets up container engines on Linux only")
		return true
	}
	if !IsAdmin() {
		logs.Logf("warn", "The container engines are left as they are: changing their settings needs an agent that runs as root")
		return true
	}
	e := &engines{x: hostos.Local{}, pause: time.Sleep, reload: func(pid int) error {
		p, err := os.FindProcess(pid)
		if err != nil {
			return err
		}
		return p.Signal(syscall.SIGHUP)
	}}
	done := e.apply(ctx, proxy, on, note)
	if len(e.said) > 0 {
		level := "info"
		if e.warn {
			level = "warn"
		}
		logs.Logf(level, "Container engines and the gateway: "+strings.Join(e.said, "; "))
	}
	return done
}

func (e *engines) apply(ctx context.Context, proxy string, on bool, notePath string) bool {
	var note engineNote
	if b, err := os.ReadFile(notePath); err == nil {
		if json.Unmarshal(b, &note) != nil {
			e.fail("%s, the list of what was added earlier, cannot be read, so nothing was changed", notePath)
			return true
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		e.fail("the list of what was added earlier cannot be read, so nothing was changed: %v", err)
		return true
	}
	save := func() bool {
		if note.Docker == nil && len(note.Files) == 0 {
			if err := os.Remove(notePath); err != nil && !errors.Is(err, os.ErrNotExist) {
				e.fail("%s could not be removed: %v", notePath, err)
			}
			return true
		}
		if err := hostos.WriteJSON(notePath, note); err != nil {
			e.fail("what is added could not be written down, so nothing more was changed: %v", err)
			return false
		}
		return true
	}

	var want, hostport, scheme string
	if on {
		u, err := url.Parse(proxy)
		switch {
		case proxy == "":
			e.fail("--engine-gateway was given without --proxy, so there is no gateway to hand to them")
		case err != nil || u.Host == "" || u.Scheme != "http" && u.Scheme != "https":
			e.fail("--proxy is not an address such as http://gateway.example:8481, so nothing was set up")
		default:
			scheme, hostport = u.Scheme, u.Host
			want = scheme + "://" + hostport
		}
	}
	if note.Gateway != "" && note.Gateway != want {
		e.remove(&note, save)
	}
	if want == "" {
		return true
	}
	registries, err := gatewayRegistries(ctx, want)
	if err != nil {
		e.fail("%s did not say which registries it mirrors, so nothing was set up (it is asked again after the next scan): %v", want, err)
		return false
	}
	if len(registries) == 0 {
		e.remove(&note, save)
		e.say("the gateway %s mirrors no registry, so there is nothing to set up", want)
		return true
	}
	note.Gateway = want
	found := false
	if slices.Contains(registries, "docker.io") {
		found = e.docker(ctx, &note, save, hostport, scheme)
		found = e.podman(&note, save, hostport, scheme) || found
	}
	found = e.containerd(&note, save, registries) || found
	if !found {
		e.say("no Docker, Podman or containerd was found to set up")
	}
	save()
	return true
}

// gatewayRegistries asks the gateway's /status which registries it mirrors.
// The names become folder names, so each is checked.
func gatewayRegistries(ctx context.Context, gateway string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, gateway+"/status", nil)
	if err != nil {
		return nil, err
	}
	resp, err := (&http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var status struct {
		Registries *[]string `json:"mirrored_registries"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&status) != nil || status.Registries == nil {
		return nil, errors.New("its answer is not that of a patchbreech gateway")
	}
	var out []string
	for _, name := range *status.Registries {
		if len(name) <= 253 && registryName.MatchString(name) && len(out) < 100 {
			out = append(out, name)
		}
	}
	return out, nil
}

var registryName = regexp.MustCompile(`^[a-z0-9-]+(\.[a-z0-9-]+)+$`)

func (e *engines) path(p string) string { return e.root + p }

func (e *engines) exists(p string) bool { _, err := os.Stat(e.path(p)); return err == nil }

// read gives a settings file's bytes, and nil for a file that is not there.
func (e *engines) read(path string) ([]byte, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, engineFileLimit+1))
	if err == nil && len(b) > engineFileLimit {
		err = errors.New("it is larger than any settings file")
	}
	if b == nil {
		b = []byte{}
	}
	return b, err
}

// put writes a file beside the one there is and moves it into place, with
// the old file's owner and mode. check, when given, sees the new file first.
func put(path string, content []byte, check func(tmp string) error) error {
	if to, err := filepath.EvalSymlinks(path); err == nil {
		path = to
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	var old fs.FileInfo
	mode := fs.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		old, mode = info, info.Mode().Perm()
	}
	// The name does not end in .conf or .toml, so no engine reads it.
	tmp, err := os.CreateTemp(filepath.Dir(path), ".patchbreech-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(content)
	if err == nil {
		err = tmp.Chmod(mode)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil && old != nil {
		err = hostos.SameOwner(tmp.Name(), old)
	}
	if err == nil && check != nil {
		err = check(tmp.Name())
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// dockerd is the process of the running Docker engine, from its pid file,
// and the words it was started with.
func (e *engines) dockerd() (int, []string) {
	b, err := os.ReadFile(e.path("/var/run/docker.pid"))
	if err != nil {
		return 0, nil
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid < 2 {
		return 0, nil
	}
	line, err := os.ReadFile(e.path("/proc/" + strconv.Itoa(pid) + "/cmdline"))
	if err != nil {
		return 0, nil
	}
	words := strings.Split(strings.TrimRight(string(line), "\x00"), "\x00")
	// A pid file left behind may name another program by now, which must
	// not be sent the signal.
	if filepath.Base(words[0]) != "dockerd" {
		return 0, nil
	}
	return pid, words
}

// conflicting is the option on dockerd's command line that makes a change of
// daemon.json wrong: the engine does not start with a setting given twice.
func conflicting(words []string) string {
	for i, w := range words {
		name, value, joined := strings.Cut(w, "=")
		switch name {
		case "--registry-mirror", "--insecure-registry":
			return name
		case "--config-file":
			if !joined && i+1 < len(words) {
				value = words[i+1]
			}
			if value != daemonJSON {
				return name
			}
		}
	}
	return ""
}

// settings reads daemon.json's text as the object it has to be.
func settings(b []byte) (map[string]json.RawMessage, error) {
	all := map[string]json.RawMessage{}
	if b == nil {
		return all, nil
	}
	if err := json.Unmarshal(b, &all); err != nil {
		return nil, err
	}
	if all == nil {
		return nil, errors.New("it does not hold a JSON object")
	}
	return all, nil
}

func stringList(all map[string]json.RawMessage, key string) (list []string, err error) {
	if raw, ok := all[key]; ok {
		if err = json.Unmarshal(raw, &list); err != nil {
			err = fmt.Errorf("%s is not a list of addresses: %w", key, err)
		}
	}
	return list, err
}

func setList(all map[string]json.RawMessage, key string, list []string) {
	b, _ := json.Marshal(list)
	all[key] = b
}

func asJSON(all map[string]json.RawMessage) []byte {
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	enc.Encode(all)
	return out.Bytes()
}

func (e *engines) docker(ctx context.Context, note *engineNote, save func() bool, hostport, scheme string) bool {
	if !e.exists("/usr/bin/dockerd") && !e.exists("/usr/local/bin/dockerd") && !e.exists("/etc/docker") {
		return false
	}
	pid, words := e.dockerd()
	if pid == 0 {
		e.say("Docker was left as it is, because no running Docker engine was found")
		return true
	}
	if option := conflicting(words); option != "" {
		e.fail("Docker was left as it is: it is started with %s, and the same setting in %s would keep it from starting. Add the gateway where that option is given", option, daemonJSON)
		return true
	}
	path := e.path(daemonJSON)
	old, err := e.read(path)
	var all map[string]json.RawMessage
	var mirrors, insecure []string
	if err == nil {
		all, err = settings(old)
	}
	if err == nil {
		mirrors, err = stringList(all, "registry-mirrors")
	}
	if err == nil {
		insecure, err = stringList(all, "insecure-registries")
	}
	if err != nil {
		e.fail("Docker was left as it is, because %s cannot be read: %v", daemonJSON, err)
		return true
	}
	mirror := scheme + "://" + hostport
	added := dockerAdded{}
	if !slices.ContainsFunc(mirrors, func(m string) bool { return strings.TrimRight(m, "/") == mirror }) {
		added.Mirror = mirror
		setList(all, "registry-mirrors", append(mirrors, mirror))
	}
	if scheme == "http" && !slices.Contains(insecure, hostport) {
		added.Insecure = hostport
		setList(all, "insecure-registries", append(insecure, hostport))
	}
	if added.Mirror == "" && added.Insecure == "" {
		e.say("Docker is already set to pull Docker Hub images through %s", mirror)
		return true
	}
	content := asJSON(all)
	was := note.Docker
	if was == nil {
		added.Exact, added.Before, added.After = true, old, content
	} else {
		if added.Mirror == "" {
			added.Mirror = was.Mirror
		}
		if added.Insecure == "" {
			added.Insecure = was.Insecure
		}
	}
	// Written down first, so that an agent that stops halfway can still
	// take it back.
	note.Docker = &added
	if !save() {
		note.Docker = was
		return true
	}
	err = put(path, content, func(tmp string) error {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if _, err := e.x.Run(ctx, "dockerd", "--validate", "--config-file="+tmp); err != nil {
			return fmt.Errorf("Docker's own check of the new file failed: %w", err)
		}
		return nil
	})
	if err != nil {
		note.Docker = was
		e.fail("Docker was left as it is, because %s could not be written: %v", daemonJSON, err)
		return true
	}
	if err := e.reload(pid); err != nil {
		e.fail("%s now names the gateway, and Docker could not be told to read it again (run: systemctl reload docker): %v", daemonJSON, err)
		return true
	}
	e.say("Docker was told to pull Docker Hub images through %s, and read its settings again without a restart", mirror)
	return true
}

// forgets shows Docker the lists that go as empty ones and waits until it has
// read them. A reload keeps a setting that the file does not name (Moby,
// daemon/reload.go), so a list that is only taken out stays in use until the
// engine starts again.
func (e *engines) forgets(pid int, path string, final []byte, note *engineNote, save func() bool) error {
	all, err := settings(final)
	if err != nil {
		return err
	}
	added, missing := note.Docker, false
	for key, ours := range map[string]string{"registry-mirrors": added.Mirror, "insecure-registries": added.Insecure} {
		if _, there := all[key]; ours != "" && !there {
			setList(all, key, []string{})
			missing = true
		}
	}
	if !missing {
		return nil
	}
	told := asJSON(all)
	if added.Exact {
		// An agent that stops halfway knows this file as its own, too.
		added.After = told
		save()
	}
	if err := put(path, told, nil); err != nil {
		return err
	}
	if err := e.reload(pid); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	still := errors.New("it still names the gateway after ten seconds")
	for range 20 {
		e.pause(500 * time.Millisecond)
		out, err := e.x.Run(ctx, "docker", "info", "--format", "{{json .RegistryConfig.Mirrors}}")
		if err == nil && (added.Mirror == "" || !strings.Contains(out, added.Mirror)) {
			return nil
		}
		if err != nil {
			still = fmt.Errorf("it could not be asked what it uses: %w", err)
		}
	}
	return still
}

func (e *engines) removeDocker(note *engineNote, save func() bool) {
	added := note.Docker
	if added == nil {
		return
	}
	path := e.path(daemonJSON)
	now, err := e.read(path)
	if err != nil {
		e.fail("what was added to %s was not taken out, because it cannot be read: %v", daemonJSON, err)
		return
	}
	var final []byte // nil: no file
	switch {
	case now == nil:
		note.Docker = nil
		return
	case added.Exact && bytes.Equal(now, added.After):
		final = added.Before
	default:
		var all, before map[string]json.RawMessage
		var mirrors, insecure []string
		if all, err = settings(now); err == nil {
			mirrors, err = stringList(all, "registry-mirrors")
		}
		if err == nil {
			insecure, err = stringList(all, "insecure-registries")
		}
		if err != nil {
			e.fail("what was added to %s was not taken out, because it cannot be read: %v", daemonJSON, err)
			return
		}
		if added.Exact {
			before, _ = settings(added.Before)
		}
		take := func(key string, list []string, ours string) {
			i := slices.Index(list, ours)
			if ours == "" || i < 0 {
				return
			}
			list = slices.Delete(list, i, i+1)
			if _, had := before[key]; len(list) == 0 && !had {
				delete(all, key)
				return
			}
			setList(all, key, list)
		}
		take("registry-mirrors", mirrors, added.Mirror)
		take("insecure-registries", insecure, added.Insecure)
		final = asJSON(all)
	}
	pid, _ := e.dockerd()
	var kept error
	if pid != 0 {
		kept = e.forgets(pid, path, final, note, save)
	}
	if final == nil {
		err = os.Remove(path)
	} else {
		err = put(path, final, nil)
	}
	if err != nil {
		e.fail("what was added to %s could not be taken out: %v", daemonJSON, err)
		return
	}
	note.Docker = nil
	if pid != 0 && kept == nil {
		kept = e.reload(pid)
	}
	if kept != nil {
		e.fail("the gateway was taken out of %s, but the running Docker may go on using it until it is restarted: %v", daemonJSON, kept)
		return
	}
	e.say("the gateway was taken out of Docker's settings, without a restart")
}

// own writes a file that is the agent's alone, unless somebody else has one
// of that name. It reports whether the file now says what it should.
func (e *engines) own(note *engineNote, save func() bool, path, content string) bool {
	old, err := e.read(path)
	was, ours := note.Files[path]
	switch {
	case err != nil:
		e.fail("%s was left as it is, because it cannot be read: %v", path, err)
		return false
	case old != nil && string(old) == content && ours:
		return true
	case old != nil && (!ours || string(old) != was):
		e.fail("%s was left as it is, because the agent did not write what is in it", path)
		return false
	}
	if note.Files == nil {
		note.Files = map[string]string{}
	}
	// Not written after all: a file of ours that is there stays ours.
	undo := func() {
		if ours {
			note.Files[path] = was
		} else {
			delete(note.Files, path)
		}
	}
	note.Files[path] = content
	if !save() {
		undo()
		return false
	}
	if err := put(path, []byte(content), nil); err != nil {
		undo()
		e.fail("%s could not be written: %v", path, err)
		return false
	}
	return true
}

// disown removes a file the agent wrote, if it still says what was written.
func (e *engines) disown(note *engineNote, path string) {
	old, err := e.read(path)
	switch {
	case err != nil:
		e.fail("%s was not removed, because it cannot be read: %v", path, err)
		return
	case old == nil:
	case string(old) != note.Files[path]:
		e.fail("%s was changed since the agent wrote it, and is left as it is", path)
	default:
		if err := os.Remove(path); err != nil {
			e.fail("%s could not be removed: %v", path, err)
			return
		}
		// The registry's folder, when nothing else is in it.
		if filepath.Base(path) == "hosts.toml" {
			os.Remove(filepath.Dir(path))
		}
		e.say("%s was removed", path)
	}
	delete(note.Files, path)
}

func (e *engines) remove(note *engineNote, save func() bool) {
	e.removeDocker(note, save)
	for path := range note.Files {
		e.disown(note, path)
	}
	if note.Docker == nil && len(note.Files) == 0 {
		note.Gateway = ""
	}
	save()
}

var (
	// A table of registries.conf that already says something about Docker Hub.
	podmanHub = regexp.MustCompile(`(?m)^\s*(prefix|location)\s*=\s*["'](\*\.)?docker\.io["'/]`)
	podmanOld = regexp.MustCompile(`(?m)^\s*\[registries\.`)
)

// podman sets the mirror for Docker Hub alone: Podman names no registry
// when it asks a mirror, and the gateway takes such a request for one of
// Docker Hub's.
func (e *engines) podman(note *engineNote, save func() bool, hostport, scheme string) bool {
	if !e.exists("/usr/bin/podman") && !e.exists("/usr/local/bin/podman") {
		return false
	}
	path := e.path(podmanDropIn)
	files, _ := filepath.Glob(e.path("/etc/containers/registries.conf.d/*.conf"))
	for _, file := range append(files, e.path("/etc/containers/registries.conf")) {
		if file == path {
			continue
		}
		b, err := e.read(file)
		if err != nil || podmanOld.Match(b) || podmanHub.Match(b) {
			e.fail("Podman was left as it is: %s already has settings for Docker Hub, is in the old format or cannot be read", file)
			return true
		}
	}
	// Two tables of the same prefix replace one another, which is why
	// nobody else's may be there (containers-registries.conf.d(5)).
	content := fmt.Sprintf("%s[[registry]]\nlocation = \"docker.io\"\n\n[[registry.mirror]]\nlocation = %q\ninsecure = %v\n", engineFileHead, hostport, scheme == "http")
	if e.own(note, save, path, content) {
		e.say("Podman pulls Docker Hub images through the gateway (Docker Hub only: Podman cannot use it for other registries)")
	}
	return true
}

// configPath is the folder containerd's settings name for hosts.toml files,
// and whether this containerd serves a cluster at all: the one Docker
// installs for itself has that part turned off.
func configPath(toml string) (dir string, cri bool) {
	table := ""
	cri = true
	for _, line := range strings.Split(toml, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			table = strings.NewReplacer(`"`, "", "'", "", "[", "", "]", "").Replace(line)
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		switch {
		case table == "" && key == "disabled_plugins" && (strings.Contains(value, `"cri"`) || strings.Contains(value, `'cri'`)):
			cri = false
		case key == "config_path" && (table == "plugins.io.containerd.cri.v1.images.registry" || table == "plugins.io.containerd.grpc.v1.cri.registry"):
			if len(value) > 1 && (value[0] == '"' || value[0] == '\'') {
				quoted, _, _ := strings.Cut(value[1:], value[:1])
				dir, _, _ = strings.Cut(quoted, ":")
			}
		}
	}
	return dir, cri
}

func (e *engines) containerd(note *engineNote, save func() bool, registries []string) bool {
	if !e.exists(containerdTOML) && !e.exists("/run/containerd/containerd.sock") {
		return false
	}
	b, err := e.read(e.path(containerdTOML))
	if err != nil {
		e.fail("containerd was left as it is, because %s cannot be read: %v", containerdTOML, err)
		return true
	}
	dir, cri := configPath(string(b))
	if !cri {
		return false
	}
	if !filepath.IsAbs(dir) {
		e.say("containerd was left as it is, because config_path is not set in %s", containerdTOML)
		return true
	}
	dir = e.path(dir)
	if _, err := os.Stat(filepath.Join(dir, "_default", "hosts.toml")); err == nil {
		e.fail("containerd was left as it is: %s/_default/hosts.toml is somebody's mirror for every registry", dir)
		return true
	}
	var set, kept []string
	for _, name := range registries {
		path := filepath.Join(dir, name, "hosts.toml")
		// A folder with anything else in it holds that registry's
		// certificates or settings, which a hosts.toml would put out of use.
		if _, ours := note.Files[path]; !ours {
			if in, _ := os.ReadDir(filepath.Dir(path)); len(in) > 0 {
				kept = append(kept, name)
				continue
			}
		}
		server := name
		if name == "docker.io" {
			server = "registry-1.docker.io"
		}
		content := fmt.Sprintf("%sserver = \"https://%s\"\n\n[host.%q]\n  capabilities = [\"pull\", \"resolve\"]\n", engineFileHead, server, note.Gateway)
		if e.own(note, save, path, content) {
			set = append(set, name)
		}
	}
	for path := range note.Files {
		if filepath.Base(path) == "hosts.toml" && !slices.Contains(registries, filepath.Base(filepath.Dir(path))) {
			e.disown(note, path)
		}
	}
	if len(set) > 0 {
		e.say("containerd pulls %s through the gateway", strings.Join(set, ", "))
	}
	if len(kept) > 0 {
		e.say("containerd's settings for %s were there already and are left", strings.Join(kept, ", "))
	}
	return true
}
