// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package logs

import (
	"bufio"
	"errors"
	"net"
	"net/http"
	"time"
)

// logged remembers how a request was answered, for the line written about
// it afterward.
type logged struct {
	http.ResponseWriter
	status int
	size   int64
	note   string
}

func (l *logged) WriteHeader(code int) {
	if l.status == 0 {
		l.status = code
	}
	l.ResponseWriter.WriteHeader(code)
}

func (l *logged) Write(b []byte) (int, error) {
	if l.status == 0 {
		l.status = http.StatusOK
	}
	n, err := l.ResponseWriter.Write(b)
	l.size += int64(n)
	return n, err
}

// Unwrap gives what is underneath, so that a handler can reach the
// connection through this, to move the time by which an answer has to be
// written (http.ResponseController).
func (l *logged) Unwrap() http.ResponseWriter { return l.ResponseWriter }

func (l *logged) Flush() {
	if f, ok := l.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Hijack hands over the connection, which is how the gateway tunnels.
func (l *logged) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := l.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("this connection cannot be taken over")
	}
	if l.status == 0 {
		l.status = http.StatusOK
	}
	return h.Hijack()
}

// Mark adds a word to the line that will be written about this request,
// such as where the answer came from or why it was refused.
func Mark(w http.ResponseWriter, note string) {
	if l, ok := w.(*logged); ok {
		l.note = note
	}
}

// AccessLog writes one line for every request. What went wrong is always
// written: a server fault as an error, a refusal as a warning. What went
// well is written at the level routine says for it.
func AccessLog(next http.Handler, from func(*http.Request) string, routine func(*http.Request) string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		l := &logged{ResponseWriter: w}
		id := requestID()
		w.Header().Set("X-Request-Id", id)
		func() {
			defer func() {
				v := recover()
				// A handler that gives up on its connection says so this
				// way, and the server is meant to see it.
				if v == nil || v == http.ErrAbortHandler {
					if v != nil {
						panic(v)
					}
					return
				}
				faulted(l, r, l, id, v)
				if l.status == 0 {
					l.status = http.StatusInternalServerError
				}
			}()
			next.ServeHTTP(l, r)
		}()
		if l.status == 0 {
			l.status = http.StatusOK
		}
		level := routine(r)
		switch {
		case l.status >= 500:
			level = "error"
		case l.status == 401 || l.status == 403 || l.status == 429:
			level = "warn"
		}
		// The path only: a query string can carry what a person typed.
		target := r.URL.Path
		if r.Method == http.MethodConnect || r.URL.Host != "" {
			target = r.Host + r.URL.Path
		}
		kv := []any{"method", r.Method, "path", target, "status", l.status, "bytes", l.size, "took", Took(start), "from", from(r), "id", id}
		if l.note != "" {
			kv = append(kv, "note", l.note)
		}
		Logf(level, "Request", kv...)
	})
}

// Took says how long something lasted, for a log line.
func Took(since time.Time) string {
	return time.Since(since).Round(time.Millisecond).String()
}
