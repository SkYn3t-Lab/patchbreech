// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// The workloads of a Kubernetes cluster. What their images have newer is
// told; a workload that asks for it, and only when changing was asked for as
// well, gets its image pinned to the new digest and is watched until the new
// pods are ready, or set back.

// Looker is something beside a Docker engine whose containers are looked at
// the same way.
type Looker interface {
	Session(ctx context.Context, o Options) Result
	Chosen(ctx context.Context, o Options) ([]Summary, error)
}

// Kube is a cluster's API.
type Kube struct {
	server, token, tokenFile string
	hc                       *http.Client
	namespaces               []string
	update                   bool
}

// kubeUpdate is the label or annotation a workload asks to be changed with.
const kubeUpdate = "patchbreech.update"

// The most one answer of the API may be, and how many are asked for of a list
// at a time (Kubernetes, "Retrieving large results sets in chunks").
const (
	kubeMost = 32 << 20
	kubePage = "250"
)

var namespaceName = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)

// NewKube reads how the cluster is reached. It asks the cluster nothing.
func NewKube(o KubeOptions) (*Kube, error) {
	for _, n := range o.Namespaces {
		if !namespaceName.MatchString(n) {
			return nil, fmt.Errorf("%q is not the name of a namespace", n)
		}
	}
	var k *Kube
	var err error
	if o.Config == "" {
		k, err = inCluster()
	} else {
		k, err = fromKubeconfig(o)
	}
	if err != nil {
		return nil, err
	}
	k.namespaces, k.update = o.Namespaces, o.Update
	return k, nil
}

// Server is the address of the cluster's API.
func (k *Kube) Server() string { return k.server }

func (k *Kube) call(ctx context.Context, method, path string, q url.Values, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	u := k.server + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return err
	}
	if body != nil {
		// Containers are matched by their names, and the rest of each is left
		// as it is (Kubernetes, "strategic merge patch").
		req.Header.Set("Content-Type", "application/strategic-merge-patch+json")
	}
	token := k.token
	if k.tokenFile != "" {
		// Read each time: the cluster puts a new one there before this one ends.
		b, err := os.ReadFile(k.tokenFile)
		if err != nil {
			return fmt.Errorf("the token for the cluster cannot be read: %w", err)
		}
		token = strings.TrimSpace(string(b))
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := k.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, kubeMost+1))
	switch {
	case err != nil:
		return err
	case len(answer) > kubeMost:
		return errors.New("the cluster's answer is larger than is read")
	case resp.StatusCode == http.StatusUnauthorized:
		return errors.New("the cluster did not take the sign-in: the token or client certificate is wrong or has ended")
	case resp.StatusCode >= 300:
		var status struct{ Message string }
		if json.Unmarshal(answer, &status) != nil || status.Message == "" {
			status.Message = http.StatusText(resp.StatusCode)
		}
		return &apiError{resp.StatusCode, status.Message}
	case out == nil:
		return nil
	}
	if err := json.Unmarshal(answer, out); err != nil {
		return fmt.Errorf("the cluster's answer was not understood: %w", err)
	}
	return nil
}

// workloadKind is one kind of workload and where the API has it.
type workloadKind struct{ kind, group, plural string }

var workloadKinds = []workloadKind{
	{"deployment", "apps/v1", "deployments"},
	{"statefulset", "apps/v1", "statefulsets"},
	{"daemonset", "apps/v1", "daemonsets"},
	{"cronjob", "batch/v1", "cronjobs"},
}

type kubeContainer struct{ Name, Image string }

type podSpec struct{ Containers, InitContainers []kubeContainer }

type kubeMeta struct {
	Name, Namespace     string
	Labels, Annotations map[string]string
	Generation          int64
	OwnerReferences     []struct{ Kind, Name string }
}

type workload struct {
	Metadata kubeMeta
	Spec     struct {
		Replicas *int
		Paused   bool
		Selector struct {
			MatchLabels map[string]string
		}
		Template       struct{ Spec podSpec }
		UpdateStrategy struct{ Type string }
		JobTemplate    struct {
			Spec struct {
				Template struct{ Spec podSpec }
			}
		}
	}
	Status struct {
		ObservedGeneration                                              int64
		Replicas, UpdatedReplicas, AvailableReplicas, ReadyReplicas     int
		CurrentRevision, UpdateRevision                                 string
		DesiredNumberScheduled, UpdatedNumberScheduled, NumberAvailable int
		Conditions                                                      []struct{ Type, Status, Reason, Message string }
	}

	of   workloadKind
	name string // namespace/kind/name
}

func (w *workload) pods() podSpec {
	if w.of.kind == "cronjob" {
		return w.Spec.JobTemplate.Spec.Template.Spec
	}
	return w.Spec.Template.Spec
}

func (w *workload) path() string {
	return "/apis/" + w.of.group + "/namespaces/" + url.PathEscape(w.Metadata.Namespace) + "/" + w.of.plural + "/" + url.PathEscape(w.Metadata.Name)
}

// list reads every object of one kind in the namespaces that are looked at.
func kubeList[T any](ctx context.Context, k *Kube, group, plural string) ([]T, error) {
	spaces := k.namespaces
	if len(spaces) == 0 {
		spaces = []string{""}
	}
	var out []T
	for _, ns := range spaces {
		path := "/apis/" + group
		if group == "v1" {
			path = "/api/v1"
		}
		if ns != "" {
			path += "/namespaces/" + ns
		}
		q := url.Values{"limit": {kubePage}}
		for page := 0; ; page++ {
			var list struct {
				Metadata struct{ Continue string }
				Items    []T
			}
			if err := k.call(ctx, "GET", path+"/"+plural, q, nil, &list); err != nil {
				return nil, fmt.Errorf("the %s cannot be listed: %w", plural, err)
			}
			out = append(out, list.Items...)
			if list.Metadata.Continue == "" {
				break
			}
			if page > 200 {
				return nil, fmt.Errorf("the list of %s does not end", plural)
			}
			q.Set("continue", list.Metadata.Continue)
		}
	}
	return out, nil
}

// chosen is every workload a run with these options looks after.
func (k *Kube) chosen(ctx context.Context, o Options) ([]*workload, []Summary, error) {
	var out []*workload
	var rows []Summary
	for _, of := range workloadKinds {
		list, err := kubeList[*workload](ctx, k, of.group, of.plural)
		if err != nil {
			return nil, nil, err
		}
		for _, w := range list {
			w.of, w.name = of, w.Metadata.Namespace+"/"+of.kind+"/"+w.Metadata.Name
			labels := map[string]string{}
			for _, from := range []map[string]string{w.Metadata.Annotations, w.Metadata.Labels} {
				for key, v := range from {
					labels[key] = v
				}
			}
			var images []string
			for _, c := range w.pods().Containers {
				images = append(images, c.Image)
			}
			row := Summary{ID: w.name, Names: []string{"/" + w.name}, Image: strings.SplitN(strings.Join(images, " "), "@", 2)[0], Labels: labels, State: "running"}
			if selected(row, w.name, o) {
				out, rows = append(out, w), append(rows, row)
			}
		}
	}
	return out, rows, nil
}

// Chosen is every workload that is looked after.
func (k *Kube) Chosen(ctx context.Context, o Options) ([]Summary, error) {
	_, rows, err := k.chosen(ctx, o)
	return rows, err
}

type pod struct {
	Metadata kubeMeta
	Status   struct {
		ContainerStatuses, InitContainerStatuses []struct{ Name, ImageID string }
	}
}

// running is the digests the pods of a workload run one container on.
func (w *workload) running(pods []pod, container string) []string {
	var out []string
	for _, p := range pods {
		if p.Metadata.Namespace != w.Metadata.Namespace || !w.owns(p) {
			continue
		}
		for _, s := range slices.Concat(p.Status.ContainerStatuses, p.Status.InitContainerStatuses) {
			if _, digest, ok := strings.Cut(s.ImageID, "@"); ok && s.Name == container && digestShape.MatchString(digest) && !slices.Contains(out, digest) {
				out = append(out, digest)
			}
		}
	}
	return out
}

func (w *workload) owns(p pod) bool {
	// A CronJob's pods belong to its Jobs, which are named after it and a number.
	if w.of.kind == "cronjob" {
		for _, owner := range p.Metadata.OwnerReferences {
			number, ok := strings.CutPrefix(owner.Name, w.Metadata.Name+"-")
			if owner.Kind == "Job" && ok && number != "" && strings.Trim(number, "0123456789") == "" {
				return true
			}
		}
		return false
	}
	for key, v := range w.Spec.Selector.MatchLabels {
		if p.Metadata.Labels[key] != v {
			return false
		}
	}
	return len(w.Spec.Selector.MatchLabels) > 0
}

// Session looks at every workload once.
func (k *Kube) Session(ctx context.Context, o Options) Result {
	var res Result
	list, rows, err := k.chosen(ctx, o)
	var pods []pod
	if err == nil {
		pods, err = kubeList[pod](ctx, k, "v1", "pods")
	}
	if err != nil {
		logs.Logf("error", "Cannot read the cluster: "+err.Error())
		res.Failed++
		return res
	}
	for i, w := range list {
		if ctx.Err() != nil {
			break
		}
		res.Scanned++
		if o.Progress != nil {
			o.Progress()
		}
		outcome, err := k.look(ctx, o, w, rows[i].Labels, pods)
		switch {
		case err != nil:
			logs.Logf("error", fmt.Sprintf("Unable to update %q: %v. Proceeding to next.", w.name, err))
			res.Failed++
		case outcome == "updated":
			res.Updated++
		case outcome == "available":
			res.Available++
		case outcome == "skipped":
			res.Skipped++
		}
		o.Ran.tell(w.name, outcome, err)
	}
	return res
}

// move is one container of a workload that has something newer.
type move struct {
	name, was, to, back string // back is the image it runs now, by digest
	init                bool
}

func (k *Kube) look(ctx context.Context, o Options, w *workload, labels map[string]string, pods []pod) (string, error) {
	spec := w.pods()
	var moves []move
	var blocked []string
	var target, current []string
	noPull := wanted(labels, "no-pull", o.NoPull, o)
	// Which image the cluster's nodes run is asked for the usual one; the
	// digests that are compared stand for all of them.
	reg := &Docker{arch: "amd64"}
	for i, c := range slices.Concat(spec.Containers, spec.InitContainers) {
		if noPull {
			break
		}
		base, pinned, hasDigest := strings.Cut(c.Image, "@")
		ref := ParseRef(base)
		if hasDigest && ParseRef(c.Image).Tag == "" {
			blocked = append(blocked, c.Name+": "+servicePinned)
			continue
		}
		have := []string{pinned}
		if !hasDigest {
			have = w.running(pods, c.Name)
		}
		if len(have) == 0 {
			blocked = append(blocked, c.Name+": its image is not pinned by digest and no pod of it is there to say which one it runs")
			continue
		}
		cred := LoadCred(ref.Registry)
		remote, err := RemoteDigest(ctx, ref, cred)
		if err != nil {
			return "", fmt.Errorf("cannot ask the registry about %s: %w", base, err)
		}
		old := ""
		for _, digest := range have {
			same, err := sameImage(ctx, ref, cred, digest, remote)
			if err != nil {
				return "", fmt.Errorf("cannot ask the registry about %s: %w", base, err)
			}
			if !same {
				old = digest
			}
		}
		if old == "" {
			continue
		}
		current, target = append(current, base+" ("+short(old)+")"), append(target, short(remote))
		if across, err := crossesBetween(ctx, ref, cred, old, remote, reg.arch); err != nil {
			return "", err
		} else if across != "" {
			blocked = append(blocked, c.Name+": "+containerMigration(across))
			continue
		}
		if wait := reg.waiting(ctx, ref, cred, labels, o.MinAge); wait != "" {
			blocked = append(blocked, c.Name+": "+wait)
			continue
		}
		moves = append(moves, move{c.Name, c.Image, withLatest(base) + "@" + remote, withLatest(base) + "@" + old, i >= len(spec.Containers)})
	}
	report := func(why string) {
		if o.Report != nil {
			o.Report(model.Update{Provider: "container", Name: w.name, Current: strings.Join(current, ", "), Target: strings.Join(target, ", "), Blocked: why})
		}
	}
	if len(moves) == 0 {
		if len(blocked) == 0 {
			return "fresh", nil
		}
		why := strings.Join(blocked, "; ")
		logs.Logf("warn", "Skipping "+w.name+": "+why)
		report(why)
		return "skipped", nil
	}
	held := ""
	v, _ := label(labels, "monitor-only")
	switch {
	case v == "true":
		held = containerReportOnly
	case wanted(labels, "monitor-only", o.MonitorOnly, o):
		held = "it is monitor-only"
	case !k.update:
		held = "patchbreech only reports on the cluster unless it is started with --kube-update"
	case labels[kubeUpdate] != "true":
		held = "it does not have the label or annotation " + kubeUpdate + "=true"
	case w.Spec.Paused:
		held = "its rollout is paused"
	case w.Spec.UpdateStrategy.Type == "OnDelete":
		held = "its update strategy is OnDelete, so a new image would wait until somebody deletes its pods"
	}
	if held != "" {
		logs.Logf("info", "Update available for "+w.name+"; "+held+", so nothing was changed")
		report(held)
		return "available", nil
	}
	for _, b := range blocked {
		logs.Logf("warn", "Not moving a container of "+w.name+": "+b)
	}
	return k.roll(ctx, o, w, moves)
}

// sameImage reports whether what runs is what the tag has now: the same
// digest, or one of the images of the list the tag points at, which is what a
// node records when it pulled for its own processor.
func sameImage(ctx context.Context, ref Ref, cred *Cred, runs, tag string) (bool, error) {
	if runs == tag {
		return true, nil
	}
	resp, err := ref.ask(ctx, cred, "GET", "/v2/"+ref.Repo+"/manifests/"+tag, ManifestTypes)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	var m struct{ Manifests []offered }
	if err := json.NewDecoder(io.LimitReader(resp.Body, manifestMost)).Decode(&m); err != nil {
		return false, fmt.Errorf("the manifest of %s was not understood: %w", ref.Familiar(), err)
	}
	return slices.ContainsFunc(m.Manifests, func(o offered) bool { return o.Digest == runs }), nil
}

// imagePatch sets the images of a workload's containers and nothing else.
func imagePatch(w *workload, moves []move, back bool) map[string]any {
	lists := map[string][]map[string]string{}
	for _, m := range moves {
		key, image := "containers", m.to
		if m.init {
			key = "initContainers"
		}
		if back {
			image = m.back
		}
		lists[key] = append(lists[key], map[string]string{"name": m.name, "image": image})
	}
	body := map[string]any{"spec": map[string]any{"template": map[string]any{"spec": lists}}}
	if w.of.kind == "cronjob" {
		body = map[string]any{"spec": map[string]any{"jobTemplate": body}}
	}
	return body
}

func (k *Kube) roll(ctx context.Context, o Options, w *workload, moves []move) (string, error) {
	for _, m := range moves {
		logs.Logf("info", "Updating "+w.name+": "+m.name+" to "+m.to)
	}
	var changed workload
	if err := k.call(ctx, "PATCH", w.path(), nil, imagePatch(w, moves, false), &changed); err != nil {
		return "", err
	}
	// A CronJob has no rollout: its next job takes the new image.
	if w.of.kind == "cronjob" {
		return "updated", nil
	}
	why := k.rolled(ctx, w, changed.Metadata.Generation, time.Duration(o.HealthTimeout)*time.Second, time.Duration(o.Settle)*time.Second)
	if why == nil {
		return "updated", nil
	}
	back, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	if err := k.call(back, "PATCH", w.path(), nil, imagePatch(w, moves, true), nil); err != nil {
		return "", fmt.Errorf("%w; setting the old image back also failed: %v", why, err)
	}
	return "", fmt.Errorf("%w; the image it ran before was set back", why)
}

// rolled waits until every pod of a workload is a new and ready one
// (Kubernetes, "Deployment status") and has stayed so for the settle time: a
// container without a readiness probe is ready the moment it starts, even one
// that ends right after.
func (k *Kube) rolled(ctx context.Context, w *workload, generation int64, limit, settle time.Duration) error {
	until := time.Now().Add(limit)
	var since time.Time
	fell := false
	for {
		now := &workload{of: w.of}
		if err := k.call(ctx, "GET", w.path(), nil, nil, now); err != nil {
			return err
		}
		done, err := now.ready(generation)
		switch {
		case err != nil:
			return err
		case done && since.IsZero():
			since = time.Now()
		case !done && !since.IsZero():
			since, fell = time.Time{}, true
		}
		switch {
		case done && time.Since(since) >= settle:
			return nil
		case !done && time.Now().After(until) && fell:
			return fmt.Errorf("its new pods started and did not stay up within %s", limit)
		case !done && time.Now().After(until):
			return fmt.Errorf("its new pods were not all ready after %s", limit)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

func (w *workload) ready(generation int64) (bool, error) {
	s := w.Status
	if s.ObservedGeneration < generation {
		return false, nil
	}
	want := 1
	if w.Spec.Replicas != nil {
		want = *w.Spec.Replicas
	}
	switch w.of.kind {
	case "deployment":
		for _, c := range s.Conditions {
			if c.Type == "Progressing" && c.Reason == "ProgressDeadlineExceeded" {
				return false, fmt.Errorf("the cluster gave up on the rollout: %s", c.Message)
			}
		}
		return s.UpdatedReplicas >= want && s.Replicas == s.UpdatedReplicas && s.AvailableReplicas >= want, nil
	case "statefulset":
		return s.ReadyReplicas >= want && (s.UpdatedReplicas >= want || s.UpdateRevision == s.CurrentRevision), nil
	}
	return s.UpdatedNumberScheduled >= s.DesiredNumberScheduled && s.NumberAvailable >= s.DesiredNumberScheduled, nil
}
