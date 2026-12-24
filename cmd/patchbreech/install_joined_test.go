// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// A child writes a line to standard output and a line to standard error
// by turns, three hundred of each with no pause between, and ends with an
// error. Run with its outputs joined, what it printed is in the order it
// was written, every time. Run the other way, through a pipe for each
// output, the order often breaks; how often is said and not asserted,
// because it breaks by chance and a run in which it happens to hold would
// fail the test for nothing.
func TestJoinedOutputsKeepTheOrderTheyWereWrittenIn(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("needs sh")
	}
	const turns = 300
	child := fmt.Sprintf(`i=0; while [ $i -lt %d ]; do echo "out $i"; echo "err $i" >&2; i=$((i+1)); done; exit 3`, turns)
	var want strings.Builder
	for i := 0; i < turns; i++ {
		fmt.Fprintf(&want, "out %d\nerr %d\n", i, i)
	}
	broke := 0
	for try := 0; try < 20; try++ {
		out, printed, err := hostos.Local{}.RunPrinted(joined(context.Background()), "sh", "-c", child)
		if printed != want.String() || out != want.String() {
			t.Fatalf("try %d: joined, the order broke:\n%s", try, text.Clip(printed, 400))
		}
		if exitCode(err) != 3 || err.Error() != "sh: exit status 3" {
			t.Fatalf("try %d: the error reads %v", try, err)
		}
		var ran *hostos.RanError
		if !errors.As(err, &ran) || ran.Printed != want.String() || ran.How != "sh: exit status 3" {
			t.Fatalf("try %d: the error does not carry what was printed", try)
		}
		if _, apart, _ := (hostos.Local{}).RunPrinted(context.Background(), "sh", "-c", child); apart != want.String() {
			broke++
		}
	}
	t.Logf("through a pipe for each output the order broke in %d of 20 runs", broke)

	// A command that works hands back what it printed in the same way, and
	// one run apart still has its standard output alone.
	out, printed, err := hostos.Local{}.RunPrinted(joined(context.Background()), "sh", "-c", "echo one; echo two >&2; echo three")
	if err != nil || out != "one\ntwo\nthree\n" || printed != out {
		t.Errorf("joined and working: %q, %q, %v", out, printed, err)
	}
	if out, err := (hostos.Local{}).Run(context.Background(), "sh", "-c", "echo one; echo two >&2"); err != nil || out != "one\n" {
		t.Errorf("apart: %q, %v", out, err)
	}
	if out, err := (hostos.Local{}).Run(unjoined(joined(context.Background())), "sh", "-c", "echo one; echo two >&2"); err != nil || out != "one\n" {
		t.Errorf("joined and then apart again: %q, %v", out, err)
	}
}

// joinRecorder answers every command with nothing, or with what a test gives
// for a command that begins so, and writes down each with whether it was
// run with its outputs joined.
type joinRecorder struct {
	answers map[string]string
	ran     []string
	joined  []bool
}

func (r *joinRecorder) Run(ctx context.Context, name string, args ...string) (string, error) {
	line := strings.TrimSpace(name + " " + strings.Join(args, " "))
	r.ran, r.joined = append(r.ran, line), append(r.joined, hostos.IsJoined(ctx))
	for start, answer := range r.answers {
		if strings.HasPrefix(line, start) {
			return answer, nil
		}
	}
	return "", nil
}

// Every kind that installs by running a program runs that program with its
// outputs joined, and nothing else it runs on the way: what it asks first,
// and reads the answer of, keeps its outputs apart. On this machine winget
// has no path, so its command is its arguments alone.
func TestEveryKindInstallsWithItsOutputsJoined(t *testing.T) {
	one := []model.Update{{Name: "a-package", Current: "1", Target: "2"}}
	for _, c := range []struct {
		kind    string
		install string // what the installing command has in it
		answers map[string]string
		apply   func(x hostos.Executor) error
	}{
		{"apt", " install --only-upgrade a-package", nil, func(x hostos.Executor) error {
			return aptProvider{x, "http://gateway.example:8481"}.Apply(context.Background(), one)
		}},
		{"dnf", "dnf -y upgrade a-package", nil, func(x hostos.Executor) error { return dnfProvider{x}.Apply(context.Background(), one) }},
		{"dnf on a held Amazon Linux", "dnf -y upgrade a-package --releasever=latest", map[string]string{"sh -c": "held\n"}, func(x hostos.Executor) error { return dnfProvider{x}.Apply(context.Background(), one) }},
		{"yum", "yum -y ", nil, func(x hostos.Executor) error { return yumProvider{x}.Apply(context.Background(), one) }},
		{"zypper", "zypper --non-interactive update a-package", nil, func(x hostos.Executor) error { return zypperProvider{x}.Apply(context.Background(), one) }},
		{"pacman", "sh -c " + pacmanUpgrade, nil, func(x hostos.Executor) error { return pacmanProvider{x}.Apply(context.Background(), one) }},
		{"apk", "apk add ", nil, func(x hostos.Executor) error { return apkProvider{x}.Apply(context.Background(), one) }},
		{"opkg", "opkg upgrade a-package", nil, func(x hostos.Executor) error { return opkgProvider{x}.Apply(context.Background(), one) }},
		{"pkg", "pkg upgrade -y ", nil, func(x hostos.Executor) error { return pkgProvider{x}.Apply(context.Background(), one) }},
		{"freebsd-update", "freebsd-update --not-running-from-cron install", nil, func(x hostos.Executor) error { return freebsdUpdateProvider{x}.Apply(context.Background(), one) }},
		{"snap", "snap refresh a-package", nil, func(x hostos.Executor) error { return snapProvider{x}.Apply(context.Background(), one) }},
		{"flatpak", "flatpak update --system ", map[string]string{"flatpak list": "org.example.App\tx86_64\tstable\t1\tb9c44178a07e\n"}, func(x hostos.Executor) error {
			return flatpakProvider{x}.Apply(context.Background(), []model.Update{{Name: "org.example.App"}})
		}},
		{"softwareupdate", "softwareupdate --install a-package", nil, func(x hostos.Executor) error { return softwareUpdateProvider{x}.Apply(context.Background(), one) }},
		{"brew", " brew upgrade --formula a-package", nil, func(x hostos.Executor) error { return brewProvider{x}.Apply(context.Background(), one) }},
		{"Windows Update", "powershell -NoProfile ", nil, func(x hostos.Executor) error { return winUpdateProvider{x: x}.Apply(context.Background(), one) }},
		{"winget", "upgrade --id a-package ", nil, func(x hostos.Executor) error {
			return wingetProvider{x, "http://gateway.example:8481"}.Apply(context.Background(), one)
		}},
	} {
		r := &joinRecorder{answers: c.answers}
		if err := c.apply(r); err != nil {
			t.Errorf("%s: %v", c.kind, err)
			continue
		}
		installs := 0
		for i, line := range r.ran {
			is := strings.Contains(line, c.install)
			if is {
				installs++
			}
			if r.joined[i] != is {
				t.Errorf("%s: %q was run with its outputs joined: %v", c.kind, line, r.joined[i])
			}
		}
		if installs != 1 {
			t.Errorf("%s: %d commands that install among %q", c.kind, installs, r.ran)
		}
	}
}

// Over SSH the far shell joins the outputs, after the command's words and
// outside every quote. The line made for the far side is given here to a
// real shell, as the far side would run it: a word with both kinds of
// quote, a dollar sign, a backslash and spaces arrives as it was given,
// joined or not, and joined, what the command writes to standard error
// comes back on standard output, in its place.
func TestTheFarShellJoinsWithoutTouchingTheCommandsWords(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("needs sh")
	}
	const word = `it's "quoted" $HOME \ $(id) and  two spaces; echo more`
	for _, sudo := range []bool{false} {
		s := SSH{Target{Name: "web-01", SSH: "admin@192.0.2.1", Sudo: sudo}}
		plain, together := s.far(context.Background(), "printf", "%s\n", word), s.far(joined(context.Background()), "printf", "%s\n", word)
		if together != plain+" 2>&1" || plain != s.command("printf", "%s\n", word) {
			t.Errorf("the far line is %q joined and %q apart", together, plain)
		}
		for _, line := range []string{plain, together} {
			out, err := exec.Command("sh", "-c", line).Output()
			if err != nil || string(out) != word+"\n" {
				t.Errorf("%q gave %q, %v", line, out, err)
			}
		}
		both := s.far(joined(context.Background()), "sh", "-c", `echo "to $1"; echo 'to error' >&2; echo after`, "sh", "output")
		out, err := exec.Command("sh", "-c", both).Output()
		if err != nil || string(out) != "to output\nto error\nafter\n" {
			t.Errorf("joined on the far side: %q, %v", out, err)
		}
	}
	// With sudo the joining still stands last, after the quoted words.
	withSudo := SSH{Target{Name: "web-01", SSH: "admin@192.0.2.1", Sudo: true}}.far(joined(context.Background()), "apt-get", "-y", "install", word)
	if !strings.HasPrefix(withSudo, "sudo -n env ") || !strings.HasSuffix(withSudo, quote(word)+" 2>&1") {
		t.Errorf("with sudo the far line is %q", withSudo)
	}
}
