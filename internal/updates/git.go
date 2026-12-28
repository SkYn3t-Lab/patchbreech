// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// Software that runs from a checkout of its Git repository.
//
// Which checkouts are kept up to date, and with what, is said in Git's own
// settings for the machine, which only an administrator can write:
//
//	git config --system patchbreech./opt/app.follow main
//	git config --system patchbreech./opt/app.after 'systemctl restart app'
//
// "follow" is a branch, or a line of version tags written as for a
// container (1.2, or any). "after" is what has to run once the files are
// new; when it fails, the checkout goes back and it is run again.
//
// A repository's own settings can name programs for Git to run. So Git runs
// as the owner of the checkout and never as an administrator in somebody
// else's folder, and without the repository's hooks.
//
// Nothing of a person's is lost: a checkout with changes of its own, or
// with commits the branch does not have, is listed with that reason and left.

// GitKind is what this kind of update is called.
const GitKind = "git"

// checkout is one folder that is kept up to date.
type checkout struct{ path, follow, after string }

// line is the versions it follows, or that it follows a branch.
func (c checkout) line() (line []string, branch string) {
	if b, ok := strings.CutPrefix(c.follow, "branch:"); ok {
		return nil, b
	}
	if line, err := followLine(c.follow); err == nil {
		return line, ""
	}
	return nil, c.follow
}

// parseCheckouts reads what "git config --null --get-regexp" prints: for
// each setting its name, a line's end, its value and a zero byte.
func parseCheckouts(out string) []checkout {
	of := map[string]*checkout{}
	for _, one := range strings.Split(out, "\x00") {
		name, value, _ := strings.Cut(one, "\n")
		name, ok := strings.CutPrefix(name, "patchbreech.")
		at := strings.LastIndex(name, ".")
		if !ok || at < 1 {
			continue
		}
		path, key := name[:at], name[at+1:]
		if of[path] == nil {
			of[path] = &checkout{path: path}
		}
		switch key {
		case "follow":
			of[path].follow = strings.TrimSpace(value)
		case "after":
			of[path].after = value
		}
	}
	var list []checkout
	for _, c := range of {
		if c.follow != "" && filepath.IsAbs(c.path) {
			list = append(list, *c)
		}
	}
	sort.Slice(list, func(a, b int) bool { return list[a].path < list[b].path })
	return list
}

// gitProvider keeps checkouts up to date on the machine it runs on.
type gitProvider struct {
	x hostos.Executor
	// script runs what is to run afterward.
	script func(ctx context.Context, shell, body string) (int, string)
}

func (gitProvider) Name() string { return GitKind }

func (p gitProvider) checkouts(ctx context.Context) []checkout {
	out, err := p.x.Run(ctx, "git", "config", "--system", "--null", "--get-regexp", `^patchbreech\.`)
	if err != nil {
		return nil // no Git, no such file, or nothing of this in it
	}
	return parseCheckouts(out)
}

func (p gitProvider) Present(ctx context.Context) bool { return len(p.checkouts(ctx)) > 0 }

// git runs Git in the checkout, as its owner.
func (c checkout) git(ctx context.Context, args ...string) (string, error) {
	args = append([]string{"-C", c.path, "-c", "core.hooksPath=" + os.DevNull, "-c", "core.fsmonitor=false"}, args...)
	out, err := runAsOwner(ctx, c.path, []string{"GIT_TERMINAL_PROMPT=0", "GIT_SSH_COMMAND=ssh -o BatchMode=yes", "LC_ALL=C"}, "git", args...)
	return strings.TrimSpace(out), err
}

// gitMove is where a checkout is and where it should go.
type gitMove struct {
	at       string // the commit it is on
	from, to string // as a person is told them
	ref      string // what is fetched: a branch or a tag of the remote
	blocked  string
}

const (
	gitChanged   = "it has changes that are in no commit; they would be lost"
	gitNoVersion = "it is on no version tag, so there is no version to go on from"
)

// next asks the remote where the checkout should be. It writes nothing. A
// move with no "to" is a checkout that is up to date.
func (c checkout) next(ctx context.Context) (m gitMove, err error) {
	if m.at, err = c.git(ctx, "rev-parse", "HEAD"); err != nil {
		return m, err
	}
	line, branch := c.line()
	if branch != "" {
		out, err := c.git(ctx, "ls-remote", "origin", "refs/heads/"+branch)
		if err != nil {
			return m, err
		}
		target, _, _ := strings.Cut(out, "\t")
		if target == "" {
			return m, fmt.Errorf("its remote has no branch %s", branch)
		}
		if target == m.at {
			return m, nil
		}
		// What the branch has may be here already, under commits of its own.
		if _, err := c.git(ctx, "merge-base", "--is-ancestor", target, "HEAD"); err == nil {
			return m, nil
		}
		m.from, m.to, m.ref = short(m.at), short(target), "refs/heads/"+branch
	} else {
		out, err := c.git(ctx, "ls-remote", "--tags", "--refs", "origin")
		if err != nil {
			return m, err
		}
		var tags []string
		for _, l := range strings.Split(out, "\n") {
			if _, ref, ok := strings.Cut(l, "\trefs/tags/"); ok {
				tags = append(tags, ref)
			}
		}
		// A commit can have several tags: the highest version is what it is.
		here, err := c.git(ctx, "tag", "--points-at", "HEAD")
		if err != nil {
			return m, err
		}
		var have string
		for _, tag := range strings.Fields(here) {
			t, ok := parseTag(tag)
			if was, _ := parseTag(have); ok && (have == "" || t.compare(was) > 0) {
				have = tag
			}
		}
		if have == "" {
			m.from, m.blocked = short(m.at), gitNoVersion
			return m, nil
		}
		to, _, err := newestTag("", have, tags, line)
		if err != nil || to == "" {
			return m, err
		}
		m.from, m.to, m.ref = have, to, "refs/tags/"+to
	}
	changed, err := c.git(ctx, "status", "--porcelain", "--untracked-files=no")
	if err != nil {
		return m, err
	}
	if changed != "" {
		m.blocked = gitChanged
	}
	return m, nil
}

func (p gitProvider) Scan(ctx context.Context) ([]model.Update, error) {
	var out []model.Update
	var failed []string
	for _, c := range p.checkouts(ctx) {
		m, err := c.next(ctx)
		switch {
		case err != nil:
			failed = append(failed, c.path+": "+err.Error())
		case m.to != "" || m.blocked != "":
			out = append(out, model.Update{Provider: GitKind, Name: c.path, Current: m.from, Target: m.to, Blocked: m.blocked})
		}
	}
	if len(failed) > 0 {
		return out, errors.New(strings.Join(failed, "; "))
	}
	return out, nil
}

func (p gitProvider) Apply(ctx context.Context, updates []model.Update) error {
	var failed []string
	all := p.checkouts(ctx)
	for _, u := range updates {
		err := errors.New("this machine's Git settings no longer say what it follows")
		for _, c := range all {
			if c.path == u.Name {
				err = p.move(ctx, c)
			}
		}
		if err != nil {
			failed = append(failed, u.Name+": "+err.Error())
		}
	}
	if len(failed) > 0 {
		return errors.New(strings.Join(failed, "; "))
	}
	return nil
}

func (p gitProvider) move(ctx context.Context, c checkout) error {
	m, err := c.next(ctx)
	if err != nil {
		return err
	}
	if m.blocked != "" {
		return errors.New(m.blocked)
	}
	if m.to == "" {
		return nil
	}
	if _, err := c.git(ctx, "fetch", "--quiet", "--no-tags", "origin", "+"+m.ref+":refs/patchbreech/next"); err != nil {
		return err
	}
	on, _ := c.git(ctx, "symbolic-ref", "--quiet", "--short", "HEAD")
	if strings.HasPrefix(m.ref, "refs/heads/") {
		if _, err := c.git(ctx, "merge-base", "--is-ancestor", "HEAD", "refs/patchbreech/next"); err != nil {
			return errors.New("the branch no longer holds the commit this checkout is on, or the checkout has commits of its own; a person has to decide which counts")
		}
	} else if _, err := c.git(ctx, "tag", "--force", m.to, "refs/patchbreech/next"); err != nil {
		return err
	}
	// put has the checkout, and the branch it is on, be at a commit.
	put := func(ctx context.Context, commit string) error {
		args := []string{"checkout", "--quiet", "--detach", commit}
		if on != "" && strings.HasPrefix(m.ref, "refs/heads/") {
			args = []string{"reset", "--quiet", "--keep", commit}
		}
		if _, err := c.git(ctx, args...); err != nil {
			return err
		}
		if _, err := os.Stat(filepath.Join(c.path, ".gitmodules")); err == nil {
			_, err := c.git(ctx, "submodule", "--quiet", "update", "--init", "--recursive")
			return err
		}
		return nil
	}
	after := func() error {
		if c.after == "" {
			return nil
		}
		if exit, out := p.script(ctx, "sh", "cd "+hostos.ShellWord(c.path)+" || exit 1\n"+c.after+"\n"); exit != 0 {
			return fmt.Errorf("what runs after the update ended with exit status %d: %s", exit, lastLine(out))
		}
		return nil
	}
	if err = put(ctx, "refs/patchbreech/next^{commit}"); err == nil {
		if err = after(); err == nil {
			return nil
		}
	}
	if on != "" && !strings.HasPrefix(m.ref, "refs/heads/") {
		c.git(ctx, "checkout", "--quiet", on)
	}
	if back := put(context.WithoutCancel(ctx), m.at); back != nil {
		return fmt.Errorf("%w; and it could not go back to %s: %v", err, m.from, back)
	}
	if again := after(); again != nil {
		return fmt.Errorf("%w; it went back to %s, where that fails too: %v", err, m.from, again)
	}
	return fmt.Errorf("%w; it went back to %s", err, m.from)
}
