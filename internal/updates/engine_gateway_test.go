// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build !windows

package updates

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// standIn answers for "dockerd --validate" and for "docker info".
type standIn struct{ m *engineMachine }

func (s standIn) Run(_ context.Context, name string, _ ...string) (string, error) {
	if name == "docker" {
		return s.m.mirrors, nil
	}
	return "", s.m.check
}

type engineMachine struct {
	t       *testing.T
	root    string
	gateway *httptest.Server
	reloads int
	mirrors string // what the running engine uses
	check   error
	said    string
}

func newEngineMachine(t *testing.T) *engineMachine {
	m := &engineMachine{t: t, root: t.TempDir()}
	m.gateway = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `{"mirrored_registries":["docker.io","ghcr.io","../../x"]}`)
	}))
	t.Cleanup(m.gateway.Close)
	return m
}

func (m *engineMachine) write(path, text string) {
	m.t.Helper()
	full := m.root + path
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		m.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(text), 0o640); err != nil {
		m.t.Fatal(err)
	}
}

func (m *engineMachine) text(path string) string {
	b, err := os.ReadFile(m.root + path)
	if errors.Is(err, os.ErrNotExist) {
		return "(no file)"
	}
	return string(b)
}

func (m *engineMachine) docker(words string) {
	m.write("/usr/bin/dockerd", "")
	m.write("/var/run/docker.pid", "4321")
	m.write("/proc/4321/cmdline", strings.ReplaceAll(words, " ", "\x00")+"\x00")
}

func (m *engineMachine) run(proxy string, on bool) bool {
	m.t.Helper()
	e := &engines{root: m.root, x: standIn{m}, pause: func(time.Duration) {}, reload: func(pid int) error {
		if pid != 4321 {
			m.t.Errorf("signal to process %d", pid)
		}
		m.reloads++
		// As Docker does: a list that the file does not name stays as it was.
		var file map[string]json.RawMessage
		if text := m.text(daemonJSON); text != "(no file)" {
			if err := json.Unmarshal([]byte(text), &file); err != nil {
				m.t.Error(err)
			}
		}
		if list, named := file["registry-mirrors"]; named {
			m.mirrors = string(list)
		}
		return nil
	}}
	done := e.apply(context.Background(), proxy, on, m.root+"/agent.json.engine-gateway")
	m.said = strings.Join(e.said, "; ")
	return done
}

func TestDockerGatewayKeepsWhatIsThereAndTakesItsOwnBack(t *testing.T) {
	const before = `{"log-driver": "journald", "registry-mirrors": ["https://mirror.example.com"]}`
	for name, had := range map[string]string{"a file": before, "no file": ""} {
		t.Run(name, func(t *testing.T) {
			m := newEngineMachine(t)
			m.docker("/usr/bin/dockerd -H fd://")
			want := "(no file)"
			if had != "" {
				m.write(daemonJSON, had)
				want = had
			}
			at := m.gateway.URL
			m.run(at, true)
			got := m.text(daemonJSON)
			for _, part := range []string{`"` + at + `"`, `"` + strings.TrimPrefix(at, "http://") + `"`, "insecure-registries"} {
				if !strings.Contains(got, part) {
					t.Fatalf("no %s in %s (%s)", part, got, m.said)
				}
			}
			if had != "" {
				if !strings.Contains(got, "journald") || !strings.Contains(got, "mirror.example.com") {
					t.Fatalf("a setting was lost: %s", got)
				}
				if info, _ := os.Stat(m.root + daemonJSON); info.Mode().Perm() != 0o640 {
					t.Fatalf("mode %v", info.Mode())
				}
			}
			m.run(at, true)
			if m.reloads != 1 || m.text(daemonJSON) != got {
				t.Fatalf("a second start changed something: %d reloads", m.reloads)
			}
			m.run(at, false)
			if m.text(daemonJSON) != want || m.text("/agent.json.engine-gateway") != "(no file)" {
				t.Fatalf("not as it was: %s", m.text(daemonJSON))
			}
			if strings.Contains(m.mirrors, at) || had != "" && !strings.Contains(m.mirrors, "mirror.example.com") {
				t.Fatalf("the running engine uses %s (%s)", m.mirrors, m.said)
			}
		})
	}
}

func TestDockerGatewayNewAddressAndAnEditInBetween(t *testing.T) {
	m := newEngineMachine(t)
	other := newEngineMachine(t)
	m.docker("dockerd")
	m.run(m.gateway.URL, true)
	m.run(other.gateway.URL, true)
	got := m.text(daemonJSON)
	if strings.Contains(got, m.gateway.URL) || !strings.Contains(got, other.gateway.URL) {
		t.Fatal(got)
	}
	m.write(daemonJSON, strings.Replace(got, "{", "{\n\"debug\": true,", 1))
	m.run(other.gateway.URL, false)
	got = m.text(daemonJSON)
	if !strings.Contains(got, `"debug": true`) || strings.Contains(got, "registr") {
		t.Fatal(got)
	}
}

func TestDockerGatewayLeavesAlone(t *testing.T) {
	for name, c := range map[string]struct {
		file, words, say string
		check            error
	}{
		"not JSON":             {"{oops", "dockerd", "cannot be read", nil},
		"not an object":        {"null", "dockerd", "cannot be read", nil},
		"not a list":           {`{"registry-mirrors": "x"}`, "dockerd", "not a list", nil},
		"set on command line":  {"{}", "dockerd --registry-mirror=https://mirror.example.com", "--registry-mirror", nil},
		"another config file":  {"{}", "dockerd --config-file /srv/docker.json", "--config-file", nil},
		"refused by dockerd":   {"{}", "dockerd", "own check", errors.New("bad")},
		"not dockerd any more": {"{}", "bash", "no running Docker", nil},
	} {
		t.Run(name, func(t *testing.T) {
			m := newEngineMachine(t)
			m.docker(c.words)
			m.check = c.check
			m.write(daemonJSON, c.file)
			m.run(m.gateway.URL, true)
			if m.text(daemonJSON) != c.file || m.reloads != 0 || !strings.Contains(m.said, c.say) {
				t.Fatalf("file %q, %d reloads, said %q", m.text(daemonJSON), m.reloads, m.said)
			}
		})
	}
}

func TestEngineGatewayThatDoesNotAnswerChangesNothing(t *testing.T) {
	m := newEngineMachine(t)
	m.docker("dockerd")
	m.gateway.Close()
	if m.run(m.gateway.URL, true) || m.text(daemonJSON) != "(no file)" || !strings.Contains(m.said, "did not say") {
		t.Fatal(m.said)
	}
}

const criTOML = `version = 3
[plugins.'io.containerd.cri.v1.images'.registry]
  config_path = '/etc/containerd/certs.d:/etc/docker/certs.d'
`

func TestContainerdGateway(t *testing.T) {
	m := newEngineMachine(t)
	m.write(containerdTOML, criTOML)
	m.write("/etc/containerd/certs.d/ghcr.io/hosts.toml", "theirs")
	m.run(m.gateway.URL, true)
	got := m.text("/etc/containerd/certs.d/docker.io/hosts.toml")
	if !strings.Contains(got, `server = "https://registry-1.docker.io"`) || !strings.Contains(got, `[host."`+m.gateway.URL+`"]`) {
		t.Fatalf("%s (%s)", got, m.said)
	}
	if m.text("/etc/containerd/certs.d/ghcr.io/hosts.toml") != "theirs" || m.text("/etc/x/hosts.toml") != "(no file)" {
		t.Fatal(m.said)
	}
	m.run("", false)
	if m.text("/etc/containerd/certs.d/docker.io/hosts.toml") != "(no file)" || m.text("/etc/containerd/certs.d/ghcr.io/hosts.toml") != "theirs" {
		t.Fatal(m.said)
	}
}

func TestContainerdWithoutConfigPath(t *testing.T) {
	for toml, say := range map[string]string{
		"version = 2\n":              "config_path is not set",
		`disabled_plugins = ["cri"]`: "no Docker",
	} {
		m := newEngineMachine(t)
		m.write(containerdTOML, toml)
		m.run(m.gateway.URL, true)
		if !strings.Contains(m.said, say) || m.text("/agent.json.engine-gateway") != "(no file)" {
			t.Errorf("%q: %s", toml, m.said)
		}
	}
}

func TestAFileThatCannotBeRewrittenStaysTheAgentsOwn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hosts.toml")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	note := &engineNote{Files: map[string]string{path: "old"}}
	e := &engines{}
	if e.own(note, func() bool { return false }, path, "new") || note.Files[path] != "old" {
		t.Errorf("the note now says %q", note.Files[path])
	}
	e.disown(note, path)
	if _, err := os.Stat(path); err == nil {
		t.Error("the agent's own file was left behind")
	}
}

func TestPodmanGateway(t *testing.T) {
	m := newEngineMachine(t)
	m.write("/usr/bin/podman", "")
	m.write("/etc/containers/registries.conf", "unqualified-search-registries = [\"docker.io\"]\n")
	m.run(m.gateway.URL, true)
	got := m.text(podmanDropIn)
	if !strings.Contains(got, `location = "`+strings.TrimPrefix(m.gateway.URL, "http://")+`"`) || !strings.Contains(got, "insecure = true") {
		t.Fatalf("%s (%s)", got, m.said)
	}
	m.run(m.gateway.URL, false)
	if m.text(podmanDropIn) != "(no file)" {
		t.Fatal(m.said)
	}
	m.write("/etc/containers/registries.conf.d/theirs.conf", "[[registry]]\nlocation = \"docker.io\"\n")
	m.run(m.gateway.URL, true)
	if m.text(podmanDropIn) != "(no file)" || !strings.Contains(m.said, "already has settings") {
		t.Fatal(m.said)
	}
}
