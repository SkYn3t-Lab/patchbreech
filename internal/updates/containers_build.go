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
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// Images built on this machine. No registry has them, so nothing says when
// a newer one exists. What can be known is whether the image they are built
// on has moved: a published image begins with the layers of its base, and
// so does one built here. When the base the registry has now is another
// than the one the image begins with, the image is built again from the
// same Compose file, and the container replaced with every safeguard of any
// other update.
//
// Only the base of the last stage of a Dockerfile can be told in this way.
// Nothing of an earlier stage, where a program is compiled, is in the image
// but what was copied out of it.

// buildTime is how long a build may take.
const buildTime = time.Hour

// composeRun runs docker compose against the engine at that socket and
// hands back what it printed on standard output. It is replaced in tests.
var composeRun = func(ctx context.Context, sock string, args ...string) (string, error) {
	host := sock
	if !strings.Contains(host, "://") {
		host = "unix://" + host
	}
	if remoteEngine(host) {
		return "", errComposeAway
	}
	return hostos.Local{}.Run(ctx, "docker", append([]string{"--host", host, "compose"}, args...)...)
}

// Without BuildKit each step of a build runs in a container of its own, and
// the one of a step that fails is kept. The builder says which it is.
var stepContainer = regexp.MustCompile(`(?m)^ ---> (Running in|Removed intermediate container) ([0-9a-f]{12})\s*$`)

// leftByBuild is the container a failed build left, by what it printed, or
// nothing.
func leftByBuild(out string) string {
	all := stepContainer.FindAllStringSubmatch(out, -1)
	if len(all) == 0 || all[len(all)-1][1] != "Running in" {
		return ""
	}
	return all[len(all)-1][2]
}

// buildPlan is how the image of a Compose service is built.
type buildPlan struct {
	Context    string            `json:"context"`
	Dockerfile string            `json:"dockerfile"`
	Inline     string            `json:"dockerfile_inline"`
	Args       map[string]string `json:"args"`
	Target     string            `json:"target"`
}

// composeArgs are the arguments that name a container's project as Compose
// was given it.
func composeArgs(labels map[string]string) ([]string, error) {
	if labels[composeService] == "" || labels[composeProject] == "" || labels[composeFiles] == "" || labels[composeDir] == "" {
		return nil, errors.New(containerBuiltByHand)
	}
	args := []string{"--project-name", labels[composeProject], "--project-directory", labels[composeDir]}
	for _, f := range strings.Split(labels[composeFiles], ",") {
		if _, err := os.Stat(composePath(labels, f)); err != nil {
			return nil, errors.New(containerNoComposeFile)
		}
		args = append(args, "--file", composePath(labels, f))
	}
	if env := labels[composeEnv]; env != "" {
		for _, f := range strings.Split(env, ",") {
			args = append(args, "--env-file", composePath(labels, f))
		}
	}
	return args, nil
}

// planOf asks Compose how a service is built, with every variable of its
// file filled in. What else Compose says of the project, which can hold
// secrets, is dropped here.
func planOf(ctx context.Context, sock string, args []string, service string) (*buildPlan, error) {
	out, err := composeRun(ctx, sock, append(slices.Clone(args), "config", "--format", "json", service)...)
	if err != nil {
		return nil, fmt.Errorf("Compose does not say how it is built: %w", err)
	}
	var said struct {
		Services map[string]struct {
			Build *buildPlan `json:"build"`
		} `json:"services"`
	}
	if err := json.Unmarshal([]byte(out), &said); err != nil {
		return nil, errors.New("what Compose says of the project was not understood")
	}
	if b := said.Services[service].Build; b != nil {
		return b, nil
	}
	return nil, errors.New(containerNoBuild)
}

// recipe is the text of the Dockerfile.
func (b *buildPlan) recipe() (string, error) {
	if b.Inline != "" {
		return b.Inline, nil
	}
	if strings.Contains(b.Context, "://") || strings.HasPrefix(b.Context, "git@") {
		return "", errors.New(containerRemoteBuild)
	}
	file := b.Dockerfile
	if file == "" {
		file = "Dockerfile"
	}
	if !filepath.IsAbs(file) {
		file = filepath.Join(b.Context, file)
	}
	text, err := os.ReadFile(file)
	return string(text), err
}

var (
	dockerVariable = regexp.MustCompile(`\$\{(\w+)(?::?-([^}]*))?\}|\$(\w+)`)
	dockerComment  = regexp.MustCompile(`(?m)^\s*#.*\n?`)
	dockerJoined   = regexp.MustCompile(`\\[ \t]*\r?\n`)
)

// baseOf is the image the last stage of a Dockerfile stands on, or the
// stage named. It is nothing for one that begins from scratch.
func baseOf(recipe, target string, args map[string]string) (string, error) {
	recipe = dockerJoined.ReplaceAllString(dockerComment.ReplaceAllString(recipe, ""), " ")
	values := map[string]string{}
	stages := map[string]string{} // by name, what each stands on
	last := ""
	fill := func(s string) string {
		return dockerVariable.ReplaceAllStringFunc(s, func(v string) string {
			m := dockerVariable.FindStringSubmatch(v)
			if value := values[m[1]+m[3]]; value != "" {
				return value
			}
			return m[2]
		})
	}
	found := false
	for _, line := range strings.Split(recipe, "\n") {
		w := strings.Fields(line)
		if len(w) < 2 {
			continue
		}
		switch strings.ToUpper(w[0]) {
		case "ARG":
			if found {
				continue // of a stage, which no FROM can see
			}
			for _, one := range w[1:] {
				name, value, _ := strings.Cut(one, "=")
				values[name] = fill(strings.Trim(value, `"'`))
				if given, ok := args[name]; ok {
					values[name] = given
				}
			}
		case "FROM":
			w = slices.DeleteFunc(w[1:], func(s string) bool { return strings.HasPrefix(s, "--") })
			if len(w) == 0 {
				return "", errors.New("the Dockerfile was not understood")
			}
			on := strings.Trim(fill(w[0]), `"'`)
			if under, ok := stages[strings.ToLower(on)]; ok {
				on = under
			}
			last, found = on, true
			if len(w) == 3 && strings.EqualFold(w[1], "AS") {
				stages[strings.ToLower(w[2])] = on
				if target != "" && strings.EqualFold(w[2], target) {
					return noScratch(on), nil
				}
			}
		}
	}
	if !found || last == "" {
		return "", errors.New("the Dockerfile names no image to begin from")
	}
	if target != "" {
		return "", errors.New("the Dockerfile has no stage called " + target)
	}
	return noScratch(last), nil
}

func noScratch(image string) string {
	if image == "scratch" {
		return ""
	}
	return image
}

// standsOn reports whether an image begins with the layers of another.
func standsOn(layers, base []string) bool {
	return len(base) > 0 && len(layers) >= len(base) && slices.Equal(layers[:len(base)], base)
}

// rebuild looks after a container whose image was built on this machine.
func rebuild(ctx context.Context, d *Docker, c *Container, old *Image, labels map[string]string, refText string, monitorOnly bool, held string, report func(target, blocked string), o Options) (string, error) {
	name := strings.TrimPrefix(c.Name, "/")
	leave := func(why string) (string, error) {
		report("", why)
		logs.Logf("info", "Skipping "+name+" ("+refText+"): "+why)
		return "skipped", nil
	}
	args, err := composeArgs(labels)
	if err != nil {
		return leave(err.Error())
	}
	service := labels[composeService]
	plan, err := planOf(ctx, d.sock, args, service)
	if err != nil {
		return leave(text.ClipWords(err.Error(), 200))
	}
	recipe, err := plan.recipe()
	if err != nil {
		return leave(text.ClipWords(err.Error(), 200))
	}
	from, err := baseOf(recipe, plan.Target, plan.Args)
	if err != nil {
		return leave(text.ClipWords(err.Error(), 200))
	}
	if from == "" {
		return leave(containerFromScratch)
	}
	base := ParseRef(from)
	if base.Digest != "" {
		return leave(containerBasePinned)
	}
	cred := LoadCred(base.Registry)
	now, err := remoteImage(ctx, base, cred, d.arch)
	if err != nil {
		return "", fmt.Errorf("cannot ask the registry about %s, which %s is built on: %w", from, refText, err)
	}
	if now == nil {
		return leave("the image it is built on, " + text.ClipWords(from, 100) + ", is not made for this machine")
	}
	if standsOn(old.RootFS.Layers, now.Layers) {
		return "fresh", nil
	}
	target := "built on the newer " + from
	if across := crossesDatabase(old.Config, now.Config); across != "" {
		report(target, containerMigration(across))
		logs.Logf("warn", "Skipping "+name+": "+containerMigration(across))
		return "skipped", nil
	}
	if monitorOnly {
		logs.Logf("info", "Update available for "+name+" ("+refText+"): "+from+", which it is built on, has moved; nothing was changed")
		report(target, held)
		return "available", nil
	}

	// Another container of the same image may have had it built already.
	fresh, err := d.Image(ctx, refText)
	if err != nil || !standsOn(fresh.RootFS.Layers, now.Layers) {
		logs.Logf("info", "Building "+refText+" again: "+from+", which it is built on, has moved")
		building, cancel := context.WithTimeout(ctx, buildTime)
		out, err := composeRun(building, d.sock, append(slices.Clone(args), "build", "--pull", service)...)
		cancel()
		if err != nil {
			if id := leftByBuild(out); id != "" {
				tidy, cancel := context.WithTimeout(context.Background(), time.Minute)
				if rerr := d.Remove(tidy, id, false); rerr != nil {
					logs.Logf("warn", "The container of the step that failed could not be removed", "container", id, "why", rerr)
				}
				cancel()
			}
			return "", fmt.Errorf("%s could not be built again: %w", refText, err)
		}
		if fresh, err = d.Image(ctx, refText); err != nil {
			return "", err
		}
	}
	// The container keeps the image it has when the new one is not right,
	// and so does its tag: the next "compose up" must not take the other.
	back := func(err error) (string, error) {
		undo, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if terr := d.Tag(undo, old.ID, refText); terr != nil {
			return "", fmt.Errorf("%w; and the tag %s could not be given back to the image the container has: %v", err, refText, terr)
		}
		return "", err
	}
	if !standsOn(fresh.RootFS.Layers, now.Layers) {
		return back(fmt.Errorf("%s was built again and still does not stand on the %s of the registry", refText, from))
	}
	logs.Logf("info", "Built "+refText+" ("+short(fresh.ID)+")")
	if err := recreate(ctx, d, c, old, fresh, refText, o, nil); err != nil {
		return back(err)
	}
	cleanup(ctx, d, old, refText, o)
	return "updated", nil
}
