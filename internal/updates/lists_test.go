// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"archive/zip"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// listed is a kind of update with a list to refresh, and with a day its
// list was made when that is set.
type listed struct {
	halfChecked
	fails *error
	asked *int
}

func (l listed) Refresh(context.Context) error { *l.asked++; return *l.fails }

type listedAndDated struct {
	listed
	made *time.Time
}

func (l listedAndDated) ListMade(context.Context) (time.Time, bool) { return *l.made, !l.made.IsZero() }

// The agent refreshes a list when it is due and no oftener, tries again
// after a failure without doing it at every scan, and says that a kind
// could not be checked once its list is too old to tell.
func TestAnOldListIsSaidToBeOld(t *testing.T) {
	ctx, start := context.Background(), time.Now()
	var fails error
	asked := 0
	p := listed{fails: &fails, asked: &asked}
	l := listStates{of: map[string]listState{}}
	at := func(after time.Duration, wantAsked int, says string) {
		t.Helper()
		now := start.Add(after)
		l.Keep(ctx, "", []Provider{p}, now)
		r := model.Report{Providers: []string{"winget"}}
		l.Say(ctx, "", []Provider{p}, &r, now)
		if asked != wantAsked {
			t.Errorf("after %s the list was asked for %d times, want %d", after, asked, wantAsked)
		}
		if got := r.Errors["winget"]; says == "" && got != "" || !strings.Contains(got, says) {
			t.Errorf("after %s the report says %q, want words with %q", after, got, says)
		}
	}
	at(0, 1, "")
	at(time.Hour, 1, "")
	at(7*time.Hour, 2, "")
	fails = errors.New("the source is away")
	at(14*time.Hour, 3, "")
	at(14*time.Hour+5*time.Minute, 3, "")
	at(15*time.Hour, 4, "")
	at(56*time.Hour, 5, "was last refreshed 2 days ago, too long ago to say that nothing newer is out. The last attempt to refresh it failed: the source is away")
	fails = nil
	at(57*time.Hour, 6, "")

	// An agent that starts with the source away does not know how old the list is.
	l, asked, fails = listStates{of: map[string]listState{}}, 0, errors.New("the source is away")
	at(0, 1, "how old it is is not known")
}

// For winget the day its index was made counts, and not how the refresh
// ended: it can end well and leave an old index.
func TestTheDayAnIndexWasMadeCounts(t *testing.T) {
	ctx, now := context.Background(), time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	var fails error
	asked := 0
	made := time.Date(2026, 2, 7, 0, 0, 0, 0, time.UTC)
	p := listedAndDated{listed{fails: &fails, asked: &asked}, &made}
	l := listStates{of: map[string]listState{}}
	l.Keep(ctx, "", []Provider{p}, now)
	if got := l.old(ctx, "", p, now); !strings.Contains(got, "was made on 7 February 2026") {
		t.Errorf("of an index from February is said %q", got)
	}
	made = now.Add(-24 * time.Hour)
	fails = errors.New("away")
	l.refresh(ctx, "", p, now)
	if got := l.old(ctx, "", p, now); got != "" {
		t.Errorf("of an index a day old, whose refresh failed, is said %q", got)
	}
}

func TestWingetIndexDay(t *testing.T) {
	for version, want := range map[string]string{"2026.1223.2305.49": "2026-12-23", "2026.207.1.0": "2026-02-07", "2025.1016.311.49": "2025-10-16", "2026.231.1.1": "", "1.2.3": "", "": "", "2026.1399.0.0": ""} {
		got := ""
		if day, ok := wingetIndexDay(version); ok {
			got = day.Format("2006-01-02")
		}
		if got != want {
			t.Errorf("the index %q is of %q, want %q", version, got, want)
		}
	}
	// The manifest of a real index, in a package file made here.
	file := filepath.Join(t.TempDir(), "source.msix")
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	w, _ := z.Create("AppxManifest.xml")
	w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?><Package xmlns="http://schemas.microsoft.com/appx/manifest/foundation/windows10"><Identity Name="Microsoft.Winget.Source" ProcessorArchitecture="neutral" Publisher="CN=Microsoft Corporation" Version="2026.1223.2305.49" /></Package>`))
	z.Close()
	f.Close()
	if got := wingetIndexVersion(file); got != "2026.1223.2305.49" {
		t.Errorf("the version in the package file reads %q", got)
	}
	if got := wingetIndexVersion(file + ".none"); got != "" {
		t.Errorf("of no file the version reads %q", got)
	}
}

// What apt printed on Ubuntu 20.04 and 24.04 when one source of several
// could not be reached. The first ended with status 0.
func TestAptSourceThatCouldNotBeReachedIsAnError(t *testing.T) {
	for name, c := range map[string]struct {
		out  string
		err  error
		says string
	}{
		"20.04": {"Fetched 35.3 MB in 6s (5912 kB/s)\nReading package lists...\nW: Failed to fetch http://127.0.0.1:1/none/dists/x/InRelease  Could not connect to 127.0.0.1:1 (127.0.0.1). - connect (111: Connection refused)\nW: Some index files failed to download. They have been ignored, or old ones used instead.\n", nil, "http://127.0.0.1:1/none/dists/x/InRelease"},
		"24.04": {"Reading package lists...\nE: Failed to fetch http://192.0.2.1/ubuntu/dists/noble/InRelease  Could not connect to 192.0.2.1:80 (192.0.2.1), connection timed out\nE: Some index files failed to download. They have been ignored, or old ones used instead.\n", errors.New("exit status 100"), "http://192.0.2.1/ubuntu/dists/noble/InRelease"},
		"well":  {"Hit:1 http://archive.example noble InRelease\nReading package lists...\n", nil, ""},
	} {
		err := aptProvider{x: saysRunner{c.out, c.err}}.Refresh(context.Background())
		if c.says == "" && err != nil || c.says != "" && (err == nil || !strings.Contains(err.Error(), c.says)) {
			t.Errorf("%s: the refresh says %v, want words with %q", name, err, c.says)
		}
	}
}
