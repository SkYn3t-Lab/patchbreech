// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// The services of a Docker swarm. A service is updated as a whole, through a
// manager, and the swarm replaces its containers itself (Docker Engine API,
// ServiceList and ServiceUpdate).

// swarmService is the label the swarm puts on each container of a service
// (moby, daemon/cluster/executor/container: "com.docker.swarm" + ".service.id").
const swarmService = "com.docker.swarm.service.id"

const (
	serviceUnpinned = "the swarm did not record which image it runs (it could not ask the registry when the service was made); give it its image again with docker service update --image"
	servicePinned   = "its image is named by a digest alone, which can never change"
)

type service struct {
	ID      string
	Version struct{ Index uint64 }
	// Spec is kept as it came: an update sends all of it back.
	Spec         json.RawMessage
	UpdateStatus *struct{ State, StartedAt, Message string }
}

type serviceSpec struct {
	Name, image string
	labels      map[string]string
	all         map[string]any
}

func (s service) read() (serviceSpec, error) {
	var out serviceSpec
	dec := json.NewDecoder(bytes.NewReader(s.Spec))
	dec.UseNumber()
	if err := dec.Decode(&out.all); err != nil {
		return out, fmt.Errorf("what the swarm says of the service %s was not understood: %w", s.ID, err)
	}
	out.Name, _ = out.all["Name"].(string)
	task, _ := out.all["TaskTemplate"].(map[string]any)
	container, _ := task["ContainerSpec"].(map[string]any)
	out.image, _ = container["Image"].(string)
	// A label of the service itself wins over one of its containers.
	out.labels = map[string]string{}
	for _, from := range []any{container["Labels"], out.all["Labels"]} {
		labels, _ := from.(map[string]any)
		for k, v := range labels {
			if text, ok := v.(string); ok {
				out.labels[k] = text
			}
		}
	}
	return out, nil
}

// swarmRole says whether this engine is in a swarm, and as a manager. An
// engine that cannot say is in none.
func (d *Docker) swarmRole(ctx context.Context) (active, manager bool) {
	var info struct {
		Swarm struct {
			LocalNodeState   string
			ControlAvailable bool
		}
	}
	if d.podman || d.call(ctx, "GET", "/info", nil, nil, &info) != nil {
		return false, false
	}
	return info.Swarm.LocalNodeState == "active", info.Swarm.ControlAvailable
}

// services lists the services a run with these options looks after.
func (d *Docker) services(ctx context.Context, o Options) ([]service, []Summary, error) {
	var all []service
	if err := d.call(ctx, "GET", "/services", nil, nil, &all); err != nil {
		return nil, nil, fmt.Errorf("the services of the swarm cannot be listed: %w", err)
	}
	var out []service
	var rows []Summary
	for _, s := range all {
		spec, err := s.read()
		if err != nil {
			return nil, nil, err
		}
		row := Summary{ID: s.ID, Names: []string{"/" + spec.Name}, Image: strings.SplitN(spec.image, "@", 2)[0], Labels: spec.labels, State: "running"}
		if spec.Name != "" && spec.image != "" && selected(row, spec.Name, o) {
			out, rows = append(out, s), append(rows, row)
		}
	}
	return out, rows, nil
}

// swarmSession looks at every service once, after the containers.
func swarmSession(ctx context.Context, d *Docker, o Options, res *Result) {
	active, manager := d.swarmRole(ctx)
	switch {
	case !active:
		return
	case !manager:
		logs.Logf("info", "This machine is a worker of a swarm, so nothing is done about services here: run patchbreech against a manager to update them")
		return
	}
	list, rows, err := d.services(ctx, o)
	if err != nil {
		logs.Logf("error", err.Error())
		res.Failed++
		return
	}
	for i, s := range list {
		if ctx.Err() != nil {
			return
		}
		name := rows[i].Name()
		res.Scanned++
		if o.Progress != nil {
			o.Progress()
		}
		outcome, err := d.serviceRun(ctx, o, s)
		switch {
		case err != nil:
			logs.Logf("error", fmt.Sprintf("Unable to update the service %q: %v. Proceeding to next.", name, err))
			res.Failed++
		case outcome == "updated":
			res.Updated++
		case outcome == "available":
			res.Available++
		case outcome == "skipped":
			res.Skipped++
		}
		o.Ran.tell(name, outcome, err)
	}
}

func (d *Docker) serviceRun(ctx context.Context, o Options, s service) (string, error) {
	spec, err := s.read()
	if err != nil {
		return "", err
	}
	name, was, pinned := spec.Name, spec.image, ""
	if base, digest, ok := strings.Cut(spec.image, "@"); ok {
		was, pinned = base, digest
	}
	report := func(target, blocked string) {
		if o.Report != nil {
			o.Report(model.Update{Provider: "container", Name: name, Current: was + " (" + short(pinned) + ")", Target: target, Blocked: blocked})
		}
	}
	// ParseRef gives no tag to an image named by its digest alone, and
	// "latest" to one that names neither.
	switch {
	case ParseRef(spec.image).Tag == "":
		report("", servicePinned)
		return "skipped", nil
	case pinned == "":
		report("", serviceUnpinned)
		logs.Logf("warn", "Skipping the service "+name+": "+serviceUnpinned)
		return "skipped", nil
	}
	ref := ParseRef(was)
	cred := LoadCred(ref.Registry)
	if wanted(spec.labels, "no-pull", o.NoPull, o) {
		return "fresh", nil
	}
	remote, err := d.RemoteDigest(ctx, ref, cred)
	if err != nil {
		return "", fmt.Errorf("cannot ask the registry about %s: %w", was, err)
	}
	if remote == pinned {
		return "fresh", nil
	}
	if across, err := crossesBetween(ctx, ref, cred, pinned, remote, d.arch); err != nil {
		return "", err
	} else if across != "" {
		report(short(remote), containerMigration(across))
		logs.Logf("warn", "Skipping the service "+name+": "+containerMigration(across))
		return "skipped", nil
	}
	if wait := d.waiting(ctx, ref, cred, spec.labels, o.MinAge); wait != "" {
		report(short(remote), wait)
		logs.Logf("info", "Skipping the service "+name+": "+wait)
		return "skipped", nil
	}
	held := ""
	if v, _ := label(spec.labels, "monitor-only"); v == "true" {
		held = containerReportOnly
	}
	if held != "" || wanted(spec.labels, "monitor-only", o.MonitorOnly, o) {
		logs.Logf("info", "Update available for the service "+name+" ("+was+"); "+unchanged(held))
		report(short(remote), held)
		return "available", nil
	}

	task := spec.all["TaskTemplate"].(map[string]any)
	// The tag is written out, so that it is followed the next time too.
	task["ContainerSpec"].(map[string]any)["Image"] = withLatest(was) + "@" + remote
	hdr := map[string]string{}
	if cred != nil {
		hdr["X-Registry-Auth"] = registryAuth(ref.Registry, cred)
	}
	started := ""
	if s.UpdateStatus != nil {
		started = s.UpdateStatus.StartedAt
	}
	logs.Logf("info", "Updating the service "+name+" to "+short(remote))
	resp, err := d.do(ctx, "POST", "/services/"+url.PathEscape(s.ID)+"/update",
		url.Values{"version": {strconv.FormatUint(s.Version.Index, 10)}, "registryAuthFrom": {"spec"}}, spec.all, hdr)
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	if err := d.serviceRolled(ctx, s.ID, name, started, o); err != nil {
		return "", err
	}
	return "updated", nil
}

// serviceRolled waits for the swarm to finish replacing the tasks. What
// happens when a new task fails is the service's own update setting: the
// swarm pauses, goes on or rolls back, and the outcome is told here.
func (d *Docker) serviceRolled(ctx context.Context, id, name, before string, o Options) error {
	limit := time.Duration(o.HealthTimeout) * time.Second
	until := time.Now().Add(limit)
	for {
		var s service
		if err := d.call(ctx, "GET", "/services/"+url.PathEscape(id), nil, nil, &s); err != nil {
			return err
		}
		// The status of an earlier update stays until this one has begun.
		if u := s.UpdateStatus; u != nil && u.StartedAt != before {
			switch {
			case u.State == "completed":
				return nil
			case u.State == "rollback_completed":
				return fmt.Errorf("the new version failed and the swarm went back to the old one, as the service's settings say: %s", u.Message)
			case u.State == "paused" || u.State == "rollback_paused":
				return fmt.Errorf("the new version failed and the swarm paused the update, as the service's settings say (%s); to go back: docker service update --rollback %s", u.Message, name)
			}
		}
		if time.Now().After(until) {
			return fmt.Errorf("the swarm had not finished the update after %s and goes on with it; see docker service ps %s, or allow more time with --health-timeout", limit, name)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// withLatest is an image name with its tag written out.
func withLatest(image string) string {
	if !strings.Contains(image[strings.LastIndex(image, "/")+1:], ":") {
		return image + ":latest"
	}
	return image
}

func registryAuth(registry string, cred *Cred) string {
	login := map[string]string{"username": cred.User, "password": cred.Pass, "serveraddress": registry}
	if cred.Identity != "" {
		login = map[string]string{"identitytoken": cred.Identity, "serveraddress": registry}
	}
	b, _ := json.Marshal(login)
	return base64.URLEncoding.EncodeToString(b)
}

// crossesBetween is crossesDatabase for two images that only the registry
// has: the one running and the one the tag has now.
func crossesBetween(ctx context.Context, ref Ref, cred *Cred, was, now, arch string) (string, error) {
	read := func(digest string) (map[string]any, error) {
		at := ref
		at.Tag = digest
		config, err := RemoteConfig(ctx, at, cred, arch)
		if err == nil && config == nil {
			err = errors.New("it has no image for " + arch)
		}
		if err != nil {
			return nil, fmt.Errorf("the registry does not say what the image %s@%s is, so it is not known whether it holds a database: %w", ref.Familiar(), short(digest), err)
		}
		return config, nil
	}
	old, err := read(was)
	if err != nil || len(databaseInside(old)) == 0 {
		return "", err
	}
	next, err := read(now)
	if err != nil {
		return "", err
	}
	return crossesDatabase(old, next), nil
}
