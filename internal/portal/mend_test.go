// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"context"
	"testing"
	"time"
)

// mended waits until a portal whose store was away changes things again,
// and says how many times it read everything back meanwhile.
func mended(t *testing.T, p *Portal, st *brittleStore) int {
	t.Helper()
	st.mu.Lock()
	before := st.loads
	st.mu.Unlock()
	p.mu.Lock()
	p.retryAt = time.Time{}
	p.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go p.watchStore(ctx)
	select {
	case p.wake <- struct{}{}:
	default:
	}
	for deadline := time.Now().Add(10 * time.Second); ; {
		p.mu.Lock()
		down := p.down
		p.mu.Unlock()
		if down == "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the portal did not carry on by itself: %s", down)
		}
		time.Sleep(20 * time.Millisecond)
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.loads - before
}
