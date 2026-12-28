// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// dock is a pretend engine that keeps containers as a real one does: by ID,
// with a name that can change hands. An image is "new" when its name is in
// fresh.
type dock struct {
	t     *testing.T
	boxes []*box
	fresh map[string]bool
	did   []string // what was done, with the containers' names
	made  int
	bad   string            // the name of a new container that stops at once
	exits map[string]int    // the exit status of a command by its text
	ran   map[string]string // where a command ran and with what environment
	files map[string]string // files in containers, "name path"
	put   []string          // files written, "name path content"
	last  map[string]any    // the body of the last create
	// What linked containers call one, which the engine lists among its names.
	called map[string][]string
	marks  map[string]string // the commit an image says it was built from, by its ID
	asked  url.Values        // what the last build was asked for with
	refuse string            // why a build fails
}

type box struct {
	id, name, image string // the image's ID
	running         bool
	config          map[string]any
	host            map[string]any
	mounts          []map[string]any
}

func (d *dock) add(name, ref string, running bool, labels map[string]string, host map[string]any) *box {
	marked := map[string]any{}
	for k, v := range labels {
		marked[k] = v
	}
	if host == nil {
		host = map[string]any{}
	}
	if host["NetworkMode"] == nil {
		host["NetworkMode"] = "own"
	}
	b := &box{"id-" + name, name, "sha256:old-" + ref, running, map[string]any{"Image": ref, "Labels": marked}, host, nil}
	d.boxes = append(d.boxes, b)
	return b
}

func (d *dock) of(id string) *box {
	for _, b := range d.boxes {
		if b.id == id || b.name == id {
			return b
		}
	}
	return nil
}

func (d *dock) note(what string, b *box) { d.did = append(d.did, what+" "+b.name) }

func (d *dock) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if strings.HasPrefix(path, "/v1.") {
		path = path[strings.Index(path[1:], "/")+1:]
	}
	q := r.URL.Query()
	send := func(v any) { json.NewEncoder(w).Encode(v) }
	state := func(b *box) string {
		if b.running {
			return "running"
		}
		return "exited"
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	switch {
	case path == "/version":
		send(map[string]any{"ApiVersion": "1.44", "Arch": "amd64"})
		return
	case path == "/containers/json":
		out := []any{}
		for _, b := range d.boxes {
			out = append(out, map[string]any{"Id": b.id, "Names": append(slices.Clone(d.called[b.name]), "/"+b.name), "State": state(b), "Image": b.config["Image"], "Labels": b.config["Labels"], "HostConfig": map[string]any{"NetworkMode": b.host["NetworkMode"]}})
		}
		send(out)
		return
	case parts[0] == "volumes":
		d.did = append(d.did, "remove volume "+parts[1][:4])
		w.WriteHeader(204)
		return
	case path == "/containers/create":
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		d.last = body
		d.made++
		host, _ := body["HostConfig"].(map[string]any)
		ref := body["Image"].(string)
		b := &box{fmt.Sprintf("new-%d", d.made), q.Get("name"), "sha256:new-" + ref, false, body, host, nil}
		if !d.fresh[ref] {
			b.image = "sha256:old-" + ref
		}
		if d.of(b.name) != nil {
			d.t.Errorf("a container is made with the name %s, which is taken", b.name)
		}
		d.boxes = append(d.boxes, b)
		d.note("create", b)
		send(map[string]any{"Id": b.id})
		return
	case parts[0] == "images" && r.Method == "GET":
		ref := strings.TrimSuffix(strings.TrimPrefix(path, "/images/"), "/json")
		if id, ok := strings.CutPrefix(ref, "sha256:"); ok {
			ref = "sha256:" + id
		} else if d.fresh[ref] {
			ref = "sha256:new-" + ref
		} else {
			ref = "sha256:old-" + ref
		}
		send(map[string]any{"Id": ref, "Config": map[string]any{"Labels": map[string]any{gitCommit: d.marks[ref]}}})
		return
	case path == "/build":
		if d.asked = q; d.refuse != "" {
			send(map[string]any{"stream": "Step 1/2 : FROM alpine"})
			send(map[string]any{"error": d.refuse})
			return
		}
		var marks map[string]string
		json.Unmarshal([]byte(q.Get("labels")), &marks)
		d.fresh[q.Get("t")] = true
		d.marks["sha256:new-"+q.Get("t")] = marks[gitCommit]
		return
	case parts[0] == "exec":
		command := strings.Join(parts[1:len(parts)-1], "/")
		if parts[len(parts)-1] == "json" {
			send(map[string]any{"Running": false, "Pid": 7, "ExitCode": d.exits[command]})
		}
		return
	case parts[0] != "containers" || len(parts) < 2:
		w.WriteHeader(204)
		return
	}
	b := d.of(parts[1])
	if b == nil {
		w.WriteHeader(404)
		send(map[string]any{"message": "no such container " + parts[1]})
		return
	}
	verb := ""
	if len(parts) > 2 {
		verb = parts[2]
	}
	switch {
	case verb == "json":
		send(map[string]any{"Id": b.id, "Name": "/" + b.name, "Image": b.image, "Config": b.config, "HostConfig": b.host, "Mounts": b.mounts,
			"NetworkSettings": map[string]any{}, "State": map[string]any{"Running": b.running}})
	case verb == "stop":
		b.running = false
		what := "stop"
		if s := q.Get("signal"); s != "" {
			what += "(" + s + ")"
		}
		d.note(what, b)
	case verb == "start":
		if peer, ok := strings.CutPrefix(fmt.Sprint(b.host["NetworkMode"]), "container:"); ok {
			if p := d.of(peer); p == nil || !p.running {
				w.WriteHeader(409)
				send(map[string]any{"message": "cannot join the network of a container that is not running"})
				return
			}
		}
		b.running = b.name != d.bad || !strings.HasPrefix(b.id, "new-")
		d.note("start", b)
	case verb == "rename":
		d.did = append(d.did, "rename "+b.name+" "+q.Get("name"))
		b.name = q.Get("name")
	case verb == "exec":
		var body struct {
			Cmd, Env []string
			User     string
		}
		json.NewDecoder(r.Body).Decode(&body)
		command := body.Cmd[len(body.Cmd)-1]
		if d.ran != nil {
			d.ran[command] = b.id + "|" + body.User + "|" + strings.Join(body.Env, "|")
		}
		d.note("exec "+command, b)
		send(map[string]any{"Id": command})
	case verb == "archive" && r.Method == "GET":
		content, ok := d.files[b.name+" "+q.Get("path")]
		if !ok {
			w.WriteHeader(404)
			send(map[string]any{"message": "no such file"})
			return
		}
		tw := tar.NewWriter(w)
		tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: filepath.Base(q.Get("path")), Mode: 0o640, Uid: 33, Size: int64(len(content))})
		io.WriteString(tw, content)
		tw.Close()
	case verb == "archive":
		data, _ := io.ReadAll(r.Body)
		tr := tar.NewReader(bytes.NewReader(data))
		for h, err := tr.Next(); err == nil; h, err = tr.Next() {
			text, _ := io.ReadAll(tr)
			d.put = append(d.put, fmt.Sprintf("%s %s %o %d %s", b.name, h.Name, h.Mode, h.Uid, text))
		}
	case r.Method == "DELETE":
		d.note("remove", b)
		d.boxes = slices.DeleteFunc(d.boxes, func(x *box) bool { return x == b })
	default:
		w.WriteHeader(204)
	}
}

func (d *dock) up(t *testing.T) *Docker {
	sock := filepath.Join(t.TempDir(), "engine.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	s := &httptest.Server{Listener: l, Config: &http.Server{Handler: d}}
	s.Start()
	t.Cleanup(s.Close)
	e, err := NewDocker(context.Background(), sock)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func (d *dock) names() string {
	var out []string
	for _, b := range d.boxes {
		state := "+"
		if !b.running {
			state = "-"
		}
		out = append(out, b.name+state)
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

var quick = Options{NoPull: true, HealthTimeout: 2}

func same(t *testing.T, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("done:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// The site used below: a VPN whose network the downloader uses, and a page
// that says it needs the downloader.
func vpnSite(t *testing.T) *dock {
	d := &dock{t: t, fresh: map[string]bool{"vpn:1": true}}
	d.add("page", "page:1", true, map[string]string{"com.centurylinklabs.watchtower.depends-on": "loader"}, nil)
	d.add("loader", "loader:1", true, nil, map[string]any{"NetworkMode": "container:id-vpn"})
	d.add("other", "other:1", true, nil, nil)
	d.add("vpn", "vpn:1", true, nil, nil)
	return d
}

// What uses another container's network is made again with it, and what needs
// that one is stopped before and started after.
func TestAContainerGoesDownAndUpWithWhatHangsOnIt(t *testing.T) {
	d := vpnSite(t)
	if res := Session(context.Background(), d.up(t), quick); res.Updated != 1 || res.Failed != 0 || res.Scanned != 4 {
		t.Errorf("%+v", res)
	}
	same(t, d.did, []string{"stop page", "stop loader", "stop vpn",
		"rename vpn vpn-patchbreech-old", "create vpn", "start vpn",
		"rename loader loader-patchbreech-old", "create loader", "start loader", "start page",
		"remove loader-patchbreech-old", "remove vpn-patchbreech-old"})
	if d.names() != "loader+ other+ page+ vpn+" {
		t.Error(d.names())
	}
	if mode := d.of("loader").host["NetworkMode"]; mode != "container:vpn" {
		t.Errorf("the new one is on the network of %v", mode)
	}
}

// When one of them does not come up again, all of them are what they were.
func TestAllArePutBackWhenOneFails(t *testing.T) {
	d := vpnSite(t)
	d.bad = "loader"
	if res := Session(context.Background(), d.up(t), quick); res.Failed != 1 || res.Updated != 0 {
		t.Errorf("%+v", res)
	}
	if d.names() != "loader+ other+ page+ vpn+" || d.of("vpn").id != "id-vpn" || d.of("loader").id != "id-loader" {
		t.Errorf("%s, vpn is %s and loader is %s", d.names(), d.of("vpn").id, d.of("loader").id)
	}
}

// A container nobody may touch keeps the one it hangs on from being replaced,
// and the scan says so.
func TestOneThatIsLeftOutHoldsTheOther(t *testing.T) {
	d := vpnSite(t)
	d.of("loader").config["Labels"].(map[string]any)["patchbreech.enable"] = "false"
	e := d.up(t)
	var found []model.Update
	o := quick
	o.MonitorOnly, o.Report = true, func(u model.Update) { found = append(found, u) }
	Session(context.Background(), e, o)
	if len(found) != 1 || found[0].Name != "vpn" || !strings.Contains(found[0].Blocked, "loader") {
		t.Errorf("%+v", found)
	}
	if Session(context.Background(), e, quick); len(d.did) != 0 {
		t.Errorf("done: %v", d.did)
	}
}

// Links of Docker's first kind hold on to the very container.
func TestALinkedContainerIsMadeAgain(t *testing.T) {
	d := &dock{t: t, fresh: map[string]bool{"db:1": true}, called: map[string][]string{"db": {"/web/data"}}}
	d.add("web", "web:1", true, nil, map[string]any{"NetworkMode": "bridge", "Links": []any{"/db:/web/data"}})
	d.add("db", "db:1", true, nil, map[string]any{"NetworkMode": "bridge"})
	if res := Session(context.Background(), d.up(t), quick); res.Updated != 1 {
		t.Errorf("%+v", res)
	}
	if id := d.of("web").id; id != "new-2" || d.names() != "db+ web+" {
		t.Errorf("web is %s, and there are %s", id, d.names())
	}
}

func TestCommandsAroundAnUpdate(t *testing.T) {
	labels := map[string]string{
		"com.centurylinklabs.watchtower.lifecycle.pre-check":   "look",
		"com.centurylinklabs.watchtower.lifecycle.pre-update":  "save",
		"com.centurylinklabs.watchtower.lifecycle.post-update": "warm",
		"patchbreech.lifecycle.post-check":                     "tell",
		"patchbreech.lifecycle.uid":                            "1000",
		"patchbreech.lifecycle.gid":                            "100",
	}
	for _, c := range []struct {
		name string
		exit int
		res  Result
		did  []string
	}{
		{"all is well", 0, Result{Scanned: 1, Updated: 1}, []string{"exec look app", "exec save app", "stop app", "rename app app-patchbreech-old", "create app", "start app", "remove app-patchbreech-old", "exec warm app", "exec tell app"}},
		{"not now", 75, Result{Scanned: 1, Skipped: 1, PutOff: []string{"app"}}, []string{"exec look app", "exec save app", "exec tell app"}},
		{"it failed", 1, Result{Scanned: 1, Failed: 1}, []string{"exec look app", "exec save app", "exec tell app"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := &dock{t: t, fresh: map[string]bool{"app:1": true}, exits: map[string]int{"save": c.exit, "look": 1}, ran: map[string]string{}}
			d.add("app", "app:1", true, labels, nil)
			e := d.up(t)
			res := Session(context.Background(), e, quick)
			if fmt.Sprint(res) != fmt.Sprint(c.res) {
				t.Errorf("%+v, want %+v", res, c.res)
			}
			same(t, d.did, c.did)
			if ran := d.ran["save"]; !strings.HasPrefix(ran, "id-app|1000:100|") || !strings.Contains(ran, `WT_CONTAINER={"id":"id-app","image_name":"app:1"`) {
				t.Errorf("the command ran as %s", ran)
			}
			if c.exit == 0 && !strings.HasPrefix(d.ran["warm"], "new-1|") {
				t.Errorf("the command after ran in %s", d.ran["warm"])
			}
			// A scan runs none of them.
			d.did = nil
			o := quick
			o.MonitorOnly, o.Scan, o.Report = true, true, func(model.Update) {}
			if Session(context.Background(), e, o); len(d.did) != 0 {
				t.Errorf("a scan did %v", d.did)
			}
		})
	}
}

func TestHowAContainerIsReplaced(t *testing.T) {
	data, more := strings.Repeat("f00d", 16), strings.Repeat("beef", 16)
	for _, c := range []struct {
		name    string
		running bool
		labels  map[string]string
		o       func(*Options)
		did     string
	}{
		{"a signal of its own", true, map[string]string{"com.centurylinklabs.watchtower.stop-signal": "SIGHUP"}, func(*Options) {}, "stop(SIGHUP) app, rename app app-patchbreech-old, create app, start app, remove app-patchbreech-old"},
		{"not started", true, nil, func(o *Options) { o.NoRestart = true }, "stop app, rename app app-patchbreech-old, create app, remove app-patchbreech-old"},
		{"stopped, and left so", false, nil, func(o *Options) { o.IncludeStopped = true }, "rename app app-patchbreech-old, create app, remove app-patchbreech-old"},
		{"stopped, and started", false, nil, func(o *Options) { o.IncludeStopped, o.ReviveStopped = true, true }, "rename app app-patchbreech-old, create app, start app, remove app-patchbreech-old"},
		{"with its volumes", true, nil, func(o *Options) { o.RemoveVolumes = true }, "stop app, rename app app-patchbreech-old, create app, start app, remove app-patchbreech-old, remove volume f00d, remove volume beef"},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := &dock{t: t, fresh: map[string]bool{"app:1": true}}
			b := d.add("app", "app:1", c.running, c.labels, map[string]any{"Mounts": []any{map[string]any{"Type": "volume", "Target": "/data"}}})
			b.mounts = []map[string]any{{"Type": "volume", "Name": data, "Destination": "/data", "RW": true}, {"Type": "volume", "Name": more, "Destination": "/more", "RW": true}}
			o := quick
			c.o(&o)
			Session(context.Background(), d.up(t), o)
			if got := strings.Join(d.did, ", "); got != c.did {
				t.Errorf("done: %s\nwant: %s", got, c.did)
			}
			host := d.last["HostConfig"].(map[string]any)
			source := host["Mounts"].([]any)[0].(map[string]any)["Source"]
			binds := fmt.Sprint(host["Binds"])
			if o.RemoveVolumes && (source != nil || binds != "[]") || !o.RemoveVolumes && (source != data || binds != "["+more+":/more]") {
				t.Errorf("mounts from %v, binds %s", source, binds)
			}
		})
	}
}

func TestFilesInsideAreCarriedOver(t *testing.T) {
	label := map[string]string{"com.centurylinklabs.watchtower.copy-file": "/etc/app/config.yml, /data/kept, /etc/none"}
	d := &dock{t: t, fresh: map[string]bool{"app:1": true}, files: map[string]string{"app /etc/app/config.yml": "listen: 8080\n"}}
	d.add("app", "app:1", true, label, nil).mounts = []map[string]any{{"Type": "bind", "Destination": "/data", "RW": false}}
	if res := Session(context.Background(), d.up(t), quick); res.Updated != 1 {
		t.Errorf("%+v", res)
	}
	same(t, d.put, []string{"app etc/app/config.yml 640 33 listen: 8080\n"})

	// What cannot be carried stops the update while the old one still runs.
	for _, list := range []string{"etc/app", "/etc/../x", "/big"} {
		d := &dock{t: t, fresh: map[string]bool{"app:1": true}, files: map[string]string{"app /big": strings.Repeat("x", copyMost+1)}}
		d.add("app", "app:1", true, map[string]string{"patchbreech.copy-file": list}, nil)
		if res := Session(context.Background(), d.up(t), quick); res.Failed != 1 || len(d.did) != 0 {
			t.Errorf("%s: %+v, done %v", list, res, d.did)
		}
	}
}

func TestWhichContainersARunLooksAt(t *testing.T) {
	patterns := func(list string) (out []string) { return []string{list} }
	s := Summary{State: "running", Image: "nginx", Labels: map[string]string{"team": "web"}}
	for _, c := range []struct {
		what                         string
		like, not, images, notImages []string
		labeled, notLabeled          string
		want                         bool
	}{
		{what: "nothing asked", want: true},
		{what: "a pattern", like: patterns("web-.*"), want: true},
		{what: "only a part of the name", like: patterns("web"), want: false},
		{what: "one of two", like: patterns("db web-1"), want: true},
		{what: "left out", not: patterns("db,web-.*"), want: false},
		{what: "left out before let in", like: patterns("web-1"), not: patterns("web-1"), want: false},
		{what: "its image", images: patterns("nginx:latest"), want: true},
		{what: "another image", images: patterns("redis:.*"), want: false},
		{what: "its image left out", notImages: patterns("nginx:.*"), want: false},
		{what: "a label", labeled: "team=web", want: true},
		{what: "a label by its name", labeled: "team", want: true},
		{what: "another value", labeled: "team=db", want: false},
		{what: "a label left out", notLabeled: "team=web", want: false},
	} {
		o := Options{Labeled: Labels(c.labeled), NotLabeled: Labels(c.notLabeled)}
		var errs [4]error
		o.Like, errs[0] = Patterns(c.like...)
		o.NotLike, errs[1] = Patterns(c.not...)
		o.Images, errs[2] = Patterns(c.images...)
		o.NotImages, errs[3] = Patterns(c.notImages...)
		for _, err := range errs {
			if err != nil {
				t.Fatal(err)
			}
		}
		if got := selected(s, "web-1", o); got != c.want {
			t.Errorf("%s: %v", c.what, got)
		}
	}
	if _, err := Patterns("web-*("); err == nil {
		t.Error("a pattern that is none was taken")
	}
	none := Summary{State: "running", Labels: map[string]string{"com.centurylinklabs.watchtower.scope": "none"}}
	if !selected(none, "a", Options{}) || !selected(Summary{State: "running"}, "a", Options{Scope: "none"}) || selected(none, "a", Options{Scope: "x"}) {
		t.Error("the scope none is not the lack of one")
	}
}

func TestALabelAndAnOptionOfTheSameName(t *testing.T) {
	for _, c := range []struct {
		label          string
		option, decide bool
		want           bool
	}{{"", false, false, false}, {"", true, false, true}, {"true", false, false, true}, {"false", true, false, true},
		{"", true, true, true}, {"true", false, true, true}, {"false", true, true, false}} {
		labels := map[string]string{}
		if c.label != "" {
			labels["com.centurylinklabs.watchtower.no-pull"] = c.label
		}
		if got := wanted(labels, "no-pull", c.option, Options{LabelDecides: c.decide}); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

// The container this program runs in is replaced by another that is started
// for it, and that one by itself does the whole of it.
func TestItsOwnContainer(t *testing.T) {
	const id = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	inside := "1 2 0:9 / /proc rw - proc proc rw\n3 2 8:1 /var/lib/docker/containers/" + id + "/hostname /etc/hostname rw - ext4 /dev/sda1 rw\n"
	outside := "9 2 0:9 / /var/lib/docker/containers/" + id + "/mounts/shm rw - tmpfs shm rw\n"
	if m := ownFile.FindStringSubmatch(inside); m == nil || m[1] != id {
		t.Errorf("not found in %q", inside)
	}
	if ownFile.MatchString(outside) {
		t.Error("a container host took one of its containers for its own")
	}

	d := &dock{t: t, fresh: map[string]bool{"patchbreech:1": true}}
	d.add("updater", "patchbreech:1", true, map[string]string{"com.docker.compose.service": "updater"}, map[string]any{"PortBindings": map[string]any{"8080/tcp": nil}, "RestartPolicy": map[string]any{"Name": "always"}, "Binds": []any{"/var/run/docker.sock:/var/run/docker.sock"}})
	e := d.up(t)
	c, _ := e.Inspect(context.Background(), "updater")
	old, _ := e.Image(context.Background(), c.Image)
	fresh, _ := e.Image(context.Background(), "patchbreech:1")
	o := quick
	o.ties, o.Cleanup = &bonds{self: c.ID}, true
	if err := recreate(context.Background(), e, c, old, fresh, "patchbreech:1", o, nil); err != nil {
		t.Fatal(err)
	}
	same(t, d.did, []string{"create updater-patchbreech-update", "start updater-patchbreech-update"})
	host := d.last["HostConfig"].(map[string]any)
	if host["PortBindings"] != nil || host["RestartPolicy"] != nil || host["AutoRemove"] != true || fmt.Sprint(host["Binds"]) != "[/var/run/docker.sock:/var/run/docker.sock]" {
		t.Errorf("made with %v", host)
	}
	if words := fmt.Sprint(d.last["Cmd"]); !strings.HasPrefix(words, "[run --replace-container id-updater ") || !strings.Contains(words, "--cleanup=true") {
		t.Errorf("started with %s", words)
	}
	d.did = nil
	if err := ReplaceOne(context.Background(), e, "id-updater", quick); err != nil {
		t.Fatal(err)
	}
	same(t, d.did, []string{"stop updater", "rename updater updater-patchbreech-old", "create updater", "start updater", "remove updater-patchbreech-old"})
}

func TestWaitingUntilItIsReady(t *testing.T) {
	d := &dock{t: t, fresh: map[string]bool{"app:1": true}, exits: map[string]int{"ask": 1}}
	d.add("app", "app:1", true, map[string]string{"patchbreech.ready": "ask"}, nil)
	e := d.up(t)
	if res := Session(context.Background(), e, quick); res.Failed != 1 || d.of("app").id != "id-app" || !d.of("app").running {
		t.Errorf("one that is never ready: %+v, app is %s", res, d.of("app").id)
	}
	d.exits["ask"] = 0
	if res := Session(context.Background(), e, quick); res.Updated != 1 {
		t.Errorf("one that is ready: %+v", res)
	}
}
