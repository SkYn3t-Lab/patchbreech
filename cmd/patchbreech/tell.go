// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package main

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/tell"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// round looks after every engine once, and hands what happened to each
// container to whoever asked to be told. A look that an HTTP request asked for
// is answered to that request and sends nothing.
func round(ctx context.Context, engines []*engine, o updates.Options, notify *tell.Notifier, look bool) (updates.Result, []tell.Container) {
	notify.Beat = o.Progress
	var total updates.Result
	var ran []tell.Container
	for _, e := range engines {
		o.Progress()
		if e.name != "" {
			logs.Logf("info", "Looking at the engine "+e.name)
		}
		r, now := updates.Result{Failed: 1}, []tell.Container{{Name: "(all)", State: tell.Failed, Error: "the engine cannot be reached; the log says why"}}
		if err := e.connect(ctx); err != nil {
			logs.Logf("error", "Cannot reach the engine "+e.name+" at "+e.address+": "+err.Error())
		} else {
			o.Reach = e.args()
			r, now = session(ctx, e, o)
		}
		done := []any{"Failed", r.Failed, "Scanned", r.Scanned, "Updated", r.Updated, "Available", r.Available, "Skipped", r.Skipped}
		if e.name != "" {
			done = append([]any{"Engine", e.name}, done...)
		}
		logs.Logf("info", "Session done", done...)
		for _, c := range now {
			c.Name = e.called(c.Name)
			ran = append(ran, c)
		}
		total.Failed += r.Failed
		total.Scanned += r.Scanned
		total.Updated += r.Updated
		total.Available += r.Available
		total.Skipped += r.Skipped
		total.PutOff = append(total.PutOff, r.PutOff...)
	}
	if !look {
		notify.Ran(ctx, &tell.Report{When: time.Now(), Containers: ran})
	}
	return total, ran
}

// what is what an engine is called in a message.
func (e *engine) what() string {
	switch {
	case e.kube != nil:
		return "the Kubernetes cluster"
	case strings.HasPrefix(e.address, "nerdctl://"):
		return "containerd"
	}
	return "the Docker engine at " + e.address
}

// called is a container's name, with its engine's before it when there are
// several.
func (e *engine) called(name string) string {
	if e.name == "" {
		return name
	}
	return e.name + "/" + name
}

// session looks after one engine and says how each container fared.
func session(ctx context.Context, e *engine, o updates.Options) (updates.Result, []tell.Container) {
	// What each container ran before, which the engine forgets once it is
	// replaced.
	before := listed(ctx, e, o)
	found := map[string]model.Update{}
	o.Report = func(u model.Update) { found[u.Name] = u }
	var ran []tell.Container
	o.Ran = func(name, outcome string, err error) { ran = append(ran, entry(name, outcome, err, found[name])) }
	var r updates.Result
	if e.d != nil {
		r = updates.Session(ctx, e.d, o)
	} else {
		r = e.other.Session(ctx, o)
	}
	after := listed(context.WithoutCancel(ctx), e, o)
	for i := range ran {
		c := &ran[i]
		was, is := before[c.Name], after[c.Name]
		c.ImageName, c.CurrentImageID = was.Image, tell.ImageID(was.ImageID)
		if c.State == tell.Updated {
			c.LatestImageID = tell.ImageID(is.ImageID)
		}
		c.Changelog = releaseNotes(is.Labels)
	}
	// A run that came to no container is a failure to tell of too.
	if r.Failed > 0 && len(ran) == 0 {
		ran = append(ran, tell.Container{Name: "(all)", State: tell.Failed, Error: "no container was looked at; the log says why"})
	}
	return r, ran
}

type listedContainer struct {
	Image, ImageID string
	Labels         map[string]string
}

// listed is every container by name. When the engine cannot be asked the
// report goes without the images.
func listed(ctx context.Context, e *engine, o updates.Options) map[string]listedContainer {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var list []updates.Summary
	var err error
	if e.d != nil {
		list, err = e.d.List(ctx, o.IncludeStopped)
	} else {
		list, err = e.other.Chosen(ctx, o)
	}
	out := map[string]listedContainer{}
	if err != nil {
		return out
	}
	for _, s := range list {
		out[s.Name()] = listedContainer{s.Image, s.ImageID, s.Labels}
	}
	return out
}

func entry(name, outcome string, err error, u model.Update) tell.Container {
	c := tell.Container{Name: name, State: tell.Fresh}
	switch {
	case outcome == "skipped":
		c.State, c.Error = tell.Skipped, u.Blocked
		if err != nil {
			c.Error = err.Error()
		}
	case err != nil:
		c.State, c.Error = tell.Failed, logs.Redact(err.Error())
	case outcome == "updated":
		c.State = tell.Updated
	case outcome == "available":
		c.State, c.Error = tell.Stale, u.Blocked
		// The finding names the newer image by its short ID, or a tag.
		if len(u.Target) == 12 && strings.Trim(u.Target, "0123456789abcdef") == "" {
			c.LatestImageID = tell.ImageID(u.Target)
		}
	}
	return c
}

// releaseNotes is where a container's release notes are, when a label says:
// the changelog label, then the image's own. Only a web address is taken.
func releaseNotes(labels map[string]string) string {
	for _, key := range []string{"patchbreech.changelog-url", "com.centurylinklabs.watchtower.changelog-url", "org.opencontainers.image.url", "org.opencontainers.image.documentation", "org.opencontainers.image.source"} {
		v := labels[key]
		u, err := url.Parse(v)
		if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" || u.User != nil || len(v) > 300 || strings.ContainsAny(v, " \n\r\t") {
			continue
		}
		if key == "org.opencontainers.image.source" && u.Host == "github.com" {
			return strings.TrimSuffix(strings.TrimSuffix(v, "/"), ".git") + "/releases"
		}
		return v
	}
	return ""
}
