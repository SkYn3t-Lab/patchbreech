// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// Reports made on a schedule. A report is the spreadsheet of one of the
// pages that list things, with or without that page narrowed, made every
// day, every week or every month and kept in the portal, where the Reports
// page lists what was made and hands each one out again.
//
// A report is made as its owner would be shown the page at that moment, by
// asking the portal's own pages for the spreadsheet in the owner's name.
// So a report can never hold what its owner may not see, and an owner who
// has lost the permission, or the account, gets a report that says so and
// holds nothing.

// Scheduled is one report an account has the portal make.
type Scheduled struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Page is the page whose spreadsheet it is, one of reportSheets, and
	// Query what that page is narrowed by, as a saved view keeps it.
	Page  string `json:"page"`
	Query string `json:"query,omitempty"`
	// Every is "day", "week" or "month". Weekday is the day of a weekly
	// report, Sunday being 0, Day the day of a monthly one, 1 to 28, and
	// Hour the hour of the portal's own clock at which it is made.
	Every   string `json:"every"`
	Weekday int    `json:"weekday,omitempty"`
	Day     int    `json:"day,omitempty"`
	Hour    int    `json:"hour"`
	// Keep is how many of what it made are kept.
	Keep int `json:"keep"`
	// Off says it is not being made for now.
	Off     bool      `json:"off,omitempty"`
	Created time.Time `json:"created"`
	// Last is when it was last made, or tried, and Problem why that time
	// made nothing.
	Last    time.Time `json:"last,omitempty"`
	Problem string    `json:"problem,omitempty"`
	// Attach says the mail carries the spreadsheet itself.
	Attach bool `json:"attach,omitempty"`
	// Mail says its owner is to be sent mail each time it is made, and
	// Base is the portal's own address as its owner's browser knew it when
	// the report was set up: what the link in that mail leads to. Mailed is
	// when mail was last handed to the mail server, and MailProblem why
	// the last try was not.
	Mail        bool      `json:"mail,omitempty"`
	Base        string    `json:"base,omitempty"`
	Mailed      time.Time `json:"mailed,omitempty"`
	MailProblem string    `json:"mail_problem,omitempty"`
}

// reportResult is what one making of a report left: when, how many lines
// its spreadsheet has under the heading, how large it is, and, where it is
// carried whole, the spreadsheet itself, packed.
type reportResult struct {
	Report  string    `json:"report"`
	Account string    `json:"account"`
	Made    time.Time `json:"made"`
	Lines   int       `json:"lines"`
	Size    int       `json:"size"`
	Gz      []byte    `json:"gz,omitempty"`
}

// reportKept is a result for a store to write, with how many results of
// its report are kept after it. Nothing means all of them.
type reportKept struct {
	result reportResult
	keep   int
}

// reportSheets are the pages a report can be of, each with the address of
// its spreadsheet and the area a person needs to read to be shown it.
var reportSheets = map[string]struct{ sheet, area string }{
	"/":                   {"/devices.csv", areaDevices},
	"/patches":            {"/patches.csv", areaDevices},
	"/vulnerabilities":    {"/vulnerabilities.csv", areaVulns},
	"/inventory":          {"/inventory.csv", areaInventory},
	"/inventory/software": {"/inventory/software.csv", areaInventory},
	"/containers":         {"/containers.csv", areaInventory},
	"/activity":           {"/activity.csv", areaActivity},
	"/support":            {"/support.csv", areaInventory},
}

const (
	// reportsMost is how many reports one account has.
	reportsMost = 20
	// reportKeepMost is the most of what a report made that is kept, and
	// reportKeepUsual how many are kept unless said.
	reportKeepMost  = 60
	reportKeepUsual = 14
	// reportMostBytes is how large a report's spreadsheet may be. One
	// that would be larger is not kept, and the report says so.
	reportMostBytes = 64 << 20
)

// next is the first moment after from at which the report is made.
func (r Scheduled) next(from time.Time) time.Time {
	from = from.Local()
	at := time.Date(from.Year(), from.Month(), from.Day(), r.Hour, 0, 0, 0, time.Local)
	// A day at a time, for at most two months: every schedule there is
	// comes round within one.
	for i := 0; i < 63; i++ {
		fits := true
		switch r.Every {
		case "week":
			fits = int(at.Weekday()) == r.Weekday
		case "month":
			fits = at.Day() == r.Day
		}
		if fits && at.After(from) {
			return at
		}
		at = time.Date(at.Year(), at.Month(), at.Day()+1, r.Hour, 0, 0, 0, time.Local)
	}
	return time.Time{}
}

// due says whether the report is to be made now: its time has come since
// it was last made, or since it was set up if it never was.
func (r Scheduled) due(now time.Time) bool {
	if r.Off {
		return false
	}
	since := r.Last
	if since.IsZero() {
		since = r.Created
	}
	next := r.next(since)
	return !next.IsZero() && !now.Before(next)
}

// When is the schedule in words.
func (r Scheduled) When() string {
	hour := fmt.Sprintf("%02d:00", r.Hour)
	switch r.Every {
	case "week":
		return "every " + time.Weekday(r.Weekday).String() + " at " + hour
	case "month":
		return "on day " + strconv.Itoa(r.Day) + " of every month at " + hour
	}
	return "every day at " + hour
}

// What is what the report is of, in words.
func (r Scheduled) What() string {
	if r.Query == "" {
		return "everything on the " + viewPages[r.Page] + " page"
	}
	asked, _ := url.ParseQuery(r.Query)
	var parts []string
	for _, name := range viewAsks[r.Page] {
		if v := asked.Get(name); v != "" {
			parts = append(parts, name+" "+v)
		}
	}
	return "the " + viewPages[r.Page] + " page, " + strings.Join(parts, ", ")
}

// SaveReport gives an account a new report and says its ID.
func (p *Portal) SaveReport(who string, r Scheduled) (string, error) {
	r.Name = strings.Join(strings.Fields(r.Name), " ")
	if r.Name == "" || len(r.Name) > 60 {
		return "", errors.New("a report's name is 1 to 60 characters")
	}
	if _, ok := reportSheets[r.Page]; !ok {
		return "", errors.New("that page has no spreadsheet to make a report of")
	}
	asked, err := url.ParseQuery(r.Query)
	if err != nil || len(r.Query) > 1000 {
		return "", errors.New("that is not something the page can be narrowed by")
	}
	r.Query = viewQuery(r.Page, asked)
	switch r.Every {
	case "day":
		r.Weekday, r.Day = 0, 0
	case "week":
		r.Day = 0
		if r.Weekday < 0 || r.Weekday > 6 {
			return "", errors.New("a weekly report is made on one of the seven days of the week")
		}
	case "month":
		r.Weekday = 0
		if r.Day < 1 || r.Day > 28 {
			return "", errors.New("a monthly report is made on a day from 1 to 28, which every month has")
		}
	default:
		return "", errors.New("a report is made every day, every week or every month")
	}
	if r.Attach && !r.Mail {
		return "", errors.New("a spreadsheet can be attached only to a report that is mailed")
	}
	if r.Hour < 0 || r.Hour > 23 {
		return "", errors.New("the hour a report is made at is from 0 to 23")
	}
	if r.Keep == 0 {
		r.Keep = reportKeepUsual
	}
	if r.Keep < 1 || r.Keep > reportKeepMost {
		return "", fmt.Errorf("a report keeps from 1 to %d of what it made", reportKeepMost)
	}
	p.mu.Lock()
	defer p.done()
	a := p.accounts[who]
	if a == nil {
		return "", errors.New("only an account has reports: the administrator token is not one")
	}
	if len(a.Reports) >= reportsMost {
		return "", fmt.Errorf("an account has %d reports: remove one first", reportsMost)
	}
	for _, have := range a.Reports {
		if have.Name == r.Name {
			return "", errors.New("you already have a report called " + strconv.Quote(r.Name))
		}
	}
	r.ID, r.Created, r.Last, r.Problem, r.Off = newSecret(6), time.Now(), time.Time{}, "", false
	a.Reports = append(a.Reports[:len(a.Reports):len(a.Reports)], r)
	p.note(who, "Set up the report "+strconv.Quote(r.Name)+", "+r.When())
	return r.ID, p.saveAccounts()
}

// ChangeReport turns a report off or on, or removes it with everything it
// made. Its owner may, and so may whoever is allowed to manage accounts,
// which anyones says.
func (p *Portal) ChangeReport(who string, anyones bool, id, what string) error {
	p.mu.Lock()
	defer p.done()
	for _, a := range p.accounts {
		if a.Name != who && !anyones {
			continue
		}
		for i := range a.Reports {
			if a.Reports[i].ID != id {
				continue
			}
			reports := append([]Scheduled(nil), a.Reports...)
			name := strconv.Quote(reports[i].Name)
			switch what {
			case "off":
				reports[i].Off = true
				p.note(who, "Turned off the report "+name+" of "+a.Name)
			case "on":
				// It is made next when its time next comes, not at once
				// for all the times it missed.
				reports[i].Off, reports[i].Last = false, time.Now()
				p.note(who, "Turned on the report "+name+" of "+a.Name)
			case "remove":
				reports = append(reports[:i], reports[i+1:]...)
				p.note(who, "Removed the report "+name+" of "+a.Name+" and everything it made")
				if err := p.wrote(p.store.dropReportResults(id)); err != nil {
					return err
				}
			default:
				return errDenied
			}
			a.Reports = reports
			return p.saveAccounts()
		}
	}
	return errDenied
}

// reportOf finds a report by its ID, with whose it is.
func (p *Portal) reportOf(id string) (Scheduled, string, bool) {
	p.mu.Lock()
	defer p.done()
	for _, a := range p.accounts {
		for _, r := range a.Reports {
			if r.ID == id {
				return r, a.Name, true
			}
		}
	}
	return Scheduled{}, "", false
}

// inward marks a request the portal makes of its own pages, in the name of
// an account. Nothing that arrives from outside can carry it.
type inwardKey struct{}

// reportWriter takes a spreadsheet from a page and packs it, counting its
// lines and refusing to grow beyond what a report may be.
type reportWriter struct {
	head   http.Header
	status int
	gz     *gzip.Writer
	packed bytes.Buffer
	size   int
	lines  int
	said   []byte
	long   bool
}

func (w *reportWriter) Header() http.Header { return w.head }

func (w *reportWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}

func (w *reportWriter) Write(b []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	if w.status != http.StatusOK {
		// Not a spreadsheet but the reason there is none.
		if len(w.said) < 300 {
			w.said = append(w.said, b[:min(len(b), 300-len(w.said))]...)
		}
		return len(b), nil
	}
	if w.size+len(b) > reportMostBytes {
		w.long = true
		return 0, errors.New("the report is too large to keep")
	}
	w.size += len(b)
	w.lines += bytes.Count(b, []byte{'\n'})
	return w.gz.Write(b)
}

// makeReport makes a report now: the spreadsheet as its owner would be
// handed it. It answers with the result, or with why there is none.
func (p *Portal) makeReport(owner string, r Scheduled, now time.Time) (reportResult, string) {
	sheet, ok := reportSheets[r.Page]
	if !ok || p.pages == nil {
		return reportResult{}, "This report is of a page that has no spreadsheet."
	}
	address := sheet.sheet
	if r.Query != "" {
		address += "?" + r.Query
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	inward := context.WithValue(ctx, inwardKey{}, &session{User: owner, Expires: now.Add(time.Hour)})
	req, err := http.NewRequestWithContext(inward, http.MethodGet, address, nil)
	if err != nil {
		return reportResult{}, "This report's address could not be read."
	}
	w := &reportWriter{head: http.Header{}}
	w.gz = gzip.NewWriter(&w.packed)
	p.pages.ServeHTTP(w, req)
	switch {
	case w.long:
		return reportResult{}, fmt.Sprintf("The spreadsheet is larger than the %d MB a report may be. Narrow what it is of.", reportMostBytes>>20)
	case w.status == http.StatusSeeOther:
		return reportResult{}, "The account this report belongs to can no longer sign in."
	case w.status == http.StatusForbidden:
		return reportResult{}, "The account this report belongs to may no longer see that page."
	case w.status != http.StatusOK:
		return reportResult{}, "The page answered " + strconv.Itoa(w.status) + ": " + strings.TrimSpace(text.Clip(string(w.said), 200))
	}
	if err := w.gz.Close(); err != nil {
		return reportResult{}, "The spreadsheet could not be packed."
	}
	// The heading is a line of the spreadsheet and not of what it lists.
	return reportResult{Report: r.ID, Account: owner, Made: now.UTC().Truncate(time.Microsecond), Lines: max(w.lines-1, 0), Size: w.size, Gz: w.packed.Bytes()}, ""
}

// runReport makes one report and keeps what it made, or why it made
// nothing. It says whether anything was kept.
func (p *Portal) runReport(owner, id string, now time.Time) bool {
	r, whose, ok := p.reportOf(id)
	if !ok || whose != owner {
		return false
	}
	res, problem := p.makeReport(owner, r, now)
	kept := false
	p.saved(func() {
		p.mu.Lock()
		defer p.done()
		a := p.accounts[owner]
		if a == nil {
			return
		}
		for i := range a.Reports {
			if a.Reports[i].ID != id {
				continue
			}
			reports := append([]Scheduled(nil), a.Reports...)
			reports[i].Last, reports[i].Problem = now, problem
			a.Reports = reports
			if problem == "" {
				if p.wrote(p.store.saveReportResult(res, r.Keep)) != nil {
					return
				}
				kept = true
			} else {
				logs.Logf("warn", "A report made nothing", "report", r.Name, "of", owner, "why", problem)
			}
			p.saveAccounts()
			return
		}
	})
	if kept && r.Mail {
		p.mailReport(owner, r, res, now)
	}
	return kept
}

// attachMost is how large a spreadsheet may be to go with a mail.
const attachMost = 10 << 20

// unpack reads a packed spreadsheet of at most most bytes.
func unpack(packed []byte, most int) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		return nil, err
	}
	body, err := io.ReadAll(io.LimitReader(gz, int64(most)+1))
	if err == nil && len(body) > most {
		err = errors.New("too large")
	}
	return body, err
}

// ownerSees says whether an account may see the reports' goals: they count
// devices, which the Reports permission shows.
func (p *Portal) ownerSees(owner string) bool {
	p.mu.Lock()
	defer p.done()
	a := p.accounts[owner]
	return a != nil && covers(roleLevel(p.roleLocked(a.Role), areaReports), levelRead)
}

// reportFileName is what a report's spreadsheet is called, made of plain
// characters alone.
func reportFileName(name string, made time.Time) string {
	name = strings.Map(func(c rune) rune {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' {
			return c
		}
		return '-'
	}, name)
	return "patchbreech-report-" + name + "-" + made.UTC().Format("2006-01-02") + ".csv"
}

// mailReport tells a report's owner by mail that it was made, and keeps
// when that was done or why it could not be. It is called with no lock
// held: a mail server may take its time.
func (p *Portal) mailReport(owner string, r Scheduled, res reportResult, now time.Time) {
	p.mu.Lock()
	to := ""
	if a := p.accounts[owner]; a != nil {
		to = a.Email
	}
	p.done()
	problem := ""
	setup, err := p.mailSetupOf()
	switch {
	case to == "":
		problem = "its owner's account has no email address"
	case err != nil:
		problem = err.Error()
	default:
		lines := text.Plural(res.Lines, "line")
		text := "The report " + strconv.Quote(r.Name) + " was made on " + now.Format("Monday 2 January 2006 at 15:04") + ": " + lines + ".\n\n"
		var attached []byte
		if r.Attach {
			switch body, err := unpack(res.Gz, attachMost); {
			case err != nil:
				text += "The spreadsheet is larger than can be mailed (" + bytesWords(res.Size) + "), or could not be read, so it is not attached.\n\n"
			default:
				attached = body
				text += "The spreadsheet is attached.\n\n"
			}
		}
		if can := p.ownerSees(owner); can {
			text += p.goalLines()
		}
		if r.Base != "" {
			text += "It is on the Reports page, for whoever may see it:\n" + r.Base + "/reports\n\n"
		} else {
			text += "It is on the portal's Reports page, for whoever may see it.\n\n"
		}
		text += "This was sent by patchbreech because you asked for mail about this report. To stop it, remove the report or set it up again without mail.\n"
		ctx, cancel := context.WithTimeout(context.Background(), mailTimeout)
		if err := sendMail(ctx, setup, letter{To: to, Subject: "Report made: " + r.Name + " (" + lines + ")", Text: text, Attachment: attached, AttachmentName: reportFileName(r.Name, res.Made)}); err != nil {
			problem = err.Error()
		}
		cancel()
	}
	if problem != "" {
		logs.Logf("warn", "Mail about a report was not sent", "report", r.Name, "of", owner, "why", problem)
	}
	p.saved(func() {
		p.mu.Lock()
		defer p.done()
		a := p.accounts[owner]
		if a == nil {
			return
		}
		for i := range a.Reports {
			if a.Reports[i].ID != r.ID {
				continue
			}
			reports := append([]Scheduled(nil), a.Reports...)
			reports[i].MailProblem = text.Clip(problem, 300)
			if problem == "" {
				reports[i].Mailed = now
			}
			a.Reports = reports
			p.saveAccounts()
			return
		}
	})
}

// runReporter makes the reports that are due, once a minute, for as long
// as the portal runs. It is a loop of its own and not part of the
// scheduler's, because a report of a large fleet takes a while to make and
// no job should start late for it.
func (p *Portal) runReporter(ctx context.Context) {
	for {
		p.runReports(time.Now())
		p.recordGauges(time.Now())
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Minute):
		}
	}
}

// runReports makes every report whose time has come. It holds the lock
// only to look and to keep, never while a spreadsheet is being made.
func (p *Portal) runReports(now time.Time) {
	type one struct{ owner, id string }
	var due []one
	p.mu.Lock()
	if p.down == "" {
		for _, a := range p.accounts {
			for _, r := range a.Reports {
				if r.due(now) {
					due = append(due, one{a.Name, r.ID})
				}
			}
		}
	}
	p.done()
	sort.Slice(due, func(a, b int) bool { return due[a].id < due[b].id })
	for _, d := range due {
		p.runReport(d.owner, d.id, now)
	}
}

// reportRow is a report as the Reports page lists it.
type reportRow struct {
	Scheduled
	Owner, Next string
	// Mine says it is the reader's own, and Change that the reader may
	// turn it off, on and remove it.
	Mine, Change bool
	Made         []reportMade
	// MailedOn is when mail about it was last sent, in words.
	MailedOn string
}

// reportMade is one thing a report made, as the page links to it.
type reportMade struct {
	When, Address string
	Lines         int
	Size          string
}

// webReports serves the Reports page.
func (p *Portal) webReports(mux *http.ServeMux) {
	// What a new report can be of: each page whole, and each view of such
	// a page that the reader saved.
	type choice struct{ Value, Label string }
	choices := func(r *http.Request, who string) []choice {
		var out []choice
		pages := make([]string, 0, len(reportSheets))
		for page := range reportSheets {
			pages = append(pages, page)
		}
		sort.Slice(pages, func(a, b int) bool { return viewPages[pages[a]] < viewPages[pages[b]] })
		for _, page := range pages {
			if can(r, reportSheets[page].area, levelRead) {
				out = append(out, choice{page + "|", "Everything on the " + viewPages[page] + " page"})
			}
		}
		for _, v := range p.viewsOf(who) {
			if sheet, ok := reportSheets[v.Page]; ok && can(r, sheet.area, levelRead) {
				out = append(out, choice{v.Page + "|" + v.Query, "Your view " + strconv.Quote(v.Name) + " of the " + viewPages[v.Page] + " page"})
			}
		}
		return out
	}
	show := func(w http.ResponseWriter, r *http.Request, s *session, problem string, status int) {
		who := s.User
		everyone := can(r, areaAccounts, levelWrite)
		var rows []reportRow
		var ids []string
		p.mu.Lock()
		for _, a := range p.accounts {
			for _, rep := range a.Reports {
				// A report of a page the reader may not see is not shown.
				if sheet, ok := reportSheets[rep.Page]; !ok || !can(r, sheet.area, levelRead) {
					continue
				}
				row := reportRow{Scheduled: rep, Owner: a.Name, Mine: a.Name == who, Change: a.Name == who || everyone}
				if a.Display != "" {
					row.Owner = a.Display
				}
				if !rep.Off {
					since := rep.Last
					if since.IsZero() {
						since = rep.Created
					}
					if next := rep.next(since); !next.IsZero() {
						row.Next = next.Format("Mon 2 Jan 15:04")
					}
				}
				if !rep.Mailed.IsZero() {
					row.MailedOn = rep.Mailed.Local().Format("2 Jan 2006 15:04")
				}
				rows = append(rows, row)
				ids = append(ids, rep.ID)
			}
		}
		p.done()
		sort.Slice(rows, func(a, b int) bool {
			if rows[a].Mine != rows[b].Mine {
				return rows[a].Mine
			}
			if rows[a].Owner != rows[b].Owner {
				return rows[a].Owner < rows[b].Owner
			}
			return strings.ToLower(rows[a].Name) < strings.ToLower(rows[b].Name)
		})
		made, err := p.store.reportResults(ids)
		away := err != nil
		if away {
			logs.Logf("warn", "What the reports made could not be read from the database", "why", err.Error())
		}
		for i := range rows {
			for _, m := range made[rows[i].ID] {
				rows[i].Made = append(rows[i].Made, reportMade{m.Made.Local().Format("2 Jan 2006 15:04"),
					"/reports/" + rows[i].ID + "/made/" + strconv.FormatInt(m.Made.UnixMicro(), 10), m.Lines, bytesWords(m.Size)})
			}
		}
		if status != 0 {
			w.WriteHeader(status)
		}
		render(w, "reports.html", struct {
			view
			Rows    []reportRow
			Choices []choice
			Problem string
			// Away says what the reports made could not be read just now;
			// Own that the reader is an account, which is what has
			// reports; Most how many one account has; Keep how many of
			// what a report made are kept unless said, and KeepMost at most.
			Away, Own            bool
			Most, Keep, KeepMost int
			// MailTo is the reader's own email address, and MailOff why
			// the portal cannot send mail now, when it cannot.
			MailTo, MailOff string
			Goals           []goalRow
			Kinds           []struct{ ID, Name string }
			GoalsMost       int
		}{p.view(r, "Reports", "reports", s), rows, choices(r, who), problem, away, who != "", reportsMost, reportKeepUsual, reportKeepMost, p.emailOf(who), p.mailOff(), p.goalRows(), goalKinds, goalsMost})
	}
	mux.HandleFunc("GET /reports", p.signedIn(areaReports, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		show(w, r, s, "", 0)
	}))
	mux.HandleFunc("POST /reports", p.signedIn(areaReports, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		r.ParseForm()
		number := func(name string) int { n, _ := strconv.Atoi(r.PostFormValue(name)); return n }
		page, query, _ := strings.Cut(r.PostFormValue("of"), "|")
		rep := Scheduled{Name: r.PostFormValue("name"), Page: page, Query: query, Every: r.PostFormValue("every"),
			Weekday: number("weekday"), Day: number("day"), Hour: number("hour"), Keep: number("keep"), Mail: r.PostFormValue("mail") != "", Attach: r.PostFormValue("attach") != ""}
		if rep.Mail {
			// Where the link in the mail leads: this portal, as the browser
			// that sets the report up knows it.
			rep.Base = "http://" + r.Host
			if p.secure {
				rep.Base = "https://" + r.Host
			}
		}
		// Nobody has a report made of a page they may not see.
		if sheet, ok := reportSheets[page]; ok && !can(r, sheet.area, levelRead) {
			http.Error(w, lacking(roleOf(r), sheet.area, levelRead), http.StatusForbidden)
			return
		}
		if r.PostFormValue("hour") == "" {
			rep.Hour = -1
		}
		if _, err := p.SaveReport(s.User, rep); err != nil {
			show(w, r, s, capital(err.Error())+".", http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/reports", http.StatusSeeOther)
	}))
	mux.HandleFunc("POST /reports/{id}/{action}", p.signedIn(areaReports, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		id, action := r.PathValue("id"), r.PathValue("action")
		rep, owner, ok := p.reportOf(id)
		everyone := can(r, areaAccounts, levelWrite)
		if !ok || (owner != s.User && !everyone) {
			http.Error(w, "There is no such report of yours.", http.StatusNotFound)
			return
		}
		if action == "now" {
			// Made at once, as its owner, and the page says how it went.
			if !p.runReport(owner, id, time.Now()) {
				if again, _, found := p.reportOf(id); found && again.Problem != "" {
					show(w, r, s, strconv.Quote(rep.Name)+" made nothing: "+again.Problem, http.StatusOK)
					return
				}
			}
			http.Redirect(w, r, "/reports", http.StatusSeeOther)
			return
		}
		if err := p.ChangeReport(s.User, everyone, id, action); err != nil {
			http.Error(w, "A report can be made now, turned off, turned on or removed.", http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/reports", http.StatusSeeOther)
	}))
	mux.HandleFunc("GET /reports/{id}/made/{at}", p.signedIn(areaReports, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		rep, _, ok := p.reportOf(r.PathValue("id"))
		at, err := strconv.ParseInt(r.PathValue("at"), 10, 64)
		if !ok || err != nil {
			http.NotFound(w, r)
			return
		}
		// What a report made is for those who may see the page it is of.
		if sheet := reportSheets[rep.Page]; sheet.area == "" || !can(r, sheet.area, levelRead) {
			http.Error(w, lacking(roleOf(r), sheet.area, levelRead), http.StatusForbidden)
			return
		}
		made := time.UnixMicro(at)
		packed, err := p.store.reportResult(rep.ID, made)
		if err != nil || len(packed) == 0 {
			http.NotFound(w, r)
			return
		}
		gz, err := gzip.NewReader(bytes.NewReader(packed))
		if err != nil {
			http.Error(w, "What this report made cannot be read.", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="`+reportFileName(rep.Name, made)+`"`)
		w.Header().Set("Cache-Control", "no-store")
		io.Copy(w, io.LimitReader(gz, reportMostBytes))
	}))
}

// bytesWords is a size in words a person reads.
func bytesWords(n int) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return strconv.Itoa(n) + " bytes"
}
