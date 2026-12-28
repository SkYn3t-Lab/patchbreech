// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"
)

// pretended is a portal that answers a list of devices a page at a time,
// refuses installs and keeps a check waiting until it is let go.
func pretended(t *testing.T, held chan struct{}) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer pb_made_up" {
			w.WriteHeader(401)
			io.WriteString(w, `{"error":"send an API key"}`)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v2/devices":
			if r.URL.Query().Get("after") == "" {
				w.Header().Set("Link", `</api/v2/devices?after=1&limit=1>; rel="next"`)
			}
			w.Header().Set("X-Total-Count", "2")
			io.WriteString(w, "[\n  {\"name\": \"web-"+r.URL.Query().Get("limit")+"\"}\n]\n")
		case "POST /api/v2/devices/d1/install":
			var body map[string]any
			if json.NewDecoder(r.Body).Decode(&body) != nil || body["updates"] != "security" || len(body) != 1 {
				t.Errorf("the install's body is %v", body)
			}
			w.WriteHeader(403)
			io.WriteString(w, `{"error":"this key needs the permission install at the level write, and has no access to it"}`)
		case "POST /api/v2/devices/d1/check":
			<-held
			w.WriteHeader(201)
			io.WriteString(w, `{"job":"j1"}`)
		case "GET /api/v2/tags":
			http.Redirect(w, r, "http://elsewhere.example/", http.StatusFound)
		default:
			t.Errorf("the portal was asked for %s %s", r.Method, r.URL)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

// talk starts a server on pipes and returns a way to write a line to it and
// one to read its next message.
func talk(t *testing.T, portal *httptest.Server) (func(string), func() map[string]any) {
	in, toServer := io.Pipe()
	fromServer, out := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- New(NewPortal(portal.URL, "pb_made_up", portal.Client())).Serve(context.Background(), in, out)
		out.Close()
	}()
	answers := bufio.NewReader(fromServer)
	t.Cleanup(func() {
		toServer.Close()
		if rest, _ := io.ReadAll(answers); len(rest) > 0 {
			t.Errorf("messages nothing asked for: %s", rest)
		}
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(10 * time.Second):
			t.Error("the server did not end with its input")
		}
	})
	send := func(line string) {
		if _, err := io.WriteString(toServer, line+"\n"); err != nil {
			t.Fatal(err)
		}
	}
	next := func() map[string]any {
		line, err := answers.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil || m["jsonrpc"] != "2.0" {
			t.Fatalf("not a message: %q", line)
		}
		return m
	}
	return send, next
}

// words is a tool's answer: its text and whether it is an error.
func words(t *testing.T, m map[string]any) (string, bool) {
	r, ok := m["result"].(map[string]any)
	if !ok {
		t.Fatalf("no result: %v", m)
	}
	return r["content"].([]any)[0].(map[string]any)["text"].(string), r["isError"].(bool)
}

func code(m map[string]any) int {
	e, _ := m["error"].(map[string]any)
	c, _ := e["code"].(float64)
	return int(c)
}

func call(id, name, args string) string {
	return `{"jsonrpc":"2.0","id":` + id + `,"method":"tools/call","params":{"name":"` + name + `","arguments":` + args + `}}`
}

func TestTheHandshakeAndTheTools(t *testing.T) {
	send, next := talk(t, pretended(t, nil))

	send(`{"jsonrpc":"2.0","id":0,"method":"tools/list"}`)
	if m := next(); code(m) != codeParams {
		t.Errorf("tools were listed before initialize: %v", m)
	}
	send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"1999-01-01","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`)
	r := next()["result"].(map[string]any)
	if r["protocolVersion"] != "2025-11-25" || r["capabilities"].(map[string]any)["tools"] == nil || r["resultType"] != nil {
		t.Errorf("initialize: %v", r)
	}
	send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	send(`{"jsonrpc":"2.0","id":2,"method":"ping"}`)
	if m := next(); m["id"] != 2.0 || m["result"] == nil {
		t.Errorf("ping: %v", m)
	}
	send(`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`)
	names := regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)
	all := next()["result"].(map[string]any)["tools"].([]any)
	if len(all) != len(forAssistants()) {
		t.Fatalf("%d tools listed of %d", len(all), len(forAssistants()))
	}
	for i, x := range all {
		x := x.(map[string]any)
		writes := !x["annotations"].(map[string]any)["readOnlyHint"].(bool)
		if !names.MatchString(x["name"].(string)) || writes != forAssistants()[i].writes() || writes != strings.HasPrefix(x["description"].(string), "CHANGES SOMETHING.") {
			t.Errorf("the tool %v", x)
		}
	}

	// A read, and its second page.
	send(call("4", "list_devices", `{}`))
	got, isError := words(t, next())
	if isError || got != `{"total":2,"next_after":"1","result":[{"name":"web-50"}]}` {
		t.Errorf("the first page: %v %s", isError, got)
	}
	send(call(`"five"`, "list_devices", `{"limit":1,"after":"1"}`))
	if got, isError = words(t, next()); isError || got != `{"total":2,"result":[{"name":"web-1"}]}` {
		t.Errorf("the second page: %v %s", isError, got)
	}

	// A write the key may not make is an error in the portal's words.
	send(call("6", "install_updates", `{"id":"d1","updates":"security"}`))
	if got, isError = words(t, next()); !isError || got != "the portal refused this: this key needs the permission install at the level write, and has no access to it" {
		t.Errorf("the refusal: %v %s", isError, got)
	}
	// A redirect is not followed: the key goes nowhere else.
	send(call("7", "list_tags", `{}`))
	if got, isError = words(t, next()); !isError || !strings.HasPrefix(got, "the portal answered 302") {
		t.Errorf("a redirect: %v %s", isError, got)
	}
	// Arguments a tool does not take never reach the portal.
	for _, c := range [][2]string{{"get_device", `{}`}, {"get_device", `{"id":".."}`}, {"get_device", `{"id":5}`}, {"list_devices", `{"limit":"5"}`},
		{"list_devices", `{"x":1}`}, {"job_action", `{"id":"j","action":"delete"}`}, {"install_updates", `{"id":"d1","items":[{"name":"curl"}]}`}} {
		send(call("8", c[0], c[1]))
		if got, isError = words(t, next()); !isError {
			t.Errorf("%s %s was taken: %s", c[0], c[1], got)
		}
	}
}

func TestTheNewerRevision(t *testing.T) {
	send, next := talk(t, pretended(t, nil))
	meta := `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}`

	send(`{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{` + meta + `}}`)
	r := next()["result"].(map[string]any)
	if r["resultType"] != "complete" || r["ttlMs"] == nil || r["cacheScope"] != "private" || r["supportedVersions"].([]any)[0] != "2026-07-28" {
		t.Errorf("discover: %v", r)
	}
	send(`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{` + meta + `}}`)
	if r = next()["result"].(map[string]any); r["resultType"] != "complete" || r["ttlMs"] == nil {
		t.Errorf("tools/list: %v", r["resultType"])
	}
	send(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"list_devices",` + meta + `}}`)
	m := next()
	if got, isError := words(t, m); isError || !strings.Contains(got, "web-50") || m["result"].(map[string]any)["resultType"] != "complete" {
		t.Errorf("a call: %v", m)
	}
	send(`{"jsonrpc":"2.0","id":4,"method":"tools/list","params":{` + strings.Replace(meta, "2026-07-28", "1900-01-01", 1) + `}}`)
	if m = next(); code(m) != codeUnknownVersion {
		t.Errorf("an unknown version: %v", m)
	}
	send(`{"jsonrpc":"2.0","id":5,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}}}`)
	if m = next(); code(m) != codeParams {
		t.Errorf("no capabilities: %v", m)
	}
}

func TestWhatIsNotARequest(t *testing.T) {
	send, next := talk(t, pretended(t, nil))
	send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	next()
	for _, c := range []struct {
		line string
		want int
	}{
		{`{"jsonrpc":`, codeParse},
		{`[{"jsonrpc":"2.0","id":1,"method":"ping"}]`, codeRequest},
		{`{"id":1,"method":"ping"}`, codeRequest},
		{`{"jsonrpc":"2.0","id":null,"method":"x"}`, codeRequest},
		{`{"jsonrpc":"2.0","id":1,"method":"x"}`, codeNoMethod},
		{`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"none"}}`, codeParams},
		{`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"overview","arguments":[1]}}`, codeParams},
		{`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":7}`, codeParams},
		{`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"cursor":"x"}}`, codeParams},
		{`{"jsonrpc":"2.0","id":1,"method":"ping","params":{"x":"` + strings.Repeat("a", lineMost) + `"}}`, codeRequest},
	} {
		send(c.line)
		if m := next(); code(m) != c.want {
			t.Errorf("%.80s: %v, not %v", c.line, code(m), c.want)
		}
	}
	// Notifications, blank lines and answers are not answered.
	send(``)
	send(`{"jsonrpc":"2.0","method":"notifications/unknown"}`)
	send(`{"jsonrpc":"2.0","id":9,"result":{}}`)
	send(`{"jsonrpc":"2.0","id":2,"method":"ping"}`)
	if m := next(); m["id"] != 2.0 {
		t.Errorf("after them: %v", m)
	}
}

// A canceled call is not answered, and others are while it waits.
func TestACanceledCall(t *testing.T) {
	held := make(chan struct{})
	portal := pretended(t, held)
	t.Cleanup(func() { close(held) })
	send, next := talk(t, portal)
	send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	next()
	send(call("2", "check_device", `{"id":"d1"}`))
	send(`{"jsonrpc":"2.0","id":3,"method":"ping"}`)
	if m := next(); m["id"] != 3.0 {
		t.Errorf("while a call waits: %v", m)
	}
	send(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":2}}`)
	// The portal still holds the check, so an answer to the canceled call
	// would have to come before this one.
	send(`{"jsonrpc":"2.0","id":4,"method":"ping"}`)
	if m := next(); m["id"] != 4.0 {
		t.Errorf("after the call was canceled: %v", m)
	}
}
