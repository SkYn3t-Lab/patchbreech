// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// amazonMachine answers the one question dnf's commands ask of a machine
// first, and notes every dnf command it was given.
type amazonMachine struct {
	held string
	ran  []string
}

func (m *amazonMachine) Run(_ context.Context, name string, args ...string) (string, error) {
	if name == "sh" {
		return m.held, nil
	}
	if name == "dnf" {
		m.ran = append(m.ran, strings.Join(args, " "))
	}
	return "", nil
}

// On an Amazon Linux 2023 held to its release, every dnf command that
// looks for updates or installs them names the latest release; on any
// other machine, and on one whose administrator chose a release, nothing
// is added.
func TestAmazonLinuxIsAskedForItsLatestRelease(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		held string
		want bool
	}{{"held\n", true}, {"", false}} {
		m := &amazonMachine{held: c.held}
		p := dnfProvider{m}
		p.Check(ctx)
		p.Check(ctx, "--security")
		p.Refresh(ctx)
		p.Apply(ctx, []model.Update{{Name: "openssl.x86_64"}})
		p.WouldInstall(ctx, []model.Update{{Name: "openssl.x86_64"}})
		p.fixed(ctx)
		if len(m.ran) < 6 {
			t.Fatalf("dnf was run %d times: %v", len(m.ran), m.ran)
		}
		for _, line := range m.ran {
			if strings.HasSuffix(line, " --releasever=latest") != c.want {
				t.Errorf("held=%q: dnf %s", c.held, line)
			}
		}
	}
	if !strings.Contains(amazonHeld, `[ ! -s /etc/dnf/vars/releasever ]`) || !strings.Contains(amazonHeld, `"$VERSION_ID" = 2023`) {
		t.Error("the question no longer leaves a chosen release alone, or asks of another system")
	}
}
