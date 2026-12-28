// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"fmt"
	"maps"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// The container this program runs in. It cannot replace that one itself: the
// moment the old one is stopped, nobody is left to start the new one or to put
// the old one back. So a second container of the new image is started for that
// alone. It does what is done for any other container, and is gone after it.

// ownFile is the mount an engine makes of a file it keeps for a container,
// in a folder named by the container's ID. Read by where it is mounted, because
// a container host sees the folders of all of its containers.
var ownFile = regexp.MustCompile(`(?m)^\d+ \d+ \S+ \S*/([0-9a-f]{64})/(?:userdata/)?\S+ /etc/(?:hostname|hosts|resolv\.conf) `)

// ownContainer is the ID of the container this program runs in, or nothing.
func ownContainer(list []Summary) string {
	id := ""
	if mounts, err := os.ReadFile("/proc/self/mountinfo"); err == nil {
		if m := ownFile.FindSubmatch(mounts); m != nil {
			id = string(m[1])
		}
	}
	host, _ := os.Hostname()
	for _, s := range list {
		// The name a container has by default is the beginning of its ID.
		if s.ID == id || id == "" && len(host) >= 12 && strings.HasPrefix(s.ID, host) {
			return s.ID
		}
	}
	return ""
}

// handOver starts a container that replaces this program's own.
func handOver(ctx context.Context, d *Docker, w *swap, fresh *Image, o Options) error {
	body, _ := createBody(ctx, d, w.c, &Image{}, fresh.ID)
	host := maps.Clone(body["HostConfig"].(map[string]any))
	// It needs the engine and nothing else of what this container has.
	for _, k := range []string{"PortBindings", "RestartPolicy", "PublishAllPorts", "Links"} {
		delete(host, k)
	}
	host["AutoRemove"] = true
	body["HostConfig"] = host
	for _, k := range []string{"ExposedPorts", "Hostname", "Domainname"} {
		delete(body, k)
	}
	if primary, ok := body["NetworkingConfig"].(map[string]any)["EndpointsConfig"].(map[string]any); ok {
		for network := range primary {
			primary[network] = map[string]any{} // no address of its own, and none of its names
		}
	}
	body["Healthcheck"] = map[string]any{"Test": []string{"NONE"}}
	body["Labels"] = map[string]any{"patchbreech.enable": "false"}
	body["Cmd"] = append([]string{"run", "--replace-container", w.c.ID,
		"--stop-timeout", strconv.Itoa(o.StopTimeout), "--settle", strconv.Itoa(o.Settle), "--health-timeout", strconv.Itoa(o.HealthTimeout),
		"--cleanup=" + strconv.FormatBool(o.Cleanup), "--remove-volumes=" + strconv.FormatBool(o.RemoveVolumes), "--no-restart=" + strconv.FormatBool(o.NoRestart)}, o.Reach...)
	name := w.name + "-patchbreech-update"
	id, err := d.Create(ctx, name, body)
	if err == nil {
		err = d.Start(ctx, id)
	}
	if err != nil {
		if id != "" {
			d.Remove(context.WithoutCancel(ctx), id, true)
		}
		return fmt.Errorf("the container that replaces this one could not be started: %w", err)
	}
	logs.Logf("info", "The container "+name+" now replaces this one by its newer version")
	return nil
}

// ReplaceOne replaces one container by one of the image its name leads to now:
// what handOver starts a container for.
func ReplaceOne(ctx context.Context, d *Docker, id string, o Options) error {
	c, err := d.Inspect(ctx, id)
	if err != nil {
		return err
	}
	ref, _ := c.Config["Image"].(string)
	old, err := d.Image(ctx, c.Image)
	if err != nil {
		return err
	}
	fresh, err := d.Image(ctx, ref)
	if err != nil {
		return err
	}
	list, err := d.List(ctx, true)
	if err != nil {
		return err
	}
	o.ties = tie(ctx, d, list)
	if o.ties.self == c.ID {
		return fmt.Errorf("a container cannot replace itself")
	}
	if err := recreate(ctx, d, c, old, fresh, ref, o, nil); err != nil {
		return err
	}
	logs.Logf("info", "Replaced /"+strings.TrimPrefix(c.Name, "/")+" by its newer version")
	cleanup(ctx, d, old, ref, o)
	return nil
}
