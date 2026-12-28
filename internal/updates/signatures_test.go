// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"os"
	"path/filepath"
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
