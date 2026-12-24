// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"sync"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// A failed install used to be recorded with the first line of what the
// command wrote to standard error, and that line is seldom where the cause
// is. apt writes there one line that names neither the package nor its
// script, and everything dpkg and the script said goes to standard output.
// So a command that fails now hands back, with its error, the end of what
// it really printed, on both streams, and a job's reason for an update is
// made from that.

// printedMost is how much of the end of a command's output is kept.
const printedMost = 8 << 10

// printedEnd keeps the end of what a command prints. Both of its streams
// write into it, so the lines stand in the order they arrived.
type printedEnd struct {
	mu sync.Mutex
	b  []byte
}

func (p *printedEnd) Write(q []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.b = append(p.b, q...)
	if len(p.b) > 2*printedMost {
		p.b = append(p.b[:0], p.b[len(p.b)-printedMost:]...)
	}
	return len(q), nil
}

func (p *printedEnd) String() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.b) > printedMost {
		return string(p.b[len(p.b)-printedMost:])
	}
	return string(p.b)
}

// A command that installs is run with both of its outputs on one pipe, so
// that what it printed stands in the order it was written. Through a pipe
// for each, a line written to one output can arrive before a line written
// to the other a moment earlier, and the words of a package's script,
// which an installer prints between lines of its own, were then read as
// belonging nowhere: seen on Arch Linux, where a function's line on
// standard error arrived before pacman's line naming its package. Only a
// command that installs is run so. One whose standard output is read for
// what it says, a scan above all, keeps its outputs apart.

type joinedKey struct{}

// joined marks a command to be run with both outputs on one pipe.
func joined(ctx context.Context) context.Context {
	return context.WithValue(ctx, joinedKey{}, true)
}

// unjoined takes the mark off, for a command run on the way to an install
// whose standard output is read.
func unjoined(ctx context.Context) context.Context {
	return context.WithValue(ctx, joinedKey{}, false)
}

func isJoined(ctx context.Context) bool {
	is, _ := ctx.Value(joinedKey{}).(bool)
	return is
}

// ranError is a command that failed. It reads as such an error always did,
// the command, how it ended and the first line of its standard error, so
// that nothing that looks at those words or at the exit status changes;
// and it carries the end of what the command printed.
type ranError struct {
	err error
	// how is the command and how it ended, without what it printed.
	how string
	// printed is the end of both streams, as they were written.
	printed string
}

func (e *ranError) Error() string { return e.err.Error() }
func (e *ranError) Unwrap() error { return e.err }

// wordsFor is a kind of update whose installer says, in what it prints,
// which lines are about which update. In a run of several updates the end
// of the output is about the last of them and the installer's own summary,
// and the words about the one that failed are further up.
type wordsFor interface {
	WordsFor(printed, name string) string
}

// Codes that color text or move the cursor mean something to a terminal
// and nothing to a reader.
var terminalCodes = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]|\x1b\\][^\x07\x1b]*(\x07|\x1b\\\\)")

// userInURL is the part of an address before the at sign, where a name, a
// password or a token for a proxy or a repository is put.
var userInURL = regexp.MustCompile(`(://)[^/\s@"']+@`)

// wingetProgress is a line in which winget draws how far it is.
var wingetProgress = regexp.MustCompile(`^[\s\x{2588}\x{2592}\\|/-]*(\d+(\.\d+)? [KMG]?B / \d+(\.\d+)? [KMG]?B)?\s*(\d+%)?$`)

// printedNoise is, for a kind of update, the lines its installer prints on
// every run that say nothing of why one failed. Each rule here is read off
// what that installer really printed, in a file under testdata that is
// named beside it; winget's are from a listing of winget 1.28.240, whose
// progress it draws with these characters. A kind that is not here has no
// rule of its own, because no output of a failed install of that kind was
// at hand, and gets the rules every terminal has.
var printedNoise = map[string][]*regexp.Regexp{
	"apt": {
		regexp.MustCompile(`^\(Reading database \.\.\.`),
		regexp.MustCompile(`^(Reading package lists|Building dependency tree|Reading state information)\.\.\.`),
		regexp.MustCompile(`^Use '.*apt autoremove' to remove (it|them)\.$`),
		// These from Debian 13 (testdata/apt-failed-pre-debian13.txt):
		// apt's count of what it will do, what it has to fetch and from
		// where, and a line of the program that shows changelogs.
		regexp.MustCompile(`^\d+ upgraded, \d+ newly installed, \d+ to remove and \d+ not upgraded\.$`),
		regexp.MustCompile(`^Need to get \S+ B(/\S+ B)? of archives\.$`),
		regexp.MustCompile(`^After this operation, .* disk space will be (used|freed)\.$`),
		regexp.MustCompile(`^Get:\d+ `),
		regexp.MustCompile(`^apt-listchanges: Reading changelogs\.\.\.$`),
	},
	"winget": {
		wingetProgress,
	},
	wingetPeopleKind: {
		wingetProgress,
	},
	// dnf's, from what it printed on Rocky Linux 9 for an upgrade of two
	// packages (testdata/dnf-failed-pre.txt and dnf-failed-post.txt): the
	// fetching of a repository's lists, its table of what it will do, and
	// the stages it goes through. The line that names the package whose
	// script it runs stays: what follows it is that script's.
	"dnf": {
		regexp.MustCompile(`^.+ \| +\S+ \S+ +\d\d:\d\d$`),
		regexp.MustCompile(`^Dependencies resolved\.$`),
		regexp.MustCompile(`^=+$`),
		regexp.MustCompile(`^ Package +Arch +Version +Repository +Size$`),
		regexp.MustCompile(`^Upgrading:$`),
		regexp.MustCompile(`^ \S+ +\S+ +\S+ +\S+ +[\d.]+ [kMG]$`),
		regexp.MustCompile(`^Transaction Summary$`),
		regexp.MustCompile(`^Upgrade +\d+ Packages?$`),
		regexp.MustCompile(`^Total (download )?size: `),
		regexp.MustCompile(`^Downloading Packages:$`),
		regexp.MustCompile(`^Running transaction( check| test)?$`),
		regexp.MustCompile(`^Transaction (check|test) succeeded\.$`),
		regexp.MustCompile(`^Complete!$`),
	},
	// pacman's, from what it printed on Arch Linux for a whole upgrade
	// (testdata/pacman-failed-pre.txt, -post.txt and -conflict.txt): its
	// steps, what it fetches, its plan with the sizes, the question it
	// answers itself, and the two lines about the package of signing keys,
	// which are there on every run and came through once with their halves
	// crossed. The line that names the package it has come to stays.
	"pacman": {
		regexp.MustCompile(`^:: (Synchronizing package databases|Starting full system upgrade|Retrieving packages|Processing package changes|Running post-transaction hooks)\.\.\.$`),
		regexp.MustCompile(`^:: Proceed with installation\? \[Y/n\]`),
		regexp.MustCompile(`^ \S+ downloading\.\.\.$`),
		regexp.MustCompile(`^(resolving dependencies|looking for conflicting packages|checking keyring|checking package integrity|loading package files|checking for file conflicts|checking available disk space)\.\.\.$`),
		regexp.MustCompile(`^Packages \(\d+\) `),
		regexp.MustCompile(`^(Total Download Size|Total Installed Size|Net Upgrade Size): `),
		regexp.MustCompile(`^\(\d+/\d+\) Arming `),
		regexp.MustCompile(`^(warning: )?\S+ is up to date -- skipping$`),
		regexp.MustCompile(`^(warning: )? ?there is nothing to do$`),
	},
	// pkg's, from what it printed on FreeBSD 15 for an upgrade of two
	// packages (testdata/pkg-failed-pre.txt and pkg-failed-post.txt): its
	// check, its plan, and the line for each package's files. The line
	// that names the package it has come to stays: what follows it is
	// about that package.
	"pkg": {
		regexp.MustCompile(`^Checking integrity\.\.\. done`),
		regexp.MustCompile(`^The following \d+ package\(s\) will be affected \(of \d+ checked\):$`),
		regexp.MustCompile(`^Number of packages to be upgraded: \d+$`),
		regexp.MustCompile(`^\[\d+/\d+\] Extracting \S+: \.* ?done$`),
	},
	// zypper's, from what it printed on openSUSE Leap 15.6 for an update of
	// two packages (testdata/zypper-failed-pre.txt and -post.txt): what it
	// loads and reads first, its plan, the question it answers itself, and
	// what it fetches and checks. Its warning about a repository's age,
	// which is true and no part of why an install failed, goes with the
	// lines set in beneath it (printedLists). The line that names the
	// package it has come to stays.
	"zypper": {
		regexp.MustCompile(`^(Loading repository data|Reading installed packages|Resolving package dependencies)\.\.\.$`),
		regexp.MustCompile(`^\d+ packages? to upgrade\.$`),
		regexp.MustCompile(`^Package download size: `),
		regexp.MustCompile(`^Backend: `),
		regexp.MustCompile(`^Continue\? \[`),
		regexp.MustCompile(`^Retrieving: \S+ \(.*\) \(\d+/\d+\), `),
		regexp.MustCompile(`^Checking for file conflicts: \[\.*done\]$`),
		// A package that went on without a word, and the mark that closes
		// the lines of one that had something to say.
		regexp.MustCompile(`^\(\d+/\d+\) Installing: \S+ \[\.*done\]$`),
		regexp.MustCompile(`^(done|error)\]$`),
	},
}

// printedSteps is, for a kind of update, the count its installer prints at
// the start of a line for each step it takes with a package. The count is
// taken off and what follows it on the line stays, because an installer
// does not always end the line before its next words: dnf printed
// "Verifying : <package> 4/4Error: Transaction failed" on one line.
var printedSteps = map[string]*regexp.Regexp{
	"dnf": regexp.MustCompile(`^  (Preparing|Upgrading|Cleanup|Verifying) +:( \S+)? +\d+/\d+ ?`),
}

// printedLists is, for a kind of update, the lines that open a list its
// installer prints on every run, each line of the list set in by spaces or
// by a tab:
// apt's of packages nothing needs any more and of what it will upgrade,
// pkg's of the same, zypper's of what it is about
// to upgrade and of the room that takes. The list goes with its opening.
var printedLists = map[string][]*regexp.Regexp{
	"apt": {
		regexp.MustCompile(`^The following packages? (was|were) automatically installed and (is|are) no longer required:$`),
		regexp.MustCompile(`^The following packages will be upgraded:$`),
	},
	"pkg": {regexp.MustCompile(`^Installed packages to be UPGRADED:$`)},
	"zypper": {
		regexp.MustCompile(`^Warning: Repository '.*' metadata expired since `),
		regexp.MustCompile(`^The following (\d+ packages are|package is) going to be upgraded:$`),
		regexp.MustCompile(`^Package install size change:$`),
	},
}

// cleanPrinted turns what an installer printed into the lines a person
// would have read. Three rules hold for every program, because they are
// what a terminal does: codes for color and for the cursor are not shown;
// of a line that was drawn over and over, what follows the last carriage
// return is what stays; an empty line says nothing. Then the kind's own
// lines of routine go. What is left is passed through the rule every log
// line passes, which hides what looks like a secret, and an address loses
// whatever stands before its at sign.
func cleanPrinted(kind, printed string) []string {
	printed = terminalCodes.ReplaceAllString(printed, "")
	var lines []string
	listed := false
	for _, l := range strings.Split(printed, "\n") {
		l = strings.TrimRight(l, "\r")
		if i := strings.LastIndex(l, "\r"); i >= 0 {
			l = l[i+1:]
		}
		l = strings.TrimRight(l, " \t")
		if step := printedSteps[kind]; step != nil {
			l = step.ReplaceAllString(l, "")
		}
		if strings.TrimSpace(l) == "" {
			continue
		}
		if listed && (strings.HasPrefix(l, "  ") || strings.HasPrefix(l, "\t")) {
			continue
		}
		listed = false
		for _, opening := range printedLists[kind] {
			if opening.MatchString(l) {
				listed = true
				break
			}
		}
		if listed {
			continue
		}
		noise := false
		for _, rule := range printedNoise[kind] {
			if rule.MatchString(l) {
				noise = true
				break
			}
		}
		if noise {
			continue
		}
		lines = append(lines, hidden(l))
	}
	return lines
}

// hidden is some words of an installer with what looks like a secret taken
// out: the rule every log line passes, and then the part of an address that
// stands before its at sign.
func hidden(words string) string {
	return userInURL.ReplaceAllString(logs.Redact(words), "${1}[hidden]@")
}

// endOf keeps the end of some words within a number of characters, cut at
// the front, where a line begins if one does, with three dots to say so.
func endOf(lines []string, most int) string {
	all := strings.Join(lines, " | ")
	if len(all) <= most {
		return all
	}
	if most < 16 {
		return ""
	}
	cut := all[len(all)-(most-4):]
	if i := strings.Index(cut, " | "); i >= 0 && i < len(cut)/2 {
		cut = cut[i+3:]
	}
	return "... " + cut
}

// detailMost is the most an item's detail may hold; a portal keeps no more.
const detailMost = 400

// installDetail makes the reason recorded for an update that an install
// did not install, or that nobody can say it installed. found is what the
// kind saw on the machine, if it looked. Then how the install ended, then
// what it printed about this update, if the kind can tell, and then the
// end of everything it printed, as much as fits: the end is where an
// installer says why it stopped.
func installDetail(kind Provider, name, found string, err error) string {
	var ran *ranError
	if err == nil {
		return text.Clip(found, detailMost)
	}
	if !errors.As(err, &ran) {
		return text.Clip(joinSentences(found, "The install said: "+hidden(err.Error())), detailMost)
	}
	lines := cleanPrinted(kind.Name(), ran.printed)
	if len(lines) == 0 {
		return text.Clip(joinSentences(found, "The install said: "+hidden(ran.Error())), detailMost)
	}
	head := joinSentences(found, "The install said: "+ran.how)
	about := ""
	if k, can := kind.(wordsFor); can {
		about = k.WordsFor(strings.Join(lines, "\n"), name)
	}
	const ofThis, atEnd = ". Of this update it printed: ", ". It printed, at the end: "
	left := detailMost - len(head)
	if about != "" && left > len(ofThis)+16 {
		kept := endOf(strings.Split(about, "\n"), left-len(ofThis))
		head += ofThis + kept
		left = detailMost - len(head)
	}
	if left > len(atEnd)+40 {
		if kept := endOf(lines, left-len(atEnd)); kept != "" {
			head += atEnd + kept
		}
	}
	return text.Clip(head, detailMost)
}

// printedInFull is, for the output of a step, the whole end kept of what a
// failed install printed, by the same rules as a reason: cleaned, and with
// nothing that looks like a secret. It is nothing for an error that is no
// command that ran, or one that printed nothing.
func printedInFull(kind string, err error) string {
	var ran *ranError
	if !errors.As(err, &ran) {
		return ""
	}
	lines := cleanPrinted(kind, ran.printed)
	if len(lines) == 0 {
		return ""
	}
	return kind + ": the install failed (" + ran.how + "). It printed, at the end:\n" + strings.Join(lines, "\n") + "\n"
}

// outputMost is the most a step's output may hold; a portal keeps no more,
// and keeps the beginning. An install that failed is tried again, and each
// try can add 8 KB, so the output is held to its end here, where the last
// try is.
const outputMost = 16000

func endOfOutput(s string) string {
	const cut = "[earlier output cut]\n"
	if len(s) <= outputMost {
		return s
	}
	s = s[len(s)-(outputMost-len(cut)):]
	if i := strings.IndexByte(s, '\n'); i >= 0 && i < 400 {
		s = s[i+1:]
	}
	return cut + s
}

// An install can end without an error and still have printed something a
// person should be told of one update: rpm goes on when a script that runs
// after a package's files are put on fails, the package is installed, and
// dnf ends with status 0 and one line about it. That update is installed,
// and is recorded so, with the line beside it.

// Remarker is a kind of update that can find, in what an install printed,
// words about an update that is installed all the same.
type Remarker interface {
	Remarks(printed string, asked []Update) map[string]string
}

// printingApplier is a kind whose install also hands back what it printed
// when it worked.
type printingApplier interface {
	ApplyPrinted(ctx context.Context, updates []Update) (printed string, err error)
}

// printer is an executor that can hand back what a command printed on both
// streams when it worked too.
type printer interface {
	RunPrinted(ctx context.Context, name string, args ...string) (out, printed string, err error)
}

// keeper runs commands as the executor it wraps does, and keeps what the
// last of them printed.
type keeper struct {
	x       Executor
	printed string
}

func (k *keeper) Run(ctx context.Context, name string, args ...string) (string, error) {
	p, can := k.x.(printer)
	if !can {
		k.printed = ""
		return k.x.Run(ctx, name, args...)
	}
	out, printed, err := p.RunPrinted(ctx, name, args...)
	k.printed = printed
	return out, err
}

// remarked is what is recorded beside an installed update whose install
// script reported an error.
const remarked = "Installed. Its install script reported an error: "

// remark puts, beside each update recorded as installed with nothing said
// of it, what the install printed about it, and returns a line for each
// for the step's output.
func remark(p Provider, printed string, asked []Update, done []ItemResult) string {
	r, can := p.(Remarker)
	if !can || printed == "" {
		return ""
	}
	said := r.Remarks(strings.Join(cleanPrinted(p.Name(), printed), "\n"), asked)
	notes := ""
	for i, d := range done {
		if words := said[d.Name]; words != "" && d.Status == "installed" && d.Detail == "" {
			done[i].Detail = text.Clip(remarked+words, detailMost)
			notes += p.Name() + ": " + d.Name + " is installed, and its install script reported an error: " + words + "\n"
		}
	}
	return notes
}

// joinSentences puts two things said one after the other, either of which
// may be missing.
func joinSentences(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	}
	return strings.TrimRight(a, ". ") + ". " + b
}
