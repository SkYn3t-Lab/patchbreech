// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// changelogCount answers every changelog with nothing and counts them.
type changelogCount struct{ asked atomic.Int32 }

func (c *changelogCount) Run(_ context.Context, name string, args ...string) (string, error) {
	if strings.Contains(strings.Join(args, " "), "changelog") {
		c.asked.Add(1)
	}
	return "", nil
}

// The first report of a machine that has just enrolled does not wait for
// changelogs, and the scan after it reads them.
func TestTheFirstReportDoesNotWaitForChangelogs(t *testing.T) {
	keep := func(k *kept) map[string]keptItem {
		k.mu.Lock()
		defer k.mu.Unlock()
		was := k.what
		k.what = nil
		return was
	}
	read, failed := keep(&Changelogs), keep(&changelogsFailed)
	t.Cleanup(func() { Changelogs.what, changelogsFailed.what = read, failed })

	c := &changelogCount{}
	p := aptProvider{c, ""}
	found := []model.Update{{Provider: "apt", Name: "acme-tool", Current: "1.0-1", Target: "1.0-2"}, {Provider: "apt", Name: "acme-lib", Current: "2.0-1", Target: "2.0-2"}}
	p.fixed(InHurry(context.Background()), found, nil)
	if n := c.asked.Load(); n != 0 {
		t.Errorf("a scan in a hurry asked for %d changelogs", n)
	}
	p.fixed(context.Background(), found, nil)
	if n := c.asked.Load(); n != 2 {
		t.Errorf("the scan after it asked for %d changelogs, want 2", n)
	}
}
