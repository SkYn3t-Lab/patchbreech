// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// Images built from a Git repository. The repository's server is asked which
// commit a branch or tag is at, in the way Git itself asks (gitprotocol-http,
// "Smart Clients"), so no Git is needed on this machine. When that commit is
// not the one the image was built from, the engine is handed the address and
// clones and builds it by itself (Engine API, "Build an image", remote).

// GitOptions say which containers are built again from Git, and how a private
// repository is signed in to.
type GitOptions struct {
	All    bool              // every container that names a repository, whatever its labels say of watching
	Images map[string]string // image name to repository[#ref], for containers without a label
	Host   string            // the one server that is shown the token
	User   string
	Token  string
}

// gitCommit is the label that keeps which commit an image was built from.
const gitCommit = "patchbreech.git-commit"

const (
	gitMost  = 64 << 20 // the most a server's list of branches and tags may be
	gitLimit = time.Minute
)

type gitSource struct {
	repo, ref, folder string
	dockerfile        string
	target            string
	args              map[string]string
}

// gitOf is the repository a container's image is built from, or nil. The
// labels are this program's own or Watchtower's; one of Watchtower's that only
// names the repository does not turn the watching on, as it does not there.
func gitOf(labels map[string]string, refText string, o GitOptions) (*gitSource, error) {
	repo, named := label(labels, "git-repo")
	if !named {
		if repo = o.Images[refText]; repo == "" {
			repo = o.Images[strings.TrimSuffix(refText, ":latest")]
		}
	}
	if repo == "" {
		return nil, nil
	}
	_, own := labels["patchbreech.git-repo"]
	watch := o.All || own || !named
	if v, ok := label(labels, "git-watch"); ok {
		watch, _ = strconv.ParseBool(v)
	}
	if !watch {
		return nil, nil
	}
	g, err := parseGit(repo)
	if err != nil {
		return nil, err
	}
	for key, to := range map[string]*string{"git-ref": &g.ref, "git-context": &g.folder, "git-dockerfile": &g.dockerfile} {
		if v, _ := label(labels, key); v != "" {
			*to = v
		}
	}
	return g, g.check()
}

// parseGit reads an address such as https://example.com/app.git#main:folder.
func parseGit(at string) (*gitSource, error) {
	at, fragment, _ := strings.Cut(at, "#")
	g := &gitSource{repo: at}
	g.ref, g.folder, _ = strings.Cut(fragment, ":")
	return g, g.check()
}

var (
	gitRef    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/+-]{0,200}$`)
	gitFolder = regexp.MustCompile(`^[A-Za-z0-9._][A-Za-z0-9._/+ -]{0,300}$`)
	gitHash   = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)
)

func (g *gitSource) check() error {
	u, err := url.Parse(g.repo)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.RawQuery != "" {
		return errors.New("the Git repository has to be an https:// address")
	}
	if u.User != nil {
		return errors.New("the address of the Git repository holds a user name or password: give them with --git-user and --git-token-file")
	}
	if g.ref != "" && (!gitRef.MatchString(g.ref) || strings.Contains(g.ref, "..")) {
		return errors.New("that is not the name of a branch or tag: " + strconv.Quote(text.Clip(g.ref, 60)))
	}
	for _, f := range []string{g.folder, g.dockerfile} {
		if f != "" && (!gitFolder.MatchString(f) || strings.Contains("/"+f+"/", "/../")) {
			return errors.New("that is not a folder or file of the repository: " + strconv.Quote(text.Clip(f, 60)))
		}
	}
	return nil
}

// login is the user name and token for the repository, when its server is the
// one they were given for. A label may name any server, and none but that one
// is ever shown the token.
func (g *gitSource) login(o GitOptions) (user, token string) {
	u, _ := url.Parse(g.repo)
	if o.Token == "" || !strings.EqualFold(u.Host, o.Host) {
		return "", ""
	}
	return o.User, o.Token
}

var gitClient = &http.Client{Timeout: gitLimit}

// hosted is the commit the branch or tag is at now.
func (g *gitSource) hosted(ctx context.Context, o GitOptions) (string, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", strings.TrimSuffix(g.repo, "/")+"/info/refs?service=git-upload-pack", nil)
	if err != nil {
		return "", err
	}
	if user, token := g.login(o); token != "" {
		req.SetBasicAuth(user, token)
	}
	resp, err := gitClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("the Git server does not answer: %w", err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized, resp.StatusCode == http.StatusForbidden, resp.StatusCode == http.StatusNotFound:
		return "", fmt.Errorf("the Git server has no such repository, or it is private and needs a token (status %d)", resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		return "", fmt.Errorf("the Git server answered with status %d", resp.StatusCode)
	case resp.Header.Get("Content-Type") != "application/x-git-upload-pack-advertisement":
		return "", errors.New("that address is not a Git repository's")
	}
	return g.pick(io.LimitReader(resp.Body, gitMost))
}

// pick finds the branch or tag in what a server lists. A tag with a message of
// its own is listed twice, the second time with ^{} and the commit it is on.
func (g *gitSource) pick(r io.Reader) (string, error) {
	in := bufio.NewReader(r)
	found := map[string]string{}
	for ended := 0; ended < 2; {
		var size [4]byte
		if _, err := io.ReadFull(in, size[:]); err != nil {
			return "", fmt.Errorf("the Git server's list of branches ends early: %w", err)
		}
		n, err := strconv.ParseUint(string(size[:]), 16, 16)
		if err != nil || n > 0 && n < 4 {
			return "", errors.New("the Git server's list of branches was not understood")
		}
		if n == 0 {
			ended++ // one after the service's name, one at the end
			continue
		}
		line := make([]byte, n-4)
		if _, err := io.ReadFull(in, line); err != nil {
			return "", fmt.Errorf("the Git server's list of branches ends early: %w", err)
		}
		s, _, _ := strings.Cut(strings.TrimSuffix(string(line), "\n"), "\x00")
		if id, name, ok := strings.Cut(s, " "); ok && gitHash.MatchString(id) {
			switch name {
			case "HEAD", g.ref, "refs/heads/" + g.ref, "refs/tags/" + g.ref, "refs/tags/" + g.ref + "^{}":
				found[name] = id
			}
		}
	}
	names := []string{"refs/heads/" + g.ref, "refs/tags/" + g.ref + "^{}", "refs/tags/" + g.ref, g.ref}
	if g.ref == "" {
		names = []string{"HEAD"}
	}
	for _, name := range names {
		if id := found[name]; id != "" {
			return id, nil
		}
	}
	if g.ref == "" {
		return "", errors.New("the Git repository is empty")
	}
	return "", errors.New("the Git repository has no branch or tag " + strconv.Quote(g.ref))
}

// Build has the engine clone the repository and build the image under a tag.
func (d *Docker) Build(ctx context.Context, g *gitSource, commit, tag string, o GitOptions) error {
	at, _ := url.Parse(g.repo)
	user, token := g.login(o)
	if token != "" {
		at.User = url.UserPassword(user, token)
	}
	remote := at.String() + "#" + g.ref
	if g.folder != "" {
		remote += ":" + g.folder
	}
	marks, _ := json.Marshal(map[string]string{gitCommit: commit, "org.opencontainers.image.revision": commit})
	q := url.Values{"remote": {remote}, "t": {tag}, "labels": {string(marks)}, "pull": {"1"}, "rm": {"1"}, "forcerm": {"1"}}
	if g.dockerfile != "" {
		q.Set("dockerfile", g.dockerfile)
	}
	if g.target != "" {
		q.Set("target", g.target)
	}
	if len(g.args) > 0 {
		args, _ := json.Marshal(g.args)
		q.Set("buildargs", string(args))
	}
	// Whatever the engine says of the address, the token is not repeated.
	hide := func(s string) string {
		if token != "" {
			s = strings.NewReplacer(token, "(token)", url.QueryEscape(token), "(token)", url.PathEscape(token), "(token)").Replace(s)
		}
		return logs.Redact(s)
	}
	resp, err := d.do(ctx, "POST", "/build", q, nil, nil)
	if err != nil {
		return errors.New(hide(err.Error()))
	}
	defer resp.Body.Close()
	dec := json.NewDecoder(resp.Body)
	last := ""
	for {
		var m struct {
			Stream string `json:"stream"`
			Error  string `json:"error"`
		}
		if err := dec.Decode(&m); err == io.EOF {
			return nil
		} else if err != nil {
			return errors.New(hide(err.Error()))
		}
		if m.Error != "" {
			return errors.New(hide(text.ClipWords(m.Error, 300)) + "; the last step was: " + hide(text.Clip(last, 120)))
		}
		if strings.HasPrefix(m.Stream, "Step ") {
			last = strings.TrimSpace(m.Stream)
		}
	}
}

// followGit looks after a container whose image is built from a repository.
func followGit(ctx context.Context, d *Docker, c *Container, old *Image, g *gitSource, refText string, monitorOnly bool, held string, report func(target, blocked string), o Options) (string, error) {
	name := strings.TrimPrefix(c.Name, "/")
	commit, err := g.hosted(ctx, o.Git)
	if err != nil {
		return "", fmt.Errorf("cannot tell whether %s has moved: %w", g.repo, err)
	}
	marks, _ := old.Config["Labels"].(map[string]any)
	has, _ := marks[gitCommit].(string)
	if has == "" {
		has, _ = marks["org.opencontainers.image.revision"].(string)
	}
	if has == commit || len(has) >= 7 && strings.HasPrefix(commit, has) {
		return "fresh", nil
	}
	branch := g.ref
	if branch == "" {
		branch = "the default branch"
	}
	target := branch + " at " + commit[:12]
	if monitorOnly {
		logs.Logf("info", "Update available for "+name+" ("+refText+"): "+g.repo+" has moved, "+target+"; nothing was changed")
		report(target, held)
		return "available", nil
	}
	// Another container of the same image may have had it built already.
	fresh, err := d.Image(ctx, refText)
	if err == nil {
		now, _ := fresh.Config["Labels"].(map[string]any)
		if now[gitCommit] != commit {
			err = errors.New("not built yet")
		}
	}
	if err != nil {
		logs.Logf("info", "Building "+refText+" from "+g.repo+", "+target)
		building, cancel := context.WithTimeout(ctx, buildTime)
		err = d.Build(building, g, commit, refText, o.Git)
		cancel()
		if err != nil {
			return "", fmt.Errorf("%s could not be built from %s: %w", refText, g.repo, err)
		}
		if fresh, err = d.Image(ctx, refText); err != nil {
			return "", err
		}
	}
	if across := crossesDatabase(old.Config, fresh.Config); across != "" {
		report(target, containerMigration(across))
		logs.Logf("warn", "Skipping "+name+": "+containerMigration(across))
		return "skipped", giveBack(d, old, refText, nil)
	}
	return takeBuilt(ctx, d, c, old, fresh, refText, o)
}

// takeBuilt puts a container on the image that was just built. The container
// keeps the image it has when the new one is not right, and so does its tag:
// the next "compose up" must not take the other.
func takeBuilt(ctx context.Context, d *Docker, c *Container, old, fresh *Image, refText string, o Options) (string, error) {
	logs.Logf("info", "Built "+refText+" ("+short(fresh.ID)+")")
	if err := recreate(ctx, d, c, old, fresh, refText, o, nil); err != nil {
		return "", giveBack(d, old, refText, err)
	}
	cleanup(ctx, d, old, refText, o)
	return "updated", nil
}

// giveBack gives a tag to the image it had before a build.
func giveBack(d *Docker, old *Image, refText string, err error) error {
	undo, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if terr := d.Tag(undo, old.ID, refText); terr != nil {
		return errors.Join(err, fmt.Errorf("the tag %s could not be given back to the image the container has: %w", refText, terr))
	}
	return err
}
