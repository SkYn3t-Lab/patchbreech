// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// What is said of a phone only where it holds: for its model when that is
// known, for every model otherwise, and a sentence when neither settles it.
func TestManagedJudge(t *testing.T) {
	asked := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		switch r.URL.Path {
		case "/apple":
			io.WriteString(w, `{"PublicAssetSets":{"iOS":[
				{"ProductVersion":"27.3.1","SupportedDevices":["iPhone14,7","iPad14,1"]},
				{"ProductVersion":"18.7.13","SupportedDevices":["iPhone11,2"]},
				{"ProductVersion":"18.7.9","SupportedDevices":["iPhone11,8"]}]}}`)
		case "/android":
			io.WriteString(w, `2026-12-01 2026-12-05 2027-03-01 Last updated 2026-12-16`)
		default:
			http.Error(w, "no", http.StatusInternalServerError)
		}
	}))
	defer server.Close()
	lists := &ReleaseLists{Apple: server.URL + "/apple", Android: server.URL + "/android", Chrome: server.URL, Now: time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)}
	for _, c := range []struct {
		device       ManagedDevice
		target, note string
	}{
		{ManagedDevice{Family: "ios", Version: "18.7.1"}, "18.7.9", ""},
		{ManagedDevice{Family: "ios", Version: "18.7.9"}, "", "Apple's newest iOS is 27.3.1"},
		{ManagedDevice{Family: "ios", Version: "18.7.9", Model: "iPhone11,2"}, "18.7.13", ""},
		{ManagedDevice{Family: "ios", Version: "27.3.1"}, "", ""},
		{ManagedDevice{Family: "ipados", Version: "27.0"}, "27.3.1", ""},
		{ManagedDevice{Family: "ios", Version: "beta"}, "", "no version number"},
		{ManagedDevice{Family: "android", Patch: "2026-12-05"}, "", "0 months old"},
		{ManagedDevice{Family: "android", Patch: "2025-12-01"}, "", "12 months old"},
		{ManagedDevice{Family: "android"}, "", "no security patch level"},
		{ManagedDevice{Family: "chromeos", Version: "150.0.1"}, "", "could not be read"},
		{ManagedDevice{Family: "chromeos", Version: "150.0.2"}, "", "could not be read"},
	} {
		update, note := lists.Judge(context.Background(), c.device)
		target := ""
		if update != nil {
			target = update.Target
		}
		if target != c.target || (c.note == "") != (note == "") || !strings.Contains(note, c.note) {
			t.Errorf("%+v: update to %q, %q", c.device, target, note)
		}
	}
	if asked != 3 {
		t.Errorf("the lists were asked for %d times, once each is enough", asked)
	}
}
