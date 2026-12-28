// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// swap is one container while it, or something it needs, is being replaced.
type swap struct {
	c      *Container
	name   string
	remake bool // made again; otherwise only stopped and started
	runs   bool // it ran before, and so it does if all is undone
	start  bool // it is to run when all is done
	signal string

	body  map[string]any
	extra map[string]map[string]any
	files []file // carried over from inside the old one

	id      string // the new container
	renamed bool   // the old one gave up its name
}

// aside is what a container that is being replaced is called meanwhile.
func aside(name string) string { return name + "-patchbreech-old" }

// prepare gets everything a new container is made from, while nothing has
// been touched yet.
func prepare(ctx context.Context, d *Docker, c *Container, old, fresh *Image, ref string, o Options) (*swap, error) {
	w := &swap{c: c, name: strings.TrimPrefix(c.Name, "/"), remake: true, runs: c.State.Running, start: c.State.Running}
	w.signal, _ = label(textLabels(c.Config), "stop-signal")
	w.body, w.extra = createBody(ctx, d, c, old, ref)
	// Compose recreates any container whose recorded image differs from
	// the one its tag now names, so the record has to follow the update.
	if labels, ok := w.body["Labels"].(map[string]any); ok && labels[composeImage] != nil {
		labels[composeImage] = fresh.ComposeDigest(d.arch)
	}
	var err error
	w.files, err = takeFiles(ctx, d, c)
	return w, err
}

// recreate replaces a container with one built from the new image and the
// same settings, and with it every container that holds on to that very one.
// The old ones are kept, renamed, until the new ones have proved themselves,
// and are put back if anything fails, "last" included: what is left to do once
// the new container is up.
func recreate(ctx context.Context, d *Docker, c *Container, old, fresh *Image, ref string, o Options, last func() error) error {
	if unit := d.unitOf(c, old); unit != "" {
		return restartUnit(ctx, d, c, old, ref, o, unit)
	}
	first, err := prepare(ctx, d, c, old, fresh, ref, o)
	if err != nil {
		return err
	}
	if !c.State.Running && o.ReviveStopped {
		first.start = true
	}
	if o.RemoveVolumes {
		leaveVolumes(first.body["HostConfig"].(map[string]any))
	}
	if o.ties != nil && o.ties.self == c.ID {
		return handOver(ctx, d, first, fresh, o)
	}
	team := []*swap{first}
	if o.ties != nil {
		for _, r := range o.ties.riders(first.name) {
			w, err := ride(ctx, d, r, o)
			if err != nil {
				return fmt.Errorf("%s goes down and comes up with it: %w", nameOf(r.Summary), err)
			}
			if w != nil {
				team = append(team, w)
			}
		}
	}
	if o.NoRestart {
		for _, w := range team {
			w.start = false
		}
	}
	if err := before(ctx, d, c, o); err != nil {
		return err
	}

	err = nil
	for i := len(team) - 1; i >= 0 && err == nil; i-- {
		if w := team[i]; w.runs {
			logs.Logf("info", "Stopping /"+w.name+" ("+short(w.c.ID)+")")
			err = d.StopWith(ctx, w.c.ID, o.StopTimeout, w.signal)
		}
	}
	for i, w := range team {
		if err == nil {
			err = w.bring(ctx, d, o)
			if err != nil && i > 0 {
				err = fmt.Errorf("%s, which goes down and comes up with it: %w", w.name, err)
			}
		}
	}
	if err == nil && last != nil {
		err = last()
	}
	if err != nil {
		return putBack(d, team, err)
	}
	for i := len(team) - 1; i > 0; i-- {
		if w := team[i]; !w.remake {
			o.ties.went[w.name] = true
		} else {
			o.ties.went[w.name], o.ties.now[w.name] = true, w.id
			if rerr := d.Remove(ctx, w.c.ID, false); rerr != nil {
				logs.Logf("warn", "Could not remove the old container "+aside(w.name)+": "+rerr.Error())
			}
		}
	}
	if o.ties != nil {
		o.ties.now[first.name] = first.id
	}
	err = d.Remove(ctx, c.ID, false)
	if o.RemoveVolumes && err == nil {
		for _, m := range c.Mounts {
			if m.Type != "volume" || !madeUpName.MatchString(m.Name) {
				continue
			}
			var ae *apiError
			if verr := d.call(ctx, "DELETE", "/volumes/"+m.Name, nil, nil, nil); verr != nil && !(errors.As(verr, &ae) && (ae.Status == 404 || ae.Status == 409)) {
				logs.Logf("warn", "Could not remove the volume "+short(m.Name)+" of "+first.name+": "+verr.Error())
			}
		}
	}
	if first.start {
		after(ctx, d, first.id, o)
	}
	return err
}

// madeUpName is what an engine calls a volume nobody gave a name.
var madeUpName = regexp.MustCompile(`^[0-9a-f]{64}$`)

// leaveVolumes takes the unnamed volumes out of what a new container is made
// from, also those an earlier update carried over by their names, so that the
// engine gives it new and empty ones.
func leaveVolumes(host map[string]any) {
	if binds, ok := host["Binds"].([]any); ok {
		host["Binds"] = slices.DeleteFunc(slices.Clone(binds), func(b any) bool {
			name, _, _ := strings.Cut(fmt.Sprint(b), ":")
			return madeUpName.MatchString(name)
		})
	}
	if mounts, ok := host["Mounts"].([]any); ok {
		mounts = slices.Clone(mounts)
		for i, m := range mounts {
			asked, _ := m.(map[string]any)
			if source, _ := asked["Source"].(string); asked["Type"] == "volume" && madeUpName.MatchString(source) {
				asked = maps.Clone(asked)
				delete(asked, "Source")
				mounts[i] = asked
			}
		}
		host["Mounts"] = mounts
	}
}

// ride prepares a container that goes down and comes up with another. Nothing
// is what it gives for one that needs no attention.
func ride(ctx context.Context, d *Docker, r rider, o Options) (*swap, error) {
	c, err := d.Inspect(ctx, r.ID)
	if err != nil {
		return nil, err
	}
	name := strings.TrimPrefix(c.Name, "/")
	if d.unitOf(c, nil) != "" {
		// Stopping or making it behind systemd's back is not done.
		if r.remake {
			return nil, errors.New("systemd makes it from its unit file, so patchbreech does not make it again")
		}
		return nil, nil
	}
	if !r.remake {
		// One that is left out of updates, or is started by something else,
		// is not stopped for another's sake either.
		if !c.State.Running || o.NoRestart || !cared(r.Summary, o) {
			return nil, nil
		}
		w := &swap{c: c, name: name, runs: true, start: true}
		w.signal, _ = label(r.Labels, "stop-signal")
		return w, nil
	}
	if auto, _ := c.HostConfig["AutoRemove"].(bool); auto {
		return nil, errors.New("it removes itself when it is stopped, so it could not be put back")
	}
	old, err := d.Image(ctx, c.Image)
	if err != nil {
		return nil, err
	}
	ref, _ := c.Config["Image"].(string)
	// It is made of the image its own name leads to by now, as Compose would.
	fresh, err := d.Image(ctx, ref)
	if err != nil {
		return nil, err
	}
	if across := crossesDatabase(old.Config, fresh.Config); across != "" {
		return nil, errors.New(containerMigration(across))
	}
	return prepare(ctx, d, c, old, fresh, ref, o)
}

// bring has a container up again: the new one in the place of the old, or the
// same one started.
func (w *swap) bring(ctx context.Context, d *Docker, o Options) error {
	if !w.remake {
		logs.Logf("info", "Starting /"+w.name)
		return d.Start(ctx, w.c.ID)
	}
	if err := d.Rename(ctx, w.c.ID, aside(w.name)); err != nil {
		return err
	}
	w.renamed = true
	logs.Logf("info", "Creating /"+w.name)
	id, err := d.Create(ctx, w.name, w.body)
	w.id = id
	for network, endpoint := range w.extra {
		if err == nil {
			err = d.Connect(ctx, network, id, endpoint)
		}
	}
	if err == nil && len(w.files) > 0 {
		err = putFiles(ctx, d, id, w.files)
	}
	if err != nil || !w.start {
		return err
	}
	if err := d.Start(ctx, id); err != nil {
		return err
	}
	// A container that was already failing its health check before the
	// update is held only to staying up, or it could never be updated.
	wasHealthy := w.c.State.Health == nil || w.c.State.Health.Status != "unhealthy"
	if err := waitHealthy(ctx, d, id, w.name, wasHealthy, o); err != nil {
		return err
	}
	return waitReady(ctx, d, id, o)
}

// waitReady waits until a container answers as its label "ready" says it does
// when it can be used: an address on it ("http://:8080/health", "tcp://:5432")
// or a command that ends with 0 in it. For one with no health check of its own.
func waitReady(ctx context.Context, d *Docker, id string, o Options) error {
	c, err := d.Inspect(ctx, id)
	if err != nil {
		return err
	}
	how, _ := label(textLabels(c.Config), "ready")
	if how == "" {
		return nil
	}
	limited, cancel := context.WithTimeout(ctx, time.Duration(o.HealthTimeout)*time.Second)
	defer cancel()
	logs.Logf("info", "Waiting until /"+strings.TrimPrefix(c.Name, "/")+" is ready")
	for {
		why := readyNow(limited, d, c, how)
		if why == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-limited.Done():
			return fmt.Errorf("the new container was not ready after %d seconds: %w", o.HealthTimeout, why)
		case <-time.After(time.Second):
		}
		if c, err = d.Inspect(ctx, id); err != nil {
			return err
		}
		if !c.State.Running {
			return fmt.Errorf("the new container exited with status %d", c.State.ExitCode)
		}
	}
}

// readyNow asks a container once whether it is ready.
func readyNow(ctx context.Context, d *Docker, c *Container, how string) error {
	at, err := url.Parse(how)
	if err != nil || at.Scheme != "http" && at.Scheme != "tcp" {
		res, err := d.Exec(ctx, c.ID, ExecOptions{Limit: 30 * time.Second}, "sh", "-c", how)
		if err == nil && res.Exit != 0 {
			err = fmt.Errorf("its command ended with status %d", res.Exit)
		}
		return err
	}
	if at.Hostname() == "" {
		at.Host = net.JoinHostPort(addressOf(c), at.Port())
	}
	once, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if at.Scheme == "tcp" {
		conn, err := (&net.Dialer{}).DialContext(once, "tcp", at.Host)
		if err == nil {
			conn.Close()
		}
		return err
	}
	req, err := http.NewRequestWithContext(once, "GET", at.String(), nil)
	if err != nil {
		return err
	}
	// Straight to the container, whatever proxy this machine is set to use.
	resp, err := (&http.Transport{DisableKeepAlives: true}).RoundTrip(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("it answered with status %d", resp.StatusCode)
	}
	return nil
}

// addressOf is where a container is reached from its machine: its own address
// on one of its networks, or the machine's when it uses that one's network.
func addressOf(c *Container) string {
	for _, name := range slices.Sorted(maps.Keys(c.NetworkSettings.Networks)) {
		if ip, _ := c.NetworkSettings.Networks[name]["IPAddress"].(string); ip != "" {
			return ip
		}
	}
	return "127.0.0.1"
}

// putBack undoes a replacement that failed: the new containers go, the old
// ones get their names again, and what ran is started, in that order, because
// one can hold on to another. It works on time of its own, for the run may
// have been canceled.
func putBack(d *Docker, team []*swap, why error) error {
	back, cancel := context.WithTimeout(context.Background(), time.Duration(len(team))*time.Minute)
	defer cancel()
	var undo error
	for i := len(team) - 1; i >= 0; i-- {
		w := team[i]
		if w.id != "" {
			d.Remove(back, w.id, true)
		}
		if w.renamed {
			if err := d.Rename(back, w.c.ID, w.name); err != nil && undo == nil {
				undo = err
			}
		}
	}
	for _, w := range team {
		if w.runs {
			if err := d.Start(back, w.c.ID); err != nil && undo == nil {
				undo = err
			}
		}
	}
	if undo != nil {
		return fmt.Errorf("%w; putting the old container back also failed: %v", why, undo)
	}
	return fmt.Errorf("%w; the old container was put back", why)
}
