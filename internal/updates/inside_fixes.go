// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/environ"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// Which of the libraries compiled into a program have a published
// vulnerability, and which version mends it. OSV (osv.dev) is asked, the open
// database Go, GitHub and others publish theirs in. For a library there is
// always something newer, and nobody but the program's maker can take it:
// so what is listed is what has to be mended, and not all that is old.
//
// The names and versions of the libraries are sent there, and nothing of the
// machine, the container or its image. --osv names another address that
// answers in the same way, and an empty one asks nobody.
//
// A jar that does not say what it is has its checksum sent to deps.dev, the
// open index of published packages, which says which one it is. A jar nobody
// has published is not known there, and is left out. --jar-index names
// another address, and an empty one asks nobody.

var (
	osvAddress = "https://api.osv.dev"
	jarIndex   = "https://api.deps.dev"
)

func osvFlag() {
	flag.StringVar(&lockfileFolders, "lockfiles", environ.Get("LOCKFILES", ""), "folders of projects whose lockfiles are read for known vulnerabilities, with --osv's database; nothing in them is changed. Several are separated like the entries of PATH")
	flag.StringVar(&osvAddress, "osv", environ.Get("OSV", osvAddress), "address of the vulnerability database asked about libraries compiled into the programs of containers; empty to ask none")
	flag.StringVar(&jarIndex, "jar-index", environ.Get("JAR_INDEX", jarIndex), "address of the index asked, by its checksum, which library a jar is that does not say so; empty to ask none")
}

const osvAtOnce = 500 // questions in one request; the database takes 1000

// osvEvent begins or ends a range of versions.
type osvEvent struct {
	Introduced   string `json:"introduced"`
	Fixed        string `json:"fixed"`
	LastAffected string `json:"last_affected"`
}

type osvVuln struct {
	ID       string   `json:"id"`
	Aliases  []string `json:"aliases"`
	Affected []struct {
		Package struct {
			Ecosystem string `json:"ecosystem"`
			Name      string `json:"name"`
		} `json:"package"`
		Ranges []struct {
			Type   string     `json:"type"`
			Events []osvEvent `json:"events"`
		} `json:"ranges"`
	} `json:"affected"`
	Withdrawn string `json:"withdrawn"`
	About     struct {
		Severity string `json:"severity"`
	} `json:"database_specific"`
}

// osvKept is what this process has read of single vulnerabilities, which
// are the same for every image.
type osvKept struct {
	mu sync.Mutex
	of map[string]osvVuln // by ID and the time it was changed

	jars map[string]library // by checksum
}

func newOSVKept() *osvKept { return &osvKept{of: map[string]osvVuln{}, jars: map[string]library{}} }

var osvSeen = newOSVKept()

type osvAsker struct {
	hc   *http.Client
	at   string
	kept *osvKept
	jars string // the index of jars, or nothing
}

// errNotKnownThere is the answer to a question about something that was
// never published.
var errNotKnownThere = errors.New("the vulnerability database answered 404 Not Found")

func (o osvAsker) ask(ctx context.Context, method, where string, in, out any) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(o.at, "/")+where, body)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "patchbreech")
	resp, err := o.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return errNotKnownThere
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("the vulnerability database answered %s", resp.Status)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(out)
}

// about asks which vulnerabilities each library has, by their IDs.
func (o osvAsker) about(ctx context.Context, all []library) ([]map[string]string, error) {
	type question struct {
		Package struct {
			Ecosystem string `json:"ecosystem"`
			Name      string `json:"name"`
		} `json:"package"`
		Version string `json:"version"`
		Token   string `json:"page_token,omitempty"`
	}
	found := make([]map[string]string, len(all))
	open, asked := make([]question, len(all)), make([]int, len(all))
	for i, l := range all {
		open[i].Package.Ecosystem, open[i].Package.Name, open[i].Version = l.Ecosystem, l.Name, l.Version
		asked[i], found[i] = i, map[string]string{}
	}
	for len(open) > 0 {
		n := min(len(open), osvAtOnce)
		var said struct {
			Results []struct {
				Vulns []struct{ ID, Modified string } `json:"vulns"`
				Next  string                          `json:"next_page_token"`
			} `json:"results"`
		}
		if err := o.ask(ctx, "POST", "/v1/querybatch", map[string]any{"queries": open[:n]}, &said); err != nil {
			return nil, err
		}
		if len(said.Results) != n {
			return nil, errors.New("the vulnerability database did not answer every question")
		}
		var more []question
		var whose []int
		for i, r := range said.Results {
			for _, v := range r.Vulns {
				found[asked[i]][v.ID] = v.Modified
			}
			if r.Next != "" && r.Next != open[i].Token {
				again := open[i]
				again.Token = r.Next
				more, whose = append(more, again), append(whose, asked[i])
			}
		}
		open, asked = append(open[n:], more...), append(asked[n:], whose...)
	}
	return found, nil
}

// Read has each of these vulnerabilities in full.
func (o osvAsker) Read(ctx context.Context, ids map[string]string) error {
	var missing []string
	o.kept.mu.Lock()
	for id, changed := range ids {
		if _, is := o.kept.of[id+" "+changed]; !is {
			missing = append(missing, id)
		}
	}
	o.kept.mu.Unlock()
	slices.Sort(missing)
	return atOnce(missing, func(id string) error {
		var v osvVuln
		if err := o.ask(ctx, "GET", "/v1/vulns/"+url.PathEscape(id), nil, &v); err != nil {
			return err
		}
		o.kept.mu.Lock()
		defer o.kept.mu.Unlock()
		o.kept.of[id+" "+ids[id]] = v
		return nil
	})
}

// atOnce asks about eight at a time. One that fails ends the rest of its
// row, so that an address that does not answer is not asked again and again.
func atOnce(all []string, about func(string) error) error {
	work := make(chan string)
	errs := make(chan error, 8)
	for range 8 {
		go func() {
			var err error
			for one := range work {
				if err == nil {
					err = about(one)
				}
			}
			errs <- err
		}()
	}
	for _, one := range all {
		work <- one
	}
	close(work)
	var err error
	for range 8 {
		err = errors.Join(err, <-errs)
	}
	return err
}

// named puts its name to each jar that does not say what it is. A jar that
// was never published is left out: it is the program itself, or a part of it.
func (o osvAsker) named(ctx context.Context, all []library) ([]library, error) {
	var known []library
	file := map[string]string{} // by checksum
	for _, l := range all {
		if l.Ecosystem == unnamedJar {
			file[l.Name] = l.Version
		} else {
			known = append(known, l)
		}
	}
	if o.jars == "" || len(file) == 0 {
		return known, nil
	}
	var missing []string
	o.kept.mu.Lock()
	for sum := range file {
		if _, is := o.kept.jars[sum]; !is {
			missing = append(missing, sum)
		}
	}
	o.kept.mu.Unlock()
	slices.Sort(missing)
	index := osvAsker{hc: o.hc, at: o.jars}
	err := atOnce(missing, func(sum string) error {
		raw, err := hex.DecodeString(sum)
		if err != nil {
			return err
		}
		var said struct {
			Results []struct {
				Version struct {
					VersionKey struct{ System, Name, Version string } `json:"versionKey"`
				} `json:"version"`
			} `json:"results"`
		}
		err = index.ask(ctx, "GET", "/v3/query?"+url.Values{"hash.type": {"SHA1"}, "hash.value": {base64.StdEncoding.EncodeToString(raw)}}.Encode(), nil, &said)
		if errors.Is(err, errNotKnownThere) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("a jar could not be looked up by its checksum: %w", err)
		}
		var is library
		for _, r := range said.Results {
			k := r.Version.VersionKey
			if k.System != "MAVEN" {
				continue
			}
			// The same file is at times published under two names: the one its
			// own name says is taken.
			_, short, _ := strings.Cut(k.Name, ":")
			if is.Name == "" || short+"-"+k.Version+".jar" == file[sum] {
				is = library{"Maven", k.Name, k.Version}
			}
		}
		if is.Name != "" {
			o.kept.mu.Lock()
			defer o.kept.mu.Unlock()
			o.kept.jars[sum] = is
		}
		return nil
	})
	o.kept.mu.Lock()
	defer o.kept.mu.Unlock()
	for sum := range file {
		if l, is := o.kept.jars[sum]; is && !slices.Contains(known, l) {
			known = append(known, l)
		}
	}
	slices.SortFunc(known, libraryOrder)
	return known, err
}

// fixes lists the libraries with a vulnerability a newer version mends,
// each with the version that mends all of them.
func (o osvAsker) fixes(ctx context.Context, all []library) ([]model.Update, error) {
	all, unnamed := o.named(ctx, all)
	if len(all) == 0 {
		return nil, unnamed
	}
	by, err := o.about(ctx, all)
	if err != nil {
		return nil, err
	}
	ids := map[string]string{}
	for _, m := range by {
		maps.Copy(ids, m)
	}
	if err := o.Read(ctx, ids); err != nil {
		return nil, err
	}
	o.kept.mu.Lock()
	defer o.kept.mu.Unlock()
	var out []model.Update
	for i, l := range all {
		u := model.Update{Provider: strings.ToLower(l.Ecosystem), Name: l.Name, Current: l.Version, Security: true}
		var cves []string
		worst := 0
		for id, changed := range by[i] {
			v := o.kept.of[id+" "+changed]
			fix := v.mends(l)
			if v.Withdrawn != "" || fix == "" {
				continue
			}
			if u.Target == "" || semverLess(u.Target, fix) {
				u.Target = fix
			}
			cves = append(append(cves, id), v.Aliases...)
			worst = max(worst, 1+slices.Index([]string{"LOW", "MODERATE", "HIGH", "CRITICAL"}, v.About.Severity))
		}
		// Guava publishes each version for two systems, and the database names
		// one of them.
		if of, is := strings.CutSuffix(u.Target, "-android"); is && strings.HasSuffix(l.Version, "-jre") {
			u.Target = of + "-jre"
		}
		if u.Target != "" {
			u.CVEs = TidyCVEs(cves)
			u.Severity = []string{"", "low", "moderate", "important", "critical"}[worst]
			out = append(out, u)
		}
	}
	return out, unnamed
}

// mends is the lowest version after a library's own that a vulnerability is
// mended in, or nothing when none is.
func (v osvVuln) mends(l library) string {
	best := ""
	for _, a := range v.Affected {
		if a.Package.Ecosystem != l.Ecosystem || a.Package.Name != l.Name {
			continue
		}
		for _, r := range a.Ranges {
			if r.Type == "GIT" {
				continue
			}
			for _, e := range r.Events {
				if e.Fixed != "" && semverLess(l.Version, e.Fixed) && (best == "" || semverLess(e.Fixed, best)) {
					best = e.Fixed
				}
			}
		}
	}
	return best
}

var digits = regexp.MustCompile(`\d+`)

// semverLess orders two versions by their numbers and then by what stands
// behind a dash, which comes before the version without it.
func semverLess(a, b string) bool {
	x, before, _ := strings.Cut(strings.SplitN(a, "+", 2)[0], "-")
	y, after, _ := strings.Cut(strings.SplitN(b, "+", 2)[0], "-")
	if c := model.CompareNumbers(digits.FindAllString(x, -1), digits.FindAllString(y, -1)); c != 0 {
		return c < 0
	}
	if before == "" || after == "" {
		return before != "" && after == ""
	}
	return debCompare(before, after) < 0
}
