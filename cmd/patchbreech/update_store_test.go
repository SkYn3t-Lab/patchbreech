// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

// storeMachine is a Windows machine with three programs of the Store. What
// gives is what the Store installs when it is asked to.
type storeMachine struct {
	has   map[string]string // by family, the version of the bundle
	gives map[string]string
	fails string
	asked []string
}

func (m *storeMachine) Run(_ context.Context, name string, args ...string) (string, error) {
	if name != "powershell" {
		return "", fmt.Errorf("not expected: %s", name)
	}
	out := ""
	if at := strings.Join(args, " "); strings.Contains(at, "-Want ") {
		m.asked = append(m.asked, args[len(args)-1])
		for family, v := range m.gives {
			m.has[family] = v
		}
		if m.fails != "" {
			out = "error\t" + m.fails + "\r\n"
		}
	}
	out += "windows\t10.0.26300.0\r\n"
	for family, v := range m.has {
		out += "package\t" + family + "\t" + v + "\tBundle\tNeutral\r\n" +
			"package\t" + family + "\t1.0.0.0\tMain\tX64\r\n"
	}
	return out + "package\tContoso.Plain_abcdefghjkmnp\t2.0.0.0\tMain\tX64\r\n", nil
}

const (
	calc  = "Contoso.Calculator_abcdefghjkmnp"
	notes = "Contoso.Notes_abcdefghjkmnp"
)

func newStore(t *testing.T, m *storeMachine) (storeProvider, *int) {
	t.Helper()
	lookups := 0
	pack := func(full, platform string, windows uint64) string {
		return fmt.Sprintf(`{"PackageFullName":%q,"PlatformDependencies":[{"PlatformName":%q,"MinVersion":%d}]}`, full, platform, windows)
	}
	const win10, later = 2814750438195200, 2814750438195200 + 90000<<16
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v7.0/products/lookup" || r.URL.Query().Get("alternateId") != "PackageFamilyName" {
			t.Errorf("asked %s", r.URL)
		}
		lookups++
		var packs []string
		switch r.URL.Query().Get("value") {
		case calc:
			packs = []string{
				pack("Contoso.Calculator_2021.9.0.0_neutral_~_abcdefghjkmnp", "Windows.Universal", win10),
				pack("Contoso.Calculator_2021.10.0.0_neutral_~_abcdefghjkmnp", "Windows.Desktop", win10),
				pack("Contoso.Calculator_2021.10.0.0_neutral_~_abcdefghjkmnp", "Windows.Desktop", win10),
				pack("Contoso.Calculator_2021.11.0.0_neutral_~_abcdefghjkmnp", "Windows.Xbox", win10),
				pack("Contoso.Calculator_2022.1.0.0_neutral_~_abcdefghjkmnp", "Windows.Desktop", later),
				pack("Contoso.Other_2030.1.0.0_neutral_~_abcdefghjkmnp", "Windows.Desktop", win10),
			}
		case notes:
			packs = []string{pack("Contoso.Notes_2.5.0.0_neutral_~_abcdefghjkmnp", "Windows.Desktop", win10)}
		case "Contoso.Plain_abcdefghjkmnp":
			packs = []string{
				pack("Contoso.Plain_2.0.0.0_x64__abcdefghjkmnp", "Windows.Desktop", win10),
				pack("Contoso.Plain_3.0.0.0_arm64__abcdefghjkmnp", "Windows.Desktop", win10),
			}
		}
		fmt.Fprintf(w, `{"Products":[{"DisplaySkuAvailabilities":[{"Sku":{"Properties":{"Packages":[%s]}}}]}]}`, strings.Join(packs, ","))
	}))
	t.Cleanup(srv.Close)
	return storeProvider{m, "", srv.URL, &storeKept{file: filepath.Join(t.TempDir(), "notes")}}, &lookups
}

func TestWhatTheStoreHasNewer(t *testing.T) {
	m := &storeMachine{has: map[string]string{calc: "2021.9.0.0", notes: "2.5.0.0"}, gives: map[string]string{calc: "2021.10.0.0"}}
	p, lookups := newStore(t, m)
	want := Update{Provider: "msstore", Name: "Contoso.Calculator", Current: "2021.9.0.0", Target: "2021.10.0.0"}
	for range 2 {
		found, err := p.Scan(context.Background())
		if err != nil || len(found) != 1 || fmt.Sprint(found[0]) != fmt.Sprint(want) {
			t.Fatalf("found %+v, %v", found, err)
		}
	}
	if *lookups != 3 {
		t.Errorf("the catalog was asked %d times for three programs", *lookups)
	}
	if err := p.Apply(context.Background(), []Update{want}); err != nil {
		t.Error(err)
	}
	if len(m.asked) != 1 || m.asked[0] != calc+"=2021.10.0.0" {
		t.Errorf("the Store was asked %v", m.asked)
	}
	if found, err := p.Scan(context.Background()); err != nil || len(found) != 0 {
		t.Errorf("afterward: %+v, %v", found, err)
	}
}

func TestWhatTheStoreDoesNotGiveIsNotListedAgain(t *testing.T) {
	m := &storeMachine{has: map[string]string{calc: "2021.9.0.0", notes: "2.4.0.0"}, gives: map[string]string{notes: "2.5.0.0"}, fails: "0x80073d02"}
	p, _ := newStore(t, m)
	all, err := p.Scan(context.Background())
	if err != nil || len(all) != 2 {
		t.Fatalf("found %+v, %v", all, err)
	}
	// One left out: the Store cannot be told.
	if err := p.Apply(context.Background(), all[:1]); err == nil || !strings.Contains(err.Error(), "leaves out Contoso.Notes") || len(m.asked) != 0 {
		t.Errorf("one left out: %v, asked %v", err, m.asked)
	}
	// An error says nothing of what this machine is given.
	if err := p.Apply(context.Background(), all); err == nil || !strings.Contains(err.Error(), "0x80073d02") || !strings.Contains(err.Error(), "Contoso.Calculator") {
		t.Errorf("the Store fails: %v", err)
	}
	found, err := p.Scan(context.Background())
	if err != nil || len(found) != 1 || found[0].Name != "Contoso.Calculator" {
		t.Fatalf("after an error: %+v, %v", found, err)
	}
	m.fails = ""
	for range 2 { // a retry says it again
		var not notInstalled
		if err := p.Apply(context.Background(), found); !errors.As(err, &not) || not["Contoso.Calculator"] != storeRefuses {
			t.Errorf("not given: %v", err)
		}
	}
	if found, err := p.Scan(context.Background()); err != nil || len(found) != 0 {
		t.Errorf("not given, and listed again: %+v, %v", found, err)
	}
}

func TestACatalogThatDoesNotAnswerIsNotNothingNewer(t *testing.T) {
	p, _ := newStore(t, &storeMachine{has: map[string]string{calc: "2021.9.0.0"}})
	p.catalog = "http://127.0.0.1:1"
	if found, err := p.Scan(context.Background()); err == nil {
		t.Errorf("found %+v and no error", found)
	}
}
