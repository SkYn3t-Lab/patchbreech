// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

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
	"github.com/SkYn3t-Lab/patchbreech/internal/signed"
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
// What the portal says of the file is not enough: the version and the sum
// come from a list its makers signed (package signed), held to the keys in
// the program that runs. Without one the version is listed and not
// installed.
//
// The program is fetched, held to the signed sum and made to say its
// version before it takes the place of the one that is there, which stays
// beside it. The agent finishes its job, hands the result over, and only
// then becomes the new program. That one has to reach the portal: when it
// has not within ten minutes, or was started again three times without
// having done so, it puts the old one back and becomes that. A version that
// was put back is not tried again for a day.

// SelfKind is what this kind of update is called.
const SelfKind = "patchbreech"

// SelfVersionHeader names the version of the programs beside their sums.
const SelfVersionHeader = "X-Patchbreech-Version"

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
	keys   []signed.Key // those a new version may be signed with
	state  string       // the agent's state file
	Bin    string       // the program's file, links followed
	// runs is the version of this process. It is kept here, where the
	// compiler does not write it into each comparison, because
	// tests/self.sh makes a newer program by writing over the text of it.
	runs string
	Next bool // a new program is in place, and this process is the old one
}

var Itself selfUpdate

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
func (s *selfUpdate) oldFile() string  { return s.Bin + ".previous" }

func (s *selfUpdate) mark() (m selfMark) {
	if b, err := os.ReadFile(s.markFile()); err == nil {
		json.Unmarshal(b, &m)
	}
	return m
}

// SetUp tells the program that it is an agent, of which portal, and which
// keys besides its makers' a new version may be signed with.
func (s *selfUpdate) SetUp(client *http.Client, portal, state string, more []signed.Key) {
	bin, err := os.Executable()
	if err == nil {
		bin, err = filepath.EvalSymlinks(bin)
	}
	if err != nil {
		return
	}
	*s = selfUpdate{client: client, portal: portal, keys: append(signed.Makers(), more...), state: state, Bin: bin, runs: version.Version}
}

// Begin is called when an agent starts. It reports whether the program is
// to be started again, because the old one was put back.
func (s *selfUpdate) Begin(now time.Time) bool {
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

// Reached is called when the portal has taken a report from this program:
// the new one is proved.
func (s *selfUpdate) Reached() {
	if m := s.mark(); m.To == s.runs && !m.Back {
		os.Remove(s.oldFile())
		os.Remove(s.markFile())
		logs.Logf("info", "This agent has updated itself", "from", m.From, "to", m.To)
	}
}

// Late reports whether the time a new program has to reach the portal in is
// over, and the old one is in its place again.
func (s *selfUpdate) Late(now time.Time) bool {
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
	aside := s.Bin + ".failed"
	os.Remove(aside)
	err := os.Rename(s.Bin, aside)
	if err == nil {
		if err = os.Rename(s.oldFile(), s.Bin); err != nil {
			err = errors.Join(err, os.Rename(aside, s.Bin))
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

func (selfProvider) Name() string { return SelfKind }

func (selfProvider) Present(context.Context) bool { return Itself.portal != "" }

const selfUnsigned = "the portal hands out a newer version of this agent without a list signed by its makers, so nothing shows that it is theirs. See docs/INSTALL.md, \"Signed updates\""

// offered is the signed sum for this machine's program, and its version.
// Both are empty from a portal that hands out none, or none for it. When
// why is not empty they are the portal's own word, which is good enough to
// say that there is something newer and not to install it.
func (s *selfUpdate) offered(ctx context.Context) (name, sum, newest, why string, err error) {
	name = "patchbreech-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	text, _, err := s.text(ctx, signed.File)
	if err == nil && text != nil {
		l, bad := signed.Check(text, s.keys)
		if bad == nil {
			return name, l.Sums[name], l.Version, "", nil
		}
		why = "the portal hands out a newer version of this agent that is not taken: " + bad.Error()
	} else if err == nil {
		why = selfUnsigned
	}
	if err != nil {
		return name, "", "", "", err
	}
	text, newest, err = s.text(ctx, "sha256sums")
	for _, line := range strings.Split(string(text), "\n") {
		if w := strings.Fields(line); len(w) == 2 && w[1] == name {
			return name, w[0], newest, why, nil
		}
	}
	return name, "", "", "", err
}

// text is one of the portal's small files, and the version said beside it.
// It is nil when the portal has none of that name.
func (s *selfUpdate) text(ctx context.Context, name string) (text []byte, newest string, err error) {
	resp, err := s.get(ctx, name)
	if err != nil {
		var no *PortalNo
		if errors.As(err, &no) && no.Status == http.StatusNotFound {
			return nil, "", nil
		}
		return nil, "", err
	}
	defer resp.Body.Close()
	text, err = io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return text, resp.Header.Get(SelfVersionHeader), err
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
		return nil, &PortalNo{Status: resp.StatusCode, Msg: "/download/" + name}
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
	_, sum, newest, why, err := Itself.offered(ctx)
	if err != nil {
		return nil, fmt.Errorf("the portal did not say which version of this program it hands out: %w", err)
	}
	if sum == "" || !releaseNewer(newest, version.Version) {
		return nil, nil
	}
	// The file, not the process: a new one may be in place already.
	have, err := fileSum(Itself.Bin)
	if err != nil {
		return nil, err
	}
	if have == sum {
		return nil, nil
	}
	u := model.Update{Provider: SelfKind, Name: "patchbreech", Current: version.Version, Target: newest}
	switch m := Itself.mark(); {
	case m.Back && m.To == newest && time.Since(m.At) < selfRests:
		u.Blocked = selfPutBack
	case p.packaged(ctx):
		u.Blocked = selfPackaged
	case why != "":
		u.Blocked = why
	}
	return []model.Update{u}, nil
}

// packaged reports whether a package holds the program's file.
func (p selfProvider) packaged(ctx context.Context) bool {
	if runtime.GOOS != "linux" {
		return false
	}
	for _, ask := range [][]string{{"dpkg-query", "-S"}, {"rpm", "-qf"}, {"apk", "info", "--who-owns"}, {"pacman", "-Qo"}} {
		if out, err := p.x.Run(ctx, ask[0], append(ask[1:], Itself.Bin)...); err == nil && strings.Contains(out, "patchbreech") {
			return true
		}
	}
	return false
}

// Apply puts the portal's program in the place of this one. The process
// that runs stays the old one until the agent's work is handed over.
func (p selfProvider) Apply(ctx context.Context, _ []model.Update) error {
	name, sum, newest, why, err := Itself.offered(ctx)
	if err != nil {
		return err
	}
	if sum == "" || !releaseNewer(newest, version.Version) {
		return errors.New("the portal no longer hands out a newer version")
	}
	if why != "" {
		return errors.New(why)
	}
	resp, err := Itself.get(ctx, name)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	was, err := os.Stat(Itself.Bin)
	if err != nil {
		return err
	}
	// Beside the program, so that putting it in place is a change of name.
	// It keeps the ending that Windows starts a program by.
	work, err := os.MkdirTemp(filepath.Dir(Itself.Bin), ".patchbreech-")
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
		return errors.Join(errors.New("what was downloaded is not the file its makers signed; nothing was changed"), err)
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
	if err := hostos.WriteJSON(Itself.markFile(), selfMark{From: version.Version, To: newest, At: time.Now()}); err != nil {
		return err
	}
	os.Remove(Itself.Bin + ".failed")
	os.Remove(Itself.oldFile())
	if err := os.Rename(Itself.Bin, Itself.oldFile()); err != nil {
		os.Remove(Itself.markFile())
		return err
	}
	if err := os.Rename(file, Itself.Bin); err != nil {
		os.Remove(Itself.markFile())
		return errors.Join(err, os.Rename(Itself.oldFile(), Itself.Bin))
	}
	Itself.Next = true
	return nil
}

// PortalNo is an answer from the portal that was not a yes.
type PortalNo struct {
	Status int
	Msg    string
	// wait is how long the portal asked to be left alone, when it said.
	Wait time.Duration
}

func (r *PortalNo) Error() string { return fmt.Sprintf("the portal answered %d: %s", r.Status, r.Msg) }
