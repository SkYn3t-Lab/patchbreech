// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
)

// Real containers, and the real vulnerability database. The names of the
// containers are given with commas between them, each with a library that
// has to be found there and mended: "name=golang.org/x/net,...".
func TestLiveCompiledInto(t *testing.T) {
	given := os.Getenv("PATCHBREECH_LIVE_COMPILED")
	if given == "" {
		t.Skip("PATCHBREECH_LIVE_COMPILED names no containers")
	}
	d, err := NewDocker(context.Background(), "/var/run/docker.sock")
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range strings.Split(given, ",") {
		name, want, _ := strings.Cut(one, "=")
		all, err := compiledInto(context.Background(), d, name)
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
		found, err := osvAsker{http.DefaultClient, osvAddress, osvSeen, jarIndex}.fixes(context.Background(), all)
		t.Logf("%s: %d libraries, %d to mend, %v", name, len(all), len(found), err)
		there := false
		for i, u := range found {
			if i < 6 {
				t.Logf("    %s %s %s -> %s %s %v", u.Provider, u.Name, u.Current, u.Target, u.Severity, u.CVEs)
			}
			there = there || u.Name == want
			if u.Name == want {
				t.Logf("    %s %s -> %s %s %v", u.Name, u.Current, u.Target, u.Severity, u.CVEs)
			}
		}
		if !there {
			t.Errorf("%s: %s is not among them", name, want)
		}
	}
}
