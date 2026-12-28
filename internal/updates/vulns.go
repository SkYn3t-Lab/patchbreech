// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// What an update fixes comes from the publisher of the update and from
// nobody else: the package manager's own advisory data where it has some,
// the package's own changelog on Debian's family, Alpine's published
// security database, Arch's security tracker, FreeBSD's list of published
// problems, and what Windows Update says about an update. Where a
// publisher says nothing, nothing is shown: an empty list means "not
// stated", never "none".

var cveID = regexp.MustCompile(`CVE-\d{4}-\d{4,}`)

// cvesIn lists the CVE numbers named in some text, each once, in order.
func cvesIn(text string) []string {
	return TidyCVEs(cveID.FindAllString(text, -1))
}

// TidyCVEs keeps well-formed CVE numbers, each once, sorted.
func TidyCVEs(ids []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, id := range ids {
		id = strings.ToUpper(strings.TrimSpace(id))
		if cveID.FindString(id) == id && id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

// SeverityRank orders the four words publishers rate an advisory with.
var SeverityRank = map[string]int{"low": 1, "moderate": 2, "important": 3, "critical": 4}

// SeverityOf turns a publisher's rating into one of those four words, or
// nothing when the publisher gave none.
func SeverityOf(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "high":
		s = "important"
	case "medium":
		s = "moderate"
	}
	if SeverityRank[s] == 0 {
		return ""
	}
	return s
}

// Worse is the more severe of two ratings.
func Worse(a, b string) string {
	if SeverityRank[b] > SeverityRank[a] {
		return b
	}
	return a
}

// fixes is what is known about one package's pending update.
type fixes struct {
	cves     []string
	severity string
}

// fixList gathers fixes by a key that names a package.
type fixList map[string]*fixes

func (l fixList) add(key string, ids []string, severity string) {
	f := l[key]
	if f == nil {
		f = &fixes{}
		l[key] = f
	}
	f.cves = TidyCVEs(append(f.cves, ids...))
	f.severity = Worse(f.severity, SeverityOf(severity))
}

// mark writes what is known onto the updates, finding each by its key. An
// update that fixes a published vulnerability is a security fix, whatever
// else was known about it.
func (l fixList) mark(found []model.Update, key func(model.Update) string) {
	for i := range found {
		if f := l[key(found[i])]; f != nil {
			found[i].CVEs, found[i].Severity = f.cves, f.severity
			if len(f.cves) > 0 {
				found[i].Security = true
			}
		}
	}
}

func byName(u model.Update) string { return u.Name }

// --- dnf ---

// dnf 4 prints one line for each CVE an advisory fixes in a package:
//
//	CVE-2024-3661   Moderate/Sec.  NetworkManager-1:1.48.10-5.el9_5.x86_64
//
// The advisory's own names are on lines of the same shape and are skipped.
var dnfCveLine = regexp.MustCompile(`^(CVE-\d{4}-\d{4,})\s+(\S+?)/Sec\.\s+(\S+)$`)

func parseDnfAdvisories(out string) fixList {
	list := fixList{}
	for _, line := range strings.Split(out, "\n") {
		if m := dnfCveLine.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			if key := nevraKey(m[3]); key != "" {
				list.add(key, []string{m[1]}, m[2])
			}
		}
	}
	return list
}

// parseDnf5Advisories reads the list dnf 5 prints with --json --with-cve:
// an array of advisories, each naming a package and its references.
func parseDnf5Advisories(out string) fixList {
	var doc []struct {
		Severity   string `json:"advisory_severity"`
		Nevra      string `json:"nevra"`
		References []struct {
			ID string `json:"reference_id"`
		} `json:"references"`
	}
	list := fixList{}
	if json.Unmarshal([]byte(out), &doc) != nil {
		return list
	}
	for _, a := range doc {
		key := nevraKey(a.Nevra)
		var ids []string
		for _, r := range a.References {
			ids = append(ids, r.ID)
		}
		if ids = TidyCVEs(ids); key != "" && len(ids) > 0 {
			list.add(key, ids, a.Severity)
		}
	}
	return list
}

// nevraKey turns "name-epoch:version-release.arch" into "name.arch", the
// form dnf lists pending updates in.
func nevraKey(nevra string) string {
	dot := strings.LastIndex(nevra, ".")
	if dot < 0 {
		return ""
	}
	rest, arch := nevra[:dot], nevra[dot+1:]
	for i := 0; i < 2; i++ {
		dash := strings.LastIndex(rest, "-")
		if dash <= 0 {
			return ""
		}
		rest = rest[:dash]
	}
	return rest + "." + arch
}

// fixed asks dnf which CVEs the pending updates fix.
func (p dnfProvider) fixed(ctx context.Context) fixList {
	if out, _ := p.dnf(ctx, "-q", "updateinfo", "list", "--updates", "--with-cve"); out != "" {
		if list := parseDnfAdvisories(out); len(list) > 0 {
			return list
		}
	}
	out, _ := p.dnf(ctx, "-q", "advisory", "list", "--updates", "--with-cve", "--json")
	return parseDnf5Advisories(out)
}

// --- zypper ---

// zypperPatch is one pending patch in zypper's machine-readable list.
type zypperPatch struct {
	Kind     string `xml:"kind,attr"`
	Name     string `xml:"name,attr"`
	Category string `xml:"category,attr"`
	Severity string `xml:"severity,attr"`
	Issues   []struct {
		Type string `xml:"type,attr"`
		ID   string `xml:"id,attr"`
	} `xml:"issue-list>issue"`
}

func parseZypperPatches(out string) []zypperPatch {
	var doc struct {
		Patches []zypperPatch `xml:"update-status>update-list>update"`
	}
	if xml.Unmarshal([]byte(out), &doc) != nil {
		return nil
	}
	var patches []zypperPatch
	for _, p := range doc.Patches {
		if p.Kind == "patch" && p.Name != "" && !strings.HasPrefix(p.Name, "-") {
			patches = append(patches, p)
		}
	}
	return patches
}

func (p zypperPatch) cves() []string {
	var ids []string
	for _, i := range p.Issues {
		if i.Type == "cve" {
			ids = append(ids, i.ID)
		}
	}
	return TidyCVEs(ids)
}

// patchSections splits what "zypper info -t patch" prints for several
// patches into the part about each, by the line that opens it:
//
//	Information for patch openSUSE-SLE-15.6-2026-1980:
func patchSections(info string) map[string]string {
	const opener = "Information for patch "
	out := map[string]string{}
	name := ""
	for _, line := range strings.Split(info, "\n") {
		if strings.HasPrefix(line, opener) {
			name = strings.TrimSuffix(strings.TrimSpace(strings.TrimPrefix(line, opener)), ":")
			continue
		}
		if name != "" {
			out[name] += line + "\n"
		}
	}
	return out
}

// --- pkg ---

// parsePkgAudit reads FreeBSD's list of packages with a published problem:
//
//	sudo-1.9.5 is vulnerable:
//	  sudo -- Multiple vulnerabilities
//	  CVE: CVE-2021-3156
//	  WWW: https://vuxml.FreeBSD.org/freebsd/....html
//
// The result is the CVE numbers by "name-version". A package with a
// problem that has no CVE number is there with an empty list.
func parsePkgAudit(out string) map[string][]string {
	found := map[string][]string{}
	current := ""
	for _, line := range strings.Split(out, "\n") {
		if !strings.HasPrefix(line, " ") && strings.HasSuffix(strings.TrimSpace(line), " is vulnerable:") {
			current = strings.TrimSuffix(strings.TrimSpace(line), " is vulnerable:")
			found[current] = nil
			continue
		}
		if f := strings.Fields(line); current != "" && len(f) == 2 && f[0] == "CVE:" {
			found[current] = TidyCVEs(append(found[current], f[1]))
		}
	}
	return found
}

// notIn is the numbers in a that are not in b.
func notIn(a, b []string) []string {
	gone := map[string]bool{}
	for _, id := range b {
		gone[id] = true
	}
	var out []string
	for _, id := range a {
		if !gone[id] {
			out = append(out, id)
		}
	}
	return out
}

// --- apk ---

// alpineFixes reads one repository of Alpine's security database: for each
// package, the versions that fixed something and what each fixed.
func alpineFixes(doc string) map[string]map[string][]string {
	var db struct {
		Packages []struct {
			Pkg struct {
				Name     string              `json:"name"`
				Secfixes map[string][]string `json:"secfixes"`
			} `json:"pkg"`
		} `json:"packages"`
	}
	out := map[string]map[string][]string{}
	if json.Unmarshal([]byte(doc), &db) != nil {
		return out
	}
	for _, p := range db.Packages {
		out[p.Pkg.Name] = p.Pkg.Secfixes
	}
	return out
}

// kept is a small store of things fetched over the network, so that a scan
// every few minutes does not fetch them again each time.
type kept struct {
	mu   sync.Mutex
	what map[string]keptItem
	// changed says something was put since the store was last written down.
	changed bool
}

type keptItem struct {
	value string
	at    time.Time
}

func (k *kept) get(key string, age time.Duration) (string, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	item, ok := k.what[key]
	if !ok || time.Since(item.at) > age {
		return "", false
	}
	return item.value, true
}

func (k *kept) put(key, value string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.what == nil {
		k.what = map[string]keptItem{}
	}
	if len(k.what) > 5000 {
		k.what = map[string]keptItem{}
	}
	k.what[key] = keptItem{value, time.Now()}
	k.changed = true
}

// keptOnDisk is an item as a file holds it.
type keptOnDisk struct {
	Value string    `json:"value"`
	At    time.Time `json:"at"`
}

// Read takes in what a file holds of the store from before this start:
// what is not older than age, and nothing the store has read since. It
// answers how many items it took. A file that is not there holds none, and
// one that cannot be read is said to be so and holds none either: what it
// held is fetched again.
func (k *kept) Read(path string, age time.Duration) int {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	var held map[string]keptOnDisk
	if err := json.Unmarshal(b, &held); err != nil {
		logs.Logf("warn", "What was kept of fetched things from before this start cannot be read; it is fetched again", "file", path, "why", err.Error())
		return 0
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.what == nil {
		k.what = map[string]keptItem{}
	}
	n := 0
	for key, item := range held {
		if _, has := k.what[key]; has || time.Since(item.At) > age || len(k.what) > 5000 {
			continue
		}
		k.what[key] = keptItem{item.Value, item.At}
		n++
	}
	return n
}

// Write writes the store down, for its owner alone, when something was put
// since it was last written. What could not be written is tried again
// after the next thing is put, and said once here.
func (k *kept) Write(path string) {
	k.mu.Lock()
	if !k.changed {
		k.mu.Unlock()
		return
	}
	held := make(map[string]keptOnDisk, len(k.what))
	for key, item := range k.what {
		held[key] = keptOnDisk{item.value, item.at}
	}
	k.changed = false
	k.mu.Unlock()
	if err := hostos.WriteJSON(path, held); err != nil {
		logs.Logf("warn", "What was fetched could not be kept for the next start; it will be fetched again then", "file", path, "why", err.Error())
	}
}
