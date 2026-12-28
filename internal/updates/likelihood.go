// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// LikelihoodList is where the scores of the Exploit Prediction Scoring
// System are published every day, for anybody: how likely each published
// vulnerability is to be attacked in the next 30 days. The system is
// maintained at FIRST.org.
const LikelihoodList = "https://epss.empiricalsecurity.com/epss_scores-current.csv.gz"

const (
	likelihoodEvery = 24 * time.Hour
	likelihoodAgain = time.Hour  // after it could not be fetched
	likelihoodMost  = 256 << 20  // bytes once unpacked; a day had 13 million in 2026
	likelihoodLeast = 100_000    // entries; a day had 434,000 in 2026 and it only grows
	likelihoodFirst = 1990       // the year the packed numbers count from
	likelihoodLast  = 1990 + 255 // and the last they can hold
)

// Likelihood is one vulnerability's score: the probability that it is
// attacked in the next 30 days, and the share of all scored vulnerabilities
// that score as low or lower. Both are from 0 to 1.
type Likelihood struct {
	Score      float32
	Percentile float32
}

// Percent is the score in a few characters.
func (l Likelihood) Percent() string {
	switch {
	case l.Score < 0.01:
		return "under 1%"
	case l.Score > 0.99:
		return "over 99%"
	}
	return fmt.Sprintf("%.0f%%", 100*l.Score)
}

// Likelihoods are the scores of one day, kept packed: a day has hundreds of
// thousands and a portal little memory. Nobody may change them.
type Likelihoods struct {
	Day string // the day they were made for, as 2006-01-02
	ids []uint32
	of  []Likelihood
}

// Of is a vulnerability's score, or false when it has none.
func (l *Likelihoods) Of(id string) (Likelihood, bool) {
	if l == nil {
		return Likelihood{}, false
	}
	n, ok := packedCVE(id)
	if !ok {
		return Likelihood{}, false
	}
	at, found := slices.BinarySearch(l.ids, n)
	if !found {
		return Likelihood{}, false
	}
	return l.of[at], true
}

// Highest is the highest score among some vulnerabilities, or false when
// none of them has one.
func (l *Likelihoods) Highest(ids []string) (Likelihood, bool) {
	var top Likelihood
	any := false
	for _, id := range ids {
		if one, ok := l.Of(id); ok && (!any || one.Score > top.Score) {
			top, any = one, true
		}
	}
	return top, any
}

// Len is how many vulnerabilities have a score.
func (l *Likelihoods) Len() int {
	if l == nil {
		return 0
	}
	return len(l.ids)
}

// packedCVE is a vulnerability's name as one number: its year and the number
// within the year, which had at most seven digits in 2026.
func packedCVE(id string) (uint32, bool) {
	rest, ok := strings.CutPrefix(id, "CVE-")
	year, number, both := strings.Cut(rest, "-")
	if !ok || !both || len(year) != 4 || number == "" {
		return 0, false
	}
	y, err := strconv.ParseUint(year, 10, 16)
	n, err2 := strconv.ParseUint(number, 10, 24)
	if err != nil || err2 != nil || y < likelihoodFirst || y > likelihoodLast {
		return 0, false
	}
	return uint32(y-likelihoodFirst)<<24 | uint32(n), true
}

// ReadLikelihoods reads a day's scores as they are published: a line that
// begins with # and names the model and the day, a line of headings, and a
// line for each vulnerability.
func ReadLikelihoods(from io.Reader) (*Likelihoods, error) {
	out := &Likelihoods{}
	lines := bufio.NewScanner(from)
	headed, sorted := false, true
	for lines.Scan() {
		line := lines.Text()
		switch {
		case line == "":
			continue
		case line[0] == '#':
			if _, day, ok := strings.Cut(line, "score_date:"); ok && len(day) >= 10 {
				if _, err := time.Parse("2006-01-02", day[:10]); err == nil {
					out.Day = day[:10]
				}
			}
			continue
		case !headed:
			if line != "cve,epss,percentile" && !strings.HasPrefix(line, "cve,epss,percentile,") {
				return nil, errors.New("its headings are " + text.Clip(strconv.Quote(line), 80) + ", not cve,epss,percentile")
			}
			headed = true
			continue
		}
		id, rest, _ := strings.Cut(line, ",")
		score, rest, _ := strings.Cut(rest, ",")
		percentile, _, _ := strings.Cut(rest, ",")
		n, ok := packedCVE(id)
		s, err := strconv.ParseFloat(score, 32)
		c, err2 := strconv.ParseFloat(percentile, 32)
		if !ok || err != nil || err2 != nil || !(s >= 0 && s <= 1) || !(c >= 0 && c <= 1) {
			return nil, errors.New("a line of it is no score: " + text.Clip(strconv.Quote(line), 80))
		}
		sorted = sorted && (len(out.ids) == 0 || out.ids[len(out.ids)-1] < n)
		out.ids = append(out.ids, n)
		out.of = append(out.of, Likelihood{float32(s), float32(c)})
	}
	if err := lines.Err(); err != nil {
		return nil, err
	}
	if !sorted {
		out.sort()
	}
	return out, nil
}

// sort puts the vulnerabilities in the order they are looked up in. One that
// is named twice keeps its first score.
func (l *Likelihoods) sort() {
	order := make([]int, len(l.ids))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return int(int64(l.ids[a]) - int64(l.ids[b])) })
	ids, of := make([]uint32, 0, len(order)), make([]Likelihood, 0, len(order))
	for _, i := range order {
		if len(ids) > 0 && ids[len(ids)-1] == l.ids[i] {
			continue
		}
		ids, of = append(ids, l.ids[i]), append(of, l.of[i])
	}
	l.ids, l.of = ids, of
}

// LikelihoodFeed fetches the scores once a day at the most. The whole day is
// fetched and looked up here, so what a fleet waits for is sent to nobody.
type LikelihoodFeed struct {
	Address string // LikelihoodList, unless somebody keeps a copy
	Client  *http.Client

	asked, failed time.Time
	etag          string
	have          *Likelihoods
	least         int // a test's own lists are short
	marking       sync.Mutex
}

// Mark notes on each update the highest score among the vulnerabilities it
// fixes. The scores are fetched only when an update names one at all; when
// they cannot be had, nothing is noted.
func (f *LikelihoodFeed) Mark(ctx context.Context, found []model.Update, now time.Time) {
	if !slices.ContainsFunc(found, func(u model.Update) bool { return len(u.CVEs) > 0 }) {
		return
	}
	f.marking.Lock()
	defer f.marking.Unlock()
	scores := f.Now(ctx, now)
	for i := range found {
		top, _ := scores.Highest(found[i].CVEs)
		found[i].Likelihood = top.Score
	}
}

// Now is the last scores there are, fetched when those are a day old. One
// caller at a time.
func (f *LikelihoodFeed) Now(ctx context.Context, now time.Time) *Likelihoods {
	// A clock that was set back must not keep the scores from being fetched.
	age := now.Sub(f.asked)
	if (f.have == nil || age < 0 || age >= likelihoodEvery) && now.Sub(f.failed).Abs() >= likelihoodAgain {
		if err := f.fetch(ctx); err != nil {
			f.failed = now
			logs.Logf("warn", "How likely vulnerabilities are to be attacked could not be fetched, so the last scores are used; they are asked for again in an hour", "error", err.Error())
		} else {
			f.asked = now
		}
	}
	return f.have
}

func (f *LikelihoodFeed) fetch(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	address := f.Address
	if address == "" {
		address = LikelihoodList
	}
	client := http.Client{Timeout: 2 * time.Minute}
	if f.Client != nil {
		client = *f.Client
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := f.ask(ctx, &client, address)
	if err != nil {
		return err
	}
	// The address of the current scores answers with the name of the day's
	// file. That one step is taken, to the same server and no other.
	if at := resp.Header.Get("Location"); resp.StatusCode >= 300 && resp.StatusCode < 400 && resp.StatusCode != http.StatusNotModified {
		resp.Body.Close()
		from, _ := url.Parse(address)
		to, err := from.Parse(at)
		if err != nil || at == "" || to.Scheme != from.Scheme || to.Host != from.Host || to.User != nil {
			return errors.New("it answered " + resp.Status + " and points to " + text.Clip(at, 200) + ", another server, which is not followed: give that address if it is the scores'")
		}
		if resp, err = f.ask(ctx, &client, to.String()); err != nil {
			return err
		}
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotModified:
		return nil
	case http.StatusOK:
	default:
		return errors.New("it answered " + resp.Status)
	}
	plain, err := gzip.NewReader(resp.Body)
	if err != nil {
		return fmt.Errorf("it is not a gzip file: %w", err)
	}
	limited := &io.LimitedReader{R: plain, N: likelihoodMost + 1}
	scores, err := ReadLikelihoods(limited)
	if limited.N <= 0 {
		return errors.New("the scores are larger than they can be")
	}
	if err != nil {
		return err
	}
	least := f.least
	if least == 0 {
		least = likelihoodLeast
	}
	if scores.Len() < least {
		return fmt.Errorf("it has %d scores, which is not all of them", scores.Len())
	}
	f.have, f.etag = scores, resp.Header.Get("ETag")
	return nil
}

func (f *LikelihoodFeed) ask(ctx context.Context, client *http.Client, address string) (*http.Response, error) {
	r, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("User-Agent", "patchbreech")
	if f.etag != "" && f.have != nil {
		r.Header.Set("If-None-Match", f.etag)
	}
	return client.Do(r)
}
