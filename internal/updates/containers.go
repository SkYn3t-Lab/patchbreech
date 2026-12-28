// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// watchtowerPrefix is what the labels of Watchtower begin with.
const watchtowerPrefix = "com.centurylinklabs.watchtower."

// label reads a container label that says how it is to be updated: this
// program's own, or else the one Watchtower has for the same thing, so that
// a container left out or watched only under Watchtower stays so here
// without a change to its compose file. The names after the prefix are the
// same in both. This program's own label wins where a container has both.
func label(labels map[string]string, key string) (string, bool) {
	if v, ok := labels["patchbreech."+key]; ok {
		return v, ok
	}
	v, ok := labels[watchtowerPrefix+key]
	return v, ok
}

// watchtowerOnly is why a container is not updated because of a Watchtower
// label for something this program does not do, or nothing. Its owner asked
// for a command to run before or after an update, or for no image to be
// pulled; to update it all the same would be to do what they asked not to
// have done. "patchbreech.enable=true" on the container says to go ahead.
func watchtowerOnly(labels map[string]string) string {
	if labels["patchbreech.enable"] == "true" {
		return ""
	}
	if labels[watchtowerPrefix+"no-pull"] == "true" {
		return containerNoPull
	}
	for _, hook := range []string{"pre-update", "post-update", "pre-check", "post-check"} {
		if labels[watchtowerPrefix+"lifecycle."+hook] != "" {
			return containerHook
		}
	}
	return ""
}

type Options struct {
	Names             []string
	Scope             string
	LabelEnable       bool
	MonitorOnly       bool
	NoPull            bool
	Cleanup           bool
	IncludeStopped    bool
	IncludeRestarting bool
	StopTimeout       int
	Settle            int
	HealthTimeout     int
	Progress          func()             // called as each container is taken up
	Report            func(model.Update) // called for each finding when only looking
}

type Result struct {
	Scanned, Updated, Failed, Skipped, Available int
}

// selected decides whether a container is in this instance's care.
func selected(s Summary, name string, o Options) bool {
	if len(o.Names) > 0 {
		found := false
		for _, n := range o.Names {
			found = found || n == name
		}
		if !found {
			return false
		}
	}
	enable, has := label(s.Labels, "enable")
	if has && enable == "false" || o.LabelEnable && enable != "true" {
		return false
	}
	// A container that carries a scope belongs to the instance started
	// with that scope and to no other.
	if scope, _ := label(s.Labels, "scope"); scope != o.Scope {
		return false
	}
	switch s.State {
	case "running":
		return true
	case "restarting":
		return o.IncludeRestarting
	case "created", "exited":
		return o.IncludeStopped
	}
	return false
}

// Session checks every selected container once and updates the stale ones.
func Session(ctx context.Context, d *Docker, o Options) Result {
	var res Result
	list, err := d.List(ctx, o.IncludeStopped)
	if err != nil {
		logs.Logf("error", "Cannot list containers: "+err.Error())
		res.Failed++
		return res
	}
	self, _ := os.Hostname()
	list = ordered(list)
	// Containers that live inside another container's network namespace
	// lose their network when that container is replaced.
	sharers := map[string]string{}
	for _, s := range list {
		if peer, ok := strings.CutPrefix(s.HostConfig.NetworkMode, "container:"); ok && len(s.Names) > 0 {
			sharers[peer] = strings.TrimPrefix(s.Names[0], "/")
		}
	}
	updated := map[string]bool{}
	for _, s := range list {
		if ctx.Err() != nil {
			break
		}
		if len(s.Names) == 0 {
			continue
		}
		name := strings.TrimPrefix(s.Names[0], "/")
		if !selected(s, name, o) {
			continue
		}
		res.Scanned++
		if o.Progress != nil {
			o.Progress()
		}
		if self != "" && strings.HasPrefix(s.ID, self) {
			logs.Logf("info", "Skipping "+name+": this is patchbreech itself")
			res.Skipped++
			continue
		}
		sharer := sharers[s.ID]
		if sharer == "" {
			sharer = sharers[name]
		}
		if sharer != "" {
			logs.Logf("warn", "Skipping "+name+": "+sharer+" uses its network namespace, and updating one without the other is not supported yet")
			res.Skipped++
			continue
		}
		outcome, err := process(ctx, d, o, s)
		if outcome == "updated" {
			updated[serviceKey(s, s.Labels[composeService])] = true
		} else if err == nil && s.State == "running" {
			// Compose's "restart: true" on a dependency: restart this
			// container because something it depends on was just replaced.
			for _, dep := range dependencies(s) {
				if dep.restart && updated[serviceKey(s, dep.service)] {
					logs.Logf("info", "Restarting /"+name+": it depends on "+dep.service+", which was updated")
					if rerr := d.Restart(ctx, s.ID, o.StopTimeout); rerr != nil {
						logs.Logf("warn", "Could not restart "+name+": "+rerr.Error())
					}
					break
				}
			}
		}
		switch {
		case err != nil:
			logs.Logf("error", fmt.Sprintf("Unable to update container %q: %v. Proceeding to next.", "/"+name, err))
			res.Failed++
		case outcome == "updated":
			res.Updated++
		case outcome == "available":
			res.Available++
		case outcome == "skipped":
			res.Skipped++
		}
	}
	return res
}

func process(ctx context.Context, d *Docker, o Options, s Summary) (string, error) {
	c, err := d.Inspect(ctx, s.ID)
	if err != nil {
		return "", err
	}
	name := strings.TrimPrefix(c.Name, "/")
	refText, _ := c.Config["Image"].(string)
	report := func(target, blocked string) {
		if o.Report != nil {
			o.Report(model.Update{Provider: "container", Name: name, Current: strings.SplitN(refText, "@", 2)[0] + " (" + short(c.Image) + ")", Target: target, Blocked: blocked})
		}
	}
	if refText == "" || strings.HasPrefix(refText, "sha256:") {
		report("", containerNoTag)
		logs.Logf("warn", "Skipping "+name+": it was started from an image ID, which names no tag to follow")
		return "skipped", nil
	}
	ref := ParseRef(refText)
	if ref.Digest != "" {
		report("", ContainerPinned)
		logs.Logf("warn", "Skipping "+name+": "+refText+" is pinned by digest and can never change; update the pin by hand")
		return "skipped", nil
	}
	if auto, _ := c.HostConfig["AutoRemove"].(bool); auto {
		logs.Logf("info", "Skipping "+name+": it removes itself when stopped")
		return "skipped", nil
	}
	old, err := d.Image(ctx, c.Image)
	if err != nil {
		return "", err
	}
	monitorOnly, held := o.MonitorOnly, ""
	if why := watchtowerOnly(s.Labels); why != "" {
		monitorOnly, held = true, why
	}
	if v, _ := label(s.Labels, "monitor-only"); v == "true" {
		monitorOnly, held = true, containerReportOnly
	}
	cred := LoadCred(ref.Registry)

	// A move that is not done is told of when the container has all that its
	// own tag brings, and never keeps it from that.
	newest := func() (string, error) { return "fresh", nil }
	if line, follows := s.Labels[followLabel]; follows && !o.NoPull {
		move, err := followTags(ctx, d, c, old, ref, cred, line)
		if err != nil {
			return "", err
		}
		switch {
		case move.blocked != "":
			newest = func() (string, error) {
				report(move.tag, move.blocked)
				logs.Logf("warn", "Skipping "+name+": "+move.blocked)
				return "skipped", nil
			}
		case move.tag != "" && monitorOnly:
			logs.Logf("info", "Update available for "+name+" ("+refText+"): "+move.tag+"; it is monitor-only, so nothing was changed")
			report(move.tag, held)
			return "available", nil
		case move.tag != "":
			return moveToTag(ctx, d, c, old, ref, cred, move, o)
		}
	}

	if !o.NoPull {
		var local []string
		for _, rd := range old.RepoDigests {
			if p := ParseRef(rd); p.Registry == ref.Registry && p.Repo == ref.Repo {
				local = append(local, p.Digest)
			}
		}
		if len(local) == 0 {
			return rebuild(ctx, d, c, old, s.Labels, refText, monitorOnly, held, report, o)
		}
		remote, err := RemoteDigest(ctx, ref, cred)
		if err == nil {
			for _, l := range local {
				if l == remote {
					return newest()
				}
			}
		} else if cred == nil && nowhere(err) {
			// An engine that keeps its images in containerd's store gives an
			// image that was built here a digest of its name as well, so only
			// the registry's answer tells it from one that was pulled.
			if args, aerr := composeArgs(s.Labels); aerr == nil {
				if _, perr := planOf(ctx, d.sock, args, s.Labels[composeService]); perr == nil {
					return rebuild(ctx, d, c, old, s.Labels, refText, monitorOnly, held, report, o)
				}
			}
			report("", containerNowhere)
			logs.Logf("info", "Skipping "+name+" ("+refText+"): "+containerNowhere)
			return "skipped", nil
		} else if monitorOnly {
			return "", fmt.Errorf("cannot ask the registry about %s: %w", refText, err)
		} else {
			logs.Logf("warn", "Cannot ask the registry about "+refText+" ("+err.Error()+"); pulling to find out")
		}
		// A tag such as "latest" moves on to the next major version too.
		if len(databaseInside(old.Config)) > 0 {
			next, err := RemoteConfig(ctx, ref, cred, d.arch)
			if err != nil {
				return "", fmt.Errorf("cannot ask the registry which version of the database %s is: %w", refText, err)
			}
			if across := crossesDatabase(old.Config, next); across != "" {
				report(short(remote), containerMigration(across))
				logs.Logf("warn", "Skipping "+name+": "+containerMigration(across))
				return "skipped", nil
			}
		}
		if monitorOnly {
			logs.Logf("info", "Update available for "+name+" ("+refText+"); it is monitor-only, so nothing was changed")
			report(short(remote), held)
			return "available", nil
		}
		if err := d.Pull(ctx, ref, cred); err != nil {
			return "", err
		}
	}
	fresh, err := d.Image(ctx, refText)
	if err != nil {
		return "", err
	}
	if fresh.ID == c.Image {
		return newest()
	}
	if across := crossesDatabase(old.Config, fresh.Config); across != "" {
		report(short(fresh.ID), containerMigration(across))
		logs.Logf("warn", "Skipping "+name+": "+containerMigration(across))
		return "skipped", nil
	}
	if monitorOnly {
		logs.Logf("info", "Update available for "+name+" ("+refText+"); it is monitor-only, so nothing was changed")
		report(short(fresh.ID), held)
		return "available", nil
	}
	logs.Logf("info", "Found new "+refText+" image ("+short(fresh.ID)+")")
	if err := recreate(ctx, d, c, old, fresh, refText, o, nil); err != nil {
		return "", err
	}
	cleanup(ctx, d, old, refText, o)
	return "updated", nil
}

// cleanup removes the image a container ran on under the name was, when asked
// to and nothing else uses it. An engine removes an image with the last name
// it has, and a name beside the container's is one somebody gave it to keep
// it: such an image stays.
func cleanup(ctx context.Context, d *Docker, old *Image, was string, o Options) {
	if !o.Cleanup {
		return
	}
	now, err := d.Image(ctx, old.ID)
	var ae *apiError
	if errors.As(err, &ae) && ae.Status == 404 {
		return
	}
	if err != nil {
		logs.Logf("warn", "Could not look at image "+short(old.ID)+", so it was not removed: "+err.Error())
		return
	}
	for _, tag := range now.RepoTags {
		if ParseRef(tag) != ParseRef(was) {
			logs.Logf("info", "Keeping image "+short(old.ID)+", which is also "+tag)
			return
		}
	}
	logs.Logf("info", "Removing image "+short(old.ID))
	if err := d.RemoveImage(ctx, old.ID); err != nil && !(errors.As(err, &ae) && ae.Status == 409) {
		logs.Logf("warn", "Could not remove image "+short(old.ID)+": "+err.Error())
	}
}

func short(id string) string {
	id = strings.TrimPrefix(id, "sha256:")
	if len(id) > 12 {
		id = id[:12]
	}
	return id
}

// recreate replaces a container with one built from the new image and the
// same settings. The old container is kept, renamed, until the new one has
// started, and is put back if anything fails, "last" included: what is left
// to do once the new container has proved itself.
func recreate(ctx context.Context, d *Docker, c *Container, old, fresh *Image, ref string, o Options, last func() error) error {
	name := strings.TrimPrefix(c.Name, "/")
	body, extra := createBody(ctx, d, c, old, ref)
	// Compose recreates any container whose recorded image differs from
	// the one its tag now names, so the record has to follow the update.
	if labels, ok := body["Labels"].(map[string]any); ok && labels[composeImage] != nil {
		labels[composeImage] = fresh.ComposeDigest(d.arch)
	}
	if c.State.Running {
		logs.Logf("info", "Stopping /"+name+" ("+short(c.ID)+")")
		if err := d.Stop(ctx, c.ID, o.StopTimeout); err != nil {
			return err
		}
	}
	if err := d.Rename(ctx, c.ID, name+"-patchbreech-old"); err != nil {
		return err
	}
	logs.Logf("info", "Creating /"+name)
	id, err := d.Create(ctx, name, body)
	for network, endpoint := range extra {
		if err == nil {
			err = d.Connect(ctx, network, id, endpoint)
		}
	}
	if err == nil && c.State.Running {
		err = d.Start(ctx, id)
	}
	if err == nil && c.State.Running {
		// A container that was already failing its health check before the
		// update is held only to staying up, or it could never be updated.
		wasHealthy := c.State.Health == nil || c.State.Health.Status != "unhealthy"
		err = waitHealthy(ctx, d, id, name, wasHealthy, o)
	}
	if err == nil && last != nil {
		err = last()
	}
	if err != nil {
		// Put the old container back even if the session was canceled.
		back, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if id != "" {
			d.Remove(back, id, true)
		}
		undo := d.Rename(back, c.ID, name)
		if undo == nil && c.State.Running {
			undo = d.Start(back, c.ID)
		}
		if undo != nil {
			return fmt.Errorf("%w; putting the old container back also failed: %v", err, undo)
		}
		return fmt.Errorf("%w; the old container was put back", err)
	}
	return d.Remove(ctx, c.ID, false)
}

// waitHealthy watches a freshly started container until it has proved
// itself: healthy by its own health check, or still up after the settle
// time when it has none. An error means it should be replaced by the old
// container again.
func waitHealthy(ctx context.Context, d *Docker, id, name string, strict bool, o Options) error {
	start := time.Now()
	for {
		n, err := d.Inspect(ctx, id)
		if err != nil {
			return err
		}
		waited := time.Since(start)
		switch {
		case n.State.Restarting || n.RestartCount > 0:
			return fmt.Errorf("the new container keeps restarting")
		case !n.State.Running:
			return fmt.Errorf("the new container exited with status %d", n.State.ExitCode)
		case n.State.Health == nil || !strict:
			if waited >= time.Duration(o.Settle)*time.Second {
				return nil
			}
		case n.State.Health.Status == "healthy":
			return nil
		case n.State.Health.Status == "unhealthy":
			return fmt.Errorf("the new container failed its health check")
		case waited >= healthBudget(n.Config["Healthcheck"], o.HealthTimeout):
			logs.Logf("warn", fmt.Sprintf("The health check of %s had not finished after %s; leaving the new container in place", name, waited.Round(time.Second)))
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// healthBudget is how long a health check can take to reach a verdict by
// its own settings, capped at limit seconds.
func healthBudget(hc any, limit int) time.Duration {
	get := func(key string, def time.Duration) time.Duration {
		if m, ok := hc.(map[string]any); ok {
			if v, ok := m[key].(float64); ok && v > 0 {
				return time.Duration(v)
			}
		}
		return def
	}
	// Docker's defaults: every 30s, 30s each, three failures, no start period.
	retries := int64(get("Retries", 3))
	budget := get("StartPeriod", 0) + get("Interval", 30*time.Second)*time.Duration(retries+1) + get("Timeout", 30*time.Second)
	if max := time.Duration(limit) * time.Second; budget > max {
		budget = max
	}
	return budget
}

const (
	composeProject = "com.docker.compose.project"
	composeService = "com.docker.compose.service"
	composeDepends = "com.docker.compose.depends_on"
	composeImage   = "com.docker.compose.image"
)

type dependency struct {
	service string
	restart bool
}

// dependencies reads what Compose recorded on the container:
// "service:condition:restart" entries separated by commas.
func dependencies(s Summary) []dependency {
	var out []dependency
	for _, entry := range strings.Split(s.Labels[composeDepends], ",") {
		parts := strings.Split(entry, ":")
		if parts[0] == "" {
			continue
		}
		out = append(out, dependency{parts[0], len(parts) > 2 && parts[2] == "true"})
	}
	return out
}

func serviceKey(s Summary, service string) string {
	return s.Labels[composeProject] + "/" + service
}

// ordered puts every container after the services it depends on, so that
// a dependency is updated before the things that use it.
func ordered(list []Summary) []Summary {
	index := map[string]int{}
	for i, s := range list {
		if svc := s.Labels[composeService]; svc != "" {
			index[serviceKey(s, svc)] = i
		}
	}
	out := make([]Summary, 0, len(list))
	seen := make([]bool, len(list))
	var visit func(int)
	visit = func(i int) {
		if seen[i] {
			return
		}
		seen[i] = true
		for _, dep := range dependencies(list[i]) {
			if j, ok := index[serviceKey(list[i], dep.service)]; ok {
				visit(j)
			}
		}
		out = append(out, list[i])
	}
	for i := range list {
		visit(i)
	}
	return out
}

// createBody turns an inspected container into a create request for the
// new image. The second value holds the networks beyond the first, which
// the engine accepts only one at a time after creation.
func createBody(ctx context.Context, d *Docker, c *Container, old *Image, ref string) (map[string]any, map[string]map[string]any) {
	cfg := map[string]any{}
	for k, v := range c.Config {
		cfg[k] = v
	}
	// Whatever the container merely inherited from the old image is dropped
	// so that the new image supplies its own value.
	for _, k := range []string{"Cmd", "Entrypoint", "WorkingDir", "User", "Healthcheck", "ExposedPorts", "Volumes", "StopSignal", "Shell", "OnBuild"} {
		if reflect.DeepEqual(cfg[k], old.Config[k]) {
			delete(cfg, k)
		}
	}
	cfg["Env"] = subtract(cfg["Env"], old.Config["Env"])
	if labels, ok := cfg["Labels"].(map[string]any); ok {
		inherited, _ := old.Config["Labels"].(map[string]any)
		kept := map[string]any{}
		for k, v := range labels {
			if iv, ok := inherited[k]; !ok || iv != v {
				kept[k] = v
			}
		}
		cfg["Labels"] = kept
	}
	if h, _ := cfg["Hostname"].(string); h == short(c.ID) {
		delete(cfg, "Hostname")
	}
	cfg["Image"] = ref

	host := map[string]any{}
	for k, v := range c.HostConfig {
		host[k] = v
	}
	mode, _ := host["NetworkMode"].(string)
	if peer, ok := strings.CutPrefix(mode, "container:"); ok {
		// Refer to the peer by name: its ID changes whenever it is updated.
		if p, err := d.Inspect(ctx, peer); err == nil {
			host["NetworkMode"] = "container:" + strings.TrimPrefix(p.Name, "/")
		}
		delete(cfg, "Hostname")
		delete(cfg, "Domainname")
	}
	host["Binds"] = carryVolumes(c, host)

	primary := map[string]any{}
	extra := map[string]map[string]any{}
	for network, settings := range c.NetworkSettings.Networks {
		ep := map[string]any{}
		for _, k := range []string{"IPAMConfig", "Links", "DriverOpts"} {
			if settings[k] != nil {
				ep[k] = settings[k]
			}
		}
		if aliases, ok := settings["Aliases"].([]any); ok {
			kept := []any{}
			for _, a := range aliases {
				if a != short(c.ID) {
					kept = append(kept, a)
				}
			}
			ep["Aliases"] = kept
		}
		// On a bridge the hardware address is private and the engine picks
		// it. Anywhere else the LAN can see it, so it must not change.
		if drv := d.NetworkDriver(ctx, network); drv != "" && drv != "bridge" {
			ep["MacAddress"] = settings["MacAddress"]
		}
		if network == mode || settings["NetworkID"] == mode || len(c.NetworkSettings.Networks) == 1 {
			primary[network] = ep
		} else {
			extra[network] = ep
		}
	}
	if strings.HasPrefix(mode, "container:") || mode == "host" || mode == "none" {
		primary, extra = map[string]any{}, nil
	}
	cfg["HostConfig"] = host
	cfg["NetworkingConfig"] = map[string]any{"EndpointsConfig": primary}
	return cfg, extra
}

// subtract returns the entries of a string list that are absent from base.
func subtract(list, base any) []any {
	in, _ := list.([]any)
	drop := map[any]bool{}
	if b, ok := base.([]any); ok {
		for _, v := range b {
			drop[v] = true
		}
	}
	out := []any{}
	for _, v := range in {
		if !drop[v] {
			out = append(out, v)
		}
	}
	return out
}

// carryVolumes returns the bind list with every anonymous volume of the old
// container added by name, so the new container keeps the same data.
func carryVolumes(c *Container, host map[string]any) []any {
	binds, _ := host["Binds"].([]any)
	covered := map[string]bool{}
	for _, b := range binds {
		if parts := strings.Split(fmt.Sprint(b), ":"); len(parts) > 1 {
			covered[parts[1]] = true
		}
	}
	if mounts, ok := host["Mounts"].([]any); ok {
		for _, m := range mounts {
			if mm, ok := m.(map[string]any); ok {
				covered[fmt.Sprint(mm["Target"])] = true
			}
		}
	}
	out := append([]any{}, binds...)
	for _, m := range c.Mounts {
		if m.Type != "volume" || covered[m.Destination] {
			continue
		}
		bind := m.Name + ":" + m.Destination
		if !m.RW {
			bind += ":ro"
		}
		out = append(out, bind)
	}
	return out
}
