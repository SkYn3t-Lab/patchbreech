// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/postgres"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// The vulnerabilities nobody has published a fix for, by Debian's and
// Ubuntu's own data (internal/updates/open.go). The portal fetches it once a
// day for the releases its devices have, and joins it with what is installed
// on them, so nothing about the fleet is sent. There is nothing to install
// for one, so none is ever pending, and no deadline, goal, policy or job
// knows of them.

// openLine is one such vulnerability, on one device or across several.
type openLine struct {
	ID       string
	Severity string
	// Says is the publishers' own words for it, Packages the source
	// packages that have it, and Waiting the devices that have one of those.
	Says     string
	Packages []string
	Waiting  int
	// Exploited says that attackers are known to use it, and Likely how
	// likely it is to be attacked.
	Exploited bool
	Likely    *updates.Likelihood
}

// Shown is a line's likelihood as a page says it.
func (l openLine) Shown() *likelyShown { return shownLikely(l.Likely) }

const (
	openEvery = 24 * time.Hour
	openAgain = time.Hour // after it could not be fetched
)

// openWords tidies what the database gathered: the source packages, each
// once, and the publishers' words.
func openWords(packages, says string) ([]string, string) {
	names := strings.Fields(packages)
	slices.Sort(names)
	words := strings.Split(says, "; ")
	slices.Sort(words)
	return slices.Compact(names), strings.Join(slices.Compact(words), "; ")
}

func severityOfRank(rank int) string {
	if rank < 1 || rank > 4 {
		return ""
	}
	return []string{"low", "moderate", "important", "critical"}[rank-1]
}

// openRanked marks lines with who uses them and how likely they are, and
// puts them in the page's order: those attackers use, the worst rated, the
// most widespread, the newest.
func (p *Portal) openRanked(lines []openLine) []openLine {
	known, likely := p.known(), p.likelihoods()
	out := slices.Clone(lines)
	for i := range out {
		out[i].Exploited = known[out[i].ID]
		out[i].Likely = likeliest(likely, []string{out[i].ID})
	}
	sort.SliceStable(out, func(a, b int) bool {
		x, y := out[a], out[b]
		if x.Exploited != y.Exploited {
			return x.Exploited
		}
		if rx, ry := updates.SeverityRank[x.Severity], updates.SeverityRank[y.Severity]; rx != ry {
			return rx > ry
		}
		if x.Waiting != y.Waiting {
			return x.Waiting > y.Waiting
		}
		return cveNewer(x.ID, y.ID)
	})
	return out
}

// openFleet is every open vulnerability some device has, as last counted.
func (p *Portal) openFleet() ([]openLine, error) {
	if kept := p.openKept.Load(); kept != nil {
		return p.openRanked(*kept), nil
	}
	lines, err := p.store.openLines()
	if err != nil {
		return nil, err
	}
	p.openKept.Store(&lines)
	return p.openRanked(lines), nil
}

// openOf is the open vulnerabilities of one device, or of every one.
func (p *Portal) openOf(device string) ([]openLine, error) {
	if device == "" {
		return p.openFleet()
	}
	lines, err := p.store.openAmong([]string{device})
	return p.openRanked(lines), err
}

// openMatching is the lines a rating and a search leave.
func openMatching(all []openLine, rating, q string) []openLine {
	var out []openLine
	for _, l := range all {
		if ratedAs(rating, l.Severity, l.Exploited) && (q == "" || strings.Contains(strings.ToLower(l.ID+" "+strings.Join(l.Packages, " ")), q)) {
			out = append(out, l)
		}
	}
	return out
}

// openShown is a list of them as a page shows it.
type openShown struct {
	Rows  []openLine
	Found int
	Turn  turning
	// Sheet is the spreadsheet of what the page's filters leave, and Device
	// the one device the list is of, or empty for the fleet, where each line
	// counts its devices and links them when Devices says so.
	Sheet, Device string
	Devices       bool
	// Failed says that they could not be read.
	Failed bool
	// Ubuntu says that an Ubuntu release is among the devices listed, whose
	// kernels' open vulnerabilities its data does not name.
	Ubuntu bool
}

// openPage is the part of a page that lists them: of one device or of the
// fleet, what a rating and a search leave.
func (p *Portal) openPage(r *http.Request, v view, device, rating, q string) openShown {
	out := openShown{Device: device, Devices: v.May(areaDevices, levelRead), Sheet: sheetLink("/vulnerabilities-without-a-fix.csv", "rated", rating, "device", device, "q", q)}
	for _, d := range p.Devices() {
		if !d.Revoked && (device == "" || d.ID == device) && d.Report != nil && d.Report.Asset != nil && d.Report.Asset.SystemID == "ubuntu" {
			out.Ubuntu = true
		}
	}
	lines, err := p.openOf(device)
	if err != nil {
		logs.Logf("error", "The vulnerabilities with no published fix could not be read", "why", err.Error())
		out.Failed = true
		return out
	}
	lines = openMatching(lines, rating, q)
	out.Found = len(lines)
	out.Rows, out.Turn = turnBy(lines, 100, r, "open")
	return out
}

// openFeeds is where the publishers' data is fetched from; "none" fetches
// nothing of that publisher's.
type openFeeds struct {
	Debian, Ubuntu string
	client         *http.Client
	failed         map[string]time.Time // by publisher or release
	// empty is when a release was last found to have nothing open, which is
	// not asked about again for a day.
	empty map[string]time.Time
}

func (f *openFeeds) enabled(system string) bool {
	switch system {
	case "debian":
		return f.Debian != "none"
	case "ubuntu":
		return f.Ubuntu != "none"
	}
	return false
}

// openReleases is the releases some device has, of those whose data is
// fetched: by release, its codename.
func (p *Portal) openReleases(f *openFeeds) map[string]string {
	out := map[string]string{}
	for _, d := range p.Devices() {
		if d.Revoked || d.Report == nil || d.Report.Asset == nil {
			continue
		}
		a := d.Report.Asset
		if release, codename, ok := updates.OpenRelease(a.SystemID, a.Version); ok && f.enabled(a.SystemID) {
			out[release] = codename
		}
	}
	return out
}

// refreshOpen fetches what is a day old, forgets the releases no device has
// any more, and counts again. What cannot be fetched is kept as it was.
func (p *Portal) refreshOpen(ctx context.Context, f *openFeeds, now time.Time) {
	releases := p.openReleases(f)
	if err := p.store.openForget(text.SortedKeys(releases)); err != nil {
		logs.Logf("error", "Old data about vulnerabilities could not be removed", "why", err.Error())
		return
	}
	fetched, err := p.store.openFetched()
	if err != nil {
		logs.Logf("error", "When the data about vulnerabilities was read could not be told", "why", err.Error())
		return
	}
	if f.empty == nil {
		f.empty = map[string]time.Time{}
	}
	due := func(release string) bool {
		if now.Sub(f.empty[release]).Abs() < openEvery {
			return false
		}
		age := now.Sub(fetched[release])
		return age < 0 || age >= openEvery
	}
	if f.failed == nil {
		f.failed = map[string]time.Time{}
	}
	failed := func(key string, err error) {
		f.failed[key] = now
		logs.Logf("warn", "The data that says which vulnerabilities have no published fix could not be fetched, so the last is used; it is asked for again in an hour", "for", key, "error", err.Error())
	}
	keep := func(release string, rows []updates.OpenVuln) {
		if err := p.store.openReplace(release, rows, now); err != nil {
			failed(release, err)
		}
	}
	// One file holds every release of Debian's, so all of them are read
	// from it when any is due.
	debian, debianDue, since := map[string]string{}, false, now
	for release, codename := range releases {
		if !strings.HasPrefix(release, "debian/") {
			continue
		}
		debian[codename] = release
		debianDue = debianDue || due(release)
		if fetched[release].Before(since) {
			since = fetched[release] // nothing, when one was never read
		}
	}
	if debianDue && now.Sub(f.failed["debian"]).Abs() >= openAgain {
		rows, empty, err := updates.FetchDebianOpen(ctx, f.client, f.Debian, debian, since)
		switch {
		case errors.Is(err, updates.ErrNotChanged):
			for _, release := range debian {
				if err := p.store.openTouch(release, now); err != nil {
					failed("debian", err)
				}
			}
		case err != nil:
			failed("debian", err)
		default:
			for _, release := range text.SortedKeys(rows) {
				keep(release, rows[release])
			}
			for _, release := range empty {
				f.empty[release] = now
				logs.Logf("warn", "The data that says which vulnerabilities have no published fix has nothing for a release, which is not believed; what was read before is kept, and it is asked for again tomorrow", "for", release)
			}
		}
	}
	for _, release := range text.SortedKeys(releases) {
		if !strings.HasPrefix(release, "ubuntu/") || !due(release) || now.Sub(f.failed[release]).Abs() < openAgain {
			continue
		}
		rows, err := updates.FetchUbuntuOpen(ctx, f.client, f.Ubuntu, releases[release], release, fetched[release])
		switch {
		case errors.Is(err, updates.ErrNotChanged):
			if err := p.store.openTouch(release, now); err != nil {
				failed(release, err)
			}
		case err != nil:
			failed(release, err)
		default:
			keep(release, rows)
		}
	}
	p.recountOpen()
}

// recountOpen counts again what every device has, and keeps it for the
// pages.
func (p *Portal) recountOpen() {
	if err := p.store.openRecount(); err != nil {
		logs.Logf("error", "The vulnerabilities with no published fix could not be counted", "why", err.Error())
		return
	}
	lines, err := p.store.openLines()
	if err != nil {
		logs.Logf("error", "The vulnerabilities with no published fix could not be read", "why", err.Error())
		return
	}
	p.openKept.Store(&lines)
}

// watchOpen keeps the data up to date until the portal stops. The counts are
// made again every hour, as devices report.
func (p *Portal) watchOpen(ctx context.Context, debian, ubuntu string) {
	f := &openFeeds{Debian: debian, Ubuntu: ubuntu}
	for _, one := range []*string{&f.Debian, &f.Ubuntu} {
		if u, err := url.Parse(*one); *one != "none" && (err != nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http") {
			logs.Logf("error", "The address of the data about vulnerabilities with no published fix is not one, so none is shown from it", "address", *one)
			*one = "none"
		}
	}
	for {
		// With no release to fetch for, the pass only removes what is
		// left of releases there were.
		again := time.Minute
		if len(p.openReleases(f)) > 0 {
			again = time.Hour
		}
		p.refreshOpen(ctx, f, time.Now())
		if f.Debian == "none" && f.Ubuntu == "none" {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(again):
		}
	}
}

// webOpen serves the spreadsheet of them.
func (p *Portal) webOpen(mux *http.ServeMux) {
	mux.HandleFunc("GET /vulnerabilities-without-a-fix.csv", p.signedIn(areaVulns, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		q := r.URL.Query()
		lines, err := p.openOf(q.Get("device"))
		if err != nil {
			logs.Logf("error", "The vulnerabilities with no published fix could not be read", "why", err.Error())
			http.Error(w, "The vulnerabilities could not be read just now. Nothing was changed; try again in a moment.", http.StatusServiceUnavailable)
			return
		}
		var out *csv.Writer = sheet(w, "vulnerabilities-without-a-fix", "vulnerability", "rated", "publisher says", "source packages", "devices", "exploited in the wild")
		for _, l := range openMatching(lines, q.Get("rated"), strings.ToLower(strings.TrimSpace(q.Get("q")))) {
			out.Write([]string{l.ID, severityLabel(l.Severity), plain(l.Says), plain(strings.Join(l.Packages, " ")), strconv.Itoa(l.Waiting), map[bool]string{true: "yes"}[l.Exploited]})
		}
		out.Flush()
	}))
}

// --- the database ---

func (s *pgStore) openFetched() (map[string]time.Time, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rows, err := s.pool.Query(ctx, "SELECT release, extract(epoch FROM fetched)::bigint FROM open_vuln_releases")
	if err != nil {
		return nil, err
	}
	out := map[string]time.Time{}
	for rows.Next() {
		var release string
		var at int64
		if err := rows.Scan(&release, &at); err != nil {
			return nil, err
		}
		out[release] = time.Unix(at, 0)
	}
	return out, nil
}

func (s *pgStore) openTouch(release string, at time.Time) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err := s.pool.Exec(ctx, "UPDATE open_vuln_releases SET fetched = to_timestamp($2::bigint) WHERE release = $1", release, at.Unix())
	return err
}

func (s *pgStore) openReplace(release string, found []updates.OpenVuln, at time.Time) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	return s.pool.Tx(ctx, func(tx *postgres.Tx) error {
		if _, err := tx.Exec(ctx, "DELETE FROM open_vulns WHERE release = $1", release); err != nil {
			return err
		}
		for from := 0; from < len(found); from += 5000 {
			b, err := json.Marshal(found[from:min(from+5000, len(found))])
			if err != nil {
				return err
			}
			// A file can name a vulnerability of a source package twice.
			if _, err := tx.Exec(ctx, `INSERT INTO open_vulns (release, source, cve, status, urgency, rank)
SELECT release, source, cve, status, urgency, rank FROM jsonb_populate_recordset(null::open_vulns, $1::jsonb)
ON CONFLICT DO NOTHING`, string(pgCleanJSON(b))); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `INSERT INTO open_vuln_releases (release, fetched) VALUES ($1, to_timestamp($2::bigint))
ON CONFLICT (release) DO UPDATE SET fetched = EXCLUDED.fetched`, release, at.Unix())
		return err
	})
}

// openForget removes what is kept of every release that is not named.
func (s *pgStore) openForget(keep []string) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for _, table := range []string{"open_vulns", "open_vuln_releases"} {
		if _, err := s.pool.Exec(ctx, "DELETE FROM "+table+" WHERE NOT (release = ANY($1::text[]))", pgTextArray(keep)); err != nil {
			return err
		}
	}
	return nil
}

// openCountQuery makes a line for each open vulnerability among the devices
// named, or among all when none is. Vulnerabilities that the same source
// packages of a release have are counted once together.
const openCountQuery = `WITH installed AS MATERIALIZED (
	SELECT DISTINCT r.release, coalesce(nullif(s.source, ''), s.name) AS source, s.device_id
	FROM (SELECT d.id, a.system_id || '/' || a.system_version AS release
		FROM devices d JOIN device_assets a ON a.device_id = d.id
		WHERE NOT d.revoked AND a.system_id IN ('debian', 'ubuntu')
		AND (cardinality($1::text[]) = 0 OR d.id = ANY($1::text[]))) r
	JOIN device_software s ON s.device_id = r.id AND s.kind = 'apt'
), have AS (
	SELECT DISTINCT release, source FROM installed
), per AS (
	SELECT o.release, o.cve, array_agg(o.source ORDER BY o.source) AS sources, max(o.rank) AS rank,
		string_agg(DISTINCT o.status || CASE WHEN o.urgency <> '' THEN ', ' || o.urgency ELSE '' END, '; ') AS says
	FROM open_vulns o JOIN have h ON h.release = o.release AND h.source = o.source
	GROUP BY o.release, o.cve
), counted AS (
	SELECT s.release, s.sources, count(DISTINCT i.device_id) AS n
	FROM (SELECT DISTINCT release, sources FROM per) s
	CROSS JOIN LATERAL unnest(s.sources) AS u(source)
	JOIN installed i ON i.release = s.release AND i.source = u.source
	GROUP BY s.release, s.sources
)
SELECT p.cve, max(p.rank)::bigint, sum(c.n)::bigint, string_agg(DISTINCT array_to_string(p.sources, ' '), ' '), string_agg(DISTINCT p.says, '; ')
FROM per p JOIN counted c ON c.release = p.release AND c.sources = p.sources
GROUP BY p.cve`

func scanOpen(rows *postgres.Rows) ([]openLine, error) {
	var out []openLine
	for rows.Next() {
		var l openLine
		var rank int
		var packages, says string
		if err := rows.Scan(&l.ID, &rank, &l.Waiting, &packages, &says); err != nil {
			return nil, err
		}
		l.Severity = severityOfRank(rank)
		l.Packages, l.Says = openWords(packages, says)
		out = append(out, l)
	}
	return out, nil
}

// openAmong is the open vulnerabilities of some devices, counted over them.
func (s *pgStore) openAmong(ids []string) ([]openLine, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	rows, err := s.pool.Query(ctx, openCountQuery, pgTextArray(ids))
	if err != nil {
		return nil, err
	}
	return scanOpen(rows)
}

func (s *pgStore) openRecount() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	return s.pool.Tx(ctx, func(tx *postgres.Tx) error {
		if _, err := tx.Exec(ctx, "DELETE FROM open_vuln_counts"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "INSERT INTO open_vuln_counts (cve, rank, devices, packages, says) "+openCountQuery, pgTextArray(nil))
		return err
	})
}

func (s *pgStore) openLines() ([]openLine, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	rows, err := s.pool.Query(ctx, "SELECT cve, rank, devices, packages, says FROM open_vuln_counts")
	if err != nil {
		return nil, err
	}
	return scanOpen(rows)
}

// openDevices is the devices that have each of some open vulnerabilities,
// by ID.
func (s *pgStore) openDevices(cves []string) (map[string][]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT o.cve, s.device_id
FROM open_vulns o
JOIN device_software s ON s.kind = 'apt' AND coalesce(nullif(s.source, ''), s.name) = o.source
JOIN devices d ON d.id = s.device_id AND NOT d.revoked
JOIN device_assets a ON a.device_id = d.id AND a.system_id || '/' || a.system_version = o.release
WHERE o.cve = ANY($1::text[])
ORDER BY 1, 2`, pgTextArray(cves))
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for rows.Next() {
		var cve, id string
		if err := rows.Scan(&cve, &id); err != nil {
			return nil, err
		}
		out[cve] = append(out[cve], id)
	}
	return out, nil
}
