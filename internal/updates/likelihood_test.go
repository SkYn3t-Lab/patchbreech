// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

const someScores = `#model_version:v2026.06.15,score_date:2026-12-26T12:00:21Z
cve,epss,percentile
CVE-1999-0001,0.04753,0.92352
CVE-2024-9143,0.91234,0.99871
CVE-2026-1234567,0.00042,0.05000
`

func zipped(s string) []byte {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	z.Write([]byte(s))
	z.Close()
	return b.Bytes()
}

// A day's scores are read as they are published, and looked up by name.
func TestADaysLikelihoodsAreRead(t *testing.T) {
	l, err := ReadLikelihoods(strings.NewReader(someScores))
	if err != nil || l.Len() != 3 || l.Day != "2026-12-26" {
		t.Fatalf("%+v %v", l, err)
	}
	for id, want := range map[string]float32{"CVE-1999-0001": 0.04753, "CVE-2024-9143": 0.91234, "CVE-2026-1234567": 0.00042} {
		if got, ok := l.Of(id); !ok || got.Score != want {
			t.Errorf("%s: %v %v, want %v", id, got, ok, want)
		}
	}
	for _, id := range []string{"CVE-2024-9144", "GHSA-aaaa-bbbb-cccc", "CVE-24-1", "CVE-2024-", "CVE-2024-x", "CVE-2024-99999999999", "", "cve-2024-9143"} {
		if got, ok := l.Of(id); ok {
			t.Errorf("%q has the score %v", id, got)
		}
	}
	if top, ok := l.Highest([]string{"CVE-1999-0001", "CVE-2024-9143", "CVE-2020-1"}); !ok || top.Score != 0.91234 {
		t.Errorf("the highest of three: %v %v", top, ok)
	}
	if _, ok := l.Highest([]string{"CVE-2020-1"}); ok {
		t.Error("vulnerabilities with no score have a highest one")
	}
	var none *Likelihoods
	if _, ok := none.Of("CVE-2024-9143"); ok || none.Len() != 0 {
		t.Error("with no scores fetched, one is found")
	}
}

// Lines in another order are put in order, and what is no list of scores is
// refused whole.
func TestLikelihoodsOutOfOrderAndSpoiled(t *testing.T) {
	l, err := ReadLikelihoods(strings.NewReader("cve,epss,percentile\nCVE-2024-2,0.2,0.5\nCVE-2024-1,0.1,0.4\nCVE-2024-2,0.9,0.9\n"))
	if err != nil || l.Len() != 2 {
		t.Fatalf("%+v %v", l, err)
	}
	if one, ok := l.Of("CVE-2024-2"); !ok || one.Score != 0.2 {
		t.Errorf("one named twice: %v %v", one, ok)
	}
	for _, bad := range []string{
		"<html>\n",
		"cve,percentile,epss\nCVE-2024-1,0.1,0.4\n",
		"cve,epss,percentile\nCVE-2024-1,1.5,0.4\n",
		"cve,epss,percentile\nCVE-2024-1,-0.1,0.4\n",
		"cve,epss,percentile\nCVE-2024-1,NaN,0.4\n",
		"cve,epss,percentile\nCVE-2024-1,0.1\n",
		"cve,epss,percentile\nnot a name,0.1,0.4\n",
	} {
		if l, err := ReadLikelihoods(strings.NewReader(bad)); err == nil {
			t.Errorf("%q was read: %+v", bad, l)
		}
	}
}

// The scores are asked for once a day, through the one step their address
// takes, and an hour after a failure; a failure keeps the ones there are.
func TestLikelihoodsAreFetchedOnceADay(t *testing.T) {
	asked, broken, day := 0, false, zipped(someScores)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case broken:
			http.Error(w, "away", http.StatusBadGateway)
		case r.URL.Path == "/current.csv.gz":
			asked++
			w.Header().Set("Location", "day.csv.gz")
			w.WriteHeader(http.StatusFound)
		case r.Header.Get("If-None-Match") == `"one"`:
			w.WriteHeader(http.StatusNotModified)
		default:
			w.Header().Set("ETag", `"one"`)
			w.Write(day)
		}
	}))
	defer srv.Close()
	f := &LikelihoodFeed{Address: srv.URL + "/current.csv.gz", least: 3}
	now := time.Date(2026, 12, 26, 15, 0, 0, 0, time.UTC)
	first := f.Now(context.Background(), now)
	if first.Len() != 3 || asked != 1 {
		t.Fatalf("%d scores after %d questions", first.Len(), asked)
	}
	f.Now(context.Background(), now.Add(23*time.Hour))
	if asked != 1 {
		t.Errorf("asked again within the day")
	}
	if again := f.Now(context.Background(), now.Add(25*time.Hour)); asked != 2 || again != first {
		t.Errorf("the next day, unchanged: %d questions, the same scores %v", asked, again == first)
	}
	broken = true
	if still := f.Now(context.Background(), now.Add(50*time.Hour)); still != first {
		t.Error("a failure lost the scores there were")
	}
	broken = false
	if f.Now(context.Background(), now.Add(50*time.Hour+30*time.Minute)); asked != 2 {
		t.Error("asked again half an hour after a failure")
	}
	if f.Now(context.Background(), now.Add(51*time.Hour+time.Minute)); asked != 3 {
		t.Error("not asked again an hour after a failure")
	}
}

// Nothing is fetched from a server the address was not of, a short list is
// not taken for all of it, and what is no gzip file is refused.
func TestWhatIsNotTakenForLikelihoods(t *testing.T) {
	reached := false
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached = true; w.Write(zipped(someScores)) }))
	defer other.Close()
	for name, answer := range map[string]http.HandlerFunc{
		"another server": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, other.URL+"/day.csv.gz", http.StatusFound)
		},
		"a second step": func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/again", http.StatusFound) },
		"no gzip":       func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(someScores)) },
		"a part of a list": func(w http.ResponseWriter, r *http.Request) {
			w.Write(zipped("cve,epss,percentile\nCVE-2024-1,0.1,0.4\n"))
		},
	} {
		srv := httptest.NewServer(answer)
		f := &LikelihoodFeed{Address: srv.URL + "/current.csv.gz", least: 3}
		if err := f.fetch(context.Background()); err == nil || f.have != nil {
			t.Errorf("%s was taken: %v", name, err)
		}
		srv.Close()
	}
	if reached {
		t.Error("the other server was asked")
	}
}

// The home version notes the highest score on each update, and asks for the
// scores only when an update names a vulnerability.
func TestUpdatesAreMarkedWithTheirLikelihood(t *testing.T) {
	asked := 0
	list := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked++
		w.Write(zipped(someScores))
	}))
	defer list.Close()
	f := &LikelihoodFeed{Address: list.URL, least: 1}
	now := time.Now()
	f.Mark(context.Background(), []model.Update{{Name: "tool"}}, now)
	if asked != 0 {
		t.Error("the scores were fetched for updates that name no vulnerability")
	}
	found := []model.Update{{Name: "openssl", CVEs: []string{"CVE-1999-0001", "CVE-2024-9143"}}, {Name: "tool"}, {Name: "new", CVEs: []string{"CVE-2031-1"}, Likelihood: 0.5}}
	f.Mark(context.Background(), found, now)
	f.Mark(context.Background(), found, now)
	if asked != 1 || found[0].Likelihood != 0.91234 || found[1].Likelihood != 0 || found[2].Likelihood != 0 {
		t.Errorf("asked %d times: %+v", asked, found)
	}
	for score, want := range map[float32]string{0.0004: "under 1%", 0.01: "1%", 0.876: "88%", 0.999: "over 99%"} {
		if got := (Likelihood{Score: score}).Percent(); got != want {
			t.Errorf("%v reads %q, want %q", score, got, want)
		}
	}
}
