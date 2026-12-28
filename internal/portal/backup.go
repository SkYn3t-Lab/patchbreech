// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

// A portal's whole state as one file, and back, so that a portal can be
// moved to another database server, or kept somewhere safe, with nothing
// but this program:
//
//	patchbreech portal backup <file>
//	patchbreech portal restore <file>
//
// Both take the database's address the way the portal does. A backup may be
// made while the portal runs: it is read in one transaction, so it holds
// the portal as it was at one moment. A restore fills a database that holds
// no portal yet, in one transaction, and refuses any other.
//
// The file is plain text, one JSON value to a line (docs/BACKUP.md). It
// holds everything the database does, so it holds what must not be read by
// anybody: the hashes of passwords and of the administrator token, the keys
// of second factors, and every saved script. It is written readable by its
// owner alone.

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/postgres"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
	"github.com/SkYn3t-Lab/patchbreech/internal/version"
)

// backupFormat is the number of the file's format. A program reads the
// formats it knows and refuses a higher one.
const backupFormat = 1

type backupHead struct {
	Format  int       `json:"patchbreech_backup"`
	Program string    `json:"program"`
	Schema  int       `json:"schema"`
	Made    time.Time `json:"made"`
}

type backupPicture struct {
	Account string `json:"account"`
	PNG     string `json:"png"` // base64
}

type backupSession struct {
	ID string `json:"id"` // the hash of the browser's cookie
	session
}

type backupSoftware struct {
	Device   string          `json:"device"`
	Packages []model.Package `json:"packages"`
}

// backupFixes is how long one device waited for each of its security fixes
// (fixes.go).
type backupFixes struct {
	Device string    `json:"device"`
	Fixes  []keptFix `json:"fixes"`
}

type backupEnd struct {
	Lines int `json:"lines"`
}

// portalTool runs one of the things done to a portal's database from
// outside the portal, and returns the program's exit status.
func portalTool(tool string, args []string, address string, addressErr error) int {
	fail := func(err error) int {
		fmt.Fprintln(os.Stderr, "patchbreech: "+err.Error())
		return 1
	}
	if tool == "test-database" {
		out, err := testDatabase(args)
		if err != nil {
			return fail(err)
		}
		if out != "" {
			fmt.Println(out)
		}
		return 0
	}
	if len(args) != 1 {
		return fail(fmt.Errorf("say which file: patchbreech portal %s <file>. Flags, such as --database-file, come before the file", tool))
	}
	if addressErr != nil {
		return fail(addressErr)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Hour)
	defer cancel()
	var said string
	var err error
	switch tool {
	case "backup":
		said, err = backupTo(ctx, address, args[0])
	case "new-admin-token":
		said, err = newAdminToken(ctx, address, args[0])
	default:
		said, err = restoreFrom(ctx, address, args[0])
	}
	if err != nil {
		return fail(err)
	}
	fmt.Println(said)
	return 0
}

// replaceAdminToken gives the portal a new administrator token and returns
// it. The old one stops working, and every session that was opened with it
// ends; accounts and their sessions are left alone. ok is false when the
// change could not be saved, and then nothing was changed.
func (p *Portal) replaceAdminToken(who string) (token string, ended int, ok bool) {
	token = newSecret(32)
	ok = p.saved(func() {
		p.mu.Lock()
		defer p.done()
		p.Admin = hostos.HashOf(token)
		for hash, s := range p.sessions {
			if s.User == "" {
				delete(p.sessions, hash)
				ended++
			}
		}
		p.saveSessions()
		p.note(who, "Replaced the administrator token from the command line, which ended "+text.Plural(ended, "session")+" opened with the old one")
		p.save()
	})
	return token, ended, ok
}

// newAdminToken replaces the administrator token of the portal a database
// holds and writes the new one to a file that must not exist yet. It is
// for a portal whose token is lost: whoever can reach the database with
// its password already holds everything in it, so this gives nobody
// anything they could not take. The portal must not be running, because a
// running portal would not hear of the change and would write its old
// token's hash back.
func newAdminToken(ctx context.Context, address, file string) (string, error) {
	if _, err := os.Lstat(file); err == nil {
		return "", fmt.Errorf("%s exists already: name a file that is not there yet, and nothing will be written over", file)
	}
	st, err := openPgStore(ctx, address, 0)
	if errors.Is(err, errPgStoreBusy) {
		return "", errors.New("a portal is running on this database. Stop it first: a running portal would not hear of the new token and would put the old one back")
	}
	if err != nil {
		return "", err
	}
	defer st.close()
	holds, err := st.holdsPortal(ctx)
	if err != nil {
		return "", err
	}
	if !holds {
		return "", errors.New("this database holds no portal yet. Start the portal on it: a new portal makes its first administrator token itself")
	}
	dir, err := os.MkdirTemp("", "patchbreech-token-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	p, err := openPortal(dir, st)
	if err != nil {
		return "", err
	}
	// The file first, so that a token is never in force without having
	// been written down.
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	token, ended, ok := p.replaceAdminToken("administrator")
	if !ok {
		f.Close()
		os.Remove(file)
		return "", errors.New("the new token could not be saved in the database, so the old one still stands and no file was left")
	}
	if _, err = f.WriteString(token + "\n"); err == nil {
		err = f.Close()
	}
	if err != nil {
		return "", fmt.Errorf("the token was replaced but could not be written to %s (%w): run this again, to another file", file, err)
	}
	return fmt.Sprintf("The administrator token was replaced. The new one is in %s, which only you can read: keep it somewhere safe and delete the file. The old token no longer works, and %s opened with it ended. Start the portal again.", file, text.Plural(ended, "session")), nil
}

// summary says how much of what a backup or a restore carried, from the
// number of rows of each table it came to.
func summary(n map[string]int) string {
	return fmt.Sprintf("%s, %s, %s, %s, %s, %s and %s of the activity record",
		text.Plural(n["devices"], "device"), text.Plural(n["device_software"], "installed package"), text.Plural(n["jobs"], "job"), text.Plural(n["runs"], "run"),
		text.Plural(n["scripts"], "script"), text.Plural(n["accounts"], "account"), text.Plural(n["events"], "line"))
}

// tidy takes out of everything what could only have been left behind by an
// account that is gone: its sessions, which nobody can use, and its picture.
//
// A saved view or a report of a page this portal does not have is left out
// too: it could be neither opened nor made.
//
// It also leaves each device's list with every update once, as a report is
// taken in (updates.OnceEach). A backup, or a data directory of an earlier
// version, may have been made by a portal that kept a report as it came,
// and this is the one step both pass through on their way into a database.
func (e *wholePortal) tidy() {
	for _, d := range e.Devices {
		if d != nil && d.Report != nil {
			d.Report.Updates = updates.OnceEach(d.Name, d.Report.Updates)
		}
	}
	for hash, s := range e.Sessions {
		if s == nil || (s.User != "" && e.Accounts[s.User] == nil) {
			delete(e.Sessions, hash)
		}
	}
	for name := range e.Pictures {
		if e.Accounts[name] == nil {
			delete(e.Pictures, name)
		}
	}
	for _, a := range e.Accounts {
		a.Views = slices.DeleteFunc(a.Views, func(v View) bool { return viewPages[v.Page] == "" })
		a.Reports = slices.DeleteFunc(a.Reports, func(r Scheduled) bool { return reportSheets[r.Page].sheet == "" })
	}
	// What a report made stays only while its report does.
	there := map[string]bool{}
	for _, a := range e.Accounts {
		for _, r := range a.Reports {
			there[a.Name+"\x00"+r.ID] = true
		}
	}
	kept := e.Results[:0:0]
	for _, r := range e.Results {
		if there[r.Account+"\x00"+r.Report] {
			kept = append(kept, r)
		}
	}
	e.Results = kept
}

// backupTo writes the portal in a database to a file.
func backupTo(ctx context.Context, address, file string) (string, error) {
	cfg, err := postgres.ParseAddress(address)
	if err != nil {
		return "", err
	}
	steps, err := migrations()
	if err != nil {
		return "", err
	}
	if _, err := os.Lstat(file); err == nil {
		return "", fmt.Errorf("%s is already there. Name a file that is not, or remove that one first: a backup never writes over a file", file)
	}
	partial := file + ".partial"
	out, err := os.OpenFile(partial, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return "", fmt.Errorf("the backup cannot be written: %w", err)
	}
	defer os.Remove(partial)
	defer out.Close()
	w := bufio.NewWriterSize(out, 1<<20)
	enc := json.NewEncoder(w)
	lines := 0
	put := func(kind string, v any) error {
		lines++
		return enc.Encode(map[string]any{kind: v})
	}

	pool := postgres.NewPool(cfg, 1)
	defer pool.Close()
	var n map[string]int
	err = pool.Tx(ctx, func(tx *postgres.Tx) error {
		// Everything is read as it was at one moment, however long the
		// reading takes and whatever the portal does meanwhile.
		if _, err := tx.Exec(ctx, "SET TRANSACTION ISOLATION LEVEL REPEATABLE READ, READ ONLY"); err != nil {
			return err
		}
		var schema int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM pg_tables WHERE schemaname = current_schema() AND tablename = 'schema_migrations'").Scan(&schema); err != nil {
			return err
		}
		if schema == 0 {
			return errors.New("this database holds no portal: there is nothing to back up")
		}
		if err := tx.QueryRow(ctx, "SELECT coalesce(max(version), 0) FROM schema_migrations").Scan(&schema); err != nil {
			return err
		}
		switch {
		case schema > len(steps):
			return fmt.Errorf("this database was last used by a newer patchbreech (schema step %d, and this program knows %d): back it up with that version", schema, len(steps))
		case schema < len(steps):
			return fmt.Errorf("this database was last used by an older patchbreech (schema step %d, and this program is at %d): back it up with that version, or start this version's portal on it once first", schema, len(steps))
		}
		k, _, err := pgLoad(ctx, tx, 0)
		if err != nil {
			return err
		}
		if k.Fresh {
			return errors.New("this database holds no portal: there is nothing to back up")
		}
		n = (&wholePortal{stored: *k}).counts()
		if err := enc.Encode(backupHead{backupFormat, version.Version, schema, time.Now().UTC().Truncate(time.Second)}); err != nil {
			return err
		}
		if err := put("portal", k.Core); err != nil {
			return err
		}
		for _, name := range text.SortedKeys(k.Tags) {
			if err := put("tag", k.Tags[name]); err != nil {
				return err
			}
		}
		for _, name := range text.SortedKeys(k.Roles) {
			if err := put("role", k.Roles[name]); err != nil {
				return err
			}
		}
		for _, id := range text.SortedKeys(k.Scripts) {
			if err := put("script", k.Scripts[id]); err != nil {
				return err
			}
		}
		for _, id := range text.SortedKeys(k.Jobs) {
			if err := put("job", k.Jobs[id]); err != nil {
				return err
			}
		}
		for _, name := range text.SortedKeys(k.Accounts) {
			if err := put("account", k.Accounts[name]); err != nil {
				return err
			}
		}
		pictures, err := tx.Query(ctx, "SELECT account, png FROM pictures ORDER BY account")
		if err != nil {
			return err
		}
		for pictures.Next() {
			var name string
			var png []byte
			if err := pictures.Scan(&name, &png); err != nil {
				return err
			}
			n["pictures"]++
			if err := put("picture", backupPicture{name, base64.StdEncoding.EncodeToString(png)}); err != nil {
				return err
			}
		}
		made, err := tx.Query(ctx, `SELECT report, made, account, lines, size, gz FROM report_results ORDER BY report COLLATE "C", made`)
		if err != nil {
			return err
		}
		for made.Next() {
			var r reportResult
			var at *time.Time
			if err := made.Scan(&r.Report, &at, &r.Account, &r.Lines, &r.Size, &r.Gz); err != nil {
				return err
			}
			r.Made = moment(at).UTC()
			n["report_results"]++
			if err := put("report_result", r); err != nil {
				return err
			}
		}
		days, err := tx.Query(ctx, `SELECT to_char(day, 'YYYY-MM-DD'), scope, name, value FROM daily_numbers ORDER BY day, scope COLLATE "C", name COLLATE "C"`)
		if err != nil {
			return err
		}
		for days.Next() {
			var v dayNumber
			if err := days.Scan(&v.Day, &v.Scope, &v.Name, &v.Value); err != nil {
				return err
			}
			n["daily_numbers"]++
			if err := put("number", v); err != nil {
				return err
			}
		}
		for _, hash := range text.SortedKeys(k.Sessions) {
			if err := put("session", backupSession{hash, *k.Sessions[hash]}); err != nil {
				return err
			}
		}
		// A device that looks after others comes before them.
		ids := text.SortedKeys(k.Devices)
		for _, own := range []bool{true, false} {
			for _, id := range ids {
				d := k.Devices[id]
				if (d.Parent == "") != own {
					continue
				}
				if err := put("device", d); err != nil {
					return err
				}
				rows, err := tx.Query(ctx, "SELECT kind, name, version, no_source, coalesce(source, '') FROM device_software WHERE device_id = $1 ORDER BY seq", id)
				if err != nil {
					return err
				}
				if rows.Count() == 0 {
					continue
				}
				software := backupSoftware{Device: id, Packages: make([]model.Package, 0, rows.Count())}
				for rows.Next() {
					var p model.Package
					if err := rows.Scan(&p.Kind, &p.Name, &p.Version, &p.NoSource, &p.Source); err != nil {
						return err
					}
					software.Packages = append(software.Packages, p)
				}
				n["device_software"] += len(software.Packages)
				if err := put("software", software); err != nil {
					return err
				}
			}
		}
		for _, id := range ids {
			fixes, err := fixesKept(ctx, tx, id)
			if err != nil {
				return err
			}
			if len(fixes) == 0 {
				continue
			}
			n["fixes"] += len(fixes)
			if err := put("fixes", backupFixes{id, fixes}); err != nil {
				return err
			}
		}
		for _, id := range text.SortedKeys(k.Tasks) {
			if err := put("run", k.Tasks[id]); err != nil {
				return err
			}
		}
		// The activity record, a few thousand lines at a time.
		last := int64(0)
		for {
			rows, err := tx.Query(ctx, "SELECT id, happened, who, what FROM events WHERE id > $1 ORDER BY id LIMIT 5000", last)
			if err != nil {
				return err
			}
			if rows.Count() == 0 {
				break
			}
			for rows.Next() {
				var at *time.Time
				var ev Event
				if err := rows.Scan(&last, &at, &ev.Who, &ev.What); err != nil {
					return err
				}
				ev.At = moment(at)
				n["events"]++
				if err := put("event", ev); err != nil {
					return err
				}
			}
		}
		return enc.Encode(map[string]any{"end": backupEnd{lines}})
	})
	if err != nil {
		return "", fmt.Errorf("the backup was not made: %w", err)
	}
	if err := w.Flush(); err != nil {
		return "", fmt.Errorf("the backup was not made: %w", err)
	}
	if err := out.Sync(); err != nil {
		return "", fmt.Errorf("the backup was not made: %w", err)
	}
	if err := out.Close(); err != nil {
		return "", fmt.Errorf("the backup was not made: %w", err)
	}
	if err := os.Rename(partial, file); err != nil {
		return "", fmt.Errorf("the backup was not made: %w", err)
	}
	return "Backed up to " + file + ": " + summary(n) + ". The file holds password hashes and saved scripts: keep it where only you can read it.", nil
}

// readBackup reads a backup file whole, and refuses one that is cut short,
// from a newer program, or not a backup at all.
func readBackup(file string) (*wholePortal, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<20)
	e := &wholePortal{Software: map[string][]model.Package{}, Pictures: map[string][]byte{}, Fixes: map[string][]keptFix{}}
	e.Devices, e.Scripts, e.Jobs, e.Tasks = map[string]*Device{}, map[string]*model.Script{}, map[string]*Job{}, map[string]*model.Task{}
	e.Tags, e.Accounts, e.Sessions = map[string]*Tag{}, map[string]*Account{}, map[string]*session{}
	e.Roles = map[string]*Role{}
	n, lines, ended, portals := 0, 0, false, 0
	for {
		line, err := r.ReadBytes('\n')
		if len(strings.TrimSpace(string(line))) > 0 {
			n++
			if ended {
				return nil, fmt.Errorf("%s goes on after its end, at line %d: it is not a backup this program made", file, n)
			}
			if n == 1 {
				var head backupHead
				if json.Unmarshal(line, &head) != nil || head.Format == 0 {
					return nil, fmt.Errorf("%s is not a backup made by patchbreech", file)
				}
				if head.Format > backupFormat {
					return nil, fmt.Errorf("%s was made by a newer patchbreech (%s), in a format this one does not read: restore it with that version", file, head.Program)
				}
			} else {
				var one map[string]json.RawMessage
				if json.Unmarshal(line, &one) != nil || len(one) != 1 {
					return nil, fmt.Errorf("line %d of %s cannot be read: the file is damaged", n, file)
				}
				for kind, raw := range one {
					var bad error
					switch kind {
					case "portal":
						portals++
						bad = json.Unmarshal(coreAsNow(raw), &e.Core)
					case "tag":
						v := &Tag{}
						bad = json.Unmarshal(raw, v)
						e.Tags[v.Name] = v
					case "role":
						v := &Role{}
						bad = json.Unmarshal(raw, v)
						e.Roles[v.Name] = v
					case "script":
						v := &model.Script{}
						bad = json.Unmarshal(raw, v)
						e.Scripts[v.ID] = v
					case "job":
						v := &Job{}
						bad = json.Unmarshal(raw, v)
						e.Jobs[v.ID] = v
					case "account":
						v := &Account{}
						bad = json.Unmarshal(raw, v)
						e.Accounts[v.Name] = v
					case "picture":
						var v backupPicture
						if bad = json.Unmarshal(raw, &v); bad == nil {
							e.Pictures[v.Account], bad = base64.StdEncoding.DecodeString(v.PNG)
						}
					case "report_result":
						var v reportResult
						bad = json.Unmarshal(raw, &v)
						e.Results = append(e.Results, v)
					case "number":
						var v dayNumber
						bad = json.Unmarshal(raw, &v)
						e.Numbers = append(e.Numbers, v)
					case "session":
						var v backupSession
						bad = json.Unmarshal(raw, &v)
						ses := v.session
						e.Sessions[v.ID] = &ses
					case "device":
						v := &Device{}
						bad = json.Unmarshal(raw, v)
						e.Devices[v.ID] = v
					case "software":
						var v backupSoftware
						bad = json.Unmarshal(raw, &v)
						e.Software[v.Device] = v.Packages
					case "fixes":
						var v backupFixes
						bad = json.Unmarshal(raw, &v)
						e.Fixes[v.Device] = v.Fixes
					case "run":
						v := &model.Task{}
						bad = json.Unmarshal(raw, v)
						e.Tasks[v.ID] = v
					case "event":
						var v Event
						bad = json.Unmarshal(raw, &v)
						e.Events = append(e.Events, v)
					case "end":
						var v backupEnd
						bad = json.Unmarshal(raw, &v)
						if bad == nil && v.Lines != lines {
							return nil, fmt.Errorf("%s says it has %d lines and has %d: the file is damaged", file, v.Lines, lines)
						}
						ended = true
					default:
						// A line of a kind this program does not know would be
						// something a newer one kept: losing it without a
						// word is not a restore.
						return nil, fmt.Errorf("line %d of %s holds a %q, which this program does not know: restore it with the version that made it", n, file, kind)
					}
					if bad != nil {
						return nil, fmt.Errorf("line %d of %s cannot be read: the file is damaged", n, file)
					}
					if !ended {
						lines++
					}
				}
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	switch {
	case n == 0:
		return nil, fmt.Errorf("%s is empty", file)
	case !ended:
		return nil, fmt.Errorf("%s stops before its end: it was cut short, and restoring it would lose whatever is missing", file)
	case portals != 1:
		return nil, fmt.Errorf("%s does not hold exactly one portal: the file is damaged", file)
	}
	for id := range e.Software {
		if e.Devices[id] == nil {
			return nil, fmt.Errorf("%s holds software for the device %s and no such device: the file is damaged", file, id)
		}
	}
	for id := range e.Fixes {
		if e.Devices[id] == nil {
			return nil, fmt.Errorf("%s says how long the device %s waited for fixes and holds no such device: the file is damaged", file, id)
		}
	}
	e.tidy()
	return e, nil
}

// restoreFrom fills an empty database with the portal in a backup file.
func restoreFrom(ctx context.Context, address, file string) (string, error) {
	e, err := readBackup(file)
	if err != nil {
		return "", fmt.Errorf("nothing was restored: %w", err)
	}
	s, err := openPgStore(ctx, address, 0)
	if err != nil {
		return "", fmt.Errorf("nothing was restored: %w", err)
	}
	defer s.close()
	if err := s.takeIn(ctx, e); err != nil {
		return "", fmt.Errorf("nothing was restored, and the database is as it was: %w", err)
	}
	return "Restored from " + file + ": " + summary(e.counts()) + ". Start the portal on this database now.", nil
}

var testDatabaseName = regexp.MustCompile(`^pbt_[0-9a-f]{12}$`)

// testDatabase is for this program's own tests, which give every portal
// they start a database of its own on a server named in
// PATCHBREECH_TEST_DATABASE:
//
//	portal test-database create           makes one and prints its address
//	portal test-database drop <address>   removes one
//	portal test-database away <address>   makes one unreachable, as if its server were gone
//	portal test-database back <address>   makes it reachable again
//	portal test-database newer <address>  marks it as used by a newer program
//	portal test-database past <address>   gives it 120 made-up days before today, for the Dashboard page
//
// It touches only databases it made, which it knows by their names.
func testDatabase(args []string) (string, error) {
	admin := os.Getenv("PATCHBREECH_TEST_DATABASE")
	if admin == "" {
		return "", errors.New("PATCHBREECH_TEST_DATABASE is not set: it names, as postgres://user:password@host:port/postgres, a server the tests may make databases on")
	}
	u, err := url.Parse(admin)
	if err != nil {
		return "", postgres.ErrAddress
	}
	cfg, err := postgres.ParseAddress(admin)
	if err != nil {
		return "", err
	}
	name := ""
	switch {
	case len(args) == 1 && args[0] == "create":
		name = "pbt_" + newSecret(6)
	case len(args) == 2 && (args[0] == "ended" || args[0] == "waited" || args[0] == "quiet" || args[0] == "drop" || args[0] == "away" || args[0] == "back" || args[0] == "newer" || args[0] == "size" || args[0] == "software" || args[0] == "past"):
		if target, err := url.Parse(args[1]); err == nil {
			name = strings.TrimPrefix(target.Path, "/")
		}
		if !testDatabaseName.MatchString(name) {
			return "", errors.New("that is not the address of a database the tests made")
		}
	default:
		return "", errors.New("usage: patchbreech portal test-database create | drop <address> | away <address> | back <address> | newer <address> | size <address> | software <address> | ended <address> | past <address> | waited <address> | quiet <address>")
	}
	// The count of software reads every device's whole list, several times
	// over: on a fleet of thousands that is millions of rows, and minutes.
	wait := time.Minute
	if args[0] == "software" {
		wait = 20 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	c, err := postgres.Connect(ctx, cfg)
	if err != nil {
		return "", err
	}
	defer c.Close()
	switch args[0] {
	case "create":
		if _, err := c.Exec(ctx, "CREATE DATABASE "+name); err != nil {
			return "", err
		}
		u.Path = "/" + name
		return u.String(), nil
	case "drop":
		_, err = c.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
	case "away":
		if _, err = c.Exec(ctx, "ALTER DATABASE "+name+" ALLOW_CONNECTIONS false"); err == nil {
			_, err = c.Exec(ctx, "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = $1 AND pid <> pg_backend_pid()", name)
		}
	case "back":
		_, err = c.Exec(ctx, "ALTER DATABASE "+name+" ALLOW_CONNECTIONS true")
	case "software":
		// Whether the count of devices for each version of each package
		// agrees with one made afresh from every device's list.
		inside := *cfg
		inside.Database = name
		in, err := postgres.Connect(ctx, &inside)
		if err != nil {
			return "", err
		}
		defer in.Close()
		var differing, versions int
		if err := in.QueryRow(ctx, softwareDisagree).Scan(&differing); err != nil {
			return "", err
		}
		if err := in.QueryRow(ctx, "SELECT count(*) FROM software_versions").Scan(&versions); err != nil {
			return "", err
		}
		if differing != 0 {
			return "", fmt.Errorf("the count of devices for each version differs from a fresh count in %d rows", differing)
		}
		// And the same of the other count the database keeps by itself:
		// the devices that wait for each update.
		if err := in.QueryRow(ctx, pendingDisagree).Scan(&differing); err != nil {
			return "", err
		}
		if differing != 0 {
			return "", fmt.Errorf("the count of devices waiting for each update differs from a fresh count in %d rows", differing)
		}
		return fmt.Sprintf("agrees %d", versions), nil
	case "size":
		// How big the database is and how many rows its largest tables
		// hold, for a test that measures what a fleet costs.
		var bytes int64
		if err = c.QueryRow(ctx, "SELECT pg_database_size($1)", name).Scan(&bytes); err != nil {
			return "", err
		}
		inside := *cfg
		inside.Database = name
		in, err := postgres.Connect(ctx, &inside)
		if err != nil {
			return "", err
		}
		defer in.Close()
		said := fmt.Sprintf("megabytes %d", bytes>>20)
		for _, table := range []string{"devices", "device_updates", "device_software", "software_versions", "software_names", "runs", "events"} {
			var rows int64
			if err := in.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&rows); err != nil {
				return "", err
			}
			said += fmt.Sprintf(" %s %d", table, rows)
		}
		return said, nil
	case "ended":
		// Every device whose access was ended had it ended forty days
		// earlier than it says, for a test of what a rule does to a device
		// ended long ago: no test can wait forty days. The portal that
		// uses the database must be stopped, for it writes what it holds.
		inside := *cfg
		inside.Database = name
		var in *postgres.Conn
		if in, err = postgres.Connect(ctx, &inside); err == nil {
			_, err = in.Exec(ctx, "UPDATE devices SET ended = ended - interval '40 days' WHERE ended IS NOT NULL")
			in.Close()
		}
	case "waited", "quiet":
		// For a test of what needs attention, which no test can wait days
		// for. After "waited", whatever a device has been waiting for it
		// has waited forty days longer: the updates pending on it, and its
		// scans for one that can check everything. After "quiet", every
		// device last reported a day ago all but twenty seconds: with the
		// setting as it comes, its day of silence is over twenty seconds
		// from now, which makes it news to whoever was told of everything
		// before. The portal that uses the database must be stopped.
		change := []string{"UPDATE devices SET last_seen = now() - interval '24 hours' + interval '20 seconds'"}
		if args[0] == "waited" {
			change = []string{"UPDATE device_updates SET first_seen = first_seen - interval '40 days' WHERE first_seen IS NOT NULL",
				"UPDATE devices SET unchecked_since = unchecked_since - interval '40 days' WHERE unchecked_since IS NOT NULL"}
		}
		inside := *cfg
		inside.Database = name
		var in *postgres.Conn
		if in, err = postgres.Connect(ctx, &inside); err == nil {
			for _, sql := range change {
				if err == nil {
					_, err = in.Exec(ctx, sql)
				}
			}
			in.Close()
		}
	case "past":
		// The numbers of 120 days before today, made up (madePast) for a
		// fleet of the size this one is. The
		// portal that uses the database may be running: it writes today's
		// numbers alone and holds none of them in memory.
		inside := *cfg
		inside.Database = name
		var in *postgres.Conn
		if in, err = postgres.Connect(ctx, &inside); err == nil {
			fleet := 0
			if err = in.QueryRow(ctx, "SELECT count(*) FROM devices WHERE NOT revoked").Scan(&fleet); err == nil {
				err = writeNumbers(ctx, in, []numberOp{{numberSet, madePast(time.Now(), 120, fleet)}})
			}
			in.Close()
		}
	case "newer":
		// The row has to be written in the database itself.
		inside := *cfg
		inside.Database = name
		var in *postgres.Conn
		if in, err = postgres.Connect(ctx, &inside); err == nil {
			_, err = in.Exec(ctx, "INSERT INTO schema_migrations (version, name) SELECT max(version) + 1, 'from-a-newer-program' FROM schema_migrations")
			in.Close()
		}
	}
	return "", err
}
