// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/environ"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// Inside: what is installed inside the containers running on a machine.
//
// With each scan the agent also reads every running container the way it
// reads the machine itself: the same script, run inside the container
// through the engine, and the same parser, so a container's system and
// packages come out in the same kinds and fields as a machine's and can be
// judged the same way. It only reads. It refreshes no package list,
// installs nothing and writes nothing in the container.
//
// That it writes nothing is not left to each package manager's manners.
// The reading runs as a user that owns nothing in the container, because
// asked as root, rpm rewrites a file beside its database just to list it.
// And opkg, which takes a lock file before it lists anything, is not asked
// at all: its list is read from the file it keeps it in.
//
// It costs little: a container is read again only when it runs from another
// image than last time, or once a day. Between those the last reading is
// reported again.

// insideUser is who the reading runs as inside a container: the user and
// group "nobody" by number, which need not be known to the container.
const insideUser = "65534:65534"

// insidePrelude goes in front of the inventory's script inside a container.
// It says that this is one, so that the script does not list what stands
// in /usr/local/bin, /usr/local/sbin and /opt and belongs to no package:
// in a container that is what its image was built to hold, the image is
// what is brought up to date, and a container's list is its packages. And
// it stands in for opkg with a reading of opkg's own status file that
// prints what "opkg list-installed" prints.
const insidePrelude = `inside_container=1
if command -v opkg >/dev/null 2>&1 && [ -r /usr/lib/opkg/status ]; then
opkg() { awk '/^Package: /{p=$2} /^Version: /{v=$2} /^Status: /{s=$NF} /^$/{if (p != "" && s == "installed") print p " - " v; p=""; v=""; s=""} END{if (p != "" && s == "installed") print p " - " v}' /usr/lib/opkg/status; }
fi
`

// Limits on what one report carries, and on what reading costs.
var (
	InsideMaxContainers = 300             // containers in one report
	InsideMaxEach       = 5000            // packages of one container
	InsideMaxPackages   = 25000           // packages of all containers together
	insideLimit         = time.Minute     // the longest one container's reading may take
	insideBudget        = 5 * time.Minute // the longest one scan spends reading containers
	insideKeep          = 24 * time.Hour  // how long a reading stands while the image is the same
	insideOff           bool              // set by --no-inside
	insideSeen          = &insideCache{}  // this process's last readings
	insideNow           = time.Now        // replaced in tests
)

// insideCache remembers the last reading of each container.
type insideCache struct {
	mu   sync.Mutex
	seen map[string]model.InsideContainer
}

// InsideFlag adds the flag that turns the reading off.
func InsideFlag() {
	flag.BoolVar(&insideOff, "no-inside", environ.Bool("NO_INSIDE"), "do not read what is installed inside running containers")
}

// InsideScan reads the containers of the engine the container updater
// uses. No engine, or the flag, means there is nothing to say.
func InsideScan(ctx context.Context, list []Provider) *model.Inside {
	if insideOff {
		return nil
	}
	for _, p := range list {
		cp, ok := p.(containerProvider)
		if !ok {
			continue
		}
		d, err := NewDocker(ctx, cp.sock)
		if err != nil {
			return nil
		}
		in, proxy := readInside(ctx, d, insideSeen), ""
		for _, o := range list {
			if a, ok := o.(aptProvider); ok {
				proxy = a.proxy
			}
		}
		lookAtImages(ctx, d, in, proxy, imageLooks)
		PatchedInPlace.mark(in)
		return in
	}
	return nil
}

// readInside reads every running container, or reports its last reading
// when that still stands. One container that cannot be read never stops
// the others from being read.
func readInside(ctx context.Context, d *Docker, cache *insideCache) *model.Inside {
	out := &model.Inside{Containers: []model.InsideContainer{}}
	list, err := d.runningContainers(ctx)
	if err != nil {
		out.Note = "The running containers could not be listed: " + err.Error()
		return out
	}
	for i := range list {
		if len(list[i].Names) == 0 {
			list[i].Names = []string{list[i].ID}
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Names[0] < list[j].Names[0] })

	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.seen == nil {
		cache.seen = map[string]model.InsideContainer{}
	}
	running := map[string]bool{}
	until := insideNow().Add(insideBudget)
	total, beyond := 0, 0
	for _, c := range list {
		running[c.ID] = true
		if len(out.Containers) >= InsideMaxContainers {
			beyond++
			continue
		}
		now := insideNow()
		e, known := cache.seen[c.ID]
		if !known || e.ImageID != c.ImageID || now.Sub(e.ReadAt) >= insideKeep {
			e = model.InsideContainer{
				Name: text.Clip(strings.TrimPrefix(c.Names[0], "/"), 255), ID: c.ID,
				Image: text.Clip(c.Image, 255), ImageID: c.ImageID, ReadAt: now.UTC(),
			}
			switch {
			case ctx.Err() != nil:
				e.State, e.Note = model.InsideNotRead, "The scan was stopped before this container was read."
			case !now.Before(until):
				e.State, e.Note = model.InsideNotRead, fmt.Sprintf("This scan's %s for reading containers ran out before this one; the next scan reads it.", insideBudget)
			default:
				readContainer(ctx, d, &e)
			}
			if e.State == model.InsideNotRead {
				delete(cache.seen, c.ID) // tried again with the next scan
			} else {
				cache.seen[c.ID] = e
			}
		}
		// The limits cut the report, never what is remembered.
		have := len(e.Packages)
		keep := have
		if keep > InsideMaxEach {
			keep = InsideMaxEach
		}
		if keep > InsideMaxPackages-total {
			keep = InsideMaxPackages - total
		}
		if keep < have {
			e.Packages, e.LeftOut = e.Packages[:keep:keep], have-keep
			e.Note = strings.TrimSpace(e.Note + fmt.Sprintf(" Only %d of its %d packages are in this report: one report carries at most %d for a container and %d for all of them.", keep, have, InsideMaxEach, InsideMaxPackages))
		}
		total += keep
		out.Containers = append(out.Containers, e)
	}
	for id := range cache.seen {
		if !running[id] {
			delete(cache.seen, id)
		}
	}
	if beyond > 0 {
		out.Note = fmt.Sprintf("%d more running containers are not in this report: one report carries at most %d.", beyond, InsideMaxContainers)
	}
	return out
}

// readContainer reads one container's system and packages into e.
func readContainer(ctx context.Context, d *Docker, e *model.InsideContainer) {
	start := time.Now()
	x := containerExec{d, e.ID, ExecOptions{Limit: insideLimit, User: insideUser}, ""}
	text, err := x.Run(ctx, "sh", "-c", insidePrelude+inventoryScript)
	if err != nil {
		e.State, e.Note = whyNotRead(ctx, d, e.ID, err)
		level := "warn"
		if e.State == model.InsideNoShell {
			level = "info"
		}
		logs.Logf(level, "A container's software was not read", "container", e.Name, "why", e.Note)
		return
	}
	a, software := parseInventory(text)
	e.System, e.SystemID, e.Version = a.System, a.SystemID, a.Version
	if len(software) == 0 {
		e.State = model.InsideNoPackages
		e.Note = "A shell answered in this container, but no package manager this program knows gave a list: what it holds was not installed as packages, or its list is closed to an unprivileged user, which is what the reading runs as."
	} else {
		for i := range software {
			software[i].Source = "" // only a machine's own packages are matched by it
		}
		e.State, e.Packages = model.InsideRead, software
	}
	logs.Logf("info", "Read what is installed in a container", "container", e.Name, "system", e.System, "packages", len(software), "took", logs.Took(start))
}

// whyNotRead turns a failed reading into a state and the words for it.
func whyNotRead(ctx context.Context, d *Docker, id string, err error) (string, string) {
	var late *errExecTimeout
	var exit *errExit
	var api *apiError
	switch {
	case noSuchCommand(err):
		return model.InsideNoShell, "There is no shell in this container (an image built from scratch, or a \"distroless\" one), so nothing in it can be asked what is installed. That is not the same as nothing being installed."
	case errors.As(err, &late):
		note := fmt.Sprintf("Reading it took longer than %s and was stopped.", late.Limit)
		if late.Left {
			note += " It could not be confirmed that nothing of the reading is still running in the container."
		}
		return model.InsideNotRead, note
	case ctx.Err() != nil:
		return model.InsideNotRead, "The scan was stopped while this container was being read."
	case errors.As(err, &api) && api.Status == 409 && strings.Contains(api.Message, "paused"):
		return model.InsideNotRead, "The container is paused, and nothing can be run in a paused container."
	}
	// Anything else is most often the container having gone away meanwhile.
	look, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if c, ierr := d.Inspect(look, id); errors.As(ierr, &api) && api.Status == 404 {
		return model.InsideNotRead, "The container was removed while it was being read."
	} else if ierr == nil && !c.State.Running {
		return model.InsideNotRead, "The container stopped while it was being read."
	}
	if errors.As(err, &exit) {
		return model.InsideNotRead, "The reading ended early inside the container (" + err.Error() + "), so its list would be incomplete and is not reported."
	}
	return model.InsideNotRead, "It could not be read: " + err.Error()
}

// PrintInside prints what was found inside the containers, for a scan run
// by hand.
func PrintInside(in *model.Inside) {
	if in == nil {
		return
	}
	fmt.Println()
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "CONTAINER\tIMAGE\tBUILT ON\tPACKAGES\tNOTE")
	for _, c := range in.Containers {
		count := "-"
		if c.State == model.InsideRead {
			count = fmt.Sprint(len(c.Packages) + c.LeftOut)
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", c.Name, c.Image, c.System, count, c.Note)
	}
	w.Flush()
	if in.Note != "" {
		fmt.Println(in.Note)
	}
}
