// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package main

import (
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
