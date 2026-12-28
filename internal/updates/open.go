// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"compress/bzip2"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// The vulnerabilities nobody has published a fix for, as the two publishers
// that say so give them: Debian's security tracker
// (security-tracker.debian.org/tracker/data/json, by source package, with a
// status and an urgency for each release) and Ubuntu's OVAL files
// (security-metadata.canonical.com/oval, one for each release). Both are
// large, so both are read as a stream and only the open entries are kept.

const (
	// DebianData is Debian's security tracker.
	DebianData = "https://security-tracker.debian.org/tracker/data/json"
	// UbuntuData is the folder of Ubuntu's OVAL files.
	UbuntuData = "https://security-metadata.canonical.com/oval/"

	openTime      = 10 * time.Minute
	debianMost    = 512 << 20 // bytes; the file had about 105 million in 2026
	ubuntuMost    = 1 << 30   // bytes unpacked; noble's file had about 250 million
	ubuntuPacked  = 64 << 20  // bytes as sent; noble's had 14 million
	openRowsMost  = 300000    // of one release
	openFieldMost = 64
)

// The names the publishers' files go by for the releases they cover.
var openCodenames = map[string]map[string]string{
	"debian": {"11": "bullseye", "12": "bookworm", "13": "trixie", "14": "forky"},
	"ubuntu": {"18.04": "bionic", "20.04": "focal", "22.04": "jammy", "24.04": "noble", "25.04": "plucky", "25.10": "questing", "26.04": "resolute"},
}

// OpenRelease is how a system's release is named here, "debian/12", and the
// publisher's codename of it; ok is not so for a system nobody covers.
func OpenRelease(systemID, version string) (release, codename string, ok bool) {
	codename, ok = openCodenames[systemID][version]
	if !ok {
		return "", "", false
	}
	return systemID + "/" + version, codename, true
}

// OpenVuln is a vulnerability that a source package of a release has and no
// published version of it mends, in the publisher's own words.
type OpenVuln struct {
	Release string `json:"release"`
	Source  string `json:"source"`
	CVE     string `json:"cve"`
	Status  string `json:"status"`
	Urgency string `json:"urgency"`
	// Rank is the urgency as one of the four ratings (SeverityRank), or 0.
	Rank int `json:"rank"`
}

// openRank puts a publisher's urgency among the four ratings. Ubuntu's
// "negligible" is the least of them, and Debian's "not yet assigned" is none.
func openRank(urgency string) int {
	word := strings.TrimRight(strings.ToLower(urgency), "*")
	if word == "negligible" {
		word = "low"
	}
	return SeverityRank[SeverityOf(word)]
}

func openVuln(release, source, cve, status, urgency string) OpenVuln {
	return OpenVuln{release, text.Clip(source, 255), text.Clip(cve, openFieldMost), status, text.Clip(urgency, openFieldMost), openRank(urgency)}
}

// TrackerSource is the name the publishers' files use for a source package.
// The signed kernels are built from the source named linux (or
// linux-<flavor>) and are filed there: "linux-signed-amd64" of Debian is
// "linux", "linux-signed-hwe-6.8" of Ubuntu is "linux-hwe-6.8".
func TrackerSource(source string) string {
	rest, signed := strings.CutPrefix(source, "linux-signed")
	if !signed {
		return source
	}
	switch rest {
	case "", "-amd64", "-arm64", "-i386":
		return "linux"
	}
	return "linux" + rest
}

// errTooMany stops a file that would have the portal hold more than it may.
var errTooMany = errors.New("it names more open vulnerabilities than are kept")

// ParseDebianOpen reads the tracker's data, keeping the entries it calls
// "open" for the releases wanted (codename to release) and does not call
// "unimportant". One entry is held at a time. A release the file has nothing
// open for is not believed: it is left out of the answer and named in empty,
// and the others stand. A file with nothing for any of them is an error.
func ParseDebianOpen(r io.Reader, want map[string]string) (out map[string][]OpenVuln, empty []string, err error) {
	dec := json.NewDecoder(r)
	open := func() error {
		t, err := dec.Token()
		if err == nil && t != json.Delim('{') {
			err = errors.New("it is not the tracker's data")
		}
		return err
	}
	key := func() (string, error) {
		t, err := dec.Token()
		s, ok := t.(string)
		if err == nil && !ok {
			err = errors.New("it is not the tracker's data")
		}
		return s, err
	}
	// closed reads the end of an object, which a file that was cut short
	// does not have.
	closed := func() error {
		_, err := dec.Token()
		return err
	}
	out = map[string][]OpenVuln{}
	if err := open(); err != nil {
		return nil, nil, err
	}
	for dec.More() {
		source, err := key()
		if err != nil {
			return nil, nil, err
		}
		if err := open(); err != nil {
			return nil, nil, err
		}
		for dec.More() {
			cve, err := key()
			if err != nil {
				return nil, nil, err
			}
			var entry struct {
				Releases map[string]struct {
					Status  string `json:"status"`
					Urgency string `json:"urgency"`
				} `json:"releases"`
			}
			if err := dec.Decode(&entry); err != nil {
				return nil, nil, err
			}
			if cveID.FindString(cve) != cve {
				continue // the tracker's own temporary names
			}
			for codename, release := range want {
				at, is := entry.Releases[codename]
				if !is || at.Status != "open" || at.Urgency == "unimportant" {
					continue
				}
				if len(out[release]) >= openRowsMost {
					return nil, nil, errTooMany
				}
				out[release] = append(out[release], openVuln(release, source, cve, "open", at.Urgency))
			}
		}
		if err := closed(); err != nil {
			return nil, nil, err
		}
	}
	if err := closed(); err != nil {
		return nil, nil, err
	}
	for _, release := range want {
		if len(out[release]) == 0 {
			empty = append(empty, release)
		}
	}
	if len(out) == 0 {
		return nil, nil, errors.New("it has nothing open for any release asked about, which is not believable")
	}
	slices.Sort(empty)
	return out, empty, nil
}

type ovalCriteria struct {
	Criterion []struct {
		Comment string `xml:"comment,attr"`
	} `xml:"criterion"`
	Criteria []ovalCriteria `xml:"criteria"`
}

type ovalDefinition struct {
	Class string `xml:"class,attr"`
	Refs  []struct {
		Source string `xml:"source,attr"`
		ID     string `xml:"ref_id,attr"`
	} `xml:"metadata>reference"`
	Severity string       `xml:"metadata>advisory>severity"`
	Criteria ovalCriteria `xml:"criteria"`
}

func (c ovalCriteria) each(f func(string)) {
	for _, one := range c.Criterion {
		f(one.Comment)
	}
	for _, more := range c.Criteria {
		more.each(f)
	}
}

// ParseUbuntuOpen reads a release's OVAL file, one definition at a time. A
// source package is open where the file says it "might be affected and may
// need fixing"; what Ubuntu calls not-affected, DNE or ignored is in no such
// criterion.
func ParseUbuntuOpen(r io.Reader, codename, release string) ([]OpenVuln, error) {
	needs := regexp.MustCompile(`^(\S+) source package in (?:esm-[a-z-]+/)?` + regexp.QuoteMeta(codename) + `, might be affected and may need fixing\.$`)
	dec := xml.NewDecoder(r)
	var out []OpenVuln
	for {
		t, err := dec.Token()
		if err == io.EOF {
			return nil, errors.New("it ends before its list of definitions does")
		}
		if err != nil {
			return nil, err
		}
		if end, is := t.(xml.EndElement); is && end.Name.Local == "definitions" {
			break
		}
		start, is := t.(xml.StartElement)
		if !is || start.Name.Local != "definition" {
			continue
		}
		var d ovalDefinition
		if err := dec.DecodeElement(&d, &start); err != nil {
			return nil, err
		}
		if d.Class != "vulnerability" {
			continue
		}
		var cve string
		for _, ref := range d.Refs {
			if ref.Source == "CVE" && cveID.FindString(ref.ID) == ref.ID {
				cve = ref.ID
			}
		}
		if cve == "" {
			continue
		}
		d.Criteria.each(func(comment string) {
			if m := needs.FindStringSubmatch(comment); m != nil && len(out) <= openRowsMost {
				out = append(out, openVuln(release, m[1], cve, "may need fixing", strings.ToLower(d.Severity)))
			}
		})
		if len(out) > openRowsMost {
			return nil, errTooMany
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("it has nothing open for %s, which is not believable", codename)
	}
	return out, nil
}

// ErrNotChanged says that the publisher's file is the one already read.
var ErrNotChanged = errors.New("not changed")

// openGet asks for a file, from the address given and nowhere it sends on to.
func openGet(ctx context.Context, client *http.Client, address string, since time.Time) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "patchbreech")
	if !since.IsZero() {
		req.Header.Set("If-Modified-Since", since.UTC().Format(http.TimeFormat))
	}
	c := http.Client{}
	if client != nil {
		c = *client
	}
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	switch resp.StatusCode {
	case http.StatusOK:
		return resp.Body, nil
	case http.StatusNotModified:
		err = ErrNotChanged
	default:
		err = fmt.Errorf("%s answered %s", address, resp.Status)
	}
	resp.Body.Close()
	return nil, err
}

// FetchDebianOpen fetches the tracker's data for the releases wanted
// (codename to release). With since set, a file that has not changed from
// then is ErrNotChanged.
func FetchDebianOpen(ctx context.Context, client *http.Client, address string, want map[string]string, since time.Time) (map[string][]OpenVuln, []string, error) {
	ctx, cancel := context.WithTimeout(ctx, openTime)
	defer cancel()
	body, err := openGet(ctx, client, address, since)
	if err != nil {
		return nil, nil, err
	}
	defer body.Close()
	return ParseDebianOpen(&openBound{r: body, left: debianMost}, want)
}

// FetchUbuntuOpen fetches one release's OVAL file from a folder like
// UbuntuData.
func FetchUbuntuOpen(ctx context.Context, client *http.Client, folder, codename, release string, since time.Time) ([]OpenVuln, error) {
	ctx, cancel := context.WithTimeout(ctx, openTime)
	defer cancel()
	body, err := openGet(ctx, client, strings.TrimSuffix(folder, "/")+"/com.ubuntu."+codename+".cve.oval.xml.bz2", since)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	return ParseUbuntuOpen(&openBound{r: bzip2.NewReader(&openBound{r: body, left: ubuntuPacked}), left: ubuntuMost}, codename, release)
}

// openBound reads no more than so much, and says so where io.LimitReader would
// pass a file cut there for a whole one.
type openBound struct {
	r    io.Reader
	left int64
}

func (a *openBound) Read(p []byte) (int, error) {
	if a.left <= 0 {
		return 0, errors.New("the file is larger than is read")
	}
	if int64(len(p)) > a.left {
		p = p[:a.left]
	}
	n, err := a.r.Read(p)
	a.left -= int64(n)
	return n, err
}
