// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package home

import (
	"bufio"
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/mcp"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// An assistant has a tool for every command, and no other.
func TestTheToolsAreTheCommands(t *testing.T) {
	var names []string
	// A name of this program's own, such as untilEnded, once got into what an
	// assistant reads.
	ofTheCode := regexp.MustCompile(`\b[a-z]+[A-Z][A-Za-z]*`)
	for _, tool := range homeTools {
		names = append(names, tool.Name)
		says := tool.Title + " " + tool.About
		for _, a := range tool.Args {
			says += " " + a.About
		}
		if word := ofTheCode.FindString(says); word != "" {
			t.Errorf("the tool %s speaks of %s", tool.Name, word)
		}
		if tool.Title == "" || tool.About == "" {
			t.Errorf("the tool %s does not say what it is", tool.Name)
		}
		for _, a := range tool.Args {
			if a.About == "" || !slices.Contains([]string{"string", "boolean", "strings"}, a.Kind) {
				t.Errorf("the argument %s of %s: %q, %q", a.Name, tool.Name, a.Kind, a.About)
			}
		}
	}
	want := slices.Clone(asks)
	slices.Sort(want)
	slices.Sort(names)
	if !slices.Equal(names, want) {
		t.Errorf("the tools are %v and the commands %v", names, want)
	}
	// What removes something or ends what runs is marked, so that an
	// assistant's program asks its person first.
	var marked []string
	for _, tool := range homeTools {
		if tool.Destructive {
			marked = append(marked, tool.Name)
			if !tool.Changes {
				t.Errorf("%s is marked as destructive and not as changing", tool.Name)
			}
		}
	}
	slices.Sort(marked)
	if want := []string{"install", "leftovers", "restart", "rollback", "uninstall"}; !slices.Equal(marked, want) {
		t.Errorf("marked as destructive: %v, want %v", marked, want)
	}
	for _, name := range []string{"status", "updates", "programs", "history"} {
		at := slices.IndexFunc(homeTools, func(t mcp.Tool) bool { return t.Name == name })
		if homeTools[at].Changes {
			t.Errorf("%s only reads and is marked as changing", name)
		}
	}
}

func TestAToolIsTypedAsItsCommand(t *testing.T) {
	for _, c := range []struct {
		name string
		args map[string]any
		want []string
	}{
		{"status", nil, []string{"--json"}},
		{"install", map[string]any{"all": true}, []string{"--json", "--all", "--no-wait"}},
		{"install", map[string]any{"keys": []any{"a|b", "c|d"}, "wait": true}, []string{"--json", "a|b", "c|d"}},
		{"install", map[string]any{"security": true, "at": "2026-12-31T03:00"}, []string{"--json", "--security", "--at=2026-12-31T03:00"}},
		// A value that reads as an option is its option's value all the same.
		{"install", map[string]any{"all": true, "at": "--help"}, []string{"--json", "--all", "--at=--help"}},
		{"skip", map[string]any{"key": "a|b", "back": true}, []string{"--json", "--back", "a|b"}},
		{"policy", map[string]any{"key": "a|b", "way": "manual"}, []string{"--json", "a|b", "manual"}},
		{"source", map[string]any{"key": "a|b", "address": "https://example.com/", "keep": true}, []string{"--json", "--keep", "a|b", "https://example.com/"}},
		{"leftovers", map[string]any{"key": "a|b", "delete": true, "folders": []any{"/x"}}, []string{"--json", "--delete", "a|b", "/x"}},
		{"notifications", map[string]any{"when": "off"}, []string{"--json", "off"}},
		{"uninstall", map[string]any{"key": "a|b"}, []string{"--json", "--no-wait", "a|b"}},
		{"schedule", map[string]any{"from": "02:15", "days": "mon,thu"}, []string{"--json", "--days=mon,thu", "--from=02:15"}},
	} {
		if got, err := toolWords(c.name, c.args); err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s %v is typed as %q (%v), want %q", c.name, c.args, got, err, c.want)
		}
	}
	// Nothing an assistant sends as a name is read as an option.
	for _, c := range []struct {
		name string
		args map[string]any
	}{
		{"skip", map[string]any{"key": "--back"}},
		{"install", map[string]any{"keys": []any{"winget|7-Zip", "--all"}}},
		{"uninstall", map[string]any{"key": "-h"}},
		{"leftovers", map[string]any{"key": "winget|7-Zip", "delete": true, "folders": []any{"--keep"}}},
		{"source", map[string]any{"key": "winget|7-Zip", "address": "--drop"}},
	} {
		if got, err := toolWords(c.name, c.args); err == nil {
			t.Errorf("%s %v was typed as %q", c.name, c.args, got)
		}
	}
}

func TestAToolDoesWhatItsCommandDoes(t *testing.T) {
	toolLooks = 5 * time.Millisecond
	t.Cleanup(func() { toolLooks = 2 * time.Second })
	p := computer()
	p.software = []model.Package{{Kind: "windows", Name: "Notepad++", Version: "8.8", ID: "Notepad++.Notepad++"}}
	h, folder, port, _ := servingAt(t, p)
	call := func(name string, args map[string]any) (string, error) { return callTool(name, args, folder, port) }

	said, err := call("status", nil)
	var s State
	if err != nil || json.Unmarshal([]byte(said), &s) != nil || len(s.Updates) != 5 {
		t.Fatalf("status: %v %q", err, said)
	}
	if _, err := call("skip", map[string]any{"key": "winget|7-Zip"}); err != nil || h.kept.Skipped["winget|7-Zip"] == "" {
		t.Errorf("skip: %v", err)
	}
	if _, err := call("skip", map[string]any{"key": "winget|7-Zip", "back": true}); err != nil || h.kept.Skipped["winget|7-Zip"] != "" {
		t.Errorf("skip back: %v, kept %q", err, h.kept.Skipped["winget|7-Zip"])
	}
	if _, err := call("policy", map[string]any{"key": "winget|Notepad++.Notepad++", "way": "manual"}); err != nil || h.kept.Policy["winget|Notepad++.Notepad++"] != Manual {
		t.Errorf("policy: %v", err)
	}
	if _, err := call("schedule", map[string]any{"from": "02:15", "days": "mon,thu", "every": "week"}); err != nil || h.State().Schedule.From != "02:15" {
		t.Errorf("schedule: %v, from %s", err, h.State().Schedule.From)
	}
	if _, err := call("notifications", map[string]any{"when": "off"}); err != nil || h.kept.Tell != "off" {
		t.Errorf("notifications: %v", err)
	}
	said, err = call("install", map[string]any{"keys": []any{"winget|Notepad++"}, "wait": true})
	var w Work
	if err != nil || json.Unmarshal([]byte(said), &w) != nil || w.State["winget|Notepad++"] != "installed" {
		t.Errorf("install: %v %q", err, said)
	}
	// What the command refuses, the tool refuses with the same words.
	if _, err := call("install", map[string]any{"keys": []any{"winget|Nothing"}}); err == nil || !strings.Contains(err.Error(), "no update with the key") {
		t.Errorf("an update that is not there: %v", err)
	}
	if _, err := call("uninstall", map[string]any{"key": "windows|Nothing", "wait": true}); err == nil || !strings.Contains(err.Error(), "cannot be uninstalled") {
		t.Errorf("a program that is not there: %v", err)
	}
	if _, err := call("install", nil); err == nil || !strings.Contains(err.Error(), "Say which updates") {
		t.Errorf("an install of nothing named: %v", err)
	}
	// A name that reads as an option installs nothing.
	if _, err := call("install", map[string]any{"keys": []any{"--all"}, "wait": true}); err == nil || !strings.Contains(err.Error(), "begins with a dash") {
		t.Errorf("a key that reads as an option: %v", err)
	}
	if len(h.State().Updates) != 4 {
		t.Errorf("%d updates wait after one was installed, want 4", len(h.State().Updates))
	}
}

// The whole way an assistant goes: it opens, lists the tools, calls one,
// and is refused what a tool does not take.
func TestAnAssistantIsServedTheTools(t *testing.T) {
	_, folder, port, _ := servingAt(t, computer())
	server := mcp.NewFor(toolsAbout, homeTools, func(_ context.Context, name string, args map[string]any) (string, error) {
		return callTool(name, args, folder, port)
	})
	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"a test","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"updates","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"policy","arguments":{"key":"winget|Notepad++.Notepad++","way":"sometimes"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"status","arguments":{"portal":"https://example.com"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"format_disk","arguments":{}}}`,
	}, "\n") + "\n"
	var out bytes.Buffer
	if err := server.Serve(context.Background(), strings.NewReader(in), &out); err != nil {
		t.Fatal(err)
	}
	answers := map[int]map[string]any{}
	lines := bufio.NewScanner(&out)
	lines.Buffer(nil, 4<<20)
	for lines.Scan() {
		var a struct {
			ID     int
			Result map[string]any
			Error  map[string]any
		}
		if err := json.Unmarshal(lines.Bytes(), &a); err != nil {
			t.Fatalf("not JSON: %s", lines.Text())
		}
		if a.Error != nil {
			a.Result = map[string]any{"refused": a.Error["message"]}
		}
		answers[a.ID] = a.Result
	}
	if got := fmt.Sprint(answers[1]["instructions"]); got != toolsAbout {
		t.Errorf("the assistant is told: %q", got)
	}
	listed, _ := answers[2]["tools"].([]any)
	if len(listed) != len(asks) {
		t.Fatalf("%d tools are listed and there are %d commands", len(listed), len(asks))
	}
	for _, one := range listed {
		tool := one.(map[string]any)
		hints := tool["annotations"].(map[string]any)
		if tool["name"] == "uninstall" && (hints["destructiveHint"] != true || hints["readOnlyHint"] != false) {
			t.Errorf("uninstall is listed as %v", hints)
		}
		if tool["name"] == "status" && hints["readOnlyHint"] != true {
			t.Errorf("status is listed as %v", hints)
		}
	}
	text := func(id int) (string, bool) {
		content, _ := answers[id]["content"].([]any)
		if len(content) == 0 {
			return fmt.Sprint(answers[id]), true
		}
		failed, _ := answers[id]["isError"].(bool)
		return fmt.Sprint(content[0].(map[string]any)["text"]), failed
	}
	if said, failed := text(3); failed || !strings.Contains(said, `"winget|Notepad++"`) {
		t.Errorf("updates: %v %s", failed, said)
	}
	if said, failed := text(4); !failed || !strings.Contains(said, "automatic, manual, excluded") {
		t.Errorf("a way that is none: %v %s", failed, said)
	}
	if said, failed := text(5); !failed || !strings.Contains(said, `takes no argument "portal"`) {
		t.Errorf("an argument the tool does not take: %v %s", failed, said)
	}
	if said, failed := text(6); !failed {
		t.Errorf("a tool that is none was called: %s", said)
	}
}

// A program that holds the key changes things with it and no cookie, and
// nothing else is let in by that header.
func TestAProgramAsksWithTheKey(t *testing.T) {
	h, _, port, _ := servingAt(t, computer())
	key := hex.EncodeToString([]byte(strings.Repeat("k", 32)))
	kind := "application/json"
	ask := func(method, path, bearer, origin, body string) (int, string) {
		t.Helper()
		r, err := http.NewRequest(method, "http://127.0.0.1:"+strconv.Itoa(port)+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if bearer != "" {
			r.Header.Set("Authorization", bearer)
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if kind != "" {
			r.Header.Set("Content-Type", kind)
		}
		a, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer a.Body.Close()
		said, _ := io.ReadAll(a.Body)
		return a.StatusCode, string(said)
	}
	if code, said := ask("POST", "/api/skip", "Bearer "+key, "", `{"key":"winget|7-Zip"}`); code != 200 || h.kept.Skipped["winget|7-Zip"] == "" {
		t.Errorf("with the key: %d %s", code, said)
	}
	for name, bearer := range map[string]string{
		"no key":            "",
		"another key":       "Bearer " + hex.EncodeToString([]byte(strings.Repeat("x", 32))),
		"the start of it":   "Bearer " + key[:40],
		"an empty one":      "Bearer ",
		"in another scheme": "Basic " + key,
		"in small letters":  "bearer " + key,
	} {
		if code, said := ask("POST", "/api/skip/back", bearer, "", `{"key":"winget|7-Zip"}`); code != http.StatusForbidden {
			t.Errorf("%s was let in: %d %s", name, code, said)
		}
	}
	// A page of another site that somehow sent a wrong key gains nothing
	// from naming this service as where it comes from.
	if code, _ := ask("POST", "/api/skip/back", "Bearer nothing", "http://127.0.0.1:"+strconv.Itoa(port), `{"key":"winget|7-Zip"}`); code != http.StatusForbidden {
		t.Errorf("a wrong key with this service's own origin was let in: %d", code)
	}
	if h.kept.Skipped["winget|7-Zip"] == "" {
		t.Error("something that was refused changed what is skipped")
	}
	if code, said := ask("GET", "/api/state", "Bearer "+key, "", ""); code != 200 || !strings.Contains(said, `"may":true`) {
		t.Errorf("reading with the key: %d %.200s", code, said)
	}
	// What is no JSON by its own word is not read, whoever sends it.
	for _, kind = range []string{"", "text/plain", "application/x-www-form-urlencoded", "application/jsonp"} {
		if code, said := ask("POST", "/api/skip/back", "Bearer "+key, "", `{"key":"winget|7-Zip"}`); code != http.StatusUnsupportedMediaType {
			t.Errorf("a request that says it is %q was read: %d %s", kind, code, said)
		}
	}
	kind = "application/json; charset=utf-8"
	if code, said := ask("POST", "/api/skip/back", "Bearer "+key, "", `{"key":"winget|7-Zip"}`); code != 200 {
		t.Errorf("JSON with its character set named: %d %s", code, said)
	}
	if code, _ := ask("POST", "/api/skip", "Bearer "+key, "", `{"key":"winget|7-Zip","as":"root"}`); code != http.StatusBadRequest {
		t.Errorf("a field the service does not know was read: %d", code)
	}
	if code, _ := ask("POST", "/api/skip", "Bearer "+key, "", `{"key":"`+strings.Repeat("x", 2<<20)+`"}`); code != http.StatusBadRequest {
		t.Errorf("a request of 2 MB was read: %d", code)
	}
	// Reading stays open to this computer, as before.
	if code, said := ask("GET", "/api/state", "", "", ""); code != 200 || !strings.Contains(said, `"updates"`) {
		t.Errorf("reading: %d %s", code, said)
	}
}

// The manual lists every route a program may ask, and none there is not.
func TestTheManualListsEveryRoute(t *testing.T) {
	page, err := os.ReadFile("serve.go")
	if err != nil {
		t.Fatal(err)
	}
	manual, err := os.ReadFile(filepath.Join("..", "..", "docs", "HOME.md"))
	if err != nil {
		t.Fatal(err)
	}
	var routes []string
	for _, m := range regexp.MustCompile(`HandleFunc\("(GET|POST) (/api/[a-z/]+)"`).FindAllSubmatch(page, -1) {
		routes = append(routes, string(m[1])+" "+string(m[2]))
	}
	for _, m := range regexp.MustCompile(`(?:give|change)\("([a-z/]+)"`).FindAllSubmatch(page, -1) {
		routes = append(routes, "POST /api/"+string(m[1]))
	}
	if len(routes) < 24 {
		t.Fatalf("only %d routes were found: the way they are looked for no longer fits the service", len(routes))
	}
	named := map[string]bool{}
	for _, m := range regexp.MustCompile("`((?:GET|POST) /api/[a-z/]+)[`?]").FindAllSubmatch(manual, -1) {
		named[string(m[1])] = true
	}
	for _, r := range routes {
		if r == "POST /api/code" {
			continue // the way a browser is let in, which a program does not need
		}
		if !named[r] {
			t.Errorf("docs/HOME.md does not name %s", r)
		}
		delete(named, r)
	}
	for r := range named {
		t.Errorf("docs/HOME.md names %s, which the service does not have", r)
	}
}
