// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"crypto/tls"
	"encoding/hex"
	"net"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/cron"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

func TestParseRef(t *testing.T) {
	for in, want := range map[string]Ref{
		"nginx":                           {"docker.io", "library/nginx", "latest", ""},
		"grafana/grafana:11.2.0":          {"docker.io", "grafana/grafana", "11.2.0", ""},
		"ghcr.io/owner/app:v2":            {"ghcr.io", "owner/app", "v2", ""},
		"localhost:5000/app":              {"localhost:5000", "app", "latest", ""},
		"index.docker.io/library/redis:7": {"docker.io", "library/redis", "7", ""},
		"privatebin/nginx-fpm@sha256:abc": {"docker.io", "privatebin/nginx-fpm", "", "sha256:abc"},
		"quay.io/o/app:1.2@sha256:abc":    {"quay.io", "o/app", "1.2", "sha256:abc"},
	} {
		if got := ParseRef(in); got != want {
			t.Errorf("ParseRef(%q) = %+v, want %+v", in, got, want)
		}
	}
}

func TestCronNext(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	from := time.Date(2026, 10, 6, 23, 50, 0, 0, ny) // a Tuesday
	for spec, want := range map[string]time.Time{
		"0 0 5 * * *":     time.Date(2026, 10, 7, 5, 0, 0, 0, ny),
		"0 */5 * * * *":   time.Date(2026, 10, 6, 23, 55, 0, 0, ny),
		"30 15 4 1 * *":   time.Date(2026, 11, 1, 4, 15, 30, 0, ny),
		"0 0 2 * * 3":     time.Date(2026, 10, 7, 2, 0, 0, 0, ny),
		"0 0 2 * * 7":     time.Date(2026, 10, 11, 2, 0, 0, 0, ny),
		"0 0 0 13 * 5":    time.Date(2026, 10, 9, 0, 0, 0, 0, ny), // Friday comes before the 13th
		"0 0 12 29 2 *":   time.Date(2028, 2, 29, 12, 0, 0, 0, ny),
		"0 10-12 6 * 1 1": time.Date(2027, 1, 4, 6, 10, 0, 0, ny),
	} {
		c, err := cron.Parse(spec)
		if err != nil {
			t.Errorf("%q: %v", spec, err)
			continue
		}
		if got := c.Next(from); !got.Equal(want) {
			t.Errorf("%q: next = %v, want %v", spec, got, want)
		}
	}
	if c, _ := cron.Parse("0 0 0 31 2 *"); !c.Next(from).IsZero() {
		t.Error("the 31st of February should never match")
	}
	for _, bad := range []string{"0 5 * * *", "60 * * * * *", "* * * * * 8", "a * * * * *", "*/0 * * * * *"} {
		if _, err := cron.Parse(bad); err == nil {
			t.Errorf("%q should be rejected", bad)
		}
	}
}

func TestSelected(t *testing.T) {
	run := func(labels map[string]string, state string, o Options) bool {
		return selected(Summary{Labels: labels, State: state}, "app", o)
	}
	off := map[string]string{"patchbreech.enable": "false"}
	on := map[string]string{"patchbreech.enable": "true"}
	scoped := map[string]string{"patchbreech.scope": "test"}
	cases := []struct {
		name   string
		got    bool
		expect bool
	}{
		{"plain running container", run(nil, "running", Options{}), true},
		{"opted out by label", run(off, "running", Options{}), false},
		{"label-enable needs the label", run(nil, "running", Options{LabelEnable: true}), false},
		{"label-enable with the label", run(on, "running", Options{LabelEnable: true}), true},
		{"opted out by Watchtower's label", run(map[string]string{watchtowerPrefix + "enable": "false"}, "running", Options{}), false},
		{"label-enable with Watchtower's label", run(map[string]string{watchtowerPrefix + "enable": "true"}, "running", Options{LabelEnable: true}), true},
		{"its own label before Watchtower's", run(map[string]string{watchtowerPrefix + "enable": "false", "patchbreech.enable": "true"}, "running", Options{}), true},
		{"in the scope of a Watchtower", run(map[string]string{watchtowerPrefix + "scope": "other"}, "running", Options{}), false},
		{"scoped container, unscoped instance", run(scoped, "running", Options{}), false},
		{"scoped container, matching instance", run(scoped, "running", Options{Scope: "test"}), true},
		{"unscoped container, scoped instance", run(nil, "running", Options{Scope: "test"}), false},
		{"exited without include-stopped", run(nil, "exited", Options{}), false},
		{"exited with include-stopped", run(nil, "exited", Options{IncludeStopped: true}), true},
		{"restarting without the flag", run(nil, "restarting", Options{}), false},
		{"name not in the list", run(nil, "running", Options{Names: []string{"other"}}), false},
	}
	for _, c := range cases {
		if c.got != c.expect {
			t.Errorf("%s: got %v, want %v", c.name, c.got, c.expect)
		}
	}
}

// A Watchtower label for something not done here holds the container back,
// until its owner says with this program's own label to go ahead.
func TestWatchtowerLabelsThatHoldBack(t *testing.T) {
	for _, c := range []struct {
		key, value, want string
	}{{"no-pull", "true", containerNoPull}, {"no-pull", "false", ""}, {"lifecycle.pre-update", "/dump.sh", containerHook}, {"lifecycle.post-check", "/say.sh", containerHook}, {"enable", "true", ""}} {
		labels := map[string]string{watchtowerPrefix + c.key: c.value}
		if got := watchtowerOnly(labels); got != c.want {
			t.Errorf("%s=%s: %q, want %q", c.key, c.value, got, c.want)
		}
		labels["patchbreech.enable"] = "true"
		if got := watchtowerOnly(labels); got != "" {
			t.Errorf("%s=%s with patchbreech.enable=true: %q", c.key, c.value, got)
		}
	}
}

func TestOrdered(t *testing.T) {
	c := func(name, service, depends string) Summary {
		return Summary{Names: []string{"/" + name}, Labels: map[string]string{
			composeProject: "mail", composeService: service, composeDepends: depends,
		}}
	}
	list := []Summary{
		c("webmail", "webmail", "front:service_started:false"),
		c("front", "front", "resolver:service_started:false"),
		{Names: []string{"/standalone"}},
		c("resolver", "resolver", ""),
		c("dash", "dash", "indexer:service_started:false,manager:service_started:true"),
	}
	var got []string
	for _, s := range ordered(list) {
		got = append(got, s.Names[0])
	}
	want := []string{"/resolver", "/front", "/webmail", "/standalone", "/dash"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
	deps := dependencies(list[4])
	if len(deps) != 2 || deps[0].restart || !deps[1].restart || deps[1].service != "manager" {
		t.Errorf("dependencies = %+v", deps)
	}
	// Two services that depend on each other must not loop for ever.
	loop := []Summary{c("a", "a", "b:service_started:false"), c("b", "b", "a:service_started:false")}
	if len(ordered(loop)) != 2 {
		t.Error("a dependency cycle lost a container")
	}
}

func TestComposeDigest(t *testing.T) {
	var i Image
	i.ID = "sha256:index"
	if got := i.ComposeDigest("amd64"); got != "sha256:index" {
		t.Errorf("without manifests the image ID is the record, got %q", got)
	}
	add := func(kind string, available bool, digest, arch string) {
		i.Manifests = i.Manifests[:len(i.Manifests)+1]
		m := &i.Manifests[len(i.Manifests)-1]
		m.Kind, m.Available = kind, available
		m.Descriptor.Digest = digest
		m.ImageData.Platform.Architecture = arch
	}
	i.Manifests = make([]struct {
		Kind       string
		Available  bool
		Descriptor struct {
			Digest string `json:"digest"`
		}
		ImageData struct {
			Platform struct {
				Architecture string `json:"architecture"`
			}
		}
	}, 0, 4)
	add("attestation", true, "sha256:att", "unknown")
	add("image", false, "sha256:arm", "arm64")
	add("image", true, "sha256:amd", "amd64")
	if got := i.ComposeDigest("amd64"); got != "sha256:amd" {
		t.Errorf("ComposeDigest = %q, want the available amd64 image manifest", got)
	}
}

func TestParseAptSimulation(t *testing.T) {
	out := `Reading package lists...
The following packages have been kept back:
  linux-image-generic
Inst libssl3 [3.0.13-0ubuntu3.5] (3.0.13-0ubuntu3.6 Ubuntu:24.04/noble-security [amd64])
Inst google-chrome-stable [154.0-1] (155.0-1 Google:1.0/stable [amd64])
Inst linux-modules-6.8.0-50 (6.8.0-50.51 Ubuntu:24.04/noble-updates [amd64])
Conf libssl3 (3.0.13-0ubuntu3.6 Ubuntu:24.04/noble-security [amd64])
`
	got := parseAptSimulation(out)
	want := map[string]model.Update{
		"libssl3":              {Provider: "apt", Name: "libssl3", Current: "3.0.13-0ubuntu3.5", Target: "3.0.13-0ubuntu3.6", Security: true},
		"google-chrome-stable": {Provider: "apt", Name: "google-chrome-stable", Current: "154.0-1", Target: "155.0-1"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseAptSimulation = %+v, want %+v", got, want)
	}
}

func TestParseWinget(t *testing.T) {
	out := "   - \\ \r\n" +
		"Name                      Id                    Version      Available    Source\r\n" +
		"--------------------------------------------------------------------------------\r\n" +
		"Mozilla Firefox (x64)     Mozilla.Firefox       130.0.1      131.0        winget\r\n" +
		"7-Zip 24.07 (x64)         7zip.7zip             24.07        24.08        winget\r\n" +
		"2 upgrades available.\r\n"
	got := parseWinget(out)
	want := []model.Update{
		{Provider: "winget", Name: "Mozilla.Firefox", Current: "130.0.1", Target: "131.0"},
		{Provider: "winget", Name: "7zip.7zip", Current: "24.07", Target: "24.08"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseWinget = %+v, want %+v", got, want)
	}
	if n := len(parseWinget("No installed package found matching input criteria.\r\n")); n != 0 {
		t.Errorf("an empty result parsed as %d updates", n)
	}
}

func TestRemote(t *testing.T) {
	got := parseOpkg("luci-base - 24.10.1 - 24.10.2\nlibustream - 2024.07.28 - 2025.01.04\n\nnot a package line\n")
	want := []model.Update{
		{Provider: "opkg", Name: "libustream", Current: "2024.07.28", Target: "2025.01.04"},
		{Provider: "opkg", Name: "luci-base", Current: "24.10.1", Target: "24.10.2"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseOpkg = %+v, want %+v", got, want)
	}
	// A hostile package name must stay one word on the far side.
	x := SSH{Target{Name: "r", SSH: "admin@192.0.2.1", Sudo: true}}
	if got, want := x.command("opkg", "upgrade", "a b; reboot", "it's"), "sudo -n env LC_ALL=C DEBIAN_FRONTEND=noninteractive 'opkg' 'upgrade' 'a b; reboot' 'it'\\''s'"; got != want {
		t.Errorf("command = %s, want %s", got, want)
	}
	if got := (SSH{Target{SSH: "a@b", Port: 2222, Key: "/k"}}).base(); !reflect.DeepEqual(got[len(got)-6:], []string{"-i", "/k", "-p", "2222", "a@b", "--"}) {
		t.Errorf("ssh arguments = %v", got)
	}
}

func TestHealthBudget(t *testing.T) {
	sec := func(n float64) float64 { return n * float64(time.Second) }
	for _, c := range []struct {
		hc   any
		want time.Duration
	}{
		{nil, 150 * time.Second}, // 30s x (3+1) + 30s
		{map[string]any{"Interval": sec(2), "Timeout": sec(1), "Retries": float64(2)}, 7 * time.Second},
		{map[string]any{"StartPeriod": sec(600)}, 300 * time.Second}, // capped
	} {
		if got := healthBudget(c.hc, 300); got != c.want {
			t.Errorf("healthBudget(%v) = %v, want %v", c.hc, got, c.want)
		}
	}
}

// The preflight is only worth running if it can fail.
func TestCompare(t *testing.T) {
	build := func(env string, ip string, alias string, source string) *Container {
		c := &Container{
			ID:         "0123456789abcdef",
			Config:     map[string]any{"Env": []any{env}, "Hostname": "0123456789ab", "Image": "x"},
			HostConfig: map[string]any{"Memory": float64(64), "Binds": []any{"ignored"}, "Dns": []any{}},
		}
		c.NetworkSettings.Networks = map[string]map[string]any{"net": {
			"IPAMConfig": map[string]any{"IPv4Address": ip},
			"Aliases":    []any{alias, "0123456789ab"},
		}}
		c.Mounts = append(c.Mounts, struct {
			Type, Name, Source, Destination string
			RW                              bool
		}{"bind", "", source, "/data", true})
		return c
	}
	a := build("A=1", "10.0.0.2", "web", "/srv")
	same := build("A=1", "10.0.0.2", "web", "/srv")
	same.ID, same.Config["Hostname"], same.Config["Image"] = "fedcba9876543210", "fedcba987654", "y"
	same.HostConfig["Dns"] = nil
	same.NetworkSettings.Networks["net"]["Aliases"] = []any{"web", "fedcba987654"}
	if d := compare(a, same); len(d) != 0 {
		t.Errorf("equal containers reported as differing in %v", d)
	}
	got := compare(a, build("A=2", "10.0.0.3", "www", "/other"))
	want := []string{"Config.Env", "Mounts", "Networks.net.Aliases", "Networks.net.IPAMConfig"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("compare = %v, want %v", got, want)
	}
	gone := build("A=1", "10.0.0.2", "web", "/srv")
	gone.NetworkSettings.Networks = nil
	if d := compare(a, gone); !reflect.DeepEqual(d, []string{"Networks.net (missing)"}) {
		t.Errorf("a lost network was reported as %v", d)
	}
}

// What the container only inherited from its old image must not be pinned
// onto the new one; what its owner set must survive.
func TestCreateBody(t *testing.T) {
	old := &Image{Config: map[string]any{
		"Cmd":    []any{"serve"},
		"Env":    []any{"PATH=/bin", "APP_VERSION=1"},
		"Labels": map[string]any{"vendor": "acme", "version": "1"},
	}}
	c := &Container{
		ID:   "0123456789abcdef",
		Name: "/app",
		Config: map[string]any{
			"Hostname": "0123456789ab",
			"Cmd":      []any{"serve"},
			"Env":      []any{"PATH=/bin", "APP_VERSION=1", "TZ=America/New_York"},
			"Labels":   map[string]any{"vendor": "acme", "version": "1", "patchbreech.scope": "test"},
			"Image":    "acme/app:latest",
		},
		HostConfig: map[string]any{"NetworkMode": "host", "Binds": []any{"/srv/data:/data"}},
	}
	c.Mounts = append(c.Mounts, struct {
		Type, Name, Source, Destination string
		RW                              bool
	}{"volume", "f00d", "", "/cache", true})

	body, extra := createBody(context.Background(), &Docker{drivers: map[string]string{}}, c, old, "acme/app:latest")
	if _, has := body["Cmd"]; has {
		t.Error("an inherited command must be left to the new image")
	}
	if _, has := body["Hostname"]; has {
		t.Error("a hostname that is only the old container ID must be dropped")
	}
	if got, want := body["Env"], []any{"TZ=America/New_York"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Env = %v, want %v", got, want)
	}
	if got, want := body["Labels"], map[string]any{"patchbreech.scope": "test"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Labels = %v, want %v", got, want)
	}
	binds := body["HostConfig"].(map[string]any)["Binds"]
	if want := []any{"/srv/data:/data", "f00d:/cache"}; !reflect.DeepEqual(binds, want) {
		t.Errorf("Binds = %v, want %v", binds, want)
	}
	if len(extra) != 0 {
		t.Errorf("host networking needs no extra networks, got %v", extra)
	}
}

func TestParseDnfCheck(t *testing.T) {
	out := "\n" +
		"acl.x86_64                               2.4.0-1.el9_8                    baseos\n" +
		"tar.x86_64                               2:1.34-13.el9_8                  baseos\n" +
		"tzdata.noarch                            2026c-1.el9_8                    baseos\n" +
		"Obsoleting Packages\n" +
		"grub2-tools.x86_64                       1:2.06-70.el9                    baseos\n" +
		"    grub2-tools.x86_64                   1:2.06-27.el9                    @System\n"
	want := map[string]string{"acl.x86_64": "2.4.0-1.el9_8", "tar.x86_64": "2:1.34-13.el9_8", "tzdata.noarch": "2026c-1.el9_8"}
	if got := parseDnfCheck(out); !reflect.DeepEqual(got, want) {
		t.Errorf("parseDnfCheck = %v, want %v", got, want)
	}
	if n := len(parseDnfCheck("")); n != 0 {
		t.Errorf("an empty result parsed as %d updates", n)
	}
}

func TestParseZypper(t *testing.T) {
	out := `<?xml version='1.0'?>
<stream>
<message type="warning">Repository &apos;Backports&apos; metadata expired.</message>
<update-status version="0.6">
<update-list>
<update kind="package" name="xz" edition="5.4.1-150600.3.3.1" arch="x86_64" edition-old="5.4.1-150600.1.2"><summary>A Program</summary><description>The xz command.</description><source url="http://example.org/" alias="repo-update"/></update>
<update kind="patch" name="openSUSE-2026-1" edition="1" arch="noarch"/>
</update-list>
</update-status>
</stream>`
	got, err := parseZypper(out)
	want := []model.Update{{Provider: "zypper", Name: "xz", Current: "5.4.1-150600.1.2", Target: "5.4.1-150600.3.3.1"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("parseZypper = %+v, %v, want %+v", got, err, want)
	}
	if _, err := parseZypper("not xml <"); err == nil {
		t.Error("output that is not XML was accepted")
	}
}

func TestParseApk(t *testing.T) {
	out := "WARNING: opening from cache\n" +
		"apk-tools-2.14.4-r1 x86_64 {apk-tools} (GPL-2.0-only) [upgradable from: apk-tools-2.14.4-r0]\n" +
		"ca-certificates-bundle-20260413-r0 x86_64 {ca-certificates} (MPL-2.0 AND MIT) [upgradable from: ca-certificates-bundle-20240226-r0]\n" +
		"libssl3-3.3.7-r0 x86_64 {openssl} (Apache-2.0) [upgradable from: libssl3-3.3.0-r2]\n" +
		"zlib-1.3.2-r0 x86_64 {zlib} (Zlib) [installed]\n"
	want := []model.Update{
		{Provider: "apk", Name: "apk-tools", Current: "2.14.4-r0", Target: "2.14.4-r1"},
		{Provider: "apk", Name: "ca-certificates-bundle", Current: "20240226-r0", Target: "20260413-r0"},
		{Provider: "apk", Name: "libssl3", Current: "3.3.0-r2", Target: "3.3.7-r0"},
	}
	if got := parseApk(out); !reflect.DeepEqual(got, want) {
		t.Errorf("parseApk = %+v, want %+v", got, want)
	}
}

func TestParsePacman(t *testing.T) {
	out := "warning: something\nacl 2.3.2-1 -> 2.4.0-1\nlinux 6.12.1-1 -> 6.17.2-1 [ignored]\n"
	want := []model.Update{
		{Provider: "pacman", Name: "acl", Current: "2.3.2-1", Target: "2.4.0-1"},
		{Provider: "pacman", Name: "linux", Current: "6.12.1-1", Target: "6.17.2-1", Blocked: "ignored: this machine is set never to upgrade it"},
	}
	if got := parsePacman(out); !reflect.DeepEqual(got, want) {
		t.Errorf("parsePacman = %+v, want %+v", got, want)
	}
}

func TestColumn(t *testing.T) {
	out := "Name           Version                         Rev  Size   Publisher    Notes\n" +
		"gnome-46-2404  0+git.b31ceab-sdk0+git.f80dd8b  168  645MB  canonical**  -\n"
	want := map[string]string{"gnome-46-2404": "0+git.b31ceab-sdk0+git.f80dd8b"}
	if got := column(out, "Version"); !reflect.DeepEqual(got, want) {
		t.Errorf("column = %v, want %v", got, want)
	}
	if n := len(column("All snaps up to date.\n", "Version")); n != 0 {
		t.Errorf("an empty result parsed as %d rows", n)
	}
}

func TestServerName(t *testing.T) {
	// A real client hello, made by this language's own TLS client.
	client, server := net.Pipe()
	go tls.Client(client, &tls.Config{ServerName: "portal.example"}).Handshake()
	server.SetReadDeadline(time.Now().Add(5 * time.Second))
	raw, name := clientHello(server)
	client.Close()
	server.Close()
	if name != "portal.example" || len(raw) < 50 {
		t.Errorf("clientHello named %q from %d bytes, want portal.example", name, len(raw))
	}
	if _, name := clientHello(strings.NewReader("GET / HTTP/1.1\r\nHost: x\r\n\r\n")); name != "" {
		t.Errorf("a plain request was read as a client hello for %q", name)
	}
	for cut := 1; cut < len(raw)-5; cut += 7 {
		serverName(raw[5 : 5+cut]) // must not panic on a short message
	}
}

func TestStretch(t *testing.T) {
	// PBKDF2-HMAC-SHA256 test vectors from RFC 7914, section 11.
	for _, c := range []struct {
		password, salt string
		rounds         int
		want           string
	}{
		{"passwd", "salt", 1, "55ac046e56e3089fec1691c22544b605f94185216dde0465e68b9d57c20dacbc49ca9cccf179b645991664b39d77ef317c71b845b1e30bd509112041d3a19783"},
		{"Password", "NaCl", 80000, "4ddcd8f60b98be21830cee5ef22701f9641a4418d04c0414aeff08876b34ab56a1d425a1225833549adb841b51c9b3176a272bdebba1d078478f62b397f33c8d"},
	} {
		if got := hex.EncodeToString(stretch([]byte(c.password), []byte(c.salt), c.rounds, 64)); got != c.want {
			t.Errorf("stretch(%q, %q, %d) = %s, want %s", c.password, c.salt, c.rounds, got, c.want)
		}
	}
}

func TestParsePkg(t *testing.T) {
	out := "Checking for upgrades (173 candidates): .......... done\n" +
		"The following 5 package(s) will be affected (of 0 checked):\n\n" +
		"New packages to be INSTALLED:\n" +
		"\tlibnghttp3: 1.9.0 [FreeBSD-ports]\n\n" +
		"Installed packages to be UPGRADED:\n" +
		"\tFreeBSD-clibs: 15.0 -> 15.0p14 [FreeBSD-base]\n" +
		"\tcurl: 8.14.1 -> 8.16.0 [FreeBSD-ports]\n\n" +
		"Installed packages to be DOWNGRADED:\n" +
		"\tsudo: 1.9.17 -> 1.9.16 [FreeBSD-ports]\n\n" +
		"Installed packages to be REINSTALLED:\n" +
		"\tpkg-2.7.5 (ABI changed)\n\n" +
		"Number of packages to be upgraded: 2\n\n606 MiB to be downloaded.\n"
	want := []model.Update{
		{Provider: "pkg", Name: "FreeBSD-clibs", Current: "15.0", Target: "15.0p14"},
		{Provider: "pkg", Name: "curl", Current: "8.14.1", Target: "8.16.0"},
	}
	if got := parsePkg(out); !reflect.DeepEqual(got, want) {
		t.Errorf("parsePkg = %+v, want %+v", got, want)
	}
	if n := len(parsePkg("Your packages are up to date.\n")); n != 0 {
		t.Errorf("an empty result parsed as %d updates", n)
	}
}

func TestFlatpakRows(t *testing.T) {
	out := "org.gtk.Gtk3theme.Materia\tx86_64\t3.22\t\t7a4e720ca105\n" +
		"org.example.App\tx86_64\tstable\t2.1.0\t0123456789ab\n" +
		"org.example.App\tx86_64\tbeta\t2.2.0\tba9876543210\n" +
		"org.example.Bare\tx86_64\tstable\n" +
		"org.example.Short\n" +
		"Looking for updates\n"
	materia, app, beta, bare := flatpakRef{"org.gtk.Gtk3theme.Materia", "x86_64", "3.22"}, flatpakRef{"org.example.App", "x86_64", "stable"}, flatpakRef{"org.example.App", "x86_64", "beta"}, flatpakRef{"org.example.Bare", "x86_64", "stable"}
	refs, called := flatpakRows(out)
	if want := []flatpakRef{materia, app, beta, bare}; !reflect.DeepEqual(refs, want) {
		t.Errorf("flatpakRows = %v, want %v", refs, want)
	}
	if want := map[flatpakRef]string{materia: "7a4e720ca105", app: "2.1.0", beta: "2.2.0", bare: ""}; !reflect.DeepEqual(called, want) {
		t.Errorf("flatpakRows = %v, want %v", called, want)
	}
}

func TestPatchLevel(t *testing.T) {
	for in, want := range map[string]string{
		"freebsd-update|amd64|14.4-RELEASE|7|0123abcd|1798761600\n": "14.4-RELEASE-p7",
		"freebsd-update|amd64|14.4-RELEASE|0|0123abcd|1798761600":   "14.4-RELEASE",
		"":                         "newest patch level",
		"cat: tag: No such file\n": "newest patch level",
	} {
		if got := patchLevel(in); got != want {
			t.Errorf("patchLevel(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBuildOverview(t *testing.T) {
	now := time.Now()
	report := func(os string, reboot bool, updates ...model.Update) *model.Report {
		return &model.Report{OS: os, Arch: "amd64", Interval: 3600, RebootRequired: reboot, Updates: updates}
	}
	devices := []Device{
		{ID: "a", Name: "alpha", LastSeen: now, Report: report("linux", false)},
		{ID: "b", Name: "bravo", LastSeen: now, Report: report("linux", true,
			model.Update{Provider: "apt", Name: "curl", Target: "2", Security: true},
			model.Update{Provider: "apt", Name: "vim", Target: "2"},
			model.Update{Provider: "container", Name: "web", Blocked: "pinned"})},
		{ID: "c", Name: "charlie", LastSeen: now.Add(-72 * time.Hour), Report: report("windows", false, model.Update{Provider: "winget", Name: "x", Target: "2"})},
		{ID: "d", Name: "delta"},
		{ID: "e", Name: "echo", Revoked: true, LastSeen: now, Report: report("linux", false, model.Update{Provider: "apt", Name: "y", Target: "2"})},
	}
	tasks := []model.Task{
		{State: "done", Created: now}, {State: "failed", Created: now}, {State: "skipped", Created: now},
		{State: "held", Created: now}, {State: "done", Created: now.Add(-9 * 24 * time.Hour)},
	}
	o := buildOverview(devices, tasks, 0, now)
	// Charlie reported three days ago and has stopped: it is counted as
	// that alone, and what its last report said is in no other count.
	want := []int{4, 2, 1, 1, 1, 1, 1, 1, 2, 1, 2, 1}
	got := []int{o.Devices, o.Reporting, o.Waiting, o.Current, o.Pending, o.Security, o.Restart, o.Silent, o.Updates, o.Done, o.Failed, o.Open}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("overview counts = %v, want %v", got, want)
	}
	if o.Reporting+o.Silent+o.Waiting != o.Devices {
		t.Errorf("reporting, stopped and waiting are %d, %d and %d of %d devices", o.Reporting, o.Silent, o.Waiting, o.Devices)
	}
	if len(o.Kinds) != 1 || o.Kinds[0] != (overviewCount{Name: "apt", Updates: 2, Devices: 1}) || len(o.Systems) != 1 || o.Systems[0].Name != "linux" {
		t.Errorf("kinds = %+v", o.Kinds)
	}
	// By what installing takes, of the same devices in the same pass: its
	// parts are the updates pending, the stopped device's left out.
	takes := 0
	for _, n := range o.Takes {
		takes += n
	}
	if takes != o.Updates || len(o.Takes) == 0 {
		t.Errorf("by what installing takes = %v, of %d updates pending", o.Takes, o.Updates)
	}
	if len(o.Most) != 1 || o.Most[0].Name != "bravo" {
		t.Errorf("most pending = %+v", o.Most)
	}
}

func TestCodeAt(t *testing.T) {
	// Test values from RFC 6238, appendix B, for the SHA-1 key, cut to the
	// six digits that apps show.
	key := []byte("12345678901234567890")
	for at, want := range map[int64]string{59: "287082", 1111111109: "081804", 1111111111: "050471", 1234567890: "005924", 2000000000: "279037"} {
		if got := codeAt(key, uint64(at/30)); got != want {
			t.Errorf("code at %d = %s, want %s", at, got, want)
		}
	}
	secret := keyText.EncodeToString(key)
	now := time.Unix(1111111111, 0)
	if codeStep(secret, "050 471", now) == 0 {
		t.Error("the right code, with a space, was refused")
	}
	if codeStep(secret, "081804", now) == 0 {
		t.Error("the code of the step before was refused")
	}
	if codeStep(secret, "005924", now) != 0 || codeStep(secret, "", now) != 0 || codeStep("not base32!", "050471", now) != 0 {
		t.Error("a wrong code, an empty code or a bad key was accepted")
	}
}

func TestPendingReport(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	rows := pendingReport([]Device{
		{Name: "zulu", LastSeen: now, Report: &model.Report{OS: "linux", Arch: "amd64", Updates: []model.Update{{Provider: "apt", Name: "curl", Current: "1", Target: "2", Security: true}}}},
		{Name: "=cmd|x", LastSeen: now, Report: &model.Report{OS: "linux", Arch: "arm64", Updates: []model.Update{{Provider: "container", Name: "+web", Blocked: "pinned"}}}},
		{Name: "gone", Revoked: true, LastSeen: now, Report: &model.Report{Updates: []model.Update{{Provider: "apt", Name: "x", Target: "2"}}}},
		{Name: "silent"},
	})
	want := [][]string{
		{"device", "system", "last report", "kind", "name", "installed", "available", "security fix", "cannot be applied because", "installing takes", "why"},
		{"'=cmd|x", "linux arm64", "2026-01-02T03:04:05Z", "container", "'+web", "", "", "", "pinned", "", ""},
		{"zulu", "linux amd64", "2026-01-02T03:04:05Z", "apt", "curl", "1", "2", "yes", "", "may need hands", "It moves to a new major version, 1 to 2, which can change how it behaves or what it needs."},
	}
	if !reflect.DeepEqual(rows, want) {
		t.Errorf("pendingReport = %q, want %q", rows, want)
	}
}

func TestZypperSecurity(t *testing.T) {
	patches := `<?xml version='1.0'?>
<stream>
<update-status version="0.6">
<update-list>
<update kind="patch" name="openSUSE-SLE-15.6-2024-2222" edition="1" arch="noarch" status="needed" category="recommended" severity="important"/>
<update kind="patch" name="openSUSE-SLE-15.6-2026-1980" edition="1" arch="noarch" status="needed" category="security" severity="important"/>
<update kind="package" name="xz" edition="2" arch="x86_64" edition-old="1"/>
</update-list>
</update-status>
</stream>`
	about := securityPatches(patches)
	if _, ok := about["openSUSE-SLE-15.6-2026-1980"]; !ok || len(about) != 1 {
		t.Errorf("securityPatches = %v", about)
	}
	info := "Information for patch openSUSE-SLE-15.6-2026-1980:\n" +
		"Summary     : Security update for cloud-init\n" +
		"Conflicts   : [28]\n" +
		"    cloud-init.s390x < 25.1.3-150400.15.7.6\n" +
		"    cloud-init.noarch < 25.1.3-150400.15.7.6\n" +
		"    srcpackage:cloud-init < 25.1.3-150400.15.7.6\n" +
		"    libpython3_6m1_0.x86_64 < 3.6.15-150300.10.100.1\n"
	want := map[string]bool{"cloud-init": true, "libpython3_6m1_0": true}
	if got := patchPackages(info); !reflect.DeepEqual(got, want) {
		t.Errorf("patchPackages = %v, want %v", got, want)
	}
}
