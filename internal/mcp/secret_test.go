// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package mcp

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A token for adding devices never reaches an assistant: the tool has to be
// told a file, the token is written there for its owner alone, and the
// answer holds everything but the token. A file that is there already is
// not written over and nothing is asked; a request that fails leaves no
// file. A command without a file is answered the token, as it always was.
func TestATokenGoesToAFileAndNotIntoTheAnswer(t *testing.T) {
	// A made-up value of a token's shape, 32 characters of hex.
	token := strings.Repeat("0a", 16)
	asked, refuse := 0, false
	portal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		if _, sent := body["file"]; sent || r.Method+" "+r.URL.Path != "POST /api/v2/enrollment-tokens" {
			t.Errorf("the portal was asked %s %s with %v", r.Method, r.URL.Path, body)
		}
		if refuse {
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, `{"error":"this key needs the permission enrollment at the level write, and has no access to it"}`)
			return
		}
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, `{"id":"abc123","label":"the site","uses":2,"used":0,"tags":[],"token":"`+token+`"}`)
	}))
	defer portal.Close()
	p := NewPortal(portal.URL, "pb_made_up", portal.Client())
	named := func(from []tool) tool {
		for _, one := range from {
			if one.name == "create_enrollment_token" {
				return one
			}
		}
		t.Fatal("there is no tool that makes a token")
		return tool{}
	}
	forAssistant, forCommand := named(forAssistants()), named(tools)
	ctx := context.Background()

	if _, err := p.call(ctx, forAssistant, map[string]any{"label": "the site"}); err == nil || !strings.Contains(err.Error(), `needs the argument "file"`) || asked != 0 {
		t.Errorf("an assistant that names no file: %v, and the portal was asked %d times", err, asked)
	}
	file := filepath.Join(t.TempDir(), "token")
	answer, err := p.call(ctx, forAssistant, map[string]any{"label": "the site", "uses": json.Number("2"), "file": file})
	if err != nil || strings.Contains(answer, token) || !strings.Contains(answer, `"id":"abc123"`) || !strings.Contains(answer, `"written_to":`) || asked != 1 {
		t.Errorf("a token made for an assistant: %v, answered %s after %d requests", err, answer, asked)
	}
	if kept, err := os.ReadFile(file); err != nil || string(kept) != token+"\n" {
		t.Errorf("the file holds %q: %v", kept, err)
	}
	if info, err := os.Stat(file); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Errorf("the file is for more than its owner: %v %v", info.Mode().Perm(), err)
	}

	if _, err := p.call(ctx, forAssistant, map[string]any{"file": file}); err == nil || !strings.Contains(err.Error(), "so nothing was asked") || asked != 1 {
		t.Errorf("a file that is there already: %v, and the portal was asked %d times", err, asked)
	}
	if kept, _ := os.ReadFile(file); string(kept) != token+"\n" {
		t.Errorf("the file that was there was written over: %q", kept)
	}

	refuse = true
	other := filepath.Join(t.TempDir(), "refused")
	if _, err := p.call(ctx, forAssistant, map[string]any{"file": other}); err == nil || !strings.Contains(err.Error(), "the portal refused this") {
		t.Errorf("a request the portal refuses: %v", err)
	}
	if _, err := os.Stat(other); !os.IsNotExist(err) {
		t.Errorf("a refused request left its file behind: %v", err)
	}

	refuse = false
	if answer, err := p.call(ctx, forCommand, map[string]any{}); err != nil || !strings.Contains(answer, token) {
		t.Errorf("a command that names no file is answered %s: %v", answer, err)
	}
}

// What a provider may do can be changed without a new token. An assistant
// names a file all the same; it is told what was changed, and no empty file
// is left. When a token is made, it is in the file and not in the answer.
func TestAChangeThatMakesNoNewTokenIsNoFailure(t *testing.T) {
	token := strings.Repeat("0b", 16)
	fresh := false
	portal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method+" "+r.URL.Path != "PUT /api/v2/sign-in-providers/corp/accounts" {
			t.Errorf("the portal was asked %s %s", r.Method, r.URL.Path)
		}
		made := ""
		if fresh {
			made = `,"token":"` + token + `"`
		}
		io.WriteString(w, `{"id":"corp","role":"viewer","accounts":3`+made+`}`)
	}))
	defer portal.Close()
	p := NewPortal(portal.URL, "pb_made_up", portal.Client())
	var one tool
	for _, t := range forAssistants() {
		if t.name == "set_account_provisioning" {
			one = t
		}
	}
	file := filepath.Join(t.TempDir(), "token")
	ask := map[string]any{"id": "corp", "role": "viewer", "file": file}
	answer, err := p.call(context.Background(), one, ask)
	if err != nil || !strings.Contains(answer, `"accounts":3`) || strings.Contains(answer, "written_to") {
		t.Errorf("a change without a new token is answered %s: %v", answer, err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("a change without a new token left a file: %v", err)
	}
	fresh = true
	answer, err = p.call(context.Background(), one, ask)
	if err != nil || strings.Contains(answer, token) || !strings.Contains(answer, "written_to") {
		t.Errorf("a new token is answered %s: %v", answer, err)
	}
	if kept, err := os.ReadFile(file); err != nil || string(kept) != token+"\n" {
		t.Errorf("the file holds %q: %v", kept, err)
	}
}
