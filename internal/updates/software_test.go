// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// softwareMachine answers by the start of a command line, and remembers each.
type softwareMachine struct {
	says  map[string]string
	fails map[string]bool
	ran   []string
}

func (m *softwareMachine) Run(_ context.Context, name string, args ...string) (string, error) {
	line := strings.Join(append([]string{name}, args...), " ")
	m.ran = append(m.ran, line)
	for start, fails := range m.fails {
		if fails && strings.HasPrefix(line, start) {
			return "refused by " + name, errors.New("exit status 1")
		}
	}
	best := ""
	for start := range m.says {
		if strings.HasPrefix(line, start) && len(start) > len(best) {
			best = start
		}
	}
	return m.says[best], nil
}

// softwareLists answers one list of installed software after the other.
func softwareLists(all ...[]model.Package) func(context.Context) []model.Package {
	return func(context.Context) []model.Package {
		out := all[0]
		if len(all) > 1 {
			all = all[1:]
		}
		return out
	}
}

func TestSoftwareStep(t *testing.T) {
	old := []model.Package{{Kind: "apt", Name: "curl", Version: "8.5.0-2"}}
	older := []model.Package{{Kind: "apt", Name: "curl", Version: "8.5.0-1"}}
	other := []model.Package{{Kind: "apt", Name: "zsh", Version: "5.9"}}
	both := append(slices.Clone(old), other...)
	madison := "apt-cache madison curl"
	table := " curl | 8.5.0-2 | http://archive.example.com noble/main amd64 Packages\n curl | 8.5.0-1 | http://archive.example.com noble/main amd64 Packages\n"
	for _, c := range []struct {
		what    string
		step    model.Step
		lists   [][]model.Package
		fails   string
		status  string
		item    string
		ran     string
		changed bool
	}{
		{what: "uninstalled", step: model.Step{Kind: "uninstall", Source: "apt", Package: "curl"}, lists: [][]model.Package{both, other}, status: "ok", item: "removed", ran: "dpkg --remove curl"},
		{what: "still needed", step: model.Step{Kind: "uninstall", Source: "apt", Package: "curl"}, lists: [][]model.Package{both}, fails: "dpkg --dry-run", status: "failed", item: "failed", ran: "dpkg --dry-run --remove curl"},
		{what: "not there", step: model.Step{Kind: "uninstall", Source: "apt", Package: "curl"}, lists: [][]model.Package{other}, status: "failed"},
		{what: "installed", step: model.Step{Kind: "install", Source: "apt", Package: "curl", Version: "8.5.0-1"}, lists: [][]model.Package{other, older}, status: "ok", item: "installed", ran: "apt-get -y --no-remove -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold install curl=8.5.0-1"},
		{what: "the tool's word is not taken", step: model.Step{Kind: "install", Source: "apt", Package: "curl"}, lists: [][]model.Package{other}, status: "failed", item: "failed"},
		{what: "there already", step: model.Step{Kind: "install", Source: "apt", Package: "curl"}, lists: [][]model.Package{old}, status: "ok"},
		{what: "to the one before", step: model.Step{Kind: "rollback", Source: "apt", Package: "curl"}, lists: [][]model.Package{old, older}, status: "ok", item: "installed", ran: "apt-get -y --no-remove --allow-downgrades -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold install curl=8.5.0-1"},
		{what: "nothing to list", step: model.Step{Kind: "uninstall", Source: "apt", Package: "curl"}, lists: [][]model.Package{nil}, status: "failed"},
		{what: "a kernel", step: model.Step{Kind: "uninstall", Source: "apt", Package: "linux-image-6.8.0-45-generic"}, status: "refused"},
		{what: "the package manager", step: model.Step{Kind: "rollback", Source: "apt", Package: "apt"}, status: "refused"},
		{what: "the base", step: model.Step{Kind: "uninstall", Source: "apt", Package: "libc6:amd64"}, status: "refused"},
		{what: "itself", step: model.Step{Kind: "install", Source: "apt", Package: "patchbreech-agent"}, status: "refused"},
		{what: "an option as a name", step: model.Step{Kind: "uninstall", Source: "apt", Package: "--purge"}, status: "refused"},
		{what: "no such source", step: model.Step{Kind: "uninstall", Source: "brew", Package: "curl"}, status: "refused"},
	} {
		m := &softwareMachine{says: map[string]string{madison: table, "dpkg-query": "8.5.0-2"}, fails: map[string]bool{}}
		if c.fails != "" {
			m.fails[c.fails] = true
		}
		// dpkg says that 8.5.0-1 is older than 8.5.0-2.
		m.fails["dpkg --compare-versions 8.5.0-2"] = true
		h := Host{List: []Provider{aptProvider{x: m}}}
		if c.lists == nil {
			c.lists = [][]model.Package{old}
		}
		h.Software = softwareLists(c.lists...)
		status, items, output := softwareStep(context.Background(), c.step, h)
		if status != c.status {
			t.Errorf("%s: status %q, want %q: %s", c.what, status, c.status, output)
		}
		if c.item == "" && len(items) != 0 || c.item != "" && (len(items) != 1 || items[0].Status != c.item) {
			t.Errorf("%s: items %+v, want %q", c.what, items, c.item)
		}
		if c.ran != "" && !slices.Contains(m.ran, c.ran) {
			t.Errorf("%s: did not run %q: %q", c.what, c.ran, m.ran)
		}
		if c.status == "refused" && len(m.ran) != 0 {
			t.Errorf("%s: a refusal ran %q", c.what, m.ran)
		}
	}
}

func TestSoftwareNeedsThePermission(t *testing.T) {
	task := model.Task{Steps: []model.Step{{Kind: "uninstall", Source: "apt", Package: "curl"}}}
	state, results := RunTask(context.Background(), task, model.Caps{Root: true, Scripts: true, Reboot: true}, Host{})
	if state != "failed" || len(results) != 1 || results[0].Status != "refused" || !strings.Contains(results[0].Output, "--allow-software") {
		t.Errorf("%s %+v", state, results)
	}
}

func TestDowngrades(t *testing.T) {
	commit, parent := strings.Repeat("a", 64), strings.Repeat("b", 64)
	for _, c := range []struct {
		what string
		by   func(*softwareMachine) downgrader
		r    Removal
		says map[string]string
		ran  string
		no   string
	}{
		{what: "dnf to the one before", by: func(m *softwareMachine) downgrader { return dnfProvider{m} }, r: Removal{Name: "curl"}, ran: "-y downgrade curl"},
		{what: "yum to a named one", by: func(m *softwareMachine) downgrader { return yumProvider{m} }, r: Removal{Name: "curl", Version: "7.29.0-59"}, ran: "yum -y -q downgrade curl-7.29.0-59"},
		{what: "zypper", by: func(m *softwareMachine) downgrader { return zypperProvider{m} }, r: Removal{Name: "curl", Version: "8.0.1"}, ran: "zypper --non-interactive install --oldpackage curl=8.0.1"},
		{what: "zypper with no version", by: func(m *softwareMachine) downgrader { return zypperProvider{m} }, r: Removal{Name: "curl"}, no: "name the version"},
		{what: "apk that would take another off", by: func(m *softwareMachine) downgrader { return apkProvider{m} }, r: Removal{Name: "curl", Version: "8.0-r0"}, says: map[string]string{"apk add --simulate": "(1/2) Purging libfoo (1.0-r0)\n(2/2) Downgrading curl (8.1-r0 -> 8.0-r0)\n"}, no: "libfoo"},
		{what: "pacman from its cache", by: func(m *softwareMachine) downgrader { return pacmanProvider{m} }, r: Removal{Name: "curl"},
			says: map[string]string{"ls": "curl-8.0.0-1-x86_64.pkg.tar.zst\ncurl-8.0.0-1-x86_64.pkg.tar.zst.sig\ncurl-8.1.0-1-x86_64.pkg.tar.zst\nlibcurl-compat-8.0.0-1-x86_64.pkg.tar.zst\n", "pacman -Q": "curl 8.1.0-1", "vercmp 8.0.0-1": "-1"},
			ran:  "pacman -U --noconfirm /var/cache/pacman/pkg/curl-8.0.0-1-x86_64.pkg.tar.zst"},
		{what: "pacman with nothing kept", by: func(m *softwareMachine) downgrader { return pacmanProvider{m} }, r: Removal{Name: "curl", Version: "1-1"}, no: "cache"},
		{what: "snap", by: func(m *softwareMachine) downgrader { return snapProvider{m} }, r: Removal{Name: "hello"}, ran: "snap revert hello"},
		{what: "snap with a version", by: func(m *softwareMachine) downgrader { return snapProvider{m} }, r: Removal{Name: "hello", Version: "2"}, no: "cannot be told a version"},
		{what: "flatpak", by: func(m *softwareMachine) downgrader { return flatpakProvider{m} }, r: Removal{Name: "org.example.App"},
			says: map[string]string{"flatpak info --system --show-origin": "flathub\n", "flatpak info --system --show-commit": commit + "\n", "flatpak remote-info": parent + "\n"},
			ran:  "flatpak update --system --noninteractive -y --commit=" + parent + " org.example.App"},
		{what: "pkg", by: func(*softwareMachine) downgrader { return pkgProvider{} }, r: Removal{Name: "curl"}, no: "cannot"},
	} {
		m := &softwareMachine{says: c.says}
		_, err := c.by(m).Downgrade(context.Background(), c.r)
		switch {
		case c.no != "":
			if err == nil || !strings.Contains(err.Error(), c.no) {
				t.Errorf("%s: %v, want %q in it", c.what, err, c.no)
			}
		case err != nil || !slices.ContainsFunc(m.ran, func(line string) bool { return strings.HasSuffix(line, c.ran) }):
			t.Errorf("%s: %v, ran %q", c.what, err, m.ran)
		}
	}
}

func TestSameVersion(t *testing.T) {
	for _, c := range []struct {
		asked, shown string
		same         bool
	}{{"2.0", "2.0-3", true}, {"1:2.0-3", "2.0-3", true}, {"25.01", "25.01.00", true}, {"2.0", "2.1-1", false}, {"2", "20", false}} {
		if sameVersion(c.asked, c.shown) != c.same {
			t.Errorf("%s and %s", c.asked, c.shown)
		}
	}
}
