// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

func TestReadyProgramsCanBeSaved(t *testing.T) {
	seen := map[string]bool{}
	for _, r := range readyPrograms {
		if err := r.check(); err != nil {
			t.Errorf("%s: %v", r.Name, err)
		}
		if seen[r.Name] || len(r.VersionArgs) == 0 {
			t.Errorf("%s is there twice, or nothing makes it print its version", r.Name)
		}
		seen[r.Name] = true
		if one := readyNamed(r.Name); one.Path != r.Path {
			t.Errorf("%s is not found by its name", r.Name)
		}
		// A file that is not named for the machine is for one kind alone.
		if both := strings.Contains(r.File, "{arch}") || strings.Contains(r.File, "{machine}"); both != (r.On == "") {
			t.Errorf("%s: its file is %s, and it is said to be for %s", r.Name, r.File, r.For())
		}
	}
	if keyKind(awsKey) != "gnupg" {
		t.Error("the key of the AWS CLI is not there")
	}
}

func TestTheReadyProgramsOnThePage(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	admin := s.account("the-admin", "admin")
	_, page := admin.get("/vendor-releases")
	for _, r := range readyPrograms {
		if !strings.Contains(page, `href="/vendor-releases?ready=`+strings.ReplaceAll(url.QueryEscape(r.Name), "+", "%20")+`"`) {
			t.Errorf("the page does not lead to %s", r.Name)
		}
	}
	_, page = admin.get("/vendor-releases?ready=GitHub%20CLI")
	for _, want := range []string{`value="/usr/local/bin/gh"`, `value="cli/cli"`, `value="gh_{version}_checksums.txt"`, `name="id" value=""`} {
		if !strings.Contains(page, want) {
			t.Errorf("the form does not begin with %s", want)
		}
	}
	if _, page = admin.get("/vendor-releases?ready=nothing"); !strings.Contains(page, "New program") {
		t.Error("a name that is not there spoils the page")
	}
}

// Every ready definition against its maker: the newest version is found,
// its file fetched, checked and run. PATCHBREECH_LIVE_READY is "all", or
// names with commas between them. It fetches about a gigabyte and runs what
// it fetched, so it is for a machine kept for tests, as its root.
func TestLiveReadyPrograms(t *testing.T) {
	which := os.Getenv("PATCHBREECH_LIVE_READY")
	if which == "" {
		t.Skip("PATCHBREECH_LIVE_READY is not set")
	}
	for _, r := range readyPrograms {
		if which != "all" && !strings.Contains(","+which+",", ","+r.Name+",") || r.On == onAMD64 && runtime.GOARCH != "amd64" {
			continue
		}
		if windowsPath.MatchString(r.Path) { // what can be seen from here: the version, and that its file is there
			t.Run(r.Name, func(t *testing.T) {
				t.Parallel()
				new, err := releaseProvider{}.newest(context.Background(), r.VendorProgram)
				if err != nil {
					t.Fatal(err)
				}
				resp, err := http.Head(r.address(new, r.File))
				if err != nil || resp.StatusCode != 200 || resp.ContentLength < 100<<20 {
					t.Fatalf("%s: %v, %+v", new.version, err, resp)
				}
				t.Logf("%s %s, %d MB", r.Name, new.version, resp.ContentLength>>20)
			})
			continue
		}
		t.Run(r.Name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			v := r.VendorProgram
			v.Path = filepath.Join(dir, "tool")
			if v.Installer { // the AWS CLI's own words for where it goes
				v.InstallArgs = append(v.InstallArgs, "--install-dir", filepath.Join(dir, "lib"), "--bin-dir", filepath.Join(dir, "bin"))
				v.Path = filepath.Join(dir, "bin", "aws")
				os.MkdirAll(filepath.Join(dir, "bin"), 0o755)
			}
			if err := os.WriteFile(v.Path, []byte("#!/bin/sh\necho 0.0.1\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			if v.Installer {
				os.Remove(v.Path) // the installer makes a link of that name
			}
			p := releaseProvider{x: hostos.Local{}, script: hostos.RunScript}
			if err := p.install(context.Background(), v); err != nil {
				t.Fatal(err)
			}
			now, err := p.installed(context.Background(), v)
			t.Logf("%s %s, %v", v.Name, now, err)
			if err != nil || now == "0.0.1" {
				t.Errorf("it says %q, %v", now, err)
			}
		})
	}
}
