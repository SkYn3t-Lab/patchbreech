// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package main

import (
	"context"
	"errors"
	"flag"
	"os"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/environ"
	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/solo"
	"github.com/SkYn3t-Lab/patchbreech/internal/tell"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// serving is what the updater was told about its HTTP interface.
type serving struct {
	at, tokenFile, cert, key string
	noSchedule               bool
}

func servingFlags() *serving {
	var v serving
	flag.StringVar(&v.at, "api-listen", environ.Get("API_LISTEN", ""), "address and port to answer HTTP requests on, such as 127.0.0.1:8080; none without it")
	flag.StringVar(&v.tokenFile, "api-token-file", environ.Get("API_TOKEN_FILE", ""), "file with the token a request has to carry, 16 characters or more")
	flag.StringVar(&v.cert, "api-tls-cert", environ.Get("API_TLS_CERT", ""), "certificate file, to answer over HTTPS")
	flag.StringVar(&v.key, "api-tls-key", environ.Get("API_TLS_KEY", ""), "the certificate's key file")
	flag.BoolVar(&v.noSchedule, "no-schedule", environ.Bool("NO_SCHEDULE"), "run only when an HTTP request asks for it, never by itself")
	return &v
}

// serve starts the interface, or gives nil when none was asked for.
func (v *serving) serve(ctx context.Context, engines []*engine, o updates.Options, notify *tell.Notifier, config map[string]any) (*solo.Server, error) {
	if v.at == "" {
		if v.noSchedule {
			return nil, errors.New("--no-schedule leaves every run to the HTTP interface, and there is none without --api-listen")
		}
		return nil, nil
	}
	token, _, err := hostos.SecretFrom("the token of the HTTP interface", "--api-token-file", "", v.tokenFile, os.Stdin)
	if err != nil {
		return nil, err
	}
	if token == "" {
		return nil, errors.New("--api-listen needs --api-token-file, a file with the token a request has to carry")
	}
	s, err := solo.New(token)
	if err != nil {
		return nil, err
	}
	s.Config = config
	s.Alive = hostos.Alive
	s.List = func(ctx context.Context) ([]solo.Container, error) {
		out := []solo.Container{}
		for _, e := range engines {
			if err := e.connect(ctx); err != nil {
				return nil, err
			}
			var list []updates.Summary
			var err error
			if e.d != nil {
				list, err = updates.Chosen(ctx, e.d, o)
			} else {
				list, err = e.other.Chosen(ctx, o)
			}
			if err != nil {
				return nil, err
			}
			for _, c := range list {
				out = append(out, solo.Container{Name: e.called(c.Name()), Image: c.Image, ImageID: short(c.ImageID), Running: c.State == "running"})
			}
		}
		return out, nil
	}
	s.Do = func(ctx context.Context, a solo.Ask) solo.Run {
		o := o
		o.Only = a.Only
		if a.Look {
			o.MonitorOnly = true
		}
		run := solo.Run{Began: time.Now(), Look: a.Look}
		var ran []tell.Container
		run.Result, ran = round(ctx, engines, o, notify, a.Look)
		run.Took = time.Since(run.Began)
		runs := map[string]bool{}
		if list, err := s.List(ctx); err == nil {
			for _, c := range list {
				runs[c.Name] = c.Running
			}
		}
		for _, c := range ran {
			state := map[string]string{tell.Updated: "updated", tell.Failed: "failed", tell.Skipped: "skipped", tell.Stale: "available", tell.Fresh: "fresh"}[c.State]
			run.Containers = append(run.Containers, solo.Container{Name: c.Name, Image: c.ImageName, ImageID: short(string(c.CurrentImageID)), Running: runs[c.Name],
				State: state, Update: c.State == tell.Stale, Newer: short(string(c.LatestImageID)), Error: c.Error})
		}
		return run
	}
	_, err = s.Listen(ctx, v.at, v.cert, v.key)
	return s, err
}

func short(id string) string { return tell.ImageID(id).ShortID() }
