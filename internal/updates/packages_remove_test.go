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

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
)

// commands is a machine that writes down each command with its arguments.
type commands struct {
	ran  []string
	says func(line string) (string, error)
}

func (c *commands) Run(_ context.Context, name string, args ...string) (string, error) {
	line := strings.Join(append([]string{name}, args...), " ")
	// What dnf asks about the machine before it is run is not of interest.
	if name == "sh" && len(args) == 2 {
		return "", nil
	}
	c.ran = append(c.ran, line)
	if c.says == nil {
		return "", nil
	}
	return c.says(line)
}

func removersOver(x hostos.Executor) map[string]Remover {
	out := map[string]Remover{}
	for _, p := range []Provider{aptProvider{x: x}, dnfProvider{x}, yumProvider{x}, zypperProvider{x}, pacmanProvider{x}, apkProvider{x}, opkgProvider{x}, pkgProvider{x}, snapProvider{x}, flatpakProvider{x}, brewProvider{x}} {
		out[p.Name()] = p.(Remover)
	}
	return out
}

func TestEachPackageManagerTakesOffAndPutsBackOnePackage(t *testing.T) {
	c := &commands{}
	all := removersOver(c)
	for _, want := range []struct{ by, kind, remove, back string }{
		{"apt", "apt", "dpkg --dry-run --remove curl; dpkg --remove curl", "apt-get -y --no-remove -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold install curl"},
		{"dnf", "rpm", "rpm -e curl", "dnf -y install curl"},
		{"yum", "rpm", "rpm -e curl", "yum -y -q install curl"},
		{"zypper", "rpm", "rpm -e curl", "zypper --non-interactive install curl"},
		{"pacman", "pacman", "pacman -R --noconfirm curl", "pacman -S --noconfirm curl"},
		{"opkg", "opkg", "opkg remove curl", "opkg install curl"},
		{"snap", "snap", "snap remove curl", "snap install curl"},
	} {
		p, r := all[want.by], Removal{Kind: want.kind, Name: "curl"}
		if !p.Removes(want.kind) || p.Removes("windows") {
			t.Errorf("%s takes off the wrong kind", want.by)
		}
		c.ran = nil
		p.Remove(context.Background(), r)
		p.PutBack(context.Background(), r)
		if !slices.Equal(c.ran, append(strings.Split(want.remove, "; "), want.back)) {
			t.Errorf("%s was asked %q", want.by, c.ran)
		}
	}
}

// dpkg marks a package for removal before it finds that another needs it.
func TestAptAsksDpkgFirstWithoutChangingAnything(t *testing.T) {
	c := &commands{says: func(line string) (string, error) {
		if strings.Contains(line, "--dry-run") {
			return "dependency problems - not removing", errors.New("exit status 1")
		}
		return "", nil
	}}
	out, err := removersOver(c)["apt"].Remove(context.Background(), Removal{Kind: "apt", Name: "libjq1"})
	if err == nil || !strings.Contains(out, "not removing") {
		t.Errorf("a refusal was not passed on: %q, %v", out, err)
	}
	if !slices.Equal(c.ran, []string{"dpkg --dry-run --remove libjq1"}) {
		t.Errorf("dpkg was asked %q", c.ran)
	}
}

func TestANameThatIsNotAPackagesRunsNothing(t *testing.T) {
	c := &commands{}
	for by, p := range removersOver(c) {
		for _, bad := range []string{"", "-a", "--all", "a b", "a\nb", "a\tb", "a\x00", "lib*", "curl-", "/curl"} {
			r := Removal{Name: bad}
			if _, err := p.Remove(context.Background(), r); err == nil {
				t.Errorf("%s removed %q", by, bad)
			}
			if _, err := p.PutBack(context.Background(), r); err == nil {
				t.Errorf("%s installed %q", by, bad)
			}
		}
	}
	// A path would be a file to apt, rpm and the rest.
	if _, err := removersOver(c)["zypper"].PutBack(context.Background(), Removal{Name: "tmp/x.rpm"}); err == nil {
		t.Error("a file was installed")
	}
	if len(c.ran) != 0 {
		t.Errorf("ran %q", c.ran)
	}
}

func TestApkTakesOffThePackageAndWhatWasThereOnlyForIt(t *testing.T) {
	for _, c := range []struct {
		would string
		goes  bool
	}{
		{"(1/1) Purging curl (8.1.0-r0)\nOK: 9 MiB in 20 packages\n", true},
		{"(1/2) Purging curl (8.1.0-r0)\n(2/2) Purging libcurl (8.1.0-r0)\n", true},
		{"(1/2) Purging curl (8.1.0-r0)\n(2/2) Installing wget (1.24-r0)\n", false},
		{"(1/2) Installing wget (1.24-r0)\n(2/2) Purging curl (8.1.0-r0)\n", false},
		{"World updated, but the following packages are not removed due to:\n  curl: git\n", false},
		{"(1/1) Purging libcurl (8.1.0-r0)\n", false},
	} {
		x := &commands{says: func(string) (string, error) { return c.would, nil }}
		_, err := apkProvider{x}.Remove(context.Background(), Removal{Name: "curl"})
		want := []string{"apk del --simulate curl"}
		if c.goes {
			want = append(want, "apk del curl")
		}
		if !slices.Equal(x.ran, want) || (err == nil) != c.goes {
			t.Errorf("%q: ran %q, %v", c.would, x.ran, err)
		}
		if err != nil && !strings.Contains(err.Error(), strings.TrimSpace(c.would)) {
			t.Errorf("what apk said is lost: %v", err)
		}
	}
}

func TestFlatpakTakesOffTheOneMeantAndLeavesARuntimeInUse(t *testing.T) {
	there := "org.example.Platform\tx86_64\t24.08\t24.08.3\tabc\n" +
		"org.example.Platform\tx86_64\t23.08\t23.08.9\tdef\n" +
		"org.example.Editor\tx86_64\tstable\t2.1\tghi\n"
	apps := "org.example.Editor\torg.example.Platform/x86_64/24.08\n"
	for _, want := range []struct{ name, version, taken, says string }{
		{"org.example.Platform", "", "", "org.example.Platform/x86_64/24.08 and org.example.Platform/x86_64/23.08"},
		{"org.example.Platform", "23.08.9", "org.example.Platform/x86_64/23.08", ""},
		{"org.example.Platform", "24.08.3", "", "org.example.Editor runs on"},
		{"org.example.Platform//24.08", "", "", "org.example.Editor runs on"},
		{"org.example.Platform/x86_64/24.08", "", "", "org.example.Editor runs on"},
		{"org.example.Platform//23.08", "", "org.example.Platform/x86_64/23.08", ""},
		{"org.example.Platform/aarch64/", "", "", "is not in the system-wide installation"},
		{"org.example.Editor", "", "org.example.Editor/x86_64/stable", ""},
		{"org.example.Plat", "", "", "is not in the system-wide installation"},
	} {
		c := &commands{says: func(line string) (string, error) {
			switch {
			case strings.Contains(line, " --all "):
				return there, nil
			case strings.Contains(line, " --app "):
				return apps, nil
			}
			return "", nil
		}}
		_, err := flatpakProvider{c}.Remove(context.Background(), Removal{Kind: "flatpak", Name: want.name, Version: want.version})
		last := c.ran[len(c.ran)-1]
		if want.taken != "" {
			if err != nil || last != "flatpak uninstall --system --noninteractive -y "+want.taken {
				t.Errorf("%s %s: ran %q, %v", want.name, want.version, c.ran, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), want.says) || strings.Contains(last, "uninstall") {
			t.Errorf("%s %s: ran %q, %v", want.name, want.version, c.ran, err)
		}
	}
	c := &commands{}
	p := flatpakProvider{c}
	if !p.Removes("flatpak") || p.Removes("snap") {
		t.Error("flatpak takes off the wrong kind")
	}
	p.PutBack(context.Background(), Removal{Kind: "flatpak", Name: "org.example.Editor"})
	if !slices.Equal(c.ran, []string{"flatpak install --system --noninteractive -y org.example.Editor"}) {
		t.Errorf("to install again it ran %q", c.ran)
	}
}

func TestPkgLeavesAPackageThatAnotherNeeds(t *testing.T) {
	needed := "git\n"
	c := &commands{says: func(string) (string, error) { return needed, nil }}
	p := pkgProvider{c}
	if _, err := p.Remove(context.Background(), Removal{Name: "curl"}); err == nil || !strings.Contains(err.Error(), "git") || len(c.ran) != 1 {
		t.Errorf("ran %q, %v", c.ran, err)
	}
	needed, c.ran = "", nil
	p.Remove(context.Background(), Removal{Name: "curl"})
	p.PutBack(context.Background(), Removal{Name: "curl"})
	if want := []string{"pkg query %rn curl", "pkg -o AUTOREMOVE=false delete -y curl", "pkg install -y curl"}; !slices.Equal(c.ran, want) {
		t.Errorf("ran %q", c.ran)
	}
}

func TestBrewTellsAFormulaFromACaskAndKeepsDependencies(t *testing.T) {
	var ran [][]string
	a := &asked{says: func(args []string) (string, error) { ran = append(ran, args[1:]); return "", nil }}
	p := brewProvider{a}
	p.Remove(context.Background(), Removal{Name: "python@3.12"})
	p.PutBack(context.Background(), Removal{Name: "cask/firefox"})
	if len(ran) != 2 || !slices.Equal(ran[0][1:], []string{"brew", "uninstall", "--formula", "python@3.12"}) || !slices.Equal(ran[1][1:], []string{"brew", "install", "--cask", "firefox"}) {
		t.Fatalf("ran %q", ran)
	}
	if _, err := p.Remove(context.Background(), Removal{Name: "cask/--zap"}); err == nil || len(ran) != 2 {
		t.Error("an option was passed to brew as a cask")
	}
	if strings.Count(ran[0][0], "HOMEBREW_NO_AUTOREMOVE=1") != 2 {
		t.Error("Homebrew was not told to leave dependencies in place")
	}
}

func TestOpkgRemovingNothingIsAFailureAndRefusalsAreKept(t *testing.T) {
	c := &commands{says: func(string) (string, error) { return "No packages removed.\n", nil }}
	if _, err := (opkgProvider{c}).Remove(context.Background(), Removal{Name: "curl"}); err == nil {
		t.Error("nothing removed was taken as done")
	}
	refused := errors.New("rpm: error: Failed dependencies: curl is needed by git")
	c.says = func(string) (string, error) { return "", refused }
	if _, err := (dnfProvider{c}).Remove(context.Background(), Removal{Name: "curl"}); err != refused {
		t.Errorf("got %v", err)
	}
}
