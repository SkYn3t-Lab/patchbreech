// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// frame is one frame of the engine's stream for a command without a terminal.
func frame(kind byte, payload string) []byte {
	h := []byte{kind, 0, 0, 0, 0, 0, 0, 0}
	binary.BigEndian.PutUint32(h[4:], uint32(len(payload)))
	return append(h, payload...)
}

func TestReadExecStream(t *testing.T) {
	// Without a terminal: frames, the two outputs kept apart, a frame that
	// arrives in pieces, and kind 0 counted as standard output.
	var stream []byte
	stream = append(stream, frame(1, "one\n")...)
	stream = append(stream, frame(2, "warning\n")...)
	stream = append(stream, frame(0, "two\n")...)
	stream = append(stream, frame(1, "")...)
	stream = append(stream, frame(1, strings.Repeat("x", 70000))...)
	var out, errOut bytes.Buffer
	if err := readExecStream(iotestOneByte{bytes.NewReader(stream)}, false, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "one\ntwo\n"+strings.Repeat("x", 70000) {
		t.Errorf("standard output is %d bytes starting %q", len(got), text.Clip(got, 20))
	}
	if errOut.String() != "warning\n" {
		t.Errorf("standard error is %q", errOut.String())
	}

	// With a terminal: one raw stream, whatever its bytes look like.
	raw := "\x01\x00\x00\x00\x00\x00\x00\x05pkg\tapt\tcurl\t8.5\r\n"
	out.Reset()
	errOut.Reset()
	if err := readExecStream(strings.NewReader(raw), true, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if out.String() != raw || errOut.Len() != 0 {
		t.Errorf("with a terminal the output is %q and the error output %q", out.String(), errOut.String())
	}

	// The engine's own words where frames were expected.
	said := "OCI runtime exec failed: exec failed: unable to start container process: exec: \"sh\": executable file not found in $PATH: unknown\r\n"
	err := readExecStream(strings.NewReader(said), false, &out, &errOut)
	var engine *errEngineSaid
	if !errors.As(err, &engine) || engine.Text != strings.TrimSpace(said) || !noSuchCommand(err) {
		t.Errorf("the engine's words came out as %v", err)
	}
	if err := readExecStream(strings.NewReader("no"), false, &out, &errOut); !errors.As(err, &engine) || engine.Text != "no" {
		t.Errorf("three bytes of the engine's words came out as %v", err)
	}

	// A stream that stops in the middle is an error, never a short answer.
	whole := frame(1, "0123456789")
	for _, cut := range []int{3, 8, 12} {
		if err := readExecStream(bytes.NewReader(whole[:cut]), false, io.Discard, io.Discard); err == nil {
			t.Errorf("a stream cut after %d bytes read as complete", cut)
		}
	}

	// More output than is read is refused; more error output is dropped.
	small, quiet := &capped{max: 5, strict: true}, &capped{max: 5}
	if err := readExecStream(bytes.NewReader(frame(1, "0123456789")), false, small, quiet); !errors.Is(err, errExecTooMuch) {
		t.Errorf("too much output gave %v", err)
	}
	if err := readExecStream(bytes.NewReader(frame(2, "0123456789")), false, small, quiet); err != nil || quiet.String() != "01234" {
		t.Errorf("too much error output gave %v and kept %q", err, quiet.String())
	}
}

// iotestOneByte hands out one byte at a time, as a slow connection might.
type iotestOneByte struct{ r io.Reader }

func (o iotestOneByte) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	return o.r.Read(p[:1])
}

// pretendEngine answers the engine's API for containers that each behave
// in one way when a command is run in them:
//
//	"says:<text>"  a shell that prints the text, some of it with a warning
//	"no-shell"     the engine cannot start the command
//	"hangs"        prints a line and never ends, until it is killed
//	"stuck"        the same, and cannot be killed either
//	"vanishes"     the container goes away in the middle of a frame
//	"stops"        the container stops under the command, the way a real
//	               engine was seen to show it: the stream ends cleanly and
//	               the command has status 137
//	"exits:<n>"    prints half a list and ends with status n
type pretendEngine struct {
	mu         sync.Mutex
	containers []insideSummary
	behave     map[string]string
	gone       map[string]bool
	stopped    map[string]bool
	execs      map[string]*pretendExec
	reads      map[string]int // commands run in each container, kills aside
	kills      []string       // the mark each kill was asked to look for
	n          int
}

type pretendExec struct {
	container string
	cmd, env  []string
	user      string
	tty, kill bool
	running   bool
	exit      int
	stop      chan struct{}
}

func (e *pretendEngine) add(name, image, imageID, behave string) {
	id := "id-" + name
	e.containers = append(e.containers, insideSummary{ID: id, Names: []string{"/" + name}, Image: image, ImageID: imageID})
	e.behave[id] = behave
}

func newPretendEngine(t *testing.T) (*pretendEngine, *Docker) {
	e := &pretendEngine{behave: map[string]string{}, gone: map[string]bool{}, stopped: map[string]bool{}, execs: map[string]*pretendExec{}, reads: map[string]int{}}
	srv := httptest.NewServer(e)
	t.Cleanup(func() {
		e.mu.Lock()
		for _, x := range e.execs {
			if x.running {
				x.running = false
				close(x.stop)
			}
		}
		e.mu.Unlock()
		srv.Close()
	})
	addr := srv.Listener.Addr().String()
	d := &Docker{Ver: "1.52", drivers: map[string]string{}, hc: &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
		},
	}}}
	return e, d
}

func (e *pretendEngine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/v1.52")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	missing := func(what string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(404)
		fmt.Fprintf(w, `{"message":"No such %s"}`, what)
	}
	e.mu.Lock()
	switch {
	case r.Method == "GET" && path == "/containers/json":
		var list []insideSummary
		for _, c := range e.containers {
			if !e.gone[c.ID] {
				list = append(list, c)
			}
		}
		e.mu.Unlock()
		json.NewEncoder(w).Encode(list)

	case r.Method == "GET" && len(parts) == 3 && parts[0] == "containers" && parts[2] == "json":
		gone, stopped := e.gone[parts[1]], e.stopped[parts[1]]
		e.mu.Unlock()
		if gone {
			missing("container: " + parts[1])
			return
		}
		fmt.Fprintf(w, `{"Id":%q,"State":{"Running":%v}}`, parts[1], !stopped)

	case r.Method == "POST" && len(parts) == 3 && parts[0] == "containers" && parts[2] == "exec":
		if _, known := e.behave[parts[1]]; !known || e.gone[parts[1]] {
			e.mu.Unlock()
			missing("container: " + parts[1])
			return
		}
		var body struct {
			Cmd, Env                        []string
			User                            string
			Tty, AttachStdout, AttachStderr bool
		}
		json.NewDecoder(r.Body).Decode(&body)
		e.n++
		id := fmt.Sprintf("exec-%d", e.n)
		x := &pretendExec{container: parts[1], cmd: body.Cmd, env: body.Env, user: body.User, tty: body.Tty, stop: make(chan struct{})}
		x.kill = len(body.Cmd) == 5 && body.Cmd[2] == execKill
		if !x.kill {
			e.reads[parts[1]]++
		}
		e.execs[id] = x
		e.mu.Unlock()
		w.WriteHeader(201)
		fmt.Fprintf(w, `{"Id":%q}`, id)

	case r.Method == "GET" && len(parts) == 3 && parts[0] == "exec" && parts[2] == "json":
		x := e.execs[parts[1]]
		if x == nil || e.gone[x.container] {
			e.mu.Unlock()
			missing("exec instance: " + parts[1])
			return
		}
		running, exit, pid := x.running, x.exit, 4242
		if e.behave[x.container] == "no-shell" {
			pid = 0 // it never became a process
		}
		e.mu.Unlock()
		fmt.Fprintf(w, `{"Running":%v,"ExitCode":%d,"Pid":%d}`, running, exit, pid)

	case r.Method == "POST" && len(parts) == 3 && parts[0] == "exec" && parts[2] == "start":
		x := e.execs[parts[1]]
		if x == nil {
			e.mu.Unlock()
			missing("exec instance: " + parts[1])
			return
		}
		e.start(w, r, x)

	default:
		e.mu.Unlock()
		http.Error(w, "the pretend engine does not know "+r.Method+" "+path, 500)
	}
}

// start plays one command. It is entered with the lock held and lets go of it.
func (e *pretendEngine) start(w http.ResponseWriter, r *http.Request, x *pretendExec) {
	behave := e.behave[x.container]
	if x.kill {
		// End every command that carries the mark the kill looks for.
		mark := execMark + "=" + x.cmd[4]
		e.kills = append(e.kills, x.cmd[4])
		for _, other := range e.execs {
			if other.running && e.behave[other.container] != "stuck" && contains(other.env, mark) {
				other.running, other.exit = false, 137
				close(other.stop)
			}
		}
		e.mu.Unlock()
		return
	}
	w.Header().Set("Content-Type", "application/vnd.docker.multiplexed-stream")
	text, isText := strings.CutPrefix(behave, "says:")
	status, exits := strings.CutPrefix(behave, "exits:")
	switch {
	case isText && x.tty:
		e.mu.Unlock()
		w.Header().Set("Content-Type", "application/vnd.docker.raw-stream")
		io.WriteString(w, strings.ReplaceAll(text, "\n", "\r\n"))
	case isText:
		e.mu.Unlock()
		half := len(text) / 2
		w.Write(frame(1, text[:half]))
		w.Write(frame(2, "sh: something: not found\n"))
		w.(http.Flusher).Flush()
		w.Write(frame(1, text[half:]))
	case exits:
		fmt.Sscan(status, &x.exit)
		e.mu.Unlock()
		w.Write(frame(1, "pkg\tapt\tbase-files\t12\n"))
		w.Write(frame(2, "Killed\n"))
	case behave == "stops":
		x.exit = 137
		e.stopped[x.container] = true
		e.mu.Unlock()
		w.Write(frame(1, "pkg\tapt\tbase-files\t12\n"))
	case behave == "no-shell":
		x.exit = 127
		e.mu.Unlock()
		w.Header().Set("Content-Type", "application/vnd.docker.raw-stream")
		w.Write(frame(1, "OCI runtime exec failed: exec failed: unable to start container process: exec: \"sh\": executable file not found in $PATH\r\n"))
	case behave == "hangs" || behave == "stuck":
		x.running = true
		e.mu.Unlock()
		w.Write(frame(1, "system\tSlow Linux\n"))
		w.(http.Flusher).Flush()
		// The caller going away ends the stream and not the command.
		select {
		case <-r.Context().Done():
		case <-x.stop:
		}
	case behave == "vanishes":
		e.gone[x.container] = true
		e.mu.Unlock()
		conn, buf, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		buf.WriteString("HTTP/1.1 200 OK\r\nContent-Type: application/vnd.docker.multiplexed-stream\r\n\r\n")
		buf.Write(frame(1, strings.Repeat("pkg\tapt\tlost\t1\n", 10))[:40])
		buf.Flush()
		conn.Close()
	default:
		e.mu.Unlock()
	}
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func (e *pretendEngine) stillRunning() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := 0
	for _, x := range e.execs {
		if x.running {
			n++
		}
	}
	return n
}

func TestExec(t *testing.T) {
	e, d := newPretendEngine(t)
	e.add("plain", "debian:12", "sha256:aa", "says:first\nsecond\n")
	e.add("ends", "debian:12", "sha256:aa", "exits:3")
	e.add("bare", "scratch", "sha256:bb", "no-shell")
	ctx := context.Background()

	// Without a terminal the two outputs come apart.
	res, err := d.Exec(ctx, "id-plain", ExecOptions{Limit: 5 * time.Second}, "sh", "-c", "anything")
	if err != nil || res.Stdout != "first\nsecond\n" || res.Stderr != "sh: something: not found\n" || res.Exit != 0 {
		t.Errorf("without a terminal: %+v, %v", res, err)
	}
	// With one they arrive as the terminal shows them.
	res, err = d.Exec(ctx, "id-plain", ExecOptions{Limit: 5 * time.Second, TTY: true}, "sh", "-c", "anything")
	if err != nil || res.Stdout != "first\r\nsecond\r\n" || res.Stderr != "" || res.Exit != 0 {
		t.Errorf("with a terminal: %+v, %v", res, err)
	}
	// The exit status is the command's, and the command carries a mark.
	res, err = d.Exec(ctx, "id-ends", ExecOptions{Limit: 5 * time.Second}, "sh")
	if err != nil || res.Exit != 3 || res.Stderr != "Killed\n" {
		t.Errorf("a command ending with status 3: %+v, %v", res, err)
	}
	e.mu.Lock()
	marked := 0
	for _, x := range e.execs {
		for _, v := range x.env {
			if strings.HasPrefix(v, execMark+"=") && len(v) == len(execMark)+33 {
				marked++
			}
		}
	}
	e.mu.Unlock()
	if marked != 3 {
		t.Errorf("%d of 3 commands carried a mark", marked)
	}
	// A program that is not there.
	if _, err = d.Exec(ctx, "id-bare", ExecOptions{Limit: 5 * time.Second}, "sh"); !noSuchCommand(err) {
		t.Errorf("no shell gave %v", err)
	}
	// A container that is not there.
	var api *apiError
	if _, err = d.Exec(ctx, "id-nobody", ExecOptions{Limit: 5 * time.Second}, "sh"); err == nil {
		t.Error("a container the engine does not know gave no error")
	}
	e.mu.Lock()
	e.gone["id-plain"] = true
	e.mu.Unlock()
	if _, err = d.Exec(ctx, "id-plain", ExecOptions{Limit: 5 * time.Second}, "sh"); !errors.As(err, &api) || api.Status != 404 {
		t.Errorf("a removed container gave %v", err)
	}
}

func TestExecTimeLimit(t *testing.T) {
	e, d := newPretendEngine(t)
	e.add("slow", "debian:12", "sha256:aa", "hangs")
	e.add("stuck", "debian:12", "sha256:aa", "stuck")

	start := time.Now()
	res, err := d.Exec(context.Background(), "id-slow", ExecOptions{Limit: 200 * time.Millisecond}, "sh", "-c", "sleep 1000")
	var late *errExecTimeout
	if !errors.As(err, &late) || late.Left {
		t.Fatalf("a command that never ends gave %v", err)
	}
	if took := time.Since(start); took < 200*time.Millisecond || took > 3*time.Second {
		t.Errorf("the time limit of 200ms took %s", took)
	}
	if res.Stdout != "system\tSlow Linux\n" {
		t.Errorf("what it printed before the limit is %q", res.Stdout)
	}
	if n := e.stillRunning(); n != 0 {
		t.Errorf("%d command(s) left running after the time limit", n)
	}
	e.mu.Lock()
	kills := len(e.kills)
	e.mu.Unlock()
	if kills != 1 {
		t.Errorf("%d kills were sent, want 1", kills)
	}

	// One that cannot be stopped is said to be left.
	_, err = d.Exec(context.Background(), "id-stuck", ExecOptions{Limit: 100 * time.Millisecond}, "sh")
	if !errors.As(err, &late) || !late.Left || !strings.Contains(err.Error(), "could not be confirmed") {
		t.Errorf("a command that cannot be stopped gave %v", err)
	}

	// The caller giving up stops the command too.
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)
	_, err = d.Exec(ctx, "id-slow", ExecOptions{Limit: time.Minute}, "sh")
	if !errors.Is(err, context.Canceled) {
		t.Errorf("a caller giving up gave %v", err)
	}
	if n := e.stillRunning(); n != 1 { // the stuck one alone
		t.Errorf("%d command(s) running after the caller gave up, want the stuck one alone", n)
	}
}

const (
	debianSays = "system\tDebian GNU/Linux 12 (bookworm)\nsystemid\tdebian\nversion\t12\nkernel\tLinux 6.8.0\n" +
		"pkg\tapt\tbase-files\t12.4+deb12u11\npkg\tapt\tlibc6\t2.36-9+deb12u10\npkg\tapt\tzlib1g\t1:1.2.13.dfsg-1\n"
	alpineSays = "system\tAlpine Linux v3.20\nsystemid\talpine\nversion\t3.20.0\n" +
		"pkg\tapk\tbusybox\t1.36.1-r28\npkg\tapk\tmusl\t1.2.5-r0\n"
	busySays = "kernel\tLinux 6.8.0\n"
)

// insideTest sets the limits for one test and puts them back.
func insideTest(t *testing.T) *time.Time {
	now := time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC)
	a, b, c, l, n, o := InsideMaxContainers, InsideMaxEach, InsideMaxPackages, insideLimit, insideNow, osvAddress
	insideLimit, osvAddress = time.Second, "" // no test asks the real database
	insideNow = func() time.Time { return now }
	t.Cleanup(func() {
		InsideMaxContainers, InsideMaxEach, InsideMaxPackages, insideLimit, insideNow, osvAddress = a, b, c, l, n, o
	})
	return &now
}

func TestReadInside(t *testing.T) {
	now := insideTest(t)
	e, d := newPretendEngine(t)
	e.add("web", "debian:12-slim", "sha256:deb", "says:"+debianSays)
	e.add("cache", "alpine:3.20", "sha256:alp", "says:"+alpineSays)
	e.add("pause", "registry.example/pause:3.10", "sha256:pau", "no-shell")
	e.add("tool", "busybox:1.36", "sha256:bus", "says:"+busySays)
	e.add("slow", "debian:12-slim", "sha256:deb", "hangs")
	e.add("leaving", "debian:12-slim", "sha256:deb", "vanishes")
	e.add("oom", "debian:12-slim", "sha256:deb", "exits:137")
	e.add("stopping", "debian:12-slim", "sha256:deb", "stops")
	cache := &insideCache{}

	in := readInside(context.Background(), d, cache)
	if in.Note != "" || len(in.Containers) != 8 {
		t.Fatalf("the reading has %d containers and the note %q", len(in.Containers), in.Note)
	}
	by := map[string]model.InsideContainer{}
	for _, c := range in.Containers {
		by[c.Name] = c
	}
	web := by["web"]
	if web.State != model.InsideRead || web.System != "Debian GNU/Linux 12 (bookworm)" || web.SystemID != "debian" || web.Version != "12" ||
		web.Image != "debian:12-slim" || web.ImageID != "sha256:deb" || web.ID != "id-web" || web.Note != "" || !web.ReadAt.Equal(*now) {
		t.Errorf("the Debian container is %+v", web)
	}
	if len(web.Packages) != 3 || web.Packages[1] != (model.Package{Kind: "apt", Name: "libc6", Version: "2.36-9+deb12u10"}) {
		t.Errorf("the Debian container's packages are %+v", web.Packages)
	}
	if c := by["cache"]; c.State != model.InsideRead || c.SystemID != "alpine" || len(c.Packages) != 2 || c.Packages[0] != (model.Package{Kind: "apk", Name: "busybox", Version: "1.36.1-r28"}) {
		t.Errorf("the Alpine container is %+v", c)
	}
	if c := by["pause"]; c.State != model.InsideNoShell || !strings.Contains(c.Note, "no shell") || !strings.Contains(c.Note, "not the same as nothing being installed") || len(c.Packages) != 0 {
		t.Errorf("the container with no shell is %+v", c)
	}
	if c := by["tool"]; c.State != model.InsideNoPackages || !strings.Contains(c.Note, "no package manager") {
		t.Errorf("the container with a shell and no package manager is %+v", c)
	}
	if c := by["slow"]; c.State != model.InsideNotRead || !strings.Contains(c.Note, "longer than 1s") || len(c.Packages) != 0 || c.System != "" {
		t.Errorf("the container that never answers is %+v", c)
	}
	if c := by["leaving"]; c.State != model.InsideNotRead || !strings.Contains(c.Note, "removed while it was being read") || len(c.Packages) != 0 {
		t.Errorf("the container that went away is %+v", c)
	}
	if c := by["stopping"]; c.State != model.InsideNotRead || !strings.Contains(c.Note, "stopped while it was being read") || len(c.Packages) != 0 {
		t.Errorf("the container that stopped is %+v", c)
	}
	if c := by["oom"]; c.State != model.InsideNotRead || !strings.Contains(c.Note, "status 137") || !strings.Contains(c.Note, "incomplete") || len(c.Packages) != 0 {
		t.Errorf("the container whose reading was killed is %+v", c)
	}
	if n := e.stillRunning(); n != 0 {
		t.Errorf("%d command(s) left running in containers", n)
	}
	// Everything run in a container, the kill included, ran as nobody, and
	// what was run is the inventory's own script.
	e.mu.Lock()
	for id, x := range e.execs {
		if x.user != insideUser {
			t.Errorf("%s in %s ran as %q", id, x.container, x.user)
		}
		if !x.kill && (len(x.cmd) != 3 || x.cmd[0] != "sh" || x.cmd[1] != "-c" || !strings.HasSuffix(x.cmd[2], inventoryScript)) {
			t.Errorf("%s in %s ran %q", id, x.container, text.Clip(strings.Join(x.cmd, " "), 60))
		}
	}
	e.mu.Unlock()

	// A second scan soon after runs nothing in a container it has read, and
	// tries again the ones it could not read. The one that went away is no
	// longer listed.
	reads := func() map[string]int {
		e.mu.Lock()
		defer e.mu.Unlock()
		out := map[string]int{}
		for k, v := range e.reads {
			out[k] = v
		}
		return out
	}
	before := reads()
	*now = now.Add(time.Hour)
	in = readInside(context.Background(), d, cache)
	after := reads()
	for _, id := range []string{"id-web", "id-cache", "id-pause", "id-tool"} {
		if after[id] != before[id] {
			t.Errorf("%s was read again within the hour (%d then %d)", id, before[id], after[id])
		}
	}
	for _, id := range []string{"id-slow", "id-oom"} {
		if after[id] != before[id]+1 {
			t.Errorf("%s was not tried again (%d then %d)", id, before[id], after[id])
		}
	}
	if len(in.Containers) != 7 {
		t.Errorf("the second reading has %d containers, want 7", len(in.Containers))
	}
	for _, c := range in.Containers {
		if c.Name == "web" && (len(c.Packages) != 3 || !c.ReadAt.Equal(now.Add(-time.Hour))) {
			t.Errorf("the remembered Debian container is %+v", c)
		}
	}

	// Another image under the same container is read again at once.
	e.mu.Lock()
	e.containers[0].ImageID = "sha256:deb2"
	e.mu.Unlock()
	before = reads()
	readInside(context.Background(), d, cache)
	if after = reads(); after["id-web"] != before["id-web"]+1 || after["id-cache"] != before["id-cache"] {
		t.Errorf("after an image change the Debian container was read %d time(s) and the Alpine one %d", after["id-web"]-before["id-web"], after["id-cache"]-before["id-cache"])
	}

	// And everything is read again once a day.
	*now = now.Add(25 * time.Hour)
	before = reads()
	readInside(context.Background(), d, cache)
	after = reads()
	for _, id := range []string{"id-web", "id-cache", "id-pause", "id-tool"} {
		if after[id] != before[id]+1 {
			t.Errorf("%s was not read again after a day", id)
		}
	}
	cache.mu.Lock()
	_, kept := cache.seen["id-leaving"]
	cache.mu.Unlock()
	if kept {
		t.Error("a container that is gone is still remembered")
	}
}

func TestInsideLimits(t *testing.T) {
	insideTest(t)
	e, d := newPretendEngine(t)
	e.add("a", "debian:12", "sha256:1", "says:"+debianSays)
	e.add("b", "debian:12", "sha256:1", "says:"+debianSays)
	e.add("c", "alpine:3.20", "sha256:2", "says:"+alpineSays)
	e.add("d", "alpine:3.20", "sha256:2", "says:"+alpineSays)
	InsideMaxEach, InsideMaxPackages, InsideMaxContainers = 2, 3, 3
	cache := &insideCache{}

	in := readInside(context.Background(), d, cache)
	if len(in.Containers) != 3 || !strings.Contains(in.Note, "1 more running containers are not in this report") {
		t.Fatalf("the reading has %d containers and the note %q", len(in.Containers), in.Note)
	}
	a, b, c := in.Containers[0], in.Containers[1], in.Containers[2]
	if len(a.Packages) != 2 || a.LeftOut != 1 || !strings.Contains(a.Note, "Only 2 of its 3 packages") {
		t.Errorf("the first container carries %d, leaves out %d and says %q", len(a.Packages), a.LeftOut, a.Note)
	}
	if len(b.Packages) != 1 || b.LeftOut != 2 || !strings.Contains(b.Note, "Only 1 of its 3 packages") {
		t.Errorf("the second container carries %d, leaves out %d and says %q", len(b.Packages), b.LeftOut, b.Note)
	}
	if len(c.Packages) != 0 || c.LeftOut != 2 || c.State != model.InsideRead || !strings.Contains(c.Note, "Only 0 of its 2 packages") {
		t.Errorf("the third container carries %d, leaves out %d and says %q", len(c.Packages), c.LeftOut, c.Note)
	}
	// The limits cut the report and not what is remembered.
	InsideMaxEach, InsideMaxPackages, InsideMaxContainers = 5000, 25000, 300
	in = readInside(context.Background(), d, cache)
	if got := in.Containers[0]; len(got.Packages) != 3 || got.LeftOut != 0 || got.Note != "" {
		t.Errorf("with the limits lifted the first container carries %d and says %q", len(got.Packages), got.Note)
	}
	e.mu.Lock()
	again := e.reads["id-a"]
	e.mu.Unlock()
	if again != 1 {
		t.Errorf("the first container was read %d times, want 1", again)
	}
}

func TestInsideInReport(t *testing.T) {
	r := model.Report{Hostname: "h", Inside: &model.Inside{Containers: []model.InsideContainer{{Name: "web", Image: "debian:12", ImageID: "sha256:deb", State: model.InsideRead, Packages: []model.Package{{Kind: "apt", Name: "libc6", Version: "2.36"}}}}}}
	b, err := json.Marshal(r)
	if err != nil || !strings.Contains(string(b), `"inside":{"containers":[{"name":"web"`) {
		t.Fatalf("the report is %s, %v", b, err)
	}
	// A portal that has never heard of the field reads the rest.
	var old struct {
		Hostname string `json:"hostname"`
	}
	if err := json.Unmarshal(b, &old); err != nil || old.Hostname != "h" {
		t.Errorf("an older reader got %+v, %v", old, err)
	}
	// Turned off, or with no engine, a report carries no such field at all.
	b, _ = json.Marshal(model.Report{Hostname: "h"})
	if strings.Contains(string(b), "inside") {
		t.Errorf("a report without the reading still says %s", b)
	}
	insideOff = true
	defer func() { insideOff = false }()
	if InsideScan(context.Background(), []Provider{containerProvider{sock: "/nonexistent"}}) != nil {
		t.Error("the reading ran although it was turned off")
	}
}
