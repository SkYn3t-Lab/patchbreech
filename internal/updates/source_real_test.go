// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// On a Windows computer with an older version of a program, as an
// administrator: PATCHBREECH_SOURCE_NAME is the name Windows lists it under
// and PATCHBREECH_SOURCE_PAGE its publisher's page. The program is followed by
// that page and updated for real.
func TestASourceForReal(t *testing.T) {
	name, page := os.Getenv("PATCHBREECH_SOURCE_NAME"), os.Getenv("PATCHBREECH_SOURCE_PAGE")
	if name == "" || page == "" || runtime.GOOS != "windows" {
		t.Skip("no program is named")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	// A page on this computer, by its name and by its address, is refused
	// before anything is asked of it; the publisher's own page is not.
	for _, inside := range []string{"https://localhost/", "https://127.0.0.1:8495/", "https://[::1]/"} {
		_, err := FindSource(ctx, hostos.Local{}, name, inside)
		if err == nil || !strings.Contains(err.Error(), "this computer or a private network") {
			t.Fatalf("a page at %s: %v", inside, err)
		}
		t.Logf("refused, as it has to be: %s: %v", inside, err)
	}
	s, err := FindSource(ctx, hostos.Local{}, name, page)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("installed %s, on the page %s, file %s, signed by %q, sum %q", s.Installed, s.Version, s.Program.File, s.Signer, s.Program.Sum)
	VendorPrograms.Set([]VendorProgram{s.Program})
	defer VendorPrograms.Set(nil)
	p := releaseProvider{x: hostos.Local{}, script: hostos.RunScript}
	found, err := p.Scan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 {
		t.Fatalf("a scan finds %+v, want one update", found)
	}
	t.Logf("a scan finds %+v", found[0])
	if err := p.Apply(ctx, []model.Update{found[0]}); err != nil {
		t.Fatal(err)
	}
	if found, err = p.Scan(ctx); err != nil || len(found) != 0 {
		t.Errorf("afterward a scan finds %+v, %v", found, err)
	}
	after, err := p.installed(ctx, s.Program)
	t.Logf("now installed: %s, %v", after, err)
}
