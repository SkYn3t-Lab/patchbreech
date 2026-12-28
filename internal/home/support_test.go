// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package home

import (
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/support"
)

func TestTheSupportOfTheSystem(t *testing.T) {
	p := computer()
	h, typed, _ := serving(t, p)
	if s := h.State().Support; s != nil {
		t.Errorf("a computer that names no system: %+v", s)
	}
	if _, out, _ := typed("status"); strings.Contains(out, "system support") {
		t.Errorf("status of a computer that names no system: %q", out)
	}

	p = computer()
	p.asset = &model.Asset{System: "Ubuntu 16.04.7 LTS", SystemID: "ubuntu", Version: "16.04"}
	h, typed, _ = serving(t, p)
	s := h.State().Support
	if s == nil || s.State != support.Ended || !strings.HasPrefix(s.Text, "Support for Ubuntu 16.04 LTS ended ") {
		t.Fatalf("a system past its end: %+v", s)
	}
	if _, out, _ := typed("status"); !strings.Contains(out, "system support: "+s.Text+"\n") {
		t.Errorf("status: %q", out)
	}
}
