// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package tell

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

const (
	tries       = 3 // a send, and two more when it may go better
	callTimeout = 30 * time.Second
	// retryMost bounds what a service may ask to be waited for.
	retryMost  = time.Minute
	answerMost = 64 << 10
)

// pauses are the waits before the second and the third try.
var pauses = []time.Duration{2 * time.Second, 10 * time.Second}

// later is a failure that may not happen again: the network, or a service
// that says it is busy. after is the wait it asked for.
type later struct {
	err   error
	after time.Duration
}

func (l later) Error() string { return l.err.Error() }

// again runs one attempt, and up to two more when the failure is of the
// kind that passes.
func again(ctx context.Context, attempt func() error) error {
	for n := 0; ; n++ {
		err := attempt()
		var l later
		if !errors.As(err, &l) || n == tries-1 {
			return err
		}
		wait := max(pauses[n], min(l.after, retryMost))
		select {
		case <-ctx.Done():
			return err
		case <-time.After(wait):
		}
	}
}

// network says what a connection's failure was, without the address: the
// errors of the standard library quote it, secrets and all.
func network(err error) error {
	var unknown x509.UnknownAuthorityError
	var host x509.HostnameError
	var bad x509.CertificateInvalidError
	var dns *net.DNSError
	var timed net.Error
	switch {
	case errors.As(err, &unknown) || errors.As(err, &host) || errors.As(err, &bad):
		return errors.New("its certificate could not be verified")
	case errors.As(err, &dns):
		return later{err: errors.New("its host name was not found")}
	case errors.Is(err, context.DeadlineExceeded) || errors.As(err, &timed) && timed.Timeout():
		return later{err: errors.New("it did not answer in time")}
	}
	return later{err: errors.New("no connection to it could be made or kept")}
}

// request is one call to a service over HTTP.
type request struct {
	method   string
	url      string
	header   http.Header
	body     []byte
	insecure bool // the address says not to verify the certificate
}

func client(insecure bool) *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	if insecure {
		t.TLSClientConfig = &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12} // asked for with skiptlsverify=yes
	}
	t.DisableKeepAlives = true
	// A redirect is not followed: it would take the secret in a header, and
	// the message, to a place the address does not name.
	return &http.Client{Transport: t, Timeout: callTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// call makes a request, tries again where that may help, and gives back
// the answer of a success.
func call(ctx context.Context, r request) ([]byte, error) {
	var answer []byte
	err := again(ctx, func() error {
		req, err := http.NewRequestWithContext(ctx, r.method, r.url, bytes.NewReader(r.body))
		if err != nil {
			return errors.New("its address does not make a request")
		}
		for k, v := range r.header {
			req.Header[k] = v
		}
		req.Header.Set("User-Agent", "patchbreech")
		res, err := client(r.insecure).Do(req)
		if err != nil {
			return network(err)
		}
		defer res.Body.Close()
		answer, err = io.ReadAll(io.LimitReader(res.Body, answerMost))
		if res.StatusCode/100 == 2 {
			if err != nil {
				return network(err)
			}
			return nil
		}
		failed := fmt.Errorf("it answered %d %s", res.StatusCode, http.StatusText(res.StatusCode))
		if res.StatusCode != http.StatusTooManyRequests && res.StatusCode < 500 {
			return failed
		}
		return later{failed, retryAfter(res.Header.Get("Retry-After"), time.Now())}
	})
	return answer, err
}

// retryAfter reads the header as seconds or as a date (RFC 9110, 10.2.3).
func retryAfter(v string, now time.Time) time.Duration {
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		return time.Duration(min(n, 3600)) * time.Second
	}
	if at, err := http.ParseTime(v); err == nil && at.After(now) {
		return at.Sub(now)
	}
	return 0
}

func postJSON(ctx context.Context, address string, header http.Header, body any, insecure bool) ([]byte, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return nil, errors.New("the message could not be written as JSON")
	}
	if header == nil {
		header = http.Header{}
	}
	header.Set("Content-Type", "application/json")
	return call(ctx, request{method: "POST", url: address, header: header, body: b, insecure: insecure})
}

func postForm(ctx context.Context, address string, form url.Values) ([]byte, error) {
	return call(ctx, request{method: "POST", url: address, header: http.Header{"Content-Type": {"application/x-www-form-urlencoded"}}, body: []byte(form.Encode())})
}

// scheme is http only where the address says disabletls=yes.
func scheme(q url.Values, service string) string {
	if yes(q, "disabletls", false) {
		logs.Logf("warn", "A notification is set to be sent without TLS, so its secrets and its text cross the network in the clear", "service", service)
		return "http"
	}
	return "https"
}

func jsonBytes(v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, errors.New("the message could not be written as JSON")
	}
	return b, nil
}

// rawJSON takes a parameter that is itself JSON.
func rawJSON(s string) (json.RawMessage, error) {
	if !json.Valid([]byte(s)) {
		return nil, errors.New("not JSON")
	}
	return json.RawMessage(s), nil
}

// duration reads "30s" or "15m", and a bare number as seconds.
func duration(s string) (time.Duration, error) {
	if n, err := strconv.Atoi(s); err == nil {
		s = strconv.Itoa(n) + "s"
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0, errors.New("not a time")
	}
	return d, nil
}
