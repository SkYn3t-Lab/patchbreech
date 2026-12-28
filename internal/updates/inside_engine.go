// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// Running a command inside a running container, through the engine's own
// API and nothing else: create an exec instance, start it and read its
// output, then ask how it ended. Written from Docker's Engine API reference,
// version 1.52 (https://docs.docker.com/reference/api/engine/version/v1.52/):
// ContainerExec, ExecStart, ExecInspect, and the stream format described
// under ContainerAttach.
//
// Three things the reference leaves to the caller are handled here. The
// output of a command without a terminal arrives as frames that keep
// standard output and standard error apart, and with a terminal as one raw
// stream. The engine does not stop a command when its caller goes away, so
// one that outlives its time limit is ended from inside the container. And
// a command the container cannot start (no such program) still ends with a
// 200 and an exit status: the engine puts its own words where the command's
// output would be, and the exec instance has no process id. Engine 29 was
// seen to send those words as a frame of standard output; words that arrive
// as plain text where a frame was expected are read the same way.

const (
	// execMark names the variable every command started here carries, with a
	// value of its own. A command's children inherit it, which is how one
	// that has to be ended is found again, children and all.
	execMark = "PATCHBREECH_EXEC"

	execOutMax = 16 << 20 // the most standard output one command may print
	execErrMax = 64 << 10 // what is kept of its standard error
)

// execKill ends every process in the container that carries one command's
// mark. It looks again until it finds none, because a process can start a
// child between being seen and being ended.
const execKill = `n=0
while [ "$n" -lt 5 ]; do
  f=0
  for e in /proc/[0-9]*/environ; do
    tr '\000' '\n' 2>/dev/null < "$e" | grep -qx "` + execMark + `=$1" || continue
    p=${e#/proc/}
    kill -9 "${p%/environ}" 2>/dev/null
    f=1
  done
  [ "$f" = 0 ] && break
  n=$((n+1))
done
true
`

// ExecResult is what one command inside a container printed and how it ended.
type ExecResult struct {
	Stdout, Stderr string
	Exit           int
}

// ExecOptions says how a command is to be run inside a container.
type ExecOptions struct {
	Limit time.Duration // the longest it may run
	TTY   bool          // give it a terminal, which joins its two outputs
	User  string        // empty for the container's own user
	Env   []string      // more of its environment
}

// errExecTimeout is a command that ran out of time and was stopped. Left
// says that it could not be confirmed stopped.
type errExecTimeout struct {
	Limit time.Duration
	Left  bool
}

func (e *errExecTimeout) Error() string {
	msg := fmt.Sprintf("the command did not finish within %s and was stopped", e.Limit)
	if e.Left {
		msg += "; it could not be confirmed that nothing of it is still running in the container"
	}
	return msg
}

// errEngineSaid is plain text the engine put in the stream instead of the
// command's output: its way of saying the command could not be started.
type errEngineSaid struct{ Text string }

func (e *errEngineSaid) Error() string { return "the engine could not run the command: " + e.Text }

var errExecTooMuch = errors.New("the command printed more than this program reads")

// noSuchCommand reports whether err says the container has no such program
// to run, as opposed to anything else going wrong.
func noSuchCommand(err error) bool {
	var said *errEngineSaid
	var api *apiError
	text := ""
	switch {
	case errors.As(err, &said):
		text = said.Text
	case errors.As(err, &api):
		text = api.Message
	default:
		return false
	}
	return strings.Contains(text, "executable file not found") || strings.Contains(text, "no such file or directory")
}

type execState struct {
	Running  bool
	ExitCode int
	Pid      int
}

func (d *Docker) execCreate(ctx context.Context, container string, o ExecOptions, env, cmd []string) (string, error) {
	body := map[string]any{
		"AttachStdin": false, "AttachStdout": true, "AttachStderr": true,
		"Tty": o.TTY, "Cmd": cmd, "Env": env,
	}
	if o.User != "" {
		body["User"] = o.User
	}
	var out struct {
		ID string `json:"Id"`
	}
	if err := d.call(ctx, "POST", "/containers/"+url.PathEscape(container)+"/exec", nil, body, &out); err != nil {
		return "", err
	}
	if out.ID == "" {
		return "", errors.New("the engine gave the command no id")
	}
	return out.ID, nil
}

// execOutput starts an exec instance and reads what it prints to the end.
func (d *Docker) execOutput(ctx context.Context, id string, tty bool, stdout, stderr io.Writer) error {
	resp, err := d.do(ctx, "POST", "/exec/"+id+"/start", nil, map[string]any{"Detach": false, "Tty": tty}, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return readExecStream(resp.Body, tty, stdout, stderr)
}

// execWait asks how an exec instance ended, giving it up to grace to end.
func (d *Docker) execWait(ctx context.Context, id string, grace time.Duration) (execState, error) {
	until := time.Now().Add(grace)
	for {
		var st execState
		if err := d.call(ctx, "GET", "/exec/"+id+"/json", nil, nil, &st); err != nil {
			return st, err
		}
		if !st.Running || !time.Now().Before(until) {
			return st, nil
		}
		select {
		case <-ctx.Done():
			return st, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// Exec runs one command inside a running container and waits for it. When
// it returns, nothing the command started is left running in the container,
// or the error says that this could not be confirmed.
func (d *Docker) Exec(ctx context.Context, container string, o ExecOptions, cmd ...string) (ExecResult, error) {
	var res ExecResult
	if o.Limit <= 0 {
		o.Limit = time.Minute
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return res, err
	}
	token := hex.EncodeToString(raw)
	run, cancel := context.WithTimeout(ctx, o.Limit)
	defer cancel()
	id, err := d.execCreate(run, container, o, append([]string{"LC_ALL=C", "LANG=C", execMark + "=" + token}, o.Env...), cmd)
	if err != nil {
		return res, err
	}
	stdout, stderr := &capped{max: execOutMax, strict: true}, &capped{max: execErrMax}
	streamErr := d.execOutput(run, id, o.TTY, stdout, stderr)
	timedOut := run.Err() != nil
	cancel()
	res.Stdout, res.Stderr = stdout.String(), stderr.String()

	// Whatever happened, find out how the command ended, and end it if it has
	// not. This must still happen when the caller has given up, so it runs on
	// time of its own.
	tidy, done := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer done()
	grace := 2 * time.Second
	if timedOut || streamErr != nil {
		grace = 0
	}
	st, waitErr := d.execWait(tidy, id, grace)
	if waitErr == nil && st.Running {
		kill, err := d.execCreate(tidy, container, ExecOptions{User: o.User}, []string{"LC_ALL=C"}, []string{"sh", "-c", execKill, "sh", token})
		if err == nil {
			d.execOutput(tidy, kill, false, io.Discard, io.Discard)
		}
		st, waitErr = d.execWait(tidy, id, 3*time.Second)
	}
	left := waitErr == nil && st.Running

	switch {
	case ctx.Err() != nil:
		return res, ctx.Err()
	case timedOut:
		return res, &errExecTimeout{o.Limit, left}
	case streamErr != nil:
		return res, streamErr
	case waitErr != nil:
		return res, waitErr
	case left:
		return res, errors.New("the command closed its output and kept running, and could not be stopped")
	}
	if st.Pid == 0 && st.ExitCode != 0 {
		// The command never became a process: the engine could not start
		// it, and what arrived as its output is the engine saying why.
		return res, &errEngineSaid{strings.TrimSpace(res.Stdout + res.Stderr)}
	}
	res.Exit = st.ExitCode
	return res, nil
}

// readExecStream reads what an exec instance prints. With a terminal the
// stream is the terminal's raw output. Without one it is a series of
// frames: eight bytes of header, of which the first says which output the
// frame belongs to (0 and 1 standard output, 2 standard error) and the last
// four its length, most significant byte first, then that many bytes.
func readExecStream(r io.Reader, tty bool, stdout, stderr io.Writer) error {
	if tty {
		_, err := io.Copy(stdout, r)
		return err
	}
	var h [8]byte
	for {
		n, err := io.ReadFull(r, h[:])
		if err == io.EOF {
			return nil
		}
		if n > 0 && (h[0] > 2 || n > 1 && h[1] != 0 || n > 2 && h[2] != 0 || n > 3 && h[3] != 0) {
			// Not a frame: the engine's own words, in place of any output.
			rest, _ := io.ReadAll(io.LimitReader(r, 4<<10))
			return &errEngineSaid{strings.TrimSpace(string(h[:n]) + string(rest))}
		}
		if err != nil {
			return fmt.Errorf("the engine's stream ended inside a frame header: %w", err)
		}
		w := stdout
		if h[0] == 2 {
			w = stderr
		}
		if _, err := io.CopyN(w, r, int64(binary.BigEndian.Uint32(h[4:]))); err != nil {
			if errors.Is(err, errExecTooMuch) {
				return err
			}
			return fmt.Errorf("the engine's stream ended inside a frame: %w", err)
		}
	}
}

// capped keeps what is written to it up to max bytes. Past that a strict
// one refuses the write, and any other drops it silently. The buffer is a
// field and not embedded, so that nothing copies into it past Write.
type capped struct {
	buf    bytes.Buffer
	max    int
	strict bool
}

func (c *capped) String() string { return c.buf.String() }

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - c.buf.Len(); len(p) > room {
		if c.strict {
			return 0, errExecTooMuch
		}
		c.buf.Write(p[:room])
		return len(p), nil
	}
	return c.buf.Write(p)
}

// errExit is a command that ran and ended with a status other than zero.
type errExit struct {
	Name   string
	Status int
	Said   string
}

func (e *errExit) Error() string {
	if e.Said != "" {
		return fmt.Sprintf("%s ended with status %d: %s", e.Name, e.Status, e.Said)
	}
	return fmt.Sprintf("%s ended with status %d", e.Name, e.Status)
}

// containerExec runs commands inside one running container. It is an
// Executor, so whatever reads a machine through one reads a container the
// same way.
type containerExec struct {
	d         *Docker
	container string
	o         ExecOptions
	// as is what the place is remembered by when the container is only made
	// for one look: the image it is made of.
	as string
}

// Place names the container.
func (x containerExec) Place() string {
	if x.as != "" {
		return x.as
	}
	return "container " + x.container
}

func (x containerExec) Run(ctx context.Context, name string, args ...string) (string, error) {
	start := time.Now()
	res, err := x.d.Exec(ctx, x.container, x.o, append([]string{name}, args...)...)
	if err == nil && res.Exit != 0 {
		err = &errExit{name, res.Exit, text.FirstLine(strings.TrimSpace(res.Stderr))}
	}
	hostos.LogCommand("container "+x.container, name, args, start, err, res.Stderr)
	return res.Stdout, err
}

// insideSummary is one running container as the engine lists it.
type insideSummary struct {
	ID      string `json:"Id"`
	Names   []string
	Image   string
	ImageID string
	Labels  map[string]string
}

// runningContainers lists the containers that are running now, but for
// those this program made to ask an image.
func (d *Docker) runningContainers(ctx context.Context) ([]insideSummary, error) {
	var out []insideSummary
	err := d.call(ctx, "GET", "/containers/json", nil, nil, &out)
	return slices.DeleteFunc(out, func(c insideSummary) bool { return c.Labels[imageLookLabel] != "" }), err
}

// removeWhole deletes a container that is running, with the anonymous
// volumes it was given.
func (d *Docker) removeWhole(ctx context.Context, id string) error {
	return d.call(ctx, "DELETE", "/containers/"+id, url.Values{"force": {"1"}, "v": {"1"}}, nil, nil)
}
