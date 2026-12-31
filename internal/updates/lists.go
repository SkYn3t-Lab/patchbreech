// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// Most kinds of update are found in a list the machine keeps of what its
// package sources offer. From an old list a scan finds nothing pending and
// says so without an error, so the agent brings each list up to date itself
// and says of a kind whose list is old that it could not be checked.
const (
	listsEvery = 6 * time.Hour    // how old a list may get before a scan brings it up to date
	listsRetry = 15 * time.Minute // how long after a failure it is tried again
	listsOld   = 48 * time.Hour   // from when what is found in it cannot be trusted
	listsMade  = 7 * 24 * time.Hour
)

// Dated is a kind of update whose list says when its publisher made it.
// That is worth more than when it was last asked for: winget's own update
// of its index can end well and leave an index months old.
type Dated interface {
	// ListMade is when the list was made; false when that cannot be read.
	ListMade(ctx context.Context) (time.Time, bool)
}

// listState is how the last attempts to bring one list up to date went.
type listState struct {
	good, tried time.Time
	why         string // why the last attempt failed; empty when it did not
}

// listStates remembers them, by device and kind, while the agent runs. An
// agent that starts knows of none, so its first scan refreshes every list.
type listStates struct {
	mu sync.Mutex
	of map[string]listState
}

var Lists = listStates{of: map[string]listState{}}

// refresh brings one kind's list up to date and remembers how that went.
func (l *listStates) refresh(ctx context.Context, device string, p Provider, now time.Time) error {
	rf, ok := p.(Refresher)
	if !ok {
		return nil
	}
	err := rf.Refresh(ctx)
	l.mu.Lock()
	defer l.mu.Unlock()
	s := l.of[device+"\n"+p.Name()]
	s.tried, s.why = now, ""
	if err != nil {
		s.why = err.Error()
	} else {
		s.good = now
	}
	l.of[device+"\n"+p.Name()] = s
	return err
}

func (l *listStates) state(device, kind string) listState {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.of[device+"\n"+kind]
}

// Keep refreshes the lists of a device that are due for it, before a scan.
func (l *listStates) Keep(ctx context.Context, device string, list []Provider, now time.Time) {
	for _, p := range list {
		if _, ok := p.(Refresher); !ok || !p.Present(ctx) {
			continue
		}
		if s := l.state(device, p.Name()); now.Sub(s.good) < listsEvery || s.why != "" && now.Sub(s.tried) < listsRetry {
			continue
		}
		if err := l.refresh(ctx, device, p, now); err != nil {
			logs.Logf("warn", "A list of what can be updated could not be brought up to date", "kind", p.Name(), "device", device, "why", err.Error())
		}
	}
}

// old says why what a scan finds of a kind cannot be trusted, or nothing.
func (l *listStates) old(ctx context.Context, device string, p Provider, now time.Time) string {
	if _, ok := p.(Refresher); !ok {
		return ""
	}
	s := l.state(device, p.Name())
	why := ""
	if s.why != "" {
		why = " The last attempt to refresh it failed: " + s.why
	}
	if d, ok := p.(Dated); ok {
		if made, known := d.ListMade(ctx); known {
			if now.Sub(made) > listsMade {
				return fmt.Sprintf("its list of what can be updated was made on %s, too long ago to say that nothing newer is out.%s", made.Format("2 January 2006"), why)
			}
			return ""
		}
	}
	switch {
	case s.good.IsZero() && s.why != "":
		return "its list of what can be updated could not be refreshed, and how old it is is not known." + why
	case !s.good.IsZero() && now.Sub(s.good) > listsOld:
		return fmt.Sprintf("its list of what can be updated was last refreshed %s, too long ago to say that nothing newer is out.%s", text.Ago(now.Sub(s.good)), why)
	}
	return ""
}

// asOf is when the list of a kind is from, or the zero time.
func (l *listStates) asOf(ctx context.Context, device string, p Provider) time.Time {
	if d, ok := p.(Dated); ok {
		if made, known := d.ListMade(ctx); known {
			return made
		}
	}
	return l.state(device, p.Name()).good
}

// Say adds to a report when each kind's list is from, and every kind whose
// list is too old.
func (l *listStates) Say(ctx context.Context, device string, list []Provider, r *model.Report, now time.Time) {
	for _, p := range list {
		if !model.Has(r.Providers, p.Name()) {
			continue
		}
		if of := l.asOf(ctx, device, p); !of.IsZero() {
			if r.Lists == nil {
				r.Lists = map[string]time.Time{}
			}
			r.Lists[p.Name()] = of
		}
		// A scan that tried to refresh the list itself has said why that failed.
		if s := l.state(device, p.Name()); s.why != "" && strings.Contains(r.Errors[p.Name()], s.why) {
			continue
		}
		if why := l.old(ctx, device, p, now); why != "" {
			if r.Errors == nil {
				r.Errors = map[string]string{}
			}
			r.Errors[p.Name()] = joinSentences(r.Errors[p.Name()], why)
		}
	}
}
