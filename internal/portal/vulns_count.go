// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"context"
	"errors"
	"sync"
	"time"
)

// How many vulnerabilities have a fix waiting, counted by the database.
//
// The Vulnerabilities page works from every device's list, which it needs:
// it names each device and each update. The Dashboard page and the numbers
// kept of each day need five numbers of it and no list, and reading every
// list into the portal for five numbers is, on a large fleet, millions of
// rows whenever a device has changed. The lists are in the database, so
// the database counts.
//
// The counting is vulnsIn's, said again as a query, and has to agree with
// it: a test on a real server holds the two equal
// (TestPgLiveStoreVulnCounts).

// vulnCountQuery counts over the pending updates of every device that has
// not had its access ended, as vulnsIn does: an update that names no
// version to install is passed over; a security fix that says nothing of
// what it fixes is counted as silent; a vulnerability is rated as the
// worst-rated update that fixes it, and a rating that is none of the four
// counts as no rating.
const vulnCountQuery = `WITH f AS MATERIALIZED (
	SELECT u.device_id, u.cves,
		CASE u.severity WHEN 'critical' THEN 4 WHEN 'important' THEN 3 WHEN 'moderate' THEN 2 WHEN 'low' THEN 1 ELSE 0 END AS rank
	FROM device_updates u JOIN devices d ON d.id = u.device_id AND NOT d.revoked
	WHERE u.available <> '' AND (u.security_fix OR cardinality(u.cves) > 0)
), c AS (
	SELECT id, max(f.rank) AS rank FROM f CROSS JOIN LATERAL unnest(f.cves) AS id GROUP BY id
)
SELECT
	(SELECT count(*) FROM f WHERE cardinality(cves) = 0),
	(SELECT count(*) FROM f WHERE cardinality(cves) > 0),
	(SELECT count(DISTINCT device_id) FROM f WHERE cardinality(cves) > 0),
	count(*),
	count(*) FILTER (WHERE rank = 4), count(*) FILTER (WHERE rank = 3), count(*) FILTER (WHERE rank = 2),
	count(*) FILTER (WHERE rank = 1), count(*) FILTER (WHERE rank = 0)
FROM c`

// vulnCounts is the whole picture of the vulnerabilities in numbers, as
// vulnsIn's totals are, counted by the database.
func (s *pgStore) vulnCounts() (vulnTotals, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	t := vulnTotals{By: map[string]int{}}
	var by [5]int
	if err := s.pool.QueryRow(ctx, vulnCountQuery).Scan(&t.Silent, &t.Updates, &t.Devices, &t.Vulns, &by[0], &by[1], &by[2], &by[3], &by[4]); err != nil {
		return vulnTotals{}, err
	}
	for i, rating := range []string{"critical", "important", "moderate", "low", ""} {
		if by[i] > 0 {
			t.By[rating] = by[i]
		}
	}
	return t, nil
}

// vulnTotals is those numbers, kept until a device changes. A store that
// has no database to ask says so, and they are worked out from the lists.
func (p *Portal) vulnTotals() vulnTotals {
	got := p.keptVulnTotals.ofStore(p, func() (*vulnTotals, error) {
		t, err := p.store.vulnCounts()
		if errors.Is(err, errNotInSQL) {
			_, t = p.vulns()
			err = nil
		}
		p.lastVulns.note(t, err)
		return &t, err
	})
	if got == nil {
		// Never read, and it could not be read now.
		return vulnTotals{By: map[string]int{}}
	}
	return *got
}

// vulnsLast is the count as it was last read, when that was, and whether
// the reading tried since then failed. The count kept until a device
// changes gives out what was read last when it cannot be read now, which
// is right for a page that must be served; a page that shows the count
// has to be able to say that it is old, and how old.
type vulnsLast struct {
	mu     sync.Mutex
	totals vulnTotals
	at     time.Time
	failed bool
}

// note records how a reading of the count ended.
func (l *vulnsLast) note(t vulnTotals, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.failed = err != nil; !l.failed {
		l.totals, l.at = t, time.Now()
	}
}

// vulnTotalsLast is the count as it was last read and when, and whether
// the last reading tried failed, so that the count is older than the page
// that asks. The time is nought when it was never read. It waits for no
// reading: a page that gave up waiting for one asks here.
func (p *Portal) vulnTotalsLast() (totals vulnTotals, at time.Time, failed bool) {
	p.lastVulns.mu.Lock()
	defer p.lastVulns.mu.Unlock()
	totals = p.lastVulns.totals
	if totals.By == nil {
		totals.By = map[string]int{}
	}
	return totals, p.lastVulns.at, p.lastVulns.failed
}
