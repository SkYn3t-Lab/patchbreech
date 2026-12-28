// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package mcp

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"slices"
	"strings"
	"sync"
)

// The protocol over HTTP: one message a request, answered with one JSON
// object. Nothing is kept between two requests, so no session is given out,
// which both revisions leave to the server. A tool asks the portal's API
// with the very key the request brought, and can do what that key can do.

const (
	codeHeader = -32020 // a header does not say what the message says

	// EndPoint is where a portal answers it.
	EndPoint = "/mcp"
)

// overHTTP is the tools a portal offers at its own address. One that reads or
// writes a file on the machine the tools run on is not among them: over HTTP
// that machine is the portal's, and the file would not be the asker's.
func overHTTP() []tool {
	return slices.DeleteFunc(forAssistants(), func(t tool) bool {
		return t.secret != "" || slices.ContainsFunc(t.args, func(a arg) bool { return a.local })
	})
}

// Answer answers one request to the end point. Whoever calls it has already
// looked at the key and at where the request comes from; client asks the
// portal's API.
func Answer(w http.ResponseWriter, r *http.Request, key string, client *http.Client) {
	var out bytes.Buffer
	s := New(NewPortal("http://portal", key, client))
	s.tools, s.out, s.initialized = overHTTP(), &out, true

	say := func(status int) {
		if out.Len() > 0 {
			w.Header().Set("Content-Type", "application/json")
		}
		w.WriteHeader(status)
		w.Write(out.Bytes())
	}
	if kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || kind != "application/json" {
		s.fail(nil, codeRequest, "send the message as application/json", nil)
		say(http.StatusUnsupportedMediaType)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, lineMost))
	if err != nil {
		status := http.StatusBadRequest
		if errors.As(err, new(*http.MaxBytesError)) {
			status = http.StatusRequestEntityTooLarge
		}
		s.fail(nil, codeRequest, "a message is at most 4 MB and has to arrive whole", nil)
		say(status)
		return
	}
	if id, wrong, about := headersSay(r.Header, body); wrong != 0 {
		var data any
		if wrong == codeUnknownVersion {
			data = map[string]any{"supported": []string{modern, legacy}, "requested": r.Header.Get("MCP-Protocol-Version")}
		}
		s.fail(id, wrong, about, data)
		say(http.StatusBadRequest)
		return
	}
	var calls sync.WaitGroup
	s.message(r.Context(), body, &calls, make(chan struct{}, 1))
	calls.Wait()

	var said struct {
		Error *rpcError `json:"error"`
	}
	switch {
	case out.Len() == 0: // a notice, or a call its sender gave up
		say(http.StatusAccepted)
	case json.Unmarshal(out.Bytes(), &said) != nil || said.Error == nil:
		say(http.StatusOK)
	default:
		switch said.Error.Code {
		case codeNoMethod:
			say(http.StatusNotFound)
		case codeParse, codeRequest, codeUnknownVersion:
			say(http.StatusBadRequest)
		default:
			say(http.StatusOK)
		}
	}
}

// headersSay holds the headers to the message, for something between that
// went by them: the newer revision wants the version, the method and a
// tool's name there as well, and refuses a request where the two differ. The
// older has the version alone, and nothing at all with its first message.
// A code of 0 is a request to go on with.
func headersSay(h http.Header, body []byte) (id json.RawMessage, code int, about string) {
	var m struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params struct {
			Name string         `json:"name"`
			Meta map[string]any `json:"_meta"`
		} `json:"params"`
	}
	if json.Unmarshal(body, &m) != nil {
		return nil, 0, "" // which message says better
	}
	version := h.Get("MCP-Protocol-Version")
	meant, isModern := m.Params.Meta[metaPrefix+"protocolVersion"].(string)
	if !isModern && version != modern {
		if version != "" && version != legacy {
			return m.ID, codeUnknownVersion, "Unsupported protocol version"
		}
		return m.ID, 0, ""
	}
	if m.ID == nil {
		return nil, 0, "" // a notice, whose headers no revision defines
	}
	differs := func(name, value, want string) string {
		if value == "" {
			return "Header mismatch: " + name + " is missing"
		}
		return "Header mismatch: " + name + " does not say what the message says, " + want
	}
	if version != meant {
		return m.ID, codeHeader, differs("MCP-Protocol-Version", version, meant)
	}
	if v := h.Get("Mcp-Method"); v != m.Method {
		return m.ID, codeHeader, differs("Mcp-Method", v, m.Method)
	}
	if v := h.Get("Mcp-Name"); m.Method == "tools/call" && plainName(v) != m.Params.Name {
		return m.ID, codeHeader, differs("Mcp-Name", v, m.Params.Name)
	}
	return m.ID, 0, ""
}

// plainName is a header's value that may be packed as Base64.
func plainName(v string) string {
	packed, ok := strings.CutPrefix(v, "=?base64?")
	if !ok {
		return v
	}
	if packed, ok = strings.CutSuffix(packed, "?="); !ok {
		return v
	}
	b, err := base64.StdEncoding.DecodeString(packed)
	if err != nil {
		return ""
	}
	return string(b)
}
