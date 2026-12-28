// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"reflect"
	"testing"
	"time"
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
