// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The shape of security-tracker.debian.org/tracker/data/json.
const debianSample = `{"openssl":{
 "CVE-2026-0001":{"description":"a","releases":{"bookworm":{"status":"open","urgency":"not yet assigned","nodsa":"Minor issue"},"trixie":{"status":"resolved","fixed_version":"3.1-1","urgency":"low"}}},
 "CVE-2026-0002":{"releases":{"bookworm":{"status":"open","urgency":"unimportant"}}},
 "CVE-2026-0003":{"releases":{"bookworm":{"status":"resolved","fixed_version":"0","urgency":"high"}}},
 "TEMP-0000000-AAAAAA":{"releases":{"bookworm":{"status":"open","urgency":"high"}}}},
"zlib":{"CVE-2026-0004":{"releases":{"bookworm":{"status":"open","urgency":"high"},"trixie":{"status":"open","urgency":"medium"}}},
 "CVE-2026-0005":{"releases":{"bookworm":{"status":"undetermined","urgency":"low"}}}}}`

func TestParseDebianOpen(t *testing.T) {
	got, empty, err := ParseDebianOpen(strings.NewReader(debianSample), map[string]string{"bookworm": "debian/12", "trixie": "debian/13"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]OpenVuln{
		"debian/12": {{"debian/12", "openssl", "CVE-2026-0001", "open", "not yet assigned", 0}, {"debian/12", "zlib", "CVE-2026-0004", "open", "high", 3}},
		"debian/13": {{"debian/13", "zlib", "CVE-2026-0004", "open", "medium", 2}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
	if len(empty) != 0 {
		t.Errorf("%q", empty)
	}
	// A release with nothing does not cost the others.
	got, empty, err = ParseDebianOpen(strings.NewReader(debianSample), map[string]string{"bookworm": "debian/12", "forky": "debian/14"})
	if err != nil || len(got["debian/12"]) != 2 || len(got) != 1 || !reflect.DeepEqual(empty, []string{"debian/14"}) {
		t.Errorf("%+v %q %v", got, empty, err)
	}
	for name, doc := range map[string]string{
		"cut short":       debianSample[:len(debianSample)-3],
		"not the data":    "[1]",
		"nothing for one": `{"a":{}}`,
	} {
		if _, _, err := ParseDebianOpen(strings.NewReader(doc), map[string]string{"bookworm": "debian/12"}); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// The shape of com.ubuntu.noble.cve.oval.xml.
func ubuntuDefinition(cve, severity string, comments ...string) string {
	out := `<definition id="x" class="vulnerability"><metadata><title>` + cve + `</title><reference source="CVE" ref_id="` + cve + `"/><advisory><severity>` + severity + `</severity></advisory></metadata><criteria>`
	out += `<extend_definition definition_ref="y" comment="Ubuntu is installed"/><criteria operator="OR">`
	for _, c := range comments {
		out += `<criterion test_ref="z" comment="` + c + `"/>`
	}
	return out + `</criteria></criteria></definition>`
}

const ubuntuHead = `<?xml version="1.0"?><oval_definitions xmlns="http://oval.mitre.org/XMLSchema/oval-definitions-5"><definitions><definition class="inventory"><criteria/></definition>`
const ubuntuTail = `</definitions><tests/></oval_definitions>`

func TestParseUbuntuOpen(t *testing.T) {
	doc := ubuntuHead +
		ubuntuDefinition("CVE-2026-0001", "Medium", "openssl source package in noble, might be affected and may need fixing.", "zlib source package in noble, is affected and has been fixed (note: '1.3-2').") +
		ubuntuDefinition("CVE-2026-0002", "Negligible", "gtkwave source package in esm-apps/noble, might be affected and may need fixing.") +
		ubuntuDefinition("CVE-2026-0003", "High", "'linux-raspi' kernel in noble was vulnerable but has been fixed (note: '6.7').", "Is kernel 'linux-raspi' running?") +
		ubuntuTail
	got, err := ParseUbuntuOpen(strings.NewReader(doc), "noble", "ubuntu/24.04")
	want := []OpenVuln{{"ubuntu/24.04", "openssl", "CVE-2026-0001", "may need fixing", "medium", 2}, {"ubuntu/24.04", "gtkwave", "CVE-2026-0002", "may need fixing", "negligible", 1}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v %v", got, err)
	}
	if _, err := ParseUbuntuOpen(strings.NewReader(doc[:strings.Index(doc, "</definitions>")]), "noble", "ubuntu/24.04"); err == nil {
		t.Error("a file cut short was accepted")
	}
	if _, err := ParseUbuntuOpen(strings.NewReader(doc), "jammy", "ubuntu/22.04"); err == nil {
		t.Error("a file of another release was accepted")
	}
}

// repeated is a large document made as it is read: a head, one piece after
// another, and a tail. Every few megabytes it looks at what is held.
type repeated struct {
	head, tail string
	piece      func(int) string
	pieces, n  int
	buf        string
	read, next int
	base, most uint64
}

func (r *repeated) Read(p []byte) (int, error) {
	for r.buf == "" {
		switch {
		case r.n == 0:
			r.buf = r.head
		case r.n <= r.pieces:
			r.buf = r.piece(r.n)
		case r.n == r.pieces+1:
			r.buf = r.tail
		default:
			return 0, io.EOF
		}
		r.n++
	}
	if r.read >= r.next {
		r.next += 8 << 20
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		if r.base == 0 {
			r.base = m.HeapAlloc
		}
		r.most = max(r.most, m.HeapAlloc)
	}
	n := copy(p, r.buf)
	r.buf, r.read = r.buf[n:], r.read+n
	return n, nil
}

// A portal runs in 64 MB and Debian's file is over 100: what is held while
// one is read does not grow with the file.
func TestOpenFilesAreNotHeldWhole(t *testing.T) {
	long := strings.Repeat("words of a description ", 40)
	const most = 16 << 20
	debian := &repeated{head: `{"first":{"CVE-2026-0001":{"releases":{"bookworm":{"status":"open","urgency":"low"}}}}`, tail: `}`, pieces: 110000,
		piece: func(i int) string {
			return fmt.Sprintf(`,"source%d":{"CVE-2025-%04d":{"description":"%s","releases":{"bookworm":{"status":"resolved","fixed_version":"1","urgency":"low"}}}}`, i, i%10000+1000, long)
		}}
	got, _, err := ParseDebianOpen(debian, map[string]string{"bookworm": "debian/12"})
	if err != nil || len(got["debian/12"]) != 1 || debian.read < 100<<20 {
		t.Fatalf("%d bytes: %v", debian.read, err)
	}
	if held := debian.most - debian.base; held > most {
		t.Errorf("%d bytes were held of Debian's %d", held, debian.read)
	}
	ubuntu := &repeated{head: ubuntuHead + ubuntuDefinition("CVE-2026-0001", "Low", "a source package in noble, might be affected and may need fixing."), tail: ubuntuTail, pieces: 25000,
		piece: func(i int) string {
			return ubuntuDefinition("CVE-2026-0002", "Low", "b source package in noble, is affected and has been fixed (note: '"+long+"').")
		}}
	if _, err := ParseUbuntuOpen(ubuntu, "noble", "ubuntu/24.04"); err != nil || ubuntu.read < 30<<20 {
		t.Fatalf("%d bytes: %v", ubuntu.read, err)
	}
	if held := ubuntu.most - ubuntu.base; held > most {
		t.Errorf("%d bytes were held of Ubuntu's %d", held, ubuntu.read)
	}
}

func TestFetchOpen(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/elsewhere":
			http.Redirect(w, r, "/data", http.StatusFound)
		case r.Header.Get("If-Modified-Since") != "":
			w.WriteHeader(http.StatusNotModified)
		case r.URL.Path == "/data":
			io.WriteString(w, debianSample)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	ctx, want := context.Background(), map[string]string{"bookworm": "debian/12"}
	if got, _, err := FetchDebianOpen(ctx, nil, srv.URL+"/data", want, time.Time{}); err != nil || len(got["debian/12"]) != 2 {
		t.Errorf("%v %v", got, err)
	}
	if _, _, err := FetchDebianOpen(ctx, nil, srv.URL+"/data", want, time.Now()); !errors.Is(err, ErrNotChanged) {
		t.Errorf("unchanged: %v", err)
	}
	if _, _, err := FetchDebianOpen(ctx, nil, srv.URL+"/elsewhere", want, time.Time{}); err == nil {
		t.Error("an answer that sends elsewhere was followed")
	}
	if _, err := FetchUbuntuOpen(ctx, nil, srv.URL+"/oval/", "noble", "ubuntu/24.04", time.Time{}); err == nil || !strings.Contains(err.Error(), "com.ubuntu.noble.cve.oval.xml.bz2") {
		t.Errorf("a file that is not there: %v", err)
	}
}

func TestSources(t *testing.T) {
	for in, want := range map[string]string{"linux-signed-amd64": "linux", "linux-signed": "linux", "linux-signed-hwe-6.8": "linux-hwe-6.8", "openssl": "openssl"} {
		if got := TrackerSource(in); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
	_, software := parseInventory("pkg\tapt\tlibssl3\t3.0.13\topenssl\npkg\tapt\tbash\t5.2\tbash\npkg\trpm\ta\t1\n")
	if len(software) != 3 || software[1].Version != "3.0.13" || software[1].Source != "openssl" || software[0].Source != "" || software[2].Version != "1" {
		t.Errorf("%+v", software)
	}
}
