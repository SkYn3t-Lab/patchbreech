// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/user"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// What Podman does differently from Docker, beyond its host settings (see
// adaptHost): containers that systemd makes from a unit, and pods.

const (
	// podmanUnit is the label Podman puts on a container that a systemd unit
	// runs, both for Quadlet units and for those of "podman generate systemd"
	// (podman-generate-systemd, "Environment=PODMAN_SYSTEMD_UNIT=%n"; the
	// same label is what "podman auto-update" restarts, podman-auto-update).
	podmanUnit = "PODMAN_SYSTEMD_UNIT"
	// podmanAuto is Podman's own wish for an automatic update. With the value
	// "local" the image in local storage is followed and no registry is asked
	// (podman-auto-update).
	podmanAuto = "io.containers.autoupdate"

	containerInPod    = "it is part of a Podman pod, which making it again would take it out of; run it from a Quadlet unit so that systemd can make it again"
	containerRequired = "other containers were started with --requires on it, and Podman does not remove a container that others require"
)

// The unit's name comes from a label, so only a plain service name is taken,
// and never one that systemctl would read as an option.
var unitName = regexp.MustCompile(`^[A-Za-z0-9_@\\][A-Za-z0-9:_.@\\-]{0,200}\.service$`)

var userSocket = regexp.MustCompile(`^(?:unix://)?/run/user/([0-9]{1,10})/`)

// socketOwner is whose rootless engine a socket is, by where Podman puts it
// (podman-system-service: $XDG_RUNTIME_DIR/podman/podman.sock).
func socketOwner(address string) (uid int, ok bool) {
	if m := userSocket.FindStringSubmatch(address); m != nil {
		uid, err := strconv.Atoi(m[1])
		return uid, err == nil
	}
	return 0, false
}

// anothersSocket reports whether an engine is another person's. Its containers'
// labels name files, and what another person says is never a reason to read or
// write a file with this program's rights.
func anothersSocket(address string) bool {
	uid, ok := socketOwner(address)
	return ok && os.Geteuid() >= 0 && uid != os.Geteuid()
}

// unitOf is the systemd unit that runs a container, or nothing. A label that
// only came with the image names no unit of this machine.
func (d *Docker) unitOf(c *Container, old *Image) string {
	if !d.podman {
		return ""
	}
	unit := textLabels(c.Config)[podmanUnit]
	if unit == "" || old != nil && textLabels(old.Config)[podmanUnit] == unit {
		return ""
	}
	return unit
}

// systemctlArgs leads systemctl to the service manager that has the units of
// this engine's containers: the system's, this person's, or another person's
// (systemctl, "--user" and "--machine=name@.host").
func (d *Docker) systemctlArgs() ([]string, error) {
	uid, rootless := socketOwner(d.sock)
	switch {
	case !rootless:
		return nil, nil
	case uid == os.Geteuid():
		return []string{"--user"}, nil
	}
	u, err := user.LookupId(strconv.Itoa(uid))
	if err != nil {
		return nil, fmt.Errorf("it is not known whose engine this is: %w", err)
	}
	return []string{"--user", "--machine=" + u.Username + "@.host"}, nil
}

// systemctl runs systemctl. It is replaced in tests.
var systemctl = func(ctx context.Context, args ...string) error {
	_, err := hostos.Local{}.Run(ctx, "systemctl", args...)
	return err
}

// unitHeld is why the unit of a container cannot be restarted from here, or
// nothing.
func (d *Docker) unitHeld(ctx context.Context, unit string) string {
	const by = "systemd runs it from the unit "
	if !unitName.MatchString(unit) {
		return "its label " + podmanUnit + " does not hold the name of a service unit"
	}
	if d.away && !anothersSocket(d.sock) {
		return by + unit + " on another machine, which patchbreech cannot restart from here; run patchbreech on that machine"
	}
	args, err := d.systemctlArgs()
	if err == nil {
		err = systemctl(ctx, append(args, "cat", "--", unit)...)
	}
	if err != nil {
		return by + unit + ", which systemctl cannot reach from here (in a container it cannot): " + err.Error()
	}
	return ""
}

// restartUnit brings a unit's container to the image its name leads to by
// now, by restarting the unit: systemd makes the container again from its
// unit file. When that fails the name goes back to the old image and the unit
// is restarted once more, as "podman auto-update --rollback" does.
func restartUnit(ctx context.Context, d *Docker, c *Container, old *Image, ref string, o Options, unit string) error {
	name := strings.TrimPrefix(c.Name, "/")
	if why := d.unitHeld(ctx, unit); why != "" {
		return errors.New(why)
	}
	if o.NoRestart {
		logs.Logf("info", "The new image of /"+name+" is here; "+unit+" takes it at its next start")
		return nil
	}
	args, err := d.systemctlArgs()
	if err != nil {
		return err
	}
	if err := before(ctx, d, c, o); err != nil {
		return err
	}
	restart := func(ctx context.Context) (string, error) {
		logs.Logf("info", "Restarting the unit "+unit+" of /"+name)
		limited, cancel := context.WithTimeout(ctx, time.Duration(o.HealthTimeout+o.StopTimeout+60)*time.Second)
		defer cancel()
		if err := systemctl(limited, append(slices.Clone(args), "restart", "--", unit)...); err != nil {
			return "", fmt.Errorf("systemd could not restart %s: %w", unit, err)
		}
		// Podman makes the container anew under the same name.
		n, err := d.Inspect(limited, name)
		if err != nil {
			return "", fmt.Errorf("after the restart of %s: %w", unit, err)
		}
		if err := waitHealthy(limited, d, n.ID, name, true, o); err != nil {
			return "", err
		}
		return n.ID, waitReady(limited, d, n.ID, o)
	}
	id, why := restart(ctx)
	if why != nil {
		back, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Duration(o.HealthTimeout+o.StopTimeout+120)*time.Second)
		defer cancel()
		undo := d.Tag(back, old.ID, ref)
		if undo == nil {
			_, undo = restart(back)
		}
		if undo != nil {
			return fmt.Errorf("%w; going back to the old image also failed: %v", why, undo)
		}
		return fmt.Errorf("%w; the old image was put back", why)
	}
	if o.ties != nil {
		o.ties.now[name] = id
	}
	after(ctx, d, id, o)
	return nil
}

// podmanDetails is what Podman tells of a container through its own API
// alone (Podman API, GET /libpod/containers/{name}/json).
type podmanDetails struct {
	Pod          string
	IsInfra      bool
	Dependencies []string
}

func (d *Docker) podmanInspect(ctx context.Context, id string) (podmanDetails, error) {
	var out podmanDetails
	p := *d
	p.Ver = d.libpod
	return out, p.call(ctx, "GET", "/libpod/containers/"+id+"/json", nil, nil, &out)
}

// podmanOrigin is every name an image had, also when its tag has moved on to a newer
// one. Podman then gives no RepoDigests in its Docker answer, where Docker keeps
// them, so a second container on the old image would pass for one built on this
// machine. Its own API still has the digest and the names the image had
// (Podman API, GET /libpod/images/{name}/json, "Digest" and "NamesHistory").
func (d *Docker) podmanOrigin(ctx context.Context, id string) (digests []string) {
	var out struct {
		Digest       string
		NamesHistory []string
	}
	p := *d
	p.Ver = d.libpod
	if err := p.call(ctx, "GET", "/libpod/images/"+strings.TrimPrefix(id, "sha256:")+"/json", nil, nil, &out); err != nil || out.Digest == "" {
		return nil
	}
	for _, name := range out.NamesHistory {
		r := ParseRef(name)
		digests = append(digests, r.Registry+"/"+r.Repo+"@"+out.Digest)
	}
	return digests
}

// podmanTies reads which containers are in pods, and which are required by
// others.
func podmanTies(ctx context.Context, d *Docker, b *bonds) {
	required := []string{}
	for _, s := range b.list {
		name := nameOf(s)
		p, err := d.podmanInspect(ctx, s.ID)
		if err != nil {
			logs.Logf("warn", "Podman did not say whether "+name+" is in a pod, so it is not made again: "+err.Error())
			b.pods[name] = podmanDetails{Pod: "unknown"}
			continue
		}
		b.pods[name] = p
		required = append(required, p.Dependencies...)
	}
	for _, s := range b.list {
		// A container that shares another's network is made again with it.
		if slices.Contains(required, s.ID) && !slices.ContainsFunc(b.list, func(o Summary) bool { return o.HostConfig.NetworkMode == "container:"+s.ID }) {
			b.required[nameOf(s)] = true
		}
	}
}
