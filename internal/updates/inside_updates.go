// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"maps"
	"strings"
	"sync"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/environ"
	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// What is out of date inside an image.
//
// Only the package manager of the system an image is built on can say what
// its repositories hold now, and to say it, it must fetch their lists, which
// it writes down. A running container is not to be written in. So the image
// is asked and not the container: a second container is made of it that
// does nothing but wait, its own package manager fetches its lists there
// and says what it would install, and the container is removed with all
// that was written. It reads with the same code as a machine is read with.
//
// The second container has no more than the first: it stands in the first
// one's network, so it takes no address and reaches what that one reaches,
// it is given none of its folders, variables or devices, and its memory is
// bounded.
//
// An image does not change, but its repositories do: it is asked once a day,
// however many containers run from it.

var (
	imageLookLimit  = 3 * time.Minute  // the longest one command may take
	imageLookBudget = 4 * time.Minute  // the longest one scan spends on images
	imageLookKeep   = 24 * time.Hour   // how long an answer stands
	imageLookAgain  = 6 * time.Hour    // when one that gave none is asked again
	compiledBudget  = 2 * time.Minute  // the longest one scan spends on what is compiled in
	InsideMaxLate   = 1000             // updates of one container in a report
	imageLookOff    bool               // set by --no-inside-updates
	imageLooks      = &imageLookKept{} // this process's last answers
)

// imageLookLabel marks a container made to ask an image.
const imageLookLabel = "patchbreech.look"

type imageLook struct {
	at    time.Time
	found []model.Update
	why   string          // it could not be asked
	none  bool            // nothing is compiled into its programs that can be read
	from  map[string]bool // the containers in whose place it was asked without an answer
}

// imageLookTries is from how many containers' networks an image that gives
// no answer is asked: the first may have none.
const imageLookTries = 3

type imageLookKept struct {
	mu       sync.Mutex
	of       map[string]imageLook // by the image's ID
	compiled map[string]imageLook // the same, of what is compiled into its programs
}

func InsideUpdatesFlag() {
	flag.BoolVar(&imageLookOff, "no-inside-updates", environ.Bool("NO_INSIDE_UPDATES"), "do not ask what is out of date inside the images of running containers")
	osvFlag()
}

// lookAtImages adds to a reading of the running containers what is out of
// date in each. One whose turn does not come within this scan's time has it
// in the next.
func lookAtImages(ctx context.Context, d *Docker, in *model.Inside, proxy string, kept *imageLookKept) {
	if imageLookOff || in == nil {
		return
	}
	kept.mu.Lock()
	defer kept.mu.Unlock()
	if kept.of == nil {
		kept.of = map[string]imageLook{}
	}
	until, used := insideNow().Add(imageLookBudget), map[string]bool{}
	for i := range in.Containers {
		c := &in.Containers[i]
		if c.State != model.InsideRead || c.ImageID == "" {
			continue
		}
		used[c.ImageID] = true
		seen, ok := kept.of[c.ImageID]
		another := seen.why != "" && !seen.from[c.ID] && len(seen.from) < imageLookTries
		now := insideNow()
		stands := imageLookKeep
		if seen.why != "" {
			stands = imageLookAgain
		}
		if !ok || another || now.Sub(seen.at) >= stands {
			if hurried(ctx) || ctx.Err() != nil || !now.Before(until) {
				continue
			} else {
				start := time.Now()
				found, err := lookAtImage(ctx, d, c, proxy)
				if ctx.Err() != nil {
					continue
				}
				from := map[string]bool{c.ID: true}
				if another {
					maps.Copy(from, seen.from)
				}
				seen = imageLook{at: now.UTC(), found: found}
				if err != nil {
					seen.from = from
					seen.why = text.ClipWords(err.Error(), 400)
					logs.Logf("warn", "What is out of date in an image could not be found out", "image", c.Image, "why", seen.why)
				} else {
					logs.Logf("info", "Asked an image what is out of date in it", "image", c.Image, "updates", len(found), "took", logs.Took(start))
				}
				kept.of[c.ImageID] = seen
			}
		}
	}
	for i := range in.Containers {
		c := &in.Containers[i]
		seen, ok := kept.of[c.ImageID]
		if c.State != model.InsideRead || !ok {
			continue
		}
		c.LateAt, c.LateNote = seen.at, seen.why
		c.Late = stillLate(seen.found, c.Packages)
		if n := len(c.Late); n > InsideMaxLate {
			c.Late = c.Late[:InsideMaxLate]
			c.LateNote = fmt.Sprintf("Only %d of its %d updates are in this report.", InsideMaxLate, n)
		}
	}
	for id := range kept.of {
		if !used[id] {
			delete(kept.of, id)
		}
	}
	lookAtCompiled(ctx, d, in, proxy, kept)
}

// lookAtCompiled adds the libraries compiled into the programs that run in
// each container, as far as they have to be mended. A container of one
// program, in which nothing else could be asked, has these alone.
func lookAtCompiled(ctx context.Context, d *Docker, in *model.Inside, proxy string, kept *imageLookKept) {
	if osvAddress == "" {
		return
	}
	hc, err := releaseProvider{proxy: proxy}.client()
	if err != nil {
		logs.Logf("warn", "The vulnerability database cannot be asked through the gateway", "why", err)
		return
	}
	if kept.compiled == nil {
		kept.compiled = map[string]imageLook{}
	}
	until, used := insideNow().Add(compiledBudget), map[string]bool{}
	for i := range in.Containers {
		c := &in.Containers[i]
		if c.ImageID == "" {
			continue
		}
		used[c.ImageID] = true
		seen, ok := kept.compiled[c.ImageID]
		stands, now := imageLookKeep, insideNow()
		if seen.why != "" {
			stands = imageLookAgain
		}
		if (!ok || now.Sub(seen.at) >= stands) && !hurried(ctx) && ctx.Err() == nil && now.Before(until) {
			libraries, err := compiledInto(ctx, d, c.ID)
			found, also := osvAsker{hc, osvAddress, osvSeen, jarIndex}.fixes(ctx, libraries)
			if ctx.Err() != nil {
				return
			}
			seen, ok = imageLook{at: now.UTC(), found: found, none: len(libraries) == 0}, true
			if err = errors.Join(err, also); err != nil {
				seen.why = text.ClipWords("What is compiled into its programs is not known, or not all of it: "+err.Error(), 400)
				logs.Logf("warn", "What is compiled into the programs of an image could not be found out", "image", c.Image, "why", err)
			} else if len(libraries) > 0 {
				logs.Logf("info", "Asked about what is compiled into the programs of an image", "image", c.Image, "libraries", len(libraries), "to mend", len(found))
			}
			kept.compiled[c.ImageID] = seen
		}
		if !ok || seen.none && seen.why == "" || c.State == model.InsideRead && c.LateAt.IsZero() {
			continue // nothing to add, or its system has not been asked yet
		}
		if c.LateAt.IsZero() {
			c.LateAt = seen.at
		}
		c.LateNote = strings.TrimSpace(c.LateNote + " " + seen.why)
		if room := InsideMaxLate - len(c.Late); len(seen.found) > room {
			c.Late = append(c.Late, seen.found[:room]...)
		} else {
			c.Late = append(c.Late, seen.found...)
		}
	}
	for id := range kept.compiled {
		if !used[id] {
			delete(kept.compiled, id)
		}
	}
}

// stillLate leaves out what the container has in another version than its
// image: somebody updated it there.
func stillLate(found []model.Update, has []model.Package) []model.Update {
	versions := map[string]string{}
	for _, p := range has {
		versions[p.Name] = p.Version
	}
	var out []model.Update
	for _, u := range found {
		name := u.Name
		if u.Provider == "dnf" || u.Provider == "yum" { // bash.x86_64
			name, _, _ = cutLast(name, ".")
		}
		if v, ok := versions[name]; ok && u.Current != "" && v != u.Current && debCompare(v, u.Target) >= 0 {
			continue
		}
		out = append(out, u)
	}
	return out
}

// lookAtImage makes a container of the image c runs from, asks it, and
// removes it.
func lookAtImage(ctx context.Context, d *Docker, c *model.InsideContainer, proxy string) ([]model.Update, error) {
	raw := make([]byte, 6)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	const most = 768 << 20
	id, err := d.Create(ctx, "patchbreech-look-"+hex.EncodeToString(raw), map[string]any{
		"Image": c.ImageID, "User": "0:0",
		"Entrypoint":  []string{"sh", "-c", "sleep 1800"},
		"Cmd":         []string{},
		"Healthcheck": map[string]any{"Test": []string{"NONE"}},
		"Labels":      map[string]string{imageLookLabel: "yes", "com.centurylinklabs.watchtower.enable": "false"},
		"HostConfig": map[string]any{
			"NetworkMode": "container:" + c.ID, "AutoRemove": true,
			"Memory": most, "MemorySwap": most, "PidsLimit": 256,
			"SecurityOpt": []string{"no-new-privileges"},
			"LogConfig":   map[string]any{"Type": "none"},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("no second container could be made of its image: %w", err)
	}
	defer func() {
		undo, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		var api *apiError
		if err := d.removeWhole(undo, id); err != nil && !(errors.As(err, &api) && (api.Status == 404 || api.Status == 409)) {
			logs.Logf("warn", "The container made to ask an image could not be removed", "container", id, "why", err)
		}
	}()
	if err := d.Start(ctx, id); err != nil {
		return nil, fmt.Errorf("a second container of its image did not start: %w", err)
	}
	x := containerExec{d, id, ExecOptions{Limit: imageLookLimit, User: "0:0"}, "image " + c.ImageID}
	found, err := lateSystem(ctx, x, proxy)
	more, also := lateLanguages(ctx, x)
	return append(found, more...), errors.Join(err, also)
}

// systemProviders is every package manager a container's system can have.
func systemProviders(x hostos.Executor, proxy string) []Provider {
	return []Provider{aptProvider{x, proxy}, dnfProvider{x}, yumProvider{x}, microdnfProvider{x}, zypperProvider{x}, pacmanProvider{x}, apkProvider{x}, opkgProvider{x}}
}

// lateSystem asks the package manager of the system the image is built on.
func lateSystem(ctx context.Context, x hostos.Executor, proxy string) ([]model.Update, error) {
	for _, p := range systemProviders(x, proxy) {
		if !p.Present(ctx) {
			continue
		}
		if err := p.(Refresher).Refresh(ctx); err != nil {
			return nil, fmt.Errorf("the package lists of its system could not be fetched from where the container stands: %w", err)
		}
		found, err := ScanOf(ctx, p)
		if err != nil {
			return nil, fmt.Errorf("its package manager did not say what is out of date: %w", err)
		}
		var out []model.Update
		for _, u := range found {
			if !u.Unfinished {
				u.Blocked, u.Restart = "", ""
				out = append(out, u)
			}
		}
		return out, nil
	}
	return nil, errors.New("no package manager in its image can be asked what is out of date")
}

func cutLast(s, sep string) (before, after string, ok bool) {
	if i := strings.LastIndex(s, sep); i > 0 {
		return s[:i], s[i+len(sep):], true
	}
	return s, "", false
}
