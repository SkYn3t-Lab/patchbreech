// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Docker talks to the Engine API directly over its unix socket, so the
// binary carries no client library and negotiates the API version itself.
type Docker struct {
	hc      *http.Client
	sock    string
	Ver     string
	arch    string
	drivers map[string]string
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
	d := &Docker{sock: sock, drivers: map[string]string{}}
	d.hc = &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", sock)
		},
	}}
	var v struct{ ApiVersion, Arch string }
	if err := d.call(ctx, "GET", "/version", nil, nil, &v); err != nil {
		return nil, err
	}
	d.Ver, d.arch = v.ApiVersion, v.Arch
	return d, nil
}

func (d *Docker) do(ctx context.Context, method, path string, q url.Values, body any, hdr map[string]string) (*http.Response, error) {
	u := "http://docker"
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
	return &i, d.call(ctx, "GET", "/images/"+ref+"/json", url.Values{"manifests": {"1"}}, nil, &i)
}

// Pull fetches ref and reads the progress stream to its end, because the
// engine reports a failed pull inside that stream with a 200 status.
func (d *Docker) Pull(ctx context.Context, r Ref, cred *Cred) error {
	q := url.Values{"fromImage": {r.Familiar()}, "tag": {r.Tag}}
	hdr := map[string]string{}
	if cred != nil {
		b, _ := json.Marshal(map[string]string{
			"username": cred.User, "password": cred.Pass, "serveraddress": r.Registry,
		})
		hdr["X-Registry-Auth"] = base64.URLEncoding.EncodeToString(b)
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
