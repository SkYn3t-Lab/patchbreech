// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
)

type okRun struct{ hostos.Local }

func (okRun) Run(context.Context, string, ...string) (string, error) { return "", nil }

// Old data is offered, renewed data is not, and a machine without the tool
// has nothing.
func TestSignatureAge(t *testing.T) {
	p := signatureProviders(okRun{})[0].(*signatureProvider)
	p.root = t.TempDir()
	ctx := context.Background()
	if p.Present(ctx) {
		t.Fatal("present on an empty machine")
	}
	data, tool := p.root+p.files[1], p.root+p.tools[0]
	for _, f := range []string{data, tool} {
		os.MkdirAll(filepath.Dir(f), 0o755)
		os.WriteFile(f, nil, 0o755)
	}
	os.Chtimes(data, time.Now(), time.Now().Add(-72*time.Hour))
	found, _ := p.Scan(ctx)
	if !p.Present(ctx) || len(found) != 1 {
		t.Fatalf("%+v", found)
	}
	if err := p.Apply(ctx, found); err != nil {
		t.Fatal(err)
	}
	if found, _ = p.Scan(ctx); len(found) != 0 {
		t.Error("still offered after renewal")
	}
}

type stampRun struct {
	hostos.Local
	answer string
	ran    *[]string
}

func (r stampRun) Run(_ context.Context, name string, args ...string) (string, error) {
	*r.ran = append(*r.ran, filepath.Base(name)+" "+strings.Join(args, " "))
	return r.answer, nil
}

// Pi-hole's lists are aged by what Pi-hole records, not by the file's time.
func TestBlocklistAge(t *testing.T) {
	for _, c := range []struct {
		name    string
		answer  string
		offered int
		fails   bool
	}{
		{"old", fmt.Sprint(time.Now().Add(-9 * 24 * time.Hour).Unix()), 1, false},
		{"of this week", fmt.Sprint(time.Now().Add(-5 * 24 * time.Hour).Unix()), 0, false},
		{"not recorded", "\n", 0, true},
		{"not a number", "Error: no such table: info", 0, true},
	} {
		var ran []string
		p := signatureProviders(stampRun{answer: c.answer, ran: &ran})[2].(*signatureProvider)
		p.root = t.TempDir()
		for _, f := range []string{p.root + p.files[0], p.root + p.tools[0]} {
			os.MkdirAll(filepath.Dir(f), 0o755)
			os.WriteFile(f, nil, 0o755)
		}
		ctx := context.Background()
		found, err := p.Scan(ctx)
		if !p.Present(ctx) || len(found) != c.offered || (err != nil) != c.fails {
			t.Errorf("%s: %+v %v", c.name, found, err)
		}
		if want := "pihole-FTL sqlite3 -ni " + p.root + p.files[0] + " SELECT"; len(ran) != 1 || !strings.HasPrefix(ran[0], want) {
			t.Errorf("%s: ran %q", c.name, ran)
		}
		if err := p.Apply(ctx, nil); err != nil || ran[len(ran)-1] != "pihole updateGravity" {
			t.Errorf("%s: ran %q, %v", c.name, ran, err)
		}
	}
}
