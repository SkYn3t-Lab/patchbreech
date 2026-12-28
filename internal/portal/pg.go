// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

// The portal's store in PostgreSQL.
//
// The portal changes what it holds in memory, under its one lock, and tells
// the store what it changed. The store only notes it, and writes everything
// noted in one transaction when the portal says the change is complete
// (commit), before the request that made the change is answered. So what is
// in the database is always the portal's state after some whole request,
// never half of one.
//
// One portal writes to one database. Which portal that is, is a row in the
// database: a store makes itself the writer when it opens, says so again
// inside every transaction it writes and every few seconds besides, and
// gives the place up when it closes. A second portal started on the same
// database is refused for as long as the first was heard from within the
// last minute. A transaction of a portal that is no longer the writer
// changes nothing: it finds that out before it writes, and stops.
//
// The row is used, and not a lock held by the session, so that nothing
// depends on one connection staying the same connection: that is what
// makes it safe behind a pooler that hands a session a different server
// connection for each transaction.

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/postgres"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// pgWriterQuiet is how long a portal must not have been heard from before
// another may take its place as a database's writer, and pgWriterBeat how
// often a portal that is the writer says so when it has nothing to write.
const (
	pgWriterQuiet = 60 * time.Second
	pgWriterBeat  = 10 * time.Second
)

var (
	// errPgStoreBusy answers a database another portal is writing to.
	errPgStoreBusy = errors.New("another patchbreech portal is using this database, or was within the last minute. One portal writes to one database: stop the other one first, or give this one a database of its own. If the other one has stopped without saying so, this one can start a minute after it was last heard from")
	// errPgStoreStale answers a change made after one could not be written:
	// what the portal holds may no longer be what the database holds, and
	// nothing is written until everything has been read back.
	errPgStoreStale = errors.New("nothing can be saved until the portal has read its state back from the database")
)

// migration is one numbered step of the database's schema.
type migration struct {
	version int
	name    string
	sql     string
}

var migrationName = regexp.MustCompile(`^(\d{3})-([a-z0-9-]+)\.sql$`)

// migrations are the steps this program knows, in order, from the files
// under migrations/. They are numbered from 001 with no gap.
func migrations() ([]migration, error) {
	files, err := fs.ReadDir(migrationFS, "migrations")
	if err != nil {
		return nil, err
	}
	var out []migration
	for _, f := range files {
		m := migrationName.FindStringSubmatch(f.Name())
		if m == nil {
			return nil, fmt.Errorf("the schema file %s is not named like 001-what-it-does.sql", f.Name())
		}
		b, err := fs.ReadFile(migrationFS, "migrations/"+f.Name())
		if err != nil {
			return nil, err
		}
		n, _ := strconv.Atoi(m[1])
		out = append(out, migration{n, m[2], string(b)})
	}
	sort.Slice(out, func(a, b int) bool { return out[a].version < out[b].version })
	for i, m := range out {
		if m.version != i+1 {
			return nil, fmt.Errorf("the schema files are not numbered from 001 without a gap: %03d-%s.sql is in place %d", m.version, m.name, i+1)
		}
	}
	return out, nil
}

// pgMigrate brings a database's schema to this program's. Each step runs in
// one transaction together with the row that records it, so a step that
// fails leaves nothing behind. A database that a newer program has been
// used with is refused: this program does not know what that one changed.
func pgMigrate(ctx context.Context, c *postgres.Conn, steps []migration) error {
	if err := c.ExecScript(ctx, "the record of schema steps", `CREATE TABLE IF NOT EXISTS schema_migrations (
	version bigint PRIMARY KEY,
	name    text NOT NULL,
	applied timestamptz NOT NULL DEFAULT now()
);`); err != nil {
		return fmt.Errorf("the database's schema could not be set up: %w", err)
	}
	rows, err := c.Query(ctx, "SELECT version, name FROM schema_migrations ORDER BY version")
	if err != nil {
		return fmt.Errorf("the database's schema could not be read: %w", err)
	}
	done := 0
	for rows.Next() {
		var version int
		var name string
		if err := rows.Scan(&version, &name); err != nil {
			return err
		}
		done++
		switch {
		case version != done:
			return fmt.Errorf("this database's record of schema steps has a gap at step %d: it was not made by patchbreech alone, and is not touched", done)
		case version > len(steps):
		case steps[version-1].name != name:
			return fmt.Errorf("this database's schema step %d is %q, where this program's is %q: it was made by another program, and is not touched", version, name, steps[version-1].name)
		}
	}
	if done > len(steps) {
		return fmt.Errorf("this database was last used by a newer patchbreech: it is at schema step %d and this program knows %d. Start that version, or a newer one. Nothing was changed", done, len(steps))
	}
	for _, m := range steps[done:] {
		name := fmt.Sprintf("schema step %03d-%s", m.version, m.name)
		record := fmt.Sprintf("\nINSERT INTO schema_migrations (version, name) VALUES (%d, '%s');\n", m.version, m.name)
		if err := c.ExecScript(ctx, name, m.sql+record); err != nil {
			return fmt.Errorf("the database's schema could not be brought up to date, and is as it was: %w", err)
		}
		logs.Logf("info", "Brought the database's schema up to date", "step", fmt.Sprintf("%03d-%s", m.version, m.name))
	}
	return nil
}

// pgBatch is what one change of the portal's touched, until it is written.
type pgBatch struct {
	core        *core
	devices     map[string]*Device
	software    map[string][]model.Package
	puts        map[string]map[string]any
	drops       map[string]map[string]bool
	accounts    map[string]*Account
	accountsSet bool
	sessions    map[string]*session
	sessionsSet bool
	pictures    map[string][]byte // nil takes a picture away
	// results are what scheduled reports made, each with how many of its
	// report to keep, and resultDrops the reports all of whose results go.
	results     []reportKept
	resultDrops map[string]bool
	// numbers are numbers of a day to write: how things stood, or how
	// much happened (numbers.go).
	numbers []numberOp
	events  []Event
	prune   time.Time
}

func (b *pgBatch) empty() bool {
	return b.core == nil && len(b.devices) == 0 && len(b.software) == 0 && len(b.puts) == 0 && len(b.drops) == 0 &&
		!b.accountsSet && !b.sessionsSet && len(b.pictures) == 0 && len(b.results) == 0 && len(b.resultDrops) == 0 && len(b.numbers) == 0 && len(b.events) == 0 && b.prune.IsZero()
}

// pgStore is the store in PostgreSQL.
type pgStore struct {
	cfg  *postgres.Config
	pool *postgres.Pool // for what is read outside a change: software and pictures

	// me names this store in the row that says who the database's writer
	// is. It is made anew every time the program starts.
	me string

	mu sync.Mutex
	// w is the one connection changes are written through.
	w *postgres.Conn
	// beat is when this store last said it is the writer.
	beat time.Time
	// sums says, for everything that is rewritten only when it changes,
	// what the database holds of it.
	sums map[string][32]byte
	// stale is set when a change could not be written, and cleared when
	// everything has been read back.
	stale bool
	b     pgBatch
	// patience is how long one change may take to write.
	patience time.Duration
	// seen is the moment the database's row of its writer bore after this
	// store last wrote, as the database said it: the row is written with
	// every change and every few seconds between them, so a database
	// whose row still bears this moment holds exactly what this store
	// last knew it to hold. read is whether load has read everything
	// once, and doubt whether a change may have been written that the
	// store was not told of.
	seen  string
	read  bool
	doubt bool
}

// openPgStore connects to the database at an address, brings the schema up
// to date and makes this store the database's writer. When another portal
// was heard from within the last minute it waits, for at most wait, to see
// whether that one has stopped: it has not if it is heard from again, and
// then the wait ends at once.
func openPgStore(ctx context.Context, address string, wait time.Duration) (*pgStore, error) {
	cfg, err := postgres.ParseAddress(address)
	if err != nil {
		return nil, err
	}
	steps, err := migrations()
	if err != nil {
		return nil, err
	}
	s := &pgStore{cfg: cfg, pool: postgres.NewPool(cfg, 4), me: newSecret(8), sums: map[string][32]byte{}, patience: 10 * time.Second}
	c, err := postgres.Connect(ctx, cfg)
	if err != nil {
		return nil, err
	}
	s.w = c
	if err := pgMigrate(ctx, c, steps); err != nil {
		s.close()
		return nil, err
	}
	until, heard := time.Now().Add(wait), ""
	for {
		err := s.claim(ctx)
		if err == nil {
			break
		}
		if !errors.Is(err, errPgStoreBusy) || !time.Now().Before(until) {
			s.close()
			return nil, err
		}
		var seen string
		if err := c.QueryRow(ctx, "SELECT seen::text FROM portal_writer").Scan(&seen); err != nil {
			s.close()
			return nil, err
		}
		switch {
		case heard == "":
			heard = seen
			logs.Logf("warn", "Another portal used this database less than a minute ago. Waiting to see whether it has stopped", "for_at_most", wait.String())
		case seen != heard:
			s.close()
			return nil, fmt.Errorf("%w. It is running now: it was heard from while this one waited", errPgStoreBusy)
		}
		select {
		case <-ctx.Done():
			s.close()
			return nil, ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
	s.stale = true
	return s, nil
}

// claim makes this store the database's writer, if no other portal is: if
// nobody was, if this store already is, or if the one that was has not been
// heard from for a minute. A portal that is in the middle of writing holds
// the row, so a claim waits for it and then finds it heard from. Callers
// hold s.mu, or are the only user of s.
func (s *pgStore) claim(ctx context.Context) error {
	res, err := s.w.Exec(ctx, `INSERT INTO portal_writer (one, id, seen) VALUES (true, $1, now())
ON CONFLICT (one) DO UPDATE SET id = EXCLUDED.id, seen = now()
WHERE portal_writer.id = '' OR portal_writer.id = EXCLUDED.id OR portal_writer.seen < now() - make_interval(secs => $2::int)`, s.me, int(pgWriterQuiet/time.Second))
	if err != nil {
		return err
	}
	if res.Rows != 1 {
		return errPgStoreBusy
	}
	s.beat = time.Now()
	return nil
}

// pgWriterSeen reads the moment the writer's row bears, when it is this
// store's, in a form that reads the same on every connection.
const pgWriterSeen = `SELECT to_char(seen AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS.US') FROM portal_writer WHERE id = $1`

// unchanged says whether the database, reached over a new connection,
// holds exactly what this store last knew it to hold: this store is still
// its writer, and the writer's row bears the moment of this store's last
// word. Then nothing was written that the store does not know of, by this
// portal or by another, and the database was not put back to an earlier
// state either, as one restored from a backup or taken over by a copy that
// lagged behind would be.
func (s *pgStore) unchanged(ctx context.Context, c *postgres.Conn) bool {
	if !s.read || s.doubt || s.seen == "" {
		return false
	}
	var seen string
	if err := c.QueryRow(ctx, pgWriterSeen, s.me).Scan(&seen); err != nil {
		return false
	}
	return seen == s.seen
}

// settled says whether the store, reopened, found the database unchanged,
// so that nothing has to be read back from it.
func (s *pgStore) settled() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w != nil && !s.stale
}

// held says, inside a transaction, that this store is still the database's
// writer, and fails when it no longer is: then the transaction must write
// nothing.
//
// It answers with the moment it wrote into the writer's row, which the
// caller keeps as the store's last word once the writing is known to have
// been kept: at once outside a transaction, after the commit inside one.
func (s *pgStore) held(ctx context.Context, q postgres.Querier) (string, error) {
	rows, err := q.Query(ctx, "UPDATE portal_writer SET seen = clock_timestamp() WHERE id = $1 RETURNING to_char(seen AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS.US')", s.me)
	if err != nil {
		return "", err
	}
	if !rows.Next() {
		return "", errPgStoreBusy
	}
	var seen string
	if err := rows.Scan(&seen); err != nil {
		return "", err
	}
	return seen, nil
}

// reopen makes a new writing connection after the old one was lost, and
// makes this store the writer again if it may be. What the portal holds
// must be read back with load before anything is written.
func (s *pgStore) reopen() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// The new connection is made before the store is held, so that a
	// server that does not answer holds up nothing but this.
	s.mu.Unlock()
	c, err := postgres.Connect(ctx, s.cfg)
	s.mu.Lock()
	if err != nil {
		return err
	}
	if s.w != nil {
		s.w.Close()
	}
	if s.unchanged(ctx, c) {
		// Nothing has to be read back: the store goes on where it was.
		s.w, s.stale, s.beat = c, false, time.Now()
		return nil
	}
	s.w, s.stale = c, true
	if err := s.claim(ctx); err != nil {
		c.Close()
		s.w = nil
		return err
	}
	return nil
}

// alive says whether this store can still write: its connection answers and
// it is still the database's writer. It is also what says so every few
// seconds while there is nothing to write.
func (s *pgStore) alive() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.w == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), postgres.CancelGrace)
	defer cancel()
	if time.Since(s.beat) < pgWriterBeat {
		return s.w.Ping(ctx, postgres.CancelGrace) == nil
	}
	// Until the answer is here nobody knows which moment the row bears.
	was := s.seen
	s.seen = ""
	seen, err := s.held(ctx, s.w)
	if err != nil {
		var refused *postgres.Error
		if errors.As(err, &refused) || errors.Is(err, errPgStoreBusy) {
			s.seen = was // the database said no: the row is as it was
		}
		return false
	}
	s.seen, s.beat = seen, time.Now()
	return true
}

// close gives up the place of the database's writer and closes the store.
func (s *pgStore) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.w != nil {
		ctx, cancel := context.WithTimeout(context.Background(), postgres.CancelGrace)
		s.w.Exec(ctx, "UPDATE portal_writer SET id = '' WHERE id = $1", s.me)
		cancel()
		s.w.Close()
		s.w = nil
	}
	s.pool.Close()
}

// holdsPortal says whether the database holds a portal's state already.
func (s *pgStore) holdsPortal(ctx context.Context) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.w == nil {
		return false, postgres.ErrConnClosed
	}
	var n int
	if err := s.w.QueryRow(ctx, "SELECT count(*) FROM portal").Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// load reads everything back. It is also what makes the store ready to
// write again after a change could not be written.
func (s *pgStore) load() (*stored, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.w == nil {
		return nil, postgres.ErrConnClosed
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	// Lists written before what installing an update takes was kept beside
	// it are given it now, before anything is counted by it.
	if n, err := writeTakes(ctx, s.w); err != nil {
		return nil, err
	} else if n > 0 {
		logs.Logf("info", "What installing takes was written beside the pending updates that had none", "updates", n)
	}
	// A portal holds no device's list of pending updates: each is let go
	// as soon as it has been counted and summed, a few devices at a time.
	k, sums, err := pgLoad(ctx, s.w, eventsHeld, unlist)
	if err != nil {
		return nil, err
	}
	// The moment the writer's row bears now is the store's last word.
	seen, err := s.held(ctx, s.w)
	if err != nil {
		return nil, err
	}
	s.sums, s.stale, s.b = sums, false, pgBatch{}
	s.seen, s.read, s.doubt = seen, true, false
	return k, nil
}

func (s *pgStore) saveCore(c core) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.b.core = &c
	return nil
}

func (s *pgStore) saveDevice(d *Device) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.b.devices == nil {
		s.b.devices = map[string]*Device{}
	}
	s.b.devices[d.ID] = d
	// A device written after it was removed in the same change is there.
	delete(s.b.drops["devices"], d.ID)
	return nil
}

func (s *pgStore) saveSoftware(id string, software []model.Package) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.b.software == nil {
		s.b.software = map[string][]model.Package{}
	}
	s.b.software[id] = software
	return nil
}

func (s *pgStore) put(kind, id string, v any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.b.puts == nil {
		s.b.puts = map[string]map[string]any{}
	}
	if s.b.puts[kind] == nil {
		s.b.puts[kind] = map[string]any{}
	}
	s.b.puts[kind][id] = v
	delete(s.b.drops[kind], id)
	return nil
}

func (s *pgStore) drop(kind, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.b.drops == nil {
		s.b.drops = map[string]map[string]bool{}
	}
	if s.b.drops[kind] == nil {
		s.b.drops[kind] = map[string]bool{}
	}
	s.b.drops[kind][id] = true
	delete(s.b.puts[kind], id)
	if kind == "devices" {
		// A device is not among the puts: it and its software have places
		// of their own in a batch.
		delete(s.b.devices, id)
		delete(s.b.software, id)
	}
	return nil
}

func (s *pgStore) saveAccounts(all map[string]*Account) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.b.accounts, s.b.accountsSet = all, true
	return nil
}

func (s *pgStore) saveSessions(all map[string]*session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.b.sessions, s.b.sessionsSet = all, true
	return nil
}

func (s *pgStore) saveAvatar(name string, png []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.b.pictures == nil {
		s.b.pictures = map[string][]byte{}
	}
	s.b.pictures[name] = png
	return nil
}

func (s *pgStore) note(e Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.b.events = append(s.b.events, e)
	return nil
}

func (s *pgStore) prune(before time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.b.prune = before
	return nil
}

// commit writes everything noted since the last commit in one transaction.
// When it fails nothing was written, with one exception that cannot be
// helped: if the connection was lost while the transaction was being
// committed, nobody can say whether it was. Either way the store writes
// nothing more until load has read back what the database holds.
func (s *pgStore) commit() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.b
	s.b = pgBatch{}
	if b.empty() {
		return nil
	}
	switch {
	case s.w == nil:
		return postgres.ErrConnClosed
	case s.stale:
		return errPgStoreStale
	}
	ctx, cancel := context.WithTimeout(context.Background(), s.patience)
	defer cancel()
	next, gone := map[string][32]byte{}, map[string]bool{}
	seen := ""
	err := s.w.Tx(ctx, func(tx *postgres.Tx) error {
		var err error
		if seen, err = s.held(ctx, tx); err != nil {
			return err
		}
		return pgWrite(ctx, tx, &b, s.sums, next, gone)
	})
	if err != nil {
		s.stale = true
		// A commit whose answer never came may have been kept.
		s.doubt = s.doubt || errors.As(err, new(*postgres.InDoubt))
		return err
	}
	s.seen, s.beat = seen, time.Now()
	for k := range gone {
		delete(s.sums, k)
	}
	for k, v := range next {
		s.sums[k] = v
	}
	return nil
}

// software reads the list of software a device last reported.
func (s *pgStore) software(id string) []model.Package {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rows, err := s.pool.Query(ctx, "SELECT kind, name, version, no_source, coalesce(source, '') FROM device_software WHERE device_id = $1 ORDER BY seq", pgText(id))
	if err != nil {
		logs.Logf("error", "A device's software could not be read from the database", "device", id, "why", err.Error())
		return nil
	}
	out := make([]model.Package, 0, rows.Count())
	for rows.Next() {
		var p model.Package
		if err := rows.Scan(&p.Kind, &p.Name, &p.Version, &p.NoSource, &p.Source); err != nil {
			logs.Logf("error", "A device's software could not be read from the database", "device", id, "why", err.Error())
			return nil
		}
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (s *pgStore) saveReportResult(r reportResult, keep int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.b.results = append(s.b.results, reportKept{r, keep})
	return nil
}

func (s *pgStore) dropReportResults(report string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.b.resultDrops == nil {
		s.b.resultDrops = map[string]bool{}
	}
	s.b.resultDrops[report] = true
	return nil
}

// reportResults says what is kept of what each of some reports made,
// newest first, without the spreadsheets.
func (s *pgStore) reportResults(reports []string) (map[string][]reportResult, error) {
	out := map[string][]reportResult{}
	if len(reports) == 0 {
		return out, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	asked, _ := json.Marshal(reports)
	rows, err := s.pool.Query(ctx, `SELECT report, made, account, lines, size FROM report_results
WHERE report IN (SELECT jsonb_array_elements_text($1::jsonb)) ORDER BY report COLLATE "C", made DESC`, json.RawMessage(asked))
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var r reportResult
		var made *time.Time
		if err := rows.Scan(&r.Report, &made, &r.Account, &r.Lines, &r.Size); err != nil {
			return nil, err
		}
		r.Made = moment(made)
		out[r.Report] = append(out[r.Report], r)
	}
	return out, nil
}

// reportResult reads one spreadsheet a report made, packed as it is kept.
func (s *pgStore) reportResult(report string, made time.Time) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var gz []byte
	if err := s.pool.QueryRow(ctx, "SELECT gz FROM report_results WHERE report = $1 AND made = $2", pgText(report), made.UTC().Truncate(time.Microsecond)).Scan(&gz); err != nil {
		return nil, err
	}
	return gz, nil
}

// avatar reads an account's picture.
func (s *pgStore) avatar(name string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var png []byte
	if err := s.pool.QueryRow(ctx, "SELECT png FROM pictures WHERE account = $1", pgText(name)).Scan(&png); err != nil {
		return nil, err
	}
	return png, nil
}

// pgIDs is a list of names as one value for a statement, to be taken apart
// there with jsonb_array_elements_text, which takes an empty list and no null.
func pgIDs(ids []string) json.RawMessage {
	if ids == nil {
		ids = []string{}
	}
	b, _ := json.Marshal(ids)
	return pgCleanJSON(b)
}

const pgInIDs = " IN (SELECT jsonb_array_elements_text($1::jsonb))"

func sumOf(b []byte) [32]byte { return sha256.Sum256(b) }

// pgWrite writes a batch. sums is what the database is known to hold; next
// receives the sums of what this writes, and gone the names of what it
// removes, for the caller to take over once the transaction is committed.
func pgWrite(ctx context.Context, q postgres.Querier, b *pgBatch, sums map[string][32]byte, next map[string][32]byte, gone map[string]bool) error {
	// changed says whether a section differs from what the database holds,
	// and notes its sum for afterward.
	changed := func(key string, sum [32]byte) bool {
		if old, ok := sums[key]; ok && old == sum {
			return false
		}
		next[key] = sum
		return true
	}
	del := func(table, column string, ids []string) error {
		if len(ids) == 0 {
			return nil
		}
		if _, err := q.Exec(ctx, "DELETE FROM "+table+" WHERE "+column+pgInIDs, pgIDs(ids)); err != nil {
			return fmt.Errorf("removing from the table %s: %w", table, err)
		}
		return nil
	}

	if b.core != nil {
		if err := pgPartOf("portal", []rowPortal{{true, b.core.Admin, b.core.Seeded}}).upsert(ctx, q, "one"); err != nil {
			return err
		}
		if sec := coreSection(*b.core); changed(sec.key, sec.sum()) {
			for _, table := range sec.clear {
				if _, err := q.Exec(ctx, "DELETE FROM "+table); err != nil {
					return fmt.Errorf("clearing the table %s: %w", table, err)
				}
			}
			for _, p := range sec.parts {
				if err := p.insert(ctx, q); err != nil {
					return err
				}
			}
		}
	}

	var tags []rowTag
	for _, id := range text.SortedKeys(b.puts["tags"]) {
		tags = append(tags, rowOfTag(b.puts["tags"][id].(*Tag)))
	}
	var scripts []rowScript
	for _, id := range text.SortedKeys(b.puts["scripts"]) {
		scripts = append(scripts, rowOfScript(b.puts["scripts"][id].(*model.Script)))
	}
	var jobs []rowJob
	for _, id := range text.SortedKeys(b.puts["jobs"]) {
		jobs = append(jobs, rowOfJob(b.puts["jobs"][id].(*Job)))
	}
	var roles []rowRole
	for _, id := range text.SortedKeys(b.puts["roles"]) {
		roles = append(roles, rowOfRole(b.puts["roles"][id].(*Role)))
	}
	if err := pgPartOf("roles", roles).upsert(ctx, q, "name"); err != nil {
		return err
	}
	if err := del("roles", "name", text.SortedKeys(b.drops["roles"])); err != nil {
		return err
	}
	if err := pgPartOf("tags", tags).upsert(ctx, q, "name"); err != nil {
		return err
	}
	if err := pgPartOf("scripts", scripts).upsert(ctx, q, "id"); err != nil {
		return err
	}
	if err := pgPartOf("jobs", jobs).upsert(ctx, q, "id"); err != nil {
		return err
	}
	if err := del("tags", "name", text.SortedKeys(b.drops["tags"])); err != nil {
		return err
	}
	if err := del("scripts", "id", text.SortedKeys(b.drops["scripts"])); err != nil {
		return err
	}
	if err := del("jobs", "id", text.SortedKeys(b.drops["jobs"])); err != nil {
		return err
	}

	// Accounts, then what hangs on them. known says whether an account is
	// in the database once this batch is written.
	known := func(name string) bool {
		if gone["a/"+name] {
			return false
		}
		_, before := sums["a/"+name]
		_, now := next["a/"+name]
		return before || now
	}
	if b.accountsSet {
		var rows []rowAccount
		var keys []pgSection
		for _, name := range text.SortedKeys(b.accounts) {
			row, sec := accountSection(b.accounts[name])
			if changed(sec.key, sec.sum()) {
				rows = append(rows, row)
				keys = append(keys, sec)
			}
		}
		var left []string
		for key := range sums {
			if name, ok := strings.CutPrefix(key, "a/"); ok && b.accounts[name] == nil {
				left = append(left, name)
				gone[key] = true
			}
		}
		sort.Strings(left)
		if err := del("accounts", "name", left); err != nil {
			return err
		}
		if err := pgPartOf("accounts", rows).upsert(ctx, q, "name"); err != nil {
			return err
		}
		for _, sec := range keys {
			sec.parts = sec.parts[1:] // the account's own row is written above
			if err := sec.write(ctx, q); err != nil {
				return err
			}
		}
	}
	if b.sessionsSet {
		var rows []rowSession
		for _, hash := range text.SortedKeys(b.sessions) {
			ses := b.sessions[hash]
			// A session of an account that is not there is of no use to
			// anybody, and the database would refuse it.
			if ses.User != "" && !known(ses.User) {
				continue
			}
			row := rowOfSession(hash, ses)
			raw, _ := json.Marshal(row)
			if changed("s/"+hash, sumOf(raw)) {
				rows = append(rows, row)
			}
		}
		var left []string
		for key := range sums {
			if hash, ok := strings.CutPrefix(key, "s/"); ok {
				if ses := b.sessions[hash]; ses == nil || (ses.User != "" && !known(ses.User)) {
					left = append(left, hash)
					gone[key] = true
				}
			}
		}
		sort.Strings(left)
		if err := del("sessions", "hash", left); err != nil {
			return err
		}
		if err := pgPartOf("sessions", rows).upsert(ctx, q, "hash"); err != nil {
			return err
		}
	}
	for _, name := range text.SortedKeys(b.pictures) {
		png := b.pictures[name]
		switch {
		case png == nil:
			if _, err := q.Exec(ctx, "DELETE FROM pictures WHERE account = $1", pgText(name)); err != nil {
				return fmt.Errorf("removing from the table pictures: %w", err)
			}
		case known(name):
			if _, err := q.Exec(ctx, "INSERT INTO pictures (account, png) VALUES ($1, $2) ON CONFLICT (account) DO UPDATE SET png = EXCLUDED.png", pgText(name), png); err != nil {
				return fmt.Errorf("writing to the table pictures: %w", err)
			}
		}
	}

	// What reports made: after the accounts they hang on. Each is written,
	// and of its report only the newest few are left.
	for _, report := range text.SortedKeys(b.resultDrops) {
		if _, err := q.Exec(ctx, "DELETE FROM report_results WHERE report = $1", pgText(report)); err != nil {
			return fmt.Errorf("removing from the table report_results: %w", err)
		}
	}
	for _, kept := range b.results {
		r := kept.result
		if !known(r.Account) || b.resultDrops[r.Report] {
			continue
		}
		if _, err := q.Exec(ctx, `INSERT INTO report_results (report, made, account, lines, size, gz) VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (report, made) DO UPDATE SET account = EXCLUDED.account, lines = EXCLUDED.lines, size = EXCLUDED.size, gz = EXCLUDED.gz`,
			pgText(r.Report), r.Made.UTC().Truncate(time.Microsecond), pgText(r.Account), r.Lines, r.Size, r.Gz); err != nil {
			return fmt.Errorf("writing to the table report_results: %w", err)
		}
		if kept.keep > 0 {
			if _, err := q.Exec(ctx, `DELETE FROM report_results WHERE report = $1 AND made NOT IN
(SELECT made FROM report_results WHERE report = $1 ORDER BY made DESC LIMIT `+strconv.Itoa(kept.keep)+`)`, pgText(r.Report)); err != nil {
				return fmt.Errorf("removing from the table report_results: %w", err)
			}
		}
	}

	// Devices: every row in one statement, so that a device and the device
	// that looks after it may arrive together in either order.
	ids := text.SortedKeys(b.devices)
	var devices []rowDevice
	for _, id := range ids {
		devices = append(devices, rowOfDevice(b.devices[id]))
	}
	if err := pgPartOf("devices", devices).upsert(ctx, q, "id"); err != nil {
		return err
	}
	for _, id := range ids {
		for _, sec := range deviceSections(b.devices[id]) {
			if changed(sec.key, sec.sum()) {
				if err := sec.write(ctx, q); err != nil {
					return err
				}
			}
		}
	}
	for _, id := range text.SortedKeys(b.software) {
		// The sum of a device's software is kept in the database beside it,
		// because the list itself is not read when the portal starts.
		sec := softwareSection(id, b.software[id])
		if sum := sec.sum(); changed(sec.key, sum) {
			if err := sec.write(ctx, q); err != nil {
				return err
			}
			if _, err := q.Exec(ctx, "UPDATE devices SET software_sum = $2 WHERE id = $1", pgText(id), hex.EncodeToString(sum[:])); err != nil {
				return fmt.Errorf("writing to the table devices: %w", err)
			}
		}
	}

	// Runs: their rows in one statement, then their steps and results,
	// which are replaced whole.
	ids = text.SortedKeys(b.puts["tasks"])
	var runs []rowRun
	var steps, results, items pgPart
	{
		var allSteps []rowRunStep
		var allResults []rowRunResult
		var allItems []rowRunResultItem
		for _, id := range ids {
			t := b.puts["tasks"][id].(*model.Task)
			runs = append(runs, rowOfRun(t))
			for i, st := range t.Steps {
				var choose json.RawMessage
				if st.Select != nil {
					choose = jsonOf(st.Select, "{}")
				}
				allSteps = append(allSteps, rowRunStep{t.ID, i, st.Kind, st.Name, st.Shell, st.Body, choose, st.IfRequired, st.RepairShell, st.Repair})
			}
			for i, r := range t.Results {
				allResults = append(allResults, rowRunResult{t.ID, i, r.Kind, r.Name, r.Status, r.Exit, r.Output})
				for k, it := range r.Items {
					allItems = append(allItems, rowRunResultItem{t.ID, i, k, text.Clip(it.Provider, 32), text.Clip(it.Name, 255), it.From, it.To, it.Status, it.Detail})
				}
			}
		}
		steps, results, items = pgPartOf("run_steps", allSteps), pgPartOf("run_results", allResults), pgPartOf("run_result_items", allItems)
	}
	if err := pgPartOf("runs", runs).upsert(ctx, q, "id"); err != nil {
		return err
	}
	if err := del("run_steps", "run_id", ids); err != nil {
		return err
	}
	if err := del("run_results", "run_id", ids); err != nil {
		return err
	}
	for _, p := range []pgPart{steps, results, items} {
		if err := p.insert(ctx, q); err != nil {
			return err
		}
	}
	if err := del("runs", "id", text.SortedKeys(b.drops["tasks"])); err != nil {
		return err
	}

	// Devices that were removed, after their runs: a run names its device,
	// and so the runs of a removed device go first, whether or not memory
	// held them. Everything else of a device goes with its row, by the
	// tables' own rules, and its software through the trigger that keeps
	// the counts. A device and the devices it looked after go in one
	// statement, in whatever order.
	if ids := text.SortedKeys(b.drops["devices"]); len(ids) > 0 {
		if err := del("runs", "device_id", ids); err != nil {
			return err
		}
		if err := del("devices", "id", ids); err != nil {
			return err
		}
		// What was known of them is forgotten, so that a device that comes
		// again under the same ID is written whole.
		for _, id := range ids {
			for key := range sums {
				if strings.HasPrefix(key, "d/"+id+"/") {
					gone[key] = true
				}
			}
		}
	}

	if err := writeNumbers(ctx, q, b.numbers); err != nil {
		return fmt.Errorf("writing to the table daily_numbers: %w", err)
	}

	if !b.prune.IsZero() {
		if _, err := q.Exec(ctx, "DELETE FROM events WHERE happened < $1 OR happened IS NULL", b.prune); err != nil {
			return fmt.Errorf("removing from the table events: %w", err)
		}
		if _, err := q.Exec(ctx, "DELETE FROM fixes WHERE closed < now() - $1 * interval '1 day'", fixKeptDays); err != nil {
			return fmt.Errorf("removing from the table fixes: %w", err)
		}
	}
	for at := 0; at < len(b.events); at += 5000 {
		end := min(at+5000, len(b.events))
		rows := make([]rowEvent, 0, end-at)
		for _, e := range b.events[at:end] {
			rows = append(rows, rowOfEvent(e))
		}
		// The record is read back in the order its lines were written, so
		// they are numbered in the order they are given here.
		part := pgPartOf("events", rows)
		if part.n < 0 {
			return fmt.Errorf("rows for the table events could not be made ready: %s", part.body)
		}
		if _, err := q.Exec(ctx, "INSERT INTO events (happened, who, what) SELECT (v->>'happened')::timestamptz, v->>'who', v->>'what' FROM jsonb_array_elements($1::jsonb) WITH ORDINALITY AS e(v, n) ORDER BY n", part.body); err != nil {
			return fmt.Errorf("writing to the table events: %w", err)
		}
	}
	return nil
}

// pgLoad reads everything the portal keeps but the lists of software and
// the pictures, with at most eventsMost of the newest lines of the activity
// record, and works out the sums of what it read.
//
// read, when one is given, is called with each device once it has been
// read whole and summed.
func pgLoad(ctx context.Context, q postgres.Querier, eventsMost int, read ...func(*Device)) (*stored, map[string][32]byte, error) {
	k := &stored{
		Devices: map[string]*Device{}, Scripts: map[string]*model.Script{}, Jobs: map[string]*Job{}, Tasks: map[string]*model.Task{},
		Tags: map[string]*Tag{}, Roles: map[string]*Role{}, Accounts: map[string]*Account{}, Sessions: map[string]*session{},
	}
	sums := map[string][32]byte{}

	portal, err := pgRead[rowPortal](ctx, q, "portal")
	if err != nil {
		return nil, nil, err
	}
	if len(portal) == 0 {
		k.Fresh = true
	} else {
		settings, err := pgRead[rowSetting](ctx, q, "settings ORDER BY name")
		if err != nil {
			return nil, nil, err
		}
		seeded, err := pgRead[rowSeededTag](ctx, q, "seeded_tags ORDER BY seq")
		if err != nil {
			return nil, nil, err
		}
		tokens, err := pgRead[rowEnrollToken](ctx, q, "enroll_tokens ORDER BY seq")
		if err != nil {
			return nil, nil, err
		}
		rules, err := pgRead[rowSoftwareRule](ctx, q, "software_rules ORDER BY seq")
		if err != nil {
			return nil, nil, err
		}
		providers, err := pgRead[rowProvider](ctx, q, "sso_providers ORDER BY seq")
		if err != nil {
			return nil, nil, err
		}
		holds, err := pgRead[rowHold](ctx, q, "holds ORDER BY seq")
		if err != nil {
			return nil, nil, err
		}
		checks, err := pgRead[rowPackageCheck](ctx, q, "package_checks ORDER BY seq")
		if err != nil {
			return nil, nil, err
		}
		programs, err := pgRead[rowProgram](ctx, q, "vendor_programs ORDER BY seq")
		if err != nil {
			return nil, nil, err
		}
		webhooks, err := pgRead[rowWebhook](ctx, q, "webhooks ORDER BY seq")
		if err != nil {
			return nil, nil, err
		}
		provisioners, err := pgRead[rowProvisioner](ctx, q, "sso_provisioning ORDER BY seq")
		if err != nil {
			return nil, nil, err
		}
		goals, err := pgRead[rowGoal](ctx, q, "goals ORDER BY seq")
		if err != nil {
			return nil, nil, err
		}
		k.Core = coreOf(portal[0], settings, seeded, tokens, rules, providers, holds, checks, programs, webhooks, provisioners, goals)
		sec := coreSection(k.Core)
		sums[sec.key] = sec.sum()
	}

	tags, err := pgRead[rowTag](ctx, q, "tags")
	if err != nil {
		return nil, nil, err
	}
	for _, r := range tags {
		k.Tags[r.Name] = tagOf(r)
	}
	roles, err := pgRead[rowRole](ctx, q, "roles")
	if err != nil {
		return nil, nil, err
	}
	for _, r := range roles {
		k.Roles[r.Name] = roleFromRow(r)
	}
	scripts, err := pgRead[rowScript](ctx, q, "scripts")
	if err != nil {
		return nil, nil, err
	}
	for _, r := range scripts {
		k.Scripts[r.ID] = scriptOf(r)
	}
	jobs, err := pgRead[rowJob](ctx, q, "jobs")
	if err != nil {
		return nil, nil, err
	}
	for _, r := range jobs {
		j, err := jobOf(r)
		if err != nil {
			return nil, nil, err
		}
		k.Jobs[j.ID] = j
	}

	accounts, err := pgRead[rowAccount](ctx, q, "accounts")
	if err != nil {
		return nil, nil, err
	}
	keys, err := pgRead[rowAPIKey](ctx, q, "api_keys ORDER BY account, seq")
	if err != nil {
		return nil, nil, err
	}
	keysOf := map[string][]rowAPIKey{}
	for _, key := range keys {
		keysOf[key.Account] = append(keysOf[key.Account], key)
	}
	links, err := pgRead[rowAccountSSO](ctx, q, "account_sso ORDER BY account, seq")
	if err != nil {
		return nil, nil, err
	}
	linksOf := map[string][]rowAccountSSO{}
	for _, l := range links {
		linksOf[l.Account] = append(linksOf[l.Account], l)
	}
	given, err := pgRead[rowAccountGiven](ctx, q, "account_given ORDER BY account")
	if err != nil {
		return nil, nil, err
	}
	givenOf := map[string][]rowAccountGiven{}
	for _, g := range given {
		givenOf[g.Account] = append(givenOf[g.Account], g)
	}
	views, err := pgRead[rowSavedView](ctx, q, "saved_views ORDER BY account, seq")
	if err != nil {
		return nil, nil, err
	}
	viewsOf := map[string][]rowSavedView{}
	for _, v := range views {
		viewsOf[v.Account] = append(viewsOf[v.Account], v)
	}
	reports, err := pgRead[rowReport](ctx, q, "reports ORDER BY account, seq")
	if err != nil {
		return nil, nil, err
	}
	reportsOf := map[string][]rowReport{}
	for _, v := range reports {
		reportsOf[v.Account] = append(reportsOf[v.Account], v)
	}
	for _, r := range accounts {
		a := accountOf(r, keysOf[r.Name], viewsOf[r.Name], reportsOf[r.Name], linksOf[r.Name], givenOf[r.Name])
		k.Accounts[a.Name] = a
		_, sec := accountSection(a)
		sums[sec.key] = sec.sum()
	}
	sessions, err := pgRead[rowSession](ctx, q, "sessions")
	if err != nil {
		return nil, nil, err
	}
	for _, r := range sessions {
		ses := sessionOf(r)
		k.Sessions[r.Hash] = ses
		raw, _ := json.Marshal(rowOfSession(r.Hash, ses))
		sums["s/"+r.Hash] = sumOf(raw)
	}

	// Devices, with the rows of their reports read for fifty devices at a
	// time, so that reading back a large portal does not need all of it in
	// memory twice over.
	devices, err := pgRead[rowDevice](ctx, q, "devices ORDER BY id")
	if err != nil {
		return nil, nil, err
	}
	softwareSums, err := q.Query(ctx, "SELECT id, software_sum FROM devices WHERE software_sum <> ''")
	if err != nil {
		return nil, nil, fmt.Errorf("reading the table devices: %w", err)
	}
	for softwareSums.Next() {
		var id, sum string
		if err := softwareSums.Scan(&id, &sum); err != nil {
			return nil, nil, err
		}
		var known [32]byte
		if b, err := hex.DecodeString(sum); err == nil && len(b) == len(known) {
			copy(known[:], b)
			sums["d/"+id+"/software"] = known
		}
	}
	for at := 0; at < len(devices); at += 50 {
		some := devices[at:min(at+50, len(devices))]
		ids := make([]string, len(some))
		for i, r := range some {
			ids[i] = r.ID
		}
		in := pgIDs(ids)
		updates, err := pgRead[rowUpdate](ctx, q, "device_updates WHERE device_id"+pgInIDs+" ORDER BY device_id, seq", in)
		if err != nil {
			return nil, nil, err
		}
		assets, err := pgRead[rowAsset](ctx, q, "device_assets WHERE device_id"+pgInIDs, in)
		if err != nil {
			return nil, nil, err
		}
		disks, err := pgRead[rowDisk](ctx, q, "device_disks WHERE device_id"+pgInIDs+" ORDER BY device_id, seq", in)
		if err != nil {
			return nil, nil, err
		}
		nets, err := pgRead[rowNet](ctx, q, "device_nets WHERE device_id"+pgInIDs+" ORDER BY device_id, seq", in)
		if err != nil {
			return nil, nil, err
		}
		guests, err := pgRead[rowGuest](ctx, q, "device_guests WHERE device_id"+pgInIDs+" ORDER BY device_id, seq", in)
		if err != nil {
			return nil, nil, err
		}
		containers, err := pgRead[rowContainer](ctx, q, "device_containers WHERE device_id"+pgInIDs+" ORDER BY device_id, seq", in)
		if err != nil {
			return nil, nil, err
		}
		packages, err := pgRead[rowContainerPackage](ctx, q, "device_container_packages WHERE device_id"+pgInIDs+" ORDER BY device_id, container, seq", in)
		if err != nil {
			return nil, nil, err
		}
		updatesOf, disksOf, netsOf := groupBy(updates, func(r rowUpdate) string { return r.DeviceID }), groupBy(disks, func(r rowDisk) string { return r.DeviceID }), groupBy(nets, func(r rowNet) string { return r.DeviceID })
		late, err := pgRead[rowContainerUpdate](ctx, q, "device_container_updates WHERE device_id"+pgInIDs+" ORDER BY device_id, container, seq", in)
		if err != nil {
			return nil, nil, err
		}
		lateOf := groupBy(late, func(r rowContainerUpdate) string { return r.DeviceID })
		containersOf := groupBy(containers, func(r rowContainer) string { return r.DeviceID })
		states, err := pgRead[rowCheckState](ctx, q, "device_package_checks WHERE device_id"+pgInIDs+" ORDER BY device_id, check_id", in)
		if err != nil {
			return nil, nil, err
		}
		statesOf := groupBy(states, func(r rowCheckState) string { return r.DeviceID })
		guestsOf := groupBy(guests, func(r rowGuest) string { return r.DeviceID })
		packagesOf := groupBy(packages, func(r rowContainerPackage) string { return r.DeviceID })
		assetOf := map[string]*rowAsset{}
		for i := range assets {
			assetOf[assets[i].DeviceID] = &assets[i]
		}
		for _, r := range some {
			d, err := deviceOf(r, updatesOf[r.ID], assetOf[r.ID], disksOf[r.ID], netsOf[r.ID], guestsOf[r.ID], containersOf[r.ID], packagesOf[r.ID], lateOf[r.ID], statesOf[r.ID])
			if err != nil {
				return nil, nil, err
			}
			k.Devices[d.ID] = d
			for _, sec := range deviceSections(d) {
				sums[sec.key] = sec.sum()
			}
			for _, fn := range read {
				fn(d)
			}
		}
	}

	runs, err := pgRead[rowRun](ctx, q, "runs ORDER BY id")
	if err != nil {
		return nil, nil, err
	}
	for at := 0; at < len(runs); at += 200 {
		some := runs[at:min(at+200, len(runs))]
		ids := make([]string, len(some))
		for i, r := range some {
			ids[i] = r.ID
		}
		in := pgIDs(ids)
		steps, err := pgRead[rowRunStep](ctx, q, "run_steps WHERE run_id"+pgInIDs+" ORDER BY run_id, seq", in)
		if err != nil {
			return nil, nil, err
		}
		results, err := pgRead[rowRunResult](ctx, q, "run_results WHERE run_id"+pgInIDs+" ORDER BY run_id, seq", in)
		if err != nil {
			return nil, nil, err
		}
		items, err := pgRead[rowRunResultItem](ctx, q, "run_result_items WHERE run_id"+pgInIDs+" ORDER BY run_id, result, seq", in)
		if err != nil {
			return nil, nil, err
		}
		stepsOf, resultsOf, itemsOf := groupBy(steps, func(r rowRunStep) string { return r.RunID }), groupBy(results, func(r rowRunResult) string { return r.RunID }), groupBy(items, func(r rowRunResultItem) string { return r.RunID })
		for _, r := range some {
			t := runOf(r)
			for _, st := range stepsOf[r.ID] {
				step := model.Step{Kind: st.Kind, Name: st.Name, Shell: st.Shell, Body: st.Body, IfRequired: st.IfRequired, RepairShell: st.RepairShell, Repair: st.Repair}
				if len(st.Choose) > 0 && string(st.Choose) != "null" {
					step.Select = &model.Selection{}
					if err := json.Unmarshal(st.Choose, step.Select); err != nil {
						return nil, nil, fmt.Errorf("the run %s: %w", r.ID, err)
					}
				}
				t.Steps = append(t.Steps, step)
			}
			for _, res := range resultsOf[r.ID] {
				t.Results = append(t.Results, model.StepResult{Kind: res.Kind, Name: res.Name, Status: res.Status, Exit: res.ExitStatus, Output: res.Output})
			}
			for _, it := range itemsOf[r.ID] {
				if it.Result < 0 || it.Result >= len(t.Results) {
					return nil, nil, fmt.Errorf("the run %s has an item for a result it has no row for", r.ID)
				}
				res := &t.Results[it.Result]
				res.Items = append(res.Items, model.ItemResult{Provider: it.Provider, Name: it.Name, From: it.FromVersion, To: it.ToVersion, Status: it.Status, Detail: it.Detail})
			}
			k.Tasks[t.ID] = t
		}
	}

	if eventsMost > 0 {
		events, err := pgRead[rowEvent](ctx, q, "(SELECT * FROM events ORDER BY id DESC LIMIT "+strconv.Itoa(eventsMost)+") newest ORDER BY id")
		if err != nil {
			return nil, nil, err
		}
		for _, r := range events {
			k.Events = append(k.Events, eventOf(r))
		}
	}
	return k, sums, nil
}

// groupBy sorts rows into the lists of their owners, keeping their order.
func groupBy[T any](rows []T, owner func(T) string) map[string][]T {
	out := map[string][]T{}
	for _, r := range rows {
		out[owner(r)] = append(out[owner(r)], r)
	}
	return out
}

var _ store = (*pgStore)(nil)
