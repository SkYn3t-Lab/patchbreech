// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// The portal takes in so many reports at once, lets so many more wait, and
// tells the rest when to come back.
func TestThePortalTakesReportsInTurn(t *testing.T) {
	defer logs.Reset()
	atOnce, waiting, wait := reportsAtOnce, reportsWaiting, reportWait
	defer func() { reportsAtOnce, reportsWaiting, reportWait = atOnce, waiting, wait }()
	reportsAtOnce, reportsWaiting, reportWait = 2, 1, 300*time.Millisecond

	in := newIntake()
	first, _ := in.enter(context.Background())
	second, _ := in.enter(context.Background())
	if first == nil || second == nil {
		t.Fatal("the first two reports were not given a turn")
	}
	// A third waits; a fourth finds the waiting room full and is sent away
	// at once, for longer.
	third := make(chan time.Duration, 1)
	go func() {
		leave, comeBack := in.enter(context.Background())
		if leave != nil {
			leave()
		}
		third <- comeBack
	}()
	for i := 0; in.waiting.Load() == 0; i++ {
		if i > 200 {
			t.Fatal("the third report never began to wait")
		}
		time.Sleep(5 * time.Millisecond)
	}
	began := time.Now()
	leave, comeBack := in.enter(context.Background())
	if leave != nil || time.Since(began) > 100*time.Millisecond || comeBack < 150*time.Second || comeBack > 450*time.Second {
		t.Errorf("with the waiting room full: a turn %v, after %v, told to come back in %v", leave != nil, time.Since(began), comeBack)
	}
	if got := <-third; got < 30*time.Second || got > 90*time.Second {
		t.Errorf("a report that waited too long was told to come back in %v", got)
	}
	// A turn given back goes to whoever waits.
	go func() { time.Sleep(50 * time.Millisecond); first() }()
	if leave, _ := in.enter(context.Background()); leave == nil {
		t.Error("a turn that was given back did not go to the report waiting for it")
	} else {
		leave()
	}
	second()
	if in.waiting.Load() != 0 {
		t.Errorf("%d reports are still counted as waiting", in.waiting.Load())
	}

	// Over the wire: with every turn taken, a device is told to come back,
	// in so many seconds, and its report is not read.
	s := newSite(t)
	s.p.reports = newIntake()
	held := []func(){}
	for i := 0; i < reportsAtOnce; i++ {
		leave, _ := s.p.reports.enter(context.Background())
		held = append(held, leave)
	}
	tok, _ := s.p.NewEnrollToken()
	id, secret, err := s.p.Enroll(tok, "late-01")
	if err != nil {
		t.Fatal(err)
	}
	send := func() (*http.Response, string) {
		req, _ := http.NewRequest("POST", s.srv.URL+"/api/v1/report", strings.NewReader(`{"hostname":"late-01","os":"linux","arch":"amd64","agent":"0.39.0","interval":3600,"providers":["apt"],"updates":[]}`))
		req.Header.Set("Authorization", "Bearer "+id+"."+secret)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b := make([]byte, 300)
		n, _ := resp.Body.Read(b)
		return resp, string(b[:n])
	}
	resp, body := send()
	seconds, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
	if resp.StatusCode != http.StatusServiceUnavailable || seconds < 30 || seconds > 90 || !strings.Contains(body, "Send this one again later; nothing is lost.") {
		t.Errorf("a report with no turn to be had: %d, Retry-After %q, %q", resp.StatusCode, resp.Header.Get("Retry-After"), body)
	}
	for _, leave := range held {
		leave()
	}
	if resp, body := send(); resp.StatusCode != 200 {
		t.Errorf("the same report once there is room: %d %s", resp.StatusCode, body)
	}
}
