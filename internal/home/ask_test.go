// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package home

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/services"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// serving is a service on this computer's own address, with its key in a
// folder as an installation leaves it, and a way to type a command at it.
func serving(t *testing.T, p *pretend) (*Home, func(what string, args ...string) (int, string, string), *time.Time) {
	t.Helper()
	return servingOn(t, p)
}

// servingOn is the same on any computer, such as one that can look at a
// publisher's page.
func servingOn(t *testing.T, m Machine) (*Home, func(what string, args ...string) (int, string, string), *time.Time) {
	t.Helper()
	h, folder, port, now := servingAt(t, m)
	return h, func(what string, args ...string) (int, string, string) {
		var out, errs bytes.Buffer
		args = append([]string{"--state", folder, "--port", strconv.Itoa(port)}, args...)
		code := askCommand(what, args, folder, strings.NewReader(""), &out, &errs, 5*time.Millisecond)
		return code, out.String(), errs.String()
	}, now
}

// servingAt is that service, with the folder its key is in and its port.
func servingAt(t *testing.T, m Machine) (*Home, string, int, *time.Time) {
	t.Helper()
	at := day(t, "2026-12-25 10:00")
	now := &at
	h, err := Open(filepath.Join(t.TempDir(), "home.json"), m, func() time.Time { return *now })
	if err != nil {
		t.Fatal(err)
	}
	h.kept.SetUp = true
	h.Look(context.Background())
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	key := []byte(strings.Repeat("k", 32))
	srv := httptest.NewUnstartedServer(NewPage(context.Background(), h, key, port).Handler())
	srv.Listener.Close()
	srv.Listener = l
	srv.Start()
	t.Cleanup(srv.Close)
	folder := t.TempDir()
	if err := os.WriteFile(services.HomeKey(folder), []byte(hex.EncodeToString(key)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return h, folder, port, now
}

func TestTheCommandsSayHowTheComputerIs(t *testing.T) {
	_, typed, _ := serving(t, computer())

	code, out, errs := typed("status")
	if code != 0 || !strings.Contains(out, "updates: 5, of them security updates: 2") || !strings.Contains(out, "restart needed: no") {
		t.Errorf("status: %d %q %q", code, out, errs)
	}
	code, out, _ = typed("status", "--json")
	var s State
	if err := json.Unmarshal([]byte(out), &s); code != 0 || err != nil || len(s.Updates) != 5 || !s.May {
		t.Errorf("status --json: %d %v %q", code, err, out)
	}
	code, out, _ = typed("updates")
	if code != 0 || !strings.Contains(out, "winget|7-Zip\t7-Zip\t26.01 -> 26.02\tsecurity\n") {
		t.Errorf("updates: %d %q", code, out)
	}
	code, out, _ = typed("updates", "--json")
	var us []Waiting
	if err := json.Unmarshal([]byte(out), &us); code != 0 || err != nil || len(us) != 5 {
		t.Errorf("updates --json: %d %v %q", code, err, out)
	}
	code, out, _ = typed("schedule", "--json")
	var plan Schedule
	if err := json.Unmarshal([]byte(out), &plan); code != 0 || err != nil || plan.Mode == "" {
		t.Errorf("schedule --json: %d %v %q", code, err, out)
	}
	if code, _, errs := typed("status", "extra"); code != exitWrong || errs == "" {
		t.Errorf("a name after status: %d %q", code, errs)
	}
}

func TestTheCommandsInstall(t *testing.T) {
	p := computer()
	p.fails["Defender"] = "it would not"
	h, typed, _ := serving(t, p)

	code, out, errs := typed("install", "winget|Notepad++")
	if code != 0 || out != "installed\twinget|Notepad++\tNotepad++\n" {
		t.Errorf("one update: %d %q %q", code, out, errs)
	}
	if code, _, errs := typed("install", "winget|Nothing"); code != exitWrong || !strings.Contains(errs, "no update with the key") {
		t.Errorf("an unknown key: %d %q", code, errs)
	}
	if code, _, errs := typed("install"); code != exitWrong || !strings.Contains(errs, "Say which updates") {
		t.Errorf("nothing named: %d %q", code, errs)
	}
	if code, _, _ := typed("install", "--all", "--security"); code != exitWrong {
		t.Errorf("all and security together: %d", code)
	}

	// One that fails is said, in words and by the exit code.
	code, out, _ = typed("install", "--json", "windows-update|Defender")
	var w Work
	if err := json.Unmarshal([]byte(out), &w); code != exitNotAll || err != nil || !w.Done || w.State["windows-update|Defender"] == "installed" {
		t.Errorf("a failing update: %d %v %q", code, err, out)
	}

	code, out, _ = typed("install", "--security")
	if code != 0 || strings.Count(out, "installed\t") != 2 || !strings.Contains(out, "winget|7-Zip") || !strings.Contains(out, "2026-12 Cumulative") {
		t.Errorf("the security updates: %d %q", code, out)
	}
	if code, out, _ := typed("install", "--security"); code != 0 || !strings.Contains(out, "nothing of that kind") {
		t.Errorf("no security updates left: %d %q", code, out)
	}
	if got := len(h.State().Updates); got != 2 {
		t.Errorf("%d updates are left, want the failing and the held one", got)
	}

	code, out, _ = typed("history", "--json")
	var hist struct {
		Entries []Entry
		All     int
	}
	if err := json.Unmarshal([]byte(out), &hist); code != 0 || err != nil || hist.All != 4 {
		t.Errorf("history --json: %d %v %q", code, err, out)
	}
}

func TestTheCommandsCheckUninstallAndSetTheSchedule(t *testing.T) {
	p := computer()
	p.software = []model.Package{
		{Kind: "windows", Name: "Notepad++", Version: "8.8", ID: "Notepad++.Notepad++"},
		{Kind: "windows", Name: "Stubborn", Version: "3"},
	}
	p.stays = map[string]bool{"Stubborn": true}
	h, typed, now := serving(t, p)

	// The check ends when the service says it looked later than before.
	*now = now.Add(time.Minute)
	scans := p.scans
	if code, out, errs := typed("check"); code != 0 || p.scans == scans || !strings.Contains(out, "checked: ") {
		t.Errorf("check: %d %q %q", code, out, errs)
	}
	code, out, _ := typed("programs")
	if code != 0 || !strings.Contains(out, "winget|Notepad++.Notepad++\tNotepad++\t8.8\tautomatic\n") {
		t.Errorf("programs: %d %q", code, out)
	}
	code, out, errs := typed("uninstall", "winget|Notepad++.Notepad++")
	if code != 0 || !strings.HasPrefix(out, "removed\tNotepad++") {
		t.Errorf("uninstall: %d %q %q", code, out, errs)
	}
	code, out, _ = typed("uninstall", "--json", "windows|Stubborn")
	var e Entry
	if err := json.Unmarshal([]byte(out), &e); code != exitNotAll || err != nil || e.Status != "failed" || e.Detail == "" {
		t.Errorf("a program that stays: %d %v %q", code, err, out)
	}
	if code, out, errs := typed("reinstall", "winget|Notepad++.Notepad++"); code != 0 || !strings.HasPrefix(out, "reinstalled\tNotepad++") {
		t.Errorf("reinstall: %d %q %q", code, out, errs)
	}
	if code, _, errs := typed("uninstall", "windows|Nothing"); code != exitRefused || !strings.Contains(errs, "cannot be uninstalled") {
		t.Errorf("an unknown program: %d %q", code, errs)
	}
	if code, _, _ := typed("uninstall"); code != exitWrong {
		t.Errorf("uninstall without a name: %d", code)
	}

	// A schedule is set from a file in the shape the command prints.
	plan := h.State().Schedule
	plan.Mode, plan.Every, plan.From = "plan", "day", "04:30"
	b, _ := json.Marshal(plan)
	file := filepath.Join(t.TempDir(), "plan.json")
	os.WriteFile(file, b, 0o600)
	if code, _, errs := typed("schedule", "--set", file); code != 0 || h.State().Schedule.From != "04:30" {
		t.Errorf("schedule --set: %d %q, kept %+v", code, errs, h.State().Schedule)
	}
	// As Windows PowerShell's > writes it, for another computer.
	plan.From = "05:15"
	b, _ = json.Marshal(plan)
	wide := []byte{0xFF, 0xFE}
	for _, c := range string(b) + "\r\n" {
		wide = append(wide, byte(c), 0)
	}
	os.WriteFile(file, wide, 0o600)
	if code, _, errs := typed("schedule", "--set", file); code != 0 || h.State().Schedule.From != "05:15" {
		t.Errorf("schedule --set of a UTF-16 file: %d %q, kept %+v", code, errs, h.State().Schedule)
	}
	os.WriteFile(file, []byte(`{"mode":"plan","surprise":1}`), 0o600)
	if code, _, errs := typed("schedule", "--set", file); code != exitWrong || !strings.Contains(errs, "could not be read") {
		t.Errorf("a schedule with a field it does not have: %d %q", code, errs)
	}
}

func TestTheCommandsPlanATime(t *testing.T) {
	h, typed, now := serving(t, computer())
	at := now.Add(3 * time.Hour).Local()

	code, out, errs := typed("install", "--at", at.Format("2006-01-02T15:04"), "winget|Notepad++")
	if want := "planned for " + at.Format("2006-01-02 15:04") + ": 1 updates\n"; code != 0 || out != want {
		t.Fatalf("a time: %d %q %q, want %q", code, out, errs, want)
	}
	if once := h.State().Once; once == nil || len(once.Keys) != 1 || once.Keys[0] != "winget|Notepad++" {
		t.Errorf("the service kept %+v", once)
	}
	if _, out, _ := typed("status"); !strings.Contains(out, "planned once: "+at.Format("2006-01-02 15:04")+", updates: 1\n") {
		t.Errorf("status does not say it: %q", out)
	}
	if code, _, errs := typed("install", "--at", "tomorrow", "--all"); code != exitWrong || !strings.Contains(errs, "Write the time as") {
		t.Errorf("a time that is none: %d %q", code, errs)
	}
	if code, _, errs := typed("install", "--at", now.Add(-time.Hour).Format(time.RFC3339), "--all"); code != exitRefused {
		t.Errorf("a time that has passed: %d %q", code, errs)
	}
	if code, _, errs := typed("install", "--at", "off", "--all"); code != exitWrong {
		t.Errorf("off with updates named: %d %q", code, errs)
	}
	if code, out, errs := typed("install", "--at", "off"); code != 0 || out != "No time is planned.\n" || h.State().Once != nil {
		t.Errorf("taking it back: %d %q %q %+v", code, out, errs, h.State().Once)
	}
}

func TestTheCommandsNeedTheKey(t *testing.T) {
	_, typed, _ := serving(t, computer())
	var out, errs bytes.Buffer
	if code := askCommand("status", []string{"--state", t.TempDir()}, "", strings.NewReader(""), &out, &errs, time.Millisecond); code != exitRefused || !strings.Contains(errs.String(), "only the account that installed") {
		t.Errorf("without the key: %d %q", code, errs.String())
	}
	// With --json a refusal is JSON too, on standard output.
	out.Reset()
	if code := askCommand("status", []string{"--state", t.TempDir(), "--json"}, "", strings.NewReader(""), &out, &errs, time.Millisecond); code != exitRefused || !strings.HasPrefix(out.String(), `{"error":"`) {
		t.Errorf("without the key, as JSON: %d %q", code, out.String())
	}
	// A wrong key is refused by the service itself.
	folder := t.TempDir()
	os.WriteFile(services.HomeKey(folder), []byte(strings.Repeat("ab", 32)), 0o600)
	if code, _, errs := typed("status", "--state", folder); code != exitRefused || !strings.Contains(errs, "not this computer's key") {
		t.Errorf("a wrong key: %d %q", code, errs)
	}
	if code, _, _ := typed("status"); code != 0 {
		t.Errorf("the right key: %d", code)
	}
}

// TestAWordThatIsNoCommandIsNamed: a mistyped word used to be taken for the
// service's own start, which then failed on its port.
func TestAWordThatIsNoCommandIsNamed(t *testing.T) {
	said := NoSuchWord("stauts")
	if !strings.Contains(said, `"stauts" is no command of patchbreech home`) {
		t.Errorf("the word is not named: %s", said)
	}
	for _, word := range append([]string{"open"}, asks...) {
		if !strings.Contains(said, " "+word) {
			t.Errorf("%s is not among the commands it lists: %s", word, said)
		}
	}
}

// What the page does to one update, one program and the computer, a command
// does too.
func TestTheCommandsDoWhatThePageDoes(t *testing.T) {
	p := computer()
	p.software = []model.Package{{Kind: "windows", Name: "Notepad++", Version: "8.8", ID: "Notepad++.Notepad++"}}
	h, typed, _ := serving(t, p)

	if code, out, errs := typed("skip", "winget|7-Zip"); code != 0 || !strings.Contains(out, "passed over") {
		t.Errorf("skip: %d %q %q", code, out, errs)
	}
	if u := h.State().Updates; !u[slices.IndexFunc(u, func(w Waiting) bool { return w.Key == "winget|7-Zip" })].Skipped {
		t.Error("the update is not skipped")
	}
	if code, _, errs := typed("skip", "winget|Nothing"); code != exitRefused || !strings.Contains(errs, "no update of that name") {
		t.Errorf("skipping what is not there: %d %q", code, errs)
	}
	if code, _, _ := typed("skip"); code != exitWrong {
		t.Errorf("skip without a key: %d", code)
	}
	// And it is taken back.
	if code, out, errs := typed("skip", "--back", "winget|7-Zip"); code != 0 || !strings.Contains(out, "offered again") {
		t.Errorf("skip --back: %d %q %q", code, out, errs)
	}
	if u := h.State().Updates; u[slices.IndexFunc(u, func(w Waiting) bool { return w.Key == "winget|7-Zip" })].Skipped {
		t.Error("the update is still skipped")
	}
	if code, _, errs := typed("skip", "--back", "winget|7-Zip"); code != exitRefused || !strings.Contains(errs, "is skipped") {
		t.Errorf("taking back what is not skipped: %d %q", code, errs)
	}

	// An option may follow the name.
	if code, out, errs := typed("policy", "winget|Notepad++.Notepad++", "excluded", "--json"); code != 0 || out != "{\"ok\":true}\n" {
		t.Errorf("policy: %d %q %q", code, out, errs)
	}
	if _, out, _ := typed("programs"); !strings.Contains(out, "winget|Notepad++.Notepad++\tNotepad++\t8.8\texcluded\n") {
		t.Errorf("programs after it: %q", out)
	}
	if code, _, errs := typed("policy", "winget|Notepad++.Notepad++", "sometimes"); code != exitWrong || !strings.Contains(errs, "automatic, manual or excluded") {
		t.Errorf("a way that is none: %d %q", code, errs)
	}
	if code, _, errs := typed("policy", "winget|Nothing", "manual"); code != exitWrong || !strings.Contains(errs, "no program with the key") {
		t.Errorf("a program that is not there: %d %q", code, errs)
	}

	if code, out, _ := typed("notifications", "off"); code != 0 || h.kept.Tell != "off" {
		t.Errorf("notifications off: %d %q, kept %q", code, out, h.kept.Tell)
	}
	if code, _, errs := typed("notifications", "loud"); code != exitWrong || !strings.Contains(errs, "action") {
		t.Errorf("a word that is none: %d %q", code, errs)
	}

	h.kept.SetUp = false
	if code, out, errs := typed("setup"); code != 0 || !h.State().SetUp || !strings.HasPrefix(out, "Set up") || strings.Contains(out, "not set up yet") {
		t.Errorf("setup: %d %q %q", code, out, errs)
	}
	if code, out, errs := typed("restart"); code != 0 || !strings.Contains(out, "restarts") {
		t.Errorf("restart: %d %q %q", code, out, errs)
	}

	// One thing of the schedule is changed and the rest stays.
	before := h.State().Schedule
	if code, _, errs := typed("schedule", "--every", "week", "--days", "thu,mon", "--from", "02:15", "--hold", "none", "--wake", "no"); code != 0 {
		t.Fatalf("schedule with options: %d %q", code, errs)
	}
	if got := h.State().Schedule; got.From != "02:15" || !slices.Equal(got.Days, []int{1, 4}) || len(got.Hold) != 0 || got.Wake || got.Until != before.Until || got.Mode != before.Mode {
		t.Errorf("the schedule is %+v", got)
	}
	if code, _, errs := typed("schedule", "--mode", "weekly"); code != exitWrong || !strings.Contains(errs, "--mode takes plan, now, safe or off.") {
		t.Errorf("a mode that is none: %d %q", code, errs)
	}
	if code, _, errs := typed("schedule", "--days", "mon,someday"); code != exitWrong || !strings.Contains(errs, "is no day") {
		t.Errorf("a day that is none: %d %q", code, errs)
	}
}

// The history is printed whole, however long it is.
func TestTheHistoryCommandPrintsAllOfIt(t *testing.T) {
	h, typed, now := serving(t, computer())
	for i := range pageLines + 30 {
		h.kept.History = append(h.kept.History, Entry{At: now.Add(time.Duration(i) * time.Second), Title: "Made-up " + strconv.Itoa(i), Status: "installed", Detail: "two\nlines"})
	}
	code, out, _ := typed("history")
	if code != 0 || strings.Count(out, "\n") != pageLines+30 || !strings.Contains(out, "Made-up 0\t\ttwo lines\n") {
		t.Errorf("history: %d, %d lines", code, strings.Count(out, "\n"))
	}
	code, out, _ = typed("history", "--json")
	var hist struct {
		Entries []Entry
		All     int
	}
	if err := json.Unmarshal([]byte(out), &hist); code != 0 || err != nil || hist.All != pageLines+30 || len(hist.Entries) != hist.All {
		t.Errorf("history --json: %d %v, %d of %d", code, err, len(hist.Entries), hist.All)
	}
}

func TestTheCommandsGiveAProgramAnUpdateSource(t *testing.T) {
	const name = "Example Scanner"
	f := &finder{pretend: &pretend{fails: map[string]string{}, software: []model.Package{{Kind: "windows", Name: name, Version: "2.1", NoSource: true}}}}
	h, typed, _ := servingOn(t, f)
	all := h.Programs()
	key := all[slices.IndexFunc(all, func(p Program) bool { return p.Name == name })].Key

	if code, out, _ := typed("source", key); code != 0 || !strings.Contains(out, "No update source is kept") {
		t.Errorf("before: %d %q", code, out)
	}
	if code, out, errs := typed("source", key, "https://example.com/"); code != 0 || !strings.Contains(out, "version found: 2.4\ninstalled: 2.1\n") || !strings.Contains(out, "signed by Example, Inc") || len(f.follows) != 0 {
		t.Errorf("looking: %d %q %q", code, out, errs)
	}
	if code, _, errs := typed("source", key, "https://example.net/", "--keep"); code != exitRefused || len(f.follows) != 0 {
		t.Errorf("keeping a page with nothing: %d %q", code, errs)
	}
	if code, out, errs := typed("source", "--keep", key, "https://example.com/"); code != 0 || !strings.Contains(out, "kept as the update source") || len(f.follows) != 1 {
		t.Errorf("keeping: %d %q %q", code, out, errs)
	}
	if code, out, _ := typed("source", key); code != 0 || out != "https://example.com/\n" {
		t.Errorf("after: %d %q", code, out)
	}
	if code, out, errs := typed("source", "--drop", key); code != 0 || !strings.Contains(out, "forgotten") || len(f.follows) != 0 {
		t.Errorf("dropping: %d %q %q", code, out, errs)
	}
	if code, _, _ := typed("source", "--keep", key); code != exitWrong {
		t.Errorf("--keep without a page: %d", code)
	}
}

func TestTheCommandsDealWithWhatIsLeftBehind(t *testing.T) {
	base := t.TempDir()
	for _, name := range []string{"one", "two"} {
		if err := os.MkdirAll(filepath.Join(base, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	p := &leaving{pretend: computer(), left: []updates.Leftover{{Place: base, Within: "one", Files: 3, Size: 9}, {Place: base, Within: "two"}}}
	p.software = []model.Package{{Kind: "windows", Name: "7-Zip 26.01 (x64)", ID: "7zip.7zip", Version: "26.01"}}
	h, typed, _ := servingOn(t, p)

	if code, out, _ := typed("leftovers"); code != 0 || out != "" {
		t.Errorf("before: %d %q", code, out)
	}
	if code, _, errs := typed("uninstall", "winget|7zip.7zip"); code != 0 {
		t.Fatalf("uninstall: %d %q", code, errs)
	}
	for range 200 {
		if len(h.State().Left) > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	one := filepath.Join(base, "one")
	code, out, _ := typed("leftovers")
	if code != 0 || !strings.Contains(out, "winget|7zip.7zip\t") || !strings.Contains(out, one+"\t1 KB\t3 files\n") || strings.Count(out, "\n") != 2 {
		t.Fatalf("the list: %d %q", code, out)
	}
	if code, _, errs := typed("leftovers", "--delete", "winget|Nothing"); code != exitWrong || !strings.Contains(errs, "Nothing is listed") {
		t.Errorf("a program that left nothing: %d %q", code, errs)
	}
	if code, out, errs := typed("leftovers", "--delete", "winget|7zip.7zip", one); code != 0 || out != "deleted: 1 folders\n" {
		t.Errorf("deleting one: %d %q %q", code, out, errs)
	}
	if _, err := os.Stat(one); !os.IsNotExist(err) {
		t.Error("the folder is still there")
	}
	if _, err := os.Stat(filepath.Join(base, "two")); err != nil {
		t.Error("the folder that was not named is gone")
	}
	// What was not named stays, and the program is listed no more.
	if code, out, _ := typed("leftovers"); code != 0 || out != "" {
		t.Errorf("after deleting: %d %q", code, out)
	}

	// Keeping all of it, on a computer of its own.
	q := &leaving{pretend: computer(), left: []updates.Leftover{{Place: base, Within: "two"}}}
	q.software = []model.Package{{Kind: "windows", Name: "7-Zip 26.01 (x64)", ID: "7zip.7zip", Version: "26.01"}}
	h, typed, _ = servingOn(t, q)
	if code, _, errs := typed("uninstall", "winget|7zip.7zip"); code != 0 {
		t.Fatalf("uninstall: %d %q", code, errs)
	}
	for range 200 {
		if len(h.State().Left) > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if code, out, errs := typed("leftovers", "--keep", "winget|7zip.7zip"); code != 0 || len(h.State().Left) != 0 {
		t.Errorf("keeping: %d %q %q, left %+v", code, out, errs, h.State().Left)
	}
	if _, err := os.Stat(filepath.Join(base, "two")); err != nil {
		t.Error("a folder that was kept is gone")
	}
}

// Every command says what it is for, in the list of them and by itself.
func TestTheCommandsExplainThemselves(t *testing.T) {
	all := HelpWords()
	for _, name := range everyWord() {
		if explained[name][1] == "" || !strings.Contains(all, "\n  "+name) {
			t.Errorf("%s is not explained in the list of commands", name)
		}
	}
	if len(explained) != len(everyWord()) {
		t.Errorf("%d commands are explained and there are %d", len(explained), len(everyWord()))
	}
	if !Helps([]string{"home", "help"}) || !Helps([]string{"home", "--help"}) || Helps([]string{"home", "status"}) {
		t.Error("help is not told from a command")
	}
	_, typed, _ := serving(t, computer())
	code, out, errs := typed("skip", "--help")
	if code != 0 || errs != "" || !strings.HasPrefix(out, "patchbreech home skip KEY\n") || !strings.Contains(out, "  --back\n") || !strings.Contains(out, "  --json\n") {
		t.Errorf("skip --help: %d %q %q", code, out, errs)
	}
}

// Every change the page can ask the service for has a command that asks it
// too. What the icon alone tells the service is no command.
func TestEveryActionOfThePageHasACommand(t *testing.T) {
	page, err := os.ReadFile("serve.go")
	if err != nil {
		t.Fatal(err)
	}
	commands, err := os.ReadFile("ask.go")
	if err != nil {
		t.Fatal(err)
	}
	routes := regexp.MustCompile(`(?:give|change)\("([a-z/]+)"`).FindAllSubmatch(page, -1)
	if len(routes) < 20 {
		t.Fatalf("only %d actions of the page were found: the way they are looked for no longer fits it", len(routes))
	}
	for _, m := range routes {
		route := string(m[1])
		if route == "engaged" {
			continue
		}
		// A route is asked by its whole name, or made of the command's own word.
		if !bytes.Contains(commands, []byte(`"/api/`+route+`"`)) && !slices.Contains(asks, route) {
			t.Errorf("the page can ask for %q and no command does", route)
		}
	}
}
