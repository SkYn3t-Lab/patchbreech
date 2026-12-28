// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"slices"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// bonds is how the containers of a host hang together, by their names, which
// stay the same when a container is made again. It is read once for a run.
type bonds struct {
	list  []Summary // every container, each after what it needs
	needs map[string][]need
	now   map[string]string // the ID of a container that this run made again
	went  map[string]bool   // stopped and started with what it needs
	self  string            // the container this program runs in

	pods     map[string]podmanDetails // Podman's own facts of each container
	required map[string]bool          // containers that others --requires
}

// need is one container that another cannot do without. With remake the other
// holds on to that very container, through its network or a link of Docker's
// first kind, and has to be made again with it. Without, it is enough that the
// other is stopped before and started after.
type need struct {
	name   string
	remake bool
}

// nameOf is a container's name as a person types it, or nothing. The engine
// lists beside it, in any order, what other containers call it that are linked
// to it: "/web/db" is what web calls this one.
func nameOf(s Summary) string {
	for _, n := range s.Names {
		if n = strings.TrimPrefix(n, "/"); !strings.Contains(n, "/") {
			return n
		}
	}
	return ""
}

// tie reads how the containers hang together.
func tie(ctx context.Context, d *Docker, list []Summary) *bonds {
	b := &bonds{pods: map[string]podmanDetails{}, required: map[string]bool{}, needs: map[string][]need{}, now: map[string]string{}, went: map[string]bool{}, self: ownContainer(list)}
	called := func(ref string) string {
		ref = strings.TrimPrefix(ref, "/")
		for _, s := range list {
			if s.ID == ref || slices.Contains(s.Names, "/"+ref) {
				return nameOf(s)
			}
		}
		return ""
	}
	for i := range list {
		s := &list[i]
		name := nameOf(*s)
		if name == "" {
			continue
		}
		add := func(on string, remake bool) {
			if on != "" && on != name {
				b.needs[name] = append(b.needs[name], need{on, remake})
			}
		}
		mode := s.HostConfig.NetworkMode
		if peer, ok := strings.CutPrefix(mode, "container:"); ok {
			add(called(peer), true)
		}
		// The list says nothing of links, which only Docker's own default
		// network has, and names an image by its ID once its tag has moved on.
		linkable := mode == "default" || mode == "bridge"
		if linkable || strings.HasPrefix(s.Image, "sha256:") {
			if c, err := d.Inspect(ctx, s.ID); err == nil {
				if ref, _ := c.Config["Image"].(string); ref != "" {
					s.Image = ref
				}
				links, _ := c.HostConfig["Links"].([]any)
				for _, l := range links {
					if entry, ok := l.(string); ok && linkable {
						on, _, _ := strings.Cut(entry, ":")
						add(called(on), true)
					}
				}
			}
		}
		v, _ := label(s.Labels, "depends-on")
		for _, on := range words(v) {
			known := called(on)
			if known == "" {
				// The name of a service in the same Compose project will do.
				for _, other := range list {
					if svc := other.Labels[composeService]; svc == on && serviceKey(other, svc) == serviceKey(*s, on) {
						known = nameOf(other)
					}
				}
			}
			if known == "" {
				logs.Logf("warn", "The label depends-on of "+name+" names "+on+", and there is no such container")
			}
			add(known, false)
		}
	}
	b.list = ordered(list, b.needs)
	if d.podman {
		podmanTies(ctx, d, b)
	}
	return b
}

// words takes a list apart that is separated by commas or spaces.
func words(list string) []string {
	return strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' })
}

// rider is a container that goes down and comes up with another.
type rider struct {
	Summary
	remake bool
}

// riders are the containers that go down with one when it is replaced, each
// after what it needs. Whatever needs a rider rides too. With "remake" only
// those are given that have to be made again.
func (b *bonds) riders(name string) []rider {
	var out []rider
	replaced := map[string]bool{name: true} // false for one that is only started again
	for _, s := range b.list {
		who := nameOf(s)
		if who == "" || who == name {
			continue
		}
		rides, remake := false, false
		for _, n := range b.needs[who] {
			if anew, ok := replaced[n.name]; ok {
				rides, remake = true, remake || anew && n.remake
			}
		}
		if rides {
			replaced[who] = remake
			if id := b.now[who]; id != "" {
				s.ID = id
			}
			out = append(out, rider{s, remake})
		}
	}
	return out
}

// holds is why a container cannot be replaced because of one that would have
// to be made again with it and that this instance is to leave alone, or
// nothing.
func (b *bonds) holds(name string, o Options) string {
	for _, r := range b.riders(name) {
		if r.remake && !cared(r.Summary, o) {
			return containerRidden(nameOf(r.Summary))
		}
	}
	return ""
}

// ordered puts every container after the ones it depends on, by what Compose
// recorded and by needs, so that a dependency is updated before the things
// that use it.
func ordered(list []Summary, needs map[string][]need) []Summary {
	index, byName := map[string]int{}, map[string]int{}
	for i, s := range list {
		if svc := s.Labels[composeService]; svc != "" {
			index[serviceKey(s, svc)] = i
		}
		byName[nameOf(s)] = i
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
		for _, n := range needs[nameOf(list[i])] {
			if j, ok := byName[n.name]; ok {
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
