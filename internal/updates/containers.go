// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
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

// Options is how a run is made: which containers it looks at, beside the
// labels on them, and what it does with one that has an update. Names are
// given exactly, by an agent; the patterns are what a person types.
type Options struct {
	Names        []string
	Only         func(name, image string) bool // asked last about each container; nil lets all through
	Like         []*regexp.Regexp              // only those whose name one of these matches whole
	NotLike      []*regexp.Regexp              // none of those
	Labeled      []string                      // only those with one of these labels, "name=value" or "name"
	NotLabeled   []string
	Images       []*regexp.Regexp // only those whose image, with its tag, one of these matches whole
	NotImages    []*regexp.Regexp
	Scope        string // "none" and nothing are the containers without a scope
	LabelEnable  bool
	LabelDecides bool // a label's "false" wins over the option of the same name

	MonitorOnly       bool
	NoPull            bool
	Cleanup           bool
	RemoveVolumes     bool // a replaced container's anonymous volumes go with it, and the new one gets empty ones
	IncludeStopped    bool
	IncludeRestarting bool
	ReviveStopped     bool     // a stopped container that had an update is started
	NoRestart         bool     // the new container is made and left for something else to start
	Self              bool     // the container this program runs in is updated too
	Reach             []string // the options that lead another start of this program to the same engine
	Scan              bool     // only a list of what is pending, for which nothing at all is run
	StopTimeout       int
	Settle            int
	HealthTimeout     int
	HostBefore        string             // a program of this machine run before a container is replaced
	HostAfter         string             // and one run after it
	Progress          func()             // called as each container is taken up
	Report            func(model.Update) // called for each finding when only looking
	Git               GitOptions         // which images are built again from their Git repository
	MinAge            time.Duration      // how old a new image has to be before it is taken
	Disk              DiskLimits         // how much images may take before nothing is pulled
	Ran               Ran                // told how each container fared

	ties *bonds // how the containers hang together, read once a run
}

type Result struct {
	Scanned, Updated, Failed, Skipped, Available int
	// PutOff are the containers whose own command, or this machine's, said
	// that now is not the time.
	PutOff []string
}

// Name is what a person calls the container, or nothing.
func (s Summary) Name() string { return nameOf(s) }

// Chosen is every container a run with these options would look after.
func Chosen(ctx context.Context, d *Docker, o Options) ([]Summary, error) {
	list, err := d.List(ctx, true)
	list = slices.DeleteFunc(list, func(s Summary) bool { return nameOf(s) == "" || !selected(s, nameOf(s), o) })
	if active, manager := d.swarmRole(ctx); err == nil && active && manager {
		var services []Summary
		_, services, err = d.services(ctx, o)
		list = append(list, services...)
	}
	return list, err
}

// Session checks every selected container once and updates the stale ones.
func Session(ctx context.Context, d *Docker, o Options) Result {
	var res Result
	if !o.MonitorOnly && !o.Scan {
		if err := d.DiskAllows(ctx, o.Disk); err != nil {
			logs.Logf("error", err.Error())
			res.Failed++
			return res
		}
	}
	// All of them, because a stopped one can hang on one that runs.
	list, err := d.List(ctx, true)
	if err != nil {
		logs.Logf("error", "Cannot list containers: "+err.Error())
		res.Failed++
		return res
	}
	o.ties = tie(ctx, d, list)
	var chosen []Summary
	var own *Summary
	for _, s := range o.ties.list {
		name := nameOf(s)
		if name == "" || !selected(s, name, o) {
			continue
		}
		if s.ID == o.ties.self {
			own = &s
			continue
		}
		chosen = append(chosen, s)
	}
	if own != nil {
		// Last, because its replacement ends this program.
		chosen = append(chosen, *own)
	}
	// Commands around a check belong to a run that may change something, or
	// that a person made to look; never to a scan.
	around := !o.Scan
	if around {
		for _, s := range chosen {
			checkHook(ctx, d, s, "pre-check")
		}
	}
	updated := map[string]bool{}
	for _, s := range chosen {
		if ctx.Err() != nil {
			break
		}
		name := nameOf(s)
		res.Scanned++
		if o.Progress != nil {
			o.Progress()
		}
		if s.ID == o.ties.self && !o.Self {
			logs.Logf("info", "Skipping "+name+": this is patchbreech itself")
			res.Skipped++
			o.Ran.tell(name, "skipped", errors.New("this is patchbreech itself"))
			continue
		}
		if id := o.ties.now[name]; id != "" {
			s.ID = id
		}
		outcome, err := process(ctx, d, o, s)
		if outcome == "updated" {
			updated[serviceKey(s, s.Labels[composeService])] = true
		} else if err == nil && s.State == "running" && !o.ties.went[name] {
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
		var off *errPutOff
		switch {
		case errors.As(err, &off):
			logs.Logf("info", "Not updating "+name+" now: "+err.Error())
			res.PutOff = append(res.PutOff, name)
			res.Skipped++
			outcome = "skipped"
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
		o.Ran.tell(name, outcome, err)
	}
	if around && ctx.Err() == nil {
		for _, s := range chosen {
			if id := o.ties.now[nameOf(s)]; id != "" {
				s.ID = id
			}
			checkHook(ctx, d, s, "post-check")
		}
	}
	swarmSession(ctx, d, o, &res)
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
	old, err := d.Image(ctx, c.Image)
	if err != nil {
		return "", err
	}
	// systemd makes such a container again itself, so it may well remove
	// itself when it stops.
	unit := d.unitOf(c, old)
	if auto, _ := c.HostConfig["AutoRemove"].(bool); auto && unit == "" {
		logs.Logf("info", "Skipping "+name+": it removes itself when stopped")
		return "skipped", nil
	}
	monitorOnly, held := wanted(s.Labels, "monitor-only", o.MonitorOnly, o), ""
	o.NoPull = wanted(s.Labels, "no-pull", o.NoPull, o)
	if o.ties != nil {
		if why := o.ties.holds(name, o); why != "" {
			monitorOnly, held = true, why
		}
	}
	if v, _ := label(s.Labels, "monitor-only"); v == "true" {
		monitorOnly, held = true, containerReportOnly
	}
	if d.podman {
		o.NoPull = o.NoPull || s.Labels[podmanAuto] == "local"
		why := ""
		switch {
		case unit != "":
			why = d.unitHeld(ctx, unit)
		case o.ties == nil:
		case o.ties.pods[name].IsInfra:
			return "fresh", nil
		case o.ties.pods[name].Pod != "":
			why = containerInPod
		case o.ties.required[name]:
			why = containerRequired
		}
		if why != "" {
			monitorOnly, held = true, why
		}
	}
	if g, err := gitOf(s.Labels, refText, o.Git); err != nil {
		return "", err
	} else if g != nil && unit == "" && !o.NoPull && (o.ties == nil || c.ID != o.ties.self) {
		return followGit(ctx, d, c, old, g, refText, monitorOnly, held, report, o)
	}
	cred := LoadCred(ref.Registry)

	if ref.Digest != "" {
		v, _ := label(s.Labels, "refresh-pin")
		if v != "true" || ref.Tag == "" || o.NoPull || unit != "" || o.ties != nil && c.ID == o.ties.self {
			report("", ContainerPinned)
			logs.Logf("warn", "Skipping "+name+": "+refText+" is pinned by digest and can never change; update the pin by hand, or have it done with the label patchbreech.refresh-pin=true")
			return "skipped", nil
		}
		move, err := followPin(ctx, d, c, old, ref, cred)
		switch {
		case err != nil:
			return "", err
		case move.blocked != "":
			report(short(move.tag), move.blocked)
			logs.Logf("warn", "Skipping "+name+": "+move.blocked)
			return "skipped", nil
		case move.tag == "":
			return "fresh", nil
		case monitorOnly:
			logs.Logf("info", "Update available for "+name+" ("+ref.Familiar()+":"+ref.Tag+" is now "+short(move.tag)+"); "+unchanged(held))
			report(short(move.tag), held)
			return "available", nil
		}
		return moveToTag(ctx, d, c, old, ref, cred, move, o)
	}

	// A move that is not done is told of when the container has all that its
	// own tag brings, and never keeps it from that.
	newest := func() (string, error) { return "fresh", nil }
	if line, follows := s.Labels[followLabel]; follows && unit == "" && !o.NoPull && (o.ties == nil || c.ID != o.ties.self) {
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
		case move.tag != "":
			to := ref
			to.Tag = move.tag
			if wait := d.waiting(ctx, to, cred, s.Labels, o.MinAge); wait != "" {
				// What its own tag brings is still taken, as for a move that
				// cannot be done.
				newest = func() (string, error) {
					report(move.tag, wait)
					logs.Logf("info", "Skipping "+name+": "+move.tag+" "+wait)
					return "skipped", nil
				}
				break
			}
			if monitorOnly {
				logs.Logf("info", "Update available for "+name+" ("+refText+"): "+move.tag+"; it is monitor-only, so nothing was changed")
				report(move.tag, held)
				return "available", nil
			}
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
		remote, err := d.RemoteDigest(ctx, ref, cred)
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
		if wait := d.waiting(ctx, ref, cred, s.Labels, o.MinAge); wait != "" {
			report(short(remote), wait)
			logs.Logf("info", "Skipping "+name+" ("+refText+"): "+wait)
			return "skipped", nil
		}
		if monitorOnly {
			logs.Logf("info", "Update available for "+name+" ("+refText+"); "+unchanged(held))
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
		logs.Logf("info", "Update available for "+name+" ("+refText+"); "+unchanged(held))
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

// unchanged says why a container with an update was left as it is.
func unchanged(held string) string {
	if held == "" || held == containerReportOnly {
		held = "it is monitor-only"
	}
	return held + ", so nothing was changed"
}

func short(id string) string {
	id = strings.TrimPrefix(id, "sha256:")
	if len(id) > 12 {
		id = id[:12]
	}
	return id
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
		// Podman gives a container without a health check an empty status, and
		// Docker's API names "none" for it.
		case n.State.Health == nil || n.State.Health.Status == "" || n.State.Health.Status == "none" || !strict:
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
	if host["Mounts"] != nil {
		host["Mounts"] = carryUnnamed(c, host)
	}
	d.adaptHost(host)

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

// carryUnnamed gives a volume that was asked for as a mount and without a name
// the name the engine made up for it, so that the new container keeps its data
// and is not given an empty one.
func carryUnnamed(c *Container, host map[string]any) any {
	mounts, ok := host["Mounts"].([]any)
	if !ok {
		return host["Mounts"]
	}
	out := make([]any, 0, len(mounts))
	for _, m := range mounts {
		if asked, ok := m.(map[string]any); ok && asked["Type"] == "volume" {
			if source, _ := asked["Source"].(string); source == "" {
				for _, has := range c.Mounts {
					if has.Destination == asked["Target"] && has.Name != "" {
						asked = maps.Clone(asked)
						asked["Source"] = has.Name
						m = asked
					}
				}
			}
		}
		out = append(out, m)
	}
	return out
}
