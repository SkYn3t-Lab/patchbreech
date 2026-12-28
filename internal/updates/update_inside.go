// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// A patch in place: the packages inside a running container are updated by
// its own system's package manager, and the container is started again.
//
// This is not how containers are kept up to date. A newer image is, or a new
// build of it, and what is changed in a container is gone when it is made
// again. It is for the days between, when a hole is known and the image's
// maker has nothing newer yet. So a job or a policy has to name this kind,
// the container's page says that it was patched and when, and when it has
// been made again since, that the patch is lost.

const (
	inPlaceLimit   = 15 * time.Minute // the longest one command may take
	inPlaceSettles = 20 * time.Second // that a container has to stay up in afterward
)

// patchMade is one container that was patched: which it was, by the name it
// goes under, and when.
type patchMade struct {
	ID    string    `json:"id"`
	Image string    `json:"image"` // the image's ID
	At    time.Time `json:"at"`
	N     int       `json:"n"` // packages
}

// inPlaceKept is the file beside the agent's identity that remembers them.
type inPlaceKept struct {
	mu   sync.Mutex
	File string
}

var PatchedInPlace = &inPlaceKept{}

func (k *inPlaceKept) Read() map[string]patchMade {
	all := map[string]patchMade{}
	if b, err := os.ReadFile(k.File); err == nil {
		json.Unmarshal(b, &all)
	}
	return all
}

// note writes down that a container was patched.
func (k *inPlaceKept) note(name string, p patchMade) {
	if k.File == "" {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	all := k.Read()
	all[name] = p
	if err := hostos.WriteJSON(k.File, all); err != nil {
		logs.Logf("warn", "It could not be written down that a container was patched in place", "container", name, "why", err)
	}
}

// mark says of each container whether it was patched, or was and has been
// made again since from the same image. From another image it is as its
// maker left it, and there is nothing to say.
func (k *inPlaceKept) mark(in *model.Inside) {
	if k.File == "" || in == nil {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	all := k.Read()
	for i := range in.Containers {
		c := &in.Containers[i]
		p, is := all[c.Name]
		switch {
		case !is:
		case p.ID == c.ID:
			c.PatchedAt = p.At
		case p.Image == c.ImageID:
			c.PatchLostAt = p.At
		default:
			delete(all, c.Name)
			hostos.WriteJSON(k.File, all)
		}
	}
}

type insideProvider struct{ sock, proxy string }

func (insideProvider) Name() string { return model.InsideKind }

func (p insideProvider) Present(ctx context.Context) bool {
	if insideOff || imageLookOff {
		return false
	}
	_, err := NewDocker(ctx, p.sock)
	return err == nil
}

// Scan lists one update for each container with packages out of date in it,
// from what the images were last asked. It asks none itself: that is done
// once a day, after a scan (InsideScan).
func (p insideProvider) Scan(ctx context.Context) ([]model.Update, error) {
	d, err := NewDocker(ctx, p.sock)
	if err != nil {
		return nil, err
	}
	in := readInside(ctx, d, insideSeen)
	imageLooks.mu.Lock()
	found := inPlaceOf(in, imageLooks.of)
	imageLooks.mu.Unlock()
	for i := range found {
		if c, err := d.Inspect(ctx, found[i].Name); err == nil && c.HostConfig["ReadonlyRootfs"] == true {
			found[i].Blocked = notWritable
		}
	}
	return found, nil
}

const notWritable = "The files of this container cannot be written, so it can only be made again from a newer image."

func inPlaceOf(in *model.Inside, looks map[string]imageLook) []model.Update {
	var out []model.Update
	for _, c := range in.Containers {
		late := stillLate(systemOnly(looks[c.ImageID].found), c.Packages)
		if c.State != model.InsideRead || len(late) == 0 {
			continue
		}
		u := model.Update{Provider: model.InsideKind, Name: c.Name, Current: c.Image, Target: fmt.Sprintf("%d newer packages in place", len(late))}
		if len(late) == 1 {
			u.Target = "1 newer package in place"
		}
		for _, one := range late {
			u.Security = u.Security || one.Security
			u.CVEs = append(u.CVEs, one.CVEs...)
			if SeverityRank[one.Severity] > SeverityRank[u.Severity] {
				u.Severity = one.Severity
			}
		}
		u.CVEs = TidyCVEs(u.CVEs)
		out = append(out, u)
	}
	return out
}

// systemOnly leaves out what the languages in an image have newer: which
// version of those a program can take is not for its container to decide.
func systemOnly(found []model.Update) (out []model.Update) {
	for _, u := range found {
		if u.Provider != "pip" && u.Provider != "npm" && u.Provider != "gem" {
			out = append(out, u)
		}
	}
	return out
}

func (p insideProvider) Apply(ctx context.Context, updates []model.Update) error {
	d, err := NewDocker(ctx, p.sock)
	if err != nil {
		return err
	}
	var failed []string
	for _, u := range updates {
		if err := patchInPlace(ctx, d, u.Name, p.proxy); err != nil {
			failed = append(failed, u.Name+": "+err.Error())
		}
	}
	if len(failed) > 0 {
		return errors.New(strings.Join(failed, "; "))
	}
	return nil
}

// patchInPlace updates everything the system in one container has something
// newer for, and starts the container again, because what runs in it goes on
// with what it has loaded until then.
func patchInPlace(ctx context.Context, d *Docker, name, proxy string) error {
	c, err := d.Inspect(ctx, name)
	if err != nil {
		return err
	}
	if c.HostConfig["ReadonlyRootfs"] == true {
		return errors.New(notWritable)
	}
	x := containerExec{d, c.ID, ExecOptions{Limit: inPlaceLimit, User: "0:0"}, ""}
	n := 0
	for _, p := range systemProviders(x, proxy) {
		if !p.Present(ctx) {
			continue
		}
		if err := p.(Refresher).Refresh(ctx); err != nil {
			return fmt.Errorf("the package lists of its system could not be fetched: %w", err)
		}
		found, err := ScanOf(ctx, p)
		if err != nil {
			return err
		}
		var take []model.Update
		for _, u := range found {
			if !u.Unfinished {
				take = append(take, u)
			}
		}
		if n = len(take); n == 0 {
			return nil
		}
		if err := p.(Applier).Apply(ctx, take); err != nil {
			return fmt.Errorf("its package manager could not install them all, and what it did install stays until the container is made again: %w", err)
		}
		break
	}
	if n == 0 {
		return errors.New("no package manager in it can install anything")
	}
	PatchedInPlace.note(name, patchMade{c.ID, c.Image, time.Now().UTC(), n})
	insideSeen.forget(c.ID)
	if err := d.Restart(ctx, c.ID, 10); err != nil {
		return fmt.Errorf("its packages are updated, and it could not be started again: %w", err)
	}
	return d.staysUp(ctx, c.ID, inPlaceSettles)
}

// staysUp waits whether a container still runs after a while, and is not
// called unhealthy by its own check.
func (d *Docker) staysUp(ctx context.Context, id string, settle time.Duration) error {
	for until := time.Now().Add(settle); ; {
		var c struct {
			State struct {
				Running, Restarting bool
				ExitCode            int
				Health              *struct{ Status string }
			}
		}
		if err := d.call(ctx, "GET", "/containers/"+id+"/json", nil, nil, &c); err != nil {
			return err
		}
		undo := ". Made again from its image, it is as it was"
		if !c.State.Running || c.State.Restarting {
			return fmt.Errorf("its packages are updated, and it does not run any more (status %d)%s", c.State.ExitCode, undo)
		}
		if c.State.Health != nil && c.State.Health.Status == "unhealthy" {
			return errors.New("its packages are updated, and its own check calls it unhealthy" + undo)
		}
		if !time.Now().Before(until) {
			return nil
		}
		if err := hostos.Pause(ctx, min(settle, 2*time.Second)); err != nil {
			return err
		}
	}
}

// forget has a container read anew.
func (c *insideCache) forget(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.seen, id)
}
