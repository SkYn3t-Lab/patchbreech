// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"net/http"
	"strconv"
)

// A list too long for one page is turned a page at a time. A page used to
// show its first few hundred lines and say that a search reaches the
// rest, which is true and is no way to read a list through.

// runsMost is how many runs a job's page shows at a time. Each is shown
// with what it did, so a page holds fewer of them than of plain lines.
const runsMost = 100

// turning is where a page stands in its list.
type turning struct {
	// Start and To are the first and last line shown, counted from one,
	// Found how many lines there are and Most how many a page holds.
	Start, To, Found, Most int
	// Previous and Next are the addresses of the pages before and after,
	// and empty where there is none.
	Previous, Next string
}

// First says the page is the first of its list.
func (t turning) First() bool { return t.Start <= 1 }

// turn cuts the page a request asks for out of a list: most lines from
// the one ?from= names, counted from nothing. A place beyond the end, or
// one that is no number, is the beginning.
func turn[T any](rows []T, most int, r *http.Request) ([]T, turning) {
	from, t := turnOf(len(rows), most, r)
	return rows[from:t.To], t
}

// turnBy is turn for a second list on a page that already turns one: its
// place is named in the address by something other than "from".
func turnBy[T any](rows []T, most int, r *http.Request, name string) ([]T, turning) {
	from, t := turnAt(len(rows), most, r, name)
	return rows[from:t.To], t
}

// turnFrom is the line a request asks a list to begin at, counted from
// nothing, before it is known how long the list is: for a list that is
// read a page at a time from where it is kept.
func turnFrom(r *http.Request) int {
	from, err := strconv.Atoi(r.URL.Query().Get("from"))
	if err != nil || from < 0 {
		return 0
	}
	return from
}

// turnOf is where a request stands in a list of found lines, and the line
// it begins at, counted from nothing.
func turnOf(found, most int, r *http.Request) (int, turning) {
	return turnAt(found, most, r, "from")
}

// turnAt is turnOf with the name the list's place has in the address.
func turnAt(found, most int, r *http.Request, name string) (int, turning) {
	from, err := strconv.Atoi(r.URL.Query().Get(name))
	if err != nil || from < 0 || from >= found {
		from = 0
	}
	end := min(from+most, found)
	t := turning{Start: from + 1, To: end, Found: found, Most: most}
	at := func(n int) string {
		q := r.URL.Query()
		q.Del(name)
		if n > 0 {
			q.Set(name, strconv.Itoa(n))
		}
		if len(q) == 0 {
			return r.URL.Path
		}
		return r.URL.Path + "?" + q.Encode()
	}
	if from > 0 {
		t.Previous = at(max(from-most, 0))
	}
	if end < found {
		t.Next = at(end)
	}
	return from, t
}
