// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// containerd without Docker, through its command nerdctl (nerdctl, "Command
// reference"). containerd's own API is gRPC, which Go's standard library does
// not speak. What is newer is told and nothing is changed: nerdctl does not
// say of a container everything it would take to make it again as it was.

const nerdctlOnly = "patchbreech only reports on containerd; make the container again yourself, for example with nerdctl compose pull and nerdctl compose up -d"

// Nerdctl is the containers of containerd, in one of its namespaces or all.
type Nerdctl struct{ Namespace string }

var containerdName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,75}$`)

// NewNerdctl looks for the command.
func NewNerdctl(namespace string) (*Nerdctl, error) {
	if namespace != "" && !containerdName.MatchString(namespace) {
		return nil, fmt.Errorf("%q is not the name of a containerd namespace", namespace)
	}
	if _, err := exec.LookPath("nerdctl"); err != nil {
		return nil, errors.New("containers of containerd are read with the command nerdctl, which is not installed here")
	}
	return &Nerdctl{namespace}, nil
}

// nerdctl runs the command. It is replaced in tests.
var nerdctl = func(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	return hostos.Local{}.Run(ctx, "nerdctl", args...)
}

type nerdContainer struct {
	namespace, name, image, state string
	labels                        map[string]string
}

func (n *Nerdctl) list(ctx context.Context, o Options) ([]nerdContainer, error) {
	spaces := []string{n.Namespace}
	if n.Namespace == "" {
		out, err := nerdctl(ctx, "namespace", "ls", "-q")
		if err != nil {
			return nil, fmt.Errorf("the namespaces of containerd cannot be listed: %w", err)
		}
		// Kubernetes looks after its own.
		spaces = slices.DeleteFunc(strings.Fields(out), func(s string) bool { return s == "k8s.io" || !containerdName.MatchString(s) })
	}
	var all []nerdContainer
	for _, ns := range spaces {
		out, err := nerdctl(ctx, "--namespace", ns, "ps", "-a", "-q", "--no-trunc")
		if err != nil {
			return nil, fmt.Errorf("the containers of the namespace %s cannot be listed: %w", ns, err)
		}
		ids := slices.DeleteFunc(strings.Fields(out), func(s string) bool { return !containerdName.MatchString(s) })
		if len(ids) == 0 {
			continue
		}
		if out, err = nerdctl(ctx, append([]string{"--namespace", ns, "inspect", "--mode=dockercompat"}, ids...)...); err != nil {
			return nil, fmt.Errorf("the containers of the namespace %s cannot be read: %w", ns, err)
		}
		var found []struct {
			Name, Image string
			Config      struct {
				Image  string
				Labels map[string]string
			}
			State struct{ Status string }
		}
		if err := json.Unmarshal([]byte(out), &found); err != nil {
			return nil, fmt.Errorf("what nerdctl says of the containers was not understood: %w", err)
		}
		for _, c := range found {
			image := c.Config.Image
			if image == "" {
				image = c.Image
			}
			name := strings.TrimPrefix(c.Name, "/")
			if n.Namespace == "" && ns != "default" {
				name = ns + "/" + name
			}
			row := Summary{Names: []string{"/" + name}, Image: image, Labels: c.Config.Labels, State: c.State.Status}
			if selected(row, name, o) {
				all = append(all, nerdContainer{ns, name, image, c.State.Status, c.Config.Labels})
			}
		}
	}
	return all, nil
}

// Chosen is every container that is looked after.
func (n *Nerdctl) Chosen(ctx context.Context, o Options) ([]Summary, error) {
	list, err := n.list(ctx, o)
	var out []Summary
	for _, c := range list {
		out = append(out, Summary{Names: []string{"/" + c.name}, Image: c.image, Labels: c.labels, State: c.state})
	}
	return out, err
}

// Session looks at every container once.
func (n *Nerdctl) Session(ctx context.Context, o Options) Result {
	var res Result
	list, err := n.list(ctx, o)
	if err != nil {
		logs.Logf("error", err.Error())
		res.Failed++
		return res
	}
	for _, c := range list {
		if ctx.Err() != nil {
			break
		}
		res.Scanned++
		if o.Progress != nil {
			o.Progress()
		}
		outcome, err := n.look(ctx, o, c)
		switch {
		case err != nil:
			logs.Logf("error", fmt.Sprintf("Unable to check container %q: %v. Proceeding to next.", c.name, err))
			res.Failed++
		case outcome == "available":
			res.Available++
		case outcome == "skipped":
			res.Skipped++
		}
		o.Ran.tell(c.name, outcome, err)
	}
	return res
}

func (n *Nerdctl) look(ctx context.Context, o Options, c nerdContainer) (string, error) {
	report := func(target, blocked string) {
		if o.Report != nil {
			o.Report(model.Update{Provider: "container", Name: c.name, Current: strings.SplitN(c.image, "@", 2)[0], Target: target, Blocked: blocked})
		}
	}
	if c.image == "" || strings.HasPrefix(c.image, "sha256:") || strings.HasPrefix(c.image, "-") {
		report("", containerNoTag)
		return "skipped", nil
	}
	ref := ParseRef(c.image)
	if ref.Digest != "" {
		report("", ContainerPinned)
		return "skipped", nil
	}
	if wanted(c.labels, "no-pull", o.NoPull, o) {
		return "fresh", nil
	}
	out, err := nerdctl(ctx, "--namespace", c.namespace, "image", "inspect", c.image)
	if err != nil {
		return "", fmt.Errorf("its image cannot be read: %w", err)
	}
	var images []Image
	if err := json.Unmarshal([]byte(out), &images); err != nil || len(images) == 0 {
		return "", errors.New("what nerdctl says of its image was not understood")
	}
	var local []string
	for _, rd := range images[0].RepoDigests {
		if p := ParseRef(rd); p.Registry == ref.Registry && p.Repo == ref.Repo {
			local = append(local, p.Digest)
		}
	}
	if len(local) == 0 {
		report("", containerNowhere)
		return "skipped", nil
	}
	cred := LoadCred(ref.Registry)
	remote, err := RemoteDigest(ctx, ref, cred)
	if err != nil {
		return "", fmt.Errorf("cannot ask the registry about %s: %w", c.image, err)
	}
	if slices.Contains(local, remote) {
		return "fresh", nil
	}
	logs.Logf("info", "Update available for "+c.name+" ("+c.image+"); "+nerdctlOnly)
	report(short(remote), nerdctlOnly)
	return "available", nil
}
