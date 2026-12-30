// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build !windows

package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

var oldDigest, newDigest = fakeDigest("old"), fakeDigest("new")

// oneImage is a registry that has app:1 at newDigest, and gives the database
// setting of each of its two versions.
func oneImage(t *testing.T, oldEnv, newEnv string) string {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/v2/app/")
		switch path {
		case "manifests/1", "manifests/" + newDigest:
			w.Header().Set("Docker-Content-Digest", newDigest)
			fmt.Fprintf(w, `{"config":{"digest":%q}}`, fakeDigest("config new"))
		case "manifests/" + oldDigest:
			fmt.Fprintf(w, `{"config":{"digest":%q}}`, fakeDigest("config old"))
		case "blobs/" + fakeDigest("config new"):
			fmt.Fprintf(w, `{"architecture":"amd64","config":{"Env":[%q]}}`, newEnv)
		case "blobs/" + fakeDigest("config old"):
			fmt.Fprintf(w, `{"architecture":"amd64","config":{"Env":[%q]}}`, oldEnv)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	host := strings.TrimPrefix(s.URL, "http://")
	useRegistries(t, RegistryOptions{Plain: []string{host}})
	return host
}

func TestASwarmService(t *testing.T) {
	for _, c := range []struct {
		name, state          string
		monitor              bool
		updated, failed, new int
	}{
		{"updated", "completed", false, 1, 0, 1},
		{"rolled back", "rollback_completed", false, 0, 1, 1},
		{"paused", "paused", false, 0, 1, 1},
		{"only reported", "completed", true, 0, 0, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			host := oneImage(t, "A=1", "A=2")
			sent := ""
			engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				spec := fmt.Sprintf(`{"Name":"web","Mode":{"Replicated":{"Replicas":3}},"TaskTemplate":{"ContainerSpec":{"Image":"%s/app:1@%s"}}}`, host, oldDigest)
				status := ""
				if sent != "" {
					status = fmt.Sprintf(`,"UpdateStatus":{"State":%q,"StartedAt":"now","Message":"why"}`, c.state)
				}
				one := fmt.Sprintf(`{"ID":"s1","Version":{"Index":7},"Spec":%s%s}`, spec, status)
				switch r.URL.Path {
				case "/info":
					io.WriteString(w, `{"Swarm":{"LocalNodeState":"active","ControlAvailable":true}}`)
				case "/services":
					fmt.Fprintf(w, "[%s]", one)
				case "/services/s1":
					io.WriteString(w, one)
				case "/services/s1/update":
					b, _ := io.ReadAll(r.Body)
					sent = string(b)
					if r.URL.Query().Get("version") != "7" {
						t.Error("the version of the service was not sent back")
					}
				default:
					http.NotFound(w, r)
				}
			}))
			defer engine.Close()
			d := &Docker{sock: engine.URL, base: engine.URL, hc: engine.Client(), arch: "amd64"}
			var res Result
			swarmSession(context.Background(), d, Options{MonitorOnly: c.monitor, HealthTimeout: 5}, &res)
			if res.Updated != c.updated || res.Failed != c.failed || strings.Count(sent, "app:1@"+newDigest) != c.new {
				t.Fatalf("%+v, sent %s", res, sent)
			}
			if c.new > 0 && !strings.Contains(sent, `"Replicas":3`) {
				t.Errorf("the rest of the service was not sent back: %s", sent)
			}
		})
	}
}

func TestAWorkerOfASwarmChangesNothing(t *testing.T) {
	engine := httptest.NewServer(engineAnswers(map[string]string{"/info": `{"Swarm":{"LocalNodeState":"active"}}`}, nil))
	defer engine.Close()
	var res Result
	swarmSession(context.Background(), &Docker{base: engine.URL, hc: engine.Client()}, Options{}, &res)
	if res.Scanned != 0 || res.Failed != 0 {
		t.Fatalf("%+v", res)
	}
}

func TestAServicesContainersAreNotChosen(t *testing.T) {
	s := Summary{State: "running", Labels: map[string]string{swarmService: "s1"}}
	if selected(s, "web.1.x", Options{}) {
		t.Fatal("a container of a service was chosen")
	}
}

// Podman says "Health": {"Status": ""} of a container that has no health check.
func TestAContainerWithoutAHealthCheckOnPodman(t *testing.T) {
	for _, status := range []string{`{"Status":"","FailingStreak":0,"Log":null}`, `{"Status":"none"}`, `null`} {
		sock := engineSocket(t)
		l, err := net.Listen("unix", sock)
		if err != nil {
			t.Fatal(err)
		}
		s := &httptest.Server{Listener: l, Config: &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, `{"ApiVersion":"1.41","Id":"abc","State":{"Status":"running","Running":true,"Health":%s},"Config":{}}`, status)
		})}}
		s.Start()
		d, err := NewDocker(context.Background(), sock)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		if err := waitHealthy(ctx, d, "abc", "app", true, Options{HealthTimeout: 600}); err != nil {
			t.Errorf("%s: %v", status, err)
		}
		cancel()
		s.Close()
	}
}

// The second of two containers on one image: the tag has moved on with the first.
func TestWhereAPodmanImageWithoutATagCameFrom(t *testing.T) {
	sock := engineSocket(t)
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	s := &httptest.Server{Listener: l, Config: &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/libpod/images/abc/json") {
			fmt.Fprintf(w, `{"Id":"abc","Digest":%q,"NamesHistory":["localhost/other:2","registry.example.com/app:1"]}`, oldDigest)
			return
		}
		io.WriteString(w, `{"ApiVersion":"1.41","Id":"sha256:abc","RepoTags":[],"RepoDigests":[]}`)
	})}}
	s.Start()
	defer s.Close()
	d, err := NewDocker(context.Background(), sock)
	if err != nil {
		t.Fatal(err)
	}
	if i, err := d.Image(context.Background(), "sha256:abc"); err != nil || len(i.RepoDigests) != 0 {
		t.Errorf("Docker: %v %v", i.RepoDigests, err)
	}
	d.podman, d.libpod = true, "v4.0.0"
	if i, err := d.Image(context.Background(), "sha256:abc"); err != nil || len(i.RepoDigests) != 2 || i.RepoDigests[1] != "registry.example.com/app@"+oldDigest {
		t.Errorf("Podman: %v %v", i.RepoDigests, err)
	}
}

// cluster is an API with one deployment, whose new pods become ready or not.
type cluster struct {
	image   string
	labels  string
	ready   bool
	falls   bool // ready the first time it is asked, and never again
	asked   int
	patches []string
}

func (c *cluster) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer test-token" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	deployment := func() string {
		status := `"observedGeneration":2,"replicas":1,"updatedReplicas":1,"availableReplicas":1`
		if c.falls && c.asked > 1 {
			status = `"observedGeneration":2,"replicas":1,"updatedReplicas":1,"availableReplicas":0`
		} else if !c.ready {
			status = `"observedGeneration":2,"conditions":[{"type":"Progressing","reason":"ProgressDeadlineExceeded","message":"stuck"}]`
		}
		return fmt.Sprintf(`{"metadata":{"name":"web","namespace":"shop","generation":2,"labels":{%s}},"spec":{"replicas":1,"selector":{"matchLabels":{"app":"web"}},"template":{"spec":{"containers":[{"name":"app","image":%q}]}}},"status":{%s}}`, c.labels, c.image, status)
	}
	const one = "/apis/apps/v1/namespaces/shop/deployments"
	switch {
	case r.Method == "PATCH" && r.URL.Path == one+"/web":
		b, _ := io.ReadAll(r.Body)
		c.patches = append(c.patches, r.Header.Get("Content-Type")+" "+string(b))
		io.WriteString(w, deployment())
	case r.URL.Path == one:
		fmt.Fprintf(w, `{"items":[%s]}`, deployment())
	case r.URL.Path == one+"/web":
		c.asked++
		io.WriteString(w, deployment())
	case r.URL.Path == "/api/v1/namespaces/shop/pods":
		fmt.Fprintf(w, `{"items":[{"metadata":{"namespace":"shop","labels":{"app":"web"}},"status":{"containerStatuses":[{"name":"app","imageID":"registry.example.com/app@%s"}]}}]}`, oldDigest)
	default:
		io.WriteString(w, `{"items":[]}`)
	}
}

func TestAKubernetesWorkload(t *testing.T) {
	const asks = `"patchbreech.update":"true"`
	for _, c := range []struct {
		name, labels               string
		update, ready              bool
		updated, available, failed int
		patches                    int
		env                        [2]string
	}{
		{"reported by default", asks, false, true, 0, 1, 0, 0, [2]string{"A=1", "A=2"}},
		{"not asked for by the workload", "", true, true, 0, 1, 0, 0, [2]string{"A=1", "A=2"}},
		{"updated", asks, true, true, 1, 0, 0, 1, [2]string{"A=1", "A=2"}},
		{"set back", asks, true, false, 0, 0, 1, 2, [2]string{"A=1", "A=2"}},
		{"never across a database's version", asks, true, true, 0, 0, 0, 0, [2]string{"PG_MAJOR=16", "PG_MAJOR=17"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			host := oneImage(t, c.env[0], c.env[1])
			api := &cluster{image: host + "/app:1", labels: c.labels, ready: c.ready}
			s := httptest.NewTLSServer(api)
			defer s.Close()
			k := &Kube{server: s.URL, token: "test-token", hc: s.Client(), namespaces: []string{"shop"}, update: c.update}
			var found []model.Update
			res := k.Session(context.Background(), Options{HealthTimeout: 5, Report: func(u model.Update) { found = append(found, u) }})
			if res.Updated != c.updated || res.Available != c.available || res.Failed != c.failed || len(api.patches) != c.patches {
				t.Fatalf("%+v %v %v", res, api.patches, found)
			}
			if c.patches > 0 && (!strings.HasPrefix(api.patches[0], "application/strategic-merge-patch+json ") || !strings.Contains(api.patches[0], "app:1@"+newDigest)) {
				t.Errorf("patch: %s", api.patches[0])
			}
			if c.patches > 1 && !strings.Contains(api.patches[1], "app:1@"+oldDigest) {
				t.Errorf("set back to: %s", api.patches[1])
			}
		})
	}
}

// A container that ends right after its start is ready for a moment.
func TestAKubernetesWorkloadThatStartsAndFalls(t *testing.T) {
	host := oneImage(t, "A=1", "A=2")
	api := &cluster{image: host + "/app:1", labels: `"patchbreech.update":"true"`, ready: true, falls: true}
	s := httptest.NewTLSServer(api)
	defer s.Close()
	k := &Kube{server: s.URL, token: "test-token", hc: s.Client(), namespaces: []string{"shop"}, update: true}
	res := k.Session(context.Background(), Options{HealthTimeout: 2, Settle: 1})
	if res.Failed != 1 || res.Updated != 0 || len(api.patches) != 2 || !strings.Contains(api.patches[1], "app:1@"+oldDigest) {
		t.Fatalf("%+v %v", res, api.patches)
	}
}

func TestAKubeconfig(t *testing.T) {
	s := httptest.NewTLSServer(&cluster{})
	defer s.Close()
	dir := certFiles(t, s)
	text := `apiVersion: v1
# made by hand
clusters:
- cluster:
    certificate-authority: ca.pem
    server: ` + s.URL + `
  name: here
contexts:
- context: {}
  name: empty
- context:
    cluster: here
    user: "me"
  name: mine
current-context: mine
preferences: {}
users:
- name: me
  user:
    token: test-token
`
	write := func(content string) string {
		path := filepath.Join(dir, "config")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	k, err := NewKube(KubeOptions{Config: write(text)})
	if err != nil || k.token != "test-token" {
		t.Fatal(err)
	}
	if _, err := k.Chosen(context.Background(), Options{}); err != nil {
		t.Error(err)
	}
	for _, c := range []struct{ from, to, says string }{
		{"    token: test-token\n", "    exec:\n      command: get-token\n      args:\n      - a\n", "does not run a program"},
		{"    certificate-authority: ca.pem\n", "    insecure-skip-tls-verify: true\n", "--insecure-engine"},
		{"server: https:", "server: http:", "https://"},
		{"current-context: mine", "current-context: other", "no context"},
		{"preferences: {}", "preferences: &a", "part of YAML"},
	} {
		if _, err := NewKube(KubeOptions{Config: write(strings.Replace(text, c.from, c.to, 1))}); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%q: %v", c.to, err)
		}
	}
}

func TestAUnitIsRestartedAndNotMadeAgain(t *testing.T) {
	var said []string
	defer func(was func(context.Context, ...string) error) { systemctl = was }(systemctl)
	for _, c := range []struct {
		name  string
		fails int // how many restarts fail
		says  string
		tags  int
	}{
		{"restarted", 0, "", 0},
		{"old image put back", 1, "the old image was put back", 1},
		{"not even back", 2, "also failed", 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			said = nil
			restarts, tags := 0, 0
			systemctl = func(_ context.Context, args ...string) error {
				said = append(said, strings.Join(args, " "))
				if args[0] == "restart" {
					if restarts++; restarts <= c.fails {
						return errors.New("no")
					}
				}
				return nil
			}
			engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/tag") {
					tags++
					return
				}
				json.NewEncoder(w).Encode(map[string]any{"Id": "new", "State": map[string]any{"Running": true}})
			}))
			defer engine.Close()
			d := &Docker{sock: "/run/podman/podman.sock", base: engine.URL, hc: engine.Client(), podman: true}
			now := &Container{ID: "a", Name: "/web", Config: map[string]any{"Labels": map[string]any{podmanUnit: "web.service"}}}
			err := recreate(context.Background(), d, now, &Image{ID: "sha256:old"}, &Image{}, "example.com/app:1", Options{}, nil)
			if c.says == "" && err != nil || c.says != "" && (err == nil || !strings.Contains(err.Error(), c.says)) || tags != c.tags {
				t.Fatal(err, tags, said)
			}
			if said[1] != "restart -- web.service" {
				t.Error(said)
			}
		})
	}
}

func TestWhoseUnitAndWhichName(t *testing.T) {
	d := &Docker{podman: true}
	image := &Image{Config: map[string]any{"Labels": map[string]any{podmanUnit: "sshd.service"}}}
	c := &Container{Config: image.Config}
	if got := d.unitOf(c, image); got != "" {
		t.Errorf("a label of the image named the unit %q", got)
	}
	for name, good := range map[string]bool{"web.service": true, "app@1.service": true, "-H.service": false, "web.socket": false, "a b.service": false} {
		if unitName.MatchString(name) != good {
			t.Errorf("%q: %v", name, !good)
		}
	}
	if uid, ok := socketOwner("unix:///run/user/1234/podman/podman.sock"); !ok || uid != 1234 {
		t.Error(uid, ok)
	}
	if _, ok := socketOwner("/run/podman/podman.sock"); ok {
		t.Error("root's socket has an owner")
	}
}

func TestContainerdIsOnlyReported(t *testing.T) {
	host := oneImage(t, "A=1", "A=2")
	defer func(was func(context.Context, ...string) (string, error)) { nerdctl = was }(nerdctl)
	nerdctl = func(_ context.Context, args ...string) (string, error) {
		switch strings.Join(args, " ") {
		case "namespace ls -q":
			return "default\nk8s.io\n", nil
		case "--namespace default ps -a -q --no-trunc":
			return "abc\n", nil
		case "--namespace default inspect --mode=dockercompat abc":
			return fmt.Sprintf(`[{"Name":"web","Config":{"Image":"%s/app:1"},"State":{"Status":"running"}}]`, host), nil
		case "--namespace default image inspect " + host + "/app:1":
			return fmt.Sprintf(`[{"RepoDigests":["%s/app@%s"]}]`, host, oldDigest), nil
		}
		return "", fmt.Errorf("nerdctl %v", args)
	}
	var found []model.Update
	res := (&Nerdctl{}).Session(context.Background(), Options{Report: func(u model.Update) { found = append(found, u) }})
	if res.Available != 1 || res.Failed != 0 || len(found) != 1 || found[0].Blocked != nerdctlOnly {
		t.Fatalf("%+v %v", res, found)
	}
}
