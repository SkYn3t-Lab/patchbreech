// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"fmt"
	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A command that fails reads as it always did, the command, how it ended
// and the first line of its standard error, and its exit status is still
// found; and it brings what it printed on both streams, as they arrived.
// The command line itself, where a secret can stand, is in neither.
func TestAFailedCommandBringsWhatItPrinted(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs sh")
	}
	_, err := hostos.Local{}.Run(context.Background(), "sh", "-c", "echo one; sleep 0.2; echo two >&2; echo more >&2; sleep 0.2; echo three; exit 3 # password=made-up")
	if err == nil || err.Error() != "sh: exit status 3: two" {
		t.Fatalf("the error reads %v", err)
	}
	if exitCode(err) != 3 {
		t.Errorf("the exit status is read as %d", exitCode(err))
	}
	var ran *hostos.RanError
	if !errors.As(err, &ran) {
		t.Fatal("the error does not carry what was printed")
	}
	if ran.Printed != "one\ntwo\nmore\nthree\n" || ran.How != "sh: exit status 3" {
		t.Errorf("printed %q, ended %q", ran.Printed, ran.How)
	}
	if out, err := (hostos.Local{}).Run(context.Background(), "sh", "-c", "echo fine; echo noted >&2"); err != nil || out != "fine\n" {
		t.Errorf("a command that worked gave %q and %v", out, err)
	}
}

// What a terminal would not show is taken out for every kind: codes for
// color and the cursor, all of a redrawn line but what stayed, and empty
// lines.
func TestWhatATerminalWouldNotShowIsTakenOut(t *testing.T) {
	printed := "\x1b[32mResolving\x1b[0m\r\n\n 10%\r 50%\r100% done\n\x1b[?25l\x1b]0;a title\x07   \nError: \x1b[1;31mno space left\x1b[0m  \n"
	got := cleanPrinted("dnf", printed)
	if want := []string{"Resolving", "100% done", "Error: no space left"}; strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("kept %q, want %q", got, want)
	}
}

// apt's lines of routine go, by what apt really printed (see aptPrinted),
// and everything dpkg and the script said stays, to the line apt ends with.
func TestAptsRoutineLinesAreTakenOut(t *testing.T) {
	got := cleanPrinted("apt", aptPrinted(t))
	want := []string{
		"Preparing to unpack .../patchbreech-test-broken_2.0_all.deb ...",
		"Unpacking patchbreech-test-broken (2.0) over (1.0) ...",
		"Preparing to unpack .../patchbreech-test-good_2.0_all.deb ...",
		"Unpacking patchbreech-test-good (2.0) over (1.0) ...",
		"Setting up patchbreech-test-broken (2.0) ...",
		"patchbreech-test: this install script fails on purpose",
		"dpkg: error processing package patchbreech-test-broken (--configure):",
		" installed patchbreech-test-broken package post-installation script subprocess returned error exit status 1",
		"Setting up patchbreech-test-good (2.0) ...",
		"Errors were encountered while processing:",
		" patchbreech-test-broken",
		"E: Sub-process /usr/bin/dpkg returned an error code (1)",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("kept:\n%s", strings.Join(got, "\n"))
	}
}

// testdata/apt-failed-pre-debian13.txt and apt-failed-post-debian13.txt
// are what apt printed on a Debian 13 machine, both streams, for an upgrade
// of two packages in which one package's script ended with an error,
// before its files were put on and after. This apt prints its count, what
// it fetches and a line of another program, and redraws its reading of
// the database on one line; all of that goes. A script that fails before
// the files are put on is reported by the package's file, not its name,
// and its words are found all the same.
func TestAptOnDebian13(t *testing.T) {
	pre, err := os.ReadFile("testdata/apt-failed-pre-debian13.txt")
	if err != nil {
		t.Fatal(err)
	}
	got := cleanPrinted("apt", string(pre))
	want := []string{
		"Preparing to unpack .../patchbreech-test-broken-pre_2.0_all.deb ...",
		"patchbreech-test-broken-pre 2.0: the preinst script wrote this to standard output",
		"patchbreech-test-broken-pre 2.0: the preinst script wrote this to standard error",
		"dpkg: error processing archive /var/tmp/pb-work-apt/repo/./patchbreech-test-broken-pre_2.0_all.deb (--unpack):",
		" new patchbreech-test-broken-pre package pre-installation script subprocess returned error exit status 1",
		"Preparing to unpack .../patchbreech-test-good-pre_2.0_all.deb ...",
		"Unpacking patchbreech-test-good-pre (2.0) over (1.0) ...",
		"Errors were encountered while processing:",
		" /var/tmp/pb-work-apt/repo/./patchbreech-test-broken-pre_2.0_all.deb",
		"E: Sub-process /usr/bin/dpkg returned an error code (1)",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("kept:\n%s", strings.Join(got, "\n"))
	}
	apt, printed := aptProvider{}, strings.Join(got, "\n")
	if said := apt.WordsFor(printed, "patchbreech-test-broken-pre"); said != want[1]+"; "+want[2]+"; pre-installation script subprocess returned error exit status 1" {
		t.Errorf("of the one whose script failed first: %q", said)
	}
	for _, other := range []string{"patchbreech-test-good-pre", "patchbreech-test-broken", "patchbreech-test"} {
		if said := apt.WordsFor(printed, other); said != "" {
			t.Errorf("of %s: %q", other, said)
		}
	}

	post, err := os.ReadFile("testdata/apt-failed-post-debian13.txt")
	if err != nil {
		t.Fatal(err)
	}
	got = cleanPrinted("apt", string(post))
	if got[0] != "Preparing to unpack .../patchbreech-test-broken-post_2.0_all.deb ..." || len(got) != 13 || got[12] != "E: Sub-process /usr/bin/dpkg returned an error code (1)" || strings.Contains(strings.Join(got, "\n"), "\r") {
		t.Errorf("of the other capture %d lines are kept:\n%s", len(got), strings.Join(got, "\n"))
	}
	const words = "patchbreech-test-broken-post 2.0: the postinst script wrote this to standard output; patchbreech-test-broken-post 2.0: the postinst script wrote this to standard error; post-installation script subprocess returned error exit status 1"
	if said := apt.WordsFor(strings.Join(got, "\n"), "patchbreech-test-broken-post"); said != words {
		t.Errorf("of the one whose script failed afterward: %q", said)
	}
}

// testdata/winget-upgrade-1.28.txt is what winget 1.28.240 printed for a
// listing, with the spinner and the bar it draws while it fetches its
// source. None of the drawing is left, and the table is.
func TestWingetsDrawingIsTakenOut(t *testing.T) {
	raw, err := os.ReadFile("testdata/winget-upgrade-1.28.txt")
	if err != nil {
		t.Fatal(err)
	}
	got := cleanPrinted("winget", string(raw))
	all := strings.Join(got, "\n")
	if strings.ContainsAny(all, "\r█▒") || strings.Contains(all, " MB / ") {
		t.Errorf("drawing was kept:\n%s", all)
	}
	if len(got) == 0 || !strings.HasPrefix(got[0], "Name") || !strings.Contains(got[len(got)-1], "upgrades available") {
		t.Errorf("the table was not kept whole:\n%s", all)
	}
	// A bar that ended its line would be a line of its own.
	if got := cleanPrinted("winget", "  ███▒▒  1024 KB / 3.59 MB\n  █████  100%\n   - \nInstaller failed with exit code: 1603\n"); len(got) != 1 || got[0] != "Installer failed with exit code: 1603" {
		t.Errorf("kept %q", got)
	}
}

// Nothing that looks like a secret rides along: the rule the log has, and
// whatever an address has before its at sign.
func TestSecretsDoNotRideAlongInWhatWasPrinted(t *testing.T) {
	printed := "Err:1 http://fetcher:made-up-word@proxy.example:3128/ubuntu noble InRelease\n" +
		"  Could not connect to https://only-a-token@repo.example/x\n" +
		"curl: Authorization: Bearer made-up-bearer\nconfig: api_key = made-up-key, password=made-up-pass\n"
	failed := &hostos.RanError{Err: errors.New("apt-get: exit status 100: Err:1 http://fetcher:made-up-word@proxy.example:3128/ubuntu"), How: "apt-get: exit status 100", Printed: printed}
	for _, detail := range []string{
		installDetail(aptProvider{}, "curl", "", failed),
		installDetail(aptProvider{}, "curl", "", &hostos.RanError{Err: failed.Err, How: failed.How, Printed: ""}),
		installDetail(aptProvider{}, "curl", "", failed.Err),
	} {
		for _, secret := range []string{"made-up", "fetcher", "only-a-token"} {
			if strings.Contains(detail, secret) {
				t.Errorf("%q is in the detail: %s", secret, detail)
			}
		}
		if !strings.Contains(detail, "proxy.example:3128") {
			t.Errorf("the address itself went too: %s", detail)
		}
	}
}

// kindWithoutRules is a kind of update with no rules of its own.
type kindWithoutRules struct{ pretendKind }

func (kindWithoutRules) Name() string { return "pacman" }

// A reason stays within an item's limit and keeps the end of what was
// printed, cut where a line begins; an error that is no command that ran
// reads as before.
func TestAReasonKeepsTheEndWithinTheLimit(t *testing.T) {
	var printed strings.Builder
	for i := 0; i < 60; i++ {
		fmt.Fprintf(&printed, "(%d/60) upgrading a-package-%d\n", i, i)
	}
	printed.WriteString("error: could not commit transaction\nerror: failed to commit transaction (conflicting files)\nErrors occurred, no packages were upgraded.\n")
	failed := &hostos.RanError{Err: errors.New("pacman: exit status 1: error: could not commit transaction"), How: "pacman: exit status 1", Printed: printed.String()}
	detail := installDetail(kindWithoutRules{}, "a-package-3", "This update is no longer listed, and that does not show it is installed", failed)
	if len(detail) > detailMost || len(detail) < detailMost-60 {
		t.Errorf("the detail has %d characters: %s", len(detail), detail)
	}
	if !strings.HasPrefix(detail, "This update is no longer listed, and that does not show it is installed. The install said: pacman: exit status 1. It printed, at the end: ... (") {
		t.Errorf("the detail begins wrongly: %s", detail)
	}
	if !strings.HasSuffix(detail, "error: could not commit transaction | error: failed to commit transaction (conflicting files) | Errors occurred, no packages were upgraded.") {
		t.Errorf("the detail lost the end: %s", detail)
	}
	if got := installDetail(kindWithoutRules{}, "x", "found this", errors.New("no such engine")); got != "found this. The install said: no such engine" {
		t.Errorf("a plain error reads %q", got)
	}
	// A short output is given whole.
	short := &hostos.RanError{Err: errors.New("pacman: exit status 1"), How: "pacman: exit status 1", Printed: "error: target not found: x\n"}
	if got := installDetail(kindWithoutRules{}, "x", "", short); got != "The install said: pacman: exit status 1. It printed, at the end: error: target not found: x" {
		t.Errorf("a short output reads %q", got)
	}
}

// Through a whole step: an update still listed after a command that failed
// is failed with the end of what the command printed, and one no longer
// listed that nobody vouches for is unconfirmed with the same.
func TestAStepRecordsWhatTheInstallPrinted(t *testing.T) {
	pending, n := tenUpdates(), 0
	failed := &hostos.RanError{Err: errors.New("pacman: exit status 1: warning: something else"), How: "pacman: exit status 1", Printed: "warning: something else\nerror: failed to commit transaction (invalid or corrupted package)\n"}
	k := kindWithoutRules{pretendKind{pending: &pending, after: pending[:1], installs: &n, installed: failed}}
	items, _ := runApply(k)
	got, by := states(items)
	const said = "The install said: pacman: exit status 1. It printed, at the end: warning: something else | error: failed to commit transaction (invalid or corrupted package)"
	if got["failed"] != 1 || got[Unconfirmed] != 9 || by["pkg-a"].Detail != said {
		t.Errorf("states %v, pkg-a %q", got, by["pkg-a"].Detail)
	}
	if d := by["pkg-b"].Detail; d != "This update is no longer listed, and that does not show it is installed. "+said {
		t.Errorf("pkg-b %q", d)
	}
}

// The step's own output holds the whole end of what a failed install
// printed, cleaned, once for the command however many updates it was asked
// for, and with nothing that looks like a secret. Tried again and again, it
// stays within what a portal keeps, and what is kept is the end.
func TestAStepsOutputHoldsWhatTheInstallPrintedOnce(t *testing.T) {
	var printed strings.Builder
	printed.WriteString("\x1b[1mfetching\x1b[0m from http://fetcher:made-up-word@proxy.example:3128/core\n")
	for i := 0; i < 40; i++ {
		fmt.Fprintf(&printed, "(%d/40) upgrading a-package-%d\n", i, i)
	}
	printed.WriteString("error: failed to commit transaction, token=made-up-token\n")
	failed := &hostos.RanError{Err: errors.New("pacman: exit status 1"), How: "pacman: exit status 1", Printed: printed.String()}
	pending, n := tenUpdates(), 0
	_, output := runApply(kindWithoutRules{pretendKind{pending: &pending, after: pending, installs: &n, installed: failed}})
	if strings.Count(output, "pacman: the install failed (pacman: exit status 1). It printed, at the end:\n") != 1 || strings.Count(output, "(7/40) upgrading a-package-7\n") != 1 {
		t.Errorf("the output does not hold it once:\n%s", output)
	}
	if !strings.Contains(output, "fetching from http://[hidden]@proxy.example:3128/core\n") || !strings.HasSuffix(output, "error: failed to commit transaction, token=[hidden]\n") {
		t.Errorf("the output is not cleaned as a reason is:\n%s", output)
	}
	if strings.Contains(output, "made-up") || strings.Contains(output, "fetcher") || strings.Contains(output, "\x1b") {
		t.Errorf("a secret or a code is in the output:\n%s", output)
	}

	// Three tries of an install that prints more than is kept.
	long := &hostos.RanError{Err: errors.New("pacman: exit status 1"), How: "pacman: exit status 1", Printed: strings.Repeat("a line that an installer printed\n", 300) + "the last line\n"}
	pending, n = tenUpdates(), 0
	k := kindWithoutRules{pretendKind{pending: &pending, after: pending, installs: &n, installed: long}}
	_, output, _ = applyStep(context.Background(), model.Selection{Mode: "all"}, 2, 0, Host{List: []Provider{k}})
	if n != 3 || len(output) > outputMost || !strings.HasPrefix(output, "[earlier output cut]\n") || !strings.HasSuffix(output, "the last line\n") {
		t.Errorf("after %d tries the output has %d characters, from %q to %q", n, len(output), text.Clip(output, 40), output[max(0, len(output)-30):])
	}
}

// dnfMachine answers dnf's upgrade with what a machine printed and how it
// ended, and says nothing to the question asked before it.
type dnfMachine struct {
	printed string
	status  int
	ran     []string
}

func (m *dnfMachine) Run(ctx context.Context, name string, args ...string) (string, error) {
	out, _, err := m.RunPrinted(ctx, name, args...)
	return out, err
}

func (m *dnfMachine) RunPrinted(_ context.Context, name string, args ...string) (string, string, error) {
	if name != "dnf" {
		return "", "", nil
	}
	m.ran = append(m.ran, strings.Join(args, " "))
	if m.status != 0 {
		how := fmt.Sprintf("dnf: exit status %d", m.status)
		return "", m.printed, &hostos.RanError{Err: errors.New(how + ": " + text.FirstLine(m.printed)), How: how, Printed: m.printed}
	}
	return "", m.printed, nil
}

// dnfKind installs as dnf does, on a dnfMachine, and scans as a test says.
type dnfKind struct {
	pretendKind
	dnf dnfProvider
}

func (dnfKind) Name() string { return "dnf" }

func (k dnfKind) ApplyPrinted(ctx context.Context, u []model.Update) (string, error) {
	*k.installs++
	return k.dnf.ApplyPrinted(ctx, u)
}

func (k dnfKind) Remarks(printed string, asked []model.Update) map[string]string {
	return k.dnf.Remarks(printed, asked)
}

func (k dnfKind) WordsFor(printed, name string) string { return k.dnf.WordsFor(printed, name) }

func dnfCase(t *testing.T, which string, status int, after ...int) ([]model.ItemResult, string, *dnfMachine) {
	t.Helper()
	raw, err := os.ReadFile("testdata/dnf-failed-" + which + ".txt")
	if err != nil {
		t.Fatal(err)
	}
	pending := []model.Update{
		{Provider: "dnf", Name: "patchbreech-test-good-" + which + "-loud.noarch", Current: "1.0-1", Target: "2.0-1"},
		{Provider: "dnf", Name: "patchbreech-test-broken-" + which + "-loud.noarch", Current: "1.0-1", Target: "2.0-1"},
	}
	var still []model.Update
	for _, i := range after {
		still = append(still, pending[i])
	}
	m, n := &dnfMachine{printed: string(raw), status: status}, 0
	items, output := runApply(dnfKind{pretendKind{pending: &pending, after: still, installs: &n}, dnfProvider{m}})
	return items, output, m
}

// testdata/dnf-failed-post.txt is what dnf printed on a Rocky Linux 9
// machine, both streams, for an upgrade of two packages in which one
// package's script that runs after its files are put on ended with an
// error. dnf ended with status 0 and rpm had both at the new version. Both
// are installed, the step is not one to look at, and the one whose script
// failed has what the script printed, rpm's line and dnf's beside it and
// in the step's output. dnf is not asked to be quiet: then it prints none
// of the script's words.
func TestAnInstalledUpdateCarriesWhatItsScriptReported(t *testing.T) {
	items, output, m := dnfCase(t, "post", 0)
	got, by := states(items)
	const words = "patchbreech-test-broken-post-loud 2.0: the post script wrote this to standard output; patchbreech-test-broken-post-loud 2.0: the post script wrote this to standard error; warning: %post(patchbreech-test-broken-post-loud-2.0-1.noarch) scriptlet failed, exit status 1; Error in POSTIN scriptlet in rpm package patchbreech-test-broken-post-loud"
	if got["installed"] != 2 || unsure(items) {
		t.Fatalf("states %v", got)
	}
	if d := by["patchbreech-test-broken-post-loud.noarch"].Detail; d != "Installed. Its install script reported an error: "+words {
		t.Errorf("the broken one carries %q", d)
	}
	if d := by["patchbreech-test-good-post-loud.noarch"].Detail; d != "" {
		t.Errorf("the good one carries %q", d)
	}
	if output != "dnf: patchbreech-test-broken-post-loud.noarch is installed, and its install script reported an error: "+words+"\n" {
		t.Errorf("the step says %q", output)
	}
	if len(m.ran) != 1 || m.ran[0] != "-y upgrade patchbreech-test-good-post-loud.noarch patchbreech-test-broken-post-loud.noarch" {
		t.Errorf("dnf was run as %q", m.ran)
	}
}

// testdata/dnf-failed-pre.txt is the same for a script that runs before
// the files are put on: dnf ended with status 1 and rpm kept the package
// at the old version, so a scan lists it still. It is failed, with what
// its script printed, rpm's line and dnf's. Of everything dnf printed, its
// table, its stages and the count before each step are taken out, and the
// script's words, the errors and what was upgraded and what failed stay.
func TestDnfSaysWhichPackagesScriptFailed(t *testing.T) {
	items, output, m := dnfCase(t, "pre", 1, 1)
	_, by := states(items)
	kept := []string{
		"  Running scriptlet: patchbreech-test-broken-pre-loud-2.0-1.noarch          2/4",
		"patchbreech-test-broken-pre-loud 2.0: the pre script wrote this to standard output",
		"patchbreech-test-broken-pre-loud 2.0: the pre script wrote this to standard error",
		"error: %prein(patchbreech-test-broken-pre-loud-2.0-1.noarch) scriptlet failed, exit status 1",
		"Error in PREIN scriptlet in rpm package patchbreech-test-broken-pre-loud",
		"error: patchbreech-test-broken-pre-loud-2.0-1.noarch: install failed",
		"Error: Transaction failed",
		"Upgraded:",
		"  patchbreech-test-good-pre-loud-2.0-1.noarch",
		"Failed:",
		"  patchbreech-test-broken-pre-loud-1.0-1.noarch",
		"  patchbreech-test-broken-pre-loud-2.0-1.noarch",
	}
	if got := cleanPrinted("dnf", m.printed); strings.Join(got, "\n") != strings.Join(kept, "\n") {
		t.Errorf("kept:\n%s", strings.Join(got, "\n"))
	}
	broken := by["patchbreech-test-broken-pre-loud.noarch"]
	if broken.Status != "failed" || !strings.HasPrefix(broken.Detail, "The install said: dnf: exit status 1. Of this update it printed: ") || !strings.HasSuffix(broken.Detail, strings.Join(kept[2:5], "; ")) || len(broken.Detail) > detailMost {
		t.Errorf("the broken one is %q: %q", broken.Status, broken.Detail)
	}
	if good := by["patchbreech-test-good-pre-loud.noarch"]; good.Status != Unconfirmed || strings.Contains(good.Detail, "Of this update") {
		t.Errorf("the good one, which this test's kind cannot look for, is %q: %q", good.Status, good.Detail)
	}
	if output != "dnf: the install failed (dnf: exit status 1). It printed, at the end:\n"+strings.Join(kept, "\n")+"\n" {
		t.Errorf("the step says %q", output)
	}
	if got := (dnfProvider{}).WordsFor("Error in PREIN scriptlet in rpm package patchbreech-test-broken-pre-more", "patchbreech-test-broken-pre.noarch"); got != "" {
		t.Errorf("a package whose name only begins the same is given %q", got)
	}
	// The other capture, which ended without an error, has dnf's last word
	// and its steps of removing the old packages, which go too.
	post, err := os.ReadFile("testdata/dnf-failed-post.txt")
	if err != nil {
		t.Fatal(err)
	}
	if all := strings.Join(cleanPrinted("dnf", string(post)), "\n"); strings.Contains(all, "Cleanup") || strings.Contains(all, "Verifying") || strings.Contains(all, "Complete") || strings.Contains(all, "===") || !strings.Contains(all, "the post script wrote this to standard error") {
		t.Errorf("of the other capture is kept:\n%s", all)
	}
}

// answering is a machine that answers every command with one error.
type answering struct{ err error }

func (a answering) Run(context.Context, string, ...string) (string, error) { return "", a.err }

// testdata/zypper-failed-pre.txt is what zypper printed on an openSUSE
// Leap 15.6 machine, both streams, for an update of two packages in which
// one package's script that runs before its files are put on ended with an
// error: status 8, and neither package installed. zypper is not asked to
// be quiet: then it prints none of the script's words. What it loads, its
// warning with the lines beneath it, its plan, the question it answers
// itself and what it fetches go; the package it had come to, what that
// package's script printed and everything zypper and rpm said of the
// failure stay, and the script's words are found for that package alone.
func TestZyppersPlanIsTakenOutAndItsFailureKept(t *testing.T) {
	raw, err := os.ReadFile("testdata/zypper-failed-pre.txt")
	if err != nil {
		t.Fatal(err)
	}
	got := cleanPrinted("zypper", string(raw))
	want := []string{
		"(1/2) Installing: patchbreech-test-broken-pre-loud-2.0-1.noarch [..",
		"patchbreech-test-broken-pre-loud 2.0: the pre script wrote this to standard output",
		"patchbreech-test-broken-pre-loud 2.0: the pre script wrote this to standard error",
		"error: %prein(patchbreech-test-broken-pre-loud-2.0-1.noarch) scriptlet failed, exit status 1",
		"error: patchbreech-test-broken-pre-loud-2.0-1.noarch: install failed",
		"error: patchbreech-test-broken-pre-loud-1.0-1.noarch: erase skipped",
		"Installation of patchbreech-test-broken-pre-loud-2.0-1.noarch failed:",
		"Error: Subprocess failed. Error: RPM failed: Command exited with status 1.",
		"Abort, retry, ignore? [a/r/i] (a): a",
		"Problem occurred during or after installation or removal of packages:",
		"Installation has been aborted as directed.",
		"Please see the above error message for a hint.",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("kept:\n%s", strings.Join(got, "\n"))
	}
	z, printed := zypperProvider{}, strings.Join(got, "\n")
	if said := z.WordsFor(printed, "patchbreech-test-broken-pre-loud"); said != strings.Join(want[1:4], "; ") {
		t.Errorf("of the broken one: %q", said)
	}
	for _, other := range []string{"patchbreech-test-good-pre-loud", "patchbreech-test-broken-pre", "patchbreech-test"} {
		if said := z.WordsFor(printed, other); said != "" {
			t.Errorf("of %s: %q", other, said)
		}
	}
	failed := &hostos.RanError{Err: errors.New("zypper: exit status 8: " + want[6]), How: "zypper: exit status 8", Printed: string(raw)}
	if d := installDetail(z, "patchbreech-test-good-pre-loud", "", failed); !strings.HasPrefix(d, "The install said: zypper: exit status 8. It printed, at the end: ... ") || !strings.HasSuffix(d, strings.Join(want[8:], " | ")) || len(d) > detailMost {
		t.Errorf("the sound package, which the stopped run left, reads %q", d)
	}
	if d := installDetail(z, "patchbreech-test-broken-pre-loud", "", failed); !strings.HasPrefix(d, "The install said: zypper: exit status 8. Of this update it printed: "+strings.Join(want[1:4], "; ")) {
		t.Errorf("the broken one reads %q", d)
	}
	// A package that could not be installed for another cause than a
	// script has zypper's two lines about it.
	if said := z.WordsFor("Installation of one-2.0-1.noarch failed:\nError: Subprocess failed.\n", "one"); said != "Installation of one-2.0-1.noarch failed: Error: Subprocess failed." {
		t.Errorf("without a script's failure: %q", said)
	}
}

// zypperMachine ends zypper's update with an error and knows no other
// command.
type zypperMachine struct {
	ended error
	ran   []string
}

func (m *zypperMachine) Run(_ context.Context, name string, args ...string) (string, error) {
	m.ran = append(m.ran, name+" "+strings.Join(args, " "))
	if name == "zypper" {
		return "", m.ended
	}
	return "", errors.New("unexpected command " + name)
}

// zypperKind installs as zypper does, on a zypperMachine, finds every
// package at its target, and scans as a test says.
type zypperKind struct {
	pretendKind
	zypper zypperProvider
}

func (zypperKind) Name() string { return "zypper" }

func (k zypperKind) Apply(ctx context.Context, u []model.Update) error {
	*k.installs++
	return k.zypper.Apply(ctx, u)
}

func (k zypperKind) Confirm(_ context.Context, asked []model.Update) map[string]vouched {
	said := map[string]vouched{}
	for _, u := range asked {
		said[u.Name] = vouched{there: true}
	}
	return said
}

func (k zypperKind) Remarks(printed string, asked []model.Update) map[string]string {
	return k.zypper.Remarks(printed, asked)
}

func (k zypperKind) WordsFor(printed, name string) string { return k.zypper.WordsFor(printed, name) }

// testdata/zypper-failed-post.txt is the same for a script that runs after
// the files are put on: both packages installed and status 107, which is
// said in the words of zypper's manual with its number still to be read
// from the error. Both are installed, the step is not one to look at, and
// the one whose script failed has what the script printed and rpm's line
// beside it and in the step's output. Nothing but what zypper printed is
// read.
func TestZypperSaysWhatAnInstalledPackagesScriptReported(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs sh")
	}
	printed, err := os.ReadFile("testdata/zypper-failed-post.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, ended := hostos.Local{}.Run(context.Background(), "sh", "-c", "exit 107")
	var ran *hostos.RanError
	if !errors.As(ended, &ran) {
		t.Fatal("no command that ran")
	}
	pending := []model.Update{
		{Provider: "zypper", Name: "patchbreech-test-good-post-loud", Current: "1.0-1", Target: "2.0-1"},
		{Provider: "zypper", Name: "patchbreech-test-broken-post-loud", Current: "1.0-1", Target: "2.0-1"},
	}
	m, n := &zypperMachine{ended: &hostos.RanError{Err: ran.Err, How: "zypper: exit status 107", Printed: string(printed)}}, 0
	items, output := runApply(zypperKind{pretendKind{pending: &pending, installs: &n}, zypperProvider{m}})
	got, by := states(items)
	if got["installed"] != 2 || unsure(items) {
		t.Fatalf("states %v", got)
	}
	kept := []string{
		"(1/2) Installing: patchbreech-test-broken-post-loud-2.0-1.noarch [..",
		"patchbreech-test-broken-post-loud 2.0: the post script wrote this to standard output",
		"patchbreech-test-broken-post-loud 2.0: the post script wrote this to standard error",
		"warning: %post(patchbreech-test-broken-post-loud-2.0-1.noarch) scriptlet failed, exit status 1",
	}
	if got := cleanPrinted("zypper", string(printed)); strings.Join(got, "\n") != strings.Join(kept, "\n") {
		t.Errorf("kept:\n%s", strings.Join(got, "\n"))
	}
	words := strings.Join(kept[1:], "; ")
	if d := by["patchbreech-test-broken-post-loud"].Detail; d != "Installed. Its install script reported an error: "+words {
		t.Errorf("the broken one carries %q", d)
	}
	if d := by["patchbreech-test-good-post-loud"].Detail; d != "" {
		t.Errorf("the good one carries %q", d)
	}
	if want := "zypper: the install failed (zypper: exit status 107: " + zypperScriptFailed + "). It printed, at the end:\n" + strings.Join(kept, "\n") + "\n" +
		"zypper: the install reported a failure, and every update it was asked for is on the machine. The install said: sh: exit status 107: " + zypperScriptFailed + "\n" +
		"zypper: patchbreech-test-broken-post-loud is installed, and its install script reported an error: " + words + "\n"; output != want {
		t.Errorf("the step says:\n%s", output)
	}
	if len(m.ran) != 1 || m.ran[0] != "zypper --non-interactive update patchbreech-test-good-post-loud patchbreech-test-broken-post-loud" {
		t.Errorf("the machine was asked %q", m.ran)
	}
	if got := m.ended; exitCode(zypperProvider{m}.Apply(context.Background(), nil)) != 107 || got == nil {
		t.Error("the status is no longer read from the error")
	}
	// Any other status is left as it is.
	plain := &hostos.RanError{Err: errors.New("zypper: exit status 8"), How: "zypper: exit status 8", Printed: ""}
	if got := (zypperProvider{answering{plain}}).Apply(context.Background(), nil); got != error(plain) {
		t.Errorf("status 8 was changed to %v", got)
	}
	// A name that only begins another's gets nothing.
	if said := (zypperProvider{}).Remarks("(1/1) Installing: one-more-2.0-1.noarch [..\nwarning: %post(one-more-2.0-1.noarch) scriptlet failed, exit status 1", []model.Update{{Name: "one"}, {Name: "one-more"}}); len(said) != 1 || said["one-more"] == "" {
		t.Errorf("rpm's line was given to %v", said)
	}
}

// machine answers one program's install with what a machine printed and
// how it ended, and its question about what is installed with a list.
type machine struct {
	install   string // the word after the program's name that installs
	printed   string
	status    int
	installed string
	fix       string // what "fix" as that word is answered with
}

func (m machine) Run(ctx context.Context, name string, args ...string) (string, error) {
	out, _, err := m.RunPrinted(ctx, name, args...)
	return out, err
}

func (m machine) RunPrinted(_ context.Context, name string, args ...string) (string, string, error) {
	if len(args) > 0 && args[0] == "fix" {
		return m.fix, m.fix, nil
	}
	if len(args) == 0 || args[0] != m.install {
		return m.installed, m.installed, nil
	}
	if m.status != 0 {
		how := fmt.Sprintf("%s: exit status %d", name, m.status)
		return "", m.printed, &hostos.RanError{Err: errors.New(how), How: how, Printed: m.printed}
	}
	return "", m.printed, nil
}

// apkKind installs and looks as apk does, on a machine, and scans as a
// test says.
type apkKind struct {
	pretendKind
	apk apkProvider
}

func (apkKind) Name() string { return "apk" }

func (k apkKind) Apply(ctx context.Context, u []model.Update) error {
	*k.installs++
	return k.apk.Apply(ctx, u)
}

func (k apkKind) Confirm(ctx context.Context, asked []model.Update) map[string]vouched {
	return k.apk.Confirm(ctx, asked)
}

func (k apkKind) WordsFor(printed, name string) string { return k.apk.WordsFor(printed, name) }

// testdata/apk-failed-pre.txt and apk-failed-post.txt are what apk printed
// on an Alpine 3.20 machine, both streams, for an upgrade of two packages
// in which one package's script ended with an error, before its files were
// put on and after. Both times apk ended with status 1, had both packages
// at the new version, and answered a simulated "apk fix" with the two
// lines used here: the package whose script failed is marked as broken.
// The lines of "apk list -I" are as that machine printed them for the
// packages of the second case. The sound package is installed. The broken one is
// failed, as a scan reports it unfinished and in a scan's words, with what
// to run and what its script printed.
func TestApkFailsWhatItMarkedAsBroken(t *testing.T) {
	for which, script := range map[string]string{"pre": "pre-upgrade", "post": "post-upgrade"} {
		raw, err := os.ReadFile("testdata/apk-failed-" + which + ".txt")
		if err != nil {
			t.Fatal(err)
		}
		good, broken := "patchbreech-test-good-"+which, "patchbreech-test-broken-"+which
		pending := []model.Update{{Provider: "apk", Name: good, Current: "1.0-r0", Target: "2.0-r0"}, {Provider: "apk", Name: broken, Current: "1.0-r0", Target: "2.0-r0"}}
		m := machine{install: "add", printed: string(raw), status: 1,
			installed: broken + "-2.0-r0 x86_64 {" + broken + "} (MIT) [installed]\n" + good + "-2.0-r0 x86_64 {" + good + "} (MIT) [installed]\n",
			fix:       "(1/1) Reinstalling " + broken + " (2.0-r0)\n1 error; 160 MiB in 166 packages\n"}
		n := 0
		items, output, _ := applyStep(context.Background(), model.Selection{Mode: "all"}, 2, 0, Host{List: []Provider{apkKind{pretendKind{pending: &pending, installs: &n}, apkProvider{m}}}})
		got, by := states(items)
		if got["installed"] != 1 || got["failed"] != 1 || n != 1 {
			t.Fatalf("%s: states %v after %d install(s)", which, got, n)
		}
		// A scan's own words for the package, from its own reading.
		scanned := parseApkBroken(m.fix)[0].Blocked
		d := by[broken].Detail
		if scanned != "apk has this package as broken: its installation did not finish. On the machine: apk fix "+broken+", and read what it prints" || !strings.HasPrefix(d, scanned+". The install said: apk: exit status 1. Of this update it printed: ") {
			t.Errorf("%s: the broken one reads %q", which, d)
		}
		if !strings.Contains(d, "the "+script+" script wrote this to standard error; ERROR: "+broken+"-2.0-r0."+script+": script exited with error 1") || len(d) > detailMost {
			t.Errorf("%s: the broken one's %d characters lost the script's last words: %q", which, len(d), d)
		}
		if g := by[good]; g.Status != "installed" || g.Detail != "" {
			t.Errorf("%s: the good one is %q with %q", which, g.Status, g.Detail)
		}
		if want := "apk: the install failed (apk: exit status 1). It printed, at the end:\n" + broken + " 2.0: the " + script + " script wrote this to standard output\n"; strings.Count(output, want) != 1 || strings.Contains(output, "every update") {
			t.Errorf("%s: the step says:\n%s", which, output)
		}
	}
}

// What apk has is compared with what was asked for; with nothing read, or
// an error, apk speaks for nothing; and a script's words are found for the
// package they are about and for no name that only begins the same.
func TestApkVouchesByVersion(t *testing.T) {
	asked := []model.Update{{Name: "one", Target: "2.0-r0"}, {Name: "two", Target: "2.0-r1"}, {Name: "three", Target: "1.0-r0"}}
	said := apkProvider{machine{installed: "one-2.0-r0 x86_64 {one} (MIT) [installed]\ntwo-2.0-r0 x86_64 {two} (MIT) [installed]\n"}}.Confirm(context.Background(), asked)
	if !said["one"].there || said["two"].why != "apk has this package installed at 2.0-r0, not at 2.0-r1" || said["three"].why != "apk no longer has this package installed" {
		t.Errorf("apk said %+v", said)
	}
	if said := (apkProvider{machine{}}).Confirm(context.Background(), asked); len(said) != 0 {
		t.Errorf("with nothing read apk said %+v", said)
	}
	if said := (apkProvider{answering{errors.New("no apk")}}).Confirm(context.Background(), asked); len(said) != 0 {
		t.Errorf("with an error apk said %+v", said)
	}
	printed := "a line\nERROR: one-more-2.0-r0.post-upgrade: script exited with error 1\n"
	if got := apkSaid(printed, "one"); got != "" {
		t.Errorf("a name that only begins another's is given %q", got)
	}
	if got := apkSaid(printed, "one-more"); got != "a line; ERROR: one-more-2.0-r0.post-upgrade: script exited with error 1" {
		t.Errorf("the package itself is given %q", got)
	}
}

// pacmanKind ends its install as a test says, with what pacman printed,
// reads that as pacman's kind does, and scans as a test says.
type pacmanKind struct {
	pretendKind
	printed string
}

func (pacmanKind) Name() string { return "pacman" }

func (k pacmanKind) ApplyPrinted(context.Context, []model.Update) (string, error) {
	*k.installs++
	return k.printed, k.installed
}

func (pacmanKind) Remarks(printed string, asked []model.Update) map[string]string {
	return pacmanProvider{}.Remarks(printed, asked)
}

func (pacmanKind) WordsFor(printed, name string) string {
	return pacmanProvider{}.WordsFor(printed, name)
}

// testdata/pacman-failed-pre.txt and pacman-failed-post.txt are what
// pacman printed on an Arch Linux machine, both streams, for a whole
// upgrade in which one package's install function ended with an error,
// before its files were put on and after. Both times pacman ended with
// status 0 and had both packages at the new version. Both are installed,
// and the one whose function failed has what it printed and pacman's line
// beside it and in the step's output.
func TestPacmanSaysWhatAnInstalledPackagesFunctionReported(t *testing.T) {
	for which, function := range map[string]string{"pre": "pre_upgrade", "post": "post_upgrade"} {
		raw, err := os.ReadFile("testdata/pacman-failed-" + which + ".txt")
		if err != nil {
			t.Fatal(err)
		}
		good, broken := "patchbreech-test-good-"+which, "patchbreech-test-broken-"+which
		pending := []model.Update{{Provider: "pacman", Name: broken, Current: "1.0-1", Target: "2.0-1"}, {Provider: "pacman", Name: good, Current: "1.0-1", Target: "2.0-1"}}
		n := 0
		items, output := runApply(pacmanKind{pretendKind{pending: &pending, installs: &n}, string(raw)})
		got, by := states(items)
		if got["installed"] != 2 || unsure(items) {
			t.Fatalf("%s: states %v", which, got)
		}
		words := broken + " 2.0: the " + function + " function wrote this to standard output; " + broken + " 2.0: the " + function + " function wrote this to standard error; error: command failed to execute correctly"
		if d := by[broken].Detail; d != "Installed. Its install script reported an error: "+words {
			t.Errorf("%s: the broken one carries %q", which, d)
		}
		if d := by[good].Detail; d != "" {
			t.Errorf("%s: the good one carries %q", which, d)
		}
		if output != "pacman: "+broken+" is installed, and its install script reported an error: "+words+"\n" {
			t.Errorf("%s: the step says %q", which, output)
		}
		kept := cleanPrinted("pacman", string(raw))
		if len(kept) != 5 || kept[0] != "upgrading "+broken+"..." || kept[4] != "upgrading "+good+"..." {
			t.Errorf("%s: of what pacman printed is kept:\n%s", which, strings.Join(kept, "\n"))
		}
	}
}

// testdata/pacman-failed-conflict.txt is the same for a package with a
// file that is already on the machine and belongs to no package: pacman
// ended with status 1 and upgraded nothing, and said so once, since an
// upgrade that fails is not run again. Both packages are failed; the one
// whose file it was has pacman's line about the file, and the other has
// none of its own.
func TestPacmanSaysWhosePackagesFileWasInTheWay(t *testing.T) {
	raw, err := os.ReadFile("testdata/pacman-failed-conflict.txt")
	if err != nil {
		t.Fatal(err)
	}
	const file = "patchbreech-test-broken-conflict: /usr/share/patchbreech-test-broken-conflict/claimed exists in filesystem"
	run := []string{"error: failed to commit transaction (conflicting files)", file, "Errors occurred, no packages were upgraded."}
	if kept := cleanPrinted("pacman", string(raw)); strings.Join(kept, "\n") != strings.Join(run, "\n") {
		t.Errorf("kept:\n%s", strings.Join(kept, "\n"))
	}
	// An earlier run on that machine printed the two lines about the
	// package of signing keys with their halves crossed between the two
	// streams, exactly as here; they go in that form too.
	if kept := cleanPrinted("pacman", "warning:  there is nothing to do\narchlinux-keyring-20260909-1 is up to date -- skipping\n"); len(kept) != 0 {
		t.Errorf("of the crossed lines is kept %q", kept)
	}
	// A line printed once for each time pacman was run is given once.
	if said := pacmanSaid(file+"\n"+file+"\n", "patchbreech-test-broken-conflict"); said != file {
		t.Errorf("of a line printed twice: %q", said)
	}
	pending := []model.Update{{Provider: "pacman", Name: "patchbreech-test-broken-conflict", Current: "1.0-1", Target: "2.0-1"}, {Provider: "pacman", Name: "patchbreech-test-good-conflict", Current: "1.0-1", Target: "2.0-1"}}
	n := 0
	failed := &hostos.RanError{Err: errors.New("sh: exit status 1"), How: "sh: exit status 1", Printed: string(raw)}
	items, _ := runApply(pacmanKind{pretendKind{pending: &pending, after: pending, installs: &n, installed: failed}, string(raw)})
	got, by := states(items)
	if got["failed"] != 2 {
		t.Fatalf("states %v", got)
	}
	if d := by["patchbreech-test-broken-conflict"].Detail; !strings.HasPrefix(d, "The install said: sh: exit status 1. Of this update it printed: "+file+". It printed, at the end: ") {
		t.Errorf("the one whose file it was reads %q", d)
	}
	if d := by["patchbreech-test-good-conflict"].Detail; !strings.HasPrefix(d, "The install said: sh: exit status 1. It printed, at the end: ") || !strings.HasSuffix(d, "Errors occurred, no packages were upgraded.") {
		t.Errorf("the other reads %q", d)
	}
}

// The upgrade's line is run by a real shell against a pacman that only
// writes down how it was called, and fails the call a test names. The keys
// come first and then the upgrade; an upgrade that fails ends the line
// with its status and is not run again; and only when the keys' step
// fails is the upgrade done in one step.
func TestPacmansUpgradeIsNotRunTwice(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("needs sh")
	}
	dir := t.TempDir()
	fake := "#!/bin/sh\necho \"$*\" >> \"$PACMAN_CALLS\"\ncase \"$*\" in \"$PACMAN_FAILS\"*) exit 7;; esac\nexit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "pacman"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	const keys, upgrade, both = "-Sy --noconfirm --needed archlinux-keyring", "-Su --noconfirm", "-Syu --noconfirm"
	for _, c := range []struct {
		fails  string
		status int
		calls  []string
	}{
		{"nothing", 0, []string{keys, upgrade}},
		{upgrade, 7, []string{keys, upgrade}},
		{keys, 0, []string{keys, both}},
		{"-Sy", 7, []string{keys, both}},
	} {
		calls := filepath.Join(dir, "calls")
		os.Remove(calls)
		cmd := exec.Command(sh, "-c", pacmanUpgrade)
		cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"), "PACMAN_CALLS="+calls, "PACMAN_FAILS="+c.fails)
		status := exitCode(cmd.Run())
		made, _ := os.ReadFile(calls)
		if got := strings.TrimSpace(string(made)); status != c.status || got != strings.Join(c.calls, "\n") {
			t.Errorf("with %q failing the line ended with %d after:\n%s", c.fails, status, got)
		}
	}
}

// pkgKind installs as pkg does, on a machine, and scans as a test says.
type pkgKind struct {
	pretendKind
	pkg pkgProvider
}

func (pkgKind) Name() string { return "pkg" }

func (k pkgKind) ApplyPrinted(ctx context.Context, u []model.Update) (string, error) {
	*k.installs++
	return k.pkg.ApplyPrinted(ctx, u)
}

func (k pkgKind) Remarks(printed string, asked []model.Update) map[string]string {
	return k.pkg.Remarks(printed, asked)
}

func (k pkgKind) WordsFor(printed, name string) string { return k.pkg.WordsFor(printed, name) }

func pkgCase(t *testing.T, which string, status int, still bool) ([]model.ItemResult, string, string) {
	t.Helper()
	raw, err := os.ReadFile("testdata/pkg-failed-" + which + ".txt")
	if err != nil {
		t.Fatal(err)
	}
	pending := []model.Update{
		{Provider: "pkg", Name: "patchbreech-test-broken-" + which, Current: "1.0", Target: "2.0"},
		{Provider: "pkg", Name: "patchbreech-test-good-" + which, Current: "1.0", Target: "2.0"},
	}
	var after []model.Update
	if still {
		after = pending
	}
	n := 0
	items, output := runApply(pkgKind{pretendKind{pending: &pending, after: after, installs: &n}, pkgProvider{machine{install: "upgrade", printed: string(raw), status: status}}})
	return items, output, string(raw)
}

// testdata/pkg-failed-post.txt is what pkg printed on a FreeBSD 15
// machine, both streams, for an upgrade of two packages in which one
// package's script that runs after its files are put on ended with an
// error. pkg ended with status 0 and had both at the new version. Both are
// installed, and the one whose script failed has what the script printed
// and pkg's line beside it and in the step's output.
func TestPkgSaysWhatAnInstalledPackagesScriptReported(t *testing.T) {
	items, output, _ := pkgCase(t, "post", 0, false)
	got, by := states(items)
	if got["installed"] != 2 || unsure(items) {
		t.Fatalf("states %v", got)
	}
	const words = "patchbreech-test-broken-post 2.0: the post-install script wrote this to standard error; patchbreech-test-broken-post 2.0: the post-install script wrote this to standard output; pkg: POST-INSTALL script failed"
	if d := by["patchbreech-test-broken-post"].Detail; d != "Installed. Its install script reported an error: "+words {
		t.Errorf("the broken one carries %q", d)
	}
	if d := by["patchbreech-test-good-post"].Detail; d != "" {
		t.Errorf("the good one carries %q", d)
	}
	if output != "pkg: patchbreech-test-broken-post is installed, and its install script reported an error: "+words+"\n" {
		t.Errorf("the step says %q", output)
	}
}

// testdata/pkg-failed-pre.txt is the same for a script that runs before
// the files are put on: pkg stopped with status 3 and both packages stayed
// as they were, so a scan lists both still. Both are failed. pkg's check
// and plan are taken out of what it printed; the one whose script failed
// has the script's words, and the one pkg never came to has none.
func TestPkgSaysWhichPackagesScriptStoppedTheRun(t *testing.T) {
	items, output, raw := pkgCase(t, "pre", 3, true)
	got, by := states(items)
	if got["failed"] != 2 {
		t.Fatalf("states %v", got)
	}
	kept := []string{
		"[1/2] Upgrading patchbreech-test-broken-pre from 1.0 to 2.0...",
		"patchbreech-test-broken-pre 2.0: the pre-install script wrote this to standard output",
		"patchbreech-test-broken-pre 2.0: the pre-install script wrote this to standard error",
		"pkg: PRE-INSTALL script failed",
	}
	if got := cleanPrinted("pkg", raw); strings.Join(got, "\n") != strings.Join(kept, "\n") {
		t.Errorf("kept:\n%s", strings.Join(got, "\n"))
	}
	if d := by["patchbreech-test-broken-pre"].Detail; !strings.HasPrefix(d, "The install said: pkg: exit status 3. Of this update it printed: "+strings.Join(kept[1:], "; ")+". It printed, at the end: ") {
		t.Errorf("the broken one reads %q", d)
	}
	if d := by["patchbreech-test-good-pre"].Detail; d != "The install said: pkg: exit status 3. It printed, at the end: "+strings.Join(kept, " | ") {
		t.Errorf("the one pkg never came to reads %q", d)
	}
	if output != "pkg: the install failed (pkg: exit status 3). It printed, at the end:\n"+strings.Join(kept, "\n")+"\n" {
		t.Errorf("the step says %q", output)
	}
	// The post capture has a line for each package's files, which goes too.
	post, err := os.ReadFile("testdata/pkg-failed-post.txt")
	if err != nil {
		t.Fatal(err)
	}
	if all := strings.Join(cleanPrinted("pkg", string(post)), "\n"); strings.Contains(all, "Extracting") || strings.Contains(all, "UPGRADED") || strings.Contains(all, "->") || !strings.Contains(all, "[2/2] Upgrading patchbreech-test-good-post from 1.0 to 2.0...") {
		t.Errorf("of the post capture is kept:\n%s", all)
	}
}

func TestWordsAreCutBetweenWords(t *testing.T) {
	for most, want := range map[int]string{
		200: "Please uninstall the package and install the newer version.",
		40:  "... and install the newer version.",
		10:  "",
	} {
		if got := endOf([]string{"Please uninstall the package and install the newer version."}, most); got != want {
			t.Errorf("%d characters: %q, want %q", most, got, want)
		}
	}
}
