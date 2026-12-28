// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package mcp

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// typedAt types a command of "patchbreech api" at a portal.
func typedAt(portal *httptest.Server, args ...string) (int, string, string) {
	var out, errs bytes.Buffer
	code := apiCommand(args, func(address, keyFile, ca string) (*Portal, error) {
		if keyFile == "none" {
			return nil, errors.New("there is no such file")
		}
		return NewPortal(portal.URL, "pb_made_up", portal.Client()), nil
	}, &out, &errs)
	return code, out.String(), errs.String()
}

// Every request the API's description names has a command, and with it a
// tool unless it is a command alone; and nothing asks for what is not there.
func TestThereIsACommandForEveryRequestOfTheAPI(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "docs", "openapi.json"))
	if err != nil {
		t.Fatal(err)
	}
	var described struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(raw, &described); err != nil {
		t.Fatal(err)
	}
	have := map[string]string{}
	for _, tool := range tools {
		request := tool.method + " " + tool.path
		if other := have[request]; other != "" {
			t.Errorf("%s and %s are the same request, %s", other, tool.name, request)
		}
		have[request] = tool.name
	}
	requests := 0
	for path, methods := range described.Paths {
		for method := range methods {
			requests++
			request := strings.ToUpper(method) + " " + path
			if have[request] == "" {
				t.Errorf("the API has %s, and no command or tool asks it", request)
			}
			delete(have, request)
		}
	}
	if requests < 22 {
		t.Fatalf("only %d requests were read from the description", requests)
	}
	for request, name := range have {
		t.Errorf("%s asks for %s, which the API's description does not name", name, request)
	}
	// What is a command alone is the description itself. The two requests
	// whose answer is a secret, a token for adding devices and one for a
	// provider that makes accounts, are tools that have to be told a file
	// for it, and are ones to ask a person about.
	for _, tool := range tools {
		if tool.onlyCommand != (tool.name == "openapi" || tool.name == "metrics") {
			t.Errorf("%s: a command alone is %v", tool.name, tool.onlyCommand)
		}
		if (tool.secret != "") != (tool.name == "create_enrollment_token" || tool.name == "set_account_provisioning") {
			t.Errorf("%s: its answer holds the secret %q", tool.name, tool.secret)
		}
	}
	for _, tool := range forAssistants() {
		if tool.secret == "" {
			continue
		}
		if file, ok := tool.takes("file"); !ok || !file.required || !file.local || !tool.destructive {
			t.Errorf("%s is given to an assistant without having to name a file for its %s", tool.name, tool.secret)
		}
	}
	if len(forAssistants()) != len(tools)-2 {
		t.Errorf("an assistant is given %d tools of %d commands", len(forAssistants()), len(tools))
	}
}

func TestTheHelpOfTheAPIsCommands(t *testing.T) {
	portal := pretended(t, nil)
	code, out, _ := typedAt(portal, "help")
	if code != 0 {
		t.Fatalf("help ended with %d", code)
	}
	for _, tool := range tools {
		if !strings.Contains(out, "\n  "+commandName(tool.name)+" ") {
			t.Errorf("the help does not list %s", commandName(tool.name))
		}
	}
	if !strings.Contains(out, "\nChanging something:\n  check-device ") {
		t.Errorf("the help does not set what changes something apart:\n%s", out)
	}
	if code, same, _ := typedAt(portal); code != 0 || same != out {
		t.Errorf("no word at all: %d", code)
	}
	code, out, errs := typedAt(portal, "install-updates", "--help")
	if code != 0 || errs != "" || !strings.HasPrefix(out, "patchbreech api install-updates --id ID [--updates security|all|match] ") ||
		!strings.Contains(out, "CHANGES SOMETHING.") || !strings.Contains(out, "\n  --restart\n") || !strings.Contains(out, "\n  --portal\n") {
		t.Errorf("a command's help: %d %q %q", code, out, errs)
	}
	if code, out, _ := typedAt(portal, "list-devices", "--help"); code != 0 || !strings.Contains(out, "\n  --all\n") {
		t.Errorf("a list's help: %d %q", code, out)
	}
	code, _, errs = typedAt(portal, "list-devcies")
	if code != exitWrong || !strings.Contains(errs, `"list-devcies" is no command of patchbreech api`) {
		t.Errorf("a word that is no command: %d %q", code, errs)
	}
}

func TestACommandAsksThePortal(t *testing.T) {
	portal := pretended(t, nil)

	// A page of a list, with where the next one begins.
	code, out, errs := typedAt(portal, "list-devices", "--limit", "1")
	var page struct {
		Total  int                 `json:"total"`
		Next   string              `json:"next_after"`
		Result []map[string]string `json:"result"`
	}
	if err := json.Unmarshal([]byte(out), &page); code != 0 || err != nil || page.Total != 2 || page.Next != "1" || len(page.Result) != 1 || page.Result[0]["name"] != "web-1" {
		t.Errorf("a page: %d %q %q", code, out, errs)
	}
	// The name with an underscore, as the tool has it, is taken too.
	if code, same, _ := typedAt(portal, "list_devices", "--limit=1"); code != 0 || same != out {
		t.Errorf("the tool's own name: %d %q", code, same)
	}
	// The whole list, page after page.
	code, out, errs = typedAt(portal, "list-devices", "--all")
	var whole []map[string]string
	if err := json.Unmarshal([]byte(out), &whole); code != 0 || err != nil || len(whole) != 2 || whole[0]["name"] != "web-500" {
		t.Errorf("the whole list: %d %q %q", code, out, errs)
	}

	// What the portal refuses is said in its words, and ends with 1.
	code, out, errs = typedAt(portal, "install-updates", "--id", "d1", "--updates", "security")
	if code != exitRefused || out != "" || !strings.Contains(errs, "the portal refused this: this key needs the permission install") {
		t.Errorf("a refusal: %d %q %q", code, out, errs)
	}
	// A redirect is not followed, so the key goes nowhere else.
	if code, _, errs := typedAt(portal, "list-tags"); code != exitRefused || !strings.Contains(errs, "the portal answered 302") {
		t.Errorf("a redirect: %d %q", code, errs)
	}
	if code, _, errs := typedAt(portal, "overview", "--api-key-file", "none"); code != exitRefused || !strings.Contains(errs, "there is no such file") {
		t.Errorf("a key that cannot be read: %d %q", code, errs)
	}

	// What is typed wrong never reaches the portal, which fails this test
	// when it is asked for anything it does not expect.
	for name, typed := range map[string][]string{
		"needs the argument":     {"install-updates", "--updates", "security"},
		"updates is one of":      {"install-updates", "--id", "d1", "--updates", "everything"},
		"a whole number":         {"list-devices", "--limit", "some"},
		"takes options alone":    {"get-device", "d1"},
		"as KIND|NAME":           {"install-updates", "--id", "d1", "--items", "openssl"},
		"flag provided but not":  {"overview", "--days", "30"},
		"there is nothing with":  {"get-device", "--id", "../jobs"},
		"window-minutes":         {"create-job", "--title", "t", "--window-minutes", "soon"},
		"needs the argument \"t": {"create-job", "--tags", "web,db"},
	} {
		code, out, errs := typedAt(portal, typed...)
		wrong := exitWrong
		if name == "there is nothing with" {
			wrong = exitRefused // the client refuses it before anything is sent
		}
		if code != wrong || out != "" || !strings.Contains(errs, name) {
			t.Errorf("%v: %d %q %q, want %d and %q", typed, code, out, errs, wrong, name)
		}
	}
}

// What a command takes becomes what the API takes: lists, updates by kind
// and name, numbers and switches.
func TestWhatACommandSends(t *testing.T) {
	var got map[string]any
	asked := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method+" "+r.URL.Path != "POST /api/v2/jobs" || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("asked for %s %s as %q", r.Method, r.URL.Path, r.Header.Get("Content-Type"))
		}
		d := json.NewDecoder(r.Body)
		d.UseNumber()
		if err := d.Decode(&got); err != nil {
			t.Error(err)
		}
		w.WriteHeader(201)
		io.WriteString(w, `{"job":"j9"}`)
	}))
	defer asked.Close()
	code, out, errs := typedAt(asked, "create-job", "--title", "Web servers", "--tags", "web, db", "--tags", "edge", "--updates", "match", "--match", "openssl*",
		"--items", "apt|openssl", "--items", "container|nginx:1", "--refresh", "--window-minutes", "90", "--approve=false", "--restart", "if-required")
	if code != 0 || !strings.Contains(out, `"job": "j9"`) {
		t.Fatalf("%d %q %q", code, out, errs)
	}
	want := `{"approve":false,"items":[{"name":"openssl","provider":"apt"},{"name":"nginx:1","provider":"container"}],"match":"openssl*","refresh":true,"restart":"if-required","tags":["web","db","edge"],"title":"Web servers","updates":"match","window_minutes":90}`
	if b, _ := json.Marshal(got); string(b) != want {
		t.Errorf("sent %s\nwant %s", b, want)
	}
}
