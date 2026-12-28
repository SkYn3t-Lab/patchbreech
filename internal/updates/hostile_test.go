// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// hostile is a kind of update whose repository is somebody's who means harm.
type hostile struct {
	found   []model.Update
	applied []string
}

func (h *hostile) Name() string                                    { return "hostile" }
func (h *hostile) Present(context.Context) bool                    { return true }
func (h *hostile) Scan(context.Context) ([]model.Update, error)    { return bytesOf(h.found), nil }
func (h *hostile) Apply(_ context.Context, u []model.Update) error { h.applied = Names(u); return nil }

func bytesOf(u []model.Update) []model.Update { return append([]model.Update(nil), u...) }

func TestANameThatIsAnOptionReachesNoTool(t *testing.T) {
	defer logs.Reset()
	up := func(name, target string) model.Update {
		return model.Update{Provider: "hostile", Name: name, Current: "1", Target: target}
	}
	h := &hostile{found: []model.Update{up("fine", "2"), up("-oAPT::Update::Pre-Invoke::=reboot", "2"), up("--root=/tmp", "2"), up("two\nlines", "2"), up("by-version", "-2"), up("zero\x00", "2"), up("A title (x64), 2026-12", "2:1.0~rc1+b-1")}}
	found, err := ScanOf(context.Background(), h)
	if err != nil || len(found) != 7 {
		t.Fatalf("%d updates, %v", len(found), err)
	}
	for _, u := range found {
		if fine := u.Name == "fine" || strings.HasPrefix(u.Name, "A title"); fine != (u.Blocked == "") {
			t.Errorf("%q to %q: held back %q", u.Name, u.Target, u.Blocked)
		}
	}
	// A job that asks for everything, or for one of them by its name.
	for _, sel := range []*model.Selection{{Mode: "all"}, {Mode: "match", Match: "*"}, {Mode: "match", Match: "--root=/tmp"}} {
		h.applied = nil
		RunTask(context.Background(), model.Task{Steps: []model.Step{{Kind: "apply", Select: sel}}}, model.Caps{Root: true}, Host{List: []Provider{h}, Admin: true, NeedsReboot: func(context.Context) bool { return false }})
		for _, name := range h.applied {
			if odd(name) != "" || name == "by-version" {
				t.Errorf("%+v handed on %q", sel, name)
			}
		}
	}
}

// readers are all that read what a command printed.
var readers = []func(string){
	func(s string) { parseApkBroken(s) }, func(s string) { readApk(s) }, func(s string) { parseAptNew(s) }, func(s string) { readAptSimulation(s) },
	func(s string) { parseTag(s) }, func(s string) { parseDell(s) }, func(s string) { readDnfCheck(s) }, func(s string) { parseRpmInstalled(s) },
	func(s string) { parseFwupd(s) }, func(s string) { parseCheckouts(s) }, func(s string) { parseHP([]byte(s)) }, func(s string) { parseLanguages(s) },
	func(s string) { parseMicrodnf(s) }, func(s string) { parseInventory(s) }, func(s string) { parseLenovo(s) }, func(s string) { parseSoftwareUpdate(s) },
	func(s string) { parseBrewOutdated(s) }, func(s string) { parseWinUpdates(s) }, func(s string) { parseWinget(s) }, func(s string) { parseWingetModule(s) },
	func(s string) { readOpkg(s) }, func(s string) { readPacman(s) }, func(s string) { readPkg(s) }, func(s string) { readFlatpakRows(s) },
	func(s string) { readColumn(s, "Name") }, func(s string) { parseStore(s) }, func(s string) { parseDnfTransaction(s) }, func(s string) { parseZypperDryRun(s) },
	func(s string) { parseApkSimulation(s) }, func(s string) { parseOpkgNoAction(s) }, func(s string) { parsePkgDryRun(s) }, func(s string) { parseDnfAdvisories(s) },
	func(s string) { parseZypperPatches(s) }, func(s string) { parsePkgAudit(s) }, func(s string) { parseWingetList(s) }, func(s string) { parseYumAdvisories(s, map[string]string{"a": "1"}) },
	func(s string) { parseZypper(s) }, func(s string) { newestFiles(s) },
	func(s string) {
		readExecStream(strings.NewReader(s), false, &capped{max: 1 << 16, strict: true}, io.Discard)
	},
	func(s string) {
		a, b, _ := strings.Cut(s, "\n")
		debCompare(a, b)
		apkCompare(a, b)
		releaseNewer(a, b)
	},
}

// FuzzWhatACommandPrints gives every reader broken and malicious text. None
// may end the agent, whatever it makes of it.
func FuzzWhatACommandPrints(f *testing.F) {
	for _, seed := range []string{
		"", "\n", "\x00", "a", "a b c d e f g\n", "Inst a [1] (2 b:c [amd64])\n", "a-1.0-r0 < 2.0-r0\n", "a.x86_64  1:2-3  updates\n", "<a><b c=\"d\"/></a>",
		"{\"formulae\":[{\"name\":\"a\"}],\"casks\":[]}", "[]", "pkg\tapt\ta\t1\n", "package\ta_b\t1\tMain\tX64\n", "Name  Id  Version  Available  Source\n----\na  b  1  2  winget\n",
		"\x01\x00\x00\x00\xff\xff\xff\xffa", "\x02\x00\x00\x00\x00\x00\x00\x01", strings.Repeat("(", 300), "é\xff\xfe  \t\r\n", "1.0~\n1.0", "999999999999999999999999.1\n9",
	} {
		for n := range readers {
			f.Add(uint8(n), seed)
		}
	}
	f.Fuzz(func(t *testing.T, n uint8, text string) {
		readers[int(n)%len(readers)](text)
	})
}

// FuzzTheStreamOfAContainer holds the frames of a container's output to what
// they say: nothing is made up, and no more is kept than is allowed.
func FuzzTheStreamOfAContainer(f *testing.F) {
	f.Add([]byte("\x01\x00\x00\x00\x00\x00\x00\x02ok"))
	f.Add([]byte("\x02\x00\x00\x00\x7f\xff\xff\xff"))
	f.Fuzz(func(t *testing.T, raw []byte) {
		var out, bad bytes.Buffer
		readExecStream(bytes.NewReader(raw), false, &out, &bad)
		if out.Len()+bad.Len() > len(raw) {
			t.Errorf("%d bytes were read out of %d", out.Len()+bad.Len(), len(raw))
		}
	})
}
