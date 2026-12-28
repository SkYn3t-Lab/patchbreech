// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// Assistants answers a request of an AI assistant's program, which was let in
// with the key given and asks the portal's API through client. The program's
// main function sets it, because the tools are a client of the portal and
// this package knows none of its clients.
var Assistants func(w http.ResponseWriter, r *http.Request, key string, client *http.Client)

// webAssistants serves the assistant's tools at the portal's own address, for
// an assistant that runs somewhere else. It takes the API's keys and nothing
// else: what a person's browser is signed in with is of no use here.
func (p *Portal) webAssistants(mux *http.ServeMux) {
	if Assistants == nil {
		return
	}
	// What a tool asks goes through all that a request from outside goes
	// through, the log and the guard of the database among it.
	api := logs.AccessLog(p.guard(mux), p.remote, portalRoutine)
	mux.HandleFunc("POST /mcp", func(w http.ResponseWriter, r *http.Request) {
		// A page of another site has a browser send this with its own name;
		// an assistant's program sends none.
		if from := r.Header.Get("Origin"); from != "" {
			if u, err := url.Parse(from); err != nil || u.Host == "" || !strings.EqualFold(u.Host, r.Host) {
				apiFail(w, http.StatusForbidden, "this address answers programs, and not the pages of another site")
				return
			}
		}
		g, err := p.apiWho(r)
		var busy errBusy
		switch {
		case errors.As(err, &busy):
			w.Header().Set("Retry-After", strconv.Itoa(busy.wait))
			apiFail(w, http.StatusTooManyRequests, busy.Error())
			return
		case errors.Is(err, errThrottled):
			apiFail(w, http.StatusTooManyRequests, "too many failed attempts: wait a minute")
			return
		case err != nil:
			w.Header().Set("WWW-Authenticate", `Bearer realm="patchbreech"`)
			apiFail(w, http.StatusUnauthorized, "send an API key as: Authorization: Bearer pb_...")
			return
		}
		logs.Mark(w, "key "+g.Key.Label+" of "+g.Owner)
		Assistants(w, r, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), &http.Client{Transport: within{api, r}})
	})
}

// within is a client's way to a handler of this same program, for a request
// that came with another: the address it came from is that one's.
type within struct {
	to   http.Handler
	came *http.Request
}

func (c within) RoundTrip(r *http.Request) (*http.Response, error) {
	in := r.Clone(r.Context())
	in.RequestURI, in.RemoteAddr, in.Host = r.URL.RequestURI(), c.came.RemoteAddr, c.came.Host
	in.URL.Scheme, in.URL.Host = "", ""
	if said := c.came.Header.Values("X-Forwarded-For"); len(said) > 0 {
		in.Header["X-Forwarded-For"] = said
	}
	if in.Body == nil {
		in.Body = http.NoBody
	}
	w := &answered{head: http.Header{}}
	c.to.ServeHTTP(w, in)
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return &http.Response{StatusCode: w.status, Status: http.StatusText(w.status), Header: w.head, Body: io.NopCloser(&w.body), ContentLength: int64(w.body.Len()), Request: r, Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1}, nil
}

// answered keeps an answer.
type answered struct {
	head   http.Header
	status int
	body   bytes.Buffer
}

func (w *answered) Header() http.Header { return w.head }

func (w *answered) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}

func (w *answered) Write(b []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	return w.body.Write(b)
}
