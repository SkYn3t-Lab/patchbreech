// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

func TestSeveralEnginesEachHaveAName(t *testing.T) {
	got, err := engineList([]string{"here=unix:///run/docker.sock", "there=tcp://192.0.2.1:2376,certs=/certs/there"}, updates.EngineOptions{})
	if err != nil || len(got) != 2 || got[0].name != "here" || got[1].address != "tcp://192.0.2.1:2376" || !got[1].opts.TLSVerify || got[1].opts.CertPath != "/certs/there" || got[0].opts.TLSVerify {
		t.Fatalf("%+v %v", got, err)
	}
	for _, bad := range [][]string{{"/a.sock", "/b.sock"}, {"x=/a.sock", "x=/b.sock"}} {
		if _, err := engineList(bad, updates.EngineOptions{}); err == nil {
			t.Errorf("%v was taken", bad)
		}
	}
}

func TestPodmanSocketsAndAClusterAreEngines(t *testing.T) {
	run := t.TempDir()
	for _, p := range []string{"podman", "user/4294967290/podman"} {
		if err := os.MkdirAll(filepath.Join(run, p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(run, p, "podman.sock"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := engineList(podmanEngines(run), updates.EngineOptions{})
	if err != nil || len(got) != 2 || got[0].name != "podman" || got[1].name != "podman-4294967290" {
		t.Fatalf("%+v %v", got, err)
	}
	k := &updates.KubeOptions{}
	alone, err := engineList(nil, updates.EngineOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if only := withKubernetes(alone, false, k); len(only) != 1 || only[0].kube != k || only[0].name != "" {
		t.Errorf("%+v", only)
	}
	one, _ := engineList([]string{"/a.sock"}, updates.EngineOptions{})
	if both := withKubernetes(one, true, k); len(both) != 2 || both[0].name != "engine" || both[1].name != "kubernetes" {
		t.Errorf("%+v", both)
	}
}
