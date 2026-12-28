// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/mcp"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// An assistant that runs somewhere else is served the tools at the portal's
// own address, with a key's permissions and no others.
func TestAnAssistantAsksOverHTTP(t *testing.T) {
	defer logs.Reset()
	Assistants = mcp.Answer
	defer func() { Assistants = nil }()
	s := newSite(t)
	tok, _ := s.p.NewEnrollToken()
	id, secret, err := s.p.Enroll(tok, "web-01")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.p.Accept(id, secret, &model.Report{Hostname: "web-01", OS: "linux", Arch: "amd64", Agent: "a"}); err != nil {
		t.Fatal(err)
	}
	s.account("alex", "admin")
	reads := s.key("alex", KeyScope{Grants: map[string]string{areaDevices: levelRead}, Devices: devicesAll})

	type answer struct {
		ID     any `json:"id"`
		Result struct {
			Version string `json:"protocolVersion"`
			Tools   []struct{ Name string }
			Content []struct{ Text string }
			IsError bool
		}
		Error struct {
			Code    int
			Message string
		}
	}
	post := func(body string, headers ...string) (int, answer, http.Header) {
		t.Helper()
		req, _ := http.NewRequest("POST", s.srv.URL+"/mcp", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Authorization", "Bearer "+reads)
		for i := 0; i+1 < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		var a answer
		// Who is not let in gets the API's own answer and none of the protocol's.
		let := resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusUnsupportedMediaType
		if let && len(raw) > 0 && json.Unmarshal(raw, &a) != nil {
			t.Fatalf("%d and no JSON: %s", resp.StatusCode, raw)
		}
		if resp.Header.Get("Mcp-Session-Id") != "" {
			t.Error("a session was given out")
		}
		return resp.StatusCode, a, resp.Header
	}

	// The revision with a handshake.
	code, a, _ := post(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"x","version":"1"}}}`)
	if code != 200 || a.Result.Version != "2025-11-25" {
		t.Errorf("initialize: %d %+v", code, a)
	}
	old := []string{"MCP-Protocol-Version", "2025-11-25"}
	if code, _, _ := post(`{"jsonrpc":"2.0","method":"notifications/initialized"}`, old...); code != 202 {
		t.Errorf("a notice: %d", code)
	}
	code, a, _ = post(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, old...)
	var names []string
	for _, one := range a.Result.Tools {
		names = append(names, one.Name)
	}
	if code != 200 || !slices.Contains(names, "list_devices") || !slices.Contains(names, "install_updates") {
		t.Errorf("the tools: %d %v", code, names)
	}
	for _, no := range []string{"create_enrollment_token", "create_account", "set_account_password", "openapi"} {
		if slices.Contains(names, no) {
			t.Errorf("%s is offered, which uses a file of the portal's machine", no)
		}
	}
	code, a, _ = post(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"list_devices","arguments":{}}}`, old...)
	if code != 200 || a.Result.IsError || len(a.Result.Content) != 1 || !strings.Contains(a.Result.Content[0].Text, "web-01") {
		t.Errorf("the devices: %d %+v", code, a)
	}
	// What the key may not do is refused in the portal's words.
	code, a, _ = post(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"restart_device","arguments":{"id":"`+id+`"}}}`, old...)
	if code != 200 || !a.Result.IsError || !strings.Contains(a.Result.Content[0].Text, "the portal refused this") {
		t.Errorf("a restart with a key that reads: %d %+v", code, a)
	}

	// The revision that says everything with each request, headers too.
	meta := `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}`
	call := `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"list_devices","arguments":{},` + meta + `}}`
	with := func(method, name string) []string {
		return []string{"MCP-Protocol-Version", "2026-07-28", "Mcp-Method", method, "Mcp-Name", name}
	}
	if code, a, _ = post(call, with("tools/call", "list_devices")...); code != 200 || a.Result.IsError || len(a.Result.Content) != 1 {
		t.Errorf("a call of the newer revision: %d %+v", code, a)
	}
	if code, _, _ = post(call, with("tools/call", "=?base64?bGlzdF9kZXZpY2Vz?=")...); code != 200 {
		t.Errorf("a name packed as Base64: %d", code)
	}
	for what, headers := range map[string][]string{
		"no headers":             nil,
		"another tool's name":    with("tools/call", "get_device"),
		"another method":         with("tools/list", "list_devices"),
		"another version":        {"MCP-Protocol-Version", "2025-11-25", "Mcp-Method", "tools/call", "Mcp-Name", "list_devices"},
		"a broken Base64 string": with("tools/call", "=?base64?###?="),
	} {
		if code, a, _ := post(call, headers...); code != 400 || a.Error.Code != -32020 || a.ID != 5.0 {
			t.Errorf("%s: %d %+v", what, code, a)
		}
	}
	if code, a, _ = post(`{"jsonrpc":"2.0","id":6,"method":"resources/list","params":{`+meta+`}}`, with("resources/list", "")...); code != 404 || a.Error.Code != -32601 {
		t.Errorf("a method there is none of: %d %+v", code, a)
	}
	if code, a, _ = post(`{"jsonrpc":"2.0","id":7,"method":"tools/list"}`, "MCP-Protocol-Version", "2024-01-01"); code != 400 || a.Error.Code != -32022 {
		t.Errorf("a version there is none of: %d %+v", code, a)
	}

	// Who is let in at all.
	list := `{"jsonrpc":"2.0","id":8,"method":"tools/list"}`
	if code, _, h := post(list, "Authorization", "Bearer pb_nobody"); code != 401 || !strings.HasPrefix(h.Get("WWW-Authenticate"), "Bearer") {
		t.Errorf("a key nobody made: %d %q", code, h.Get("WWW-Authenticate"))
	}
	if code, _, _ := post(list, "Origin", "https://elsewhere.example"); code != 403 {
		t.Errorf("the page of another site: %d", code)
	}
	if code, _, _ := post(list, "Origin", s.srv.URL); code != 200 {
		t.Errorf("a page of the portal's own: %d", code)
	}
	if code, _, _ := post(list, "Content-Type", "text/plain"); code != 415 {
		t.Errorf("a message that is not said to be JSON: %d", code)
	}
	if code, a, _ := post("{"); code != 400 || a.Error.Code != -32700 {
		t.Errorf("no JSON: %d %+v", code, a)
	}
	if resp, err := http.Get(s.srv.URL + "/mcp"); err != nil || resp.StatusCode != 405 {
		t.Errorf("a GET: %v %v", resp, err)
	} else {
		resp.Body.Close()
	}
}
