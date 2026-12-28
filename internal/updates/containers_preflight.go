// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// Preflight proves, without changing any running container, that an update
// would rebuild each one faithfully. For every selected container it creates
// the replacement it would create, from the same image and never started,
// compares the engine's view of the two, and removes the replacement.
//
// Only the names of differing settings are printed, never their values:
// environment variables and labels can hold secrets.
func Preflight(ctx context.Context, d *Docker, o Options) (checked, differing int) {
	list, err := d.List(ctx, o.IncludeStopped)
	if err != nil {
		logs.Logf("error", "Cannot list containers: "+err.Error())
		return 0, 1
	}
	for _, s := range tie(ctx, d, list).list {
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
		checked++
		diffs, err := preflightOne(ctx, d, s.ID, name)
		switch {
		case err != nil:
			differing++
			logs.Logf("error", "Preflight of "+name+" failed: "+err.Error())
		case len(diffs) > 0:
			differing++
			logs.Logf("warn", "Preflight of "+name+": the replacement would differ in "+strings.Join(diffs, ", "))
		default:
			logs.Logf("info", "Preflight of "+name+": identical")
		}
	}
	return checked, differing
}

func preflightOne(ctx context.Context, d *Docker, id, name string) ([]string, error) {
	c, err := d.Inspect(ctx, id)
	if err != nil {
		return nil, err
	}
	old, err := d.Image(ctx, c.Image)
	if err != nil {
		return nil, err
	}
	// Built on the image the container already runs, so that any difference
	// comes from the rebuild and not from a newer image.
	body, extra := createBody(ctx, d, c, old, c.Image)
	shadow, err := d.Create(ctx, name+"-patchbreech-preflight", body)
	if shadow != "" {
		defer d.call(context.WithoutCancel(ctx), "DELETE", "/containers/"+shadow, map[string][]string{"force": {"1"}, "v": {"1"}}, nil, nil)
	}
	for network, endpoint := range extra {
		if err == nil {
			err = d.Connect(ctx, network, shadow, endpoint)
		}
	}
	if err != nil {
		return nil, err
	}
	n, err := d.Inspect(ctx, shadow)
	if err != nil {
		return nil, err
	}
	return compare(c, n), nil
}

// compare lists the settings in which two containers differ.
func compare(a, b *Container) []string {
	var out []string
	section := func(prefix string, x, y map[string]any, skip func(string) bool) {
		keys := map[string]bool{}
		for k := range x {
			keys[k] = true
		}
		for k := range y {
			keys[k] = true
		}
		for k := range keys {
			if !skip(k) && !reflect.DeepEqual(norm(x[k]), norm(y[k])) {
				out = append(out, prefix+k)
			}
		}
	}
	section("Config.", a.Config, b.Config, func(k string) bool {
		// The image is named by ID in the replacement on purpose, and a
		// default hostname is each container's own ID.
		return k == "Image" || k == "Hostname" && a.Config[k] == short(a.ID) && b.Config[k] == short(b.ID)
	})
	// Binds are compared through the mounts they produce, because a carried
	// anonymous volume is a new bind that mounts the very same volume.
	section("HostConfig.", a.HostConfig, b.HostConfig, func(k string) bool { return k == "Binds" })

	mounts := func(c *Container) []string {
		var m []string
		for _, x := range c.Mounts {
			m = append(m, fmt.Sprintf("%s|%s|%s|%s|%v", x.Destination, x.Type, x.Name, x.Source, x.RW))
		}
		sort.Strings(m)
		return m
	}
	if !reflect.DeepEqual(mounts(a), mounts(b)) {
		out = append(out, "Mounts")
	}

	for network, x := range a.NetworkSettings.Networks {
		y, ok := b.NetworkSettings.Networks[network]
		if !ok {
			out = append(out, "Networks."+network+" (missing)")
			continue
		}
		for _, k := range []string{"IPAMConfig", "Links", "DriverOpts"} {
			if !reflect.DeepEqual(norm(x[k]), norm(y[k])) {
				out = append(out, "Networks."+network+"."+k)
			}
		}
		if !reflect.DeepEqual(aliases(x, a.ID), aliases(y, b.ID)) {
			out = append(out, "Networks."+network+".Aliases")
		}
	}
	for network := range b.NetworkSettings.Networks {
		if _, ok := a.NetworkSettings.Networks[network]; !ok {
			out = append(out, "Networks."+network+" (extra)")
		}
	}
	sort.Strings(out)
	return out
}

func aliases(endpoint map[string]any, id string) []string {
	var out []string
	list, _ := endpoint["Aliases"].([]any)
	for _, a := range list {
		if s, _ := a.(string); s != "" && s != short(id) {
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

// norm makes "unset" look the same however the engine spelled it: null, an
// empty list, an empty map, an empty string, false or zero.
func norm(v any) any {
	switch t := v.(type) {
	case []any:
		var out []any
		for _, e := range t {
			out = append(out, norm(e))
		}
		if len(out) == 0 {
			return nil
		}
		return out
	case map[string]any:
		out := map[string]any{}
		for k, e := range t {
			if n := norm(e); n != nil {
				out[k] = n
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	case string:
		if t == "" {
			return nil
		}
	case bool:
		if !t {
			return nil
		}
	case float64:
		if t == 0 {
			return nil
		}
	}
	return v
}
