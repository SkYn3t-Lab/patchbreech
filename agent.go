// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// agentState is what an enrolled agent remembers. It holds the device's
// secret, so the file is readable by its owner alone.
type agentState struct {
	Portal string `json:"portal"`
	ID     string `json:"id"`
	Secret string `json:"secret"`
}

func defaultStatePath() string {
	if os.Geteuid() == 0 {
		return "/var/lib/patchbreech/agent.json"
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "patchbreech", "agent.json")
}

// checkPortalURL refuses a portal address that would send the device's
// secret unencrypted across a network. Plain HTTP is allowed only to this
// same machine.
func checkPortalURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("%q is not a portal address such as https://portal.example", raw)
	}
	if u.Scheme != "https" {
		ip := net.ParseIP(u.Hostname())
		if u.Scheme != "http" || !(u.Hostname() == "localhost" || ip != nil && ip.IsLoopback()) {
			return "", fmt.Errorf("the portal address must use https")
		}
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func portalClient(caFile string) (*http.Client, error) {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if caFile != "" {
		pem, err := os.ReadFile(caFile)
		if err != nil {
			return nil, err
		}
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("%s holds no certificate", caFile)
		}
		tr.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
	return &http.Client{Transport: tr, Timeout: 60 * time.Second}, nil
}

func post(ctx context.Context, c *http.Client, endpoint, bearer string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("the portal answered %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out)
}

// agentCmd scans this machine on a schedule and reports to the portal.
func agentCmd() {
	portal := flag.String("portal", env("PORTAL", ""), "address of the portal, such as https://portal.example")
	statePath := flag.String("state", env("STATE", defaultStatePath()), "file that holds this device's identity")
	token := flag.String("enrol", env("ENROL_TOKEN", ""), "one-time enrolment token, needed the first time only")
	interval := flag.Int("interval", envInt("INTERVAL", 3600), "seconds between scans")
	ca := flag.String("ca", env("CA", ""), "extra certificate authority file to trust for the portal")
	once := flag.Bool("once", false, "scan and report once, then exit")
	sock := dockerSocket()
	flag.StringVar(&sock, "host", sock, "path of the Docker engine socket")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	fail := func(msg string) {
		logf("fatal", msg)
		os.Exit(1)
	}
	client, err := portalClient(*ca)
	if err != nil {
		fail("Cannot load the certificate authority: " + err.Error())
	}

	var st agentState
	b, err := os.ReadFile(*statePath)
	switch {
	case err == nil:
		if json.Unmarshal(b, &st) != nil || st.ID == "" {
			fail("The state file " + *statePath + " is unreadable")
		}
	case errors.Is(err, os.ErrNotExist):
		if *portal == "" || *token == "" {
			fail("This device is not enrolled: give --portal and --enrol with a token from the portal")
		}
		if st.Portal, err = checkPortalURL(*portal); err != nil {
			fail(err.Error())
		}
		host, _ := os.Hostname()
		var out struct{ ID, Secret string }
		if err := post(ctx, client, st.Portal+"/api/v1/enrol", "", map[string]string{"token": *token, "hostname": host}, &out); err != nil {
			fail("Enrolment failed: " + err.Error())
		}
		st.ID, st.Secret = out.ID, out.Secret
		if err := os.MkdirAll(filepath.Dir(*statePath), 0o700); err != nil {
			fail(err.Error())
		}
		if err := writeJSON(*statePath, st); err != nil {
			fail("Enrolled, but the identity could not be saved: " + err.Error())
		}
		logf("info", "Enrolled with "+st.Portal+" as device "+st.ID)
	default:
		fail(err.Error())
	}
	if _, err := checkPortalURL(st.Portal); err != nil {
		fail(err.Error())
	}

	logf("info", "patchbreech "+version+" agent for "+st.Portal)
	list := providers(sock, Options{})
	for {
		beat("running", time.Now())
		logQuiet = true
		r := Scan(ctx, list)
		r.Interval = *interval
		logQuiet = false
		var out struct{ Jobs []json.RawMessage }
		if err := post(ctx, client, st.Portal+"/api/v1/report", st.ID+"."+st.Secret, r, &out); err != nil {
			logf("error", "Report not delivered: "+err.Error())
			if *once {
				os.Exit(1)
			}
		} else {
			logf("info", fmt.Sprintf("Reported %d pending update(s) from %v", len(r.Updates), r.Providers))
		}
		if *once {
			return
		}
		at := time.Now().Round(0).Add(time.Duration(*interval) * time.Second)
		for time.Now().Round(0).Before(at) {
			beat("idle", at)
			wait := at.Sub(time.Now().Round(0))
			if wait > 30*time.Second {
				wait = 30 * time.Second
			}
			select {
			case <-ctx.Done():
				logf("info", "Stopping on signal")
				return
			case <-time.After(wait):
			}
		}
	}
}
