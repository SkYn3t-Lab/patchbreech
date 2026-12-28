// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package solo

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// Listen takes the address at once, so that a wrong one is said at the start,
// and answers on it until ctx ends. With a certificate and its key it speaks
// HTTPS alone.
func (s *Server) Listen(ctx context.Context, at, cert, key string) (net.Addr, error) {
	if (cert == "") != (key == "") {
		return nil, errors.New("give both --api-tls-cert and --api-tls-key, or neither")
	}
	var conf *tls.Config
	if cert != "" {
		pair, err := tls.LoadX509KeyPair(cert, key)
		if err != nil {
			return nil, fmt.Errorf("the certificate for the HTTP interface: %w", err)
		}
		conf = &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12}
	}
	l, err := net.Listen("tcp", at)
	if err != nil {
		return nil, fmt.Errorf("the HTTP interface: %w", err)
	}
	if a, ok := l.Addr().(*net.TCPAddr); ok && conf == nil && !a.IP.IsLoopback() {
		logs.Logf("warn", "The HTTP interface answers without encryption, so its token can be read on the way. Give --api-tls-cert and --api-tls-key, or let nobody but this machine reach "+at)
	}
	web := &http.Server{
		Handler:           s.Handler(),
		TLSConfig:         conf,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      time.Minute,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    16 << 10,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	context.AfterFunc(ctx, func() { web.Close() })
	go func() {
		var err error
		if conf != nil {
			err = web.ServeTLS(l, "", "")
		} else {
			err = web.Serve(l)
		}
		if ctx.Err() == nil {
			logs.Logf("error", "The HTTP interface ended: "+err.Error())
		}
	}()
	return l.Addr(), nil
}
