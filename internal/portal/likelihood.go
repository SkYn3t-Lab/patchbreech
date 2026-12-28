// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// How likely each vulnerability is to be attacked in the next 30 days, by
// the scores of EPSS that FIRST.org's group publishes every day. The portal
// fetches all of them and looks the fleet's vulnerabilities up here, so
// nothing about the fleet is sent. How serious a vulnerability is, its
// publisher says; how likely, this does: of two that are as serious, the
// likelier one comes first.

// byLikelihood is what a list of vulnerabilities is asked with to have the
// likeliest first, whatever their rating.
const byLikelihood = "likelihood"

// likelihoods are the scores as they were last fetched, or nil.
func (p *Portal) likelihoods() *updates.Likelihoods { return p.likely.Load() }

// learnLikelihoods takes scores that were fetched, and has what was made
// with the ones before made anew.
func (p *Portal) learnLikelihoods(l *updates.Likelihoods) {
	if l == nil || l == p.likelihoods() {
		return
	}
	p.likely.Store(l)
	p.mu.Lock()
	p.reportsNow++
	p.done()
}

// watchLikelihoods keeps the scores up to date until the portal stops. They
// are not fetched while no pending update names a vulnerability.
func (p *Portal) watchLikelihoods(ctx context.Context, address string) {
	if address == "none" {
		return
	}
	if u, err := url.Parse(address); err != nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http" {
		logs.Logf("error", "The address of the scores that say how likely vulnerabilities are to be attacked is not one, so none is shown", "address", address)
		return
	}
	feed := &updates.LikelihoodFeed{Address: address, Client: &http.Client{Timeout: 2 * time.Minute}}
	for {
		again := time.Minute
		if fleet, _ := p.openFleet(); len(p.vulnLines()) > 0 || len(fleet) > 0 {
			p.learnLikelihoods(feed.Now(ctx, time.Now()))
			again = time.Hour
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(again):
		}
	}
}

// likeliest is the highest score among some vulnerabilities, or nil when
// none has one.
func likeliest(l *updates.Likelihoods, ids []string) *updates.Likelihood {
	if one, ok := l.Highest(ids); ok {
		return &one
	}
	return nil
}

// epss is that score as the API gives it: the probability and the share of
// all vulnerabilities that score as low or lower, both nothing without one.
func epss(l *updates.Likelihood) (score, percentile *float32) {
	if l == nil {
		return nil, nil
	}
	return &l.Score, &l.Percentile
}

func scoreOf(l *updates.Likelihood) float32 {
	if l == nil {
		return -1
	}
	return l.Score
}

// likelyShown is a score as a page says it: in a few characters, and in full.
type likelyShown struct{ Words, Says string }

func shownLikely(l *updates.Likelihood) *likelyShown {
	if l == nil {
		return nil
	}
	return &likelyShown{l.Percent(), fmt.Sprintf("%.2f%% likely to be attacked somewhere in the next 30 days, which is as high as or higher than %.1f%% of all vulnerabilities (EPSS)", 100*l.Score, 100*l.Percentile)}
}

// Shown is a line's likelihood as the page says it.
func (v vulnLine) Shown() *likelyShown { return shownLikely(v.Likely) }

// Likely is the highest likelihood among an update's vulnerabilities, for a
// reader who may see vulnerabilities at all.
func (v view) Likely(ids []string) *likelyShown {
	if !v.May(areaVulns, levelRead) {
		return nil
	}
	return shownLikely(likeliest(v.likely, ids))
}

// rankVulnLines marks lines that are in the page's order with who uses them
// and how likely they are, and orders them by that: those attackers are
// known to use, then the worst rated, then the likeliest. What is alike in
// all three stays as it came, the most widespread first.
func (p *Portal) rankVulnLines(lines []vulnLine) {
	known, likely := p.known(), p.likelihoods()
	for i := range lines {
		lines[i].Exploited = known[lines[i].ID]
		lines[i].Likely = likeliest(likely, []string{lines[i].ID})
	}
	sort.SliceStable(lines, func(a, b int) bool {
		x, y := lines[a], lines[b]
		if x.Exploited != y.Exploited {
			return x.Exploited
		}
		if rx, ry := updates.SeverityRank[x.Severity], updates.SeverityRank[y.Severity]; rx != ry {
			return rx > ry
		}
		return scoreOf(x.Likely) > scoreOf(y.Likely)
	})
}

// vulnLinesBy is lines in the order a reader asked for: the page's own, or
// the likeliest first.
func vulnLinesBy(by string, lines []vulnLine) []vulnLine {
	if by != byLikelihood {
		return lines
	}
	out := append([]vulnLine(nil), lines...)
	sort.SliceStable(out, func(a, b int) bool { return scoreOf(out[a].Likely) > scoreOf(out[b].Likely) })
	return out
}
