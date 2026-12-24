// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
	"github.com/SkYn3t-Lab/patchbreech/internal/version"
)

// The agent's own program.
//
// A portal that hands out its program (--programs) is where an agent came
// from, and it is where its next version comes from: when the portal's is
// newer than the one that runs, that is a pending update of the device like
// any other, to be installed by a job or a policy. The portal goes first, so
// an agent is never newer than its portal.
//
// The program is fetched, held to the portal's sum and made to say its
// version before it takes the place of the one that is there, which stays
// beside it. The agent finishes its job, hands the result over, and only
// then becomes the new program. That one has to reach the portal: when it
// has not within ten minutes, or was started again three times without
// having done so, it puts the old one back and becomes that. A version that
// was put back is not tried again for a day.

// selfKind is what this kind of update is called.
const selfKind = "patchbreech"

// selfVersionHeader names the version of the programs beside their sums.
const selfVersionHeader = "X-Patchbreech-Version"

const (
	selfProves = 10 * time.Minute // to reach the portal in
	selfStarts = 3                // without having reached it
	selfRests  = 24 * time.Hour   // before one that was put back is tried again
)

// selfUpdate is where an agent gets its own program, and how far the
// change to a new one is. The zero value belongs to a program that is not
// an agent, and has no such update.
type selfUpdate struct {
	client *http.Client
	portal string
	state  string // the agent's state file
	bin    string // the program's file, links followed
	// runs is the version of this process. It is kept here, where the
	// compiler does not write it into each comparison, because
	// tests/self.sh makes a newer program by writing over the text of it.
	runs string
	next bool // a new program is in place, and this process is the old one
}

var itself selfUpdate

// selfMark is what is written down between the change and its proof.
type selfMark struct {
	From   string    `json:"from"`
	To     string    `json:"to"`
	At     time.Time `json:"at"`
	Starts int       `json:"starts"`
	// Back says the old one was put back, and is why To is not offered.
	Back bool `json:"back,omitempty"`
}

func (s *selfUpdate) markFile() string { return s.state + ".self" }
func (s *selfUpdate) oldFile() string  { return s.bin + ".previous" }

func (s *selfUpdate) mark() (m selfMark) {
	if b, err := os.ReadFile(s.markFile()); err == nil {
		json.Unmarshal(b, &m)
	}
	return m
}

// setUp tells the program that it is an agent, of which portal.
func (s *selfUpdate) setUp(client *http.Client, portal, state string) {
	bin, err := os.Executable()
	if err == nil {
		bin, err = filepath.EvalSymlinks(bin)
	}
	if err != nil {
		return
	}
	*s = selfUpdate{client: client, portal: portal, state: state, bin: bin, runs: version.Version}
}

// begin is called when an agent starts. It reports whether the program is
// to be started again, because the old one was put back.
func (s *selfUpdate) begin(now time.Time) bool {
	m := s.mark()
	if m.To == "" || m.Back || m.To != s.runs {
		return false
	}
	if m.Starts++; m.Starts > selfStarts {
		return s.back(m, fmt.Sprintf("it was started %d times and did not reach the portal", selfStarts), now)
	}
	if m.Starts == 1 {
		m.At = now
	}
	hostos.WriteJSON(s.markFile(), m)
	return false
}

// reached is called when the portal has taken a report from this program:
// the new one is proved.
func (s *selfUpdate) reached() {
	if m := s.mark(); m.To == s.runs && !m.Back {
		os.Remove(s.oldFile())
		os.Remove(s.markFile())
		logs.Logf("info", "This agent has updated itself", "from", m.From, "to", m.To)
	}
}

// late reports whether the time a new program has to reach the portal in is
// over, and the old one is in its place again.
func (s *selfUpdate) late(now time.Time) bool {
	m := s.mark()
	if m.To != s.runs || m.Back || m.To == "" || now.Sub(m.At) < selfProves {
		return false
	}
	return s.back(m, fmt.Sprintf("it did not reach the portal within %s", selfProves), now)
}

func (s *selfUpdate) back(m selfMark, why string, now time.Time) bool {
	m.Back, m.At = true, now
	if _, err := os.Stat(s.oldFile()); err != nil {
		logs.Logf("error", "The new version of this agent should be undone, and the one before is no longer there", "why", why)
		os.Remove(s.markFile())
		return false
	}
	aside := s.bin + ".failed"
	os.Remove(aside)
	err := os.Rename(s.bin, aside)
	if err == nil {
		if err = os.Rename(s.oldFile(), s.bin); err != nil {
			err = errors.Join(err, os.Rename(aside, s.bin))
		}
	}
	if err != nil {
		logs.Logf("error", "The new version of this agent could not be undone: "+err.Error(), "why", why)
		return false
	}
	os.Remove(aside) // on Windows not while it runs; the next update does
	hostos.WriteJSON(s.markFile(), m)
	logs.Logf("error", "The new version of this agent was undone: "+why, "from", m.To, "to", m.From)
	return true
}

// selfProvider is the agent's own program as a kind of update.
type selfProvider struct{ x hostos.Executor }

func (selfProvider) Name() string { return selfKind }

func (selfProvider) Present(context.Context) bool { return itself.portal != "" }

// offered is the portal's sum for this machine's program, and its version.
// Both are empty from a portal that hands out none, or none for it.
func (s *selfUpdate) offered(ctx context.Context) (name, sum, newest string, err error) {
	name = "patchbreech-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	resp, err := s.get(ctx, "sha256sums")
	if err != nil {
		var no *portalNo
		if errors.As(err, &no) && no.status == http.StatusNotFound {
			return name, "", "", nil
		}
		return name, "", "", err
	}
	defer resp.Body.Close()
	text, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return name, "", "", err
	}
	for _, line := range strings.Split(string(text), "\n") {
		if w := strings.Fields(line); len(w) == 2 && w[1] == name {
			return name, w[0], resp.Header.Get(selfVersionHeader), nil
		}
	}
	return name, "", "", nil
}

func (s *selfUpdate) get(ctx context.Context, name string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", s.portal+"/download/"+name, nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, &portalNo{status: resp.StatusCode, msg: "/download/" + name}
	}
	return resp, nil
}

func fileSum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), err
}

func (p selfProvider) Scan(ctx context.Context) ([]model.Update, error) {
	_, sum, newest, err := itself.offered(ctx)
	if err != nil {
		return nil, fmt.Errorf("the portal did not say which version of this program it hands out: %w", err)
	}
	if sum == "" || !releaseNewer(newest, version.Version) {
		return nil, nil
	}
	// The file, not the process: a new one may be in place already.
	have, err := fileSum(itself.bin)
	if err != nil {
		return nil, err
	}
	if have == sum {
		return nil, nil
	}
	u := model.Update{Provider: selfKind, Name: "patchbreech", Current: version.Version, Target: newest}
	switch m := itself.mark(); {
	case m.Back && m.To == newest && time.Since(m.At) < selfRests:
		u.Blocked = selfPutBack
	case p.packaged(ctx):
		u.Blocked = selfPackaged
	}
	return []model.Update{u}, nil
}

// packaged reports whether a package holds the program's file.
func (p selfProvider) packaged(ctx context.Context) bool {
	if runtime.GOOS != "linux" {
		return false
	}
	for _, ask := range [][]string{{"dpkg-query", "-S"}, {"rpm", "-qf"}, {"apk", "info", "--who-owns"}, {"pacman", "-Qo"}} {
		if out, err := p.x.Run(ctx, ask[0], append(ask[1:], itself.bin)...); err == nil && strings.Contains(out, "patchbreech") {
			return true
		}
	}
	return false
}

// Apply puts the portal's program in the place of this one. The process
// that runs stays the old one until the agent's work is handed over.
func (p selfProvider) Apply(ctx context.Context, _ []model.Update) error {
	name, sum, newest, err := itself.offered(ctx)
	if err != nil {
		return err
	}
	if sum == "" || !releaseNewer(newest, version.Version) {
		return errors.New("the portal no longer hands out a newer version")
	}
	resp, err := itself.get(ctx, name)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	was, err := os.Stat(itself.bin)
	if err != nil {
		return err
	}
	// Beside the program, so that putting it in place is a change of name.
	// It keeps the ending that Windows starts a program by.
	work, err := os.MkdirTemp(filepath.Dir(itself.bin), ".patchbreech-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	file := filepath.Join(work, name)
	f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, io.LimitReader(resp.Body, 512<<20))
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	if have, err := fileSum(file); err != nil || have != sum {
		return errors.Join(errors.New("what was downloaded is not what the portal says it hands out; nothing was changed"), err)
	}
	if err := errors.Join(os.Chmod(file, was.Mode().Perm()), hostos.SameOwner(file, was)); err != nil {
		return err
	}
	said, err := p.x.Run(ctx, file, "version")
	if err != nil {
		return fmt.Errorf("the new version does not run on this machine; nothing was changed: %w", err)
	}
	if !strings.Contains(said, newest) {
		return fmt.Errorf("the program the portal hands out says it is %q and not %s; nothing was changed", text.FirstLine(strings.TrimSpace(said)), newest)
	}
	if err := hostos.WriteJSON(itself.markFile(), selfMark{From: version.Version, To: newest, At: time.Now()}); err != nil {
		return err
	}
	os.Remove(itself.bin + ".failed")
	os.Remove(itself.oldFile())
	if err := os.Rename(itself.bin, itself.oldFile()); err != nil {
		os.Remove(itself.markFile())
		return err
	}
	if err := os.Rename(file, itself.bin); err != nil {
		os.Remove(itself.markFile())
		return errors.Join(err, os.Rename(itself.oldFile(), itself.bin))
	}
	itself.next = true
	return nil
}

// portalNo is an answer from the portal that was not a yes.
type portalNo struct {
	status int
	msg    string
	// wait is how long the portal asked to be left alone, when it said.
	wait time.Duration
}

func (r *portalNo) Error() string { return fmt.Sprintf("the portal answered %d: %s", r.status, r.msg) }
