// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// The activity record as a person reads it: searched, narrowed to a
// stretch of days, and a page at a time. It is read from the store for
// every request and never held whole, because it grows with every device
// and every job for as long as it is kept.

// activityAsk is what a reader asks of the activity record. Every part may
// be left empty.
type activityAsk struct {
	// Query is text looked for in what was done, and Who text looked for
	// in who did it, both without regard to case.
	Query, Who string
	// Since is the first moment wanted and Until the first moment not
	// wanted any more.
	Since, Until time.Time
	// Before asks for lines older than the line with this number: where
	// the page before ended. Zero is the newest.
	Before int64
	// Limit is how many lines are wanted at most.
	Limit int
}

// activityLine is one line of the record with the number the store gave
// it, which grows with time and is what a next page is asked for by.
type activityLine struct {
	ID int64
	Event
}

// activityPage is how many lines the Activity page shows at once.
const activityPage = 100

// activityAskOf reads what a request's address asks of the record. A day
// that is not one is no bound, as a filter that is not one is no filter.
func activityAskOf(r *http.Request) activityAsk {
	q := r.URL.Query()
	a := activityAsk{Query: strings.TrimSpace(text.Clip(q.Get("q"), 200)), Who: strings.TrimSpace(text.Clip(q.Get("who"), 200))}
	if day, err := time.ParseInLocation("2006-01-02", q.Get("since"), time.Local); err == nil {
		a.Since = day
	}
	if day, err := time.ParseInLocation("2006-01-02", q.Get("until"), time.Local); err == nil {
		// The day named is wanted whole.
		a.Until = day.AddDate(0, 0, 1)
	}
	if n, err := strconv.ParseInt(q.Get("before"), 10, 64); err == nil && n > 0 {
		a.Before = n
	}
	return a
}

// query is the ask as an address carries it, without where a page begins.
func (a activityAsk) query() url.Values {
	v := url.Values{}
	if a.Query != "" {
		v.Set("q", a.Query)
	}
	if a.Who != "" {
		v.Set("who", a.Who)
	}
	if !a.Since.IsZero() {
		v.Set("since", a.Since.Format("2006-01-02"))
	}
	if !a.Until.IsZero() {
		v.Set("until", a.Until.AddDate(0, 0, -1).Format("2006-01-02"))
	}
	return v
}

// narrowed says whether the ask leaves any line out.
func (a activityAsk) narrowed() bool {
	return a.Query != "" || a.Who != "" || !a.Since.IsZero() || !a.Until.IsZero()
}

// keeps says whether a line is one the ask wants, where it begins aside.
func (a activityAsk) keeps(e Event) bool {
	if a.Query != "" && !strings.Contains(strings.ToLower(e.What), strings.ToLower(a.Query)) {
		return false
	}
	if a.Who != "" && !strings.Contains(strings.ToLower(e.Who), strings.ToLower(a.Who)) {
		return false
	}
	if !a.Since.IsZero() && e.At.Before(a.Since) {
		return false
	}
	return a.Until.IsZero() || e.At.Before(a.Until)
}

// activity reads lines of the activity record from the database, newest
// first, and counts every line the ask keeps wherever a page begins.
func (s *pgStore) activity(a activityAsk) ([]activityLine, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// Text is looked for with position, which takes it as it is: nothing
	// in it is a pattern.
	where, args := []string{"true"}, []any{}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, fmt.Sprintf(cond, len(args)))
	}
	if a.Query != "" {
		add("position(lower($%d) in lower(what)) > 0", pgText(a.Query))
	}
	if a.Who != "" {
		add("position(lower($%d) in lower(who)) > 0", pgText(a.Who))
	}
	if !a.Since.IsZero() {
		add("happened >= $%d", a.Since)
	}
	if !a.Until.IsZero() {
		add("happened < $%d", a.Until)
	}
	total := 0
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM events WHERE "+strings.Join(where, " AND "), args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if a.Before > 0 {
		add("id < $%d", a.Before)
	}
	limit := a.Limit
	if limit < 1 {
		limit = activityPage
	}
	rows, err := s.pool.Query(ctx, "SELECT id, COALESCE(happened, 'epoch'::timestamptz), who, what FROM events WHERE "+strings.Join(where, " AND ")+
		" ORDER BY id DESC LIMIT "+strconv.Itoa(limit), args...)
	if err != nil {
		return nil, 0, err
	}
	out := make([]activityLine, 0, rows.Count())
	for rows.Next() {
		var l activityLine
		if err := rows.Scan(&l.ID, &l.At, &l.Who, &l.What); err != nil {
			return nil, 0, err
		}
		out = append(out, l)
	}
	return out, total, nil
}

// activityHeld answers an ask from the newest lines the portal holds in
// memory, for when the database cannot be read: the same search and days,
// newest first, as many as are held and no further back.
func (p *Portal) activityHeld(a activityAsk) ([]activityLine, int) {
	_, _, _, _, events := p.snapshot()
	var out []activityLine
	found := 0
	for i := len(events) - 1; i >= 0; i-- {
		if !a.keeps(events[i]) {
			continue
		}
		found++
		if a.Limit < 1 || len(out) < a.Limit {
			out = append(out, activityLine{Event: events[i]})
		}
	}
	return out, found
}

// webActivity serves the Activity page and its spreadsheet.
func (p *Portal) webActivity(mux *http.ServeMux) {
	mux.HandleFunc("GET /activity", p.signedIn(areaActivity, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		ask := activityAskOf(r)
		ask.Limit = activityPage + 1
		lines, found, err := p.store.activity(ask)
		// While the database is away the page shows what the portal holds
		// in memory, and says so: a page that reads is still served.
		held := err != nil
		if held {
			logs.Logf("warn", "The activity record could not be read from the database, so the page shows the lines held in memory", "why", err.Error())
			ask.Limit, ask.Before = activityPage, 0
			lines, found = p.activityHeld(ask)
		}
		older := ""
		if !held && len(lines) > activityPage {
			lines = lines[:activityPage]
			q := ask.query()
			q.Set("before", strconv.FormatInt(lines[len(lines)-1].ID, 10))
			older = "/activity?" + q.Encode()
		}
		type line struct{ When, Who, What string }
		rows := make([]line, 0, len(lines))
		for _, l := range lines {
			rows = append(rows, line{l.At.Format("2 Jan 2006 15:04:05"), l.Who, l.What})
		}
		newest := "/activity"
		if q := ask.query().Encode(); q != "" {
			newest += "?" + q
		}
		since, until := "", ""
		if !ask.Since.IsZero() {
			since = ask.Since.Format("2006-01-02")
		}
		if !ask.Until.IsZero() {
			until = ask.Until.AddDate(0, 0, -1).Format("2006-01-02")
		}
		render(w, "activity.html", struct {
			view
			Rows                      []line
			Query, Who, Since, Until  string
			Found, Days               int
			Narrowed, Later           bool
			Older, Newest, All, Sheet string
			// Held says the lines are those held in memory, and how many
			// that is at most, because the database could not be read.
			Held    bool
			HeldMax int
		}{p.view(r, "Activity", "activity", s), rows, ask.Query, ask.Who, since, until, found, p.cfg().LogDays,
			ask.narrowed(), ask.Before > 0, older, newest, "/activity", sheetLink("/activity.csv", "q", ask.Query, "who", ask.Who, "since", since, "until", until),
			held, eventsHeld})
	}))
	// The spreadsheet holds every line the page's search and days leave,
	// read from the store a few thousand at a time.
	mux.HandleFunc("GET /activity.csv", p.signedIn(areaActivity, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		ask := activityAskOf(r)
		ask.Before, ask.Limit = 0, 5000
		out := sheet(w, "activity", "when", "who", "what")
		for {
			lines, _, err := p.store.activity(ask)
			if err != nil && ask.Before == 0 {
				// Nothing has been written yet: the lines held in memory
				// are better than an empty file.
				logs.Logf("warn", "The activity record could not be read from the database, so the spreadsheet holds the lines held in memory", "why", err.Error())
				ask.Limit = 0
				lines, _ = p.activityHeld(ask)
				for _, l := range lines {
					out.Write([]string{l.At.UTC().Format(time.RFC3339), plain(l.Who), plain(l.What)})
				}
				out.Flush()
				break
			}
			if err != nil {
				logs.Logf("error", "The activity record could not be read for a spreadsheet, which ends short", "why", err.Error())
				break
			}
			for _, l := range lines {
				out.Write([]string{l.At.UTC().Format(time.RFC3339), plain(l.Who), plain(l.What)})
			}
			out.Flush()
			if len(lines) < ask.Limit {
				break
			}
			ask.Before = lines[len(lines)-1].ID
		}
	}))
}
